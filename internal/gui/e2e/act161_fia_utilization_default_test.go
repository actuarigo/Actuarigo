//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/goccy/go-yaml"
)

// act161Riders is the fiar line's product file: two lifetime income
// riders on the FIA, Age (by attained age) and Year (by policy year).
const act161Riders = `format_version: 2
extends: liability_assumptions_fia.yaml
fixed_indexed_annuity:
  contract:
    glwb:
      - name: Age
        withdrawal_pct_by_age: [{age: 60, value: 0.045}]
        utilization_by_age: [{age: 60, value: 0.10}]
        fee_pct: 0.0095
        lives: single
      - name: Year
        withdrawal_pct_by_age: [{age: 60, value: 0.05}]
        utilization_by_policy_year: [0.0, 0.10, 0.20]
        fee_pct: 0.01
        lives: single
`

const act161Line = `  - {name: fiar, product: fia, inforce: modelpoints_fiar.csv, inforce_layout: inforce/actuarigo_fiar.yaml, assumptions: probe_fia_rider.yaml, reserve_method: pv_cash_flows}
`

// act161Env is the e2e model with the fiar line: three new or young
// policies not yet taking income, one holding Age and two Year (one
// issued at the valuation date, one in its second policy year).
func act161Env(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, e2eProjection+act161Line)
	layout := readText(t, filepath.Join(e.td, "inforce", "actuarigo_fia_glwb.yaml"))
	writeTo(t, filepath.Join(e.td, "inforce", "actuarigo_fiar.yaml"), layout+"\n  glwb_rider: {column: glwb_rider}\n")
	lines := strings.Split(readText(t, filepath.Join(e.td, "modelpoints_fia_glwb.csv")), "\n")
	row := func(id string) string {
		for _, l := range lines {
			if strings.HasPrefix(l, id+",") {
				return strings.TrimSpace(l)
			}
		}
		t.Fatalf("no policy %s in modelpoints_fia_glwb.csv", id)
		return ""
	}
	fresh, young := row("NEW_F60"), row("ROLLUP_F58")
	writeTo(t, filepath.Join(e.td, "modelpoints_fiar.csv"), strings.TrimSpace(lines[0])+",glwb_rider\n"+
		fresh+",Age\n"+strings.Replace(fresh, "NEW_F60", "YEAR_F60", 1)+",Year\n"+young+",Year\n")
	writeTo(t, filepath.Join(e.td, "probe_fia_rider.yaml"), act161Riders)
	return e
}

// act161Use is the by-policy-year field's row on a rider's page.
const act161Use = ".kincome [data-row='utilization_by_policy_year']"

// act161Riders reads the riders of the product file as saved, in order.
func act161RidersOf(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var doc struct {
		FIA struct {
			Contract struct {
				GLWB []map[string]any `yaml:"glwb"`
			} `yaml:"contract"`
		} `yaml:"fixed_indexed_annuity"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("the saved product file does not parse: %v\n%s", err, raw)
	}
	// Numbers as JSON reads them (0 and 0.0 alike).
	j, err := json.Marshal(doc.FIA.Contract.GLWB)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	if err := json.Unmarshal(j, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// act161Check checks the saved riders: still Age then Year, the one not
// edited exactly as it was, the edited one as want (every key).
func act161Check(t *testing.T, e *env, edited int, want map[string]any) {
	t.Helper()
	raw := e.readFile("probe_fia_rider.yaml")
	t.Logf("saved:\n%s", raw)
	if strings.Contains(raw, "[]") {
		t.Errorf("an empty schedule written:\n%s", raw)
	}
	got, was := act161RidersOf(t, raw), act161RidersOf(t, act161Riders)
	if len(got) != 2 {
		t.Fatalf("riders saved: %v", got)
	}
	for i := range got {
		w := was[i]
		if i == edited {
			w = want
		}
		if !reflect.DeepEqual(got[i], w) {
			t.Errorf("rider %d saved %v, want %v\n%s", i, got[i], w, raw)
		}
	}
}

// act161Rider is rider n of the original file with keys put (nil: taken
// out).
func act161Rider(t *testing.T, n int, put map[string]any) map[string]any {
	t.Helper()
	r := act161RidersOf(t, act161Riders)[n]
	for k, v := range put {
		if v == nil {
			delete(r, k)
		} else {
			r[k] = v
		}
	}
	return r
}

// act161Run runs the fiar line on its product file (file, in the model's
// folder) with every policy's monthly detail, and gives its results, the
// assumption signatures blanked.
func act161Run(t *testing.T, e *env, file string) map[string][]byte {
	t.Helper()
	dir := t.TempDir()
	proj := filepath.Join(e.td, "act161_projection_"+strings.TrimSuffix(file, ".yaml")+".yaml")
	head, _, _ := strings.Cut(e2eProjection, "lines_of_business:\n")
	writeTo(t, proj, head+"lines_of_business:\n"+strings.Replace(act161Line, "probe_fia_rider.yaml", file, 1))
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Projection, o.Lines, o.Out, o.Sensitivities, o.Detail = proj, "fiar", filepath.Join(dir, "out"), "", "all"
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the run on %s: %v", file, err)
	}
	return unsigned(t, filepath.Join(o.Out, "fiar"))
}

// act161Control writes a product file of the model's by hand (the
// original with one rider's utilization replaced) and runs it.
func act161Control(t *testing.T, e *env, name, from, to string) map[string][]byte {
	t.Helper()
	if !strings.Contains(act161Riders, from) {
		t.Fatalf("control %s: no %q", name, from)
	}
	writeTo(t, filepath.Join(e.td, name), strings.Replace(act161Riders, from, to, 1))
	return act161Run(t, e, name)
}

const (
	act161Year = "        utilization_by_policy_year: [0.0, 0.10, 0.20]\n"
	act161Age  = "        utilization_by_age: [{age: 60, value: 0.10}]\n"
)

// act161Same checks the run on the saved file gives the control's results
// file by file.
func act161Same(t *testing.T, what string, got, control map[string][]byte) {
	t.Helper()
	if len(got) == 0 || len(got) != len(control) {
		t.Fatalf("%s: %d result files, the control %d", what, len(got), len(control))
	}
	for k, v := range control {
		if !bytes.Equal(got[k], v) {
			t.Errorf("%s: %s differs from the control's", what, k)
		}
	}
}

// act161Column is a column of a results file, as numbers.
func act161Column(t *testing.T, res map[string][]byte, file, col string) []float64 {
	t.Helper()
	rows, err := csv.NewReader(bytes.NewReader(res[file])).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("%s: %v (%d rows)", file, err, len(rows))
	}
	at := slices.Index(rows[0], col)
	if at < 0 {
		t.Fatalf("%s: no column %s", file, col)
	}
	var out []float64
	for _, r := range rows[1:] {
		x, err := strconv.ParseFloat(r[at], 64)
		if err != nil {
			t.Fatalf("%s %s: %v", file, col, err)
		}
		out = append(out, x)
	}
	return out
}

func act161Sum(xs []float64) (s float64) {
	for _, x := range xs {
		s += x
	}
	return s
}

// act161Utilization checks a policy's utilization in its first months is
// want (want 0: in every month; a positive share drifts late in the
// projection, as the policies withdrawing and not die and surrender
// apart).
func act161Utilization(t *testing.T, res map[string][]byte, id string, want float64) {
	t.Helper()
	u := act161Column(t, res, id+"_cashflows.csv", "glwb_utilization")
	if want != 0 {
		u = u[:120]
	}
	for m, x := range u {
		if x != want {
			t.Errorf("%s: utilization %v in month %d, want %v", id, x, m+1, want)
			return
		}
	}
}

// act161Saved saves and checks the page said Saved, with no refusal.
func act161Saved(t *testing.T, e *env, what string) {
	t.Helper()
	var got struct {
		Toasts      []string
		Banner, Any string
		Errors      []any
	}
	e.js(saveWatched, &got)
	if got.Banner != "" || len(got.Errors) > 0 || !slices.ContainsFunc(got.Toasts, func(s string) bool { return strings.Contains(s, "Saved") }) {
		t.Fatalf("%s: not saved: %+v", what, got)
	}
}

// act161Source is the source the by-policy-year field is on, and its
// text.
func act161Source(e *env) (src, text string) {
	var f struct{ Source, Text string }
	e.js(`(() => { const n = document.querySelector(`+jsString(act161Use+" [data-source]")+`); return n ? { Source: n.dataset.source, Text: (n.querySelector(".txt") || n.querySelector("input") || {}).textContent || (n.querySelector("input") || {}).value || "" } : {}; })()`, &f)
	return f.Source, f.Text
}

// act161Seg picks one side of Share taking income (age, year).
func act161Seg(e *env, side string) {
	e.t.Helper()
	e.clickSel(".kincome [data-row='utilization'] label[data-value='" + side + "']")
}

// act161Open opens rider n's page afresh.
func act161Open(e *env, n int) {
	e.t.Helper()
	e.coldOpen("/product/fiar/riders/" + strconv.Itoa(n))
	e.wait(`!!document.querySelector(".kincome [data-row='utilization']")`)
}

// K49: an FIA rider's by-policy-year schedule, as the file has it, reads
// back and saves unchanged, and its run is the hand-written control's.
func TestACT161ExistingScheduleKept(t *testing.T) {
	e := act161Env(t)
	before := e.readFile("probe_fia_rider.yaml")
	act161Open(e, 1)
	if src, text := act161Source(e); src != "table" || text != "By policy year · 3 years" {
		t.Errorf("the schedule reads %s %q", src, text)
	}
	e.save()
	if after := e.readFile("probe_fia_rider.yaml"); after != before {
		t.Errorf("open and Save changed the file:\n%s", after)
	}
	got := act161Run(t, e, "probe_fia_rider.yaml")
	act161Same(t, "kept schedule", got, act161Control(t, e, "act161_kept.yaml", act161Year, "        utilization_by_policy_year:\n          - 0\n          - 0.1\n          - 0.2\n"))
	if w := act161Sum(act161Column(t, got, "aggregate_cashflows.csv", "glwb_Year_withdrawals")); w <= 0 {
		t.Errorf("the schedule takes no income: %v", w)
	}
	// Issued at the valuation date: 0 in its first policy year, then 0.10.
	u := act161Column(t, got, "YEAR_F60_cashflows.csv", "glwb_utilization")
	if u[0] != 0 || u[10] != 0 || u[12] != 0.1 {
		t.Errorf("YEAR_F60 utilization in months 1, 11, 13: %v %v %v", u[0], u[10], u[12])
	}
	e.noErrors("kept schedule")
}

// K49: By policy year › Default on the product page saves a file that
// runs: the key left out, which the loader reads as no policy taking
// income (0), the same results as an explicit zero schedule and a zero by
// attained age; the other rider, and the rider's other keys, as they were.
func TestACT161ProductDefault(t *testing.T) {
	e := act161Env(t)
	base := act161Run(t, e, "probe_fia_rider.yaml")
	act161Open(e, 1)
	e.srcPick(act161Use, "default")
	e.wait(`document.querySelector(` + jsString(act161Use+" [data-source]") + `).dataset.source === "default"`)
	act161Saved(t, e, "Default")
	act161Check(t, e, 1, act161Rider(t, 1, map[string]any{"utilization_by_policy_year": nil}))
	// The page says nothing refused, in no engine words.
	var notes string
	e.js(`[...document.querySelectorAll(".kincome .errtext, .kincome [data-readback-err], .note")].map((x) => x.textContent).join(" | ")`, &notes)
	if strings.Contains(notes, "give at least one rate") || strings.Contains(notes, "utilization_by_policy_year") {
		t.Errorf("the page after Default: %q", notes)
	}
	// Reopened from disk: no schedule, on Default.
	act161Open(e, 1)
	var src string
	e.js(`(() => { const n = document.querySelector(".kincome [data-row='utilization_by_age'] [data-source], `+act161Use+` [data-source]"); return n ? n.dataset.source : ""; })()`, &src)
	if src != "default" {
		t.Errorf("reopened, Share taking income is on %q", src)
	}
	got := act161Run(t, e, "probe_fia_rider.yaml")
	act161Same(t, "Default against [0]", got, act161Control(t, e, "act161_zero.yaml", act161Year, "        utilization_by_policy_year: [0]\n"))
	act161Same(t, "Default against 0 by age", got, act161Control(t, e, "act161_age0.yaml", act161Year, "        utilization_by_age: [{age: 0, value: 0}]\n"))
	for _, id := range []string{"YEAR_F60", "ROLLUP_F58"} {
		act161Utilization(t, got, id, 0)
	}
	if w := act161Sum(act161Column(t, got, "aggregate_cashflows.csv", "glwb_Year_withdrawals")); w != 0 {
		t.Errorf("Year withdrawals on Default: %v", w)
	}
	if b, g := act161Column(t, base, "aggregate_cashflows.csv", "glwb_Age_withdrawals"), act161Column(t, got, "aggregate_cashflows.csv", "glwb_Age_withdrawals"); !slices.Equal(b, g) {
		t.Error("the Age rider's withdrawals moved")
	}
	if b, g := act161Sum(act161Column(t, base, "aggregate_cashflows.csv", "glwb_Year_fees")), act161Sum(act161Column(t, got, "aggregate_cashflows.csv", "glwb_Year_fees")); b == g {
		t.Errorf("the Year rider's fees did not move with no income taken: %v", g)
	}
	e.noErrors("Default")
}

// K49: Value on a schedule starts at an explicit zero ([0]); a typed 0.31
// saves [0.31]; each runs as its hand-written control.
func TestACT161ExplicitZeroAndValue(t *testing.T) {
	e := act161Env(t)
	act161Open(e, 1)
	e.srcPick(act161Use, "value")
	e.wait(`document.querySelector(` + jsString(act161Use+" [data-source]") + `).dataset.source === "value"`)
	act161Saved(t, e, "Value 0")
	act161Check(t, e, 1, act161Rider(t, 1, map[string]any{"utilization_by_policy_year": []any{0.0}}))
	act161Same(t, "[0]", act161Run(t, e, "probe_fia_rider.yaml"), act161Control(t, e, "act161_zero.yaml", act161Year, "        utilization_by_policy_year: [0.0]\n"))

	e.typeIn(act161Use+" input", "0.31")
	act161Saved(t, e, "Value 0.31")
	act161Check(t, e, 1, act161Rider(t, 1, map[string]any{"utilization_by_policy_year": []any{0.31}}))
	act161Open(e, 1)
	if src, _ := act161Source(e); src != "value" {
		t.Errorf("reopened, 0.31 is on %q", src)
	}
	var v string
	e.js(`document.querySelector(`+jsString(act161Use+" input")+`).value`, &v)
	if v != "0.31" {
		t.Errorf("reopened, the value reads %q", v)
	}
	got := act161Run(t, e, "probe_fia_rider.yaml")
	act161Same(t, "[0.31]", got, act161Control(t, e, "act161_v31.yaml", act161Year, "        utilization_by_policy_year:\n          - 0.31\n"))
	act161Utilization(t, got, "YEAR_F60", 0.31)
	if w := act161Sum(act161Column(t, got, "aggregate_cashflows.csv", "glwb_Year_withdrawals")); w <= 0 {
		t.Errorf("Year withdrawals at 0.31: %v", w)
	}
	e.noErrors("Value")
}

// K49: switching Share taking income between By attained age and By
// policy year with nothing entered saves a runnable file (no schedule,
// read as 0); Value with its box empty writes no schedule either; a rate
// entered then saves; the other rider is untouched throughout.
func TestACT161SourceSwitching(t *testing.T) {
	e := act161Env(t)
	// Age rider: By policy year, nothing entered.
	act161Open(e, 0)
	act161Seg(e, "year")
	e.wait(`!!document.querySelector(` + jsString(act161Use+" [data-source]") + `)`)
	if src, _ := act161Source(e); src != "default" {
		t.Errorf("By policy year on a rider by age opens on %q", src)
	}
	act161Saved(t, e, "By policy year, blank")
	noUse := act161Rider(t, 0, map[string]any{"utilization_by_age": nil})
	act161Check(t, e, 0, noUse)
	got := act161Run(t, e, "probe_fia_rider.yaml")
	act161Same(t, "Age rider with no utilization", got, act161Control(t, e, "act161_age_none.yaml", act161Age, "        utilization_by_age: [{age: 0, value: 0}]\n"))
	act161Utilization(t, got, "NEW_F60", 0)

	// Value picked, its box left empty: still no schedule.
	act161Seg(e, "year")
	e.srcPick(act161Use, "value")
	e.wait(`document.querySelector(` + jsString(act161Use+" [data-source]") + `).dataset.source === "value"`)
	act161Saved(t, e, "Value, empty")
	act161Check(t, e, 0, noUse)
	act161Run(t, e, "probe_fia_rider.yaml")

	// A rate entered: a schedule by policy year.
	e.typeIn(act161Use+" input", "0.25")
	act161Saved(t, e, "Value 0.25")
	act161Check(t, e, 0, act161Rider(t, 0, map[string]any{"utilization_by_age": nil, "utilization_by_policy_year": []any{0.25}}))
	got = act161Run(t, e, "probe_fia_rider.yaml")
	act161Same(t, "Age rider at 0.25 by year", got, act161Control(t, e, "act161_age_y25.yaml", act161Age, "        utilization_by_policy_year: [0.25]\n"))
	act161Utilization(t, got, "NEW_F60", 0.25)

	// Year rider: to By attained age and back with nothing entered.
	before := e.readFile("probe_fia_rider.yaml")
	act161Open(e, 1)
	act161Seg(e, "age")
	e.wait(`!!document.querySelector(".kincome [data-row='utilization_by_age'] [data-source]")`)
	act161Seg(e, "year")
	e.wait(`!!document.querySelector(` + jsString(act161Use+" [data-source]") + `)`)
	act161Saved(t, e, "age and back")
	raw := e.readFile("probe_fia_rider.yaml")
	rs := act161RidersOf(t, raw)
	if len(rs) != 2 || rs[0]["name"] != "Age" || rs[1]["name"] != "Year" || rs[1]["utilization_by_policy_year"] != nil || rs[1]["utilization_by_age"] != nil || !reflect.DeepEqual(rs[0], act161RidersOf(t, before)[0]) {
		t.Errorf("after age and back:\n%s", raw)
	}
	got = act161Run(t, e, "probe_fia_rider.yaml")
	act161Utilization(t, got, "YEAR_F60", 0)
	act161Utilization(t, got, "NEW_F60", 0.25)
	// Back to By attained age: Default there too, the file unchanged.
	act161Seg(e, "age")
	e.wait(`!!document.querySelector(".kincome [data-row='utilization_by_age'] [data-source]")`)
	e.save()
	if after := e.readFile("probe_fia_rider.yaml"); after != raw {
		t.Errorf("By attained age, blank, changed the file:\n%s", after)
	}
	e.noErrors("switching")
}

// K49: a share over 1 typed on the schedule is refused: no "Saved", the
// file byte for byte as it was, the typed value kept to correct, the
// field named; corrected, it saves and runs.
func TestACT161RejectedSaveKept(t *testing.T) {
	e := act161Env(t)
	path := filepath.Join(e.td, "probe_fia_rider.yaml")
	before, _ := os.ReadFile(path)
	act161Open(e, 1)
	e.srcPick(act161Use, "value")
	e.wait(`document.querySelector(` + jsString(act161Use+" [data-source]") + `).dataset.source === "value"`)
	e.typeIn(act161Use+" input", "1.5")
	var got struct {
		Toasts      []string
		Banner, Any string
		Errors      []any
	}
	e.js(saveWatched, &got)
	for _, x := range got.Toasts {
		if strings.Contains(x, "Saved") {
			t.Errorf("toast %q after a refused share", x)
		}
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Errorf("the file changed:\n%s", after)
	}
	var v, note string
	e.js(`document.querySelector(`+jsString(act161Use+" input")+`).value`, &v)
	e.js(`[...document.querySelectorAll(".kincome .errtext, .kincome .note, .kincome [data-refused]")].map((x) => x.textContent).join(" | ")`, &note)
	t.Logf("refusal: %+v; notes %q", got, note)
	if v != "1.5" {
		t.Errorf("the typed share was not kept: %q", v)
	}
	if !strings.Contains(note, "1.5") || strings.Contains(note, "utilization_by_policy_year") {
		t.Errorf("the refusal at the field: %q", note)
	}
	// The runnable file still runs as the original.
	act161Same(t, "after the refusal", act161Run(t, e, "probe_fia_rider.yaml"), act161Control(t, e, "act161_orig.yaml", act161Year, act161Year))
	e.typeIn(act161Use+" input", "0.31")
	act161Saved(t, e, "corrected")
	act161Check(t, e, 1, act161Rider(t, 1, map[string]any{"utilization_by_policy_year": []any{0.31}}))
	act161Run(t, e, "probe_fia_rider.yaml")
	e.noErrors("refused")
}
