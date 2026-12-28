package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// plainSplit is a .split( on one text or expression written there; what it
// splits on can be read off the line.
var plainSplit = regexp.MustCompile(`^(?:/((?:\[(?:[^\]\\\n]|\\.)*\]|[^/\\\[\n]|\\.)+)/[a-z]*|"((?:[^"\\\n]|\\.)*)"|'((?:[^'\\\n]|\\.)*)')\s*[,)]`)

// commaSplits says whether a line of a page splits text on commas, or on
// something the line does not say: a name (an argument of the function, as
// varies.js condBox once took) or a choice of two.
func commaSplits(line string) bool {
	for _, arg := range strings.Split(line, ".split(")[1:] {
		m := plainSplit.FindStringSubmatch(strings.TrimSpace(arg))
		if m == nil || strings.Contains(m[1]+m[2]+m[3], ",") {
			return true
		}
	}
	return false
}

// spaceSplits says whether a line splits text on white space (a space may be
// inside a number: 1 000), or takes the pieces of a text by a pattern.
func spaceSplits(line string) bool {
	for _, arg := range strings.Split(line, ".split(")[1:] {
		m := plainSplit.FindStringSubmatch(strings.TrimSpace(arg))
		if m == nil {
			continue // commaSplits says so
		}
		for _, alt := range strings.Split(m[1]+m[2]+m[3], "|") {
			if spaceAlone.MatchString(alt) {
				return true
			}
		}
	}
	return piecesOf.MatchString(line)
}

// spaceAlone is a separator, or one of its alternatives, that a space alone
// meets; piecesOf a .matchAll, or a .match with the g flag. (A .match on a
// named pattern is not seen: the line does not give its flags.)
var (
	spaceAlone = regexp.MustCompile(`^(?: |\\s|\[[^\]^]*(?: |\\s)[^\]]*\])[+*]?$`)
	piecesOf   = regexp.MustCompile(`\.matchAll\(|\.match\(/(?:\[(?:[^\]\\]|\\.)*\]|[^/\\\[]|\\.)+/[a-z]*g`)
)

func TestSpaceSplits(t *testing.T) {
	for line, want := range map[string]bool{
		`x.split(" ")`:                    true,
		`x.split(/\s+/)`:                  true,
		`x.split(/\t|\s+/)`:               true,
		`x.split(/[ \t]+/)`:               true,
		`x.match(/[\d.]+/g)`:              true,
		`x.match(/[^/\s]+/gu)`:            true,
		`x.matchAll(re)`:                  true,
		`x.split("\n")`:                   false,
		`x.split("\t")`:                   false,
		`x.split(/\s*-\s*/)`:              false,
		`x.split(" › ")`:                  false,
		`x.match(/^\s*/)[0].length`:       false,
		`x.match(/a/).replace(/b/g, "c")`: false,
		`splitNumbers(x)`:                 false,
	} {
		if got := spaceSplits(line); got != want {
			t.Errorf("%s: %v, want %v", line, got, want)
		}
	}
}

func TestCommaSplits(t *testing.T) {
	for line, want := range map[string]bool{
		`x.split(",")`:                   true,
		`x.split(',').map(num)`:          true,
		`x.split(/\s*,\s*/)`:             true,
		`x.split(/[\s,]+/, 3)`:           true,
		`x.split(sep)`:                   true,
		`x.split("|").y.split(sep)`:      true,
		`x.split(a ? "|" : ",")`:         true,
		`x.split(a ? "|" : ";")`:         true,
		`x.split(`:                       true,
		`x.split("a" + sep)`:             true,
		`x.split("?")[1] || y`:           false,
		`x.split("\n").map((a, b) => a)`: false,
		`x.split(/[\\/]/).pop()`:         false,
		`x.split("-", 2)`:                false,
		`splitNumbers(x)`:                false,
	} {
		if got := commaSplits(line); got != want {
			t.Errorf("%s: %v, want %v", line, got, want)
		}
	}
}

// commaSplitAllowed are the lines that split names, whole positions or the
// page's own text, never a list of amounts or rates: the file, a part of the
// line, and what it is.
var commaSplitAllowed = []struct{ file, line, why string }{
	{"itemgroups.js", `? x.split(",")`, "names: a bond's or bucket's ratings and bonds"},
	{"pages/layoutwizard.js", `t.split(/[\s,]+/)`, "a fixed-width file's column breaks: whole positions, 10,15,25"},
	{"pages/projection_model.js", `text.split(",")`, "scenario numbers"},
	{"pages/strategies.js", `e.target.value.split(/[\s,]+/)`, "ratings"},
	{"salepriority.js", `String(it[k]).split(",")`, "the codes a rule matches"},
	{"form.js", `text.split(re)`, "a help text's column names"},
	{"inforcemap.js", `text.split(text.includes("|")`, "an in-force list's entries, once a comma that may be inside a number is refused (listEntries)"},
	{"pages/layoutwizard.js", `t.split(d)`, "a sample line at the file's separator"},
	{"tablepage.js", `box.value.split(",")`, "the codes a table varies by"},
	{"tablepage.js", `q.get("cell").split(",")`, "a cell in the page's address"},
	{"tags.js", `inp.value.split(/[\s,]+/)`, "tags"},
	{"ui.js", `onChange(inp.value.split(/[\s,]+/)`, "names (text_list)"},
	{"varies.js", `v.split(/\s*,\s*/)`, "the codes a rule matches"},
	{"numbers.js", `s.split(/,(?=[ \t\n]|$)|\n/)`, "splitByComma itself: a comma inside a number stays in it"},
	{"kit.js", `u.split(/\s+/)`, "a unit's words"},
	{"itemgroups.js", `noun.replace(/s$/, "").split(" ")`, "the page's own words"},
	{"search.js", `.toLowerCase().split(/\s+/)`, "the words searched for"},
	{"search.js", `matchAll(re)`, "the words found"},
	{"globalsearch.js", `matchAll(re)`, "the words found"},
	{"help.js", `q.toLowerCase().split(/\s+/)`, "the words searched for"},
	{"shell.js", `x.dataset.owns.split(" ")`, "the page's own keys"},
	{"shell.js", `matchAll(/([\d.]+)(h|ms|m|s)/g)`, "a run's time, as the program writes it"},
	{"shell.js", `log.matchAll(`, "a run's log"},
	{"tablepage.js", `matchAll(/\.([^.[\]]+)|\[(\d+)\]/g)`, "a key's parts"},
	{"pages/layoutwizard.js", `padded.match(`, "a sample line's characters"},
	{"tablepage.js", `text.split(file)`, "a loader's message, at a file's name"},
	{"tablepage.js", `.split(/[\s"'(/]/)`, "a loader's message, at a folder's name"},
}

// TestNumberListsAreSplitInOnePlace: a list of numbers typed or pasted as
// text is split by web/numbers.js alone (splitNumbers, splitByComma): 1,000 is one text,
// never 1 and 0 (ACT-428).
func TestNumberListsAreSplitInOnePlace(t *testing.T) {
	used := make([]bool, len(commaSplitAllowed))
	root := filepath.Join("..", "gui", "web")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".js" {
			return err
		}
		file, _ := filepath.Rel(root, path)
		file = filepath.ToSlash(file)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
	lines:
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") || !commaSplits(line) && !spaceSplits(line) {
				continue
			}
			for k, a := range commaSplitAllowed {
				if a.file == file && strings.Contains(line, a.line) {
					used[k] = true
					continue lines
				}
			}
			t.Errorf("web/%s:%d splits on commas, on spaces, or on what the line does not say: use splitNumbers or splitByComma (web/numbers.js) for numbers, or list the line in commaSplitAllowed\n\t%s", file, i+1, strings.TrimSpace(line))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for k, a := range commaSplitAllowed {
		if !used[k] {
			t.Errorf("commaSplitAllowed: no line of web/%s has %q any more: take it out", a.file, a.line)
		}
	}
}
