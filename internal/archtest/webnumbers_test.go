package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// typedParse finds a page reading a number itself: parseInt or parseFloat,
// or Number, BigInt or a unary + on a box's value, on text named as typed or
// on the parts of a text (map).
// Those take what the loaders refuse (0x10, "12x" cut to 12, a blank as 0);
// num and wholeNumber (web/numbers.js) read what the loaders read.
var typedParse = regexp.MustCompile(`\bparse(?:Int|Float)\(|\.map\((?:Number|parseFloat|BigInt)\)|\b(?:Number|BigInt)\((?:String\()?(?:[\w.]+\.value\b|(?:t|text|raw|typed)(?:\.trim\(\))?\))|[=(,?:]\s*\+(?:[\w.]+\.value\b|(?:t|text|raw|typed)(?:\.trim\(\))?[);,])`)

// typedParseAllowed are the lines that match and read no typed text: the
// file, a part of the line, and why.
var typedParseAllowed = []struct{ file, line, why string }{
	{"form.js", "return n || Number(text);", "a yes or no"},
	{"markdown.js", "parseInt(m[2], 10)", "a list's number in a help page"},
	{"pages/layoutwizard.js", "parseInt(v, 10) || 1", "the step in the page's address"},
	{"pages/newsales.js", "parseInt(String(v), 10)", "an age band's lower age, to sort the model points"},
	{"pages/newsales.js", `v.v.split("-").map(Number)`, "the splits' ages as they are, for the bands to start from"},
	{"pages/policies.js", "st.fam = Number(e.target.value)", "a pick's place in its list"},
	{"premiums.js", "Number(mp.value) === 0", "a value the file holds"},
	{"surrender.js", "Number(r.value.guarantee_months)", "a value the file holds"},
	{"tablepage.js", "Number.parseInt(x, 10)", "a tenor, its form checked just before"},
	{"tablepage.js", "const xs = rs.map(Number)", "the read-back's rows; Save has refused text (unreadable)"},
	{"tablepage.js", "const range0 = (xs)", "the read-back's range"},
	{"ui.js", "[Number(o.value), o.label]", "a pick's own values"},
	{"varies.js", "c.at_most ?? Infinity].map(Number)", "a condition's ends, read by num (rangeCond)"},
	{"varies.js", "distinct[Number(sel.value)]", "a pick's place in its list"},
}

// TestTypedTextIsReadInOnePlace: typed text becomes a number in
// web/numbers.js alone (ACT-383), as text does through yamlx in Go.
func TestTypedTextIsReadInOnePlace(t *testing.T) {
	used := make([]bool, len(typedParseAllowed))
	root := filepath.Join("..", "gui", "web")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".js" {
			return err
		}
		file, _ := filepath.Rel(root, path)
		if file = filepath.ToSlash(file); file == "numbers.js" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
	lines:
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") || !typedParse.MatchString(line) {
				continue
			}
			for k, a := range typedParseAllowed {
				if a.file == file && strings.Contains(line, a.line) {
					used[k] = true
					continue lines
				}
			}
			t.Errorf("web/%s:%d reads a number itself: use num or wholeNumber (web/numbers.js), or list the line in typedParseAllowed with its reason\n\t%s", file, i+1, strings.TrimSpace(line))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for k, a := range typedParseAllowed {
		if !used[k] {
			t.Errorf("typedParseAllowed: no line of web/%s has %q any more: take it out", a.file, a.line)
		}
	}
}
