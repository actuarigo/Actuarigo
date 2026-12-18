package period

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// closeRows are a close file's rows by column (its # lines skipped).
func closeRows(t *testing.T, path string) []map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cr := yamlx.NewCSVReader(f)
	cr.Comment = '#'
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil || len(rows) == 0 {
		t.Fatalf("%s: %v", path, err)
	}
	var out []map[string]string
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, h := range rows[0] {
			if i < len(r) {
				m[h] = r[i]
			}
		}
		out = append(out, m)
	}
	return out
}

// IF4 I (owner, 2026-12-10): with a large onerous test load the test sorts
// contracts onerous that the cohort's own risk adjustment measures with a
// margin. The cohort keeps its contracts; the cohorts file (its name and
// profitability) and the reconciliation show it Not onerous, the close
// says so once for the product naming the load, and no cohort shown
// Onerous carries no loss component.
func TestIFRS17ShownNotOnerous(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "")
	setIFRS17(t, dir, "", map[string]string{"wl": "onerous_ra_load: 0.5"})
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	shown := map[string]string{} // block/product/year → profitability, of the cohorts shown not onerous
	n := 0
	for _, r := range closeRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile)) {
		if r["held"] == "yes" {
			continue
		}
		lc, err := strconv.ParseFloat(r["loss_component"], 64)
		if err != nil {
			t.Fatalf("%s: loss component %q", r["cohort"], r["loss_component"])
		}
		switch r["profitability"] {
		case "Onerous":
			if lc == 0 {
				t.Errorf("%s shown Onerous with no loss component", r["cohort"])
			}
		case compile.IFRS17NotOnerous:
			if lc != 0 || !strings.HasSuffix(r["cohort"], " "+compile.IFRS17NotOnerous) {
				t.Errorf("%s shown not onerous: loss component %v", r["cohort"], lc)
			}
			if r["product"] == "Whole life" {
				n++
			}
			shown[r["block"]+"/"+r["product"]+"/"+r["issue_year"]] = r["profitability"]
		}
	}
	if n == 0 {
		t.Fatal("no whole life cohort sorted onerous with a margin: the load no longer makes one")
	}
	// The reconciliation's cohort rows say the same (the Results page
	// finds a cohort's rows by the cohorts file's words).
	recon := map[string]bool{}
	for _, r := range closeRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
		if r["level"] == compile.IFRS17LevelCohort && r["profitability"] == compile.IFRS17NotOnerous {
			recon[r["block"]+"/"+r["product"]+"/"+r["issue_year"]] = true
		}
	}
	if len(recon) != len(shown) {
		t.Errorf("the reconciliation shows %v not onerous, the cohorts file %v", recon, shown)
	}
	rf := ifrs17Requirements(t, p)
	want := compile.IFRS17ShownNotOnerousText("wl", n, compile.IFRS17SortLoad{Load: 0.5, Given: true}, true)
	if !slices.Contains(rf.Information, want) {
		t.Errorf("no line %q: %q", want, rf.Information)
	}
	said := 0
	for _, line := range rf.Information {
		if strings.Contains(line, "shown as not onerous") {
			said++
		}
	}
	if said != 1 {
		t.Errorf("said %d times: %q", said, rf.Information)
	}
	t.Log(want)
}

// An actuals row names a cohort sorted onerous that carries no loss
// component by either of its names: the words the close shows ("... Not
// onerous") or its sorting's ("... Onerous", as a file written against an
// earlier close may): either way the amount is the cohort's (IF4 I).
func TestIFRS17ActualsShownName(t *testing.T) {
	const unit = "general/whole_life/2026/onerous/ifrs_co"
	shown, ok := compile.IFRS17NotOnerousWords(unit)
	if !ok || !strings.HasPrefix(shown, "Whole life 2026 ") || !strings.HasSuffix(shown, " "+compile.IFRS17NotOnerous) {
		t.Fatalf("the shown name %q %v", shown, ok)
	}
	for _, label := range []string{shown, compile.IFRS17CohortWords(unit)} {
		t.Run(label, func(t *testing.T) {
			model, _, dir := ifrs17Fixture(t, "")
			setIFRS17(t, dir, "", map[string]string{"wl": "onerous_ra_load: 0.5"})
			// The second close's actuals, given before the first close is opened:
			// one row naming the cohort.
			path := filepath.Join(dir, "valuations", "ifrs17.yaml")
			text := readText(t, path)
			const at = "  2026-04-30: {market: ../market/2026-04-30.yaml}\n"
			if !strings.Contains(text, at) {
				t.Fatal("the mixed fixture's April close moved")
			}
			write(t, path, strings.Replace(text, at, "  2026-04-30: {market: ../market/2026-04-30.yaml, actuals: ../actuals/2026-04-30.csv}\n", 1))
			write(t, filepath.Join(dir, "actuals", "2026-04-30.csv"), strings.Join(compile.ActualsHeader, ",")+"\nwl,"+label+",outstanding_claims,123\n")
			f, p1, _ := ifrs17Close(t, model)
			var named string
			for _, r := range closeRows(t, filepath.Join(p1.Dir, compile.IFRS17GroupsFile)) {
				if r["profitability"] == compile.IFRS17NotOnerous && r["product"] == "Whole life" && r["issue_year"] == "2026" {
					named = r["cohort"]
				}
			}
			if named != shown {
				t.Fatalf("the first close shows %q, want %q (the load no longer sorts the cohort onerous with a margin)", named, shown)
			}
			p, res := ifrs17Second(t, f, model)
			if len(res.Failed) > 0 {
				t.Fatalf("failed %v", res.Failed)
			}
			if got := scalar(t, p.Dir, "ifrs17/csm/unit="+unit+"/outstanding_claims"); got != 123 {
				t.Errorf("%s: the cohort's outstanding claims %v, want 123", label, got)
			}
		})
	}
}
