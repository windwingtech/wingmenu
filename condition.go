package main

import (
	"fmt"
	"os"
	"strings"
)

// ========== !if 条件表达式 ==========
// 语法（递归下降）：
//   expr        := orExpr
//   orExpr      := andExpr ( '||' andExpr )*
//   andExpr     := unary ( '&&' unary )*
//   unary       := '!' unary | primary
//   primary     := '(' expr ')' | func '(' arg ')' | operand ( ('=='|'!=') operand )?
//   operand     := ${var} | "字面量" | 裸词
//
// 裸词解析规则：先按变量名查变量表（这样 os / arch / cwd / env / lang 这些内置变量可直接裸写），
// 查不到才当作字面量字符串，因此 `os == windows` 与 `${env} == prod` 都能自然工作。

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokVarRef
	tokWord
	tokFunc
	tokOp
)

type token struct {
	kind tokenKind
	val  string
}

// lexCond 把表达式切成 token 流
func lexCond(s string) ([]token, error) {
	var toks []token
	i, n := 0, len(s)
	for i < n {
		prev := i
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++

		// ${变量名}
		case c == '$' && i+1 < n && s[i+1] == '{':
			end := strings.IndexByte(s[i+2:], '}')
			if end < 0 {
				return nil, fmt.Errorf("未闭合的 ${...}")
			}
			name := strings.TrimSpace(s[i+2 : i+2+end])
			if name == "" {
				return nil, fmt.Errorf("变量名为空")
			}
			toks = append(toks, token{tokVarRef, name})
			i = i + 2 + end + 1

		// "带引号字面量"
		case c == '"' || c == '\'':
			quote := c
			i++
			var sb strings.Builder
			closed := false
			for i < n {
				if s[i] == '\\' && i+1 < n {
					sb.WriteByte(s[i+1])
					i += 2
					continue
				}
				if s[i] == quote {
					closed = true
					i++
					break
				}
				sb.WriteByte(s[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("未闭合的引号")
			}
			toks = append(toks, token{tokWord, sb.String()})

		case strings.HasPrefix(s[i:], "=="):
			toks = append(toks, token{tokOp, "=="})
			i += 2
		case strings.HasPrefix(s[i:], "!="):
			toks = append(toks, token{tokOp, "!="})
			i += 2
		case strings.HasPrefix(s[i:], "&&"):
			toks = append(toks, token{tokOp, "&&"})
			i += 2
		case strings.HasPrefix(s[i:], "||"):
			toks = append(toks, token{tokOp, "||"})
			i += 2
		case c == '!' || c == '(' || c == ')' || c == ',':
			toks = append(toks, token{tokOp, string(c)})
			i++

		default:
			// 裸词：读到空白或任一运算符为止
			start := i
			for i < n {
				ch := s[i]
				if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
					break
				}
				if ch == '=' || ch == '!' || ch == '&' || ch == '|' || ch == '(' || ch == ')' || ch == ',' {
					break
				}
				if ch == '$' && i+1 < n && s[i+1] == '{' {
					break
				}
				i++
			}
			word := s[start:i]
			if i < n && s[i] == '(' {
				toks = append(toks, token{tokFunc, word})
			} else {
				toks = append(toks, token{tokWord, word})
			}
		}

		// 保证游标一定前进，杜绝死循环
		if i == prev {
			return nil, fmt.Errorf("无法识别的字符 %q", string(c))
		}
	}
	return append(toks, token{tokEOF, ""}), nil
}

// condEnv 条件求值上下文
type condEnv struct {
	vars *VarSet
}

// condOperand 操作数：变量引用或字面量
type condOperand struct {
	isVar bool
	value string
}

func (o condOperand) resolve(env *condEnv) string {
	if o.isVar {
		return env.vars.Lookup(o.value)
	}
	// 裸词：先当变量名查一次，查不到才当字面量（使 os/arch/cwd/env/lang 可裸写）
	if val, ok := env.vars.GetVar(o.value); ok {
		return val
	}
	return o.value
}

type condNode interface {
	eval(env *condEnv) bool
}

type condOrNode struct{ items []condNode }

func (n *condOrNode) eval(env *condEnv) bool {
	for _, it := range n.items {
		if it.eval(env) { // 短路
			return true
		}
	}
	return false
}

type condAndNode struct{ items []condNode }

func (n *condAndNode) eval(env *condEnv) bool {
	for _, it := range n.items {
		if !it.eval(env) { // 短路
			return false
		}
	}
	return true
}

type condNotNode struct{ inner condNode }

func (n *condNotNode) eval(env *condEnv) bool { return !n.inner.eval(env) }

type condCmpNode struct {
	left, right condOperand
	op          string
}

func (n *condCmpNode) eval(env *condEnv) bool {
	l := strings.TrimSpace(n.left.resolve(env))
	r := strings.TrimSpace(n.right.resolve(env))
	// 比较不区分大小写，便于 `os == Windows` 这类写法
	eq := strings.EqualFold(l, r)
	if n.op == "!=" {
		return !eq
	}
	return eq
}

// condTruthyNode 单个操作数的真值判断：非空且不是 false/0/no/off 即为真
type condTruthyNode struct{ op condOperand }

func (n *condTruthyNode) eval(env *condEnv) bool {
	v := strings.TrimSpace(n.op.resolve(env))
	if v == "" {
		return false
	}
	switch strings.ToLower(v) {
	case "false", "0", "no", "off":
		return false
	}
	return true
}

// condFuncNode 内置条件函数
type condFuncNode struct {
	name string
	arg  condOperand
}

func (n *condFuncNode) eval(env *condEnv) bool {
	// defined 需要的是变量名本身，而不是变量值，故单独处理
	if n.name == "defined" {
		name := n.arg.value
		if !n.arg.isVar {
			name = strings.TrimSpace(n.arg.value)
		}
		return env.vars.Defined(name)
	}
	v := n.arg.resolve(env)
	switch n.name {
	case "exists":
		_, err := os.Stat(v)
		return err == nil
	case "dir":
		fi, err := os.Stat(v)
		return err == nil && fi.IsDir()
	case "file":
		fi, err := os.Stat(v)
		return err == nil && !fi.IsDir()
	case "getenv":
		return strings.TrimSpace(os.Getenv(v)) != ""
	case "empty":
		return strings.TrimSpace(v) == ""
	}
	return false
}

// conditionFuncs 支持的条件函数及其参数个数（均为单参数）
var conditionFuncs = map[string]bool{
	"exists": true, "dir": true, "file": true,
	"defined": true, "getenv": true, "empty": true,
}

// Condition 一条已编译的条件
type Condition struct {
	raw  string
	root condNode
	err  error
}

// ParseCondition 解析条件表达式；返回 nil 表示"无条件"
func ParseCondition(raw string) *Condition {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	c := &Condition{raw: raw}
	toks, err := lexCond(raw)
	if err != nil {
		c.err = err
		return c
	}
	p := &condParser{toks: toks}
	node, err := p.parseOr()
	if err != nil {
		c.err = err
		return c
	}
	if p.peek().kind != tokEOF {
		c.err = fmt.Errorf("多余的内容 %q", p.peek().val)
		return c
	}
	c.root = node
	return c
}

// Err 返回解析错误，nil 表示解析成功
func (c *Condition) Err() error {
	if c == nil {
		return nil
	}
	return c.err
}

// Eval 求值。无条件、或表达式解析失败（fail-open，避免菜单项静默消失）时返回 true
func (c *Condition) Eval(env *condEnv) bool {
	if c == nil || c.root == nil {
		return true
	}
	return c.root.eval(env)
}

// condParser 递归下降解析器
type condParser struct {
	toks []token
	pos  int
}

func (p *condParser) peek() token { return p.toks[p.pos] }

func (p *condParser) next() token {
	t := p.toks[p.pos]
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

// matchOp 若当前 token 是指定运算符则消费
func (p *condParser) matchOp(op string) bool {
	t := p.peek()
	if t.kind == tokOp && t.val == op {
		p.next()
		return true
	}
	return false
}

func (p *condParser) parseOr() (condNode, error) {
	first, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	if !p.matchOp("||") {
		return first, nil
	}
	items := []condNode{first}
	for {
		n, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		items = append(items, n)
		if !p.matchOp("||") {
			break
		}
	}
	return &condOrNode{items: items}, nil
}

func (p *condParser) parseAnd() (condNode, error) {
	first, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	if !p.matchOp("&&") {
		return first, nil
	}
	items := []condNode{first}
	for {
		n, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		items = append(items, n)
		if !p.matchOp("&&") {
			break
		}
	}
	return &condAndNode{items: items}, nil
}

func (p *condParser) parseUnary() (condNode, error) {
	if p.matchOp("!") {
		inner, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &condNotNode{inner: inner}, nil
	}
	return p.parsePrimary()
}

func (p *condParser) parsePrimary() (condNode, error) {
	t := p.peek()

	switch {
	case t.kind == tokOp && t.val == "(":
		p.next()
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if !p.matchOp(")") {
			return nil, fmt.Errorf("缺少右括号")
		}
		return inner, nil

	case t.kind == tokFunc:
		p.next()
		name := t.val
		if !conditionFuncs[name] {
			return nil, fmt.Errorf("未知的条件函数 %s()", name)
		}
		if !p.matchOp("(") {
			return nil, fmt.Errorf("%s 缺少左括号", name)
		}
		argTok := p.next()
		arg, err := tokenToOperand(argTok)
		if err != nil {
			return nil, err
		}
		if p.matchOp(",") {
			return nil, fmt.Errorf("%s() 只接受一个参数", name)
		}
		if !p.matchOp(")") {
			return nil, fmt.Errorf("%s 缺少右括号", name)
		}
		return &condFuncNode{name: name, arg: arg}, nil
	}

	left, err := tokenToOperand(t)
	if err != nil {
		return nil, err
	}
	p.next()

	op := p.peek()
	if op.kind == tokOp && (op.val == "==" || op.val == "!=") {
		p.next()
		right, err := tokenToOperand(p.peek())
		if err != nil {
			return nil, err
		}
		p.next()
		return &condCmpNode{left: left, right: right, op: op.val}, nil
	}
	return &condTruthyNode{op: left}, nil
}

// tokenToOperand 把 token 转成操作数
func tokenToOperand(t token) (condOperand, error) {
	switch t.kind {
	case tokVarRef:
		return condOperand{isVar: true, value: t.val}, nil
	case tokWord:
		return condOperand{isVar: false, value: t.val}, nil
	}
	return condOperand{}, fmt.Errorf("此处需要一个变量或字面量，实际是 %q", t.val)
}
