package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The nlg guarantee's end as the ULSG test basis types it.
const ulsgNLGEnd = "    - name: nlg\n      kind: shadow_account\n      to_age: 100\n"

// ulsgEndLine writes, in dir, the ULSG test line reading an in-force file
// with a column SG_END (cells, one per record in order, declared as the
// attribute sg_end), the nlg guarantee's end given as end (YAML lines);
// with sens, the line's own file keeps the typed end and a sensitivity
// named "ends" gives end in a file extending it. It returns the projection
// file and the sensitivities file ("" without sens).
func ulsgEndLine(t *testing.T, dir, end string, cells []string, sens bool) (string, string) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	rows := readCSV(t, filepath.Join(td, "modelpoints_ulsg.csv"))
	if len(cells) != len(rows)-1 {
		t.Fatalf("%d cells for %d records", len(cells), len(rows)-1)
	}
	var b bytes.Buffer
	b.WriteString(strings.Join(append(rows[0], "SG_END"), ",") + "\n")
	for i, r := range rows[1:] {
		b.WriteString(strings.Join(append(r, cells[i]), ",") + "\n")
	}
	inforce := filepath.Join(dir, "inforce.csv")
	os.WriteFile(inforce, b.Bytes(), 0o644)
	lay, _ := os.ReadFile(filepath.Join(td, "inforce/actuarigo_ulsg.yaml"))
	layout := filepath.Join(dir, "layout.yaml")
	os.WriteFile(layout, append(lay, []byte("\nattributes:\n  sg_end: {column: SG_END, kind: number}\n")...), 0o644)
	own := end
	if sens {
		own = "      to_age: 100\n"
	}
	p := ulsgOpeningsLine(t, dir, inforce, layout, nil)
	basis := filepath.Join(dir, "basis.yaml")
	raw, _ := os.ReadFile(basis)
	text := string(raw)
	if !strings.Contains(text, ulsgNLGEnd) {
		t.Fatal("the fixture's nlg guarantee is not as the test expects")
	}
	withEnd := func(e string) string {
		return strings.Replace(text, ulsgNLGEnd, "    - name: nlg\n      kind: shadow_account\n"+e, 1)
	}
	os.WriteFile(basis, []byte(withEnd(own)), 0o644)
	if !sens {
		return p, ""
	}
	full := withEnd(end)
	at := strings.Index(full, "  secondary_guarantees:\n")
	os.WriteFile(filepath.Join(dir, "ends.yaml"), []byte("extends: basis.yaml\nuniversal_life:\n"+full[at:]), 0o644)
	s := filepath.Join(dir, "sensitivities.yaml")
	os.WriteFile(s, []byte("sensitivities:\n  - name: ends\n    lines:\n      ulsg: ends.yaml\n"), 0o644)
	return p, s
}

// ulsgCells are n cells of x, but blank at the places given.
func ulsgCells(x string, blank ...int) []string {
	out := make([]string, 16)
	for i := range out {
		out[i] = x
	}
	for _, i := range blank {
		out[i] = ""
	}
	return out
}

// A guarantee's To age read from an in-force column runs in a named
// sensitivity exactly as the same age typed in on the product (walk finding
// 111: the sensitivity ran with the guarantee removed), and the run log
// says once how many records the column gives none: no guarantee for them.
func TestULSGEndFromColumnInSensitivity(t *testing.T) {
	dir := t.TempDir()
	p, sens := ulsgEndLine(t, dir, "      to_age: {from_inforce: sg_end}\n", ulsgCells("92", 3, 7), true)
	var log bytes.Buffer
	o := Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Sensitivities: sens,
		Out: filepath.Join(dir, "out"), Detail: "all", PolicySummary: true, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	const note = "To age of secondary guarantee nlg: 2 records give none (a blank cell, no rule that matches, no table row, or 0): the guarantee does not cover them"
	if n := strings.Count(log.String(), note); n != 1 {
		t.Errorf("the note is in the run log %d times, want once:\n%s", n, log.String())
	}
	// The control: the product with to_age 92 typed, but none for the two
	// blank records (an end at issue, to age 1, is as none).
	ctl := t.TempDir()
	cp, _ := ulsgEndLine(t, ctl, "      to_age: {from_inforce: sg_end}\n", ulsgCells("92", 3, 7), false)
	co := Options{Projection: withFixtureScenarios(t, cp), Nonforfeiture: "none", Financials: "none",
		Out: filepath.Join(ctl, "out"), Detail: "all", PolicySummary: true}
	if err := Run(context.Background(), co); err != nil {
		t.Fatal(err)
	}
	typed := t.TempDir()
	tp, _ := ulsgEndLine(t, typed, "      to_age: 92\n", ulsgCells("92"), false)
	to := Options{Projection: withFixtureScenarios(t, tp), Nonforfeiture: "none", Financials: "none",
		Out: filepath.Join(typed, "out"), Detail: "all", PolicySummary: true}
	if err := Run(context.Background(), to); err != nil {
		t.Fatal(err)
	}
	ids := readCSV(t, filepath.Join(td(t), "modelpoints_ulsg.csv"))
	moved := 0
	for i, r := range ids[1:] {
		id := r[0]
		got := readFile(t, filepath.Join(dir, "out", "sensitivities", "ends", "ulsg", id+"_cashflows.csv"))
		if got != readFile(t, filepath.Join(dir, "out", "ulsg", id+"_cashflows.csv")) {
			moved++ // the base: to_age 100 typed
		}
		own := readFile(t, filepath.Join(ctl, "out", "ulsg", id+"_cashflows.csv"))
		if got != own {
			t.Errorf("%s: the sensitivity's cash flows differ from the product's with the same column", id)
		}
		if i == 3 || i == 7 {
			continue
		}
		if want := readFile(t, filepath.Join(typed, "out", "ulsg", id+"_cashflows.csv")); got != want {
			t.Errorf("%s: the column's 92 does not project as to_age 92 typed in", id)
		}
	}
	if moved == 0 {
		t.Error("the sensitivity projects every policy as the base's to_age 100: its column was not read")
	}
}

// A To age or Policy years that is not a whole number stops the run with
// the sentence Save and check gives (the field and its source in the
// pages' words, after the line and the record), never an engine key: from
// the in-force column, its fallback, or typed.
func TestULSGEndNotWholeStopsRun(t *testing.T) {
	noKeys := func(name string, err error) {
		for _, k := range []string{"to_age", "to_policy_year", "secondary_guarantees", "universal_life", "default", "from_inforce"} {
			if strings.Contains(err.Error(), k) {
				t.Errorf("%s: the run's stop names the key %s: %v", name, k, err)
			}
		}
	}
	run := func(end string, cells []string) error {
		dir := t.TempDir()
		p, _ := ulsgEndLine(t, dir, end, cells, false)
		return Run(context.Background(), Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out")})
	}
	half := ulsgCells("92")
	half[2] = "92.5"
	for _, c := range []struct {
		name, end string
		cells     []string
		want      string
	}{
		{"column", "      to_age: {from_inforce: sg_end}\n", half, "SG_UNDER: To age of secondary guarantee nlg: the in-force column sg_end gives 92.5, not a whole number"},
		{"column years", "      to_policy_year: {from_inforce: sg_end}\n", half, "SG_UNDER: Policy years of secondary guarantee nlg: the in-force column sg_end gives 92.5, not a whole number"},
		{"fallback", "      to_age: {from_inforce: sg_end, default: 92.5}\n", ulsgCells("92", 3), "To age of secondary guarantee nlg: the fallback, 92.5, is not a whole number"},
		{"fallback years", "      to_policy_year: {from_inforce: sg_end, default: 25.5}\n", ulsgCells("25", 3), "Policy years of secondary guarantee nlg: the fallback, 25.5, is not a whole number"},
		{"typed", "      to_age: 92.5\n", ulsgCells("92"), "To age of secondary guarantee nlg: the value typed, 92.5, is not a whole number"},
		{"typed years", "      to_policy_year: 25.5\n", ulsgCells("25"), "Policy years of secondary guarantee nlg: the value typed, 25.5, is not a whole number"},
	} {
		err := run(c.end, c.cells)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
			continue
		}
		noKeys(c.name, err)
		t.Logf("%s: the run stops: %v", c.name, err)
	}
}
