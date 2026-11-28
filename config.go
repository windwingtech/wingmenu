package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// ========== .wing.conf 配置 ==========

// confData .wing.conf 解析结果
type confData struct {
	sections         map[string]map[string]string // 各语言段 + [theme] 段
	defaultLang      string
	defaultSingle    string
	defaultNowait    string
	defaultDispcmd   string
	defaultAltScreen string
	defaultMenu      string
	defaultConfirm   string // explicit | auto | all
}

// readConf 读取并解析 .wing.conf；文件不存在时返回全默认值（不算错误）
func readConf(path string) *confData {
	ld := &confData{
		sections:         map[string]map[string]string{},
		defaultLang:      "en",
		defaultSingle:    "false",
		defaultNowait:    "false",
		defaultDispcmd:   "full",
		defaultAltScreen: "false",
		defaultMenu:      "",
		defaultConfirm:   "auto", // auto：命中内置危险命令模式时自动弹确认
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ld
	}
	cur := ""
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024) // 允许较长的文案行
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			cur = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		eq := strings.Index(line, "=")
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if cur == "" {
			switch key {
			case "default_lang":
				ld.defaultLang = val
			case "default_single":
				ld.defaultSingle = val
			case "default_nowait":
				ld.defaultNowait = val
			case "default_dispcmd":
				ld.defaultDispcmd = val
			case "default_altscreen":
				ld.defaultAltScreen = val
			case "default_menu":
				ld.defaultMenu = val
			case "default_confirm":
				ld.defaultConfirm = val
			}
			continue
		}
		if ld.sections[cur] == nil {
			ld.sections[cur] = map[string]string{}
		}
		ld.sections[cur][key] = val
	}
	return ld
}

// build 构造指定语言的语言包
func (ld *confData) build(langName string) *Lang {
	l := &Lang{data: map[string]string{}}
	if sec, ok := ld.sections[langName]; ok {
		for k, v := range sec {
			l.data[k] = v
		}
	}
	return l
}

// resolveBool 命令行 > 环境变量 > 配置文件 > 默认
func resolveBool(cmdVal, cmdSet bool, envKey, defVal string) bool {
	if cmdSet {
		return cmdVal
	}
	if v := os.Getenv(envKey); v != "" {
		return parseBool(v)
	}
	if defVal != "" {
		return parseBool(defVal)
	}
	return false
}

// resolveString 命令行 > 环境变量 > 配置文件
func resolveString(cmdVal string, cmdSet bool, envKey, defVal string) string {
	if cmdSet {
		return cmdVal
	}
	if v := os.Getenv(envKey); v != "" {
		return v
	}
	if defVal != "" {
		return defVal
	}
	return ""
}

// parseBool 宽松的布尔解析
func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "on":
		return true
	}
	return false
}

// parseEnvFlags 解析 --env KEY=VALUE（可重复），返回注入变量表
func parseEnvFlags(items []string) (map[string]string, error) {
	res := map[string]string{}
	for _, it := range items {
		eq := strings.Index(it, "=")
		if eq <= 0 {
			return nil, fmt.Errorf("bad --env value %q, expected KEY=VALUE", it)
		}
		key := strings.TrimSpace(it[:eq])
		val := strings.TrimSpace(it[eq+1:])
		if key == "" {
			return nil, fmt.Errorf("bad --env value %q, expected KEY=VALUE", it)
		}
		res[key] = val
	}
	return res, nil
}

// ========== 主题（可配置化） ==========
// 旧版本的 Theme 只写死了 ANSI 常量并注释"预留配置扩展"却没有任何加载路径，
// 这里真正落地：[theme] 段可按颜色名或 SGR 参数自定义每个角色的配色。

// Theme 终端配色
type Theme struct {
	Title    string // 菜单标题
	Selected string // 选中项
	Item     string // 普通项
	Group    string // 分组标题
	Dim      string // 次要提示
	Info     string // 执行提示
	Error    string // 错误提示
	Match    string // 搜索命中高亮
	Reset    string
}

// DefaultTheme 内置默认主题
func DefaultTheme() Theme {
	return Theme{
		Title:    "\033[1;36m",
		Selected: "\033[1;32m",
		Item:     "\033[0;37m",
		Group:    "\033[1;35m",
		Dim:      "\033[2;37m",
		Info:     "\033[0;34m",
		Error:    "\033[0;31m",
		Match:    "\033[1;33m",
		Reset:    "\033[0m",
	}
}

// EmptyTheme 无色主题：非交互输出（--list/--print/--exec）使用，避免脚本管道里混入 ANSI 转义
func EmptyTheme() Theme {
	return Theme{}
}

// ansiColorNames 颜色名到 SGR 前景色码
var ansiColorNames = map[string]int{
	"black": 30, "red": 31, "green": 32, "yellow": 33,
	"blue": 34, "magenta": 35, "cyan": 36, "white": 37,
}

// ansiModifiers 修饰符到 SGR 码
var ansiModifiers = map[string]int{
	"bold": 1, "dim": 2, "italic": 3, "underline": 4, "blink": 5, "reverse": 7, "strike": 9,
}

// sgrOnlyRe 纯 SGR 参数串，如 "1;36"
var sgrOnlyRe = regexp.MustCompile(`^[0-9]+(;[0-9]+)*$`)

// parseColorSpec 解析颜色配置值，支持两种写法：
//  1. 直接写 SGR 参数：1;36
//  2. 写颜色名组合：bold-cyan / bright-red / underline-green
func parseColorSpec(spec string, def string) string {
	s := strings.ToLower(strings.TrimSpace(spec))
	if s == "" {
		return def
	}
	if sgrOnlyRe.MatchString(s) {
		return "\033[" + s + "m"
	}
	var params []int
	bright := false
	for _, tok := range strings.Split(s, "-") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if tok == "bright" || tok == "light" {
			bright = true
			continue
		}
		if code, ok := ansiModifiers[tok]; ok {
			params = append(params, code)
			continue
		}
		if code, ok := ansiColorNames[tok]; ok {
			if bright {
				code += 60
				bright = false
			}
			params = append(params, code)
			continue
		}
		return def // 存在无法识别的片段时整体回落默认值，避免产出半截转义序列
	}
	if len(params) == 0 {
		return def
	}
	parts := make([]string, len(params))
	for i, p := range params {
		parts[i] = fmt.Sprint(p)
	}
	return "\033[" + strings.Join(parts, ";") + "m"
}

// loadTheme 从 .wing.conf 的 [theme] 段加载主题，缺省项回落默认主题
func (ld *confData) loadTheme() Theme {
	t := DefaultTheme()
	sec := ld.sections["theme"]
	if sec == nil {
		return t
	}
	t.Title = parseColorSpec(sec["title"], t.Title)
	t.Selected = parseColorSpec(sec["selected"], t.Selected)
	t.Item = parseColorSpec(sec["item"], t.Item)
	t.Group = parseColorSpec(sec["group"], t.Group)
	t.Dim = parseColorSpec(sec["dim"], t.Dim)
	t.Info = parseColorSpec(sec["info"], t.Info)
	t.Error = parseColorSpec(sec["error"], t.Error)
	t.Match = parseColorSpec(sec["match"], t.Match)
	return t
}

// ========== 菜单文件定位 ==========

// getExeDir 获取程序所在目录；go run 场景下可执行文件位于临时目录，此时回退到当前工作目录
func getExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exeDir := filepath.Dir(exe)
	rel, err := filepath.Rel(os.TempDir(), exeDir)
	if err == nil && !strings.HasPrefix(rel, "..") {
		if wd, wdErr := os.Getwd(); wdErr == nil {
			return wd
		}
	}
	return exeDir
}

// globalConfPath 全局配置文件路径，查找顺序：
//  1. 当前工作目录下的 .wing.conf
//  2. 程序所在目录下的 .wing.conf
//  3. 兜底返回相对路径（文件不存在时 readConf 会用内置默认值）
//
// 把当前工作目录放在最前面，是因为 .wing.conf 通常与 .wing.menu 一起"跟着项目走"，
// 每个项目可能想要不同的语言/配色/确认策略；程序目录只作为公共默认值的兜底。
// 这与 globalMenuPath 的查找顺序保持一致（那里也是先看当前目录）。
func globalConfPath() string {
	if _, err := os.Stat(confFile); err == nil {
		return confFile
	}
	if dir := getExeDir(); dir != "" {
		p := filepath.Join(dir, confFile)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return confFile
}

// findProgramInPATH 在 PATH 中查找可执行程序，返回其所在目录
func findProgramInPATH(prog string) string {
	pathEnv := os.Getenv("PATH")
	if pathEnv == "" {
		return ""
	}
	isWindows := runtime.GOOS == "windows"
	var trySuffixes []string
	if isWindows {
		trySuffixes = []string{".com", ".exe", ".bat", ".cmd", ".vbs", ".vbe", ".js", ".jse", ".wsf", ".wsh", ".msc", ".cpl"}
	} else {
		trySuffixes = []string{".sh", ".bash"}
	}
	extProg := strings.ToLower(filepath.Ext(prog))
	hasUserSuffix := false
	for _, s := range trySuffixes {
		if extProg == s {
			hasUserSuffix = true
			break
		}
	}
	sep := ":"
	if isWindows {
		sep = ";"
	}
	for _, dir := range strings.Split(pathEnv, sep) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		var candidates []string
		if hasUserSuffix {
			candidates = append(candidates, prog)
		} else {
			if !isWindows {
				candidates = append(candidates, prog) // Unix 下可执行文件通常无后缀
			}
			for _, suf := range trySuffixes {
				candidates = append(candidates, prog+suf)
			}
		}
		for _, fname := range candidates {
			fullPath := filepath.Join(dir, fname)
			if fi, err := os.Stat(fullPath); err == nil && !fi.IsDir() {
				return dir
			}
		}
	}
	return ""
}

// resolveMenuArg 把位置参数解析为具体的菜单文件路径
func resolveMenuArg(arg string, lang *Lang) (string, error) {
	fi, err := os.Stat(arg)
	if err == nil {
		if !fi.IsDir() {
			return arg, nil
		}
		return filepath.Join(arg, menuFile), nil
	}
	if progDir := findProgramInPATH(arg); progDir != "" {
		return filepath.Join(progDir, menuFile), nil
	}
	return "", fmt.Errorf("%s", lang.tf(LangKeyErrResolvemenu, arg))
}

// globalMenuPath 计算最终使用的菜单文件路径
//
// 优先级：位置参数 > 当前目录的 .wing.menu > default_menu 兜底文件 > 当前目录的 .wing.menu。
// default_menu 只在解析出的文件真实存在时才启用；不存在则当作未配置，
// 落回当前目录的 .wing.menu，由后续读取流程报出该报的错误（如"菜单文件未找到"）。
//
// default_menu 写相对路径时按两个基准依次尝试：
//  1. 声明该配置的 .wing.conf 所在目录（confDir）——让配置与兜底菜单能"跟着项目走"；
//  2. 程序所在目录——兼容"程序目录放一份公共配置和公共兜底菜单"的旧用法。
//
// 只以程序目录为基准会导致：当前目录的 .wing.conf 已生效、但它指向的本地默认菜单被忽略，
// 实际加载的却是程序目录里的同名文件。
func globalMenuPath(posArg, defaultMenuPath, confDir string, lang *Lang) (string, error) {
	if posArg != "" {
		return resolveMenuArg(posArg, lang)
	}
	if _, err := os.Stat(menuFile); err == nil {
		return menuFile, nil
	}
	if defaultMenuPath != "" {
		if filepath.IsAbs(defaultMenuPath) {
			if _, err := os.Stat(defaultMenuPath); err == nil {
				return defaultMenuPath, nil
			}
		} else {
			var candidates []string
			if confDir != "" {
				candidates = append(candidates, filepath.Join(confDir, defaultMenuPath))
			}
			// 取不到程序目录时（如 go run 的临时目录被判为非程序目录）跳过第二基准
			if exeDir := getExeDir(); exeDir != "" {
				exeCandidate := filepath.Join(exeDir, defaultMenuPath)
				// confDir 与程序目录相同（在本程序目录里运行）时不重复尝试
				if len(candidates) == 0 || exeCandidate != candidates[0] {
					candidates = append(candidates, exeCandidate)
				}
			}
			for _, candidate := range candidates {
				if _, err := os.Stat(candidate); err == nil {
					return candidate, nil
				}
			}
		}
	}
	return menuFile, nil
}

// sortedKeys 返回 map 的有序键，用于输出稳定的候选列表
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
