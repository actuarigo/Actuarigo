package projection

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// fiaBasisWith is the FIA fixture basis with old replaced by new, loaded.
func fiaBasisWith(t *testing.T, old, new string) *assumptions.Basis {
	t.Helper()
	raw, err := os.ReadFile("../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	text := strings.NewReplacer("../tables/", tables+"/", "interest_scenarios_3.yaml", filepath.Join(td, "interest_scenarios_3.yaml"),
		"index_scenarios.yaml", filepath.Join(td, "index_scenarios.yaml")).Replace(string(raw))
	if !strings.Contains(text, old) {
		t.Fatalf("the fixture has no %q", old)
	}
	path := filepath.Join(t.TempDir(), "fia.yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(text, old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// An index strategy's numbers read per policy (UI03 items: the floor from
// the in-force file, the term by rules) project every policy exactly as
// the same numbers given flat: the engine reads the policy's strategy.
func TestStrategyNumbersPerPolicyProject(t *testing.T) {
	const old = "      term_months: 12\n      index: {scenario: SP500}\n      cap_by_policy_year: [0.08, 0.07, 0.06]\n"
	flat := fiaBasisWith(t, old, "      term_months: 12\n      index: {scenario: SP500}\n      cap_by_policy_year: [0.08, 0.07, 0.06]\n      floor: -0.01\n")
	read := fiaBasisWith(t, old, "      term_months: [{plan: FIA7, value: 12}, {value: 24}]\n      index: {scenario: SP500}\n      cap_by_policy_year: [0.08, 0.07, 0.06]\n      floor: {from_inforce: sp_floor}\n")
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mps := readFile(t, ProductFIA, "../testdata/inforce/actuarigo_fia.yaml", "../testdata/modelpoints_fia.csv")
	floor := "-0.01"
	project := func(b *assumptions.Basis) []Result {
		e, err := NewEngine(b, s.Config(Line{Product: ProductFIA}))
		if err != nil {
			t.Fatal(err)
		}
		var out []Result
		for _, mp := range mps {
			mp.Attrs = map[string]string{"sp_floor": floor}
			r, err := e.Project(mp)
			if err != nil {
				t.Fatalf("%s: %v", mp.ID, err)
			}
			out = append(out, r)
		}
		return out
	}
	want, got := project(flat), project(read)
	held := 0
	for i := range mps {
		if strings.Contains(strings.Join(mps[i].FIA.Strategies, "|"), "SP500_CAP") {
			held++
		}
		if d := bitDiff(reflect.ValueOf(got[i].Flows), reflect.ValueOf(want[i].Flows), "CashFlows"); d != "" {
			t.Errorf("%s: per policy, not as flat: %s", mps[i].ID, d)
		}
	}
	if held == 0 {
		t.Fatal("no record holds SP500_CAP")
	}
	// The records' own floor is read: a floor of 3% credits more.
	floor = "0.03"
	moved := 0
	for i, r := range project(read) {
		if bitDiff(reflect.ValueOf(r.Flows), reflect.ValueOf(want[i].Flows), "CashFlows") != "" {
			moved++
		}
	}
	if moved == 0 {
		t.Error("a 3% floor read per policy moved no record's projection")
	}
}
