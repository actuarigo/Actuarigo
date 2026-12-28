package gui

import (
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// The words beside a field on every product name the products the run leaves
// as they are, on open and as a Scale is typed: each read over the base its
// own override in the sensitivity names, and beside what the file and that
// override set (the shock lapse table blanked by the file). The
// sensitivity's page says a line's own Scale applies after the file's.
func TestNotChangedWordsAsTheRun(t *testing.T) {
	dir := t.TempDir()
	s := replayLineModel(t, dir)
	_, ctx, err := s.sensContext()
	if err != nil {
		t.Fatal(err)
	}
	list, err := runner.LoadSensitivities(ctx.Path)
	if err != nil {
		t.Fatal(err)
	}
	at := filepath.Dir(ctx.Path)
	write := func(name, text string) string {
		p := filepath.Join(at, name)
		writeTestFile(t, p, "format_version: 2\n"+text)
		return p
	}
	every := ""
	for _, x := range list {
		if x.Name == "every" {
			every = x.AllLines
		}
	}
	if every == "" {
		t.Fatal("no every-product sensitivity")
	}
	var lines []projection.Line
	for _, l := range ctx.Lines {
		lines = append(lines, projection.Line{Name: l.Name, Product: l.Product, Assumptions: l.Assumptions})
		if l.Name == "ul" {
			writeTestFile(t, l.Assumptions, "format_version: 2\nlapse:\n  scalar: 0.8\n")
		}
		if l.Name == "term" {
			writeTestFile(t, l.Assumptions, "format_version: 2\npost_level_term:\n  shock_lapse_by_jump_ratio: [[1.5, 0.2]]\n")
		}
	}
	other := write("ul_other.yaml", "discount_rate: 0.05\nlapse:\n  scalar: 0.8\n")
	own := write("ul_own.yaml", "extends: "+other+"\nlapse:\n  scalar: {times: 1.5}\n")
	sens := "format_version: 2\nsensitivities:\n  - {name: every, all_lines: " + every + ", lines: {ul: " + own + "}}\n"
	if err := os.WriteFile(ctx.Path, []byte(sens), 0o644); err != nil {
		t.Fatal(err)
	}
	const perJump = "post_level_term.shock_lapse_per_jump_ratio"
	for _, c := range []struct {
		name, text, key, line string
		changed               bool
	}{
		{"the override's base gives it", "discount_rate: {times: 2}\n", "discount_rate", "ul", true},
		{"nothing gives it", "discount_rate: {times: 2}\n", "discount_rate", "term", false},
		{"the table in the base", "post_level_term:\n  shock_lapse_per_jump_ratio: {times: 2}\n", perJump, "term", false},
		{"the table blanked by the file", "post_level_term:\n  shock_lapse_by_jump_ratio: ~\n  shock_lapse_per_jump_ratio: {times: 2}\n", perJump, "term", true},
	} {
		writeTestFile(t, every, "format_version: 2\n"+c.text)
		doc, err := s.loadAllLinesDoc(every)
		if err != nil {
			t.Fatal(err)
		}
		typed := sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensitivityResult }, s,
			opResultReq{Key: c.key, Op: "times", Operand: 2, Every: true, Path: every})
		effects, err := runner.AllLinesEffects(every, lines, map[string]string{"ul": own})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range effects {
			// The table in the base: term alone takes the key, so no line is
			// changed and the run stops, leaving nothing out.
			if e.Line == c.line && c.name != "the table in the base" && (len(e.NotReached) == 0) != c.changed {
				t.Errorf("%s: the run leaves out %v on %s, want changed %v", c.name, e.NotReached, c.line, c.changed)
			}
		}
		if typed["text"] != doc.Result[c.key] {
			t.Errorf("%s: typed %q, on open %q", c.name, typed["text"], doc.Result[c.key])
		}
		_, names, _ := strings.Cut(doc.Result[c.key], "; not changed: ")
		names = strings.TrimSuffix(names, " (none given)")
		named := false
		for _, n := range strings.Split(names, ", ") {
			named = named || n == c.line
		}
		if named == c.changed {
			t.Errorf("%s: %q, want %s changed %v", c.name, doc.Result[c.key], c.line, c.changed)
		}
	}

	writeTestFile(t, every, "format_version: 2\nlapse:\n  scalar: {times: 2}\n")
	var p sn3bPage
	sn3bGet(t, s, ctx.Path, "every", &p)
	const want = "ul · Lapse scalar: 0.8 × 2 = 1.6; then its own change × 1.5"
	said := false
	for _, r := range p.Rows {
		for _, e := range r.Effects {
			said = said || strings.HasSuffix(e, want[strings.Index(want, ":"):]) && strings.HasPrefix(e, "ul · ")
		}
	}
	if !said {
		t.Errorf("the page does not say %q: %+v", want, p.Rows)
	}
}

// One line an input names every product a Scale or Add changes nothing on, by
// why; the run log's label for an input is the pages', never its key.
func TestNotChangedOneLineByWhy(t *testing.T) {
	const floor = "universal_life.crediting.floor"
	got := notChanged([]runner.AllLinesEffect{
		{Line: "a", NotReached: []string{floor, "discount_rate"}, ByRules: []string{floor}},
		{Line: "b", NotReached: []string{floor}}, {Line: "c", NotReached: []string{floor}}, {Line: "d"}})
	if want := map[string]string{floor: "not changed: b, c (none given); a (given by rules)", "discount_rate": "not changed: a (none given)"}; !maps.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	for _, f := range assumptionFields {
		if l := runner.InputLabel(f.Key); l == "" || l == f.Key || strings.Contains(l, "_") {
			t.Errorf("%s is named %q", f.Key, l)
		}
	}
	if l := runner.InputLabel(floor); l != "Guaranteed minimum rate" {
		t.Errorf("%s is named %q", floor, l)
	}
}
