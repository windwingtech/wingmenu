package main

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// ========== 按键读取 ==========

// escWaitTimeout ESC 之后等待后续字节的时长。
// 旧实现固定 50ms 且在慢速 SSH / 高延迟终端下会把方向键误判成 ESC（等于退出菜单）；
// 这里放宽到 200ms，并且一旦收到 CSI/SS3 引导符就改为阻塞读取剩余字节，
// 从根本上消除"方向键偶发变退出"的问题。
const escWaitTimeout = 200 * time.Millisecond

// maxCSI 单条转义序列的最大长度，防御异常输入
const maxCSI = 32

// readKey 逐字节读取按键，返回语义化的键名。
// 返回规则：方向键等返回大写键名（UP/DOWN/...），可打印字符原样返回（含多字节 UTF-8）。
func readKey() (string, error) {
	b, err := readByte()
	if err != nil {
		return "", err
	}

	switch {
	case b == 0x03:
		return "CTRLC", nil
	case b == 0x09:
		return "TAB", nil
	case b == 0x08 || b == 0x7f:
		return "BACKSPACE", nil
	case b == '\r' || b == '\n':
		return "ENTER", nil
	case b == 0x1b:
		return readEscapeSequence()
	case b < 0x20:
		return "", nil
	case b < 0x80:
		return string(b), nil
	default:
		// 多字节 UTF-8（例如中文输入），补齐后续字节后整串返回
		return readUTF8Rune(b)
	}
}

// readByte 读一个字节
func readByte() (byte, error) {
	var b [1]byte
	if _, err := os.Stdin.Read(b[:]); err != nil {
		return 0, err
	}
	return b[0], nil
}

// readUTF8Rune 读取一个完整的 UTF-8 字符
func readUTF8Rune(lead byte) (string, error) {
	need := 1
	switch {
	case lead >= 0xF0:
		need = 4
	case lead >= 0xE0:
		need = 3
	case lead >= 0xC0:
		need = 2
	}
	buf := []byte{lead}
	for i := 1; i < need; i++ {
		b, err := readByte()
		if err != nil {
			break
		}
		buf = append(buf, b)
	}
	r, _ := utf8.DecodeRune(buf)
	if r == utf8.RuneError {
		return "", nil
	}
	return string(r), nil
}

// readEscapeSequence 解析 ESC 起始的转义序列。
// 按 ANSI CSI 规范消费到终结字节（0x40~0x7E），因此 \x1b[1;5A 这类组合键也能正确识别，
// 而不会像旧实现那样读到一半就丢弃。
func readEscapeSequence() (string, error) {
	if !waitStdinReadable(escWaitTimeout) {
		return "ESC", nil // 超时内没有后续字节，判定为单独的 Esc 键
	}
	b, err := readByte()
	if err != nil {
		return "ESC", nil
	}

	switch b {
	case '[': // CSI：ESC [ 参数... 终结符
		return readCSI()
	case 'O': // SS3：ESC O 单字符（部分终端的方向键）
		c, err := readByte()
		if err != nil {
			return "ESC", nil
		}
		return mapSS3(c), nil
	default:
		// ESC 后跟普通字符，按 Alt+<键> 处理，不作为独立 Esc
		return "", nil
	}
}

// readCSI 读取 CSI 序列的参数与终结符
func readCSI() (string, error) {
	var params []byte
	for i := 0; i < maxCSI; i++ {
		c, err := readByte()
		if err != nil {
			return "ESC", nil
		}
		if c >= 0x40 && c <= 0x7e { // 终结字节
			return mapCSI(string(params), c), nil
		}
		params = append(params, c)
	}
	return "", nil
}

// mapCSI 把 CSI 参数与终结符映射为语义键名
func mapCSI(params string, final byte) string {
	switch final {
	case 'A':
		return "UP"
	case 'B':
		return "DOWN"
	case 'C':
		return "RIGHT"
	case 'D':
		return "LEFT"
	case 'H':
		return "HOME"
	case 'F':
		return "END"
	case '~':
		switch params {
		case "1", "7":
			return "HOME"
		case "2":
			return "INSERT"
		case "3":
			return "DELETE"
		case "4", "8":
			return "END"
		case "5":
			return "PGUP"
		case "6":
			return "PGDN"
		}
	}
	return ""
}

// mapSS3 映射 ESC O 形式的方向键
func mapSS3(c byte) string {
	switch c {
	case 'A':
		return "UP"
	case 'B':
		return "DOWN"
	case 'C':
		return "RIGHT"
	case 'D':
		return "LEFT"
	case 'H':
		return "HOME"
	case 'F':
		return "END"
	}
	return ""
}

// ========== 高危命令确认弹窗 ==========

// confirmDialog 弹出确认提示，只有明确按下 y 才返回 true。
// 回车默认按"否"处理，避免误触确认高危操作。
func confirmDialog(prompt string, lang *Lang) bool {
	fmt.Print("\n")
	fmt.Printf("%s  ⚠ %s%s\n", theme.Error, lang.t(LangKeyConfirmTitle), theme.Reset)
	for _, line := range strings.Split(prompt, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fmt.Printf("%s    %s%s\n", theme.Error, line, theme.Reset)
	}
	fmt.Printf("%s    %s%s\n", theme.Dim, lang.t(LangKeyConfirmHint), theme.Reset)

	for {
		key, err := readKey()
		if err != nil {
			return false
		}
		switch key {
		case "y", "Y":
			return true
		case "n", "N", "ESC", "CTRLC", "ENTER":
			return false
		}
	}
}

// ========== 交互式参数输入 ==========

// readParamSelect 单选：↑↓ 移动、回车确认、数字快捷、Esc 取消
func readParamSelect(name string, options []string, lang *Lang) (string, bool) {
	if len(options) == 0 {
		return "", false
	}
	sel := 0
	lineCount := len(options) + 2
	first := true
	for {
		if !first {
			fmt.Printf("\033[%dA", lineCount)
		}
		first = false

		fmt.Print("\r\x1b[K" + theme.Title + lang.tf(LangKeySelectPrompt, name) + theme.Reset + "\n")
		width := len(fmt.Sprint(len(options)))
		for i, opt := range options {
			if i == sel {
				fmt.Printf("%s> %*d. %s%s\n", theme.Selected, width, i+1, opt, theme.Reset)
			} else {
				fmt.Printf("%s  %*d. %s%s\n", theme.Item, width, i+1, opt, theme.Reset)
			}
		}
		fmt.Printf("%s%s%s\n", theme.Dim, lang.t(LangKeySelectHint), theme.Reset)

		key, err := readKey()
		if err != nil {
			return "", false
		}
		switch key {
		case "UP":
			if sel > 0 {
				sel--
			}
		case "DOWN":
			if sel < len(options)-1 {
				sel++
			}
		case "ENTER":
			return stripNote(options[sel]), true
		case "ESC", "CTRLC":
			return "ESC", false
		default:
			if n, ok := digitKey(key); ok && n >= 1 && n <= len(options) {
				return stripNote(options[n-1]), true
			}
		}
	}
}

// readParamMultiSelect 多选：空格切换、回车确认（至少选一项）、数字快捷、Esc 取消
func readParamMultiSelect(name string, options []string, lang *Lang) (string, bool) {
	if len(options) == 0 {
		return "", false
	}
	sel := 0
	checked := make([]bool, len(options))
	lineCount := len(options) + 2
	first := true
	for {
		if !first {
			fmt.Printf("\033[%dA", lineCount)
		}
		first = false
		fmt.Print("\r\x1b[K" + theme.Title + lang.tf(LangKeySelectPromptMulti, name) + theme.Reset + "\n")
		width := len(fmt.Sprint(len(options)))
		for i, opt := range options {
			mark := " "
			if checked[i] {
				mark = "x"
			}
			if i == sel {
				fmt.Printf("%s> [%s] %*d. %s%s\n", theme.Selected, mark, width, i+1, opt, theme.Reset)
			} else {
				fmt.Printf("%s  [%s] %*d. %s%s\n", theme.Item, mark, width, i+1, opt, theme.Reset)
			}
		}
		fmt.Printf("%s%s%s\n", theme.Dim, lang.t(LangKeySelectHintMulti), theme.Reset)

		key, err := readKey()
		if err != nil {
			return "", false
		}
		switch key {
		case "UP":
			if sel > 0 {
				sel--
			}
		case "DOWN":
			if sel < len(options)-1 {
				sel++
			}
		case " ":
			checked[sel] = !checked[sel]
		case "ENTER":
			var vals []string
			for i, o := range options {
				if checked[i] {
					vals = append(vals, stripNote(o))
				}
			}
			if len(vals) == 0 {
				continue // 一项都没选时不放行
			}
			return strings.Join(vals, " "), true
		case "ESC", "CTRLC":
			return "", false
		default:
			if n, ok := digitKey(key); ok && n >= 1 && n <= len(options) {
				checked[n-1] = !checked[n-1]
			}
		}
	}
}

// readParamInput 文本输入：回车确认（不允许空值）、Esc / Ctrl+C 取消、支持退格与中文
func readParamInput(prompt string) (string, bool) {
	colored := theme.Title + prompt + " " + theme.Reset
	fmt.Print(colored)
	var sb strings.Builder
	for {
		b, err := readByte()
		if err != nil {
			return "", false
		}
		switch {
		case b == 0x1b, b == 0x03:
			fmt.Println()
			return "", false

		case b == '\r' || b == '\n':
			if strings.TrimSpace(sb.String()) == "" {
				fmt.Println() // 空输入不接受，重新提示
				sb.Reset()
				fmt.Print(colored)
				continue
			}
			fmt.Println()
			return sb.String(), true

		case b == 0x08 || b == 0x7f:
			runes := []rune(sb.String())
			if len(runes) > 0 {
				runes = runes[:len(runes)-1]
				sb.Reset()
				sb.WriteString(string(runes))
				fmt.Print("\r\x1b[K" + colored + sb.String())
			}

		case b < 0x20:
			// 其它控制字符忽略

		default:
			if b < 0x80 {
				sb.WriteByte(b)
				fmt.Print(string(b))
				continue
			}
			s, err := readUTF8Rune(b)
			if err != nil || s == "" {
				continue
			}
			sb.WriteString(s)
			fmt.Print(s)
		}
	}
}

// digitKey 把单个数字字符键转换为数值
func digitKey(key string) (int, bool) {
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		return int(key[0] - '0'), true
	}
	return 0, false
}
