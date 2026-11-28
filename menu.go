package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ========== 菜单语法标记 ==========
const (
	syntaxDescPrefix  = "::"
	syntaxVarPrefix   = "$"
	syntaxGroupStart  = "["
	syntaxGroupEnd    = "]"
	syntaxSubmenuSuf  = ":"
	syntaxSepFullLine = "-"
	syntaxDirective   = "!"

	// syntaxHeredocOpen 多行文本块的起始标记：<<<TAG 行开启，仅含 TAG 的行结束。
	// 块内容在执行时通过标准输入传给该菜单项的命令（heredoc / here-string 语义）。
	syntaxHeredocOpen = "<<<"

	// directiveIf 条件显示；同时接受裸写 if（不带 !），更贴近直觉
	directiveIf = "if"
	// directiveConfirm 高危确认
	directiveConfirm = "confirm"
	// directiveInclude 片段导入
	directiveInclude = "include"
	// directiveExec 动态菜单
	directiveExec = "exec"

	// syntaxMenuDirective !menu 子菜单指令：写在命令位，形如 "进入项目管理 | !menu projectA.menu"
	syntaxMenuDirective = "!menu"

	// maxIncludeDepth 导入嵌套深度上限，防止异常的链式导入
	maxIncludeDepth = 8
	// maxNavDepth 菜单导航栈深度上限（含根菜单），防止 !menu 循环加载把栈撑爆
	maxNavDepth = 32
	// minSepWidth 分隔线最少减号数量，修正旧版把单个 "-" 也当分隔线的歧义
	minSepWidth = 3
)

// varDeclKeyRe 合法的变量声明左侧键：name 或 name:环境名
var varDeclKeyRe = regexp.MustCompile(`^([A-Za-z_\p{Han}][A-Za-z0-9_\p{Han}]*)(:[A-Za-z0-9_\p{Han}]+)?$`)

// EntryKind 菜单项类型
type EntryKind int

const (
	KindCommand   EntryKind = iota // 可执行的命令项
	KindSubmenu                    // 子菜单入口
	KindGroup                      // 分组标题（不可选中）
	KindSeparator                  // 分隔线（不可选中）
	KindBack                       // 返回上一级（子菜单首项）
)

// Entry 菜单项
type Entry struct {
	Kind     EntryKind
	Title    string
	Cmd      string
	Desc     string
	Sub      *Menu
	MenuFile string     // !menu 子菜单指令：要加载的菜单文件绝对路径（运行时惰性加载，Sub 为 nil）
	Cond     *Condition // nil 表示无条件显示
	Source   string     // 来源文件:行号，便于排错

	// 高危确认
	Confirm     bool   // 是否需要执行前确认
	ConfirmText string // 自定义确认文案，为空时用默认文案

	// heredoc 多行文本：执行时作为该命令的标准输入。
	// 来源有三种写法（解析阶段归并到同一个字段）：
	//   1. 项下方的 <<<TAG ... TAG 字面块
	//   2. 命令尾部的行内 here-string：cmd <<<${var} / cmd <<<{{名字}}
	//   3. 独立的 <<<${var} 行（附着到上一个菜单项）
	// 对 !exec 动态项则是"生成命令"的 stdin。
	// 值里允许保留 ${var} / {{占位符}} 原文，执行前由 ResolveStdin 展开。
	Stdin string

	// 动态菜单（!exec）
	DynCmd     string  // 生成菜单项的命令
	DynTmpl    string  // 选中后的执行模板，{item} 会被替换为该行文本
	dynBaseDir string  // !exec 项所在菜单文件目录：物化时解析模板里 !menu 的相对路径基准
	dynStatic  []Entry // 静态子项（物化时用到）
}

// Selectable 判断该项能否被选中（分组标题、分隔线、返回项之外的都可选中）
func (e *Entry) Selectable() bool {
	return e.Kind == KindCommand || e.Kind == KindSubmenu
}

// IsDynamic 是否为 !exec 动态菜单
func (e *Entry) IsDynamic() bool {
	return e.Kind == KindSubmenu && e.DynCmd != ""
}

// Menu 菜单
type Menu struct {
	Title       string
	DisplayPath string
	Entries     []Entry
}

// displayTitle 返回带完整路径的标题
func (m *Menu) displayTitle() string {
	if m.DisplayPath != "" {
		return m.DisplayPath
	}
	return m.Title
}

// ========== !include 片段导入（文本级展开） ==========
// 采用"文本级原地展开"而不是 AST 级合并，好处是导入内容天然继承当前的缩进上下文与
// lastEntry（说明行归属）语义，缩进块内也可以导入。

// expandIncludes 递归展开菜单文本中的 !include 指令
//
//	text     当前文件内容
//	baseDir  当前文件所在目录，用于解析相对路径
//	stack    已展开文件的绝对路径集合，用于循环/重复导入检测
//	depth    当前嵌套深度
func expandIncludes(text, baseDir string, stack []string, depth int, lang *Lang) string {
	var out []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		raw := scanner.Text()
		trimmed := strings.TrimSpace(raw)

		indentPrefix := raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
		if indentPrefix == "" {
			indentPrefix = ""
		}

		name, rest, ok := splitDirective(trimmed)
		if !ok || name != directiveInclude {
			out = append(out, raw)
			continue
		}

		pattern := strings.TrimSpace(os.ExpandEnv(rest))
		if pattern == "" {
			fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrInclude, raw, "缺少路径"))
			continue
		}
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(baseDir, pattern)
		}

		var files []string
		if strings.ContainsAny(pattern, "*?[") {
			matched, err := filepath.Glob(pattern)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrInclude, pattern, err))
				continue
			}
			sort.Strings(matched) // glob 结果排序，保证菜单顺序稳定可复现
			files = matched
		} else {
			files = []string{pattern}
		}

		if len(files) == 0 {
			fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrInclude, pattern, "没有匹配到文件"))
			continue
		}

		for _, f := range files {
			abs, err := filepath.Abs(f)
			if err != nil {
				abs = f
			}
			if containsString(stack, abs) {
				fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrIncludeLoop, abs))
				continue
			}
			if depth >= maxIncludeDepth {
				fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrInclude, abs, "嵌套层级过深"))
				continue
			}
			data, err := os.ReadFile(abs)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrInclude, abs, err))
				continue
			}
			sub := expandIncludes(string(data), filepath.Dir(abs), append(stack, abs), depth+1, lang)

			// 让导入内容对齐到 !include 指令所在缩进，从而支持在子菜单块内导入
			for _, line := range strings.Split(sub, "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				out = append(out, indentPrefix+line)
			}
		}
	}
	return strings.Join(out, "\n")
}

// containsString 判断切片中是否存在与 s 相等的元素。
//
// 列表元素允许两种写法："name" 或 "name | 说明"（$environments 的选项常带中文说明，
// 例如 dev | 开发环境）。因此比较时只看 "|" 之前的名字部分，"|" 之后一律当作说明文字忽略，
// 这样 containsString(envList, "dev") 对 "dev | 开发环境" 也能命中。
// 复用的是 stripNote，保证"识别名字"的规则和选项选择器返回值的规则完全一致。
// （另有一个调用点传入的是绝对路径，而 | 在 Windows / POSIX 路径里都不是合法字符，不受影响。）
func containsString(list []string, s string) bool {
	target := strings.TrimSpace(s)
	for _, it := range list {
		if stripNote(it) == target {
			return true
		}
	}
	return false
}

// splitDirective 拆分指令行，返回 (指令名, 参数, 是否是指令行)
func splitDirective(line string) (string, string, bool) {
	// 形如 !if / !confirm / !include / !exec
	if strings.HasPrefix(line, syntaxDirective) && len(line) > 1 {
		rest := line[1:]
		idx := strings.IndexAny(rest, " \t")
		if idx < 0 {
			return strings.ToLower(rest), "", true
		}
		return strings.ToLower(rest[:idx]), strings.TrimSpace(rest[idx+1:]), true
	}
	// 裸写 if（不带 !），要求整行不是菜单项也不含管道符
	if isBareIfLine(line) {
		rest := strings.TrimSpace(strings.TrimPrefix(line, directiveIf))
		return directiveIf, rest, true
	}
	return "", "", false
}

// isBareIfLine 判断是否为裸写 if 条件行
func isBareIfLine(line string) bool {
	if line != directiveIf && !strings.HasPrefix(line, directiveIf+" ") && !strings.HasPrefix(line, directiveIf+"\t") {
		return false
	}
	// 菜单项必须含 "|"，这里把 "||" 排除后再判断，避免把条件里的 || 误判为菜单项分隔
	probe := strings.ReplaceAll(line, "||", "")
	return !strings.Contains(probe, "|")
}

// isDescLine 判断是否为 ":: 说明" 行
func isDescLine(line string) bool {
	if !strings.HasPrefix(line, syntaxDescPrefix) {
		return false
	}
	return len(line) == 2 || line[2] == ' ' || line[2] == '\t'
}

// isSeparatorLine 判断是否为分隔线：整行全为减号且长度达到下限
func isSeparatorLine(line string) bool {
	if len(line) < minSepWidth {
		return false
	}
	return strings.Trim(line, syntaxSepFullLine) == ""
}

// ========== heredoc 多行文本块 ==========
// 两种块共享同一套"起始行 ... 仅含 TAG 的结束行"结构：
//
//	菜单项块：  <<<TAG            内容成为上一个菜单项的 stdin
//	多行变量：  $name << TAG      内容成为变量值（支持 $name:环境 << TAG）
//
// 块内容必须原样保留（代码里的 #、|、:: 都不能误解析），因此在两遍正式扫描之前
// 先由 heredocScan 把内容摘出来：掩码文本保留起始行、删去内容行，正式扫描
// 永远看不到块内部，自然不存在误解析；起始行按文档顺序保留，两遍扫描各自按序消费。

// varHeredocRe 匹配多行变量声明的起始行：$name << TAG 或 $name:环境 << TAG。
// 锚定 ^...$ 且键部分不允许空格/等号/竖线，保证 "$动作 | 命令 << X" 这类菜单项不会被误判。
var varHeredocRe = regexp.MustCompile(`^\$([A-Za-z_\p{Han}][A-Za-z0-9_\p{Han}]*)(?::([A-Za-z0-9_\p{Han}]+))?[ \t]*<<[ \t]*(\S+)$`)

// hereStringRe 匹配命令尾部的行内 here-string 标记：cmd <<<${变量} 或 cmd <<<{{占位符}}。
// 只认这两种引用形式，避免把恰好以 <<< 结尾的普通命令（如 echo <<<PY）误切。
var hereStringRe = regexp.MustCompile(`\s*<<<(\$\{[^}]+\}|\{\{[^}]+\}\})\s*$`)

// itemBlock 菜单项级 heredoc 块
type itemBlock struct {
	tag  string
	text string
}

// varBlock 多行变量声明块
type varBlock struct {
	name string
	env  string
	text string
}

// heredocScan 逐行扫描菜单文本，摘出全部 heredoc 块内容。
//
// 返回值：
//   - 掩码文本：保留所有起始行（$name << TAG / <<<TAG / <<<${var}），删去块内容行
//   - itemBlocks：菜单项块，按文档顺序（与掩码文本中 <<<TAG 起始行一一对应）
//   - varBlocks：变量块，按文档顺序（与掩码文本中 $name << TAG 起始行一一对应）
//
// dedent 规则：起始行自身的缩进前缀会从块内每行剥离（有则剥、无则留），
// 使子菜单内书写的代码不被菜单缩进污染——这对 Python 这类缩进敏感的语言至关重要。
func heredocScan(text string, lang *Lang) (string, []itemBlock, []varBlock) {
	lines := strings.Split(text, "\n")
	var out []string
	var items []itemBlock
	var vblocks []varBlock

	for i := 0; i < len(lines); i++ {
		raw := strings.TrimRight(lines[i], "\r") // 统一换行符，CRLF 文件也能正确取块
		trimmed := strings.TrimSpace(raw)

		// ---- 多行变量：$name << TAG（先于 <<< 判断，且显式排除 <<<）----
		if !strings.Contains(trimmed, syntaxHeredocOpen) {
			if m := varHeredocRe.FindStringSubmatch(trimmed); m != nil {
				body, end, ok := captureUntil(lines, i+1, m[3])
				if !ok {
					// 未闭合：报错并连起始行一起丢弃，避免两遍扫描的顺序错位
					fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrHeredoc, m[3]))
					continue
				}
				vblocks = append(vblocks, varBlock{name: m[1], env: m[2], text: dedentBlock(body, leadingWS(raw))})
				out = append(out, trimmed) // 起始行保留，第一遍扫描按序消费
				i = end
				continue
			}
		}

		// ---- 菜单项块 / here-string 起始行：<<<TAG 或 <<<${var} ----
		if strings.HasPrefix(trimmed, syntaxHeredocOpen) {
			tag := strings.TrimSpace(strings.TrimPrefix(trimmed, syntaxHeredocOpen))
			switch {
			case strings.HasPrefix(tag, "${") || strings.HasPrefix(tag, "{{"):
				// here-string 引用式：不捕获内容，原样保留，第二遍扫描把它挂到上一项的 stdin
				out = append(out, raw)
				continue
			case tag != "" && !strings.ContainsAny(tag, " \t"):
				// 字面块：结束行按 TrimSpace 后精确等于 TAG 判定
				body, end, ok := captureUntil(lines, i+1, tag)
				if !ok {
					fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrHeredoc, tag))
					continue // 同上：未闭合连起始行一起丢弃
				}
				items = append(items, itemBlock{tag: tag, text: dedentBlock(body, leadingWS(raw))})
				out = append(out, trimmed)
				i = end
				continue
			}
			// "<<<" 后没有合法标签：原样保留，第二遍扫描按坏行报错
		}

		out = append(out, raw)
	}
	return strings.Join(out, "\n"), items, vblocks
}

// captureUntil 从 lines[from] 开始原样收集，直到遇到 TrimSpace 后仅含 tag 的行为止。
// 返回 (块内容行, 结束行下标, 是否找到结束行)。
func captureUntil(lines []string, from int, tag string) ([]string, int, bool) {
	var body []string
	for j := from; j < len(lines); j++ {
		l := strings.TrimRight(lines[j], "\r")
		if strings.TrimSpace(l) == tag {
			return body, j, true
		}
		body = append(body, l)
	}
	return nil, 0, false
}

// leadingWS 取行首的空白前缀（空格与制表符）
func leadingWS(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}

// dedentBlock 把 indent 前缀从块内每行剥掉（没有该前缀的行原样保留），空行自然保持为空
func dedentBlock(body []string, indent string) string {
	if indent == "" {
		return strings.Join(body, "\n")
	}
	out := make([]string, len(body))
	for i, l := range body {
		out[i] = strings.TrimPrefix(l, indent)
	}
	return strings.Join(out, "\n")
}

// ========== 菜单解析 ==========

// LoadMenu 读取菜单文件（含 !include 展开）并解析为菜单树
func LoadMenu(path, title string, lang *Lang) (*Menu, *VarSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("%s", lang.tf(LangKeyErrConfig, path))
	}
	abs, dir := resolveMenuFilePath(path)
	text := expandIncludes(string(data), dir, []string{abs}, 0, lang)
	root, vars := ParseMenu(text, title, dir, lang)
	if len(root.Entries) == 0 {
		return nil, nil, fmt.Errorf("%s", lang.tf(LangKeyErrNoitems, path))
	}
	if t, ok := vars.GetVar("title"); ok {
		root.Title = t
	}
	return root, vars, nil
}

// ParseMenu 解析菜单文本：先摘出 heredoc 块，第一遍收集变量声明，第二遍构建菜单树。
// baseDir 是菜单文件所在目录，!menu 子菜单指令的相对路径以它为基准解析。
func ParseMenu(text, title, baseDir string, lang *Lang) (*Menu, *VarSet) {
	vars := newVarSet()

	// ---- 第零遍：摘出 heredoc 块，块内容不再参与后续任何解析 ----
	// itemIdx/varIdx 与掩码文本中的起始行按文档顺序一一对应，两遍扫描各自按序消费
	text, itemBlocks, varBlocks := heredocScan(text, lang)
	itemIdx, varIdx := 0, 0

	// ---- 第一遍：变量声明 ----
	pre := bufio.NewScanner(strings.NewReader(text))
	pre.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for pre.Scan() {
		line := strings.TrimSpace(pre.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, syntaxVarPrefix) {
			continue
		}
		// 多行变量块起始行：$name << TAG，块内容已在第零遍摘出，这里按序消费
		if m := varHeredocRe.FindStringSubmatch(line); m != nil {
			if varIdx < len(varBlocks) {
				b := varBlocks[varIdx]
				varIdx++
				if b.env != "" {
					if vars.envVars[b.env] == nil {
						vars.envVars[b.env] = map[string]string{}
					}
					vars.envVars[b.env][b.name] = b.text
				} else {
					vars.global[b.name] = b.text
				}
			}
			continue
		}
		rest := strings.TrimPrefix(line, syntaxVarPrefix)
		eq := strings.Index(rest, "=")
		if eq <= 0 {
			continue
		}
		// 等号必须出现在第一个 "|" 之前才是变量声明；
		// 形如 "$动作 | 命令" 的行是菜单项（命令串里常带管道），必须排除。
		// 注意不能一概跳过含 "|" 的行：$environments = "dev | 开发环境, ..." 的选项说明同样含 "|"。
		if pipe := strings.Index(line, "|"); pipe >= 0 && pipe < len(syntaxVarPrefix)+eq {
			continue
		}
		key := strings.TrimSpace(rest[:eq])
		if key != "environments" && !varDeclKeyRe.MatchString(key) {
			continue // 非法变量名，跳过（例如误写的 $set 行）
		}
		parseVarDecl(line, vars)
	}

	// ---- 第二遍：构建菜单树 ----
	root := &Menu{Title: title}
	stack := []frameT{{indent: -1, menu: root}}

	var lastEntry *Entry
	var pendingCond *Condition
	var pendingConfirm bool
	var pendingConfirmText string
	lineNo := 0

	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		lineNo++
		raw := scanner.Text()
		indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
		line := strings.TrimSpace(raw)

		// 说明行：追加到上一个菜单项
		if isDescLine(line) {
			if lastEntry != nil {
				desc := strings.TrimSpace(strings.TrimPrefix(line, syntaxDescPrefix))
				if lastEntry.Desc != "" {
					lastEntry.Desc += "\n"
				}
				lastEntry.Desc += desc
			}
			continue
		}

		// heredoc 起始行：块内容行已在第零遍摘除，这里只会遇到起始行本身
		if strings.HasPrefix(line, syntaxHeredocOpen) {
			tag := strings.TrimSpace(strings.TrimPrefix(line, syntaxHeredocOpen))
			switch {
			case strings.HasPrefix(tag, "${") || strings.HasPrefix(tag, "{{"):
				// here-string：stdin 取自变量/占位符，执行前由 ResolveStdin 展开
				if lastEntry != nil {
					lastEntry.Stdin = tag
				}
			case tag != "" && !strings.ContainsAny(tag, " \t") && itemIdx < len(itemBlocks):
				// 字面块：按文档顺序取回第零遍摘出的内容，挂到上一个菜单项
				if lastEntry != nil {
					lastEntry.Stdin = itemBlocks[itemIdx].text
				}
				itemIdx++
			default:
				fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrBadline, line))
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// 缩进回退必须先于指令处理：!exec 会压入一个以其缩进为界的子菜单帧，
		// 若下一条同缩进的指令不先回退，就会错手追加进上一条 !exec 的子菜单里
		// （表现为多条平级 !exec 只有第一条显示在上级菜单）。
		for len(stack) > 1 && indent <= stack[len(stack)-1].indent {
			stack = stack[:len(stack)-1]
		}

		// ---- 指令行 ----
		if name, rest, ok := splitDirective(line); ok {
			switch name {
			case directiveInclude:
				// 已在 expandIncludes 阶段展开；走到这里说明是缩进块内的残留或写法有误
				fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrBadline, line))
			case directiveIf:
				if c := ParseCondition(rest); c != nil {
					if err := c.Err(); err != nil {
						fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrCond, rest, err))
					}
					pendingCond = c
				}
			case directiveConfirm:
				pendingConfirm = true
				pendingConfirmText = rest
			case directiveExec:
				handleDynExecEntry(line, rest, indent, &stack, &lastEntry, baseDir, lang)
			default:
				fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrBadline, line))
			}
			continue
		}

		curF := &stack[len(stack)-1]
		cur := curF.menu

		switch {
		case strings.HasPrefix(line, syntaxVarPrefix):
			// 变量声明已在第一遍处理，这里跳过
			continue

		case isSeparatorLine(line):
			cur.Entries = append(cur.Entries, Entry{Kind: KindSeparator, Source: sourceOf(lineNo)})
			lastEntry = nil

		case strings.HasPrefix(line, syntaxGroupStart) && strings.HasSuffix(line, syntaxGroupEnd):
			curF.group = strings.TrimSpace(line[1 : len(line)-1])
			cur.Entries = append(cur.Entries, Entry{Kind: KindGroup, Title: curF.group, Source: sourceOf(lineNo)})
			lastEntry = nil

		case !strings.Contains(line, "|") && strings.HasSuffix(line, syntaxSubmenuSuf):
			name := strings.TrimSpace(strings.TrimSuffix(line, syntaxSubmenuSuf))
			sub := &Menu{
				Title:       name,
				DisplayPath: subPath(cur.DisplayPath, curF.group, name),
				Entries:     []Entry{{Kind: KindBack, Title: lang.t(LangKeyMenuBack)}},
			}
			cur.Entries = append(cur.Entries, Entry{
				Kind: KindSubmenu, Title: name, Sub: sub,
				Cond: pendingCond, Confirm: pendingConfirm, ConfirmText: pendingConfirmText,
				Source: sourceOf(lineNo),
			})
			pendingCond, pendingConfirm, pendingConfirmText = nil, false, ""
			stack = append(stack, frameT{indent: indent, menu: sub})
			lastEntry = nil

		default:
			parts := strings.SplitN(line, "|", 2)
			if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" {
				fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrBadline, line))
				continue
			}
			cmd := strings.TrimSpace(parts[1])
			// !menu 子菜单指令：命令位写 "!menu <file>"，运行时惰性加载该文件作为子菜单。
			// 路径相对当前菜单文件所在目录；此时即转为绝对路径存住（只做 Join，不读文件，
			// 惰性加载的收益不受影响）。与 !exec 一样属于 KindSubmenu，但 Sub 为 nil。
			if strings.HasPrefix(cmd, syntaxMenuDirective) {
				file := strings.Trim(strings.TrimSpace(strings.TrimPrefix(cmd, syntaxMenuDirective)), "\"")
				if file == "" {
					fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrBadline, line))
					continue
				}
				cur.Entries = append(cur.Entries, Entry{
					Kind:        KindSubmenu,
					Title:       strings.TrimSpace(parts[0]),
					Cmd:         cmd, // 保留原文，--print 可见
					MenuFile:    resolveSubFile(file, baseDir),
					Cond:        pendingCond,
					Confirm:     pendingConfirm,
					ConfirmText: pendingConfirmText,
					Source:      sourceOf(lineNo),
				})
				pendingCond, pendingConfirm, pendingConfirmText = nil, false, ""
				lastEntry = nil
				continue
			}
			// 行内 here-string：cmd <<<${var} / cmd <<<{{名字}} → 尾部标记转为该项的 stdin。
			// 在解析期拆开而不是留给 shell，因为 cmd.exe / sh 都不认识 <<< 这个记号。
			stdinRef := ""
			if m := hereStringRe.FindStringSubmatch(cmd); m != nil {
				stdinRef = m[1]
				cmd = strings.TrimSpace(strings.TrimSuffix(cmd, m[0]))
			}
			cur.Entries = append(cur.Entries, Entry{
				Kind:        KindCommand,
				Title:       strings.TrimSpace(parts[0]),
				Cmd:         cmd,
				Stdin:       stdinRef,
				Cond:        pendingCond,
				Confirm:     pendingConfirm,
				ConfirmText: pendingConfirmText,
				Source:      sourceOf(lineNo),
			})
			pendingCond, pendingConfirm, pendingConfirmText = nil, false, ""
			lastEntry = &cur.Entries[len(cur.Entries)-1]
		}
	}
	return root, vars
}

// resolveSubFile 把 !menu 的菜单文件路径解析为绝对路径：
// 相对路径以 baseDir（!menu 所在菜单文件的目录）为基准，与 !include 语义一致。
// 只做路径拼接、不读文件，保证 !menu 的惰性加载语义。baseDir 为空时以当前工作目录为基准。
func resolveSubFile(file, baseDir string) string {
	if filepath.IsAbs(file) {
		return file
	}
	if baseDir != "" {
		return filepath.Join(baseDir, file)
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return file
	}
	return abs
}

// sourceOf 生成来源标记，便于定位配置问题
func sourceOf(lineNo int) string {
	return fmt.Sprintf("line:%d", lineNo)
}

// handleDynExecEntry 处理 !exec 动态菜单指令
//
// 语法：!exec <菜单标题> | <生成菜单项的命令> [| <执行模板，用 {item} 代表被选中的那一行>]
// 例：  !exec 切换Git分支 | git branch --format='%(refname:short)' | git checkout {item}
// baseDir 是 !exec 所在菜单文件的目录，物化时解析模板里 !menu 的相对路径要用
func handleDynExecEntry(line, rest string, indent int, stack *[]frameT, lastEntry **Entry, baseDir string, lang *Lang) {
	parts := strings.SplitN(rest, "|", 3)
	if len(parts) < 2 {
		fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrBadline, line))
		return
	}
	dynTitle := strings.TrimSpace(parts[0])
	genCmd := strings.TrimSpace(parts[1])
	tmpl := "{item}"
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		tmpl = strings.TrimSpace(parts[2])
	}
	if dynTitle == "" || genCmd == "" {
		fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyErrBadline, line))
		return
	}

	s := *stack
	curF := &s[len(s)-1]
	cur := curF.menu
	sub := &Menu{
		Title:       dynTitle,
		DisplayPath: subPath(cur.DisplayPath, curF.group, dynTitle),
		Entries:     []Entry{{Kind: KindBack, Title: lang.t(LangKeyMenuBack)}},
	}
	cur.Entries = append(cur.Entries, Entry{
		Kind: KindSubmenu, Title: dynTitle, Sub: sub,
		DynCmd: genCmd, DynTmpl: tmpl, dynBaseDir: baseDir,
	})
	*stack = append(s, frameT{indent: indent, menu: sub})
	// lastEntry 指向动态项本身：紧随其后的 <<<TAG 字面块会成为"生成命令"的 stdin
	// （例如用一段 Python 脚本的输出来生成菜单项）。
	*lastEntry = &cur.Entries[len(cur.Entries)-1]
}

// frameT 菜单层级栈的一帧（提到包级是为了让 handleDynExecEntry 可复用）
type frameT struct {
	indent int
	menu   *Menu
	group  string
}

// MaterializeDyn 物化 !exec 动态菜单：执行生成命令并填充子菜单项。
// 每次进入该子菜单都会重新生成，因此可用于拉取 git 分支、容器列表等实时数据。
func MaterializeDyn(e *Entry, vars *VarSet, lang *Lang) error {
	if !e.IsDynamic() {
		return nil
	}
	gen := vars.ExpandVars(e.DynCmd)
	// 动态项的 heredoc 块（若有）作为生成命令的 stdin；{{占位符}} 在此处按非交互方式解析，
	// 缺值直接报错返回（物化阶段不能用交互输入打断 TUI 的绘制）
	genStdin := ""
	if e.Stdin != "" {
		s, ok := ResolveStdin(e.Stdin, vars, lang, false)
		if !ok {
			return fmt.Errorf("%s", lang.t(LangKeyErrDynStdin))
		}
		genStdin = s
	}
	out, err := captureCommand(gen, genStdin)
	if err != nil {
		return fmt.Errorf("%s", lang.tf(LangKeyErrDynExec, err))
	}

	var dynamic []Entry
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		item := strings.TrimSpace(line)
		if item == "" {
			continue
		}
		cmd := strings.ReplaceAll(e.DynTmpl, "{item}", item)
		// 模板写成 "!menu <file>"（file 可含 {item}）时，生成的行是子菜单入口而不是
		// shell 命令。!menu 只在文件文本解析层识别，物化结果绕过了那一层，必须在这里
		// 补识别——否则 "!menu C:\xxx" 会被原样交给 shell，报"不是内部或外部命令"。
		// 生成的入口项与静态 !menu 项走同一条路：进入时惰性加载、快照还原变量。
		if strings.HasPrefix(cmd, syntaxMenuDirective) {
			if file := strings.Trim(strings.TrimSpace(strings.TrimPrefix(cmd, syntaxMenuDirective)), "\""); file != "" {
				dynamic = append(dynamic, Entry{
					Kind:     KindSubmenu,
					Title:    item,
					Cmd:      cmd, // 保留原文，--print 可见
					MenuFile: resolveSubFile(file, e.dynBaseDir),
				})
				continue
			}
		}
		dynamic = append(dynamic, Entry{
			Kind:  KindCommand,
			Title: item,
			Cmd:   cmd,
		})
	}
	if len(dynamic) == 0 {
		return fmt.Errorf("%s", lang.tf(LangKeyErrDynEmpty, e.DynCmd))
	}

	sub := e.Sub
	if sub == nil || len(sub.Entries) == 0 {
		return fmt.Errorf("%s", lang.tf(LangKeyErrDynEmpty, e.DynCmd))
	}
	// 首次物化时把静态子项（!exec 下方缩进书写的固定项）快照下来
	if e.dynStatic == nil {
		e.dynStatic = append([]Entry{}, sub.Entries[1:]...)
	}
	merged := make([]Entry, 0, 1+len(dynamic)+len(e.dynStatic))
	merged = append(merged, sub.Entries[0]) // 返回项
	merged = append(merged, dynamic...)
	merged = append(merged, e.dynStatic...)
	sub.Entries = merged
	return nil
}

// subPath 拼接子菜单的完整显示路径
func subPath(parent, group, name string) string {
	var parts []string
	if parent != "" {
		parts = append(parts, parent)
	}
	if group != "" {
		parts = append(parts, group)
	}
	parts = append(parts, name)
	return strings.Join(parts, " / ")
}
