package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The K40 fixture: universal life and indexed universal life with standard
// loans, 6.1% charged and 3.4% credited on the collateral; a named
// sensitivity iul_loans over the IUL file changing the charged rate only.
const k40Loans = "policy_loans:\n  loan_basis: account_value\n  charged_rate: 0.061\n  credited_rate_on_collateral: 0.034\n"

type k40 struct {
	t        *testing.T
	s        *Server
	td       string
	ul, iul  string
	sens     string
	ulBefore []byte
}

func newK40(t *testing.T) *k40 {
	t.Helper()
	td := copyTree(t)
	k := &k40{t: t, td: td, ul: filepath.Join(td, "liability_assumptions_ul.yaml"), iul: filepath.Join(td, "liability_assumptions_iul.yaml"), sens: filepath.Join(td, "sens", "iul_loans.yaml")}
	for _, p := range []string{k.ul, k.iul} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, p, string(b)+k40Loans)
	}
	writeFile(t, k.sens, "format_version: 2\n\nextends: ../liability_assumptions_iul.yaml\nbasis_name: \"iul loans\"\npolicy_loans:\n  charged_rate: 0.065\n")
	sp := filepath.Join(td, "sensitivities.yaml")
	b, _ := os.ReadFile(sp)
	writeFile(t, sp, string(b)+"  - name: iul_loans\n    lines:\n      iul: sens/iul_loans.yaml\n")
	run := filepath.Join(td, "k40_run.yaml")
	writeFile(t, filepath.Join(td, "k40_projection.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nscenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\nlines_of_business:\n"+
		"  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml, reserve_method: pv_cash_flows}\n"+
		"  - {name: iul, product: iul, inforce: modelpoints_iul.csv, inforce_layout: inforce/actuarigo_iul.yaml, assumptions: liability_assumptions_iul.yaml, reserve_method: pv_cash_flows}\n")
	writeFile(t, run, "projection: k40_projection.yaml\nnonforfeiture: none\nfinancials: none\nsensitivities: sensitivities.yaml\n")
	k.s = &Server{prefs: prefs{RunFile: run}}
	k.ulBefore, _ = os.ReadFile(k.ul)
	return k
}

// saveUL saves the UL file as the page does, with the collateral's rate
// set to v (nil: blank) and any other values in more.
func (k *k40) saveUL(v any, more map[string]any) map[string]any {
	k.t.Helper()
	d := apiGetDoc(k.t, k.s, docLiability, k.ul, "ul")
	req := reqFrom(d, "ul")
	if v == nil {
		req.Values[loanCreditedKey] = nil
	} else {
		req.Values[loanCreditedKey] = flatRule(v)
	}
	for key, x := range more {
		req.Values[key] = x
	}
	return apiSaveDoc(k.t, k.s, req)
}

// runsAs checks a saved liability file runs for product: the loader and the
// product's checks, as a run reads it.
func (k *k40) runsAs(path, product string) *assumptions.Basis {
	t := k.t
	t.Helper()
	opts := k.s.runLiabilityOptions()
	opts.Blocks = projection.ProductBlocks(product)
	b, err := assumptions.LoadBasisWith(path, opts)
	if err == nil {
		err = projection.CheckBasis(product, b)
	}
	if err != nil {
		raw, _ := os.ReadFile(path)
		t.Fatalf("%s does not run: %v\n%s", path, err, raw)
	}
	return b
}

func refusedAtCollateral(t *testing.T, what string, out map[string]any) {
	t.Helper()
	if out["saved"] != false || out["refused"] != true || out["ok"] != false {
		t.Fatalf("%s: saved %v refused %v ok %v: %v, want refused", what, out["saved"], out["refused"], out["ok"], out["errors"])
	}
	if !messageNames(out, loanCreditedKey) {
		t.Errorf("%s: the refusal is not at Collateral earns: %v", what, out["messages"])
	}
	words := strings.Join(uiTextsOf(out), " ")
	if !strings.Contains(words, "Collateral earns") || !strings.Contains(words, "no default") || strings.Contains(words, "credited_rate_on_collateral") {
		t.Errorf("%s: the refusal's words: %q", what, words)
	}
}

func uiTextsOf(out map[string]any) []string {
	var s []string
	for _, e := range out["errors"].([]any) {
		s = append(s, e.(string))
	}
	return s
}

// Blank on standard loans is refused before anything is written, at the
// field; the file keeps its bytes and its time. An explicit rate, zero
// included, saves and runs, and the original rate typed back writes the
// original bytes.
func TestCollateralBlankRefusedUL(t *testing.T) {
	k := newK40(t)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(k.ul, old, old)
	refusedAtCollateral(t, "blank", k.saveUL(nil, nil))
	after, _ := os.ReadFile(k.ul)
	if string(after) != string(k.ulBefore) {
		t.Fatalf("the refused save changed the file:\n%s", after)
	}
	if fi, _ := os.Stat(k.ul); !fi.ModTime().Equal(old) {
		t.Errorf("the refused save wrote the file (time %v, was %v)", fi.ModTime(), old)
	}
	k.runsAs(k.ul, "ul")

	for _, c := range []struct {
		v    any
		want string
		rate float64
	}{{0.0, "credited_rate_on_collateral: 0\n", 0}, {0.05, "credited_rate_on_collateral: 0.05\n", 0.05}} {
		out := k.saveUL(c.v, nil)
		if out["saved"] != true || out["ok"] != true {
			t.Fatalf("%v: %v", c.v, out)
		}
		fileHas(t, k.ul, c.want)
		b := k.runsAs(k.ul, "ul")
		if r, ok := oneRate(b); !ok || r != c.rate {
			t.Errorf("%v: loaded collateral rate %v", c.v, r)
		}
		// After a valid save, blank is still refused, the new rate kept.
		before, _ := os.ReadFile(k.ul)
		refusedAtCollateral(t, "blank after a rate", k.saveUL(nil, nil))
		if after, _ := os.ReadFile(k.ul); string(after) != string(before) {
			t.Fatalf("the refused save changed the file")
		}
	}
	// Retry with the original rate: the original file, byte for byte.
	if out := k.saveUL(0.034, nil); out["saved"] != true || out["ok"] != true {
		t.Fatal(out)
	}
	if after, _ := os.ReadFile(k.ul); string(after) != string(k.ulBefore) {
		t.Errorf("the original rate typed back is not the original file:\n%s", after)
	}
}

// oneRate is a basis' one collateral rate.
func oneRate(b *assumptions.Basis) (float64, bool) {
	if b.PolicyLoans == nil {
		return 0, false
	}
	xs := b.PolicyLoans.CreditedRate.Values()
	if len(xs) != 1 {
		return 0, false
	}
	return xs[0], true
}

func fileHas(t *testing.T, path string, want ...string) {
	t.Helper()
	raw, _ := os.ReadFile(path)
	for _, w := range want {
		if !strings.Contains(string(raw), w) {
			t.Errorf("%s has no %q:\n%s", filepath.Base(path), w, raw)
		}
	}
}

// Loan types and the loans switch: participating loans take no collateral
// rate, so leaving it out is no refusal; back to standard with none is.
// Switching loans off writes no block, which needs none.
func TestCollateralLoanMethods(t *testing.T) {
	k := newK40(t)
	if out := k.saveUL(nil, map[string]any{loanTypeKey: assumptions.LoanParticipating}); out["saved"] != true || out["ok"] != true {
		t.Fatalf("to participating: %v", out)
	}
	fileHas(t, k.ul, "type: participating")
	k.runsAs(k.ul, "ul")
	part, _ := os.ReadFile(k.ul)
	refusedAtCollateral(t, "back to standard with no rate", k.saveUL(nil, map[string]any{loanTypeKey: assumptions.LoanStandard}))
	if after, _ := os.ReadFile(k.ul); string(after) != string(part) {
		t.Fatalf("the refused save changed the file:\n%s", after)
	}
	if out := k.saveUL(0.034, map[string]any{loanTypeKey: assumptions.LoanStandard}); out["saved"] != true || out["ok"] != true {
		t.Fatalf("back to standard with a rate: %v", out)
	}
	k.runsAs(k.ul, "ul")
	// An account value loan basis and a loan rate from each record keep
	// the rule: blank is refused whatever the other loan settings.
	refusedAtCollateral(t, "cash value basis", k.saveUL(nil, map[string]any{loanBasisKey: assumptions.LoanBasisValues[0]}))
	refusedAtCollateral(t, "charged from records", k.saveUL(nil, map[string]any{loanChargedKey: nil}))

	// Loans off: no block, no refusal.
	d := apiGetDoc(t, k.s, docLiability, k.ul, "ul")
	req := reqFrom(d, "ul")
	for key := range req.Values {
		if strings.HasPrefix(key, loansKey+".") {
			req.Values[key] = nil
		}
	}
	var on []string
	for _, f := range d.On {
		if f != loansKey {
			on = append(on, f)
		}
	}
	req.On = on
	if out := apiSaveDoc(t, k.s, req); out["saved"] != true {
		t.Fatalf("loans off: %v", out)
	}
	if raw, _ := os.ReadFile(k.ul); strings.Contains(string(raw), "credited_rate_on_collateral") && !strings.Contains(string(raw), "policy_loans:") {
		t.Errorf("loans off left the rate:\n%s", raw)
	}
}

// A file that already lacked the rate is not the save's doing: another
// edit is written and the gap listed, as every incomplete product file is.
func TestCollateralAlreadyMissing(t *testing.T) {
	k := newK40(t)
	writeFile(t, k.ul, strings.Replace(string(k.ulBefore), "  credited_rate_on_collateral: 0.034\n", "", 1))
	out := k.saveUL(nil, map[string]any{loanChargedKey: flatRule(0.07)})
	if out["saved"] != true || out["ok"] != false || out["refused"] == true {
		t.Fatalf("saved %v ok %v refused %v: %v", out["saved"], out["ok"], out["refused"], out["errors"])
	}
	fileHas(t, k.ul, "charged_rate: 0.07")
}

// Loans just switched on (no block before the save) with no collateral
// rate yet: not a runnable file's settings lost, so the file is written
// and the gap listed, as before ACT-163; the rate typed then runs.
func TestCollateralLoansSwitchedOn(t *testing.T) {
	k := newK40(t)
	writeFile(t, k.ul, strings.Replace(string(k.ulBefore), k40Loans, "", 1))
	out := k.saveUL(nil, map[string]any{loanChargedKey: flatRule(0.061)})
	if out["saved"] != true || out["ok"] != false || out["refused"] == true || !messageNames(out, loanCreditedKey) {
		t.Fatalf("saved %v ok %v refused %v: %v", out["saved"], out["ok"], out["refused"], out["errors"])
	}
	fileHas(t, k.ul, "policy_loans:", "charged_rate: 0.061")
	if out := k.saveUL(0.034, nil); out["saved"] != true || out["ok"] != true {
		t.Fatalf("the rate typed: %v", out)
	}
	k.runsAs(k.ul, "ul")
}

// A named IUL sensitivity: blanking the inherited rate on purpose (the
// page's former Default, written key: ~) is refused, both files kept;
// Base, a rate and zero save and run.
func TestCollateralSensitivity(t *testing.T) {
	k := newK40(t)
	sensBefore, _ := os.ReadFile(k.sens)
	baseBefore, _ := os.ReadFile(k.iul)
	save := func(v any, override bool) map[string]any {
		d := apiGetDoc(t, k.s, docLiability, k.sens, "iul")
		req := reqFrom(d, "iul")
		var ov []string
		for _, o := range req.Overrides {
			if o != loanCreditedKey {
				ov = append(ov, o)
			}
		}
		req.Overrides = ov
		if override {
			req.Overrides = append(req.Overrides, loanCreditedKey)
			if v == nil {
				req.Values[loanCreditedKey], req.Blanked = nil, []string{loanCreditedKey}
			} else {
				req.Values[loanCreditedKey] = flatRule(v)
			}
		}
		if req.Overrides == nil {
			req.Overrides = []string{}
		}
		return apiSaveDoc(t, k.s, req)
	}
	out := save(nil, true)
	refusedAtCollateral(t, "sensitivity blank", out)
	if !strings.Contains(strings.Join(uiTextsOf(out), " "), "Base") {
		t.Errorf("the sensitivity's refusal does not name Base: %v", out["errors"])
	}
	if s, _ := os.ReadFile(k.sens); string(s) != string(sensBefore) {
		t.Fatalf("the refused save changed the sensitivity:\n%s", s)
	}
	if b, _ := os.ReadFile(k.iul); string(b) != string(baseBefore) {
		t.Fatalf("the refused save changed the base")
	}
	for _, v := range []any{0.0, 0.05} {
		if out := save(v, true); out["saved"] != true || out["ok"] != true {
			t.Fatalf("%v: %v", v, out)
		}
		k.runsAs(k.sens, "iul")
	}
	if out := save(nil, false); out["saved"] != true || out["ok"] != true {
		t.Fatalf("Base: %v", out)
	}
	if s, _ := os.ReadFile(k.sens); string(s) != string(sensBefore) {
		t.Errorf("Base is not the sensitivity as it was:\n%s", s)
	}
	b := k.runsAs(k.sens, "iul")
	if r, ok := oneRate(b); !ok || r != 0.034 {
		t.Errorf("Base: collateral rate %v, want the base's 0.034", r)
	}
	if b, _ := os.ReadFile(k.iul); string(b) != string(baseBefore) {
		t.Errorf("the sensitivity's saves changed the base")
	}
}

// missingCollateral reads the block as the engine's check does, over the
// chain a file extends.
func TestMissingCollateralText(t *testing.T) {
	if completeLoans("x.yaml", "ul", nil) || completeLoans("x.yaml", "ul", []byte("basis_name: x\n")) || completeLoans("x.yaml", "ul", []byte("policy_loans:\n  charged_rate: 0.06\n")) {
		t.Error("no file, no loans or loans with no rate counted as complete loans")
	}
	if !completeLoans("x.yaml", "ul", []byte(k40Loans)) || !completeLoans("x.yaml", "ul", []byte("policy_loans:\n  type: participating\n")) {
		t.Error("loans that run not counted as complete")
	}
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	writeFile(t, base, k40Loans)
	child := filepath.Join(dir, "child.yaml")
	for _, c := range []struct {
		name, product, text string
		path                string
		want                bool
	}{
		{"rate given", "ul", k40Loans, base, false},
		{"table given", "ul", "policy_loans:\n  credited_rate_on_collateral: {from_table: rates.csv}\n", base, false},
		{"rules given", "ul", "policy_loans:\n  credited_rate_on_collateral:\n    - {sex: F, value: 0.04}\n    - {value: 0.03}\n", base, false},
		{"zero given", "ul", "policy_loans:\n  credited_rate_on_collateral: 0\n", base, false},
		{"left out", "ul", "policy_loans:\n  charged_rate: 0.06\n", base, true},
		{"null", "iul", "policy_loans:\n  credited_rate_on_collateral: ~\n", base, true},
		{"by policy year", "ul", "policy_loans:\n  credited_rate_on_collateral_by_policy_year: [0.03, 0.03]\n", base, false},
		{"participating", "ul", "policy_loans:\n  type: participating\n", base, false},
		{"no loans", "ul", "basis_name: x\n", base, false},
		{"whole life", "whole_life", "policy_loans:\n  charged_rate: 0.06\n", base, false},
		{"inherited", "iul", "extends: base.yaml\npolicy_loans:\n  charged_rate: 0.065\n", child, false},
		{"inherited, switched off", "iul", "extends: base.yaml\npolicy_loans:\n  credited_rate_on_collateral: ~\n", child, true},
		{"loans switched off over a base", "iul", "extends: base.yaml\npolicy_loans: ~\n", child, false},
		{"base does not load", "iul", "extends: nowhere.yaml\npolicy_loans: {}\n", child, false},
	} {
		if got := missingCollateral(c.path, c.product, []byte(c.text)); got != c.want {
			t.Errorf("%s: missing %v, want %v", c.name, got, c.want)
		}
	}
}

// A field the page offers no Default for is one the engine has no default
// for wherever the page draws it: every product taking it has an account
// value (projection.CheckLoanCollateral), and its declared blank is no
// number the page could say it runs as.
func TestNoDefaultFields(t *testing.T) {
	n := 0
	for _, f := range assumptionFields {
		if !f.NoDefault {
			continue
		}
		n++
		if len(f.Products) == 0 {
			t.Errorf("%s: no Default on every product", f.Key)
		}
		for _, p := range f.Products {
			if !projection.ProductTakesAccountValue(p) {
				t.Errorf("%s: %s has no account value, where a blank needs no rate", f.Key, p)
			}
		}
		if f.BlankDefault == nil {
			t.Errorf("%s: no blank declared", f.Key)
		} else if _, num := f.BlankDefault.Number(); num {
			t.Errorf("%s: declares blank runs as %s", f.Key, f.BlankDefault.Value)
		}
	}
	if n == 0 {
		t.Error("no field offers no Default")
	}
}

// The text check before writing (missingCollateral) reads the collateral
// rate as the save's check of the written file does (saveCheck, through
// projection.CheckLoanCollateral), on every form the rate takes, product
// and sensitivity: so a save the text check lets through never stops on
// the rate after writing, and save (docapi.go) needs no put-back for it.
func TestCollateralTextMatchesEngine(t *testing.T) {
	k := newK40(t)
	writeFile(t, filepath.Join(k.td, "coll.csv"), "sex,value\nM,0.031\n")
	ul := strings.Replace(string(k.ulBefore), k40Loans, "", 1)
	sensHead := "format_version: 2\n\nextends: ../liability_assumptions_iul.yaml\nbasis_name: \"iul loans\"\n"
	checked := 0
	for _, c := range []struct {
		name, path, product, text string
		missing                   bool
	}{
		{"a rate", k.ul, "ul", ul + k40Loans, false},
		{"zero", k.ul, "ul", ul + "policy_loans:\n  charged_rate: 0.061\n  credited_rate_on_collateral: 0\n", false},
		{"rules", k.ul, "ul", ul + "policy_loans:\n  charged_rate: 0.061\n  credited_rate_on_collateral:\n    - {sex: F, value: 0.04}\n    - {value: 0.03}\n", false},
		{"a table", k.ul, "ul", ul + "policy_loans:\n  charged_rate: 0.061\n  credited_rate_on_collateral: {from_table: coll.csv}\n", false},
		{"by policy year", k.ul, "ul", ul + "policy_loans:\n  charged_rate: 0.061\n  credited_rate_on_collateral_by_policy_year: [0.03, 0.03]\n", false},
		{"left out", k.ul, "ul", ul + "policy_loans:\n  charged_rate: 0.061\n", true},
		{"null", k.ul, "ul", ul + "policy_loans:\n  charged_rate: 0.061\n  credited_rate_on_collateral: ~\n", true},
		{"empty by policy year", k.ul, "ul", ul + "policy_loans:\n  charged_rate: 0.061\n  credited_rate_on_collateral_by_policy_year: []\n", true},
		{"participating", k.ul, "ul", ul + "policy_loans:\n  type: participating\n  charged_rate: 0.061\n", false},
		{"no loans", k.ul, "ul", ul, false},
		{"sensitivity inherits", k.sens, "iul", sensHead + "policy_loans:\n  charged_rate: 0.065\n", false},
		{"sensitivity scales", k.sens, "iul", sensHead + "policy_loans:\n  credited_rate_on_collateral: {times: 1.1}\n", false},
		{"sensitivity own table", k.sens, "iul", sensHead + "policy_loans:\n  credited_rate_on_collateral: {from_table: ../coll.csv}\n", false},
		{"sensitivity blanks it", k.sens, "iul", sensHead + "policy_loans:\n  credited_rate_on_collateral: ~\n", true},
		{"sensitivity loans off", k.sens, "iul", sensHead + "policy_loans: ~\n", false},
		{"sensitivity participating", k.sens, "iul", sensHead + "policy_loans:\n  type: participating\n  credited_rate_on_collateral: ~\n", false},
	} {
		writeFile(t, c.path, c.text)
		err := k.s.saveCheck(docReq{Kind: docLiability, Path: c.path, Product: c.product})
		if engine := isMissingCollateral(err); engine != c.missing {
			t.Errorf("%s: the engine's check says missing %v (%v), want %v", c.name, engine, err, c.missing)
		}
		if text := missingCollateral(c.path, c.product, []byte(c.text)); text != c.missing {
			t.Errorf("%s: the text check says missing %v, the engine %v", c.name, text, c.missing)
		}
		checked++
	}
	if checked < 16 {
		t.Errorf("only %d forms checked", checked)
	}
}
