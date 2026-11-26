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
	f, err := parser.ParseBytes(raw, 0)
	if err != nil {
		return nil
	}
	var errs []error
	for _, doc := range f.Docs {
		scanFinite(doc.Body, "", path, &errs)
	}
	return errors.Join(errs...)
}

func scanFinite(n ast.Node, at, path string, errs *[]error) {
	if n == nil {
		return
	}
	switch x := n.(type) {
	case *ast.MappingNode:
		for _, v := range x.Values {
			scanFinite(v, at, path, errs)
		}
	case *ast.MappingValueNode:
		key := x.Key.GetToken().Value
		if s, ok := x.Key.(*ast.StringNode); ok {
			key = s.Value
		}
		if at != "" {
			key = at + "." + key
		}
		scanFinite(x.Value, key, path, errs)
	case *ast.SequenceNode:
		for i, v := range x.Values {
			scanFinite(v, fmt.Sprintf("%s[%d]", at, i), path, errs)
		}
	case *ast.AnchorNode:
		scanFinite(x.Value, at, path, errs)
	case *ast.TagNode:
		scanFinite(x.Value, at, path, errs)
	case *ast.NanNode, *ast.InfinityNode:
		*errs = append(*errs, notFinite(n, at, path, ""))
	case *ast.StringNode:
		tk := x.GetToken()
		if tk == nil || tk.Type != token.StringType { // quoted: text
			return
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(x.Value), 64); err == nil && (math.IsNaN(v) || math.IsInf(v, 0)) {
			*errs = append(*errs, notFinite(n, at, path, " (quote it if it is a name)"))
		}
	}
}

func notFinite(n ast.Node, at, path, hint string) error {
	tk := n.GetToken()
	line := 0
	if tk != nil && tk.Position != nil {
		line = tk.Position.Line
	}
	if at == "" {
		at = "value"
	}
	return fmt.Errorf("%s:%d: %s = %s %s%s", path, line, at, tk.Value, ErrNotFinite, hint)
}
