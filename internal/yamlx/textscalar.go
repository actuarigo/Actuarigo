package yamlx

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/token"
)

// A plain word has identical token boundaries in a block or a flow map.
// Most canonical keys have this form, so they need no probe document.
var plainWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_./-]*$`)

// TextScalar writes text as one YAML scalar, safe on its own or as a key
// or value in block and flow. Use it for strings, not already formatted YAML.
func TextScalar(s string) string {
	if plainTextScalar(s) {
		return s
	}
	return QuoteTextScalar(s)
}

func plainTextScalar(s string) bool {
	if plainWord.MatchString(s) {
		// Keep the encoder's conservative treatment of short legacy
		// flags ("yes", "on", and so on) for new scalar text.
		return (len(s) > 3 || !token.IsNeedQuoted(s)) && plainWordReadsAsText(s)
	}
	// The YAML library's encoder is a conservative first pass for
	// punctuation, legacy spellings, and timestamp-like names. The actual
	// loading checks decide the rest, including nonfinite words such as
	// "nan" and punctuation with a different meaning inside a flow map.
	if token.IsNeedQuoted(s) || plainNonFinite(s) {
		return false
	}
	if !cleanPlainText(s) {
		return false
	}
	// A standalone scalar is also used by MarshalText's custom encoder.
	// Document markers, for instance, can be text in a mapping value but
	// have structural meaning on their own.
	tokens := lexer.Tokenize(s)
	if len(tokens) != 1 || !unquotedTextToken(s, tokens[0]) {
		return false
	}
	probe := []byte(s + ": " + s + " # comment\nblock:\n  - " + s + " # comment\n" +
		"flow: {" + s + ": " + s + ", end: end}\nlist: [" + s + ", end]\n")
	got, err := parseNode(probe, "text")
	if err != nil || len(got.Keys) != 4 {
		return false
	}
	block, flow, list := got.Get("block"), got.Get("flow"), got.Get("list")
	isText := func(n *Node, want string) bool {
		return n != nil && n.Kind == ScalarNode && n.IsStr && n.Str == want
	}
	return isText(got.Get(s), s) &&
		block != nil && len(block.Items) == 1 && isText(block.Items[0], s) &&
		flow != nil && len(flow.Keys) == 2 && isText(flow.Get(s), s) && isText(flow.Get("end"), "end") &&
		list != nil && len(list.Items) == 2 && isText(list.Items[0], s) && isText(list.Items[1], "end")
}

// blockKeyText permits a plain spelling that is safe as a block key even
// when the general-purpose writer would quote it in another placement.
func blockKeyText(s string) string {
	if plainTextScalar(s) {
		return s
	}
	if cleanPlainText(s) {
		probe := []byte(s + ": written\n")
		tokens := lexer.Tokenize(string(probe))
		if len(tokens) == 3 && tokens[1].Type == token.MappingValueType && unquotedTextToken(s, tokens[0]) {
			var got map[string]any
			if err := Decode(probe, &got); err == nil && len(got) == 1 && got[s] == "written" {
				return s
			}
		}
	}
	return QuoteTextScalar(s)
}

func cleanPlainText(s string) bool {
	return strings.TrimSpace(s) == s && !strings.ContainsFunc(s, unicode.IsControl)
}

func unquotedTextToken(s string, tk *token.Token) bool {
	if tk.Type != token.StringType || tk.Value != s || plainNonFinite(s) {
		return false
	}
	_, isPaddedNumber := paddedInteger(s)
	return !isPaddedNumber
}

// plainWordReadsAsText resolves a word whose surrounding syntax is already
// known to be safe. The scanner uses the same token resolver.
func plainWordReadsAsText(s string) bool {
	return token.New(s, s, nil).Type == token.StringType && !plainNonFinite(s)
}

// MarshalText encodes a struct or ordinary Go map/slice with the usual YAML
// layout and field options, and TextScalar for built-in string values and
// map keys. It does not override named string types or yaml.MapSlice keys.
func MarshalText(v any, opts ...yaml.EncodeOption) ([]byte, error) {
	return marshalText(v, TextScalar, opts...)
}

// marshalSourceText is MarshalText for a file's own text, where an unquoted
// 1e3 is a number (readExponents): the text "1e3" is quoted.
func marshalSourceText(v any, opts ...yaml.EncodeOption) ([]byte, error) {
	return marshalText(v, sourceTextScalar, opts...)
}

func sourceTextScalar(s string) string {
	if plainExponent.MatchString(s) {
		return QuoteTextScalar(s)
	}
	return TextScalar(s)
}

func marshalText(v any, scalar func(string) string, opts ...yaml.EncodeOption) ([]byte, error) {
	text := yaml.CustomMarshaler(func(s string) ([]byte, error) {
		return []byte(scalar(s)), nil
	})
	return yaml.MarshalWithOptions(v, append(opts, text)...)
}

// QuoteTextScalar writes a one-line double-quoted YAML scalar. Use it when
// the file's established formatting quotes strings even if plain YAML would
// preserve them.
func QuoteTextScalar(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case unicode.IsControl(r) || r == '\u2028' || r == '\u2029':
			fmt.Fprintf(&b, "\\u%04x", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
