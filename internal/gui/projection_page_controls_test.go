package gui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// projectionPageModules are the projection page's own scripts: the page
// (web/pages/projection.js), its shared state and its sections
// (web/pages/projection_<section>.js).
func projectionPageModules(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("web", "pages", "projection*.js"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 9 {
		t.Fatalf("found %d of the projection page's modules: %v", len(files), files)
	}
	return files
}

// oldControls are the old GUI's controls, as a page's script calls them: a
// native select of its own, ui.js's rateBox, a card of its own, and ui.js's
// field drawn without the kit (a call that does not pass kit: true, which
// draws the kit's control for the field).
var oldControls = []struct {
	re   *regexp.Regexp
	what string
}{
	{regexp.MustCompile(`\bh\(\s*["']select["']`), "a native <select>"},
	{regexp.MustCompile(`createElement\(\s*["']select["']`), "a native <select>"},
	{regexp.MustCompile(`\brateBox\b`), "ui.js's rateBox"},
	{regexp.MustCompile(`\bcard\(`), "a card of its own"},
}

// fieldCall is a call of ui.js's field; drawn by the kit when the same
// call passes kit: true.
var fieldCall = regexp.MustCompile(`(^|[^.\w])field\(`)

// oldControlIn names the old control a line of a page's script draws, ""
// for none. A comment line draws nothing.
func oldControlIn(line string) string {
	s := strings.TrimSpace(line)
	if strings.HasPrefix(s, "//") || strings.HasPrefix(s, "*") || strings.HasPrefix(s, "/*") {
		return ""
	}
	for _, c := range oldControls {
		if c.re.MatchString(s) {
			return c.what
		}
	}
	if fieldCall.MatchString(s) && !strings.Contains(s, "kit: true") {
		return "ui.js's field without the kit"
	}
	return ""
}

// TestProjectionPageHasNoOldControls: the projection page is drawn on the
// kit only (PJ series): none of its modules draws a native select, ui.js's
// rateBox or field without the kit, or a card of its own.
func TestProjectionPageHasNoOldControls(t *testing.T) {
	for _, path := range projectionPageModules(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if what := oldControlIn(line); what != "" {
				t.Errorf("%s:%d draws %s (the projection page is on the kit): %s", filepath.ToSlash(path), i+1, what, strings.TrimSpace(line))
			}
		}
	}
	// The guard catches each old control.
	for _, line := range []string{
		`const sel = h("select", { class: "dd" }, opts);`,
		`rows.push(rateBox("Rate", v, set));`,
		`const c = card("Dates", body);`,
		`r = row(f.name, field(f, cur, set, ctx));`,
	} {
		if oldControlIn(line) == "" {
			t.Errorf("the guard misses an old control: %s", line)
		}
	}
	for _, line := range []string{
		`r = row(f.name, field(f, cur, set, { ...pm.ctxRun, kit: true }));`,
		`// a card( in a comment`,
		`const f = finF[key]; if (!f.field) return;`,
	} {
		if what := oldControlIn(line); what != "" {
			t.Errorf("the guard takes %q for %s", line, what)
		}
	}
}

// inheritedWords are the words for a value taken from another file or
// projection. A projection's dates are its own (PJ series, D3): no page
// says one is inherited.
var inheritedWords = regexp.MustCompile(`(?i)inherited from|inherit these|only this projection`)

// inheritedWordsIn are the files under web/ that may use inheritedWords,
// with why; none of them beside a date.
var inheritedWordsIn = map[string]string{
	// A scenario set a projection has not picked reads "the model's"; one
	// it has picked reads "Only this projection · Use the model's (name)"
	// (D5, P5). Scenario sets are not dates.
	"pages/projection_scenarios.js": "the projection's scenario sets",
	// Turning a treaty off on a product of this projection only.
	"pages/reinsurance.js": "a treaty switch, not a date",
}

// TestNoInheritedDateWording: no file under web/ (scripts, help pages,
// styles) but inheritedWordsIn says a value is inherited or only this
// projection's.
func TestNoInheritedDateWording(t *testing.T) {
	err := filepath.WalkDir("web", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch filepath.Ext(path) {
		case ".js", ".md", ".html", ".css":
		default:
			return nil
		}
		rel, _ := filepath.Rel("web", path)
		rel = filepath.ToSlash(rel)
		if _, ok := inheritedWordsIn[rel]; ok {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if m := inheritedWords.FindString(line); m != "" {
				t.Errorf("%s:%d says %q (a projection's dates are its own): %s", rel, i+1, m, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Inherited from Base", "Changes here inherit these dates", "· only this projection"} {
		if !inheritedWords.MatchString(s) {
			t.Errorf("the guard misses %q", s)
		}
	}
	// The scenario sets still say it, so the allowance is not stale.
	raw, err := os.ReadFile(filepath.Join("web", "pages", "projection_scenarios.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !inheritedWords.Match(raw) {
		t.Error("projection_scenarios.js no longer says only this projection: drop its allowance")
	}
}
