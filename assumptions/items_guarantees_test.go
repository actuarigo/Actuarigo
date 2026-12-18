package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A secondary guarantee's numbers per policy (UI04): its end age from the
// in-force file and its interest rate by rules resolve to the guarantee
// the same numbers give flat; a guarantee giving none reads nothing per
// policy.
func TestGuaranteeNumbersPerPolicy(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_ulsg.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	// Keep the modified basis out of shared testdata, which other packages
	// read concurrently. Its unchanged inputs still resolve to the fixtures.
	fixture := strings.ReplaceAll(string(raw), "../tables/", filepath.Join(filepath.Dir(td), "tables")+"/")
	for _, name := range []string{"interest_scenarios_3.yaml", "ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv", "ulsg_min_prem.csv"} {
		fixture = strings.ReplaceAll(fixture, name, filepath.Join(td, name))
	}
	load := func(repl ...string) *Basis {
		t.Helper()
		text := fixture
		for i := 0; i+1 < len(repl); i += 2 {
			if !strings.Contains(text, repl[i]) {
				t.Fatalf("the fixture has no %q", repl[i])
			}
			text = strings.Replace(text, repl[i], repl[i+1], 1)
		}
		path := filepath.Join(t.TempDir(), "guarantees.yaml")
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := loadFixture(t, path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	flat := load("      to_age: 85\n", "      to_age: 90\n", "      interest_rate: 0.02\n", "      interest_rate: 0.03\n")
	read := load("      to_age: 85\n", "      to_age: {from_inforce: sg_age, default: 85}\n", "      interest_rate: 0.02\n", "      interest_rate: [{sex: female, value: 0.03}, {value: 0.02}]\n")
	p := Policy{Sex: Female, IssueAge: 40, Attrs: map[string]string{"sg_age": "90"}}
	gs := func(b *Basis) []SecondaryGuarantee { return b.UniversalLife.SecondaryGuarantees }
	want, err := gs(flat)[1].For(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := gs(read)[1].For(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.ToAge != want.ToAge || got.InterestRate != want.InterestRate || got.ToAge != 90 {
		t.Errorf("to age %d rate %v, want %d %v", got.ToAge, got.InterestRate, want.ToAge, want.InterestRate)
	}
	if gs(read)[1].PerPolicy == nil || gs(read)[0].PerPolicy != nil {
		t.Error("only the guarantee giving a number per policy reads per policy")
	}
	if g, err := gs(read)[1].For(Policy{Sex: Male}); err != nil || g.ToAge != 85 || g.InterestRate != 0.02 {
		t.Errorf("a blank cell and a male: to age %d rate %v, %v", g.ToAge, g.InterestRate, err)
	}
}
