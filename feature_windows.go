//go:build windows
// +build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

// cmdEscapeArg CMD /c 单个参数转义
// 规则：外层成对引号已在 splitCommandLine 阶段剥除，输入是参数的纯内容：
// 1. 空串 → ""（start 的窗口标题位等空参数必须保留）
// 2. 含空白 → 外层包一对双引号
// 3. 其余原样输出
// 【注意】第一个程序参数，禁止调用本函数添加引号！
func cmdEscapeArg(s string) string {
	if s == "" {
		return `""`
	}
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

// splitCommandLine 把一行命令分词为参数列表，支持单引号、双引号包裹。
// 引号只用于分组，不进入参数字面：`wholefilename:".wing.menu"` 得到的参数是
// `wholefilename:.wing.menu`。若把引号留在 token 里，再交给 cmd.exe 转义，
// 程序最终收到的是带字面引号的参数（Everything 的 es 会因此匹配不到文件）。
// 反斜杠一律按字面处理：Windows 路径分隔符就是 \，不能被当作转义符，
// 否则 `dir /b "D:\a b\*.ahk"` 会被吃成 `D:a b*.ahk`。
func splitCommandLine(s string) ([]string, error) {
	var args []string
	var buf strings.Builder
	var inQuote byte // 0:不在引号, ' 或 "
	quoted := false  // 当前 token 是否出现过引号，用于保留 `""` 这种空参数

	flush := func() {
		if buf.Len() > 0 || quoted {
			args = append(args, buf.String())
		}
		buf.Reset()
		quoted = false
	}

	for i := 0; i < len(s); i++ {
		c := s[i]
		// 空格作为分隔符（不在引号内）
		if c == ' ' && inQuote == 0 {
			flush()
			continue
		}
		// 引号切换：只改变分组状态，不写入参数内容
		if c == '\'' || c == '"' {
			if inQuote == c {
				inQuote = 0
			} else if inQuote == 0 {
				inQuote = c
				quoted = true
			} else {
				// 不同类型引号，当成普通字符
				buf.WriteByte(c)
			}
			continue
		}
		buf.WriteByte(c)
	}
	flush()
	if inQuote != 0 {
		return nil, fmt.Errorf("unclosed quote: %c", inQuote)
	}
	return args, nil
}

// hasShellMeta 检测是否包含shell元字符，存在则整条交给shell执行，不做分词
func hasShellMeta(s string) bool {
	meta := []rune{'|', '&', '>', '<', '^'}
	for _, r := range meta {
		if strings.ContainsRune(s, r) {
			return true
		}
	}
	return false
}

// newCommand：Windows 下通过 cmd.exe 执行菜单里的命令串。
// 修复：首参数不加引号，不整行包外层双引号，规避cmd /c 引号截断和""不转义BUG
func newCommand(cmdStr string) *exec.Cmd {
	var finalCmdLine string
	if hasShellMeta(cmdStr) {
		// 管道/重定向：原样交给cmd，用户自行处理转义
		finalCmdLine = `cmd /c ` + cmdStr
		fmt.Printf("\n[shell meta detected, raw mode] cmdLine: %s\n\n", finalCmdLine)
	} else {
		// 无shell元字符：分词
		args, err := splitCommandLine(cmdStr)
		if err != nil {
			// 分词失败降级
			finalCmdLine = `cmd /c ` + cmdStr
			fmt.Printf("\n[split failed, fallback raw] err:%v cmdLine: %s\n\n", err, finalCmdLine)
		} else {
			var escapedArgs []string
			for idx, arg := range args {
				if idx == 0 {
					// 【重点】第一个参数（程序名），**禁止加引号**，只剥离外层引号，不调用cmdEscapeArg的引号逻辑
					content := arg
					if len(arg) >= 2 {
						first := arg[0]
						last := arg[len(arg)-1]
						if (first == '\'' && last == '\'') || (first == '"' && last == '"') {
							content = arg[1 : len(arg)-1]
						}
					}
					escapedArgs = append(escapedArgs, content)
				} else {
					// 其余参数：正常转义
					escapedArgs = append(escapedArgs, cmdEscapeArg(arg))
				}
			}
			joined := strings.Join(escapedArgs, " ")
			finalCmdLine = `cmd /c ` + joined
			// fmt.Printf("\n[split escaped mode] cmdLine: %s\n\n", finalCmdLine)
		}
	}

	c := exec.Command("cmd")
	c.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: finalCmdLine,
	}
	return c
}

// setDetach：Windows 让子进程脱离当前控制台进程组，避免 Ctrl+C 波及。
// 注意用 |= 合并而不是整体替换 SysProcAttr，否则会把 newCommand 设好的 CmdLine 抹掉。
func setDetach(c *exec.Cmd) {
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP // 0x200
}

// waitStdinReadable：Windows 下检查 stdin 在 timeout 内是否有数据（不消费）
func waitStdinReadable(timeout time.Duration) bool {
	h := windows.Handle(os.Stdin.Fd())
	ms := uint32(timeout.Milliseconds())
	if ms == 0 {
		ms = 1
	}
	r, err := windows.WaitForSingleObject(h, ms)
	return err == nil && r == windows.WAIT_OBJECT_0
}

// ========== 子进程输出编码归一化 ==========
// cmd 的内建命令（dir / type / set / echo 等）并不总是按 UTF-8 输出，
// 而是按"控制台输出代码页"输出：中文系统上常见的是 GBK(936)。
// 我们用管道把它的输出收进来时拿到的是原始字节，如果不做转换就直接当 UTF-8 拼进菜单，
// 中文文件名就会变成乱码（每个汉字被当成两个非法字节，渲染成替换字符）。
//
// 所以这里统一做一次归一化：已经是合法 UTF-8 就原样保留；否则按代码页解码成 UTF-8。
// 这样无论用户在 UTF-8 终端（Windows Terminal 等）还是 GBK 的传统控制台里运行，都能正常显示。

// decodeConsoleOutput 把子进程输出的字节串归一化为 UTF-8
func decodeConsoleOutput(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	// 依次尝试：控制台输出代码页 → CP_ACP(0)。
	// 之所以还要兜底 CP_ACP：存在"控制台自称 UTF-8、cmd 实际按 GBK 输出"的不一致场景，
	// 此时第一个候选是 65001（对这份字节无从解码），交给 CP_ACP 才能正确还原。
	for _, cp := range []uint32{consoleOutputCP(), 0} {
		if cp == 65001 {
			continue // 声明是 UTF-8 却仍然非法，说明并非按 UTF-8 输出，换下一个候选
		}
		if s, ok := decodeCodePage(b, cp); ok {
			return s
		}
	}
	return string(b) // 全部失败时保持原样，至少不丢数据
}

// consoleOutputCP 当前控制台输出代码页；没有控制台时返回 0（等于交给 CP_ACP 处理）
func consoleOutputCP() uint32 {
	cp, err := windows.GetConsoleOutputCP()
	if err != nil {
		return 0
	}
	return cp
}

// decodeCodePage 用 MultiByteToWideChar 把指定代码页的字节串解码为 UTF-8 字符串。
// codePage 传 0 表示使用系统的 ANSI 代码页（CP_ACP）。
func decodeCodePage(b []byte, codePage uint32) (string, bool) {
	if len(b) == 0 {
		return "", true
	}
	// 第一次调用只问长度
	n, err := windows.MultiByteToWideChar(codePage, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil || n <= 0 {
		return "", false
	}
	buf := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(codePage, 0, &b[0], int32(len(b)), &buf[0], n); err != nil {
		return "", false
	}
	return string(utf16.Decode(buf)), true
}
