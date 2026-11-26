//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// TB4 §2: amber end to end. On a copy of a starter, a table missing one
// key value's row makes its field amber, the tooltip's count is the run
// log's, the run completes, and the records with no row give the results
// of a run with the key left out (TB D10, D12).

// tb4Run runs the starter's run file outside the GUI into a folder of
// its own, returning the folder.
func tb4Run(t *testing.T, model, name string) string {
	t.Helper()
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out, o.Version = filepath.Join(t.TempDir(), name), "e2e"
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return o.Out
}

// tb4Rows are a CSV's records whose column col holds one of want, by the
// value of the column key (with the header first).
func tb4Rows(t *testing.T, path string, col, key int, want ...string) (map[string][][]string, []string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][][]string{}
	for _, r := range recs[1:] {
		if slices.Contains(want, r[col]) {
			out[r[key]] = append(out[r[key]], r)
		}
	}
	return out, recs[0]
}

// tb4Amber waits for the field sel to turn amber and returns its words.
func (e *env) tb4Amber(sel string) string {
	e.t.Helper()
	field := `document.querySelector('` + sel + `')`
	e.wait(field + `?.classList.contains("warn") && !!` + field + `.querySelector(".kwarn")`)
	var words string
	e.js(field+`.querySelector("[data-warn-words]").textContent`, &words)
	return words
}

// tb4RunLog runs the model on the projection page and returns the run
// panel's log once the run is done.
func (e *env) tb4RunLog() string {
	e.t.Helper()
	e.open("/projection")
	e.pressRun()
	e.js(`(() => { if (!document.getElementById("runpanel-log")) document.getElementById("runpanel-toggle").click(); return true; })()`, nil)
	e.wait(`(document.getElementById("runpanel-log")?.textContent || "").includes("no row")`)
	var log string
	e.js(`document.getElementById("runpanel-log").textContent`, &log)
	return log
}

func TestTB4AmberEndToEnd(t *testing.T) {
	t.Run("lapse table missing a plan", func(t *testing.T) {
		e, model := newStarterEnv(t, "preneed")
		// The starter's lapse rates by plan as a table, MP10's rows left
		// out (in the starter MP10 is the rules' last row, every other plan).
		var b strings.Builder
		b.WriteString("plan_code,policy_year,rate\n")
		for _, p := range []struct {
			plan  string
			rates []string
		}{{"SP", []string{"0.010", "0.010", "0.008", "0.006", "0.005"}}, {"MP3", []string{"0.060", "0.040", "0.030", "0.015", "0.010"}}, {"MP5", []string{"0.080", "0.050", "0.040", "0.030", "0.020", "0.010"}}} {
			for i, r := range p.rates {
				b.WriteString(p.plan + "," + strconv.Itoa(i+1) + "," + r + "\n")
			}
		}
		os.WriteFile(filepath.Join(model, "lapse_by_plan.csv"), []byte(b.String()), 0o644)
		af := filepath.Join(model, "liability_assumptions.yaml")
		raw, _ := os.ReadFile(af)
		s := string(raw)
		at, end := strings.Index(s, "  rates_by_policy_year:\n"), strings.Index(s, "  # An irrevocably")
		if at < 0 || end < at {
			t.Fatal("test setup: the starter's lapse rates moved")
		}
		withTable := s[:at] + "  rates_by_policy_year: {from_table: lapse_by_plan.csv}\n" + s[end:]
		os.WriteFile(af, []byte(withTable), 0o644)

		inforce, _ := os.ReadFile(filepath.Join(model, "sunset_preneed.txt"))
		mp10, all := 0, 0
		for _, line := range strings.Split(string(inforce), "\n") {
			c := strings.Split(line, "|")
			if len(c) > 17 && c[0] != "POLICY_NO" {
				all++
				if c[1] == "MP10" {
					mp10++
				}
			}
		}
		e.open("/product/preneed/lapse")
		sel := `[data-varied="lapse.rates_by_policy_year"] .num[data-source=table]`
		words := e.tb4Amber(sel)
		want := strconv.Itoa(mp10) + " of " + commas(all) + " policies find no row in lapse_by_plan.csv: plan code MP10."
		if !strings.HasPrefix(words, want) {
			t.Errorf("the lapse field's tooltip %q, want it to start %q", words, want)
		}
		e.mouseTo(`document.querySelector('` + sel + `')`)
		e.wait(`!!document.querySelector(".ktip[data-warn-tip]")`)
		e.screenshot("tb4_amber_lapse")
		// The run completes; its log counts the same records.
		log := e.tb4RunLog()
		m := regexp.MustCompile(`lapse_by_plan\.csv: (\d+) records? ha(?:s|ve) no row \(plan code MP10\)|lapse_by_plan\.csv: (\d+) records? ha(?:s|ve) no row \(plan_code MP10\)`).FindStringSubmatch(log)
		if m == nil {
			t.Fatalf("the run log has no line for lapse_by_plan.csv:\n%s", log)
		}
		if n := m[1] + m[2]; n != strconv.Itoa(mp10) {
			t.Errorf("the run log counts %s records, the tooltip %d", n, mp10)
		}
		// MP10's results are those of a run with the lapse rates left out.
		a := tb4Run(t, model, "table")
		os.WriteFile(af, []byte(s[:at]+s[end:]), 0o644)
		bOut := tb4Run(t, model, "absent")
		os.WriteFile(af, []byte(withTable), 0o644)
		ra, h := tb4Rows(t, filepath.Join(a, "preneed", "policy_summary.csv"), 1, 0, "MP10", "MP3")
		rb, _ := tb4Rows(t, filepath.Join(bOut, "preneed", "policy_summary.csv"), 1, 0, "MP10", "MP3")
		same, other := 0, 0
		for id, r := range ra {
			if r[0][1] == "MP10" {
				if !slices.Equal(r[0], rb[id][0]) {
					t.Errorf("%s (MP10): %v\nwith the lapse rates left out: %v\n(%v)", id, r[0], rb[id][0], h)
				}
				same++
			} else if !slices.Equal(r[0], rb[id][0]) {
				other++
			}
		}
		if same != mp10 || other == 0 {
			t.Errorf("%d MP10 records compared (want %d); %d MP3 records differ (want some)", same, mp10, other)
		}
		e.noErrors("amber, lapse")
	})

	t.Run("CML default rate missing a rating", func(t *testing.T) {
		e, model := newStarterEnv(t, "assets_coverage")
		// One loan rated CM1, which the table has, and one CM2, which it
		// lacks (the starter's rules' CM2 row left out).
		hf := filepath.Join(model, "assets", "mortgages.csv")
		raw, _ := os.ReadFile(hf)
		loans := regexp.MustCompile(`(?m)^(LOAN_FLOAT,.*),CM2,`).ReplaceAllString(string(raw), "$1,CM1,")
		if loans == string(raw) {
			t.Fatal("test setup: no LOAN_FLOAT rated CM2")
		}
		os.WriteFile(hf, []byte(loans), 0o644)
		os.WriteFile(filepath.Join(model, "assets", "cml_default.csv"), []byte("rating,value\nCM1,0.0010\n"), 0o644)
		cf := filepath.Join(model, "assets", "mortgage_assumptions.yaml")
		raw, _ = os.ReadFile(cf)
		s := string(raw)
		at, end := strings.Index(s, "defaults:\n  rate:"), strings.Index(s, "# Prepayment")
		if at < 0 || end < at {
			t.Fatal("test setup: the starter's CML default rates moved")
		}
		withTable := s[:at] + "defaults:\n  rate: {from_table: cml_default.csv}\n\n" + s[end:]
		os.WriteFile(cf, []byte(withTable), 0o644)

		e.open("/asset/Commercial%20mortgage%20loans/credit")
		sel := `[id="field-defaults.rate"] .num[data-source=table]`
		words := e.tb4Amber(sel)
		if want := "1 of 2 holdings finds no row in cml_default.csv: rating CM2. They run at this input's default, no defaults."; !strings.HasPrefix(words, want) {
			t.Errorf("the default rate's tooltip %q, want it to start %q", words, want)
		}
		e.mouseTo(`document.querySelector('` + sel + `')`)
		e.wait(`!!document.querySelector(".ktip[data-warn-tip]")`)
		e.screenshot("tb4_amber_cml")
		// The table's Used by names the class's input by its label.
		var used []string
		e.js(`(async () => { const { api } = await import("./api.js"); const g = await api.tableGrid(`+jsString(filepath.Join(model, "assets", "cml_default.csv"))+`, "defaults.rate", "Commercial mortgage loans"); return (g.used_by || []).map((u) => u.label + " · " + (u.class || u.cls || u.line || "")); })()`, &used)
		if !slices.Contains(used, "Default rate · Commercial mortgage loans") {
			t.Errorf("the table's Used by %q, want the class's Default rate", used)
		}
		log := e.tb4RunLog()
		m := regexp.MustCompile(`cml_default\.csv: (\d+) holdings? ha(?:s|ve) no row \(rating CM2\)`).FindStringSubmatch(log)
		if m == nil {
			t.Fatalf("the run log has no line for cml_default.csv:\n%s", log)
		}
		if m[1] != "1" {
			t.Errorf("the run log counts %s holdings, the tooltip 1", m[1])
		}
		// LOAN_OFFICE's results are those of a run with the class's default
		// rate left out; LOAN_FLOAT's (CM1, found) are not.
		a := tb4Run(t, model, "table")
		os.WriteFile(cf, []byte(s[:at]+s[end:]), 0o644)
		bOut := tb4Run(t, model, "absent")
		os.WriteFile(cf, []byte(withTable), 0o644)
		ra, _ := tb4Rows(t, filepath.Join(a, "asset_holdings_eoy.csv"), 2, 2, "LOAN_OFFICE", "LOAN_FLOAT")
		rb, _ := tb4Rows(t, filepath.Join(bOut, "asset_holdings_eoy.csv"), 2, 2, "LOAN_OFFICE", "LOAN_FLOAT")
		eq := func(x, y [][]string) bool {
			return slices.EqualFunc(x, y, func(p, q []string) bool { return slices.Equal(p, q) })
		}
		if len(ra["LOAN_OFFICE"]) == 0 || !eq(ra["LOAN_OFFICE"], rb["LOAN_OFFICE"]) {
			t.Errorf("LOAN_OFFICE (CM2, no row): %d rows, not those with the default rate left out", len(ra["LOAN_OFFICE"]))
		}
		if eq(ra["LOAN_FLOAT"], rb["LOAN_FLOAT"]) {
			t.Error("LOAN_FLOAT (CM1, found) gives the results of the default rate left out")
		}
		e.noErrors("amber, CML")
	})
}

// commas writes n with thousands separators, as the tooltip does.
func commas(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
