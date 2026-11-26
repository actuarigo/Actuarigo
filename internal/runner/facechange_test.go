package runner

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Records marking a change in the face (face_change_policy_year,
// face_before_change; OT1i): on a line with no nonforfeiture basis, and on
// one whose basis does not set benefit_change: allowance, they load and
// run, the run log says so once with the count, and every number equals
// the same records without the fields. With the option the change is
// valued (an increase and a decrease), with no note. A result read back
// from the store says the note too.
func TestFaceChangeFieldsRun(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	layout := write("layout.yaml", read(filepath.Join(td, "inforce/actuarigo_standard.yaml"))+
		"  face_change_policy_year: {column: face_change_policy_year}\n  face_before_change:      {column: face_before_change}\n")
	// The first record a decrease from 150,000 at policy year 6, the second
	// an increase from 80,000 at policy year 4; the rest unmarked.
	marks := map[int]string{1: ",6,150000", 2: ",4,80000"}
	var with, without strings.Builder
	for i, row := range strings.Split(strings.TrimRight(read(filepath.Join(td, "modelpoints_wl.csv")), "\n"), "\n") {
		extra := ",,"
		if i == 0 {
			extra = ",face_change_policy_year,face_before_change"
		}
		without.WriteString(row + extra + "\n")
		if m, ok := marks[i]; ok {
			extra = m
		}
		with.WriteString(row + extra + "\n")
	}
	projection := func(name, inforce string) string {
		return write(name, "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
			"  - name: whole_life\n    product: whole_life\n    inforce: "+inforce+
			"\n    inforce_layout: "+layout+"\n    assumptions: "+filepath.Join(td, "liability_assumptions_wl.yaml")+"\n")
	}
	projWith := projection("with.yaml", write("with.csv", with.String()))
	projWithout := projection("without.yaml", write("without.csv", without.String()))
	// The outputs name their input files by SHA-256: not numbers.
	shas := regexp.MustCompile(`[0-9a-f]{64}`)

	snfl := strings.Replace(read(filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml")),
		"../../tables/", filepath.ToSlash(filepath.Join(td, "..", "tables"))+"/", -1)
	plain := write("snfl.yaml", snfl)
	allowance := write("snfl_allowance.yaml", snfl+"\nbenefit_change: allowance\n")

	const said = "records mark a change in the face amount"
	run := func(name, proj, nf, store string) (string, string) {
		t.Helper()
		out := filepath.Join(dir, name)
		o := Options{Projection: proj, Reserves: filepath.Join(td, "reserves", "reserves.yaml"), Nonforfeiture: nf, Financials: "none",
			PolicySummary: true, Workers: 1, Batch: 100}
		if store != "" {
			_, log := storeRun(t, o, out, store, true)
			return out, log
		}
		var log bytes.Buffer
		o.Out, o.Log = out, &log
		if err := Run(t.Context(), o); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, log.String())
		}
		return out, log.String()
	}
	// numbers are the output CSVs of a run folder, by path, without the
	// file listing the inputs and with the input files' hashes masked.
	numbers := func(out string) map[string]string {
		m := map[string]string{}
		err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(p) != ".csv" || d.Name() == "run_inputs.csv" {
				return err
			}
			rel, _ := filepath.Rel(out, p)
			m[rel] = shas.ReplaceAllString(read(p), "SHA")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(m) == 0 {
			t.Fatalf("%s: no output CSVs", out)
		}
		return m
	}
	same := func(a, b map[string]string) bool {
		if len(a) != len(b) {
			return false
		}
		ok := true
		for k, v := range a {
			if b[k] != v {
				t.Logf("%s differs", k)
				ok = false
			}
		}
		return ok
	}

	for _, c := range []struct{ name, nf, why string }{
		{"no_basis", "none", "because the line has no nonforfeiture basis"},
		{"no_allowance", plain, "because the line's nonforfeiture basis does not take the change-in-benefit allowance"},
	} {
		a, logA := run(c.name+"_with", projWith, c.nf, "")
		b, logB := run(c.name+"_without", projWithout, c.nf, "")
		if n := strings.Count(logA, said); n != 1 || !strings.Contains(logA, "note        whole_life: 2 "+said) || !strings.Contains(logA, c.why) {
			t.Errorf("%s: the run log says the note %d times, want once for 2 records, %q:\n%s", c.name, n, c.why, logA)
		}
		if strings.Contains(logB, said) {
			t.Errorf("%s: records without the fields are noted:\n%s", c.name, logB)
		}
		if !same(numbers(a), numbers(b)) {
			t.Errorf("%s: the change fields moved the outputs", c.name)
		}
	}

	// With the option: valued, both directions, no note.
	a, logA := run("allowance_with", projWith, allowance, "")
	b, _ := run("allowance_without", projWithout, allowance, "")
	if strings.Contains(logA, said) {
		t.Errorf("benefit_change: allowance: the note is said:\n%s", logA)
	}
	if same(numbers(a), numbers(b)) {
		t.Error("benefit_change: allowance: the change fields moved nothing")
	}

	// Read back from the store: the note once again, nothing projected.
	st := filepath.Join(dir, "store")
	run("store_first", projWith, plain, st)
	out := filepath.Join(dir, "store_second")
	o := Options{Projection: projWith, Reserves: filepath.Join(td, "reserves", "reserves.yaml"), Nonforfeiture: plain, Financials: "none",
		PolicySummary: true, Workers: 1, Batch: 100}
	projected, log := storeRun(t, o, out, st, true)
	if len(projected) != 0 || strings.Count(log, said) != 1 {
		t.Errorf("the stored result: projected %v, note said %d times, want none and once:\n%s", projected, strings.Count(log, said), log)
	}
}
