//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIFRS17RecognitionCountK72: Results › This run on an IFRS 17 close
// over three scenario paths, with one contract recognized on a line that
// reads the scenarios (an FDA, F01) and 20 on lines that read none, counts
// on the scenarios only F01 (K72). The line is the same after the close is
// signed, re-opened and the page loaded again.
func TestIFRS17RecognitionCountK72(t *testing.T) {
	const want = "IFRS 17: 21 contracts recognized at this close were projected once more to test whether they are onerous: 1 on each of the close's 3 scenarios, and 20 once, as their lines read no scenarios."
	const old = "21 contracts recognized at this close were projected once more on each of the close's 3 scenarios"
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), func(td string) {
		dir := filepath.Join(td, "reporting", "ifrs17")
		edit := func(path, from, to string) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			next := strings.Replace(string(raw), from, to, 1)
			if next == string(raw) && from != "" {
				t.Fatalf("%s no longer holds %q", path, from)
			}
			if from == "" {
				next = string(raw) + to
			}
			if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		put := func(path, body string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		// The FDA line (as the reporting tests' ifrs17AddFDA).
		edit(filepath.Join(dir, "projection.yaml"), "", "  - name: fda\n    product: fda\n    inforce: inforce/fda.csv\n    inforce_layout: ../../inforce/actuarigo_fda.yaml\n    assumptions: ../../fda_three_scenarios.yaml\n")
		put(filepath.Join(dir, "inforce", "fda.csv"), "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort\n"+
			"F01,SPDA7,F,60,2026-01-15,1,single,1,100000.00,100000.00,,ifrs\n")
		edit(filepath.Join(dir, "blocks.yaml"), "lines: [term, wl, spia]", "lines: [term, wl, spia, fda]")
		// Three stochastic paths (as writeThree).
		layout, err := os.ReadFile(filepath.Join(td, "interest_scenarios.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		desc := strings.Replace(string(layout), "path: interest_scenarios.csv", "path: three.csv", 1)
		if !strings.Contains(desc, "path: three.csv") {
			t.Fatal("the scenario file's description names its data another way")
		}
		put(filepath.Join(dir, "market", "scenarios", "three.yaml"), desc)
		put(filepath.Join(dir, "market", "scenarios", "three.csv"), "scenario,time,3m,5y,10y\n1,0,0.03,0.03,0.03\n2,0,0.04,0.045,0.05\n3,0,0.05,0.055,0.06\n")
		edit(filepath.Join(dir, "market", "2026-01-31.yaml"), "", "shock_sets:\n  ifrs17_stochastic: {file: scenarios/three.yaml}\n")
	})
	thisRun := func() string {
		var s string
		e.js(`document.getElementById("results-this-run")?.textContent || ""`, &s)
		return s
	}
	post := func(path, body string) {
		var out string
		e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
			const r = await fetch(`+jsString(path)+`, {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: `+jsString(body)+`});
			return r.ok ? "" : await r.text(); })()`, &out)
		if out != "" {
			t.Fatalf("%s: %s", path, out)
		}
	}
	check := func(when string) {
		t.Helper()
		s := thisRun()
		if !strings.Contains(s, want) {
			t.Errorf("%s: This run has no %q: %q", when, want, s)
		}
		if strings.Contains(s, old) {
			t.Errorf("%s: This run still counts every contract on the scenarios: %q", when, s)
		}
	}
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.ifrs17Run()
	e.wait(`!!document.getElementById("results-this-run")`)
	check("run")
	e.js(`(document.getElementById("results-this-run").scrollIntoView(), true)`, nil)
	e.screenshot("k72_this_run")

	post("/api/reporting/periods/2026-01-31/sign?valuation=ifrs17", `{"by": "Z. Tester"}`)
	post("/api/reporting/periods/2026-01-31/reopen?valuation=ifrs17", `{"reason": "K72 check"}`)
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/ifrs17/results")
	e.wait(`!!document.getElementById("results-this-run") && !document.getElementById("results-reopen")`)
	check("re-opened")
	e.js(`(document.getElementById("results-this-run").scrollIntoView(), true)`, nil)
	e.screenshot("k72_reopened")
	e.noErrors("This run")
}
