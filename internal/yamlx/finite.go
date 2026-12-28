package yamlx

// Text becomes a number through one parser that rejects NaN and ±Inf
// (the project rules, Conventions): ParseFinite for CSV and in-force text, and
// CheckFinite, a scan of a YAML file's parsed tree before it is decoded, for
// YAML. No strconv.ParseFloat outside this package (an archtest checks).

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// ErrNotFinite is ParseFinite's error for text that reads as NaN or ±Inf.
var ErrNotFinite = errors.New("is not a finite number")

// ParseFinite parses text as strconv.ParseFloat does (it trims nothing: a
// caller that trims keeps trimming), and returns ErrNotFinite for NaN or
// ±Inf ("nan", "inf", "Infinity", in any case). A number too large for a
// float64 ("1e400") is strconv's range error, as before.
func ParseFinite(text string) (float64, error) {
	x, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return x, err
	}
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0, ErrNotFinite
	}
	return x, nil
}

// Number is the noun for a parse site's message: "finite number" when err
// is ErrNotFinite, else "number" ("%q is not a " + Number(err)).
func Number(err error) string {
	if errors.Is(err, ErrNotFinite) {
		return "finite number"
	}
	return "number"
}

// Numbers is Number's plural ("%q is not a list of " + Numbers(err)).
func Numbers(err error) string {
	if errors.Is(err, ErrNotFinite) {
		return "finite numbers"
	}
	return "numbers"
}

// YAMLNumber is a decoded YAML scalar (float64, int, int64 or uint64) as a
// float64, and whether it is a finite number: nil, NaN, ±Inf or any other
// string is not. A value from a file has passed CheckFinite already; this
// is the same refusal for a value that did not come from one.
//
// One string is a number: exponent form with no decimal point (3e+07,
// 1e-7). YAML 1.2 reads it as a number, but the YAML reader follows YAML
// 1.1, which wants a point in the mantissa (3.0e+07), and decodes it into
// an untyped value as text; a typed float field reads it as a number. So a
// setting typed as 3e+07 reads as a struct field's 3e+07 does.
func YAMLNumber(v any) (float64, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case int:
		f = float64(x)
	case int64:
		f = float64(x)
	case uint64:
		f = float64(x)
	case string:
		if !exponentNoPoint(x) {
			return 0, false
		}
		var err error
		if f, err = ParseFinite(x); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	return f, !math.IsNaN(f) && !math.IsInf(f, 0)
}

// exponentNoPoint is whether s is [-+]?digits[eE][-+]?digits: a number in
// exponent form with no decimal point, which YAML 1.2 reads as a number and
// the YAML reader (YAML 1.1) as text.
func exponentNoPoint(s string) bool {
	digits := func(s string) (string, bool) {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return s[i:], i > 0
	}
	sign := func(s string) string {
		if s != "" && (s[0] == '+' || s[0] == '-') {
			return s[1:]
		}
		return s
	}
	rest, ok := digits(sign(s))
	if !ok || rest == "" || (rest[0] != 'e' && rest[0] != 'E') {
		return false
	}
	rest, ok = digits(sign(rest[1:]))
	return ok && rest == ""
}

// CheckFinite scans a YAML file's text, before it is decoded, for a value
// the decoder would read as NaN or ±Inf: .nan and .inf in any of their
// forms, and an unquoted word such as NaN, inf or -Infinity. The error names
// the file, the line and the key path:
//
//	file.yaml:12: mortality.scalar = .nan is not a finite number
//
// A quoted string is text, and is left to the loader's own checks. Text
// that does not parse is left to the decoder, which reports it.
func CheckFinite(raw []byte, path string) error {
	if err := CheckEncoding(raw, path); err != nil {
		return err
	}
	f, err := parser.ParseBytes(WithoutMark(raw), 0)
	if err != nil {
		return nil
	}
	var errs []error
	for _, doc := range f.Docs {
		scanFinite(doc.Body, "", path, &errs, make(map[string]ast.Node))
	}
	return errors.Join(errs...)
}

func scanFinite(n ast.Node, at, path string, errs *[]error, anchors map[string]ast.Node) {
	if n == nil {
		return
	}
	switch x := n.(type) {
	case *ast.MappingNode:
		for _, v := range x.Values {
			scanFinite(v, at, path, errs, anchors)
		}
	case *ast.MappingValueNode:
		key := x.Key.GetToken().Value
		if s, ok := x.Key.(*ast.StringNode); ok {
			key = s.Value
		}
		if at != "" {
			key = at + "." + key
		}
		scanFinite(x.Value, key, path, errs, anchors)
	case *ast.SequenceNode:
		for i, v := range x.Values {
			scanFinite(v, fmt.Sprintf("%s[%d]", at, i), path, errs, anchors)
		}
	case *ast.AnchorNode:
		scanFinite(x.Value, at, path, errs, anchors)
		anchors[x.Name.GetToken().Value] = x.Value
	case *ast.TagNode:
		if _, numeric := numericTag(x); numeric {
			value, reason := taggedNumber(x, anchors)
			if value == nil {
				// A tag asks for a number even when its value is quoted.
				*errs = append(*errs, scalarError(x.Value, numericSetting(at), path, reason))
			}
		} else {
			scanFinite(x.Value, at, path, errs, anchors)
		}
	case *ast.NanNode, *ast.InfinityNode:
		*errs = append(*errs, notFinite(n, at, path, ""))
	case *ast.StringNode:
		tk := x.GetToken()
		if tk == nil || tk.Type != token.StringType { // quoted: text
			return
		}
		if plainNonFinite(x.Value) {
			*errs = append(*errs, notFinite(n, at, path, " (quote it if it is a name)"))
		}
	}
}

func plainNonFinite(s string) bool {
	_, err := ParseFinite(strings.TrimSpace(s))
	return errors.Is(err, ErrNotFinite)
}

func notFinite(n ast.Node, at, path, hint string) error {
	return scalarError(n, at, path, ErrNotFinite.Error()+hint)
}

func numericSetting(at string) string {
	return strings.ReplaceAll(strings.ReplaceAll(at, "_", " "), ".", " / ")
}

func scalarError(n ast.Node, at, path, reason string) error {
	line, value := 0, ""
	if tk := n.GetToken(); tk != nil {
		value = tk.Value
		if tk.Position != nil {
			line = tk.Position.Line
		}
	}
	if at == "" || at == "$" {
		at = "value"
	}
	if path == "" {
		return fmt.Errorf("line %d: %s = %s %s", line, at, value, reason)
	}
	return fmt.Errorf("%s:%d: %s = %s %s", path, line, at, value, reason)
}
