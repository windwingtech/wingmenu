package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ========== 非交互模式 ==========
// 供脚本 / CI / 其它程序调用，全程不进入 TUI、不设置终端原始模式、不输出任何 ANSI 转义。
//
//	wingmenu --list                   列出全部可执行项（受 !if 条件过滤）
//	wingmenu --print "系统工具/Git状态"  打印该项将执行的命令（保留 {{占位符}}）
//	wingmenu --exec  "系统工具/Git状态"  直接执行该项，退出码透传
//	wingmenu --exec 3 --dry-run       只打印不执行
//	wingmenu --ctx prod --env k=v ... 指定运行环境与变量

// CLIItem 扁平化后的菜单项
type CLIItem struct {
	Path  string // 形如 a/b/c，去掉分组标题以便脚本引用
	Entry *Entry
}

// walkMenu 递归收集可执行的菜单项
func walkMenu(m *Menu, env *condEnv, path []string, out *[]CLIItem) {
	if m == nil {
		return
	}
	for i := range m.Entries {
		e := &m.Entries[i]
		if !e.Selectable() {
			continue
		}
		if !e.Cond.Eval(env) {
			continue
		}
		if e.Kind == KindSubmenu {
			if e.MenuFile != "" {
				// !menu 入口项：内容取决于运行时加载的文件，无法静态枚举；
				// 入口本身仍然列出，便于 --list 看到有哪些可进入的子菜单
				*out = append(*out, CLIItem{Path: strings.Join(append(path, e.Title), "/"), Entry: e})
				continue
			}
			// !exec 动态生成的项要执行生成命令才知道内容，无法静态枚举；
			// 但它下方缩进书写的静态项是确定的，继续递归收集，保证这些静态项同样能被
			// --list / --print / --exec 使用（与交互模式"生成失败也不影响静态项"保持一致）
			walkMenu(e.Sub, env, append(path, e.Title), out)
			continue
		}
		*out = append(*out, CLIItem{Path: strings.Join(append(path, e.Title), "/"), Entry: e})
	}
}

// normalizeSelector 归一化选择器：去空白、转小写，使 "系统工具 / Git状态" 与 "系统工具/Git状态" 等价
func normalizeSelector(s string) string {
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\\", "/")
	return strings.ToLower(s)
}

// resolveCLIItem 解析选择器：完整路径 > 唯一后缀 > 唯一子串 > 序号
func resolveCLIItem(items []CLIItem, sel string, lang *Lang) (*CLIItem, error) {
	target := normalizeSelector(sel)

	// 1) 完整路径
	var exact []CLIItem
	for _, it := range items {
		if normalizeSelector(it.Path) == target {
			exact = append(exact, it)
		}
	}
	if len(exact) == 1 {
		return &exact[0], nil
	}
	if len(exact) > 1 {
		return nil, ambiguousErr(exact, sel, lang)
	}

	// 2) 唯一后缀（"Git状态" 匹配 "开发工具/Git状态"）
	var suffix []CLIItem
	for _, it := range items {
		np := normalizeSelector(it.Path)
		if strings.HasSuffix(np, "/"+target) {
			suffix = append(suffix, it)
		}
	}
	if len(suffix) == 1 {
		return &suffix[0], nil
	}
	if len(suffix) > 1 {
		return nil, ambiguousErr(suffix, sel, lang)
	}

	// 3) 唯一子串
	var sub []CLIItem
	for _, it := range items {
		if strings.Contains(normalizeSelector(it.Path), target) {
			sub = append(sub, it)
		}
	}
	if len(sub) == 1 {
		return &sub[0], nil
	}
	if len(sub) > 1 {
		return nil, ambiguousErr(sub, sel, lang)
	}

	// 4) 序号（对应 --list 的输出顺序，从 1 开始）
	if n, err := strconv.Atoi(strings.TrimSpace(sel)); err == nil {
		if n >= 1 && n <= len(items) {
			return &items[n-1], nil
		}
	}
	return nil, fmt.Errorf("%s", lang.tf(LangKeyCLINotFound, sel))
}

// ambiguousErr 构造歧义错误，并列出候选
func ambiguousErr(cands []CLIItem, sel string, lang *Lang) error {
	var sb strings.Builder
	sb.WriteString(lang.tf(LangKeyCLIAmbiguous, sel))
	for _, c := range cands {
		sb.WriteString("\n  " + c.Path)
	}
	return fmt.Errorf("%s", sb.String())
}

// printAvailable 打印全部可用项，便于用户纠正选择器
func printAvailable(items []CLIItem, lang *Lang) {
	fmt.Fprintln(os.Stderr, lang.t(LangKeyCLIAvailable))
	for _, it := range items {
		fmt.Fprintln(os.Stderr, "  "+it.Path)
	}
}

// runCLI 执行非交互模式，返回进程退出码
func runCLI(opts *Options, root *Menu, vars *VarSet, lang *Lang) int {
	env := &condEnv{vars: vars}
	var items []CLIItem
	walkMenu(root, env, nil, &items)

	if len(items) == 0 {
		fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrNoitems, opts.MenuPath))
		return 1
	}

	// 纯列举（--dry-run 单独使用时附带打印命令，便于审查将要执行的内容）
	if opts.List || (opts.DryRun && opts.Print == "" && opts.Exec == "") {
		for _, it := range items {
			if opts.DryRun {
				fmt.Printf("%s\t%s\n", it.Path, vars.ExpandVars(it.Entry.Cmd))
				continue
			}
			fmt.Println(it.Path)
		}
		return 0
	}

	sel := opts.Exec
	if sel == "" {
		sel = opts.Print
	}
	item, err := resolveCLIItem(items, sel, lang)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err.Error())
		printAvailable(items, lang)
		return 1
	}

	// 先展开 ${变量}
	cmdStr := vars.ExpandVars(item.Entry.Cmd)

	// --print 是展示用途：保留 {{占位符}} 原样，让使用者看到还缺哪些参数
	if opts.Exec == "" || opts.DryRun {
		if opts.Exec == "" {
			fmt.Println(cmdStr)
			// heredoc 项附带上块原文，便于核对将要传给程序的内容
			printStdinBlock(item.Entry.Stdin)
			return 0
		}
		// --exec --dry-run：尽量把占位符也解析出来，失败则回退展示原串
		if resolved, ok := ResolvePlaceholders(cmdStr, vars, lang, false); ok {
			fmt.Printf("%s%s%s\n", theme.Dim, lang.tf(LangKeyCmdDryrun, resolved), theme.Reset)
			if s, ok := ResolveStdin(item.Entry.Stdin, vars, lang, false); ok {
				printStdinBlock(s)
			} else {
				printStdinBlock(item.Entry.Stdin)
			}
			return 0
		}
		fmt.Println(cmdStr)
		return 0
	}

	// --exec：真实执行
	// !menu 子菜单项只在交互模式有意义（切换视图、变量快照还原），非交互下明确拒绝
	if item.Entry.MenuFile != "" {
		fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrCLIMenu, item.Path))
		return 1
	}
	resolved, ok := ResolvePlaceholders(cmdStr, vars, lang, false)
	if !ok {
		return 1
	}

	// heredoc 块文本按同一套语义解析；缺值时与命令串一样按失败处理
	stdinText := ""
	if item.Entry.Stdin != "" {
		s, ok := ResolveStdin(item.Entry.Stdin, vars, lang, false)
		if !ok {
			return 1
		}
		stdinText = s
	}

	// 非交互模式同样遵守高危确认策略：无人在场时一律拒绝执行，避免脚本静默跑高危命令
	if need, prompt := confirmPrompt(item.Entry, resolved, opts.ConfirmMode, lang); need {
		if opts.Force {
			fmt.Fprintf(os.Stderr, "%s\n", prompt)
		} else {
			fmt.Fprintf(os.Stderr, "%s\n%s\n", prompt, lang.t(LangKeyCLIBlocked))
			return 3
		}
	}

	return RunCommand(resolved, RunOptions{NoWait: opts.NoWait, Single: true, Quiet: true, Stdin: stdinText}, lang)
}
