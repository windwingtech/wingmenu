package main

import (
	"sort"
	"strings"
)

// ========== 可见项视图 ==========
// 这是本次重构的核心抽象。旧实现把"跳过分组标题/分隔线"的判断散落在
// moveUp / moveDown / moveHome / moveEnd / jumpNextGroup / renderMenu / 回车分支 共 5 处，
// 一旦加入 !if 条件过滤导致可见项运行时变化，这些分散逻辑必然出错。
// 现在导航与渲染都只面对 View，过滤、分组隐藏、分隔线收敛、选中态保持全部收敛在这里。

// ViewItem 视图中的一个可见项
type ViewItem struct {
	Index int    // 在 Menu.Entries 中的下标
	Entry *Entry // 原始菜单项
	Title string // 已展开 ${变量} 的显示标题
	Group string // 该项所属分组名（搜索模式下作为来源标识）
	Match []int  // 模糊匹配命中的 rune 下标，用于高亮
}

// View 可见项视图
type View struct {
	menu    *Menu
	items   []ViewItem
	sel     int  // items 中的选中下标
	hasSel  bool // 是否存在可选中项
	search  bool // 是否处于搜索模式
	query   string
	matched int // 搜索模式下的命中数
}

// BuildView 构建视图。
//
//	query / searchMode 决定是否进入搜索模式；
//	keep 为上一次视图选中的项（可为 nil），重建视图时尽量保持选中项不变，
//	这样 $set 修改变量后菜单刷新不会让光标跳走。
func BuildView(m *Menu, vars *VarSet, query string, searchMode bool, keep *Entry) *View {
	v := &View{menu: m}
	env := &condEnv{vars: vars}
	v.search = searchMode
	v.query = query

	if searchMode {
		v.buildSearchView(vars, query)
	} else {
		v.buildNormalView(m, vars, env)
	}
	v.restoreSelection(keep)
	return v
}

// buildNormalView 常规模式：按条件过滤，并收敛分组标题与分隔线
func (v *View) buildNormalView(m *Menu, vars *VarSet, env *condEnv) {
	type slot struct {
		item ViewItem
		keep bool
	}
	slots := make([]slot, 0, len(m.Entries))
	group := ""

	for i := range m.Entries {
		e := &m.Entries[i]
		if e.Kind == KindGroup {
			group = e.Title
		}
		item := ViewItem{Index: i, Entry: e, Title: vars.ExpandVars(e.Title), Group: group}
		slots = append(slots, slot{item: item, keep: entryVisible(e, env)})
	}

	// 分组标题：该分组下至少有一个可见的可选中项时才显示
	for i := range slots {
		if slots[i].item.Entry.Kind != KindGroup {
			continue
		}
		found := false
		for j := i + 1; j < len(slots); j++ {
			if slots[j].item.Entry.Kind == KindGroup {
				break
			}
			if slots[j].keep && slots[j].item.Entry.Selectable() {
				found = true
				break
			}
		}
		slots[i].keep = found
	}

	// 分隔线：前后都有可见项时才保留，避免出现首尾悬空或连续重复的分隔线
	for i := range slots {
		if slots[i].item.Entry.Kind != KindSeparator {
			continue
		}
		before, after := false, false
		for j := 0; j < i; j++ {
			if slots[j].keep {
				before = true
				break
			}
		}
		for j := i + 1; j < len(slots); j++ {
			if slots[j].keep {
				after = true
				break
			}
		}
		slots[i].keep = before && after
	}

	for _, s := range slots {
		if s.keep {
			v.items = append(v.items, s.item)
		}
	}
}

// buildSearchView 搜索模式：扁平列出当前层级中命中的可执行项
func (v *View) buildSearchView(vars *VarSet, query string) {
	type hit struct {
		item  ViewItem
		score int
	}
	var hits []hit
	group := ""
	for i := range v.menu.Entries {
		e := &v.menu.Entries[i]
		if e.Kind == KindGroup {
			group = e.Title
		}
		if e.Kind != KindCommand && e.Kind != KindSubmenu {
			continue
		}
		title := vars.ExpandVars(e.Title)
		idx, score, ok := fuzzyMatch(title, query)
		if !ok {
			continue
		}
		hits = append(hits, hit{
			item:  ViewItem{Index: i, Entry: e, Title: title, Group: group, Match: idx},
			score: score,
		})
	}
	// 子串命中优先于子序列命中，其次按命中位置与标题长度排序，让最相关的结果靠前
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score < hits[b].score
		}
		return len([]rune(hits[a].item.Title)) < len([]rune(hits[b].item.Title))
	})
	for _, h := range hits {
		v.items = append(v.items, h.item)
	}
	v.matched = len(hits)
}

// entryVisible 判断一个菜单项当前是否可见
func entryVisible(e *Entry, env *condEnv) bool {
	if !e.Cond.Eval(env) {
		return false
	}
	// 子菜单内所有项都被条件过滤掉时，子菜单入口本身也一并隐藏，避免进入空菜单
	if e.Kind == KindSubmenu && e.Sub != nil && !e.IsDynamic() {
		return menuHasVisible(e.Sub, env, 0)
	}
	return true
}

// menuHasVisible 递归判断菜单在给定条件下是否还有可见项
func menuHasVisible(m *Menu, env *condEnv, depth int) bool {
	if m == nil || depth > 16 {
		return false
	}
	for i := range m.Entries {
		e := &m.Entries[i]
		if e.Kind == KindBack {
			continue
		}
		if !e.Cond.Eval(env) {
			continue
		}
		if e.Selectable() {
			if e.Kind == KindSubmenu && e.Sub != nil && !e.IsDynamic() {
				if menuHasVisible(e.Sub, env, depth+1) {
					return true
				}
				continue
			}
			return true
		}
	}
	return false
}

// restoreSelection 在视图重建后恢复选中态；无可选项时不再假设下标 0 一定有效
func (v *View) restoreSelection(keep *Entry) {
	v.hasSel = false
	v.sel = 0
	for i := range v.items {
		if v.items[i].Entry.Selectable() {
			v.hasSel = true
			break
		}
	}
	if !v.hasSel {
		return // 空菜单或全部不可选中：不再访问 items[0]，修复旧版越界 panic
	}
	if keep != nil {
		for i := range v.items {
			if v.items[i].Entry == keep && v.items[i].Entry.Selectable() {
				v.sel = i
				return
			}
		}
	}
	// 原选中项已被条件隐藏或处于搜索模式，退回到第一个可选中项
	for i := range v.items {
		if v.items[i].Entry.Selectable() {
			v.sel = i
			return
		}
	}
}

// Items 返回可见项列表
func (v *View) Items() []ViewItem { return v.items }

// Selected 返回选中项在 items 中的下标
func (v *View) Selected() int { return v.sel }

// HasSelectable 是否存在可选中项
func (v *View) HasSelectable() bool { return v.hasSel }

// IsSearching 是否处于搜索模式
func (v *View) IsSearching() bool { return v.search }

// Query 返回当前搜索关键字
func (v *View) Query() string { return v.query }

// Matched 返回搜索模式下的命中数量
func (v *View) Matched() int { return v.matched }

// Current 返回当前选中的菜单项
func (v *View) Current() (*Entry, bool) {
	if !v.hasSel || v.sel < 0 || v.sel >= len(v.items) {
		return nil, false
	}
	return v.items[v.sel].Entry, true
}

// MoveUp 上移一个可选中项（循环：在最顶一项再上移则绕回最后一项）
func (v *View) MoveUp() {
	if !v.hasSel {
		return
	}
	n := len(v.items)
	// 从 sel-1 开始向前找，绕过列表末尾继续，最多绕一整圈
	for k := 1; k <= n; k++ {
		i := (v.sel - k + n) % n
		if v.items[i].Entry.Selectable() {
			v.sel = i
			return
		}
	}
}

// MoveDown 下移一个可选中项（循环：在最底一项再下移则绕回第一项）
func (v *View) MoveDown() {
	if !v.hasSel {
		return
	}
	n := len(v.items)
	// 从 sel+1 开始向后找，绕回列表开头继续，最多绕一整圈
	for k := 1; k <= n; k++ {
		i := (v.sel + k) % n
		if v.items[i].Entry.Selectable() {
			v.sel = i
			return
		}
	}
}

// MoveHome 跳到第一个可选中项
func (v *View) MoveHome() {
	v.selectFirst(0)
}

// MoveEnd 跳到最后一个可选中项
func (v *View) MoveEnd() {
	if !v.hasSel {
		return
	}
	for i := len(v.items) - 1; i >= 0; i-- {
		if v.items[i].Entry.Selectable() {
			v.sel = i
			return
		}
	}
}

// NextGroup 跳到下一个分组的第一项（Tab 键）
func (v *View) NextGroup() {
	if !v.hasSel {
		return
	}
	n := len(v.items)
	for step := 1; step <= n; step++ {
		idx := (v.sel + step) % n
		if v.items[idx].Entry.Kind != KindGroup {
			continue
		}
		v.selectFirst(idx + 1)
		return
	}
}

// selectFirst 从 from 开始找第一个可选中项
func (v *View) selectFirst(from int) {
	if from < 0 {
		from = 0
	}
	for i := from; i < len(v.items); i++ {
		if v.items[i].Entry.Selectable() {
			v.sel = i
			return
		}
	}
}

// ========== 模糊匹配 ==========

// fuzzyMatch 在 text 中匹配 query，返回命中的 rune 下标。
// 优先做不区分大小写的连续子串匹配，命中则高亮整段并给予更高优先级；
// 未命中再退回子序列匹配，实现 fzf 风格的模糊搜索。
// score 越小越相关。
func fuzzyMatch(text, query string) ([]int, int, bool) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, 0, true
	}
	lowerText := []rune(strings.ToLower(text))
	lowerQuery := []rune(strings.ToLower(q))

	// 1) 连续子串匹配
	for start := 0; start+len(lowerQuery) <= len(lowerText); start++ {
		ok := true
		for k := range lowerQuery {
			if lowerText[start+k] != lowerQuery[k] {
				ok = false
				break
			}
		}
		if ok {
			idx := make([]int, len(lowerQuery))
			for k := range idx {
				idx[k] = start + k
			}
			return idx, start, true // 越靠前越优先
		}
	}

	// 2) 子序列匹配
	var idx []int
	pos := 0
	for _, qc := range lowerQuery {
		found := -1
		for i := pos; i < len(lowerText); i++ {
			if lowerText[i] == qc {
				found = i
				break
			}
		}
		if found < 0 {
			return nil, 0, false
		}
		idx = append(idx, found)
		pos = found + 1
	}
	return idx, 1000 + idx[0], true
}
