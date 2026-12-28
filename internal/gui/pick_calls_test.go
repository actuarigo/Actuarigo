package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// lateTests is, for each page script that picks a table or a column (picks: its
// calls) or maps an in-force field (maps: its calls of the in-force link; read:
// those made as a pending pick, in readingColumn), the browser tests of an answer that lands late: a test, or a kind of
// TestLateColumnEveryControl (act421Kinds) or TestLateTableEveryControl
// (act421Tables). none is why there is not one.
var lateTests = map[string]struct {
	picks, maps, read int
	tests             []string
	none              string
}{
	"crediting.js":         {3, 6, 2, []string{"current credited rate", "TestLateTableEveryControl", "TestSaveBeforeColumnIsWritten"}, ""},
	"guaranteebalances.js": {1, 0, 0, []string{"guaranteed balance"}, ""},
	"incomeriders.js":      {2, 0, 0, []string{"income rider"}, ""},
	"inforcemap.js":        {1, 4, 0, []string{"in-force field"}, ""},
	"kit.js":               {1, 0, 0, nil, "the table browser, for the controls"},
	"loans.js":             {2, 1, 1, []string{"loan rate charged", "loan rate"}, ""},
	"mortality.js":         {4, 0, 0, []string{"improvement rate", "TestImprovementPickKeepsType"}, ""},
	"pages/reinsurance.js": {2, 0, 0, []string{"treaty YRT rates", "TestPickOnTreaty", "TestPickAfterChoiceChanged"}, ""},
	"premiums.js":          {2, 1, 1, []string{"scheduled premium", "TestPickAfterFixedYearsChosen"}, ""},
	"ratetable.js":         {2, 0, 0, []string{"rate table"}, ""},
	"shell.js":             {2, 0, 0, nil, "its count of the saves that wait"},
	"tablepage.js":         {1, 0, 0, []string{"TestAnotherTablePickedLate"}, ""},
	"tablesource.js":       {2, 0, 0, nil, "a table by code is picked in a dialog, a column to match on the table's page: no test holds either"},
	"ui.js":                {4, 0, 0, nil, "the plain table box: no test holds it"},
	"varies.js":            {11, 1, 1, []string{"TestPickLandsAfterRedraw", "TestLateColumnInRulesEditor"}, ""},
	"widgets.js":           {9, 0, 0, []string{"guaranteed minimum rate", "face schedule", "cash value share of face", "TestFaceCashPickLandsAfterAChoice"}, ""},
}

// TestPicksGoThroughPicker: a table's copy and a column's read answer seconds
// after they are picked, so each is one of the page's pending picks (picker.js:
// Save waits for it, a redraw is held, and it is not written over a newer
// edit). The server's calls are made where that is done, and a control calls
// readColumn, declareColumnAs, declareColumn or browseTable; one that picks is
// in lateTests, with the test of its late answer.
func TestPicksGoThroughPicker(t *testing.T) {
	calls := map[string][]string{
		"api.tablePick(":        {"picker.js"},
		"api.declareAttribute(": {"ui.js", "widgets.js"}, // (ui.js: the dialog that names a column, modal)
		// (Whose input a pick is, and what is chosen there since, is told in one
		// place: the menu. A menu of a page's own would let a late pick win.)
		"pickFrom(": {"kit.js", "picker.js", "ui.js"},
		"lands(":    {"picker.js"},
	}
	comment := regexp.MustCompile(`(?m)^\s*//.*$`)
	picks := regexp.MustCompile(`(function )?\b(readColumn|declareColumnAs|declareColumn|browseTable|readingColumn|tableIntoModel)\(`)
	method := regexp.MustCompile(`\.(readColumn|declareColumn|browseTable)\(`) // (another object's)
	read := regexp.MustCompile(`readingColumn\(\(\) => [^;]*?\blink\.(mapField|writeFormat)\(`)
	maps := regexp.MustCompile(`\blink\.(mapField|writeFormat)\(`)
	seen := map[string]bool{}
	err := fs.WalkDir(webFS, "web", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
			return err
		}
		raw, err := fs.ReadFile(webFS, path)
		if err != nil {
			return err
		}
		name, text := strings.TrimPrefix(path, "web/"), comment.ReplaceAllString(string(raw), "")
		for call, in := range calls {
			if strings.Contains(text, call) && !slices.Contains(in, name) {
				t.Errorf("%s calls %s: pick through picker.js or widgets.js", name, strings.TrimSuffix(call, "("))
			}
		}
		if name == "picker.js" {
			return nil
		}
		n := -len(method.FindAllString(text, -1))
		for _, m := range picks.FindAllStringSubmatch(text, -1) {
			if m[1] == "" {
				n++
			}
		}
		want := lateTests[name]
		got, inRead := len(maps.FindAllString(text, -1)), len(read.FindAllString(text, -1))
		if n != want.picks || got != want.maps || inRead != want.read {
			t.Errorf("%s picks a table or a column in %d places and maps an in-force field in %d, %d of them in readingColumn, want %d, %d and %d: see that Save waits for the answer (readingColumn, picker.js) and that a browser test has it land late, then count it in lateTests", name, n, got, inRead, want.picks, want.maps, want.read)
		}
		seen[name] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// What keeps the server's answer to a pick back in a browser test.
	holds := regexp.MustCompile(`\b(act421Hold|act421HoldPath|act421Open|act421Read|act421Each|act378Hold|act378PickHeld)\(|/api/tables/pick`)
	files, _ := filepath.Glob("e2e/*_test.go")
	var tests strings.Builder
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		tests.Write(raw)
	}
	for name, l := range lateTests {
		if !seen[name] {
			t.Errorf("%s is in lateTests and not a page script", name)
		}
		if (len(l.tests) == 0) == (l.none == "") {
			t.Errorf("%s: lateTests names its tests, or why it has none", name)
		}
		for _, x := range l.tests {
			_, body, isTest := strings.Cut(tests.String(), "\nfunc "+x+"(t *testing.T)")
			body, _, _ = strings.Cut(body, "\n}\n")
			if !isTest && !strings.Contains(tests.String(), `{name: "`+x+`", `) {
				t.Errorf("%s: no browser test or kind %q", name, x)
			}
			if isTest && !holds.MatchString(body) {
				t.Errorf("%s: %s does not keep an answer back", name, x)
			}
		}
	}
}

// TestEitherOrKeys: the keys an input of two forms gives up as the other form is
// chosen (picker.js eitherOr) are keys of its item, so a key renamed fails here
// and a late pick is not let through.
func TestEitherOrKeys(t *testing.T) {
	item := func(key string) map[string]bool {
		out := map[string]bool{}
		for _, f := range liabilityFields() {
			if f.Key == key {
				for _, g := range f.Item {
					out[g.Key] = true
				}
			}
		}
		return out
	}
	list := regexp.MustCompile(`\["[a-z_:"\s,]+\]`)
	name := regexp.MustCompile(`"([a-z_:]+)"`)
	forms := regexp.MustCompile(`forms\.chose\(\["([a-z_]+):" \+ v\], \[([^\]]*)\]`)
	asked := regexp.MustCompile(`(?:forms\.lost\(|\bform: )"([a-z_]+:[a-z_]+)"`)
	option := regexp.MustCompile(`\["([a-z_]+)", "`)
	for file, key := range map[string]string{"guarantees.js": "universal_life.secondary_guarantees", "incomeriders.js": "fixed_indexed_annuity.contract.glwb"} {
		raw, err := fs.ReadFile(webFS, "web/"+file)
		if err != nil {
			t.Fatal(err)
		}
		keys, seen := item(key), 0
		for _, line := range strings.Split(string(raw), "\n") {
			if !regexp.MustCompile(`\bforms\.chose\(|= eitherOr\(|^const (BONUS|LOADS) =`).MatchString(line) {
				continue
			}
			if i := strings.Index(line, "forms.chose("); i >= 0 {
				line = line[i:]
			}
			for _, l := range list.FindAllString(line, -1) {
				for _, m := range name.FindAllStringSubmatch(l, -1) {
					// (minimum:table is a choice within one key: below.)
					if seen++; !strings.Contains(m[1], ":") && !keys[m[1]] {
						t.Errorf("%s gives up %q, not a key of %s", file, m[1], key)
					}
				}
			}
		}
		if seen == 0 {
			t.Errorf("%s: no keys found", file)
		}
		// Two forms of one key (minimum:table): each name given up is a choice
		// the control offers and is asked for as a pick lands, and none is asked
		// for that is never given up.
		text, given := string(raw), map[string]bool{}
		for _, m := range forms.FindAllStringSubmatchIndex(text, -1) {
			of, offered := text[m[2]:m[3]], map[string]bool{}
			for _, o := range option.FindAllStringSubmatch(text[strings.LastIndex(text[:m[0]], "segmented("):m[0]], -1) {
				offered[of+":"+o[1]] = true
			}
			for _, n := range name.FindAllStringSubmatch(text[m[4]:m[5]], -1) {
				given[n[1]] = true
				if !offered[n[1]] {
					t.Errorf("%s gives up %q, not a choice of its control (%v)", file, n[1], offered)
				}
			}
		}
		want := map[string]bool{}
		for _, m := range asked.FindAllStringSubmatch(text, -1) {
			if want[m[1]] = true; !given[m[1]] {
				t.Errorf("%s asks whether %q was given up, and no choice gives it up", file, m[1])
			}
		}
		for n := range given {
			if !want[n] {
				t.Errorf("%s gives up %q, and no pick asks for it", file, n)
			}
		}
		if file == "guarantees.js" && len(given) == 0 {
			t.Errorf("%s: no forms of one key found", file)
		}
	}
}
