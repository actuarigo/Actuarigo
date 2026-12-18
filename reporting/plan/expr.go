package plan

// when: is a tiny expression language, not a scripting language:
//
//	setting.<name> == <literal>     a declared setting equals a value
//	<step id>                       a derived boolean
//	not <expr>   <expr> and <expr>   <expr> or <expr>   ( <expr> )
//
// and binds tighter than or. Anything else is refused with its column.

import (
	"fmt"
	"strings"
)

// Expr is a parsed when expression. Op is "cmp" (Setting == Value), "ref"
// (a step id in Step), "not" (L), "and" or "or" (L, R).
type Expr struct {
	Op      string
	Setting string
	Value   string
	Step    string
	L, R    *Expr
}

// Refs returns the settings and the step ids the expression reads, in
// order of appearance, each once.
func (e *Expr) Refs() (settings, steps []string) {
	seenS, seenT := map[string]bool{}, map[string]bool{}
	var walk func(*Expr)
	walk = func(x *Expr) {
		if x == nil {
			return
		}
		switch x.Op {
		case "cmp":
			if !seenS[x.Setting] {
				seenS[x.Setting] = true
				settings = append(settings, x.Setting)
			}
		case "ref":
			if !seenT[x.Step] {
				seenT[x.Step] = true
				steps = append(steps, x.Step)
			}
		}
		walk(x.L)
		walk(x.R)
	}
	walk(e)
	return settings, steps
}

type token struct {
	text   string
	col    int  // 1-based
	quoted bool // a quoted string literal
}

func lex(src string) ([]token, error) {
	var out []token
	rs := []rune(src)
	for i := 0; i < len(rs); {
		c := rs[i]
		switch {
		case c == ' ' || c == '\t':
			i++
		case c == '(' || c == ')':
			out = append(out, token{text: string(c), col: i + 1})
			i++
		case c == '=':
			if i+1 < len(rs) && rs[i+1] == '=' {
				out = append(out, token{text: "==", col: i + 1})
				i += 2
			} else {
				return nil, fmt.Errorf("column %d: a single = (write ==)", i+1)
			}
		case c == '\'' || c == '"':
			j := i + 1
			for j < len(rs) && rs[j] != c {
				j++
			}
			if j == len(rs) {
				return nil, fmt.Errorf("column %d: a quoted value that is never closed", i+1)
			}
			out = append(out, token{text: string(rs[i+1 : j]), col: i + 1, quoted: true})
			i = j + 1
		case isWord(c):
			j := i
			for j < len(rs) && isWord(rs[j]) {
				j++
			}
			out = append(out, token{text: string(rs[i:j]), col: i + 1})
			i = j
		default:
			return nil, fmt.Errorf("column %d: %q is not part of the when language (setting.<name> == <value>, a step id, not, and, or, parentheses)", i+1, string(c))
		}
	}
	return out, nil
}

func isWord(c rune) bool {
	return c == '_' || c == '.' || c == '-' || c == '@' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

type exprParser struct {
	toks []token
	i    int
	end  int // column just past the text
}

// ParseWhen parses a when expression. The error names the column.
func ParseWhen(src string) (*Expr, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 {
		return nil, fmt.Errorf("column 1: an empty when")
	}
	p := &exprParser{toks: toks, end: len([]rune(src)) + 1}
	e, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.i < len(p.toks) {
		t := p.toks[p.i]
		return nil, fmt.Errorf("column %d: unexpected %q after a complete expression", t.col, t.text)
	}
	return e, nil
}

func (p *exprParser) peek() (token, bool) {
	if p.i < len(p.toks) {
		return p.toks[p.i], true
	}
	return token{col: p.end}, false
}

func (p *exprParser) word(w string) bool {
	t, ok := p.peek()
	return ok && !t.quoted && t.text == w
}

func (p *exprParser) or() (*Expr, error) {
	l, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.word("or") {
		p.i++
		r, err := p.and()
		if err != nil {
			return nil, err
		}
		l = &Expr{Op: "or", L: l, R: r}
	}
	return l, nil
}

func (p *exprParser) and() (*Expr, error) {
	l, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.word("and") {
		p.i++
		r, err := p.unary()
		if err != nil {
			return nil, err
		}
		l = &Expr{Op: "and", L: l, R: r}
	}
	return l, nil
}

func (p *exprParser) unary() (*Expr, error) {
	if p.word("not") {
		p.i++
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &Expr{Op: "not", L: x}, nil
	}
	t, ok := p.peek()
	if !ok {
		return nil, fmt.Errorf("column %d: the expression ends where a setting, a step id, not or ( was expected", t.col)
	}
	if t.text == "(" && !t.quoted {
		p.i++
		x, err := p.or()
		if err != nil {
			return nil, err
		}
		c, ok := p.peek()
		if !ok || c.text != ")" || c.quoted {
			return nil, fmt.Errorf("column %d: ) expected to close the ( at column %d", c.col, t.col)
		}
		p.i++
		return x, nil
	}
	if t.quoted || t.text == ")" || t.text == "==" || t.text == "and" || t.text == "or" {
		return nil, fmt.Errorf("column %d: unexpected %q where a setting, a step id, not or ( was expected", t.col, t.text)
	}
	p.i++
	if name, isSetting := strings.CutPrefix(t.text, "setting."); isSetting {
		if !settingName.MatchString(name) {
			return nil, fmt.Errorf("column %d: %q is not a setting name (lower case letters, digits and _)", t.col, t.text)
		}
		eq, ok := p.peek()
		if !ok || eq.text != "==" || eq.quoted {
			return nil, fmt.Errorf("column %d: == and a value expected after %s", eq.col, t.text)
		}
		p.i++
		v, ok := p.peek()
		if !ok || v.text == "(" && !v.quoted || v.text == ")" && !v.quoted || v.text == "==" && !v.quoted || !v.quoted && (v.text == "and" || v.text == "or" || v.text == "not") {
			return nil, fmt.Errorf("column %d: a value (a number, a word or a quoted text) expected after ==", v.col)
		}
		p.i++
		return &Expr{Op: "cmp", Setting: name, Value: v.text}, nil
	}
	if step, rung, ok := SplitRungRef(t.text); ok && stepID.MatchString(step) && stepID.MatchString(rung) {
		return &Expr{Op: "ref", Step: t.text}, nil // a step on a rung of the analysis of change
	}
	if !stepID.MatchString(t.text) {
		return nil, fmt.Errorf("column %d: %q is neither setting.<name> == <value> nor a step id", t.col, t.text)
	}
	return &Expr{Op: "ref", Step: t.text}, nil
}
