package gui

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// K64 (ACT-162): a named sensitivity over an FIA with two lifetime income
// riders. Default on the second rider's share taking income by policy year
// is written as left out (the loader's blank: no policy starts its
// withdrawals), never as an empty schedule that stops the whole run; a
// save that would leave the sensitivity's file unloadable is refused and
// the file kept byte for byte. Every accepted state is checked against a
// direct product file (the control) by projecting both.

const k64Key = "fixed_indexed_annuity.contract.glwb"

const k64Riders = `    glwb:
      - name: Income A
        withdrawal_pct_by_age: [{age: 55, value: 0.045}, {age: 65, value: 0.055}]
        utilization_by_age: [{age: 60, value: 0.10}, {age: 65, value: 0.50}]
        fee_pct: 0.0095
      - name: Income B
        withdrawal_pct_by_age: [{age: 55, value: 0.040}, {age: 65, value: 0.050}]
        utilization_by_policy_year: [0.10, 0.35, 0.65]
        fee_pct: 0.0100
`

type k64Model struct {
	td, base, sens, control string
	prefix                  string // the base file before its glwb block
	s                       *Server
}

// k64Setup is testdata with fia_glwb.yaml holding the two riders, its
// in-force file's policies alternating between them, and a run whose
// sensitivities name sens/named_fiag.yaml (named) and control_fiag.yaml
// (control, a direct product file) for three lines: every policy (fiag),
// Income A's (fiag_a) and Income B's (fiag_b).
func k64Setup(t *testing.T) *k64Model {
	t.Helper()
	td := copyTree(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(td, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(td, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	m := &k64Model{td: td, base: filepath.Join(td, "fia_glwb.yaml"), sens: filepath.Join(td, "sens", "named_fiag.yaml"), control: filepath.Join(td, "control_fiag.yaml")}
	prefix, _, ok := strings.Cut(read("fia_glwb.yaml"), "    glwb:\n")
	if !ok {
		t.Fatal("fia_glwb.yaml has no glwb block")
	}
	m.prefix = prefix
	write("fia_glwb.yaml", prefix+k64Riders)
	rows := strings.Split(strings.TrimSpace(read("modelpoints_fia_glwb.csv")), "\n")
	all, a, b := []string{rows[0] + ",glwb_rider"}, []string{rows[0] + ",glwb_rider"}, []string{rows[0] + ",glwb_rider"}
	for i, r := range rows[1:] {
		if i%2 == 0 {
			all, a = append(all, r+",Income A"), append(a, r+",Income A")
		} else {
			all, b = append(all, r+",Income B"), append(b, r+",Income B")
		}
	}
	write("modelpoints_fia_glwb.csv", strings.Join(all, "\n")+"\n")
	write("k64_a.csv", strings.Join(a, "\n")+"\n")
	write("k64_b.csv", strings.Join(b, "\n")+"\n")
	write("inforce/actuarigo_fia_glwb.yaml", read("inforce/actuarigo_fia_glwb.yaml")+"  glwb_rider: {column: glwb_rider}\n")
	line := func(name, inforce string) string {
		return "  - {name: " + name + ", product: fia, inforce: " + inforce + ", inforce_layout: inforce/actuarigo_fia_glwb.yaml, assumptions: fia_glwb.yaml, reserve_method: pv_cash_flows}\n"
	}
	write("k64_projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n"+
		"scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\nlines_of_business:\n"+
		line("fiag", "modelpoints_fia_glwb.csv")+line("fiag_a", "k64_a.csv")+line("fiag_b", "k64_b.csv"))
	sensLines := func(file string) string {
		return "    lines:\n      fiag: " + file + "\n      fiag_a: " + file + "\n      fiag_b: " + file + "\n"
	}
	write("k64_sensitivities.yaml", "format_version: 2\nsensitivities:\n  - name: named\n"+sensLines("sens/named_fiag.yaml")+"  - name: control\n"+sensLines("control_fiag.yaml"))
	write("k64_run.yaml", "projection: k64_projection.yaml\nsensitivities: k64_sensitivities.yaml\n")
	write("sens/named_fiag.yaml", "format_version: 2\nextends: ../fia_glwb.yaml\n")
	write("control_fiag.yaml", prefix+k64Riders)
	m.s = &Server{prefs: prefs{RunFile: filepath.Join(td, "k64_run.yaml")}}
	return m
}

func (m *k64Model) bytes(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// setControl writes the direct product file the sensitivity should equal:
// the base file with its riders as given.
func (m *k64Model) setControl(t *testing.T, riders string) {
	t.Helper()
	if err := os.WriteFile(m.control, []byte(m.prefix+riders), 0o644); err != nil {
		t.Fatal(err)
	}
}

// open is the sensitivity's document, as a fresh page opens it.
func (m *k64Model) open(t *testing.T) docResp {
	t.Helper()
	return apiGetDoc(t, m.s, docLiability, m.sens, "fia")
}

// saveIncomeB saves the sensitivity with Income B's schedule by policy
// year set to v (a page value), the rest of the riders as the page holds
// them.
func (m *k64Model) saveIncomeB(t *testing.T, v any) map[string]any {
	t.Helper()
	d := m.open(t)
	req := reqFrom(d, "fia")
	list := clone(d.Values[k64Key]).([]any)
	list[1].(map[string]any)["utilization_by_policy_year"] = v
	req.Values[k64Key] = list
	if !contains(req.Overrides, k64Key) {
		req.Overrides = append(req.Overrides, k64Key)
	}
	return apiSaveDoc(t, m.s, req)
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func clone(v any) any {
	b, _ := json.Marshal(v)
	var out any
	json.Unmarshal(b, &out)
	return out
}

// project runs the three lines under base, named and control, and is
// each sensitivity's present values by line.
func (m *k64Model) project(t *testing.T) map[string]map[string][]string {
	t.Helper()
	out := t.TempDir()
	err := runner.Run(context.Background(), runner.Options{Projection: filepath.Join(m.td, "k64_projection.yaml"), Nonforfeiture: "none", Financials: filepath.Join(m.td, "financials.yaml"), Out: out, Sensitivities: filepath.Join(m.td, "k64_sensitivities.yaml")})
	if err != nil {
		t.Fatalf("the projection did not run: %v", err)
	}
	f, err := os.Open(filepath.Join(out, "sensitivity_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// Every present value the summary gives (its deltas against the base
	// left out: the base's row has none).
	var cols []int
	for i, h := range records[0] {
		if strings.HasPrefix(h, "pv_") && !strings.Contains(h, "_delta") {
			cols = append(cols, i)
		}
	}
	if len(cols) < 5 {
		t.Fatalf("too few present values in %v", records[0])
	}
	rows := map[string]map[string][]string{}
	for _, r := range records[1:] {
		if rows[r[0]] == nil {
			rows[r[0]] = map[string][]string{}
		}
		var pv []string
		for _, i := range cols {
			pv = append(pv, records[0][i]+"="+r[i])
		}
		rows[r[0]][r[2]] = pv
	}
	for _, s := range []string{"base", "named", "control"} {
		for _, l := range []string{"fiag", "fiag_a", "fiag_b"} {
			if rows[s][l] == nil {
				t.Fatalf("no %s row for %s: %v", s, l, records[0])
			}
		}
	}
	return rows
}

// sameAsControl checks every line's named row equals the control's, and
// Income A's policies (fiag_a) equal the base's.
func sameAsControl(t *testing.T, stage string, rows map[string]map[string][]string) {
	t.Helper()
	for _, l := range []string{"fiag", "fiag_a", "fiag_b"} {
		if !reflect.DeepEqual(rows["named"][l], rows["control"][l]) {
			t.Errorf("%s: %s named %v, control %v", stage, l, rows["named"][l], rows["control"][l])
		}
	}
	if !reflect.DeepEqual(rows["named"]["fiag_a"], rows["base"]["fiag_a"]) {
		t.Errorf("%s: Income A's policies moved: named %v, base %v", stage, rows["named"]["fiag_a"], rows["base"]["fiag_a"])
	}
}

func TestSensIncomeRiderDefault(t *testing.T) {
	m := k64Setup(t)
	baseText := m.bytes(t, m.base)
	rows := m.project(t)
	if !reflect.DeepEqual(rows["named"]["fiag"], rows["base"]["fiag"]) {
		t.Fatalf("the clean sensitivity differs from the base")
	}
	if !reflect.DeepEqual(rows["named"]["fiag"], rows["control"]["fiag"]) {
		t.Fatalf("the control as the base differs from it")
	}
	inheritedB := rows["base"]["fiag_b"]

	// Default on the inherited [0.10, 0.35, 0.65]: the page sends the
	// schedule with no rate (flat([])).
	out := m.saveIncomeB(t, []any{map[string]any{"when": map[string]any{}, "value": []any{}}})
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("Default: %v", out)
	}
	got := m.bytes(t, m.sens)
	if !strings.Contains(got, "utilization_by_policy_year: ~") || strings.Contains(got, "[]") {
		t.Fatalf("Default wrote a schedule:\n%s", got)
	}
	if strings.Contains(got, "Income A") || !strings.Contains(got, "name: Income B") || strings.Contains(got, "fee_pct") {
		t.Fatalf("Default copied a rider's settings:\n%s", got)
	}
	if m.bytes(t, m.base) != baseText {
		t.Fatal("the save changed the base")
	}
	// A fresh reload: Income B on Default, Income A as before.
	d := m.open(t)
	list := d.Values[k64Key].([]any)
	if _, ok := list[1].(map[string]any)["utilization_by_policy_year"]; ok {
		t.Fatalf("reopened Income B holds a schedule: %v", list[1])
	}
	if list[0].(map[string]any)["name"] != "Income A" || list[0].(map[string]any)["utilization_by_age"] == nil {
		t.Fatalf("reopened Income A: %v", list[0])
	}
	// Saving the reopened page again changes nothing.
	if out := apiSaveDoc(t, m.s, reqFrom(d, "fia")); out["saved"] != true || out["ok"] != true || m.bytes(t, m.sens) != got {
		t.Fatalf("resave: %v\n%s", out, m.bytes(t, m.sens))
	}
	// The direct control: Income B with no utilization key.
	defaultRiders := strings.Replace(k64Riders, "        utilization_by_policy_year: [0.10, 0.35, 0.65]\n", "", 1)
	m.setControl(t, defaultRiders)
	rows = m.project(t)
	sameAsControl(t, "Default", rows)
	if reflect.DeepEqual(rows["named"]["fiag_b"], inheritedB) {
		t.Error("Default did not move Income B's policies")
	}
	defaultB := rows["named"]["fiag_b"]

	// A change to the base's Income B schedule after the sensitivity
	// chose Default: Income B stays on its own Default.
	changedBase := strings.Replace(baseText, "[0.10, 0.35, 0.65]", "[0.18, 0.40, 0.70]", 1)
	if err := os.WriteFile(m.base, []byte(changedBase), 0o644); err != nil {
		t.Fatal(err)
	}
	rows = m.project(t)
	if !reflect.DeepEqual(rows["named"]["fiag_b"], defaultB) {
		t.Errorf("a base change moved the sensitivity's Default: %v, was %v", rows["named"]["fiag_b"], defaultB)
	}
	if err := os.WriteFile(m.base, []byte(baseText), 0o644); err != nil {
		t.Fatal(err)
	}

	// Explicit zero: written [0], a different file from Default, the
	// same numbers (both start no withdrawals).
	out = m.saveIncomeB(t, []any{map[string]any{"when": map[string]any{}, "value": []any{0.0}}})
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("zero: %v", out)
	}
	if got := m.bytes(t, m.sens); !strings.Contains(got, "utilization_by_policy_year: [0]") || strings.Contains(got, "Income A") {
		t.Fatalf("zero:\n%s", got)
	}
	m.setControl(t, strings.Replace(k64Riders, "[0.10, 0.35, 0.65]", "[0]", 1))
	rows = m.project(t)
	sameAsControl(t, "zero", rows)
	if !reflect.DeepEqual(rows["named"]["fiag_b"], defaultB) {
		t.Errorf("zero differs from Default: %v, %v", rows["named"]["fiag_b"], defaultB)
	}

	// An explicit valid schedule.
	out = m.saveIncomeB(t, []any{map[string]any{"when": map[string]any{}, "value": []any{0.05, 0.25, 0.45}}})
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("explicit: %v", out)
	}
	valid := m.bytes(t, m.sens)
	if !strings.Contains(valid, "utilization_by_policy_year: [0.05, 0.25, 0.45]") || strings.Contains(valid, "Income A") {
		t.Fatalf("explicit:\n%s", valid)
	}
	m.setControl(t, strings.Replace(k64Riders, "[0.10, 0.35, 0.65]", "[0.05, 0.25, 0.45]", 1))
	rows = m.project(t)
	sameAsControl(t, "explicit", rows)

	// A schedule with no rate that Default cannot stand for (an emptied
	// rule among rules by policy) is refused: the runnable file kept byte
	// for byte, the field named.
	for name, v := range map[string]any{
		"empty rule":       []any{map[string]any{"when": map[string]any{"sex": "female"}, "value": []any{}}, map[string]any{"when": map[string]any{}, "value": []any{0.1}}},
		"empty first rule": []any{map[string]any{"when": map[string]any{}, "value": []any{}}, map[string]any{"when": map[string]any{"sex": "male"}, "value": []any{0.1}}},
	} {
		out := m.saveIncomeB(t, v)
		if out["saved"] != false || out["ok"] != false {
			t.Errorf("%s: saved %v", name, out)
		}
		if msg := strings.Join(texts(out["errors"]), " "); !strings.Contains(msg, "Share taking income by policy year") || !(strings.Contains(msg, "income rider number 2") || strings.Contains(msg, "income rider Income B")) {
			t.Errorf("%s: the message does not name the field: %q", name, msg)
		}
		if m.bytes(t, m.sens) != valid {
			t.Errorf("%s: the refused save changed the file:\n%s", name, m.bytes(t, m.sens))
		}
	}
	rows = m.project(t)
	sameAsControl(t, "after refusals", rows)

	// Reset to Base: the list's override dropped, the file back to its
	// base alone, and a later base change followed.
	d = m.open(t)
	req := reqFrom(d, "fia")
	req.Overrides = []string{}
	if out := apiSaveDoc(t, m.s, req); out["saved"] != true || out["ok"] != true {
		t.Fatalf("reset: %v", out)
	}
	if got := m.bytes(t, m.sens); strings.Contains(got, "glwb:") {
		t.Fatalf("reset kept the riders:\n%s", got)
	}
	if err := os.WriteFile(m.base, []byte(changedBase), 0o644); err != nil {
		t.Fatal(err)
	}
	m.setControl(t, strings.Replace(k64Riders, "[0.10, 0.35, 0.65]", "[0.18, 0.40, 0.70]", 1))
	rows = m.project(t)
	sameAsControl(t, "base changed after reset", rows)
	if !reflect.DeepEqual(rows["named"]["fiag"], rows["base"]["fiag"]) || reflect.DeepEqual(rows["named"]["fiag_b"], inheritedB) {
		t.Errorf("the sensitivity did not follow the base: named %v base %v", rows["named"]["fiag"], rows["base"]["fiag"])
	}
}

// A file already broken by the old Default (utilization_by_policy_year: [])
// is mended by the next save.
func TestSensIncomeRiderEmptyOnDisk(t *testing.T) {
	m := k64Setup(t)
	broken := "format_version: 2\nextends: ../fia_glwb.yaml\nfixed_indexed_annuity:\n  contract:\n" +
		strings.Replace(k64Riders, "[0.10, 0.35, 0.65]", "[]", 1)
	if err := os.WriteFile(m.sens, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	d := m.open(t)
	if out := apiSaveDoc(t, m.s, reqFrom(d, "fia")); out["saved"] != true || out["ok"] != true {
		t.Fatalf("save of the broken file: %v", out)
	}
	if got := m.bytes(t, m.sens); !strings.Contains(got, "utilization_by_policy_year: ~") {
		t.Fatalf("the empty schedule stayed:\n%s", got)
	}
	m.setControl(t, strings.Replace(k64Riders, "        utilization_by_policy_year: [0.10, 0.35, 0.65]\n", "", 1))
	sameAsControl(t, "mended", m.project(t))
}

func texts(v any) []string {
	var out []string
	xs, _ := v.([]any)
	for _, x := range xs {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestDefaultEmptiedSchedules(t *testing.T) {
	flatEmpty := []any{map[string]any{"when": map[string]any{}, "value": []any{}}}
	keep := []any{
		[]any{map[string]any{"when": map[string]any{}, "value": []any{0.0}}},
		[]any{map[string]any{"when": map[string]any{"sex": "female"}, "value": []any{}}},
		[]any{map[string]any{"when": map[string]any{}, "value": []any{}}, map[string]any{"when": map[string]any{"sex": "male"}, "value": []any{0.1}}},
		map[string]any{"from_table": "u.csv"},
	}
	for _, k := range keep {
		if emptiedSchedule(k) {
			t.Errorf("%v read as emptied", k)
		}
	}
	for _, e := range []any{[]any{}, flatEmpty, []any{map[string]any{"value": []any{}}}} {
		if !emptiedSchedule(e) {
			t.Errorf("%v not read as emptied", e)
		}
	}
	list := []any{map[string]any{"name": "A", "fee_pct": 0.01}, map[string]any{"name": "B", "utilization_by_policy_year": flatEmpty}}
	values := map[string]any{k64Key: list, "other": 1}
	got, left := defaultEmptiedSchedules(values, map[string]bool{k64Key: true, "other": true})
	if !reflect.DeepEqual(left, []string{k64Key + "[1].utilization_by_policy_year"}) {
		t.Errorf("left %v", left)
	}
	if _, ok := got[k64Key].([]any)[1].(map[string]any)["utilization_by_policy_year"]; ok {
		t.Error("kept the emptied schedule")
	}
	if _, ok := list[1].(map[string]any)["utilization_by_policy_year"]; !ok {
		t.Error("edited the request's list in place")
	}
	if got["other"] != 1 || !reflect.DeepEqual(got[k64Key].([]any)[0], list[0]) {
		t.Errorf("changed other values: %v", got)
	}
	// One block every policy holds.
	one := map[string]any{"fee_pct": 0.01, "utilization_by_policy_year": []any{}}
	got, _ = defaultEmptiedSchedules(map[string]any{k64Key: one}, map[string]bool{k64Key: true})
	if _, ok := got[k64Key].(map[string]any)["utilization_by_policy_year"]; ok {
		t.Error("one block kept its emptied schedule")
	}
	// What Default cannot stand for is found, and only that.
	rules := []any{map[string]any{"when": map[string]any{"sex": "female"}, "value": []any{}}, map[string]any{"when": map[string]any{}, "value": []any{0.1}}}
	if got := emptySchedulesLeft(map[string]any{k64Key: []any{list[0], map[string]any{"utilization_by_policy_year": rules}}}, map[string]bool{k64Key: true}); !reflect.DeepEqual(got, []string{k64Key + "[1].utilization_by_policy_year"}) {
		t.Errorf("empty rule left: %v", got)
	}
	ok := []any{map[string]any{"utilization_by_policy_year": []any{map[string]any{"when": map[string]any{}, "value": []any{0.0}}}}}
	if got := emptySchedulesLeft(map[string]any{k64Key: ok}, map[string]bool{k64Key: true}); got != nil {
		t.Errorf("a rate read as empty: %v", got)
	}
	// A list key not overridden is not touched.
	got, left = defaultEmptiedSchedules(map[string]any{k64Key: one}, map[string]bool{})
	if left != nil || !reflect.DeepEqual(got[k64Key], one) {
		t.Errorf("touched a key not overridden: %v", got)
	}
}
