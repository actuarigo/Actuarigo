//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

// ifrs17IndexEnv is a server on a model of one fixed indexed annuity (the
// FIA of check/independent_expenses.py) with an IFRS 17 valuation whose
// close's discount curve is one path. With onePath its projection names
// one interest and one index path, else three of each; empty leaves its
// in-force file its header only; chosen names the projection's index set
// on the valuation's Scenarios and rates too.
func ifrs17IndexEnv(t *testing.T, onePath, empty bool, chosen ...bool) *env {
	t.Helper()
	return newModelEnv(t, "e2e_run.yaml", "projection: ifrs17_index/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		m := filepath.Join(td, "ifrs17_index")
		put := func(name, body string) {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(m, name)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(m, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		read := func(name string) string {
			raw, err := os.ReadFile(filepath.Join(td, name))
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		}
		interest, index := "../interest_scenarios_3.yaml", "../index_scenarios.yaml"
		if onePath {
			interest, index = "../interest_scenarios.yaml", "one.yaml"
			put("one.yaml", strings.Replace(read("index_scenarios.yaml"), "path: index_scenarios.csv", "path: one.csv", 1))
			var rows []string
			for i, r := range strings.Split(read("index_scenarios.csv"), "\n") {
				if i == 0 || strings.HasPrefix(r, "1,") {
					rows = append(rows, r)
				}
			}
			put("one.csv", strings.Join(rows, "\n")+"\n")
		}
		inforce := "../modelpoints_ec_fia.csv"
		if empty {
			header, _, _ := strings.Cut(read("modelpoints_ec_fia.csv"), "\n")
			put("inforce.csv", header+"\n")
			inforce = "inforce.csv"
		}
		put("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\n"+
			"scenarios: {interest: "+interest+", index: "+index+", run: 1}\n"+
			"valuations: [{name: ifrs17, file: valuations/ifrs17.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n"+
			"lines_of_business:\n  - {name: ec_fia, product: fia, inforce: "+inforce+", inforce_layout: ../inforce/actuarigo_fia.yaml, assumptions: ../ec_expenses_fia.yaml}\n")
		put("entities.yaml", "format_version: 1\nentities:\n  - {name: co, year_end: 12-31}\n")
		put("blocks.yaml", "format_version: 1\nblocks:\n  - {name: blk, entity: co, fungibility: pooled, lines: [ec_fia]}\n")
		named := ""
		if len(chosen) > 0 && chosen[0] {
			named = ", index_scenarios: ../" + index // the valuations folder is one down
		}
		put("valuations/ifrs17.yaml", "format_version: 1\nbasis: ifrs17\nhorizon_years: 50\ncloses: closes\nsettings:\n  current_curve: ifrs_rf\n"+
			"at_close:\n  2026-01-31: {market: ../../reporting/ifrs17/market/2026-01-31.yaml"+named+"}\nifrs17:\n  lines:\n    ec_fia: {}\n")
	})
}

// ifrs17IndexRun runs the valuation from Results and waits for the run
// panel to end (done or failed): its text.
func (e *env) ifrs17IndexRun() string {
	e.t.Helper()
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.open("/valuation/ifrs17/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	var previous int
	e.js(`Number(document.getElementById("runpanel-bar")?.dataset.seq || "0")`, &previous)
	e.clickSel("#valuation-run")
	ended := `#runpanel [data-state="done"], #runpanel [data-state="failed"]`
	e.waitRun(`Number(document.getElementById("runpanel-bar")?.dataset.seq) > ` + strconv.Itoa(previous) + ` && !!document.querySelector(` + jsString(ended) + `)`)
	var text string
	e.js(`document.querySelector(`+jsString(ended)+`).textContent`, &text)
	return text
}

// TestIFRS17IndexPathsStopPage: an IFRS 17 close whose valuation names an
// index scenario set of three paths, on a discount curve of one, stops
// before it runs; the run panel says why in plain words (owner,
// 2026-12-13): the set, the two counts and what to change, never a
// contractual service margin's error or an engine key.
func TestIFRS17IndexPathsStopPage(t *testing.T) {
	e := ifrs17IndexEnv(t, false, false, true)
	panel := e.ifrs17IndexRun()
	want := compile.IndexPathsText("index_scenarios", 3, 1)
	if !strings.Contains(panel, want) {
		t.Fatalf("the run panel reads %q, want it to say %q", panel, want)
	}
	for _, bad := range []string{"contractual service margin", "csm", "projection.scenarios", "not computed"} {
		if strings.Contains(panel, bad) {
			t.Errorf("the run panel says %q: %q", bad, panel)
		}
	}
}

// TestIFRS17NoCohortsPage: a close that forms no cohorts (its product has
// no contract in force) ends done with what it could not calculate; the
// run's log and This run on Results say so in one plain sentence (owner,
// 2026-12-13).
func TestIFRS17NoCohortsPage(t *testing.T) {
	e := ifrs17IndexEnv(t, true, true)
	if panel := e.ifrs17IndexRun(); !strings.Contains(panel, "not calculated") {
		t.Fatalf("the run panel reads %q, want it done with what it could not calculate", panel)
	}
	// The run's log says it once.
	e.clickSel("#runpanel-toggle")
	e.wait(`!!document.getElementById("runpanel-log")`)
	var logText string
	e.js(`document.getElementById("runpanel-log").textContent`, &logText)
	if n := strings.Count(logText, compile.IFRS17NoCohortsText); n != 1 {
		t.Errorf("the run's log says the close formed no cohorts %d times, want once:\n%s", n, logText)
	}
	e.open("/valuation/ifrs17/results")
	e.wait(`!!document.getElementById("results-this-run")`)
	var s string
	e.js(`document.getElementById("results-this-run").textContent`, &s)

	if n := strings.Count(s, compile.IFRS17NoCohortsText); n != 1 {
		t.Errorf("This run says the close formed no cohorts %d times, want once: %q", n, s)
	}
	for _, bad := range []string{"contractual service margin", "csm", "is not a scalar"} {
		if strings.Contains(s, bad) {
			t.Errorf("This run says %q: %q", bad, s)
		}
	}
	e.noErrors("This run")
}
