//go:build e2e

package e2e

// ACT-163 (K40): Collateral earns on standard loans has no default, so the
// page offers no Default for it, and a save that would leave it blank is
// refused at the field before anything is written, the draft kept for a
// retry. A rate typed on the page (zero included) runs exactly as the same
// rate written directly; Base in a named sensitivity runs as the base.

import (
	"bytes"
	"context"
	"encoding/csv"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

const act163Coll = "[id='field-policy_loans.credited_rate_on_collateral']"

const act163Loans = "policy_loans:\n  loan_basis: account_value\n  charged_rate: 0.061\n  credited_rate_on_collateral: 0.034\n"

// act163Balances adds a loan_balance column to a line's in-force file and
// its layout: bal on every record whose has column is set.
func act163Balances(t *testing.T, td, csvName, layout, has, bal string) {
	t.Helper()
	mp := filepath.Join(td, csvName)
	raw, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	col := slices.Index(strings.Split(lines[0], ","), has)
	if col < 0 {
		t.Fatalf("%s has no %s column", csvName, has)
	}
	lines[0] += ",loan_balance"
	n := 0
	for i := 1; i < len(lines); i++ {
		v := "0"
		if c := strings.Split(lines[i], ","); c[col] != "" && c[col] != "0" {
			v, n = bal, n+1
		}
		lines[i] += "," + v
	}
	if n == 0 {
		t.Fatalf("%s: no record has a loan", csvName)
	}
	act163Write(t, mp, strings.Join(lines, "\n")+"\n")
	lp := filepath.Join(td, "inforce", layout)
	l, _ := os.ReadFile(lp)
	act163Write(t, lp, string(l)+"  loan_balance: {column: loan_balance}\n")
}

func act163Write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func act163Append(t *testing.T, p, s string) {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	act163Write(t, p, string(raw)+s)
}

// act163Fixture: universal life and indexed universal life with loans at
// the valuation date and standard loans (6.1% charged, 3.4% on the
// collateral); a named sensitivity iul_loans over the IUL file changes the
// charged rate only, so the collateral's rate is inherited.
func act163Fixture(t *testing.T, td string) {
	t.Helper()
	act163Balances(t, td, "modelpoints_ul.csv", "actuarigo_ul.yaml", "account_value", "1000")
	act163Balances(t, td, "modelpoints_iul.csv", "actuarigo_iul.yaml", "strategy_values", "500")
	act163Append(t, filepath.Join(td, "liability_assumptions_ul.yaml"), act163Loans)
	act163Append(t, filepath.Join(td, "liability_assumptions_iul.yaml"), act163Loans)
	act163Write(t, filepath.Join(td, "sens", "iul_loans.yaml"), "format_version: 2\n\nextends: ../liability_assumptions_iul.yaml\nbasis_name: \"iul loans\"\npolicy_loans:\n  charged_rate: 0.065\n")
	act163Append(t, filepath.Join(td, "sensitivities.yaml"), "  - name: iul_loans\n    lines:\n      iul: sens/iul_loans.yaml\n")
}

// act163Run runs one line of the model as the command line does (no cash
// values, the model's statements), with the named sensitivity when sens is
// set; it answers the line's results, file by file (the run's record of
// its inputs left out: it names the files and their hashes).
func (e *env) act163Run(line string, sens bool) map[string][]byte {
	e.t.Helper()
	out := e.t.TempDir()
	o := runner.Options{Projection: filepath.Join(e.td, "e2e_projection.yaml"), Lines: line, Nonforfeiture: "none", Financials: filepath.Join(e.td, "financials.yaml"), Out: out, Detail: "all", Workers: 2, Batch: 100}
	dir := filepath.Join(out, line)
	if sens {
		p := filepath.Join(e.td, "act163_sens.yaml")
		act163Write(e.t, p, "format_version: 2\n\nsensitivities:\n  - name: iul_loans\n    lines:\n      iul: sens/iul_loans.yaml\n")
		defer os.Remove(p)
		o.Sensitivities = p
		dir = filepath.Join(out, "sensitivities", "iul_loans", line)
	}
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("the run of %s (sensitivity %v) failed: %v", line, sens, err)
	}
	files := map[string][]byte{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".csv") || strings.HasPrefix(d.Name(), "run_") {
			return err
		}
		raw, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		files[rel] = raw
		return nil
	})
	if files["aggregate_cashflows.csv"] == nil {
		e.t.Fatalf("no aggregate_cashflows.csv in %s", dir)
	}
	return files
}

// act163Same reports the first result file that differs between a run of
// the page's files and a run of the direct configuration.
func act163Same(t *testing.T, what string, got, want map[string][]byte) {
	t.Helper()
	for name, w := range want {
		if g, ok := got[name]; !ok || !bytes.Equal(g, w) {
			t.Errorf("%s: %s differs from the direct configuration's", what, name)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%s: %d result files, the direct configuration %d", what, len(got), len(want))
	}
}

// act163Sum is a column's total over a result's files that have it (the
// monthly detail of every policy, for the collateral's columns).
func act163Sum(t *testing.T, files map[string][]byte, col string) float64 {
	t.Helper()
	sum, found := 0.0, false
	for _, raw := range files {
		rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
		if err != nil || len(rows) < 2 {
			continue
		}
		j := slices.Index(rows[0], col)
		if j < 0 {
			continue
		}
		found = true
		for _, r := range rows[1:] {
			x, _ := strconv.ParseFloat(r[j], 64)
			sum += x
		}
	}
	if !found {
		t.Fatalf("no result file has a %s column", col)
	}
	return sum
}

// act163Field is the collateral field's state on the page.
type act163Field struct {
	Source, Value, Note, Placeholder string
	Dirty                            bool
}

func (e *env) act163Field() act163Field {
	e.t.Helper()
	var f act163Field
	e.js(`(() => { const box = document.querySelector("`+act163Coll+`"); const n = box && box.querySelector(".num[data-source]"); const i = n && n.querySelector("input");
		const note = box ? [...box.querySelectorAll(".errtext[data-refused]")].map((x) => x.textContent).join(" | ") : "";
		return { Source: n ? n.dataset.source : "", Value: i ? i.value : "", Placeholder: i ? i.placeholder : "", Note: note,
			Dirty: !document.getElementById("unsaved").classList.contains("hidden") }; })()`, &f)
	return f
}

// act163NoDefault checks the field's menu offers no Default, but a rate.
func (e *env) act163NoDefault(where string) {
	e.t.Helper()
	got := e.sourcesAt(act163Coll)
	if slices.Contains(got, "Default") || !slices.Contains(got, "Value") {
		e.t.Errorf("%s: Collateral earns offers %q: want no Default, a Value", where, got)
	}
}

// Ordinary universal life: no Default offered; a blank refused at the
// field with the file kept byte for byte and the draft kept; a retry with
// the rate saves the original file; after a reload a zero and a new rate
// save, and each runs exactly as the same rate written directly.
func TestACT163CollateralUL(t *testing.T) {
	e := newEnv(t)
	act163Fixture(t, e.td)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	orig := e.readFile("liability_assumptions_ul.yaml")
	direct034 := e.act163Run("ul", false)

	e.open("/product/ul/loans")
	e.wait(`!!document.querySelector("` + act163Coll + ` .num input")`)
	if f := e.act163Field(); f.Source != "value" || f.Value != "0.034" {
		t.Fatalf("the field opens as %+v, want Value 0.034", f)
	}
	e.act163NoDefault("ul")

	// Blank: refused at the field, nothing written, the draft kept. A
	// cleared box is a rule with no value, which the blank-rule check
	// (blankrules.go, ACT-112) refuses first; the key left out (the former
	// Default) is this change's refusal, "there is no default".
	e.typeIn(act163Coll+" .num input", "")
	e.save()
	e.wait(`!!document.querySelector("` + act163Coll + ` [data-refused]")`)
	f := e.act163Field()
	said := strings.Contains(f.Note, "no default") || strings.Contains(f.Note, "has no value")
	if !strings.HasPrefix(f.Note, "Collateral earns") || !said || !strings.Contains(f.Note, "Not saved") || !f.Dirty {
		t.Errorf("the refusal: %+v, want a note at the field and the draft kept unsaved", f)
	}
	var shown struct{ Toast, Bad string }
	e.js(`({ Toast: [...document.querySelectorAll(".toast")].map((x) => x.textContent).join(" | "), Bad: [...document.querySelectorAll(".banner.bad")].map((x) => x.textContent).join(" | ") })`, &shown)
	if strings.Contains(shown.Toast, "Saved") || shown.Bad != "" {
		t.Errorf("the refused save said %+v", shown)
	}
	if got := e.readFile("liability_assumptions_ul.yaml"); got != orig {
		t.Fatalf("the refused save changed the file:\n%s", got)
	}

	// Retry: the rate typed back saves the file as it was.
	e.typeIn(act163Coll+" .num input", "0.034")
	e.save()
	if e.toastText() == "" || e.readFile("liability_assumptions_ul.yaml") != orig {
		t.Fatalf("the retry: toast %q, file:\n%s", e.toastText(), e.readFile("liability_assumptions_ul.yaml"))
	}
	act163Same(t, "ul 3.4% after the retry", e.act163Run("ul", false), direct034)

	// Zero, then 5%, each saved, reloaded and run against the direct file.
	for _, c := range []struct{ typed, line string }{{"0", "credited_rate_on_collateral: 0\n"}, {"0.05", "credited_rate_on_collateral: 0.05\n"}} {
		e.reload()
		e.open("/product/ul/loans")
		e.wait(`!!document.querySelector("` + act163Coll + ` .num input")`)
		e.typeIn(act163Coll+" .num input", c.typed)
		e.save()
		if !strings.Contains(e.toastText(), "Saved") {
			t.Fatalf("%s: not saved", c.typed)
		}
		saved := e.readFile("liability_assumptions_ul.yaml")
		if saved != strings.Replace(orig, "credited_rate_on_collateral: 0.034\n", c.line, 1) {
			t.Fatalf("%s: the page wrote\n%s", c.typed, saved)
		}
		e.reload()
		e.open("/product/ul/loans")
		e.wait(`!!document.querySelector("` + act163Coll + ` .num input")`)
		if f := e.act163Field(); f.Source != "value" || f.Value != c.typed {
			t.Errorf("%s reopens as %+v", c.typed, f)
		}
		page := e.act163Run("ul", false)
		act163Write(t, p, strings.Replace(orig, "credited_rate_on_collateral: 0.034\n", c.line, 1))
		act163Same(t, "ul "+c.typed, page, e.act163Run("ul", false))
		// The collateral earns what it is given; the loan balance grows at
		// the rate charged whatever the collateral earns.
		ci, ci034 := act163Sum(t, page, "collateral_interest"), act163Sum(t, direct034, "collateral_interest")
		if ci034 <= 0 || (c.typed == "0") != (ci == 0) {
			t.Errorf("%s: collateral interest %v (3.4%%: %v)", c.typed, ci, ci034)
		}
		if lb, lb034 := act163Sum(t, page, "loan_interest_accrued"), act163Sum(t, direct034, "loan_interest_accrued"); lb <= 0 || lb034 <= 0 {
			t.Errorf("%s: no loan interest charged (%v, 3.4%%: %v)", c.typed, lb, lb034)
		}
		if c.typed == "0.05" && act163Sum(t, page, "collateral_interest") <= ci034 {
			t.Errorf("5%%: collateral interest %v not above 3.4%%'s %v", act163Sum(t, page, "collateral_interest"), ci034)
		}
	}
	e.noErrors("ul loans")
}

// A named IUL sensitivity: the field starts on Base 0.034 and offers no
// Default; a save from a stale page that blanks it (the former Default,
// key: ~) is refused with both files kept, and the page reloads on Base; a
// rate and zero save and run as their direct files; Base puts the file
// back byte for byte and runs as the base.
func TestACT163CollateralIULSens(t *testing.T) {
	e := newEnv(t)
	act163Fixture(t, e.td)
	sp := filepath.Join(e.td, "sens", "iul_loans.yaml")
	base := e.readFile("liability_assumptions_iul.yaml")
	sensOrig := e.readFile(filepath.Join("sens", "iul_loans.yaml"))
	directBase := e.act163Run("iul", true)
	const route = "/sensitivity/iul_loans/product/iul/loans"
	open := func() {
		e.open(route)
		e.wait(`!!document.querySelector("` + act163Coll + ` .num[data-source]")`)
	}
	open()
	if f := e.act163Field(); f.Source != "base" {
		t.Fatalf("the field opens as %+v, want Base", f)
	}
	var baseText string
	e.js(`document.querySelector("`+act163Coll+` [data-base]").textContent`, &baseText)
	if baseText != "0.034" {
		t.Errorf("Base says %q, want 0.034", baseText)
	}
	e.act163NoDefault("iul sensitivity")

	// A stale page's save blanking the rate on purpose: refused.
	var out struct {
		Saved, Refused bool
		Errors         []string
	}
	e.js(`(async () => {
		const h = { "X-Token": new URLSearchParams(location.search).get("t") || "" };
		const q = new URLSearchParams({ kind: "liability", path: `+jsString(sp)+`, product: "iul" });
		const d = await (await fetch("/api/doc?" + q, { headers: h })).json();
		const key = "policy_loans.credited_rate_on_collateral";
		const values = { ...d.values, [key]: null };
		const req = { kind: d.kind, path: d.path, product: "iul", values, extends: d.extends_path, overrides: [...(d.overrides || []), key], operators: d.operators || {}, blanked: [key] };
		const r = await (await fetch("/api/doc", { method: "POST", headers: { ...h, "Content-Type": "application/json" }, body: JSON.stringify(req) })).json();
		return { Saved: !!r.saved, Refused: !!r.refused, Errors: r.errors || [] };
	})()`, &out)
	if out.Saved || !out.Refused || !strings.Contains(strings.Join(out.Errors, " "), "Base") {
		t.Errorf("the stale blank: %+v, want refused, naming Base", out)
	}
	if e.readFile(filepath.Join("sens", "iul_loans.yaml")) != sensOrig || e.readFile("liability_assumptions_iul.yaml") != base {
		t.Fatal("the refused save changed a file")
	}
	e.reload()
	open()
	if f := e.act163Field(); f.Source != "base" {
		t.Errorf("after the refusal the field reopens as %+v, want Base", f)
	}

	for _, c := range []struct{ typed, line string }{{"0.05", "credited_rate_on_collateral: 0.05"}, {"0", "credited_rate_on_collateral: 0"}} {
		e.pickSource(act163Coll, "value")
		e.typeIn(act163Coll+" .num input", c.typed)
		e.save()
		if !strings.Contains(e.toastText(), "Saved") {
			t.Fatalf("%s: not saved", c.typed)
		}
		saved := e.readFile(filepath.Join("sens", "iul_loans.yaml"))
		if !strings.Contains(saved, "  charged_rate: 0.065\n") || !strings.Contains(saved, "  "+c.line+"\n") {
			t.Fatalf("%s: the sensitivity is\n%s", c.typed, saved)
		}
		if e.readFile("liability_assumptions_iul.yaml") != base {
			t.Fatalf("%s: the base changed", c.typed)
		}
		page := e.act163Run("iul", true)
		direct := strings.Replace(sensOrig, "  charged_rate: 0.065\n", "  charged_rate: 0.065\n  "+c.line+"\n", 1)
		act163Write(t, sp, direct)
		act163Same(t, "iul sensitivity "+c.typed, page, e.act163Run("iul", true))
		if ci := act163Sum(t, page, "collateral_interest"); (c.typed == "0") != (ci == 0) {
			t.Errorf("%s: collateral interest %v", c.typed, ci)
		}
		act163Write(t, sp, saved)
		e.reload()
		open()
		if f := e.act163Field(); f.Source != "value" || f.Value != c.typed {
			t.Errorf("%s reopens as %+v", c.typed, f)
		}
	}

	// Reset to Base: the sensitivity as it was, and the run as the base's.
	e.pickSource(act163Coll, "base")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Use the base")
	e.wait(`!document.querySelector("dialog")`)
	if f := e.act163Field(); f.Source != "base" {
		t.Errorf("after Base the field is %+v", f)
	}
	e.save()
	if got := e.readFile(filepath.Join("sens", "iul_loans.yaml")); got != sensOrig {
		t.Fatalf("Base did not put the sensitivity back:\n%s", got)
	}
	act163Same(t, "iul sensitivity on Base", e.act163Run("iul", true), directBase)
	if ci := act163Sum(t, directBase, "collateral_interest"); ci <= 0 {
		t.Errorf("the base's collateral earns nothing: %v", ci)
	}
	e.noErrors("iul sensitivity loans")
}
