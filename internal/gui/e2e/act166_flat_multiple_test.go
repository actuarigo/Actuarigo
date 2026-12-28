//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-166 (K34): Post-level term › Deterioration multiple by post-level
// year on Default. The method Flat multiple needs its multiples given
// (the loader refuses the method without them), and the field's declared
// blank is a multiple of 1. Default once deleted the multiples, said
// Saved and left the term line unrunnable; it now writes the schedule its
// Default means, a multiple of 1 every year (BlankWrites,
// internal/gui/blankwrites.go).

// act166Basis is the post-level term fixture (liability_assumptions_term_plt.yaml,
// the term line under switchOffProjection) on the flat multiple method
// with the schedule multiples.
func act166Basis(t *testing.T, td, multiples string) []byte {
	t.Helper()
	// The frozen fixture, not td's copy, which a test has changed.
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "liability_assumptions_term_plt.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const cohort = "  deterioration_method: cohort\n  excess_lapse_reference: [0.03]\n"
	if !bytes.Contains(raw, []byte(cohort)) {
		t.Fatalf("the fixture's deterioration method moved:\n%s", raw)
	}
	return bytes.Replace(raw, []byte(cohort), []byte("  deterioration_method: flat_multiple\n  flat_multiple: "+multiples+"\n"), 1)
}

// act166Env is the post-level term line on the flat multiple method with
// multiples [1.3, 1.1]; it returns the env and the line's file.
func act166Env(t *testing.T) (*env, string) {
	t.Helper()
	e := switchOffEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term_plt.yaml")
	if err := os.WriteFile(file, act166Basis(t, e.td, "[1.3, 1.1]"), 0o644); err != nil {
		t.Fatal(err)
	}
	return e, file
}

const (
	act166Route = "/product/term/features/post_level_term"
	act166Field = "[id='field-post_level_term.flat_multiple']"
	// act166Policy's level term ends in projection month 25 (sens_switch_off_test.go).
	act166Policy = "PLT10_M35_A"
	act166Level  = 25
)

// act166Pick picks a source on the multiples' menu.
func (e *env) act166Pick(value string) {
	e.t.Helper()
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	e.clickSel(act166Field + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='` + value + `']")`)
	e.clickSel(".kmenu button[data-value='" + value + "']")
	e.quietPage()
}

// act166Type types one multiple for every year (Value every year).
func (e *env) act166Type(x string) {
	e.t.Helper()
	e.act166Pick("value")
	e.wait(`!!document.querySelector("` + act166Field + ` .num[data-source='value'] input")`)
	e.typeIn(act166Field+" .num[data-source='value'] input", x)
	e.quietPage()
}

// act166Save saves the page and answers whether it was saved, and what
// the page shows of it: its banners, toasts and the words at the fields.
func (e *env) act166Save() (bool, string) {
	e.t.Helper()
	var ok bool
	e.js(saveClick, &ok)
	var said string
	e.js(`"banners: " + document.getElementById("banners").textContent + " | toasts: " + [...document.querySelectorAll(".toast")].map(t => t.textContent).join(" / ") + " | at fields: " + [...document.querySelectorAll("[data-refused], .errtext")].map(t => t.textContent).filter(Boolean).join(" / ")`, &said)
	return ok, said
}

// act166Source is the multiples' source and the numbers in its boxes.
func (e *env) act166Source() (string, string) {
	e.t.Helper()
	var r struct{ Source, Values string }
	e.js(`(() => { const f = document.querySelector("`+act166Field+`"); const n = f.querySelector("[data-source]"); return { Source: n ? n.dataset.source : "", Values: n ? [...n.querySelectorAll("input")].map(i => i.value).join(",") : "" }; })()`, &r)
	return r.Source, r.Values
}

// act166Multiple is the file's flat_multiple line.
func act166Multiple(t *testing.T, file string) string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "flat_multiple:") {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// act166Rest is the file without its flat_multiple line: what a change of
// the multiples alone must keep byte for byte.
func act166Rest(t *testing.T, file string) string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, l := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "flat_multiple:") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// act166Loads loads a basis file the way the run does.
func act166Loads(t *testing.T, file string) error {
	t.Helper()
	_, err := assumptions.LoadBasis(file)
	return err
}

// act166Detail is one policy's monthly detail, by column, from a run of
// the term line on its own projection with assumptions file (a path in
// td) and, when sens is not "", under that sensitivity file (detail read
// from the sensitivity's folder).
type act166Detail map[string][]float64

func (e *env) act166Run(assumptionsFile, sens string) act166Detail {
	e.t.Helper()
	dir := e.t.TempDir()
	proj, err := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if err != nil {
		e.t.Fatal(err)
	}
	rel, err := filepath.Rel(e.td, assumptionsFile)
	if err != nil {
		e.t.Fatal(err)
	}
	p := filepath.Join(e.td, "act166_"+strconv.Itoa(len(e.t.Name()))+"_"+filepath.Base(dir)+".yaml")
	text := strings.Replace(string(proj), "assumptions: liability_assumptions_term_plt.yaml", "assumptions: "+filepath.ToSlash(rel), 1)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
	defer os.Remove(p)
	rf, err := runner.LoadRunFile(filepath.Join(e.td, "e2e_run.yaml"))
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(filepath.Join(e.td, "e2e_run.yaml"))
	o.Projection, o.Out, o.Lines, o.Detail, o.Sensitivities = p, filepath.Join(dir, "out"), "term", act166Policy, ""
	csvPath := filepath.Join(o.Out, "term", act166Policy+"_cashflows.csv")
	if sens != "" {
		sf := filepath.Join(dir, "sensitivities.yaml")
		os.WriteFile(sf, []byte("format_version: 2\n\nsensitivities:\n  - name: s\n    lines:\n      term: "+sens+"\n"), 0o644)
		o.Sensitivities = sf
		csvPath = filepath.Join(o.Out, "sensitivities", "s", "term", act166Policy+"_cashflows.csv")
	}
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("the run on %s: %v", rel, err)
	}
	f, err := os.Open(csvPath)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		e.t.Fatal(err)
	}
	out := act166Detail{}
	for c, name := range rows[0] {
		for _, r := range rows[1:] {
			x, err := strconv.ParseFloat(r[c], 64)
			if err != nil {
				break // a text column
			}
			out[name] = append(out[name], x)
		}
	}
	return out
}

// act166Columns are the mortality, survival and cash flow columns compared.
var act166Columns = []string{"inforce_bom", "deaths", "lapses", "shock_lapses", "death_benefits", "premiums", "net_cash_flow", "reserve_eom"}

// act166Flows are the columns of the month's own flows: in the level
// term these cannot see the multiples, where the reserve (a present value
// of the flows to come) can.
var act166Flows = act166Columns[:len(act166Columns)-1]

// diff reports the first column of act166Columns and month where a and b
// differ, from month from to month to (1-based), or "" when they agree
// there exactly.
func (a act166Detail) diff(b act166Detail, from, to int) string {
	return a.diffOn(b, from, to, act166Columns)
}

// diffOn is diff over columns.
func (a act166Detail) diffOn(b act166Detail, from, to int, columns []string) string {
	for _, c := range columns {
		x, y := a[c], b[c]
		if len(x) == 0 || len(x) != len(y) {
			return c + ": missing or of different lengths (" + strconv.Itoa(len(x)) + ", " + strconv.Itoa(len(y)) + ")"
		}
		for m := from; m <= min(to, len(x)); m++ {
			if x[m-1] != y[m-1] {
				return c + " month " + strconv.Itoa(m) + ": " + strconv.FormatFloat(x[m-1], 'g', -1, 64) + " vs " + strconv.FormatFloat(y[m-1], 'g', -1, 64)
			}
		}
	}
	return ""
}

// Default on the flat multiple: the schedule [1.3, 1.1] is written as the
// Default's multiple of 1 every year, the save says Saved with nothing
// refused, the rest of the file is byte for byte as it was, the reopened
// page shows the method and the multiple of 1, and the run equals an
// explicit [1] configured on its own, while the [1.3, 1.1] schedule moves
// deaths after the level term (the control is sensitive).
func TestACT166FlatMultipleDefault(t *testing.T) {
	e, file := act166Env(t)
	if err := act166Loads(t, file); err != nil {
		t.Fatalf("the fixture does not load: %v", err)
	}
	rest := act166Rest(t, file)
	e.open(act166Route)
	e.wait(`!!document.querySelector("` + act166Field + `")`)
	if got := e.sourcesAt(act166Field); !slices.Equal(got, []string{"Default", "Value", "In-force", "Table", "Varies by"}) {
		t.Errorf("the multiples' source menu offers %v", got)
	}
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	e.act166Pick("default")
	if ok, said := e.act166Save(); !ok || strings.Contains(said, "Not saved") {
		t.Fatalf("Default not saved: %s", said)
	}
	if got := act166Multiple(t, file); got != "flat_multiple: [1]" {
		t.Fatalf("Default wrote %q, want flat_multiple: [1]", got)
	}
	if got := act166Rest(t, file); got != rest {
		t.Errorf("Default changed more than the multiples:\n%s", got)
	}
	if err := act166Loads(t, file); err != nil {
		t.Fatalf("Default saved a file that does not load: %v", err)
	}
	e.coldOpen(act166Route)
	e.wait(`!!document.querySelector("` + act166Field + `")`)
	var method string
	e.js(`(() => { const s = document.querySelector("[id='field-post_level_term.deterioration_method'] input:checked"); return s ? s.value : ""; })()`, &method)
	if method != "flat_multiple" {
		t.Errorf("reopened, the method is %q", method)
	}
	if src, vals := e.act166Source(); src != "value" || vals != "1" {
		t.Errorf("reopened, the multiples are %s %q, want value 1", src, vals)
	}

	// The independent control: the same fixture with [1] written by hand,
	// and the original [1.3, 1.1].
	one := filepath.Join(e.td, "act166_explicit_one.yaml")
	os.WriteFile(one, act166Basis(t, e.td, "[1]"), 0o644)
	orig := filepath.Join(e.td, "act166_original.yaml")
	os.WriteFile(orig, act166Basis(t, e.td, "[1.3, 1.1]"), 0o644)
	if saved, _ := os.ReadFile(file); !bytes.Equal(saved, mustRead(t, one)) {
		t.Errorf("Default's file differs from the explicit [1] written by hand")
	}
	got, ctl, base := e.act166Run(file, ""), e.act166Run(one, ""), e.act166Run(orig, "")
	if d := got.diff(ctl, 1, 1<<30); d != "" {
		t.Errorf("Default against the explicit [1]: %s", d)
	}
	if d := got.diffOn(base, 1, act166Level, act166Flows); d != "" {
		t.Errorf("the level term's flows moved with the multiples: %s", d)
	}
	if d := got.diff(base, act166Level+1, 1<<30); d == "" {
		t.Fatal("the [1.3, 1.1] schedule gives the same run as a multiple of 1: the control is not sensitive")
	}
	for _, run := range []struct {
		name string
		d    act166Detail
	}{{"Default", got}, {"explicit [1]", ctl}, {"[1.3, 1.1]", base}} {
		t.Logf("%-13s month %d deaths %.10f, in force %.6f; after the level term: deaths %.6f, death benefits %.2f, net cash flow %.2f; reserve month 1 %.2f",
			run.name, act166Level+1, run.d["deaths"][act166Level], run.d["inforce_bom"][act166Level], run.d.sum("deaths", act166Level+1), run.d.sum("death_benefits", act166Level+1), run.d.sum("net_cash_flow", act166Level+1), run.d["reserve_eom"][0])
	}
	// Deaths: the schedule's first post-level year raises deaths, so the
	// first month after the level term has more deaths at [1.3, 1.1].
	m := act166Level + 1
	if !(base["deaths"][m-1] > got["deaths"][m-1]) {
		t.Errorf("month %d deaths: [1.3, 1.1] %v, Default %v; want more deaths under the schedule", m, base["deaths"][m-1], got["deaths"][m-1])
	}
	if r := base["deaths"][m-1] / got["deaths"][m-1]; math.Abs(r-1.3) > 0.05 {
		t.Logf("month %d deaths ratio %.4f (the year-1 multiple 1.3 on the persisters' rate)", m, r)
	}
	e.noErrors("act166 default")
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Explicit 1, other schedules and repeated edits: each save is reopened
// cold, written as typed, loads and runs; Default and an explicit 1 write
// the same file; a typed multiple other than 1 moves the run after the
// level term and nothing before it.
func TestACT166FlatMultipleRepeatedEdits(t *testing.T) {
	e, file := act166Env(t)
	rest := act166Rest(t, file)
	steps := []struct {
		pick, typed, want, src, vals string
	}{
		{"value", "1", "flat_multiple: [1]", "value", "1"},
		{"value", "1.2", "flat_multiple: [1.2]", "value", "1.2"},
		{"default", "", "flat_multiple: [1]", "value", "1"},
		{"value", "1.45", "flat_multiple: [1.45]", "value", "1.45"},
		{"default", "", "flat_multiple: [1]", "value", "1"},
	}
	for i, s := range steps {
		e.coldOpen(act166Route)
		e.wait(`!!document.querySelector("` + act166Field + `")`)
		if s.pick == "default" {
			e.act166Pick("default")
		} else {
			e.act166Type(s.typed)
		}
		if ok, said := e.act166Save(); !ok || strings.Contains(said, "Not saved") {
			t.Fatalf("step %d (%s %s): not saved: %s", i+1, s.pick, s.typed, said)
		}
		if got := act166Multiple(t, file); got != s.want {
			t.Errorf("step %d (%s %s): wrote %q, want %q", i+1, s.pick, s.typed, got, s.want)
		}
		if got := act166Rest(t, file); got != rest {
			t.Errorf("step %d: the rest of the file changed", i+1)
		}
		if err := act166Loads(t, file); err != nil {
			t.Errorf("step %d: the file does not load: %v", i+1, err)
		}
		e.coldOpen(act166Route)
		e.wait(`!!document.querySelector("` + act166Field + `")`)
		if src, vals := e.act166Source(); src != s.src || vals != s.vals {
			t.Errorf("step %d reopened: %s %q, want %s %q", i+1, src, vals, s.src, s.vals)
		}
	}
	// The last step is Default: its run equals an explicit 1.2's only where
	// it should (before the jump), and an explicit [1] everywhere.
	one := filepath.Join(e.td, "act166_one.yaml")
	os.WriteFile(one, act166Basis(t, e.td, "[1]"), 0o644)
	alt := filepath.Join(e.td, "act166_alt.yaml")
	os.WriteFile(alt, act166Basis(t, e.td, "[1.2]"), 0o644)
	got, ctl, other := e.act166Run(file, ""), e.act166Run(one, ""), e.act166Run(alt, "")
	if d := got.diff(ctl, 1, 1<<30); d != "" {
		t.Errorf("Default after the edits against the explicit [1]: %s", d)
	}
	if d := got.diffOn(other, 1, act166Level, act166Flows); d != "" {
		t.Errorf("a multiple of 1.2 moved the level term: %s", d)
	}
	if d := got.diff(other, act166Level+1, 1<<30); d == "" {
		t.Error("a multiple of 1.2 gives the same run as 1")
	}
	e.noErrors("act166 repeated edits")
}

// A multiple that is not positive is refused at the field: the file stays
// byte for byte as it was (and runs), the page keeps the draft for a retry
// and says which input; the retry with a valid multiple saves.
func TestACT166FlatMultipleInvalidRollsBack(t *testing.T) {
	e, file := act166Env(t)
	before := mustRead(t, file)
	e.open(act166Route)
	e.wait(`!!document.querySelector("` + act166Field + `")`)
	for _, bad := range []string{"0", "-1.2"} {
		e.act166Type(bad)
		ok, said := e.act166Save()
		if ok {
			t.Errorf("multiple %s: saved (%s)", bad, said)
		}
		if after := mustRead(t, file); !bytes.Equal(before, after) {
			t.Fatalf("multiple %s: the file changed:\n%s", bad, after)
		}
		// Said at the multiples' own field, in words, not key names.
		var at string
		e.js(`[...document.querySelectorAll("`+act166Field+` [data-refused], `+act166Field+` .errtext")].map(t => t.textContent).filter(Boolean).join(" / ")`, &at)
		if !strings.Contains(at, "not saved") || strings.Contains(said, "flat_multiple") {
			t.Errorf("multiple %s: at the field %q, on the page %q", bad, at, said)
		}
		if src, vals := e.act166Source(); src != "value" || vals != bad {
			t.Errorf("multiple %s: the draft is not kept: %s %q", bad, src, vals)
		}
	}
	if err := act166Loads(t, file); err != nil {
		t.Fatalf("after the refusals the file does not load: %v", err)
	}
	e.act166Pick("default")
	if ok, said := e.act166Save(); !ok {
		t.Fatalf("the retry with Default: not saved: %s", said)
	}
	if got := act166Multiple(t, file); got != "flat_multiple: [1]" {
		t.Errorf("the retry with Default wrote %q", got)
	}
	e.noErrors("act166 invalid")
}

// A sensitivity over the [1.3, 1.1] product: Default is the sensitivity's
// own multiple of 1 (not the base's schedule, not a removal that leaves
// the method without multiples); its run equals a sensitivity giving [1]
// by hand and differs from the base's after the level term. A run with
// the sensitivity left to its base is the base's schedule.
func TestACT166FlatMultipleSensitivity(t *testing.T) {
	e, file := act166Env(t)
	sens := e.sensFile("fm", filepath.Base(file))
	route := sensRoute("fm", "term", "features/post_level_term")
	e.openSens("fm", "term", sens, "features/post_level_term")
	e.wait(`!!document.querySelector("` + act166Field + `")`)
	e.sensPick(act166Field, "default")
	e.quietPage()
	e.saveSens("Default")
	if v, ok := ownAt(t, sens, "post_level_term.flat_multiple"); !ok || !act166IsOne(v) {
		t.Fatalf("Default in the sensitivity wrote %v (set %v):\n%s", v, ok, mustRead(t, sens))
	}
	if _, ok := ownAt(t, sens, "post_level_term.deterioration_method"); ok {
		t.Errorf("Default in the sensitivity wrote the method too:\n%s", mustRead(t, sens))
	}
	e.coldOpen(route)
	e.wait(`!!document.querySelector("` + act166Field + `")`)

	ctlSens := filepath.Join(e.td, "sens", "fm_control.yaml")
	os.WriteFile(ctlSens, []byte("format_version: 2\n\nextends: ../"+filepath.Base(file)+"\npost_level_term:\n  flat_multiple: [1]\n"), 0o644)
	baseSens := filepath.Join(e.td, "sens", "fm_base.yaml")
	os.WriteFile(baseSens, []byte("format_version: 2\n\nextends: ../"+filepath.Base(file)+"\n"), 0o644)
	got, ctl, base := e.act166Run(file, sens), e.act166Run(file, ctlSens), e.act166Run(file, baseSens)
	if d := got.diff(ctl, 1, 1<<30); d != "" {
		t.Errorf("the sensitivity's Default against [1] by hand: %s", d)
	}
	if d := got.diff(base, act166Level+1, 1<<30); d == "" {
		t.Error("the sensitivity's Default runs as the base's [1.3, 1.1]")
	}
	if d := base.diff(e.act166Run(orig166(t, e), ""), 1, 1<<30); d != "" {
		t.Errorf("a sensitivity left to its base against the base run alone: %s", d)
	}

	e.noErrors("act166 sensitivity")
}

// act166IsOne reports whether a file's value is the multiple 1 every year.
func act166IsOne(v any) bool {
	l, ok := v.([]any)
	if !ok || len(l) != 1 {
		return false
	}
	switch x := l[0].(type) {
	case uint64:
		return x == 1
	case int64:
		return x == 1
	case float64:
		return x == 1
	}
	return false
}

// orig166 writes the [1.3, 1.1] fixture to a file of its own and returns it.
func orig166(t *testing.T, e *env) string {
	t.Helper()
	p := filepath.Join(e.td, "act166_orig.yaml")
	if err := os.WriteFile(p, act166Basis(t, e.td, "[1.3, 1.1]"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Revert to base on the product's own multiples, where its base has no
// post-level term: refused before the file is written, in the field's
// words, the file kept byte for byte and still running; Default then
// saves.
func TestACT166FlatMultipleRevertToBase(t *testing.T) {
	e, file := act166Env(t)
	before := mustRead(t, file)
	e.open(act166Route)
	e.wait(`!!document.querySelector("` + act166Field + `")`)
	if !e.act(`(() => { const b = [...document.querySelectorAll("` + act166Field + ` .label button.link")].find(b => /Revert to base/.test(b.textContent)); if (!b) return false; b.click(); return true; })()`) {
		t.Fatal("no Revert to base on the multiples")
	}
	e.quietPage()
	ok, said := e.act166Save()
	if ok {
		t.Errorf("Revert to a base with no multiples: saved (%s)", said)
	}
	if after := mustRead(t, file); !bytes.Equal(before, after) {
		t.Fatalf("Revert to a base with no multiples: the file changed:\n%s", after)
	}
	if !strings.Contains(said, "Deterioration multiple by post-level year") || strings.Contains(said, "flat_multiple") {
		t.Errorf("the refusal: %q, want the field's label and no key name", said)
	}
	if err := act166Loads(t, file); err != nil {
		t.Fatalf("after the refusal the file does not load: %v", err)
	}
	e.act166Pick("default")
	if ok, said := e.act166Save(); !ok {
		t.Fatalf("Default after the refusal: not saved: %s", said)
	}
	if got := act166Multiple(t, file); got != "flat_multiple: [1]" {
		t.Errorf("Default after the refusal wrote %q", got)
	}
	e.noErrors("act166 revert")
}

// sum is a column's total from month from (1-based) on.
func (a act166Detail) sum(c string, from int) float64 {
	t := 0.0
	for _, x := range a[c][from-1:] {
		t += x
	}
	return t
}
