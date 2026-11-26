package gui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// attributePolicies are policies with the in-force attributes of
// testdata/inforce_attributes_layout.yaml, every combination the fixtures'
// rules tell apart.
func attributePolicies() []assumptions.Policy {
	var out []assumptions.Policy
	for _, sex := range []assumptions.Sex{assumptions.Male, assumptions.Female} {
		for _, age := range []int{30, 50} {
			for _, table := range []string{"GI", "SI", "FU"} {
				for _, channel := range []string{"bank", "direct"} {
					for _, adj := range []string{"", "0.9"} {
						out = append(out, assumptions.Policy{Sex: sex, IssueAge: age, PlanCode: "T20",
							Attrs: map[string]string{"mort_table": table, "channel": channel, "mort_adj": adj, "lapse_adj": adj}})
					}
				}
			}
		}
	}
	return out
}

// sameOnAttributes checks two bases resolve every attribute policy the
// same.
func sameOnAttributes(t *testing.T, want, got *assumptions.Basis, text string) {
	t.Helper()
	for _, p := range attributePolicies() {
		w, werr := want.For(p)
		g, gerr := got.For(p)
		if werr != nil || gerr != nil || !reflect.DeepEqual(w, g) {
			t.Fatalf("%v: assumptions differ after the round trip\nwant %+v (%v)\ngot  %+v (%v)\n%s", p, w, werr, g, gerr, text)
		}
	}
}

// Assumptions on in-force attributes survive the page: rules on an
// attribute are rule conditions like plan, and a value read from the
// in-force file (from_inforce, codes), which the page cannot edit, is one
// read-only rule written back as the file gave it, whether the file is
// patched (another key edited) or rewritten whole.
func TestAttributeRulesRoundTrip(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	for _, name := range []string{"liability_assumptions_attributes.yaml", "liability_assumptions_attributes_values.yaml"} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(td, name)
			want, err := assumptions.LoadBasis(p)
			if err != nil {
				t.Fatal(err)
			}
			d := apiGetDoc(t, s, docLiability, p, "term")
			if strings.Contains(name, "values") {
				rules, _ := d.Values["mortality.scalar"].([]any)
				if r, _ := rules[0].(map[string]any); len(rules) != 1 || r["raw"] == nil {
					t.Fatalf("mortality.scalar reads from the in-force file: want one read-only (raw) rule, got %v", d.Values["mortality.scalar"])
				}
			}
			for _, rewrite := range []bool{false, true} {
				req := reqFrom(d, "term")
				req.Values["basis_name"] = "renamed"
				req.Rewrite = rewrite
				if out := apiSaveDoc(t, s, req); out["saved"] != true {
					t.Fatalf("rewrite %v: not saved: %v", rewrite, out["errors"])
				}
				text, _ := os.ReadFile(p)
				got, err := assumptions.LoadBasis(p)
				if err != nil {
					t.Fatalf("rewrite %v: %v\n%s", rewrite, err, text)
				}
				if got.Name != "renamed" {
					t.Fatalf("rewrite %v: the edit was not saved:\n%s", rewrite, text)
				}
				sameOnAttributes(t, want, got, string(text))
			}
		})
	}

	// A file that extends nothing, through the whole-file emitter.
	raw, err := os.ReadFile("../../testdata/liability_assumptions_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(raw), "../tables/", filepath.ToSlash(mustAbs(t, "../../tables"))+"/")
	text = strings.Replace(text, "  rates_by_policy_year:          # rates", "  scalar:\n    - {channel: bank, from_inforce: lapse_adj, default: 1.2}\n    - {value: 1.0}\n  rates_by_policy_year:          # rates", 1)
	preneed := filepath.ToSlash(mustAbs(t, "../../tables")) + "/USA_Mortality/2015_preneed_basic_alb.csv"
	text = strings.Replace(text, "  table: "+preneed+"\n", "  table:\n    - {mort_table: [SI, FU], sex: male, value: "+filepath.ToSlash(mustAbs(t, "../../testdata/tables"))+"/ssa_2015_period_male_alb.csv}\n    - {value: "+preneed+"}\n", 1)
	text = strings.Replace(text, `  scalar:                      # fully underwritten term: lighter at younger issue ages
    - {issue_age: [0, 39],  value: 0.12}
    - {issue_age: [40, 54], value: 0.16}
    - {value: 0.20}`, "  scalar: {from_inforce: mort_adj, codes: {\"0.9\": 0.9}, default: 0.2}", 1)
	for _, k := range []string{"from_inforce: lapse_adj", "mort_table: [SI, FU]", "from_inforce: mort_adj"} {
		if !strings.Contains(text, k) {
			t.Fatalf("test setup: %q not added", k)
		}
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src.yaml")
	os.WriteFile(src, []byte(text), 0o644)
	want, err := assumptions.LoadBasis(src)
	if err != nil {
		t.Fatal(err)
	}
	values, err := parseAssumptions([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	emitted, err := emitAssumptions(viaJSON(t, values), dir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.yaml")
	os.WriteFile(out, emitted, 0o644)
	got, err := assumptions.LoadBasis(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, emitted)
	}
	sameOnAttributes(t, want, got, string(emitted))
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
