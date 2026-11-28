package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

// 全局文件名常量
const (
	menuFile = ".wing.menu"
	confFile = ".wing.conf"
)

// 备用屏幕缓冲区控制序列
const (
	enterAltScreen = "\033[?1049h"
	leaveAltScreen = "\033[?1049l"
)

// Options 运行选项
type Options struct {
	AltScreen   bool
	DispCmd     string
	Lang        string
	Single      bool
	NoWait      bool
	List        bool
	Print       string
	Exec        string
	DryRun      bool
	Ctx         string
	Env         []string
	Force       bool
	ConfirmMode string
	MenuPath    string
	PosArg      string
}

// stringList 支持重复出现的字符串参数（--env 可写多次）
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// flagHelpKey 命令行参数到文案键的映射
var flagHelpKey = map[string]string{
	"lang":      LangKeyFlagLang,
	"nowait":    LangKeyFlagNowait,
	"single":    LangKeyFlagSingle,
	"dispcmd":   LangKeyFlagDispcmd,
	"altscreen": LangKeyFlagAltscreen,
	"list":      LangKeyFlagList,
	"print":     LangKeyFlagPrint,
	"exec":      LangKeyFlagExec,
	"dry-run":   LangKeyFlagDryrun,
	"ctx":       LangKeyFlagCtx,
	"env":       LangKeyFlagEnv,
	"yes":       LangKeyFlagYes,
}

// setFlagUsage 安装本地化的 usage 输出
func setFlagUsage(lang *Lang) {
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintf(out, "Usage of %s:\n", filepath.Base(os.Args[0]))
		fmt.Fprintln(out, "  [menu-file|dir|progname] [flags...]")
		flag.CommandLine.VisitAll(func(f *flag.Flag) {
			key := flagHelpKey[f.Name]
			if valueFlags[f.Name] {
				fmt.Fprintf(out, "  -%s value\n\t%s\n", f.Name, lang.t(key))
			} else {
				fmt.Fprintf(out, "  -%s\n\t%s\n", f.Name, lang.t(key))
			}
		})

		// 语法部分由代码给出（跨语言一致），说明文字取自语言包
		fmt.Fprintf(out, "\n%s\n", lang.t(LangKeyUsagePosTitle))
		fmt.Fprintf(out, "  %-42s%s\n", "menu-file|dir|progname", lang.t(LangKeyUsagePosDetail))

		fmt.Fprintf(out, "\n%s\n", lang.t(LangKeyUsageDirTitle))
		usageLine(out, lang, "!include <path|glob>", LangKeyUsageDirInclude)
		usageLine(out, lang, "!if <expr>   / if <expr>", LangKeyUsageDirIf)
		usageLine(out, lang, "!confirm [text]", LangKeyUsageDirConfirm)
		usageLine(out, lang, "!exec <title> | <gen-cmd> [| <tpl>]", LangKeyUsageDirExec)
		usageLine(out, lang, "<title> | $set name = value", LangKeyUsageDirSet)
		usageLine(out, lang, "<<<TAG ... TAG  /  $name << TAG", LangKeyUsageDirHeredoc)
		usageLine(out, lang, "<title> | !menu <file>", LangKeyUsageDirMenu)

		fmt.Fprintf(out, "\n%s\n", lang.t(LangKeyUsageKeysTitle))
		fmt.Fprintf(out, "  %s\n", lang.t(LangKeyUsageKeysDetail))
	}
}

// usageLine 输出一行对齐的"语法 + 说明"
func usageLine(out io.Writer, lang *Lang, syntax, key string) {
	fmt.Fprintf(out, "  %-42s%s\n", syntax, lang.t(key))
}

// prescanFlag 在 flag.Parse 之前扫描命令行取出某个 flag 的值。
// 存在的意义：-h/--help 由 flag 包在处理参数时直接输出并退出，
// 如果不提前拿到 --lang，帮助信息就只能用配置文件的默认语言输出。
// 同时支持 -name value、--name value、-name=value、--name=value 四种写法。
func prescanFlag(args []string, name string) string {
	forms := []string{"-" + name, "--" + name}
	prefixes := []string{"-" + name + "=", "--" + name + "="}
	for i := 0; i < len(args); i++ {
		a := args[i]
		for _, f := range forms {
			if a == f && i+1 < len(args) {
				return args[i+1]
			}
		}
		for _, p := range prefixes {
			if strings.HasPrefix(a, p) {
				return strings.TrimPrefix(a, p)
			}
		}
	}
	return ""
}

// valueFlags 记录"需要跟一个取值"的 flag 名，供 normalizeArgs 与 usage 输出共用
var valueFlags = map[string]bool{
	"lang":    true,
	"dispcmd": true,
	"print":   true,
	"exec":    true,
	"ctx":     true,
	"env":     true,
}

// normalizeArgs 把位置参数挪到所有 flag 之后。
// 原因：Go 的 flag 包遇到第一个非 flag 参数就停止解析，
// 若不归一化，"wingmenu <菜单> --list" 里的 --list 会被当成位置参数而静默失效。
// 支持 -name value / --name value / -name=value / --name=value 四种写法，
// 以及用 "--" 显式终止 flag 解析。
func normalizeArgs(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if len(a) > 1 && a[0] == '-' {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			// 取值型 flag 且未写成 -name=value 时，把后面的取值一并向 flag 段搬运，
			// 否则这个取值会被误判成位置参数
			if !strings.Contains(name, "=") && valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

// termState 统一管理终端原始模式与备用屏幕，保证任何退出路径都能还原终端
type termState struct {
	fd    int
	saved *term.State
	raw   bool
	alt   bool
}

// enterRaw 进入原始模式
func (t *termState) enterRaw() error {
	if t.raw {
		return nil
	}
	st, err := term.MakeRaw(t.fd)
	if err != nil {
		return err
	}
	t.saved = st
	t.raw = true
	return nil
}

// leaveRaw 退出原始模式（执行外部命令前需要）
func (t *termState) leaveRaw() {
	if t.raw && t.saved != nil {
		_ = term.Restore(t.fd, t.saved)
		t.raw = false
	}
}

// enterAlt / leaveAlt 备用屏幕缓冲区
func (t *termState) enterAlt() {
	if !t.alt {
		fmt.Print(enterAltScreen)
		t.alt = true
	}
}

func (t *termState) leaveAlt() {
	if t.alt {
		fmt.Print(leaveAltScreen)
		t.alt = false
	}
}

// restore 还原终端状态。所有退出路径统一走这里，修复旧版中途 os.Exit 跳过 defer
// 导致终端残留原始模式（不回显、不换行）的问题。
func (t *termState) restore() {
	t.leaveAlt()
	t.leaveRaw()
}

func main() {
	os.Exit(run())
}

// run 主流程，返回进程退出码
func run() int {
	confPath := globalConfPath()
	ld := readConf(confPath)
	// 先预扫描 --lang：-h/--help 由 flag 包直接输出并退出，若等到 Parse 之后再取语言就来不及了
	prescan := prescanFlag(os.Args[1:], "lang")
	langName := resolveString(prescan, prescan != "", "WINGMENU_LANG", ld.defaultLang)

	var flagAltScreen = flag.Bool("altscreen", false, "enable alternate screen buffer")
	var flagDispcmd = flag.String("dispcmd", "", "display command strings")
	var flagLang = flag.String("lang", "", "ui language")
	var flagSingle = flag.Bool("single", false, "run one command then exit")
	var flagNoWait = flag.Bool("nowait", false, "launch in background")
	var flagList = flag.Bool("list", false, "list runnable menu items")
	var flagPrint = flag.String("print", "", "print the command of a menu item")
	var flagExec = flag.String("exec", "", "run a menu item directly")
	var flagDryRun = flag.Bool("dry-run", false, "never actually run a command")
	var flagCtx = flag.String("ctx", "", "preselect a runtime environment")
	var flagYes = flag.Bool("yes", false, "allow dangerous commands in non-interactive mode")
	var flagEnv stringList
	flag.Var(&flagEnv, "env", "inject a variable KEY=VALUE, repeatable")

	lang := ld.build(langName)
	setFlagUsage(lang)
	// flag 包遇到第一个非 flag 参数就停止解析，因此先把位置参数挪到末尾，
	// 让 "wingmenu <菜单> --list" 和 "wingmenu --list <菜单>" 两种写法都能用
	if err := flag.CommandLine.Parse(normalizeArgs(os.Args[1:])); err != nil {
		return 2 // flag 包已经打印了错误与用法
	}

	// 记录哪些 flag 被显式设置，用于实现"命令行 > 环境变量 > 配置文件"的优先级
	explicit := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { explicit[f.Name] = true })

	if l := resolveString(*flagLang, explicit["lang"], "WINGMENU_LANG", ld.defaultLang); l != langName {
		langName = l
		lang = ld.build(langName)
	}

	opts := &Options{
		AltScreen:   resolveBool(*flagAltScreen, explicit["altscreen"], "WINGMENU_ALTSCREEN", ld.defaultAltScreen),
		DispCmd:     resolveString(*flagDispcmd, explicit["dispcmd"], "WINGMENU_DISPCMD", ld.defaultDispcmd),
		Single:      resolveBool(*flagSingle, explicit["single"], "WINGMENU_SINGLE", ld.defaultSingle),
		NoWait:      resolveBool(*flagNoWait, explicit["nowait"], "WINGMENU_NOWAIT", ld.defaultNowait),
		List:        *flagList,
		Print:       *flagPrint,
		Exec:        *flagExec,
		DryRun:      *flagDryRun,
		Ctx:         *flagCtx,
		Env:         flagEnv,
		Force:       *flagYes,
		ConfirmMode: resolveString("", false, "WINGMENU_CONFIRM", ld.defaultConfirm),
	}
	if opts.ConfirmMode != "explicit" && opts.ConfirmMode != "auto" && opts.ConfirmMode != "all" {
		opts.ConfirmMode = "auto"
	}

	rest := flag.Args()
	if len(rest) > 1 {
		fmt.Printf("%s%s%s\n", theme.Error, lang.tf(LangKeyErrTooManyArgs, strings.Join(rest[1:], " ")), theme.Reset)
		return 2
	}
	if len(rest) == 1 {
		opts.PosArg = rest[0]
	}

	menuPath, err := globalMenuPath(opts.PosArg, ld.defaultMenu, filepath.Dir(confPath), lang)
	if err != nil {
		fmt.Printf("%s%v%s\n", theme.Error, err, theme.Reset)
		return 1
	}
	opts.MenuPath = menuPath

	root, vars, err := LoadMenu(menuPath, lang.t(LangKeyMenuTitle), lang)
	if err != nil {
		fmt.Printf("%s%v%s\n", theme.Error, err, theme.Reset)
		return 1
	}
	vars.setLang(langName)

	// 命令行注入的变量优先级最高（--env 也可用于填充 {{占位符}}）
	injected, err := parseEnvFlags(opts.Env)
	if err != nil {
		fmt.Printf("%s%v%s\n", theme.Error, err, theme.Reset)
		return 1
	}
	for k, v := range injected {
		vars.overrides[k] = v
	}

	// 指定运行环境
	if opts.Ctx != "" {
		if len(vars.envList) == 0 || !containsString(vars.envList, opts.Ctx) {
			fmt.Printf("%s%s%s\n", theme.Error, lang.tf(LangKeyErrVarScope, opts.Ctx), theme.Reset)
			return 1
		}
		vars.setCurrent(opts.Ctx)
	}

	// ---- 非交互模式：不进入 TUI、不设置终端原始模式、不输出 ANSI 着色 ----
	if opts.List || opts.Print != "" || opts.Exec != "" {
		theme = EmptyTheme() // 脚本管道里不应混入转义序列
		return runCLI(opts, root, vars, lang)
	}

	// ---- 交互模式 ----
	theme = ld.loadTheme()

	ts := &termState{fd: int(os.Stdin.Fd())}
	defer ts.restore() // 统一还原，任何 return 路径都不会遗漏

	if err := ts.enterRaw(); err != nil {
		fmt.Printf("%s%s%s\n", theme.Error, lang.tf(LangKeyTermRawfail, err), theme.Reset)
		return 1
	}
	if opts.AltScreen && term.IsTerminal(int(os.Stdout.Fd())) {
		ts.enterAlt()
	}

	return runInteractive(opts, root, vars, lang, ts)
}

// navLevel 菜单导航栈的一层：menu 为该层显示的菜单；snap 非 nil 表示该层
// 是 !menu 指令加载的子菜单，退出时需把变量还原到进入前的快照
type navLevel struct {
	menu *Menu
	snap *varSnapshot
}

// runInteractive 交互式主循环：菜单栈 + 按键分发
func runInteractive(opts *Options, root *Menu, vars *VarSet, lang *Lang, ts *termState) int {
	stack := []navLevel{{menu: root}}
	cur := root

	var view *View
	var keep *Entry
	query := ""
	searchMode := false
	toast := ""
	dirty := true

	// 运行环境选择，如果已经指定了环境则跳过
	if len(vars.envList) > 0 && vars.current == "" {
		fmt.Print("\033[H\033[2J")
		envName, ok := readParamSelect(lang.t(LangKeyEnvPrompt), vars.envList, lang)
		if ok {
			vars.setCurrent(envName)
		} else if envName == "ESC" { // ESC 退出
			return 0
		}
	}

	for {
		if dirty {
			keep = currentEntry(view)
			view = BuildView(cur, vars, query, searchMode, keep)
			dirty = false
		}

		renderMenu(cur, view, lang, opts.DispCmd, vars, toast)
		toast = "" // 临时消息只显示一次

		key, err := readKey()
		if err != nil {
			fmt.Printf("\n%s%s%s\n", theme.Error, lang.tf(LangKeyKeyReaderr, err), theme.Reset)
			return 1
		}

		// ---------- 搜索模式优先消费按键 ----------
		if searchMode {
			switch key {
			case "ESC", "CTRLC":
				searchMode, query = false, ""
				dirty = true
			case "BACKSPACE":
				if r := []rune(query); len(r) > 0 {
					query = string(r[:len(r)-1])
					dirty = true
				}
			case "DELETE":
				query = ""
				dirty = true
			case "UP":
				view.MoveUp()
			case "DOWN":
				view.MoveDown()
			case "HOME":
				view.MoveHome()
			case "END":
				view.MoveEnd()
			case "TAB":
				view.NextGroup()
			case "ENTER":
				searchMode = false // 执行后退出搜索模式，回到常规视图
				dirty = true
				goto execute
			default:
				if isPrintableKey(key) {
					query += key
					dirty = true
				}
			}
			continue
		}

		// ---------- 常规模式 ----------
		switch key {
		case "q", "Q", "ESC":
			if len(stack) > 1 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if top.snap != nil {
					vars.Restore(top.snap) // !menu 子菜单退出：变量还原到进入前
				}
				cur = stack[len(stack)-1].menu
				keep = nil
				dirty = true
				continue
			}
			fmt.Printf("%s%s%s\n", theme.Dim, lang.t(LangKeyMenuExit), theme.Reset)
			return 0

		case "/":
			searchMode, query = true, ""
			dirty = true
			continue

		case "r":
			newRoot, newVars, err := LoadMenu(opts.MenuPath, lang.t(LangKeyMenuTitle), lang)
			if err != nil {
				toast = err.Error()
				continue
			}
			newVars.setLang(vars.builtins["lang"])
			// 保留用户在菜单里 $set 过的变量，以及已选中的运行环境
			carryOverUserVars(vars, newVars)
			if vars.current != "" && containsString(newVars.envList, vars.current) {
				newVars.setCurrent(vars.current)
			}
			root, vars = newRoot, newVars
			stack = []navLevel{{menu: root}}
			cur = root
			keep = nil
			dirty = true
			toast = lang.t(LangKeyMenuReloaded)
			continue

		case "TAB":
			view.NextGroup()
			continue
		case "UP":
			view.MoveUp()
			continue
		case "DOWN":
			view.MoveDown()
			continue
		case "HOME":
			view.MoveHome()
			continue
		case "END":
			view.MoveEnd()
			continue
		case "CTRLC":
			fmt.Printf("\n%s%s%s\n", theme.Dim, lang.t(LangKeyTermInterrupt), theme.Reset)
			return 130
		case "ENTER":
			// 落到下方统一处理
		default:
			continue
		}

	execute:
		e, ok := view.Current()
		if !ok {
			continue // 视图没有任何可选中项时安全返回，不会越界
		}

		switch e.Kind {
		case KindBack:
			if len(stack) > 1 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if top.snap != nil {
					vars.Restore(top.snap) // !menu 子菜单退出：变量还原到进入前
				}
				cur = stack[len(stack)-1].menu
				keep = nil
				dirty = true
			}
			continue

		case KindSubmenu:
			// !menu 子菜单：运行时惰性加载菜单文件。共享同一 VarSet（后加载覆盖同名变量），
			// 进入前拍快照、退出时整体还原，保证上级菜单定义的变量可恢复。
			if e.MenuFile != "" {
				if len(stack) >= maxNavDepth {
					toast = lang.tf(LangKeyErrMenuDepth, maxNavDepth)
					continue
				}
				sub, subVars, err := LoadMenu(e.MenuFile, e.Title, lang)
				if err != nil {
					toast = lang.tf(LangKeyErrMenuLoad, err.Error())
					continue
				}
				// 与静态子菜单一致，提供"← Back"首项；q/Esc 同样可返回
				sub.Entries = append([]Entry{{Kind: KindBack, Title: lang.t(LangKeyMenuBack)}}, sub.Entries...)
				snap := vars.Snapshot()
				vars.mergeDeclared(subVars)
				// 子菜单声明了 $environments、且当前所选环境不在其中（含尚未选择）时，
				// 先弹环境选择——:env 作用域变量的取值依赖所选环境，跳过选择的话
				// 子菜单里的 ${var} 会全部原样保留（与启动时的选择逻辑同一套交互）。
				// 选择器展示合并后的完整环境列表；ESC 放弃进入并还原变量合并。
				if len(subVars.envList) > 0 && !containsString(subVars.envList, vars.current) {
					fmt.Print("\033[H\033[2J")
					envName, ok := readParamSelect(lang.t(LangKeyEnvPrompt), vars.envList, lang)
					if !ok {
						vars.Restore(snap)
						dirty = true
						continue
					}
					vars.setCurrent(envName)
				}
				stack = append(stack, navLevel{menu: sub, snap: snap})
				cur = sub
				keep = nil
				dirty = true
				continue
			}
			// 动态菜单：进入前重新执行生成命令，保证数据实时。
			// 生成失败（未装 git、当前目录不是仓库等）只提示错误，仍然照常进入子菜单，
			// 让 !exec 下方缩进书写的静态项保持可用——否则一个失败的生成命令会把整个子菜单锁死。
			if err := MaterializeDyn(e, vars, lang); err != nil {
				toast = err.Error()
			}
			stack = append(stack, navLevel{menu: e.Sub})
			cur = e.Sub
			keep = nil
			dirty = true
			continue

		case KindCommand:
			// 继续往下执行
		default:
			continue
		}

		// 展开 ${变量} 与 {{占位符}}
		resolved, ok := ResolvePlaceholders(vars.ExpandVars(e.Cmd), vars, lang, true)
		if !ok {
			continue
		}

		// heredoc 块文本：同样展开变量与占位符（{{}} 会现场交互询问），随后经 stdin 传给命令
		stdinText := ""
		if e.Stdin != "" {
			s, ok := ResolveStdin(e.Stdin, vars, lang, true)
			if !ok {
				continue
			}
			stdinText = s
		}

		// $set / $unset：在菜单内修改变量，改完立即重建视图让 !if 生效
		if IsVarCommand(resolved) {
			msg, applied := ApplyVarCommand(resolved, vars, lang)
			toast = msg
			if applied {
				dirty = true
			}
			continue
		}

		// 高危命令确认
		if need, prompt := confirmPrompt(e, resolved, opts.ConfirmMode, lang); need {
			if !confirmDialog(prompt, lang) {
				toast = lang.t(LangKeyConfirmDeclined)
				continue
			}
		}

		// 执行命令前必须退出原始模式，把终端交给子进程
		ts.leaveRaw()
		restoreAlt := false
		if !opts.NoWait {
			ts.leaveAlt()
			restoreAlt = true
		}

		code := RunCommand(resolved, RunOptions{
			NoWait: opts.NoWait,
			Single: opts.Single,
			DryRun: opts.DryRun,
			Stdin:  stdinText,
		}, lang)

		if opts.Single {
			fmt.Printf("%s%s%s", theme.Dim, lang.t(LangKeyCmdSinglewait), theme.Reset)
			waitEnter()
			return code
		}

		if restoreAlt {
			ts.enterAlt()
		}
		if err := ts.enterRaw(); err != nil {
			fmt.Printf("%s%s%s\n", theme.Error, lang.tf(LangKeyTermRestorefail, err), theme.Reset)
			return 1 // 不再直接 os.Exit，交给 defer 还原终端
		}
		dirty = true
	}
}

// currentEntry 取出当前视图的选中项，用于重建视图时保持光标位置
func currentEntry(v *View) *Entry {
	if v == nil {
		return nil
	}
	e, _ := v.Current()
	return e
}

// carryOverUserVars 热重载时把用户在菜单里通过 $set 修改过的变量带到新变量集合中
func carryOverUserVars(old, fresh *VarSet) {
	for name := range old.userSet {
		if val, ok := old.GetVar(name); ok {
			_, _ = fresh.Set(name, val, ScopeAuto)
		} else {
			_, _ = fresh.Unset(name, ScopeAuto)
		}
	}
}

// isPrintableKey 判断按键是否应作为搜索关键字输入
func isPrintableKey(key string) bool {
	if key == "" {
		return false
	}
	switch key {
	case "UP", "DOWN", "LEFT", "RIGHT", "HOME", "END", "TAB", "ENTER", "ESC",
		"CTRLC", "BACKSPACE", "DELETE", "INSERT", "PGUP", "PGDN":
		return false
	}
	return true
}

// waitEnter 等待用户按下回车
func waitEnter() {
	var b [1]byte
	for {
		if _, err := os.Stdin.Read(b[:]); err != nil {
			return
		}
		if b[0] == '\r' || b[0] == '\n' {
			return
		}
	}
}
