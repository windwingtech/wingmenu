package main

import (
	"fmt"
	"regexp"
	"strings"
)

// theme 当前生效的配色主题，由 main 依据 .wing.conf 的 [theme] 段初始化
var theme = DefaultTheme()

// ========== 简易 Markdown -> ANSI ==========

var (
	reListProtectStar = regexp.MustCompile(`(?m)^\* `)
	reListProtectDash = regexp.MustCompile(`(?m)^- `)
	reCode            = regexp.MustCompile("`([^`]+)`")
	reUnderline       = regexp.MustCompile(`<u>(.*?)</u>`)
	reBold            = regexp.MustCompile(`\*\*(.+?)\*\*`)
	reItalic          = regexp.MustCompile(`(^|[^*])\*([^*]+?)\*([^*]|$)`)
	reH1              = regexp.MustCompile(`(?m)^#\s+(.*)$`)
	reH2              = regexp.MustCompile(`(?m)^##\s+(.*)$`)
	reH3              = regexp.MustCompile(`(?m)^###\s+(.*)$`)
)

// markdownToAnsi 把说明文本里的简易 markdown 渲染为 ANSI 着色文本
func markdownToAnsi(input string) string {
	s := input
	s = reListProtectStar.ReplaceAllString(s, "‹UL-STAR›")
	s = reListProtectDash.ReplaceAllString(s, "‹UL-DASH›")
	s = reCode.ReplaceAllString(s, theme.Item+"$1"+theme.Reset)
	s = reUnderline.ReplaceAllString(s, "\033[4m$1"+theme.Reset)
	s = reBold.ReplaceAllString(s, theme.Selected+"$1"+theme.Reset)
	s = reItalic.ReplaceAllString(s, "$1\033[3m$2"+theme.Reset+"$3")
	s = reH1.ReplaceAllString(s, theme.Group+"$1"+theme.Reset)
	s = reH2.ReplaceAllString(s, theme.Title+"$1"+theme.Reset)
	s = reH3.ReplaceAllString(s, theme.Selected+"$1"+theme.Reset)
	s = strings.ReplaceAll(s, "‹UL-STAR›", "  · ")
	s = strings.ReplaceAll(s, "‹UL-DASH›", "  · ")
	return s
}

// ========== 标题高亮 ==========

// highlightRunes 把模糊匹配命中的字符换成高亮色，未命中部分恢复 base 色。
// 参数 match 是 rune 下标，因此中文标题也能正确定位。
func highlightRunes(title string, match []int, base string) string {
	if len(match) == 0 {
		return title
	}
	marked := make(map[int]bool, len(match))
	for _, i := range match {
		marked[i] = true
	}
	var sb strings.Builder
	inMatch := false
	for i, r := range []rune(title) {
		switch {
		case marked[i] && !inMatch:
			sb.WriteString(theme.Match)
			inMatch = true
		case !marked[i] && inMatch:
			sb.WriteString(base)
			inMatch = false
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// ========== 菜单渲染 ==========

// renderMenu 依据视图渲染整个菜单界面。
// 渲染只读取 View，不再关心条件过滤与不可选中项的跳过逻辑。
func renderMenu(cur *Menu, v *View, lang *Lang, dispcmd string, vars *VarSet, toast string) {
	var b strings.Builder

	b.WriteString("\033[H\033[2J") // 清屏并归位光标
	b.WriteString(theme.Title + cur.displayTitle() + theme.Reset + "\n")
	b.WriteString("────────────────────────────────────────\n")

	for i, it := range v.Items() {
		e := it.Entry
		selected := v.HasSelectable() && i == v.Selected()

		switch e.Kind {
		case KindGroup:
			b.WriteString(fmt.Sprintf("%s【%s】%s\n", theme.Group, e.Title, theme.Reset))

		case KindSeparator:
			b.WriteString(theme.Dim + "  ------------------------" + theme.Reset + "\n")

		case KindBack:
			if selected {
				b.WriteString(theme.Selected + "> " + e.Title + theme.Reset + "\n")
			} else {
				b.WriteString(theme.Dim + "  " + e.Title + theme.Reset + "\n")
			}

		case KindSubmenu:
			// 动态菜单加 ⟳ 标记，提示进入时会重新执行生成命令
			suffix := " ▸"
			if e.IsDynamic() {
				suffix = " ⟳"
			}
			// 搜索模式下同样标出来源分组，便于区分同名项
			groupTag := ""
			base := theme.Item
			if selected {
				base = theme.Selected
			}
			if v.IsSearching() && it.Group != "" {
				groupTag = theme.Dim + "[" + it.Group + "] " + theme.Reset + base
			}
			line := renderEntryLine(it, selected, groupTag)
			b.WriteString(line + suffix + theme.Reset + "\n")

		default:
			// 需要确认的项加 ⚠ 标记，让高危命令在执行前就可见
			safety := ""
			if e.Confirm {
				safety = theme.Error + " ⚠" + theme.Reset
			}
			showCmd := ""
			if wantShowCmd(dispcmd, selected) {
				showCmd = theme.Dim + " | " + theme.Reset + vars.ExpandVars(e.Cmd)
			}
			base := theme.Item
			prefix := "  "
			if selected {
				base = theme.Selected
				prefix = "> "
			}
			groupTag := ""
			if v.IsSearching() && it.Group != "" {
				groupTag = theme.Dim + "[" + it.Group + "] " + theme.Reset + base
			}
			b.WriteString(base + prefix + groupTag +
				highlightRunes(it.Title, it.Match, base) + theme.Reset + safety + showCmd + "\n")
		}
	}

	// 搜索无结果时给出明确提示，而不是显示一个空菜单
	if v.IsSearching() && v.Matched() == 0 {
		b.WriteString("\n" + theme.Dim + lang.tf(LangKeySearchEmpty, v.Query()) + theme.Reset + "\n")
	}

	// 选中项的说明区
	if e, ok := v.Current(); ok && e.Desc != "" {
		b.WriteString("\n" + theme.Dim + lang.t(LangKeyMenuDescsep) + theme.Reset + "\n")
		b.WriteString(markdownToAnsi(e.Desc) + "\n")
	}

	// 底部：提示 / 搜索框 / 临时消息
	b.WriteString("\n")
	if v.IsSearching() {
		b.WriteString(theme.Title + lang.tf(LangKeySearchPrompt, "") + v.Query() + "▏" + theme.Reset)
		if v.Matched() > 0 {
			b.WriteString("  " + theme.Dim + lang.tf(LangKeySearchCount, v.Matched()) + theme.Reset)
		}
		b.WriteString("\n" + theme.Dim + lang.t(LangKeyMenuHintSrch) + theme.Reset + "\n")
	} else {
		b.WriteString(theme.Dim + lang.t(LangKeyMenuHint) + theme.Reset + "\n")
	}
	if toast != "" {
		b.WriteString(theme.Info + toast + theme.Reset + "\n")
	}

	fmt.Print(b.String())
}

// renderEntryLine 渲染普通/子菜单项的行内容（不含尾部标记与重置）
func renderEntryLine(it ViewItem, selected bool, groupTag string) string {
	base := theme.Item
	prefix := "  "
	if selected {
		base = theme.Selected
		prefix = "> "
	}
	return base + prefix + groupTag + highlightRunes(it.Title, it.Match, base)
}

// wantShowCmd 根据 dispcmd 设置判断是否显示命令串
func wantShowCmd(dispcmd string, selected bool) bool {
	switch dispcmd {
	case "full":
		return true
	case "selected":
		return selected
	default: // none 或其它取值
		return false
	}
}

// printList 以纯文本方式输出一行（非交互模式使用，不含任何着色）
func printList(format string, args ...interface{}) {
	fmt.Printf(format+"\n", args...)
}
