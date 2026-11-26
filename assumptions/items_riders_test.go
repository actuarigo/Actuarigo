package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A life rider's numbers per policy (UI03 items): the term from the
// in-force file and the cover's end age by rules resolve to the rider the
// same numbers give flat.
func TestRiderNumbersPerPolicy(t *testing.T) {
	raw, err := os.ReadFile("../testdata/riders_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	load := func(repl ...string) *Basis {
		t.Helper()
		text := strings.NewReplacer("extends: liability_assumptions_term.yaml", "extends: "+filepath.Join(td, "liability_assumptions_term.yaml"),
			"riders/", filepath.Join(td, "riders")+"/").Replace(string(raw))
		for i := 0; i+1 < len(repl); i += 2 {
			if !strings.Contains(text, repl[i]) {
				t.Fatalf("the fixture has no %q", repl[i])
			}
			text = strings.Replace(text, repl[i], repl[i+1], 1)
		}
		path := filepath.Join(t.TempDir(), "riders.yaml")
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := LoadBasis(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	flat := load("    term_years: 10\n", "    term_years: 15\n", "    to_age: 70\n", "    to_age: 65\n")
	read := load("    term_years: 10\n", "    term_years: {from_inforce: rider_term}\n", "    to_age: 70\n", "    to_age: [{sex: female, value: 65}, {value: 70}]\n")
	p := Policy{Sex: Female, IssueAge: 40, Attrs: map[string]string{"rider_term": "15"}}
	for _, name := range []string{"TERM_INS", "ADB"} {
		want, err := flat.Rider(name).For(p)
		if err != nil {
			t.Fatal(err)
		}
		got, err := read.Rider(name).For(p)
		if err != nil {
			t.Fatal(err)
		}
		if got.TermYears != want.TermYears || got.ToAge != want.ToAge || got.Premium == nil || got.Premium.Table == nil {
			t.Errorf("%s: term %d to age %d, want %d %d", name, got.TermYears, got.ToAge, want.TermYears, want.ToAge)
		}
	}
	if read.Rider("TERM_INS").PerPolicy == nil || read.Rider("TERM_SPOUSE").PerPolicy != nil {
		t.Error("only the riders giving a number per policy read per policy")
	}
	if _, err := read.Rider("TERM_INS").For(Policy{Attrs: map[string]string{"rider_term": "-2"}}); err == nil || !strings.Contains(err.Error(), "term_years") {
		t.Errorf("a term of -2: %v", err)
	}
}

// A rider's rate may be a flat rate in place of its table ({table: 0.001},
// the standard table field's Value; UI04): the rate everywhere.
func TestRiderRateFlat(t *testing.T) {
	raw, err := os.ReadFile("../testdata/riders_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	text := strings.NewReplacer("extends: liability_assumptions_term.yaml", "extends: "+filepath.Join(td, "liability_assumptions_term.yaml"),
		"claim_rate: {table: riders/adb_q.csv}", "claim_rate: {table: 0.001}", "riders/", filepath.Join(td, "riders")+"/").Replace(string(raw))
	if !strings.Contains(text, "claim_rate: {table: 0.001}") {
		t.Fatal("the fixture's claim rate is not riders/adb_q.csv")
	}
	path := filepath.Join(t.TempDir(), "riders.yaml")
	os.WriteFile(path, []byte(text), 0o644)
	b, err := LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := b.Rider("ADB").For(Policy{IssueAge: 40})
	if err != nil || r.ClaimRate == nil || r.ClaimRate.Table == nil {
		t.Fatalf("the flat claim rate: %+v %v", r, err)
	}
}
