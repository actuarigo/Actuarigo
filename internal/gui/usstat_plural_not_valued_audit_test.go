package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

// The singular control is TestUSStatResultsNotValued. Two records with the
// same reason should give one note linking Results to Covered business too.
func TestAuditUSStatPluralNotValuedLinksFromResults(t *testing.T) {
	root := t.TempDir()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"regimes", "testdata", "tables"} {
		if err := os.CopyFS(filepath.Join(root, d), os.DirFS(filepath.Join(repo, d))); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata/reporting/us_stat_two_entities")
	refusedBlock(t, dir, "ul_db_b")
	settings := filepath.Join(dir, "a", "valuation.yaml")
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(strings.Replace(string(data), "horizon_years: 60", "horizon_years: 3", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	csv := filepath.Join(dir, "inforce/r_ul_db_b.csv")
	raw, err := os.ReadFile(csv)
	if err != nil {
		t.Fatal(err)
	}
	_, row, ok := strings.Cut(string(raw), "\n")
	if !ok || !strings.HasPrefix(row, "UL_B_M45,") {
		t.Fatal("unexpected control CSV row")
	}
	if err := os.WriteFile(csv, append(raw, strings.Replace(row, "UL_B_M45,", "UL_B_M45_SECOND,", 1)...), 0o644); err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: testdata/reporting/us_stat_two_entities/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	reportingOK(t, s, "POST", "/api/valuation/close?name=a_stat", map[string]any{"date": "2026-01-31"})
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=a_stat", nil)
	counts := countsOf(t, page, "a")
	if len(counts.NotValued) != 1 || !strings.Contains(counts.NotValued[0], "2 universal life records issued 2015-06-01 are not valued:") {
		t.Errorf("Covered business should describe the two exclusions once, got %q", counts.NotValued)
	}
	found := 0
	for _, note := range resultsOf(t, s, "a_stat").Missing {
		if strings.Contains(note.Text, "2 universal life records issued 2015-06-01 are not valued:") {
			found++
			if note.Href != "#/valuation/a_stat/covered" || note.Link != "Covered business ›" {
				t.Errorf("Results note should link to Covered business, got %#v", note)
			}
		}
	}
	if found != 1 {
		t.Errorf("Results should show one note linking to Covered business for the two exclusions, found %d", found)
	}
}

// An open coverage gap names its compiler node. A method exclusion is
// information with a typed reason. Both link to the same records table.
func TestUSStatResultsLinksStructuredNotValuedEntries(t *testing.T) {
	r := statementReader{decl: usStatStatement, vc: &valuationCtx{name: "us_stat_all", regime: "us_stat"}}
	const vm22 = "3 records of excluded issued 2026-01-01 to 2026-01-01 are not valued: VM-22 is not available"
	const vm20 = "2 indexed universal life records issued 2021-02-01 are not valued under VM-20: no scenario column is given for the index NDX."
	const historic = "2 universal life records issued 2015-06-01 are not valued: unsupported death benefit."
	open := period.RequirementEntry{Category: "open", Basis: "us_stat", Text: "us_stat: " + vm22, Consequence: vm22,
		Nodes: []string{"us_stat/not_valued/excluded/uncovered/vm22", "us_stat/legacy_reserve/entity=co"}}
	info := period.RequirementEntry{Category: "information", Basis: "us_stat", Kind: "not_valued", Text: vm20, Consequence: vm20}
	unrelated := period.RequirementEntry{Category: "open", Basis: "us_stat", Kind: "file", Text: "an unrelated input cannot be read",
		Nodes: []string{"us_stat/inforce"}}
	notes := r.notes([]period.RequirementEntry{open, open, info, {Category: "information", Text: historic}})
	want := []string{vm22 + ".", vm20, historic}
	if len(notes) != len(want) {
		t.Fatalf("notes = %+v, want one per exclusion", notes)
	}
	for i, text := range want {
		if got := notes[i]; got.Text != text || got.Href != "#/valuation/us_stat_all/covered" || got.Link != "Covered business ›" {
			t.Errorf("note %d = %+v, want %q with a Covered business link", i, got, text)
		}
	}
	if got := r.notes([]period.RequirementEntry{unrelated}); len(got) != 1 || got[0].Text != unreadRequirementWords+"." || got[0].Href != "" {
		t.Errorf("an unrelated open requirement should stay unlinked, got %+v", got)
	}
}

func TestUSStatResultsKeepsUnrelatedOpenRequirementBesideExclusion(t *testing.T) {
	r := statementReader{decl: usStatStatement, vc: &valuationCtx{name: "us_stat_all", regime: "us_stat"}}
	const text = "4 payout annuity records are not valued: no legacy reserve basis is given for the payout annuity."
	for _, category := range []string{"information", "open"} {
		t.Run(category, func(t *testing.T) {
			exclusion := period.RequirementEntry{Category: category, Basis: "us_stat", Kind: "not_valued", Text: text}
			file := period.RequirementEntry{Category: "open", Basis: "us_stat", Kind: "file", Text: "an unrelated input cannot be read"}
			got := r.notes([]period.RequirementEntry{file, exclusion, exclusion})
			if len(got) != 2 || got[0].Text != text || got[0].Href != "#/valuation/us_stat_all/covered" ||
				got[1].Text != unreadRequirementWords+"." || got[1].Href != "" {
				t.Fatalf("expected a single linked exclusion and a separate unlinked close-log note, got %+v", got)
			}
		})
	}
}
