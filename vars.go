package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// ========== 变量作用域模型 ==========
// 读取优先级：命令行注入(--env) > 当前运行环境专属 > 全局 > 内置变量
// 写入（$set）默认写入"当前生效作用域"，保证写进去的值立刻能被读到

// VarScope 变量写入目标作用域
type VarScope int

const (
	ScopeAuto   VarScope = iota // 自动：有运行环境则写该环境，否则写全局
	ScopeGlobal                 // 强制写全局
	ScopeEnv                    // 强制写当前运行环境
)

// VarSet 变量集合
type VarSet struct {
	overrides map[string]string            // 命令行 --env / --ctx 注入，优先级最高
	global    map[string]string            // 全局变量 $var = value
	envVars   map[string]map[string]string // 环境专属变量 $var:环境名 = value
	envList   []string                     // $environments 声明的可选环境
	current   string                       // 当前选中的运行环境
	builtins  map[string]string            // 内置变量：os/arch/cwd/lang/env
	userSet   map[string]bool              // 记录被 $set/$unset 改过的变量名，供热重载时保留
}

// newVarSet 创建变量集合，并注入内置变量
func newVarSet() *VarSet {
	wd, _ := os.Getwd()
	return &VarSet{
		overrides: map[string]string{},
		global:    map[string]string{},
		envVars:   map[string]map[string]string{},
		userSet:   map[string]bool{},
		builtins: map[string]string{
			"os":   runtime.GOOS,
			"arch": runtime.GOARCH,
			"cwd":  wd,
			"env":  "", // 选中运行环境后由 setCurrent 填充
		},
	}
}

// setCurrent 切换当前运行环境，并同步内置变量 env
func (v *VarSet) setCurrent(name string) {
	v.current = name
	v.builtins["env"] = name
}

// setLang 记录当前界面语言，供条件表达式中的 ${lang} 使用
func (v *VarSet) setLang(name string) {
	v.builtins["lang"] = name
}

// GetVar 按优先级读取变量
func (v *VarSet) GetVar(name string) (string, bool) {
	if val, ok := v.overrides[name]; ok {
		return val, true
	}
	if v.current != "" {
		if envMap, ok := v.envVars[v.current]; ok {
			if val, ok := envMap[name]; ok {
				return val, true
			}
		}
	}
	if val, ok := v.global[name]; ok {
		return val, true
	}
	if val, ok := v.builtins[name]; ok {
		return val, true
	}
	return "", false
}

// Lookup 读取变量值，不存在时返回空串（条件表达式与展开都基于此语义）
func (v *VarSet) Lookup(name string) string {
	val, _ := v.GetVar(name)
	return val
}

// Defined 判断变量是否存在（用于 defined() 条件函数）
func (v *VarSet) Defined(name string) bool {
	_, ok := v.GetVar(name)
	return ok
}

// writeScope 计算实际写入的目标作用域
func (v *VarSet) writeScope(scope VarScope) (string, error) {
	switch scope {
	case ScopeGlobal:
		return "", nil
	case ScopeEnv:
		if v.current == "" {
			// 未声明运行环境时无环境作用域可写，回落全局以保证 $set 仍然可用
			return "", nil
		}
		return v.current, nil
	default: // ScopeAuto：写当前生效作用域，保证写入后立即可读
		if v.current != "" {
			return v.current, nil
		}
		return "", nil
	}
}

// scopeLabel 生成用于提示文案的作用域名称
func (v *VarSet) scopeLabel(scopeName string) string {
	if scopeName == "" {
		return "global"
	}
	return scopeName
}

// Set 写入变量，返回实际写入的作用域名称（空串表示全局）
func (v *VarSet) Set(name, val string, scope VarScope) (string, error) {
	scopeName, err := v.writeScope(scope)
	if err != nil {
		return "", err
	}
	v.userSet[name] = true
	if scopeName == "" {
		v.global[name] = val
		return "", nil
	}
	if v.envVars[scopeName] == nil {
		v.envVars[scopeName] = map[string]string{}
	}
	v.envVars[scopeName][name] = val
	return scopeName, nil
}

// Unset 删除变量，返回实际删除的作用域名称
func (v *VarSet) Unset(name string, scope VarScope) (string, error) {
	scopeName, err := v.writeScope(scope)
	if err != nil {
		return "", err
	}
	v.userSet[name] = true
	if scopeName == "" {
		delete(v.global, name)
		delete(v.overrides, name)
		return "", nil
	}
	delete(v.envVars[scopeName], name)
	return scopeName, nil
}

// ========== 变量快照：!menu 子菜单的"进入覆盖 / 退出还原" ==========
// !menu 加载的子菜单与上级菜单共享同一个 VarSet（后加载覆盖同名变量），
// 进入前拍快照、退出时整体还原，保证上级菜单定义的变量不被子菜单污染；
// 子菜单里对上级变量的可见修改（读值、$set）在子菜单存续期间正常生效。

// varSnapshot 变量集合在某一时刻的深拷贝（builtins 属于全局属性，不参与快照；
// current 影响读取优先级，必须还原，还原时同步 builtins["env"]）
type varSnapshot struct {
	overrides map[string]string
	global    map[string]string
	envVars   map[string]map[string]string
	envList   []string
	current   string
	userSet   map[string]bool
}

// Snapshot 拍摄当前变量状态的深拷贝
func (v *VarSet) Snapshot() *varSnapshot {
	envVars := make(map[string]map[string]string, len(v.envVars))
	for env, m := range v.envVars {
		cp := make(map[string]string, len(m))
		for k, val := range m {
			cp[k] = val
		}
		envVars[env] = cp
	}
	envList := make([]string, len(v.envList))
	copy(envList, v.envList)
	return &varSnapshot{
		overrides: cloneStrMap(v.overrides),
		global:    cloneStrMap(v.global),
		envVars:   envVars,
		envList:   envList,
		current:   v.current,
		userSet:   cloneBoolMap(v.userSet),
	}
}

// Restore 还原为快照时刻的状态。深拷贝回写而不是引用赋值，
// 保证快照对象本身不会被之后的变量操作波及。
func (v *VarSet) Restore(s *varSnapshot) {
	v.overrides = cloneStrMap(s.overrides)
	v.global = cloneStrMap(s.global)
	envVars := make(map[string]map[string]string, len(s.envVars))
	for env, m := range s.envVars {
		cp := make(map[string]string, len(m))
		for k, val := range m {
			cp[k] = val
		}
		envVars[env] = cp
	}
	v.envVars = envVars
	v.envList = append([]string(nil), s.envList...)
	v.userSet = cloneBoolMap(s.userSet)
	v.setCurrent(s.current)
}

func cloneStrMap(m map[string]string) map[string]string {
	cp := make(map[string]string, len(m))
	for k, val := range m {
		cp[k] = val
	}
	return cp
}

func cloneBoolMap(m map[string]bool) map[string]bool {
	cp := make(map[string]bool, len(m))
	for k, val := range m {
		cp[k] = val
	}
	return cp
}

// mergeDeclared 把另一个 VarSet 中"文件声明"的内容合并进来（!menu 加载子菜单时用）：
// 同名变量后加载覆盖；环境列表追加并去重。overrides/userSet/current 属于运行期
// 状态或快照管辖范围，不做合并，避免 --env 注入值被菜单文件声明冲掉。
func (v *VarSet) mergeDeclared(src *VarSet) {
	for k, val := range src.global {
		v.global[k] = val
	}
	for env, m := range src.envVars {
		if v.envVars[env] == nil {
			v.envVars[env] = map[string]string{}
		}
		for k, val := range m {
			v.envVars[env][k] = val
		}
	}
	v.envList = append(v.envList, src.envList...)
	v.dedupeEnvList()
}

// dedupeEnvList 去掉环境列表中的重复项（!menu 子菜单声明同名环境时避免选择器出现重复）
func (v *VarSet) dedupeEnvList() {
	seen := map[string]bool{}
	out := v.envList[:0]
	for _, e := range v.envList {
		if seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	v.envList = out
}

// ========== 变量引用与占位符 ==========

// varRe 匹配 ${变量名}
var varRe = regexp.MustCompile(`\$\{([A-Za-z_\p{Han}][A-Za-z0-9_\p{Han}]*)\}`)

// placeholderRe 匹配 {{名称}} 或 {{名称:选项1,选项2}} 或 {{名称:选项1;选项2}}
var placeholderRe = regexp.MustCompile(`\{\{([\p{Han}A-Za-z_][\p{Han}A-Za-z0-9_\-]*)(?::([^}]*))?\}\}`)

// ExpandVars 展开 ${变量名}，未定义的变量原样保留（便于暴露拼写错误）
func (v *VarSet) ExpandVars(s string) string {
	return varRe.ReplaceAllStringFunc(s, func(m string) string {
		name := m[2 : len(m)-1]
		if val, ok := v.GetVar(name); ok {
			return val
		}
		return m
	})
}

// ResolvePlaceholders 单遍解析 {{}} 交互占位符。
// 注意：这里刻意使用"单遍"实现——先一次性定位全部占位符，再按顺序拼接结果，
// 用户输入的内容绝不会被二次扫描，修复了旧实现中被反复重扫、导致输入含 {{x}} 时被改写的缺陷。
//
// interactive=false 时（--list/--print/--exec 等非交互场景）不弹交互界面：
// 优先用变量值填充，变量缺失则返回失败。
func ResolvePlaceholders(cmd string, vars *VarSet, lang *Lang, interactive bool) (string, bool) {
	matches := placeholderRe.FindAllStringSubmatchIndex(cmd, -1)
	if len(matches) == 0 {
		return cmd, true
	}
	var sb strings.Builder
	last := 0
	for _, m := range matches {
		sb.WriteString(cmd[last:m[0]])
		last = m[1]
		name := cmd[m[2]:m[3]]

		// 变量优先：使 --env 注入的值可以直接填充 {{占位符}}，无需人工输入
		if val, ok := vars.GetVar(name); ok {
			sb.WriteString(val)
			continue
		}
		if !interactive {
			fmt.Fprintf(os.Stderr, "%s\n", lang.tf(LangKeyInputMissing, name, name))
			return "", false
		}

		var val string
		var ok bool
		if m[4] >= 0 {
			raw := cmd[m[4]:m[5]]
			if strings.Contains(raw, ";") {
				val, ok = readParamMultiSelect(name, splitAndTrim(raw, ";"), lang)
			} else {
				val, ok = readParamSelect(name, splitAndTrim(raw, ","), lang)
			}
		} else {
			val, ok = readParamInput(lang.tf(LangKeyInputPrompt, name))
		}
		if !ok {
			return "", false
		}
		sb.WriteString(val)
	}
	sb.WriteString(cmd[last:])
	return sb.String(), true
}

// ResolveStdin 解析 heredoc 块文本：先展开 ${变量}，再解析 {{占位符}}。
// interactive=false 时（--exec、!exec 物化等场景）占位符缺值按失败处理，
// 与命令串的解析语义保持一致。块文本为空时直接通过。
func ResolveStdin(text string, vars *VarSet, lang *Lang, interactive bool) (string, bool) {
	if text == "" {
		return "", true
	}
	// here-string 引用（cmd <<<${var}）时，块文本存的是引用标记本身；
	// ExpandVars 是单遍实现（替换结果不参与再次匹配），第一遍只把标记展开为
	// 多行变量的内容，内容里嵌套的 ${变量} 需要再展开一轮。这里迭代到稳定为止，
	// 上限防止变量互相引用导致死循环；未定义变量原样保留，第二轮即稳定退出。
	s := text
	for i := 0; i < 8; i++ {
		next := vars.ExpandVars(s)
		if next == s {
			break
		}
		s = next
	}
	return ResolvePlaceholders(s, vars, lang, interactive)
}

// splitAndTrim 按分隔符切分并去掉空项
func splitAndTrim(s, sep string) []string {
	parts := strings.Split(s, sep)
	res := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			res = append(res, t)
		}
	}
	return res
}

// stripNote 去掉选项的 "| 说明" 注释部分
func stripNote(s string) string {
	if i := strings.Index(s, "|"); i > 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// ========== $set / $unset 菜单项（菜单内修改变量） ==========

// varCmdRe 匹配 $set / $set:scope / $unset / $unset:scope
var varCmdRe = regexp.MustCompile(`^\$(set|unset)(?::([A-Za-z_][A-Za-z0-9_]*))?\s+([\s\S]*)$`)

// IsVarCommand 判断命令串是否为变量设置指令
func IsVarCommand(cmd string) bool {
	return varCmdRe.MatchString(strings.TrimSpace(cmd))
}

// parseScopeName 把作用域名解析为 VarScope
func parseScopeName(name string) (VarScope, bool) {
	switch name {
	case "":
		return ScopeAuto, true
	case "global":
		return ScopeGlobal, true
	case "env":
		return ScopeEnv, true
	default:
		return ScopeAuto, false
	}
}

// ApplyVarCommand 执行 $set / $unset 指令，返回给用户看的提示文案。
// 该函数不执行任何 shell，只改内存中的变量集合；调用方随后重建视图即可让 !if 立即生效。
func ApplyVarCommand(cmd string, vars *VarSet, lang *Lang) (string, bool) {
	m := varCmdRe.FindStringSubmatch(strings.TrimSpace(cmd))
	if m == nil {
		return lang.tf(LangKeyErrVarSyntax, cmd), false
	}
	verb, scopeName, rest := m[1], m[2], strings.TrimSpace(m[3])
	scope, ok := parseScopeName(scopeName)
	if !ok {
		return lang.tf(LangKeyErrVarSyntax, cmd), false
	}

	if verb == "unset" {
		name := strings.TrimSpace(rest)
		if name == "" {
			return lang.tf(LangKeyErrVarSyntax, cmd), false
		}
		scopeUsed, err := vars.Unset(name, scope)
		if err != nil {
			return err.Error(), false
		}
		return lang.tf(LangKeyVarUnset, name) + " @" + vars.scopeLabel(scopeUsed), true
	}

	// $set 形如  $set name = value
	eq := strings.Index(rest, "=")
	if eq <= 0 {
		return lang.tf(LangKeyErrVarSyntax, cmd), false
	}
	name := strings.TrimSpace(rest[:eq])
	val := strings.TrimSpace(rest[eq+1:])
	if name == "" {
		return lang.tf(LangKeyErrVarSyntax, cmd), false
	}
	scopeUsed, err := vars.Set(name, val, scope)
	if err != nil {
		return err.Error(), false
	}
	return lang.tf(LangKeyVarSet, name, val) + " @" + vars.scopeLabel(scopeUsed), true
}

// ========== 菜单文件中的变量声明解析 ==========

// parseVarDecl 解析菜单文件中的变量声明行（$var = value / $var:环境 = value / $environments = ...）
func parseVarDecl(line string, vars *VarSet) {
	rest := strings.TrimPrefix(line, syntaxVarPrefix)
	eq := strings.Index(rest, "=")
	if eq <= 0 {
		return
	}
	key := strings.TrimSpace(rest[:eq])
	val := strings.TrimSpace(rest[eq+1:])
	if key == "environments" {
		for _, e := range splitAndTrim(strings.Trim(val, "\"'"), ",") {
			vars.envList = append(vars.envList, e)
		}
		return
	}
	if idx := strings.Index(key, ":"); idx > 0 {
		name := strings.TrimSpace(key[:idx])
		env := strings.TrimSpace(key[idx+1:])
		if name != "" && env != "" {
			if vars.envVars[env] == nil {
				vars.envVars[env] = map[string]string{}
			}
			vars.envVars[env][name] = val
		}
		return
	}
	if key != "" {
		vars.global[key] = val
	}
}

// resolveMenuFilePath 把可能是相对路径的菜单路径解析为绝对路径，并返回其所在目录
func resolveMenuFilePath(path string) (string, string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return abs, filepath.Dir(abs)
}
