package projection

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// modeBasis is the basis file base extended by a premium.mode block (the
// YAML under mode:), in the test's directory.
func modeBasis(t *testing.T, base, mode string) (*assumptions.Basis, error) {
	t.Helper()
	abs, err := filepath.Abs(base)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "mode.yaml")
	if err := os.WriteFile(p, []byte("format_version: 2\nextends: "+abs+"\npremium:\n  mode: "+mode+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return loadFixture(t, p)
}

// A premium.mode equal to each record's in-force premium_mode gives the
// same model points and the same projection as the key left out (UI01_4e):
// for each mode the fixture holds, the records on it read and project
// identically on a basis giving that mode.
func TestPremiumModeEqualsInforceMode(t *testing.T) {
	for _, c := range []struct {
		product, inforce, layout, basis string
		cfg                             Config
	}{
		{ProductTerm, "modelpoints_term_rates.csv", "actuarigo_standard.yaml", "liability_assumptions_term_rates.yaml", Config{HorizonMonths: 600, ValuationDate: date(2026, 1, 31)}},
		{ProductWholeLife, "modelpoints_wl_modprem.csv", "actuarigo_modprem.yaml", "wl_modprem.yaml", Config{HorizonMonths: 600, ValuationDate: date(2025, 12, 31)}},
	} {
		t.Run(c.basis, func(t *testing.T) {
			plain, err := assumptions.LoadBasis("../testdata/" + c.basis)
			if err != nil {
				t.Fatal(err)
			}
			read := func(b *assumptions.Basis) []ModelPoint {
				return readFixture(t, "../testdata/"+c.inforce, "../testdata/inforce/"+c.layout, c.product, b)
			}
			want := read(plain)
			cfg := c.cfg
			cfg.Product = c.product
			modes := map[PremiumMode]bool{}
			for _, mp := range want {
				modes[mp.PremiumMode] = true
			}
			if len(modes) < 2 {
				t.Fatalf("modes %v: the fixture should hold several", modes)
			}
			for m := range modes {
				given, err := modeBasis(t, "../testdata/"+c.basis, string(m))
				if err != nil {
					t.Fatal(err)
				}
				got := read(given)
				if len(got) != len(want) {
					t.Fatalf("%s: %d records, want %d", m, len(got), len(want))
				}
				for i, mp := range got {
					if mp.PremiumMode != m {
						t.Fatalf("%s: premium mode %s, want the basis' %s", mp.ID, mp.PremiumMode, m)
					}
					if want[i].PremiumMode != m {
						continue
					}
					if !reflect.DeepEqual(mp, want[i]) {
						t.Errorf("%s: the model point differs from the in-force mode's", mp.ID)
					}
					a, err := Project(want[i], plain, cfg)
					if err != nil {
						t.Fatal(err)
					}
					b, err := Project(mp, given, cfg)
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(a.Flows, b.Flows) || a.Summary.PV != b.Summary.PV {
						t.Errorf("%s: premium.mode %s projects differently from the record's own", mp.ID, m)
					}
				}
			}
		})
	}
}

// premium.mode varies by policy as other keys do, and a layout need not
// map premium_mode when the basis gives it; a record's premium_mode cell,
// mapped or not, is not read.
func TestPremiumModeVariesAndNeedsNoColumn(t *testing.T) {
	b, err := modeBasis(t, "../testdata/liability_assumptions_term_rates.yaml", "\n    - {sex: F, value: monthly}\n    - {value: quarterly}")
	if err != nil {
		t.Fatal(err)
	}
	const layout = `name: no mode
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {column: issue_date}
  face: {column: face}
  policy_count: {column: policy_count}
  pay_years: {column: pay_years}
  coverage_years: {column: coverage_years}
  smoker: {column: smoker}
`
	p := filepath.Join(t.TempDir(), "layout.yaml")
	if err := os.WriteFile(p, []byte(layout), 0o644); err != nil {
		t.Fatal(err)
	}
	const rows = "id,sex,issue_age,issue_date,face,policy_count,pay_years,coverage_years,smoker\n" +
		"A,M,40,2020-01-01,100000,1,10,10,nonsmoker\nB,F,41,2020-01-01,100000,1,10,10,nonsmoker\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "rows.csv"), []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	mps := readFixture(t, filepath.Join(filepath.Dir(p), "rows.csv"), p, ProductTerm, b)
	if len(mps) != 2 || mps[0].PremiumMode != Quarterly || mps[1].PremiumMode != Monthly {
		t.Fatalf("modes %v, want quarterly then monthly", mps)
	}
	plain, err := assumptions.LoadBasis("../testdata/liability_assumptions_term_rates.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout(p)
	if err != nil {
		t.Fatal(err)
	}
	// Without premium.mode the layout leaves the mode out: blank, annual
	// (UI02_2a), so it is not missing.
	if got := l.MissingNeeds(ProductTerm, plain); len(got) != 0 || !l.lacks(ProductTerm, plain, "premium_mode") {
		t.Errorf("no premium.mode: missing %v", got)
	}
	// A mapped column holding what the engine would refuse is not read.
	odd := readFixture(t, "../testdata/modelpoints_term_rates.csv", "../testdata/inforce/actuarigo_standard.yaml", ProductTerm, b)
	for _, mp := range odd {
		if want := map[bool]PremiumMode{true: Monthly, false: Quarterly}[mp.Sex == assumptions.Female]; mp.PremiumMode != want {
			t.Errorf("%s: mode %s, want %s", mp.ID, mp.PremiumMode, want)
		}
	}
}

// premium.mode takes the four modes and, on a deferred annuity, single:
// another value is an error naming them; single on a life product is
// refused; and the mode a policy is given goes through the product's
// checks (a flexible premium FDA paying for years refuses single).
func TestPremiumModeChecks(t *testing.T) {
	if _, err := modeBasis(t, "../testdata/liability_assumptions_term_rates.yaml", "fortnightly"); err == nil ||
		!strings.Contains(err.Error(), "premium.mode") || !strings.Contains(err.Error(), "annual, semiannual, quarterly, monthly or single") {
		t.Errorf("fortnightly: err = %v, want the allowed modes named", err)
	}
	if _, err := modeBasis(t, "../testdata/liability_assumptions_term_rates.yaml", "single"); err == nil || !strings.Contains(err.Error(), "premium.mode single applies to a deferred annuity") {
		t.Errorf("single on term: err = %v, want refused", err)
	}
	b, err := modeBasis(t, "../testdata/liability_assumptions_fda_flex.yaml", "single")
	if err != nil {
		t.Fatal(err)
	}
	mps := readFixture(t, "../testdata/modelpoints_fda_flex.csv", "../testdata/inforce/actuarigo_fda.yaml", ProductFDA, b)
	if len(mps) == 0 || mps[0].PremiumMode != Single {
		t.Fatalf("read %d records, want single", len(mps))
	}
	if _, err := Project(mps[0], b, Config{Product: ProductFDA, HorizonMonths: 120, ValuationDate: date(2025, 12, 31)}); err == nil || !strings.Contains(err.Error(), "single premium requires pay_years = 1") {
		t.Errorf("single on a flexible FDA: err = %v, want the record refused", err)
	}
}

// A policy premium.mode gives no mode (no rule that matches, a blank one, or
// a table with no row for it) keeps its record's own, a blank one's default included: it reads
// and projects as the key left out (ACT-346).
func TestPremiumModeBlankKeepsRecords(t *testing.T) {
	for _, c := range []struct {
		product, inforce, layout, basis string
		column, rule, value             string // the records given a mode
	}{
		{ProductTerm, "modelpoints_term_rates.csv", "actuarigo_standard.yaml", "liability_assumptions_term_rates.yaml", "sex", "sex", "F"},
		{ProductFDA, "modelpoints_fda_flex.csv", "actuarigo_fda.yaml", "liability_assumptions_fda_flex.yaml", "sex", "sex", "F"},
		{ProductEndowment, "modelpoints_endowment.csv", "actuarigo_standard.yaml", "liability_assumptions_endowment.yaml", "plan_code", "plan", "E20"},
	} {
		raw, err := os.ReadFile("../testdata/" + c.inforce)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		at := -1
		for i, h := range strings.Split(lines[0], ",") {
			if h == "premium_mode" {
				at = i
			}
		}
		table := filepath.Join(t.TempDir(), "modes.csv")
		if err := os.WriteFile(table, []byte(c.column+",value\n"+c.value+",monthly\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Every third record's own mode blank.
		for i := 1; i < len(lines); i += 3 {
			f := strings.Split(lines[i], ",")
			if f[at] == "single" {
				continue // its one payment is not a blank's default here
			}
			f[at] = ""
			lines[i] = strings.Join(f, ",")
		}
		file := filepath.Join(t.TempDir(), "rows.csv")
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		plain, err := loadFixture(t, "../testdata/"+c.basis)
		if err != nil {
			t.Fatal(err)
		}
		read := func(b *assumptions.Basis) []ModelPoint {
			return readFixture(t, file, "../testdata/inforce/"+c.layout, c.product, b)
		}
		want := read(plain)
		for name, mode := range map[string]string{
			"a blank rule": "\n    - {" + c.rule + ": " + c.value + ", value: monthly}\n    - {value: \"\"}",
			"no rule":      "\n    - {" + c.rule + ": " + c.value + ", value: monthly}",
			"a table":      "{from_table: " + table + "}",
		} {
			b, err := modeBasis(t, "../testdata/"+c.basis, mode)
			if err != nil {
				t.Fatalf("%s, %s: %v", c.product, name, err)
			}
			got, own, given := read(b), 0, 0
			for i, mp := range got {
				if c.rule == "plan" && mp.PlanCode == c.value || c.rule == "sex" && mp.Sex == assumptions.Female {
					given++
					if mp.PremiumMode != Monthly {
						t.Errorf("%s, %s: %s has mode %s, want monthly", c.product, name, mp.ID, mp.PremiumMode)
					}
					continue
				}
				own++
				if !reflect.DeepEqual(mp, want[i]) {
					t.Errorf("%s, %s: %s reads as %+v, want its record's own mode: %+v", c.product, name, mp.ID, mp, want[i])
				}
			}
			if own == 0 || given == 0 || len(got) != len(want) {
				t.Errorf("%s, %s: %d on their own mode, %d given one, of %d", c.product, name, own, given, len(want))
			}
		}
	}
}
