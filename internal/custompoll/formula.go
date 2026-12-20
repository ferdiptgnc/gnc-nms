// Package custompoll runs SNMP pollers that GNC staff define as data:
// validation, formulas, conversion, samples and scheduling.
package custompoll

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// MaxFormulaLen bounds formula source length in bytes.
const MaxFormulaLen = 200

// Expr is a parsed formula. The grammar is numbers, field names, + - * /,
// parentheses, unary minus, min(a,b), max(a,b) and abs(a). It is evaluated by
// walking the tree: there is no eval and no reflection.
type Expr struct {
	root node
	vars []string
}

type node interface {
	eval(vars map[string]float64) (float64, bool)
}

type num float64

func (n num) eval(map[string]float64) (float64, bool) { return float64(n), true }

type ref string

func (r ref) eval(vars map[string]float64) (float64, bool) {
	v, ok := vars[string(r)]
	return v, ok && finite(v)
}

type neg struct{ x node }

func (n neg) eval(vars map[string]float64) (float64, bool) {
	v, ok := n.x.eval(vars)
	return -v, ok
}

type binary struct {
	op   byte
	l, r node
}

func (b binary) eval(vars map[string]float64) (float64, bool) {
	l, ok := b.l.eval(vars)
	if !ok {
		return 0, false
	}
	r, ok := b.r.eval(vars)
	if !ok {
		return 0, false
	}
	var v float64
	switch b.op {
	case '+':
		v = l + r
	case '-':
		v = l - r
	case '*':
		v = l * r
	case '/':
		if r == 0 {
			return 0, false
		}
		v = l / r
	}
	return v, finite(v)
}

type call struct {
	fn   string
	args []node
}

func (c call) eval(vars map[string]float64) (float64, bool) {
	vals := make([]float64, len(c.args))
	for i, a := range c.args {
		v, ok := a.eval(vars)
		if !ok {
			return 0, false
		}
		vals[i] = v
	}
	switch c.fn {
	case "min":
		return math.Min(vals[0], vals[1]), true
	case "max":
		return math.Max(vals[0], vals[1]), true
	default: // abs
		return math.Abs(vals[0]), true
	}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

var funcArity = map[string]int{"min": 2, "max": 2, "abs": 1}

// Eval computes the formula. ok is false when an input is missing, a division
// by zero happens, or the result is not a finite number: no value, not 0.
func (e *Expr) Eval(vars map[string]float64) (float64, bool) {
	return e.root.eval(vars)
}

// Vars returns the field names the formula reads, sorted.
func (e *Expr) Vars() []string { return append([]string(nil), e.vars...) }

type token struct {
	kind byte // 'n' number, 'i' identifier, or the operator character; 0 = end
	text string
	pos  int
}

func tokenize(src string) ([]token, error) {
	var out []token
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t':
			i++
		case strings.IndexByte("+-*/(),", c) >= 0:
			out = append(out, token{kind: c, text: string(c), pos: i})
			i++
		case c == '.' || (c >= '0' && c <= '9'):
			j := i
			for j < len(src) && (src[j] == '.' || (src[j] >= '0' && src[j] <= '9')) {
				j++
			}
			if j < len(src) && (src[j] == 'e' || src[j] == 'E') {
				k := j + 1
				if k < len(src) && (src[k] == '+' || src[k] == '-') {
					k++
				}
				if k < len(src) && src[k] >= '0' && src[k] <= '9' {
					for k < len(src) && src[k] >= '0' && src[k] <= '9' {
						k++
					}
					j = k
				}
			}
			out = append(out, token{kind: 'n', text: src[i:j], pos: i})
			i = j
		case c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
			j := i
			for j < len(src) && (src[j] == '_' || (src[j] >= 'a' && src[j] <= 'z') || (src[j] >= 'A' && src[j] <= 'Z') || (src[j] >= '0' && src[j] <= '9')) {
				j++
			}
			out = append(out, token{kind: 'i', text: src[i:j], pos: i})
			i = j
		default:
			return nil, fmt.Errorf("karakter tidak dikenal di posisi %d", i+1)
		}
	}
	return append(out, token{pos: len(src)}), nil
}

type parser struct {
	toks    []token
	at      int
	allowed map[string]bool
	seen    map[string]bool
}

func (p *parser) peek() token { return p.toks[p.at] }
func (p *parser) next() token { t := p.toks[p.at]; p.at++; return t }

// ParseFormula parses src. Only names in allowed may be referenced.
func ParseFormula(src string, allowed map[string]bool) (*Expr, error) {
	if strings.TrimSpace(src) == "" {
		return nil, fmt.Errorf("rumus kosong")
	}
	if len(src) > MaxFormulaLen {
		return nil, fmt.Errorf("rumus terlalu panjang (maksimal %d karakter)", MaxFormulaLen)
	}
	toks, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks, allowed: allowed, seen: map[string]bool{}}
	root, err := p.expr()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != 0 {
		return nil, fmt.Errorf("tidak terduga %q di posisi %d", t.text, t.pos+1)
	}
	vars := make([]string, 0, len(p.seen))
	for v := range p.seen {
		vars = append(vars, v)
	}
	sort.Strings(vars)
	return &Expr{root: root, vars: vars}, nil
}

func (p *parser) expr() (node, error) {
	l, err := p.term()
	if err != nil {
		return nil, err
	}
	for k := p.peek().kind; k == '+' || k == '-'; k = p.peek().kind {
		p.next()
		r, err := p.term()
		if err != nil {
			return nil, err
		}
		l = binary{op: k, l: l, r: r}
	}
	return l, nil
}

func (p *parser) term() (node, error) {
	l, err := p.unary()
	if err != nil {
		return nil, err
	}
	for k := p.peek().kind; k == '*' || k == '/'; k = p.peek().kind {
		p.next()
		r, err := p.unary()
		if err != nil {
			return nil, err
		}
		l = binary{op: k, l: l, r: r}
	}
	return l, nil
}

func (p *parser) unary() (node, error) {
	if p.peek().kind == '-' {
		p.next()
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return neg{x}, nil
	}
	return p.primary()
}

func (p *parser) primary() (node, error) {
	t := p.next()
	switch t.kind {
	case 'n':
		v, err := strconv.ParseFloat(t.text, 64)
		if err != nil || !finite(v) {
			return nil, fmt.Errorf("angka tidak valid %q", t.text)
		}
		return num(v), nil
	case 'i':
		if p.peek().kind == '(' {
			return p.call(t)
		}
		if !p.allowed[t.text] {
			return nil, fmt.Errorf("nama tidak dikenal %q (hanya field gauge yang bukan rumus)", t.text)
		}
		p.seen[t.text] = true
		return ref(t.text), nil
	case '(':
		x, err := p.expr()
		if err != nil {
			return nil, err
		}
		if p.next().kind != ')' {
			return nil, fmt.Errorf("kurung tutup hilang")
		}
		return x, nil
	case 0:
		return nil, fmt.Errorf("rumus tidak lengkap")
	}
	return nil, fmt.Errorf("tidak terduga %q di posisi %d", t.text, t.pos+1)
}

func (p *parser) call(name token) (node, error) {
	arity, ok := funcArity[name.text]
	if !ok {
		return nil, fmt.Errorf("fungsi tidak dikenal %q (pakai min, max, atau abs)", name.text)
	}
	p.next() // (
	var args []node
	for {
		a, err := p.expr()
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		if p.peek().kind != ',' {
			break
		}
		p.next()
	}
	if p.next().kind != ')' {
		return nil, fmt.Errorf("kurung tutup hilang setelah %s(", name.text)
	}
	if len(args) != arity {
		return nil, fmt.Errorf("%s butuh %d argumen", name.text, arity)
	}
	return call{fn: name.text, args: args}, nil
}
