# WingMenu

> [简体中文](README.md)

WingMenu is an interactive terminal command menu written in **Go**. Put the commands you can never remember into a plain-text menu file `.wing.menu`, then pick one with ↑↓ and press Enter — no flag hunting, no GUI, no memorizing script names.

It supports variables and runtime environments, conditional items, submenus generated live from command output, interactive `{{placeholders}}`, multi-line scripts piped through stdin, dangerous-command confirmation, fuzzy search, configurable colors and a Chinese / English UI — plus a non-interactive mode (`--list` / `--print` / `--exec`) for scripts and CI. The build output is a single dependency-free executable.

---

## Features

- 🗂️ **Plain-text menus** — one `.wing.menu` file describes groups, submenus, separators, command items and descriptions. It travels with your project and plays well with Git.
- 🎯 **Terminal TUI** — ↑↓ / Home / End to select, Enter to run, Tab to jump groups, `/` to search, `r` to reload, q / Esc to go back or quit.
- 🧩 **Nested menus** — `[group]` headers, `title:` entries with indented children, stack-based navigation (up to 32 levels).
- 🔤 **Variables** — `$var` globals, `$var:env` per-environment values, `${var}` references, Unicode names supported.
- 🌐 **Runtime environments** — declare them with `$environments`; a selector appears at startup so one menu can switch IPs, modes, etc.
- 🙋 **Placeholders** — `{{name}}` text input, `{{name:a | note, b}}` single choice, `{{name:a;b}}` multi choice, resolved right before execution.
- 🧾 **heredoc scripts** — `<<<TAG ... TAG` blocks go to the command's stdin, `$var << TAG` defines multi-line variables, `cmd <<<${var}` is an inline here-string; blocks are dedented so indentation-sensitive languages such as Python work naturally.
- 📥 **`!include`** — text-level inclusion with wildcard support (results sorted by filename), max depth 8, with cycle / duplicate detection.
- 🔀 **`!if` conditions** — functions `defined` / `empty` / `exists` / `dir` / `file` / `getenv`, comparisons `==` `!=`, logic `&&` `||` `!` and parentheses.
- ⚡ **`!exec` dynamic submenus** — run a generator command on entry and turn each output line into an item: git branches, container lists, and other live data stay current.
- 📚 **`!menu` lazy submenus** — write `!menu relative/path.menu` in the command slot; the file loads on entry, variables are shared while inside, and the whole variable set is restored on return.
- 🎛️ **`$set` / `$unset`** — change in-memory variables from a menu item (`auto` / `global` / `env` scopes); the view rebuilds immediately so dependent `!if` conditions apply at once.
- ⚠️ **Dangerous-command confirmation** — explicit `!confirm` plus built-in pattern detection (`rm -rf`, `git push --force`, `format`, …) with `explicit` / `auto` / `all` policies.
- 🔍 **Fuzzy search** — substring matches first, subsequence fallback, matched characters highlighted, source group shown.
- 🎨 **Configurable theme** — the `[theme]` section colors each UI role using SGR parameters (`1;37;44`) or color names (`bold-cyan`).
- 🌏 **i18n** — UI, `--help` text and error messages all come from language packs; Chinese / English built in, any language addable via `.wing.conf`.
- 🤖 **Non-interactive mode** — `--list` / `--print` / `--exec` never enter the TUI, never emit ANSI escapes, and pass the child exit code through, so they are pipe-safe.
- 🪟 **Cross-platform** — `cmd /c` on Windows (with quoting and code-page handling), `sh -c` on Unix; background jobs run in their own process group.
- 📦 **Single-file distribution** — statically compiled, copy one executable and go.

---

## Tech Stack

| Layer | Technology | Notes |
|-------|-----------|-------|
| Language | Go 1.27.1+ | `go.mod` declares `go 1.27.1` |
| Terminal control | [golang.org/x/term](https://pkg.go.dev/golang.org/x/term) | Raw mode; alternate screen and colors via ANSI escapes |
| Platform specifics | [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) | Windows console code-page decoding; Unix `poll` for input |
| Dependencies | Only the two official `x/` packages | No third-party TUI framework, no CGO |
| Menu format | Plain-text `.wing.menu` | Small custom DSL, indentation defines nesting |
| UI | Terminal TUI | No GUI, no WebView, no runtime asset files |

All UI strings are compiled into the binary; at runtime it only reads your own `.wing.menu` and `.wing.conf`.

---

## Prerequisites

To build from source you need:

- **Go** ≥ 1.27.1 (`go.mod` declares `go 1.27.1`)
- A terminal that supports ANSI escapes: Windows Terminal / PowerShell 7 / Windows 10+ console, Linux, macOS

> Running a prebuilt `wingmenu.exe` does **not** require Go. The legacy Windows console works too, but Windows Terminal gives better colors and CJK rendering.

---

## Download

```powershell
git clone https://github.com/windwingtech/wingmenu.git
cd wingmenu
```

---

## Build

```powershell
# Fetch dependencies (only golang.org/x/term and x/sys)
go mod tidy

# Build
go build -o wingmenu.exe .

# Strip debug info / shrink the binary
go build -ldflags="-s -w" -o wingmenu.exe .

# Development: run without producing an exe
go run .
```

Unix (Linux / macOS):

```bash
go mod tidy
go build -o wingmenu .
```

Cross-compile:

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -o wingmenu_linux .
```

> Under `go run .` the program directory falls back to the current working directory, so config and menu lookup behave exactly as in a compiled binary — no need to build before debugging.

---

## Install & Run

Portable — **no installation**. Drop `wingmenu.exe` anywhere (or on your `PATH`) and run it.

```powershell
wingmenu                      # use .wing.menu in the current working directory
wingmenu D:\work\tools.menu   # use a specific menu file
wingmenu D:\work              # directory: loads its .wing.menu
wingmenu mytool               # program name: find mytool in PATH, load .wing.menu next to it
```

The positional argument accepts a menu file, a directory, or a program name. Resolution order: positional argument > `.wing.menu` in the current directory > the `default_menu` fallback.

Two files to prepare:

- **`.wing.menu`** — the menu itself (required). Copy [.wing.menu.example](.wing.menu.example), rename it, and you can try every syntax feature immediately.
- **`.wing.conf`** — global config and language packs (optional). Built-in defaults apply when missing, with an English UI.

Both are looked up in **the current working directory first, then the program directory**, so configs can follow a project while the program folder can still hold shared defaults.

---

## Configuration

The top of `.wing.conf` holds global defaults; below it come `[language]` sections and the `[theme]` section. Language-pack and theme changes take effect only after **restarting** the program (menu-file changes can be reloaded with `r`).

| Key | Description | Built-in default |
|-----|-------------|------------------|
| `default_lang` | UI language; a matching `[language]` section must exist, e.g. `zh` / `en` | `en` |
| `default_single` | `true` = run one command then exit; `false` = return to the menu | `false` |
| `default_nowait` | `true` = launch in background, return immediately | `false` |
| `default_dispcmd` | Command display: `none` / `selected` / `full` | `full` |
| `default_altscreen` | `true` = use the alternate screen buffer so menu history is not left behind | `false` |
| `default_menu` | Fallback menu file when the current directory has no `.wing.menu` | empty |
| `default_confirm` | Confirmation policy: `explicit` / `auto` / `all` | `auto` |

Precedence: **command-line flag > environment variable > `default_*` in config > built-in default**. Environment variables:

```
WINGMENU_LANG     WINGMENU_SINGLE    WINGMENU_NOWAIT
WINGMENU_DISPCMD  WINGMENU_ALTSCREEN WINGMENU_CONFIRM
```

A relative `default_menu` is resolved against the directory of the config that declares it, then against the program directory. It is used only when the file actually exists; otherwise WingMenu falls back to `.wing.menu` in the current directory and reports the resulting error.

### Theme

The `[theme]` section colors each role; empty or unrecognized values fall back to the built-in default:

| Key | Role | Built-in default |
|-----|------|------------------|
| `title` | Menu title | `1;36` (bold cyan) |
| `selected` | Selected item | `1;32` (bold green) |
| `item` | Normal item | `0;37` |
| `group` | Group header | `1;35` |
| `dim` | Secondary hints | `2;37` |
| `info` | Run notices / toasts | `0;34` |
| `error` | Error messages | `0;31` |
| `match` | Search-hit highlight | `1;33` |

Two notations are supported:

```ini
[theme]
# 1) Raw SGR parameters: bold + white on blue
selected = 1;37;44
# 2) Color-name combinations: bright red, underlined green
error    = bright-red
group    = underline-green
```

Color names: `black red green yellow blue magenta cyan white`; modifiers: `bold dim italic underline blink reverse strike`; the `bright-` / `light-` prefix means a bright color. **Color names describe foreground colors only** — use numeric notation for backgrounds (e.g. `44`).

### Language packs

The `[zh]` / `[en]` sections are the key-value tables for each language; missing keys fall back to built-in English. To add a language, add a section with the same keys:

```ini
[ja]
menu.title = WingMenu コマンドメニュー
menu.hint  = [q/Esc] 戻る/終了 | ...
```

Then set `default_lang = ja` (or pass `--lang ja`) and restart.

---

## Usage

### Interactive keys

| Key | Action |
|-----|--------|
| ↑ ↓ / Home / End | Move the selection (wraps around, skips group headers and separators) |
| Enter | Run the item / enter the submenu |
| Tab | Jump to the first item of the next group |
| `/` | Enter search mode |
| `r` | Reload the menu file (keeps variables changed by `$set` and the selected environment) |
| `q` / Esc | Back to the parent menu; at the top level, quit |
| Ctrl+C | Interrupt, exit code 130 |

In search mode, typing filters immediately (case-insensitive; substring matches first, subsequence fallback with highlighting). ↑↓ selects, Enter runs, Esc leaves search mode.

### Running commands

- Foreground by default; press Enter afterwards to return to the menu. With `default_single = true` or `--single`, the program exits right after the command.
- `--nowait` runs in the background: separate process group, output discarded, the menu is usable again immediately.
- Before running, `${variables}` are expanded and `{{placeholders}}` are asked for interactively.
- Items marked with an explicit `!confirm` get a `⚠` marker in the list and pop a confirmation dialog: only `y` proceeds, Enter means cancel.
- `--dry-run` only prints the command and the stdin that would be sent — nothing is executed.

---

## Menu Syntax

A menu example covering the main syntax:

```ini
# ---------------------------------------------------------------
# Variables: global / per-environment / multi-line
# ---------------------------------------------------------------
$title        = My Toolbox
$editor       = notepad.exe
$base_dir     = D:\Temp
$mode         = canary
$environments = "dev | Development, test | Testing, prod | Production"
$server_ip:dev  = 127.0.0.1
$server_ip:prod = 203.0.113.50

# Multi-line variable: its content is piped to a command as stdin
$py_hello << PYCODE
import sys
print("python", sys.version.split()[0])
print("server_ip =", "${server_ip}")
PYCODE

# ---------------------------------------------------------------
# Group + command item + description
# ---------------------------------------------------------------
[System tools]
Open Notepad | ${editor}
List directory | dir
:: Descriptions may span lines and support light markdown: **bold**, *italic*, `inline code`, <u>underline</u>
:: - list items, with `ps aux` style code

# Placeholders: text / single choice / multi choice
Browse folder | dir {{target_folder}}
Show env | echo env = {{deploy_env:dev | Development, test | Testing}}
Tag it | echo tags: {{tags:debug;release;trace}}

# Conditional items
!if os == Windows
Windows only | echo platform = ${os}

!if defined(base_dir) && dir(${base_dir})
Open project folder | ${editor} ${base_dir}

# Explicit confirmation
!confirm This discards all uncommitted local changes and cannot be undone
Discard local changes | git reset --hard HEAD

# Submenu: children must be indented
[Project]
Git:
    Status | git status --short
    ----
    Checkout branch | git checkout {{branch}}
    !exec Checkout branch dynamically | git branch --format="%(refname:short)" | git checkout {item}

# ---------------------------------------------------------------
# Nested menu: loaded on entry, variables fully restored on return
# ---------------------------------------------------------------
[Nested menus]
Enter demo submenu | !menu wing.d/demo_project.menu

# ---------------------------------------------------------------
# heredoc: the block is piped to the command above via stdin
# ---------------------------------------------------------------
[Multi-line scripts]
Python info | python - <<<${py_hello}

Port check (Python) | python -
<<<PY
import socket
for port in (80, 443, 8080):
    s = socket.socket(); s.settimeout(1)
    print(port, s.connect_ex(("${server_ip}", port)) == 0)
    s.close()
PY
```

### Quick reference

| Syntax | Meaning |
|--------|---------|
| `# comment` | Whole-line comment (trailing comments are not supported) |
| `$var = value` | Global variable; Unicode names allowed |
| `$var:env = value` | Applies only when that runtime environment is selected |
| `$environments = "a \| note, b \| note"` | Declares selectable environments; a selector appears at startup |
| `$title = text` | Overrides the menu title |
| `${var}` | Variable reference in commands, titles and conditions |
| `[group name]` | Group header; hidden entirely when it has no visible item |
| `title:` | Submenu entry; children must be indented |
| `----` | Separator (3 or more dashes) |
| `title \| shell command` | Command item; native `\|` pipelines are allowed in the command |
| `:: description` | Appended to the previous item; multi-line, light markdown |
| `{{name}}` | Text input before running (must not be empty) |
| `{{name:a \| note, b}}` | Single choice; the text after `\|` is a human-readable note, the left value is passed on |
| `{{name:a;b;c}}` | Multi choice; selected values are joined with spaces |

### Directives

| Directive | Effect |
|-----------|--------|
| `!include <path or glob>` | Text-level inline inclusion; relative to the including file's directory; wildcard results sorted by filename; max depth 8, duplicate / circular includes skipped |
| `!if <condition>` / bare `if <condition>` | Shows the immediately following item only when the condition is true |
| `!confirm [custom prompt]` | Forces a confirmation dialog for the next item; the built-in prompt is used when omitted |
| `!exec <title> \| <generator> [\| <template>]` | Runs the generator on entry and turns each non-empty output line into an item; `{item}` is the selected line |
| `!menu <file>` | Loads another menu file as a lazy submenu; the path is relative to the current menu file |

Two rules for `!exec`:

- The generator runs in the **working directory where wingmenu was started**, not next to the menu file. The command must therefore work from that directory (for repository-specific commands, be explicit: `git -C ${repo_path} ...`).
- A failure only prints one error line at the top of the menu; **statically written indented items below still work**. Dynamically generated items cannot be enumerated statically, so they never appear in `--list` — but the static ones do.

Variable semantics for `!menu`: the submenu shares the parent's variable set, and same-named declarations from the loaded file override the parent while it is open. On return, the pre-entry snapshot is restored wholesale, so `$set` changes made inside do not leak out.

### heredoc and multi-line variables

| Syntax | Meaning |
|--------|---------|
| `title \| cmd` followed by `<<<TAG` … `TAG` | The block is sent to that command via stdin |
| `$name << TAG` … `TAG` | Defines a multi-line variable (`$name:env << TAG` is also supported) |
| `cmd <<<${name}` | Inline here-string: the variable's content becomes the command's stdin |
| A standalone `<<<${name}` line | Attaches to the previous item; equivalent to the inline form |

- Block content is extracted before parsing, so `#`, `|` and `::` inside are kept verbatim and never treated as comments, pipes or descriptions.
- The opening line's own indentation is stripped from every line of the block, so Python written inside a submenu is not polluted by menu indentation.
- `${variables}` and `{{placeholders}}` are both expanded inside blocks before execution.
- Once stdin is consumed the program can no longer read the keyboard; for scripts that need input, use `{{placeholders}}` (values are collected first, then piped in).

### Condition expressions

```
expr    := orExpr
orExpr  := andExpr ( '||' andExpr )*
andExpr := unary ( '&&' unary )*
unary   := '!' unary | primary
primary := '(' expr ')' | func '(' arg ')' | operand ( ('=='|'!=') operand )?
operand := ${var} | "literal" | bareword
```

| Item | Description |
|------|-------------|
| `defined(name)` | Whether the variable is defined (the argument is the variable name itself) |
| `empty(value)` | Whether the value is an empty string |
| `exists(path)` `dir(path)` `file(path)` | Whether the path exists / is a directory / is a file |
| `getenv(NAME)` | Whether the environment variable is set and non-empty |
| `==` `!=` | The only comparisons, case-insensitive; no `>` `<` numeric comparisons |
| `&&` `\|\|` `!` `( )` | Logic operators with parentheses and short-circuiting |

- Bare words are resolved as variable names first and treated as literals only when unknown, so `os` / `arch` / `cwd` / `env` / `lang` can be written directly: `!if os == Windows`.
- A single operand is true when it is non-empty and not `false` / `0` / `no` / `off`.
- For "is this variable empty" checks like `empty()`, write the reference explicitly as `${var}`; otherwise an undefined variable is treated as a literal.
- A malformed condition only prints a warning and the item stays visible (fail-open), so a typo never silently removes menu items.

### Built-in variables

| Variable | Meaning |
|----------|---------|
| `${os}` | `windows` / `linux` / `darwin`, etc. |
| `${arch}` | `amd64` / `arm64`, etc. |
| `${cwd}` | Working directory at startup |
| `${env}` | Currently selected runtime environment; empty when none |
| `${lang}` | Current UI language |

---

## Command-line flags

Go's `flag` package accepts both `-x` and `--x`. **Boolean flags must be turned off with an equals sign**: `-single=false` (writing `-single false` makes `false` a positional argument).

| Flag | Description |
|------|-------------|
| `<menu-file\|dir\|progname>` | Positional argument: menu file / directory (loads its `.wing.menu`) / program name (searched in `PATH`) |
| `-altscreen` | Use the alternate screen buffer so no menu history is left behind |
| `-dispcmd <mode>` | Command display: `none` / `selected` / `full` |
| `-lang <name>` | UI language |
| `-single` | Run one command then exit; `-single=false` forces loop mode |
| `-nowait` | Launch the command in the background and return immediately |
| `-list` | List all runnable items (respecting `!if` filters), then exit |
| `-print <selector>` | Print the item's command (placeholders kept) without running it |
| `-exec <selector>` | Run the item directly without the interactive UI; the child exit code becomes this program's exit code |
| `-dry-run` | Dry run: only show what would be executed, never execute |
| `-ctx <env>` | Preselect a runtime environment declared by `$environments` |
| `-env KEY=VALUE` | Inject a variable (repeatable), highest priority, also feeds `{{placeholders}}` |
| `-yes` | In non-interactive mode, allow a command that requires confirmation |

---

## Non-interactive mode

For scripts, CI and other programs: no TUI, no raw terminal mode, no ANSI escapes at all.

```powershell
wingmenu --list                          # list the paths of all runnable items
wingmenu --list --ctx prod               # filter by a runtime environment
wingmenu --print "Git/Status"            # print the command without running it
wingmenu --exec  "Git/Status"            # run it, passing the exit code through
wingmenu --exec 2 --dry-run              # select item 2 by index, print only
wingmenu --exec deploy --env NAME=api    # inject variables / fill placeholders
wingmenu --exec "Force push" --yes
```

Selector resolution (case-insensitive, spaces ignored, `\` treated as `/`):

1. full path (submenu titles joined by `/`, **group headers excluded**);
2. unique suffix (`Status` matches `Git/Status`);
3. unique substring;
4. index (matching `--list` output order, 1-based).

Multiple matches produce an ambiguity error listing every candidate. Exit codes:

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Argument / menu / variable parsing error |
| 2 | Command-line usage error (too many positional arguments, flag parse failure) |
| 3 | Command requires confirmation and `--yes` was not given |
| 130 | Interrupted with Ctrl+C in interactive mode |
| other | With `--exec`, the child process's own exit code |

---

## Project Structure

```
wingmenu/
├── main.go               # Entry point: flag parsing, precedence merging, terminal state, interactive loop
├── menu.go               # Menu parsing: !include expansion, heredoc extraction, !exec / !menu, tree building
├── vars.go               # Variable scopes, ${} expansion, {{}} placeholders, $set/$unset, snapshots
├── condition.go          # !if expressions: lexer → recursive-descent parser → evaluator
├── view.go               # Visible-item view: condition filtering, movement/group jump, fuzzy matching
├── render.go             # ANSI rendering, light markdown, search highlighting
├── config.go             # .wing.conf parsing, theme parsing, menu/config resolution
├── i18n.go               # Language key constants + built-in English fallback
├── keys.go               # Key reading, confirmation dialog, single/multi/text input
├── exec.go               # Dangerous-command detection, execution, dynamic-menu output capture
├── cli.go                # Non-interactive mode: --list / --print / --exec and selector resolution
├── feature_windows.go    # Windows: cmd command construction, code-page decoding, stdin probe
├── feature_unix.go       # Unix: sh -c command construction, poll-based stdin probe
├── .wing.conf            # Sample config: global defaults + Chinese/English packs + theme
├── .wing.menu.example    # Full-syntax example menu (copy and rename to start)
├── .wing.menu.default    # Example fallback menu
├── wing.d/
│   └── demo_project.menu # !menu / !include demo submenu
├── go.mod
└── go.sum
```

---

## FAQ

**Q: I edited `.wing.menu` but the menu did not change.**
A: Press `r` in the menu to reload (variables changed by `$set` and the selected environment are preserved; `!exec` submenus regenerate the next time you enter them). Changes to language packs or the theme in `.wing.conf` require **restarting** the program.

**Q: `--exec` exits with code 3 and the command never runs.**
A: A confirmation policy matched. Add `--yes` once you are sure, e.g. `wingmenu --exec "Force push" --yes`.

**Q: `--exec` reports `missing value for "name"`.**
A: Non-interactive mode never prompts. Provide the value with `--env name=value`; for a `$environments` environment, preselect it with `--ctx <name>`.

**Q: Why is an undefined variable left as `${xxx}`?**
A: By design — it surfaces typos and lets `${...}` pass through untouched to downstream tools (templates, scripts). Use `--dry-run` to check the expanded result.

**Q: Why don't `!exec`-generated items show up in `--list`?**
A: Dynamic items are only known after running the generator, so they cannot be enumerated statically. The statically written indented items below `!exec` are known and are listed, and `--print` / `--exec` work for them too.

**Q: Why can't a `!menu` item be executed with `--exec`?**
A: `!menu` is a view switch (enter a submenu, restore variables on return) and only makes sense interactively. Non-interactive mode reports an error and exits.

**Q: Chinese filenames look garbled in a dynamic menu on Windows.**
A: Output is already converted from the console code page (e.g. GBK) to UTF-8. If it still looks wrong, make the terminal and code page agree (`chcp 65001` before running) or switch to Windows Terminal.

**Q: `-single false` has no effect.**
A: Go's `flag` convention requires the equals sign for booleans: `-single=false`. With a space, `false` becomes a positional argument (and triggers "too many positional arguments").

**Q: Commands with quotes or pipes behave inconsistently on Windows.**
A: When a command contains shell metacharacters (`|` `&` `>` `<` `^`), the whole string is handed to `cmd /c` verbatim, so quoting and escaping are yours to handle. Without metacharacters the line is tokenized and re-joined safely. For portable commands, wrap arguments containing spaces in double quotes.

**Q: A failing `!exec` generator locks me out of the submenu — really?**
A: No. A failure only prints one error line at the top (including the child's stderr); the statically written indented items below remain usable, so one broken generator cannot lock the whole submenu.
