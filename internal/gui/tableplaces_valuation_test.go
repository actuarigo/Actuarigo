package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A curve table a close's curves file names is used by the valuation as
// its pages name it, at that close by its date, on the curve row that
// reads it in the row's words (walk 17): never the valuation's name as
// the model's list writes it, the curves file's name or "Curves". A curve
// no row reads keeps the curves file's place.
func TestCurveTableUsedByClose(t *testing.T) {
	s, dir := ifrs17Server(t, func(dir string) {
		replaceInFile(t, filepath.Join(dir, "projection.yaml"), "{name: ifrs17, file: valuations/ifrs17.yaml}", "{name: IFRS_17, file: valuations/ifrs17.yaml}")
		for _, d := range []string{"2026-01-31", "2026-04-30"} {
			market := filepath.Join(dir, "market", d+".yaml")
			raw, err := os.ReadFile(market)
			if err != nil {
				t.Fatal(err)
			}
			text := "format_version: 1\nvaluation_date: " + d + "\ncurves:\n  - {name: ifrs_rf, file: current_discount.csv}\n  - {name: other, file: other.csv}\n"
			if len(raw) == 0 {
				t.Fatal("no curves file")
			}
			if err := os.WriteFile(market, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range []string{"current_discount.csv", "other.csv"} {
			if err := os.WriteFile(filepath.Join(dir, "market", f), []byte("tenor,rate\n1y,0.03\n10y,0.04\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	})
	words := func(f string) []string {
		var out []string
		for _, u := range s.tableUsersOf(filepath.Join(dir, "market", f)) {
			out = append(out, u.Words)
			if !strings.HasPrefix(u.Href, "#/valuation/IFRS_17/scenarios") {
				t.Errorf("%s: %q leads to %q", f, u.Words, u.Href)
			}
		}
		return out
	}
	if got, want := words("current_discount.csv"), []string{"IFRS 17 › the 2026-01-31 close › Current discount curve", "IFRS 17 › the 2026-04-30 close › Current discount curve"}; !slices.Equal(got, want) {
		t.Errorf("the current discount curve's Used by %q, want %q", got, want)
	}
	// The row that reads the curve, landed on (valuationHomeHref).
	if us := s.tableUsersOf(filepath.Join(dir, "market", "current_discount.csv")); len(us) == 0 || us[0].Href != "#/valuation/IFRS_17/scenarios?field=setting%3Acurrent_curve" {
		t.Errorf("the current discount curve's place %+v", us)
	}
	if got, want := words("other.csv"), []string{"IFRS 17 › the 2026-01-31 close › Curves", "IFRS 17 › the 2026-04-30 close › Curves"}; !slices.Equal(got, want) {
		t.Errorf("a curve no row reads: %q, want %q", got, want)
	}
}

// Every valuation place on the starter is said in the pages' words
// (walk 17's review): the valuation as its pages name it, a prudent
// estimate's liability file by its row and line, a table the valuation's
// file names by its row, an asset rules table by its row where the page
// has one; never a file's name or a key.
func TestValuationUsedByInPageWords(t *testing.T) {
	s, model := packagedStarter(t)
	vbt := s.tableUsersOf(filepath.Join(model, "tables", "USA_Mortality", "2015_vbt_anb.csv"))
	if !slices.ContainsFunc(vbt, func(u tableUse) bool {
		return u.Words == "US statutory › Prudent-estimate assumptions › us_term › Mortality table" && u.Href == "#/valuation/us_stat/liabilities?field=block%3Aus_stat.vm20.prudent_estimate"
	}) {
		t.Errorf("the 2015 VBT's places %+v", vbt)
	}
	for rel, want := range map[string]string{
		"config/us/npr_reference_rates.csv": "US statutory › Moody's monthly average yields",
		"config/us/naic/default_costs.csv":  "US statutory › Baseline default costs, NAIC Table A",
		"config/assets/spreads.csv":         "Bermuda EBS › Current spreads",
	} {
		if us := s.tableUsersOf(filepath.Join(model, filepath.FromSlash(rel))); !slices.ContainsFunc(us, func(u tableUse) bool { return u.Words == want }) {
			t.Errorf("%s: no place %q in %+v", rel, want, us)
		}
	}
	// Each place ends in a row's label on the valuation's pages (a prudent
	// estimate's line file: the liability field's, after the row's), and a
	// table the user sees on one row is one place.
	rows := map[string]bool{}
	for _, h := range valuationHomes {
		rows[h.Label] = true
	}
	for _, rel := range []string{"config/us/naic/current_spreads.csv", "config/us/naic/long_term_spreads.csv"} {
		if us := s.tableUsersOf(filepath.Join(model, filepath.FromSlash(rel))); len(us) != 1 {
			t.Errorf("%s: one row, %d places %+v", rel, len(us), us)
		}
	}
	for _, u := range s.tableUses(func(string) bool { return true }) {
		if !strings.HasPrefix(u.Href, "#/valuation/") {
			continue
		}
		parts := strings.Split(u.Words, " › ")
		if !rows[parts[len(parts)-1]] && !strings.Contains(u.Words, "› Prudent-estimate assumptions ›") {
			t.Errorf("a valuation place not ending in a row's label: %q", u.Words)
		}
		if strings.Contains(u.Words, ".yaml") || strings.Contains(u.Words, ".csv") || strings.Contains(u.Words, "_") || strings.HasPrefix(u.Words, "us_stat") || strings.HasPrefix(u.Words, "bermuda_ebs") {
			if !strings.Contains(u.Words, "› us_term ›") { // a line is named as the pages name it
				t.Errorf("a valuation place not in the pages' words: %q", u.Words)
			}
		}
	}
}

// A close's actuals file is a place of that close, by its date, on the
// Actuals row.
func TestActualsUsedByClose(t *testing.T) {
	s, dir := ifrsTwoServer(t)
	us := s.tableUsersOf(filepath.Join(dir, "actuals", "2026-06-30.csv"))
	if len(us) != 1 || us[0].Words != "dec_ifrs17 › the 2026-06-30 close › Actuals file" || us[0].Href != "#/valuation/dec_ifrs17/actuals?field=close%3Aactuals" {
		t.Errorf("the actuals file's places %+v", us)
	}
}

// A new curve's table opens for the basis whose row reads it (walk 17):
// IFRS 17's current discount curve, EBS's risk-free curve.
func TestNewCurveTableFor(t *testing.T) {
	for key, want := range map[string]string{"current_curve": "IFRS 17", "sba_curve": "Bermuda EBS", "mortality.table": ""} {
		if in := inputOf(key, false, ""); in.NewFor != want {
			t.Errorf("%s: a new table for %q, want %q", key, in.NewFor, want)
		}
	}
	if in := inputOf("current_curve", false, ""); in.Shape != tableCurve || in.Default != curveIndex {
		t.Errorf("the current discount curve's input: %+v", in)
	}
}
