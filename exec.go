package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// ========== 危险命令自动识别 ==========
// 命中任一内置模式时，即使菜单里没有写 !confirm，也会在真正执行前弹出确认。
// 可通过 .wing.conf 的 default_confirm 调整：
//
//	explicit —— 只有显式写了 !confirm 的项才确认
//	auto     —— 显式 !confirm + 内置高危模式（默认）
//	all      —— 所有命令都确认

var dangerPatterns = []*regexp.Regexp{
	// ---- Unix / Linux / macOS ----
	regexp.MustCompile(`(?i)\brm\s+(-{1,2}[a-z]+\s+)*-[a-z]*[rf]`), // rm -rf / rm -fr / rm -f
	regexp.MustCompile(`(?i)\brm\s+(-{1,2}[a-z]+\s+)*--no-preserve-root`),
	regexp.MustCompile(`(?i)\brmdir\s+/s`),             // Windows rmdir /s
	regexp.MustCompile(`(?i)\bdel\s+/[a-z]*[fsq]`),     // Windows del /f /s /q
	regexp.MustCompile(`(?i)\bmkfs(\.[a-z0-9]+)?\b`),   // 格式化文件系统
	regexp.MustCompile(`(?i)\bdd\s+[^|;&]*of=/dev/`),   // dd 覆写块设备
	regexp.MustCompile(`(?i)>\s*/dev/(sd|nvme|hd|vd)`), // 重定向覆写磁盘
	regexp.MustCompile(`(?i)\b(shutdown|reboot|poweroff|halt)\b`),
	regexp.MustCompile(`(?i)\bkill(all)?\s+(-\w+\s+)*-9`), // 强杀进程
	regexp.MustCompile(`(?i)\biptables\s+-F`),
	regexp.MustCompile(`(?i)\bchmod\s+-R\s+777`),
	regexp.MustCompile(`(?i)\bchown\s+-R\b`),
	regexp.MustCompile(`(?i)\btruncate\b`),
	regexp.MustCompile(`(?i)\bgit\s+push\b[^|;&]*(\s|^)(--force|--force-with-lease|\-f)(\s|$)`),
	regexp.MustCompile(`(?i)\bgit\s+reset\s+--hard`),
	regexp.MustCompile(`(?i)\bgit\s+clean\s+-[a-z]*f`),

	// ---- 数据库 ----
	regexp.MustCompile(`(?i)\b(drop|truncate)\s+(database|table|schema)\b`),
	regexp.MustCompile(`(?i)\bdelete\s+from\b`),

	// ---- 容器 / 编排 ----
	regexp.MustCompile(`(?i)\bdocker\s+(rm|rmi|system\s+prune|volume\s+rm)\b`),
	regexp.MustCompile(`(?i)\bkubectl\s+delete\b`),

	// ---- Windows ----
	regexp.MustCompile(`(?i)\bformat\s+[a-z]:`),
	regexp.MustCompile(`(?i)\bdiskpart\b`),
	regexp.MustCompile(`(?i)\breg\s+delete\b`),
	regexp.MustCompile(`(?i)\bschtasks\s+/delete\b`),
	regexp.MustCompile(`(?i)\btaskkill\b[^|;&]*(\s|^)/f(\s|$)`),
	regexp.MustCompile(`(?i)\bnet\s+user\b[^|;&]*/delete\b`),
	regexp.MustCompile(`(?i)\bRemove-Item\b[^|;&]*-Recurse`),
	regexp.MustCompile(`(?i)\b(Stop-Computer|Restart-Computer|Clear-Disk|Initialize-Disk|Format-Volume)\b`),
}

// IsDangerous 判断命令是否命中内置高危模式
func IsDangerous(cmdStr string) bool {
	for _, re := range dangerPatterns {
		if re.MatchString(cmdStr) {
			return true
		}
	}
	return false
}

// confirmPrompt 计算是否需要弹确认框以及确认文案
func confirmPrompt(e *Entry, cmdStr, mode string, lang *Lang) (bool, string) {
	need := e != nil && e.Confirm
	text := ""
	if e != nil {
		text = strings.TrimSpace(e.ConfirmText)
	}

	switch mode {
	case "all":
		need = true
	case "auto":
		if IsDangerous(cmdStr) {
			need = true
			// 未写自定义文案时，直接给出"检测到高危命令 + 命令串"的提示
			if text == "" {
				return true, lang.tf(LangKeyCmdDanger, cmdStr)
			}
		}
	}
	if !need {
		return false, ""
	}
	if text == "" {
		text = lang.t(LangKeyConfirmDefault)
	}
	// 把实际要执行的命令一并展示，避免用户只看菜单标题就误确认
	return true, text + "\n" + cmdStr
}

// ========== 命令执行 ==========

// RunOptions 执行选项
type RunOptions struct {
	NoWait bool   // 后台执行，立即返回
	Single bool   // 执行后不再等待回车
	DryRun bool   // 只显示不执行
	Quiet  bool   // 安静模式：不打印任何菜单自己的提示，供 --exec 保持输出纯净
	Stdin  string // heredoc 块文本：非空时作为子进程的标准输入（优先于终端 stdin）
}

// applyStdin 把 heredoc 块文本接到子进程的标准输入上。
// 没有块文本时回落到 fallback（交互执行时是终端 stdin，后台执行时是 nil），
// 保持与无 heredoc 时代完全相同的行为。
func applyStdin(c *exec.Cmd, stdin string, fallback *os.File) {
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	} else {
		c.Stdin = fallback
	}
}

// execExitCode 从执行错误中提取退出码
func execExitCode(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return 1
}

// RunCommand 执行命令并返回其退出码（供 --exec 透传）
func RunCommand(cmdStr string, opts RunOptions, lang *Lang) int {
	if opts.DryRun {
		fmt.Printf("%s%s%s\n", theme.Dim, lang.tf(LangKeyCmdDryrun, cmdStr), theme.Reset)
		// 演练模式下把将要传入 stdin 的块文本一并展示，便于核对脚本内容
		if opts.Stdin != "" {
			fmt.Printf("%s%s%s\n", theme.Dim, lang.t(LangKeyCmdDryrunStdin), theme.Reset)
			printStdinBlock(opts.Stdin)
		}
		return 0
	}

	wd, err := os.Getwd()

	// 安静模式：只把命令自身的输入输出接给用户，不附加任何菜单提示，保证 --exec 可被脚本安全消费
	if opts.Quiet {
		c := newCommand(cmdStr)
		applyStdin(c, opts.Stdin, os.Stdin)
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		if err == nil {
			c.Dir = wd
		}
		return execExitCode(c.Run())
	}

	if opts.NoWait {
		fmt.Printf("\n%s%s%s\n", theme.Info, lang.tf(LangKeyCmdBackground, cmdStr), theme.Reset)
		c := newCommand(cmdStr)
		// 后台执行没有终端 stdin 可言，但有 heredoc 块时仍要把块文本喂给子进程
		applyStdin(c, opts.Stdin, nil)
		nullDev, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
		if err != nil {
			fmt.Printf("%s%s%s\n", theme.Error, lang.tf(LangKeyCmdSpawnfail, err), theme.Reset)
			return 1
		}
		defer nullDev.Close()
		c.Stdout = nullDev
		c.Stderr = nullDev
		if err == nil {
			c.Dir = wd
		}
		setDetach(c)
		if err := c.Start(); err != nil {
			fmt.Printf("%s%s%s\n", theme.Error, lang.tf(LangKeyCmdSpawnfail, err), theme.Reset)
			return 1
		}
		fmt.Printf("%s%s%s\n", theme.Dim, lang.tf(LangKeyCmdPid, c.Process.Pid), theme.Reset)
		return 0
	}

	fmt.Printf("\n%s%s%s\n\n", theme.Info, lang.tf(LangKeyCmdRun, cmdStr), theme.Reset)
	c := newCommand(cmdStr)
	applyStdin(c, opts.Stdin, os.Stdin)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err == nil {
		c.Dir = wd
	}
	runErr := c.Run()
	if runErr != nil {
		fmt.Printf("\n%s%s%s\n", theme.Error, lang.tf(LangKeyCmdFail, runErr), theme.Reset)
	}
	if !opts.Single {
		fmt.Printf("%s%s%s", theme.Dim, lang.t(LangKeyCmdPressenter), theme.Reset)
		_, _ = bufio.NewReader(os.Stdin).ReadBytes('\n')
	}
	return execExitCode(runErr)
}

// printStdinBlock 以 "<<<STDIN ... STDIN" 的形式输出块文本（--print / 演练模式使用）
func printStdinBlock(stdin string) {
	if stdin == "" {
		return // 该项没有 heredoc 块，不输出任何内容
	}
	fmt.Println("<<<STDIN")
	fmt.Println(stdin)
	fmt.Println("STDIN")
}

// captureCommand 执行命令并捕获其标准输出（用于 !exec 动态生成菜单项）
func captureCommand(cmdStr, stdin string) (string, error) {
	c := newCommand(cmdStr)
	applyStdin(c, stdin, nil)
	if wd, err := os.Getwd(); err == nil {
		c.Dir = wd
	}
	out, err := c.Output()
	if err != nil {
		// c.Stderr 未设置时 Output 会把子进程的 stderr 收进 ExitError.Stderr，
		// 这里把它接进错误信息，否则用户只能看到 "exit status 128"，
		// 完全不知道是因为"当前目录不是 git 仓库"。
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			// 折叠成单行：调用方把该错误直接画在菜单顶部的提示行上
			msg := strings.Join(strings.Fields(decodeConsoleOutput(ee.Stderr)), " ")
			return "", fmt.Errorf("%v: %s", err, msg)
		}
		return "", err
	}
	// 子进程输出可能是 GBK 等非 UTF-8 编码（Windows cmd 内建命令按控制台代码页输出），
	// 直接当 UTF-8 用会让中文文件名在菜单里变成乱码，这里统一归一化
	return decodeConsoleOutput(out), nil
}
