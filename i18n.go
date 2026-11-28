package main

import (
	"fmt"
	"strings"
)

// ========== 语言键常量：集中维护，避免手写字符串造成的拼写错误 ==========
// 说明：任何新增文案都必须同时登记到本常量表 + builtinEn + .wing.conf 的 [en]/[zh] 段
const (
	// ---- 命令行参数说明 ----
	LangKeyFlagAltscreen = "flag.altscreen"
	LangKeyFlagDispcmd   = "flag.dispcmd"
	LangKeyFlagLang      = "flag.lang"
	LangKeyFlagNowait    = "flag.nowait"
	LangKeyFlagSingle    = "flag.single"
	LangKeyFlagList      = "flag.list"
	LangKeyFlagPrint     = "flag.print"
	LangKeyFlagExec      = "flag.exec"
	LangKeyFlagDryrun    = "flag.dryrun"
	LangKeyFlagCtx       = "flag.ctx"
	LangKeyFlagEnv       = "flag.env"
	LangKeyFlagYes       = "flag.yes"

	// 用法说明的分节标题与说明文字（语法部分留在代码里，说明文字走语言包）
	LangKeyUsagePosTitle   = "usage.positional.title"
	LangKeyUsagePosDetail  = "usage.positional.detail"
	LangKeyUsageDirTitle   = "usage.directives.title"
	LangKeyUsageDirInclude = "usage.directive.include"
	LangKeyUsageDirIf      = "usage.directive.if"
	LangKeyUsageDirConfirm = "usage.directive.confirm"
	LangKeyUsageDirExec    = "usage.directive.exec"
	LangKeyUsageDirSet     = "usage.directive.set"
	LangKeyUsageDirHeredoc = "usage.directive.heredoc"
	LangKeyUsageDirMenu    = "usage.directive.menu"
	LangKeyUsageKeysTitle  = "usage.keys.title"
	LangKeyUsageKeysDetail = "usage.keys.detail"

	// ---- 菜单界面 ----
	LangKeyMenuTitle    = "menu.title"
	LangKeyMenuBack     = "menu.back"
	LangKeyMenuExit     = "menu.exit"
	LangKeyMenuDescsep  = "menu.descsep"
	LangKeyMenuHint     = "menu.hint"
	LangKeyMenuHintSrch = "menu.hint.search"
	LangKeyMenuReloaded = "menu.reloaded"

	// ---- 错误提示 ----
	LangKeyErrConfig      = "err.config"
	LangKeyErrNoitems     = "err.noitems"
	LangKeyErrBadline     = "err.badline"
	LangKeyErrResolvemenu = "err.resolvemenu"
	LangKeyErrInclude     = "err.include"
	LangKeyErrIncludeLoop = "err.includeloop"
	LangKeyErrCond        = "err.cond"
	LangKeyErrDynExec     = "err.dynexec"
	LangKeyErrDynEmpty    = "err.dynempty"
	LangKeyErrVarSyntax   = "err.varsyntax"
	LangKeyErrVarScope    = "err.varscope"
	LangKeyErrNoCtx       = "err.noctx"
	LangKeyErrNeedArg     = "err.needarg"
	LangKeyErrHeredoc     = "err.heredoc"
	LangKeyErrDynStdin    = "err.dynstdin"
	LangKeyErrMenuLoad    = "err.menuload"
	LangKeyErrMenuDepth   = "err.menudepth"
	LangKeyErrCLIMenu     = "err.climenu"
	LangKeyErrTooManyArgs = "err.toomanyargs"

	// ---- 命令执行 ----
	LangKeyCmdRun         = "cmd.run"
	LangKeyCmdBackground  = "cmd.background"
	LangKeyCmdPid         = "cmd.pid"
	LangKeyCmdPressenter  = "cmd.pressenter"
	LangKeyCmdFail        = "cmd.fail"
	LangKeyCmdSpawnfail   = "cmd.spawnfail"
	LangKeyCmdSinglewait  = "cmd.singlewait"
	LangKeyCmdDryrun      = "cmd.dryrun"
	LangKeyCmdDanger      = "cmd.danger"
	LangKeyCmdDryrunStdin = "cmd.dryrun.stdin"

	// ---- 变量设置菜单项 ----
	LangKeyVarSet   = "var.set"
	LangKeyVarUnset = "var.unset"

	// ---- 输入与选择 ----
	LangKeyInputPrompt       = "input.prompt"
	LangKeyInputMissing      = "input.missing"
	LangKeySelectHint        = "select.hint"
	LangKeySelectPrompt      = "select.prompt"
	LangKeySelectPromptMulti = "select.prompt.multi"
	LangKeySelectHintMulti   = "select.hint.multi"

	// ---- 确认弹窗 ----
	LangKeyConfirmTitle    = "confirm.title"
	LangKeyConfirmHint     = "confirm.hint"
	LangKeyConfirmDefault  = "confirm.danger"
	LangKeyConfirmDeclined = "confirm.declined"

	// ---- 搜索 ----
	LangKeySearchPrompt = "search.prompt"
	LangKeySearchEmpty  = "search.empty"
	LangKeySearchCount  = "search.count"

	// ---- 运行环境与终端 ----
	LangKeyEnvPrompt       = "env.prompt"
	LangKeyKeyReaderr      = "key.readerr"
	LangKeyTermRawfail     = "term.rawfail"
	LangKeyTermRestorefail = "term.restorefail"
	LangKeyTermInterrupt   = "term.interrupt"

	// ---- 非交互模式 ----
	LangKeyCLINotFound  = "cli.notfound"
	LangKeyCLIAmbiguous = "cli.ambiguous"
	LangKeyCLIAvailable = "cli.available"
	LangKeyCLIBlocked   = "cli.blocked"
)

// builtinEn 内置英文兜底文案：任何语言包缺失的键都会回落到这里
var builtinEn = map[string]string{
	// 命令行参数
	LangKeyFlagAltscreen: "enable alternate screen buffer and do not display menu history on the terminal, default to false - disabled",
	LangKeyFlagDispcmd:   "display command strings, none - not displayed, selected - only displayed when selected, full - always displayed (default)",
	LangKeyFlagLang:      "ui language (--lang > WINGMENU_LANG > default_lang > en)",
	LangKeyFlagNowait:    "launch command in background and return immediately",
	LangKeyFlagSingle:    "run one command then exit; -single=false forces the loop menu mode (bool flags need the equal sign: -single=false, not \"-single false\")",
	LangKeyFlagList:      "list all runnable menu items (respects if-conditions), then exit",
	LangKeyFlagPrint:     "print the command of the given menu item without running it, then exit",
	LangKeyFlagExec:      "run the given menu item directly without entering the interactive menu, then exit with the child exit code",
	LangKeyFlagDryrun:    "dry run: never actually run a command, only print it",
	LangKeyFlagCtx:       "preselect a runtime environment declared by $environments (needed by --list/--print/--exec)",
	LangKeyFlagEnv:       "inject a variable, repeatable, format KEY=VALUE (highest priority, also feeds {{placeholders}}) ",
	LangKeyFlagYes:       "in non-interactive mode, allow running a command that requires confirmation",

	// 用法说明
	LangKeyUsagePosTitle:   "Positional argument:",
	LangKeyUsagePosDetail:  "menu file path / directory (loads its .wing.menu) / program name (searched in PATH)",
	LangKeyUsageDirTitle:   "Menu directives:",
	LangKeyUsageDirInclude: "insert another menu file in place",
	LangKeyUsageDirIf:      "show the next item only when the expression is true",
	LangKeyUsageDirConfirm: "ask for confirmation before running the next item",
	LangKeyUsageDirExec:    "build the next submenu from the command output",
	LangKeyUsageDirSet:     "change a variable from inside the menu (write the command as $set)",
	LangKeyUsageDirHeredoc: "multi-line text block: open with <<<TAG, close with a line containing only TAG; passed to the command via stdin. $name << TAG defines a multi-line variable",
	LangKeyUsageDirMenu:    "load another menu file as a submenu (title | !menu file), lazily on entry; variables are shared while inside and restored on return",
	LangKeyUsageKeysTitle:  "Interactive keys:",
	LangKeyUsageKeysDetail: "arrows/Home/End move | Enter run | Tab next group | / search | r reload | q/Esc back or exit",

	// 菜单界面
	LangKeyMenuTitle:    "WingMenu Command Menu",
	LangKeyMenuBack:     "← Back",
	LangKeyMenuExit:     "Exit WingMenu",
	LangKeyMenuDescsep:  "========Description========",
	LangKeyMenuHint:     "[q/Esc] Back/Exit | [Tab] Next Group | [/] Search | [r] Reload | ↑↓ Select | Enter Run",
	LangKeyMenuHintSrch: "Type to filter | ↑↓ Select | Enter Run | Esc Cancel Search",
	LangKeyMenuReloaded: "menu reloaded",

	// 错误提示
	LangKeyErrConfig:      "config file not found: %s",
	LangKeyErrNoitems:     "no valid menu items in %s",
	LangKeyErrBadline:     "skip bad line: %s",
	LangKeyErrResolvemenu: "cannot to parse menu parameter: %s. You can enter an executable file name with or without a suffix (such as .exe|.bat|.cmd|.ps1|.com|.sh|.bash)",
	LangKeyErrInclude:     "failed to include %s: %v",
	LangKeyErrIncludeLoop: "circular or repeated include skipped: %s",
	LangKeyErrCond:        "bad if-expression [%s]: %v (the item is kept)",
	LangKeyErrDynExec:     "dynamic menu generation failed: %v",
	LangKeyErrDynEmpty:    "dynamic menu generation produced no item: %s",
	LangKeyErrVarSyntax:   "bad variable command: %s",
	LangKeyErrVarScope:    "environment %q is not defined in $environments",
	LangKeyErrNoCtx:       "no runtime environment selected, use --ctx <name>, available: %s",
	LangKeyErrNeedArg:     "%s requires an argument",
	LangKeyErrHeredoc:     "unclosed heredoc block: cannot find an end line containing exactly \"%s\"",
	LangKeyErrDynStdin:    "missing value for a {{placeholder}} inside the dynamic menu's heredoc block (provide it with --env)",
	LangKeyErrMenuLoad:    "failed to load menu: %s",
	LangKeyErrMenuDepth:   "menu nesting too deep (max %d levels)",
	LangKeyErrCLIMenu:     "!menu items can only be entered in interactive mode: %s",
	LangKeyErrTooManyArgs: "too many positional arguments: %s (only one menu file/dir/program name is accepted)",

	// 命令执行
	LangKeyCmdRun:         "Running command: %s",
	LangKeyCmdBackground:  "Background command: %s",
	LangKeyCmdPid:         "sent to background (PID %d)",
	LangKeyCmdPressenter:  "Press Enter to return to menu...",
	LangKeyCmdFail:        "command failed: %v",
	LangKeyCmdSpawnfail:   "failed to start: %v",
	LangKeyCmdSinglewait:  "done, press Enter to exit...",
	LangKeyCmdDryrun:      "[dry-run] not executed: %s",
	LangKeyCmdDryrunStdin: "---- the following text is passed to the command via stdin ----",
	LangKeyCmdDanger:      "dangerous command detected: %s",

	// 变量设置菜单项
	LangKeyVarSet:   "set %s = %s",
	LangKeyVarUnset: "unset %s",

	// 输入与选择
	LangKeyInputPrompt:       "Enter value for \"%s\":",
	LangKeyInputMissing:      "missing value for \"%s\", provide it with --env %s=VALUE",
	LangKeySelectHint:        "↑↓ Select | Enter Confirm | Number Shortcut | Esc Cancel",
	LangKeySelectPrompt:      "Select value for \"%s\":",
	LangKeySelectPromptMulti: "Select multiple \"%s\":",
	LangKeySelectHintMulti:   "Space Toggle | Enter Confirm | Esc Cancel",

	// 确认弹窗
	LangKeyConfirmTitle:    "Confirm",
	LangKeyConfirmHint:     "[y] Yes | [n/Esc] No",
	LangKeyConfirmDefault:  "This command may be dangerous. Continue?",
	LangKeyConfirmDeclined: "cancelled",

	// 搜索
	LangKeySearchPrompt: "Search: %s",
	LangKeySearchEmpty:  "no match for \"%s\"",
	LangKeySearchCount:  "%d match(es)",

	// 运行环境与终端
	LangKeyEnvPrompt:       "runtime environment",
	LangKeyKeyReaderr:      "read key error: %v",
	LangKeyTermRawfail:     "failed to set terminal raw mode: %v",
	LangKeyTermRestorefail: "failed to restore terminal: %v",
	LangKeyTermInterrupt:   "interrupted",

	// 非交互模式
	LangKeyCLINotFound:  "menu item not found: %s",
	LangKeyCLIAmbiguous: "menu item is ambiguous: %s",
	LangKeyCLIAvailable: "available menu items:",
	LangKeyCLIBlocked:   "command requires confirmation, pass --yes to allow it in non-interactive mode",
}

// Lang 多语言文本容器
type Lang struct {
	data map[string]string
}

// t 取文案，缺失时回落内置英文
func (l *Lang) t(key string) string {
	if l != nil {
		if v, ok := l.data[key]; ok {
			return v
		}
	}
	return builtinEn[key]
}

// tf 取文案并做格式化；文案不含 % 占位符时原样返回，避免 Sprintf 产生 %!x(MISSING)
func (l *Lang) tf(key string, args ...interface{}) string {
	s := l.t(key)
	if strings.Contains(s, "%") {
		return fmt.Sprintf(s, args...)
	}
	return s
}
