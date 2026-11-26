package gui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// scheduledModel is a server on a copy of testdata/assets_scheduled (and
// the in-force formats it points at): bonds with a principal schedule and
// a call schedule, mortgage loans with a penalty file, structured
// tranches.
func scheduledModel(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"assets_scheduled", "inforce"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../../testdata", d), root).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	dir := filepath.Join(root, "assets_scheduled")
	run := filepath.Join(dir, "run.yaml")
	if err := runner.SaveRunFile(run, runner.RunFile{Projection: "projection.yaml", Out: "out"}); err != nil {
		t.Fatal(err)
	}
	return &Server{prefs: prefs{RunFile: run}}, dir
}

// classSummaryOf is class name's summary as its pages read it.
func classSummaryOf(t *testing.T, s *Server, name string) *classSummary {
	t.Helper()
	ps, _, err := modelAssets(s.files(), s.modelPath())
	if err != nil {
		t.Fatal(err)
	}
	val, _ := time.Parse("2006-01-02", "2026-01-31")
	for _, p := range ps {
		for _, c := range p.Classes {
			if c.Name == name {
				return summarizeClass(s.files(), filepath.Dir(s.modelPath()), c, p, val)
			}
		}
	}
	t.Fatalf("no class %s", name)
	return nil
}

// A class's summary has what its Holdings, Current balances and
// Classification pages read: the first record's values, the companion
// files with their records (a record the class has no file for, a row
// without one), the balances' totals, the rating scale, the fields
// feeding other sections, and the read-backs.
func TestClassHoldingsSummary(t *testing.T) {
	s, _ := scheduledModel(t)
	cml := classSummaryOf(t, s, "scheduled_mortgages")
	if !cml.Exists || cml.Records == 0 || len(cml.First["asset_id"]) != 1 || len(cml.First["origination_date"]) != 1 {
		t.Fatalf("the CML class's file: %+v", cml)
	}
	if len(cml.Companions) != 1 || cml.Companions[0].Record != assets.RecordMortgagePenalties || cml.Companions[0].Records == 0 || cml.Companions[0].Sub != "penalties" || cml.Companions[0].Label != "Prepayment penalties" {
		t.Errorf("the CML's companions: %+v", cml.Companions)
	}
	if cml.Totals["par"] <= 0 || cml.Totals["book_value"] <= 0 || cml.Scale == nil || cml.Scale.Scale != assets.RatingsCM || cml.Scale.Words != "CM1 to CM5" {
		t.Errorf("totals %v, scale %+v", cml.Totals, cml.Scale)
	}
	if cml.Feeds == 0 || cml.AsOf != "2026-01-31" {
		t.Errorf("feeds %d, as of %q", cml.Feeds, cml.AsOf)
	}
	text := func(ps []wordPart) string {
		var b strings.Builder
		for _, p := range ps {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	if h := text(cml.Words.Holdings); !strings.Contains(h, " loans from mortgages.csv as of 2026-01-31. ") || !strings.Contains(h, "feed input pages") {
		t.Errorf("Holdings' read-back %q", h)
	}
	if b := text(cml.Words.Balances); !strings.Contains(b, " outstanding") || !strings.Contains(b, "Each loan's market spread is solved so its projected flows price to its market value.") {
		t.Errorf("Current balances' read-back %q", b)
	}
	if c := text(cml.Words.Classification); !strings.Contains(c, "CM") {
		t.Errorf("Classification's read-back %q", c)
	}
	bonds := classSummaryOf(t, s, "scheduled_bonds")
	var recs []string
	for _, c := range bonds.Companions {
		recs = append(recs, c.Record)
		if c.File == "" || !c.Exists || c.Records == 0 {
			t.Errorf("the bonds' %s: %+v", c.Label, c)
		}
	}
	if !slices.Equal(recs, []string{assets.RecordPrincipalSchedule, assets.RecordBondCallSchedule}) {
		t.Errorf("the bonds' companions %v", recs)
	}
	if bonds.Scale.Portfolio != "scheduled" || len(bonds.Scale.Ratings) == 0 {
		t.Errorf("the bonds' scale: %+v", bonds.Scale)
	}
	// A structured class takes no companion file.
	if st := classSummaryOf(t, s, "scheduled_structured"); len(st.Companions) != 0 || text(st.Words.Holdings) == "" {
		t.Errorf("the structured class: companions %v, words %v", st.Companions, st.Words)
	}
}

// attach_companion puts a companion file in place of the one it names
// (its format written beside the class's), or adds it; a record the
// class type takes no file of is refused.
func TestAttachCompanion(t *testing.T) {
	s, dir := scheduledModel(t)
	calls := filepath.Join(dir, "call_schedule.csv")
	r, err := s.changeAssetClasses(classesReq{Action: "attach_companion", Name: "scheduled_bonds", Record: assets.RecordBondCallSchedule, File: calls, At: "call_schedule.csv"})
	if err != nil {
		t.Fatal(err)
	}
	lay := r["layout"].(string)
	if lay != filepath.Join(dir, classFormatDir, "scheduled_bonds_call_schedule.yaml") {
		t.Errorf("the format %s", lay)
	}
	bonds := classSummaryOf(t, s, "scheduled_bonds")
	if len(bonds.Companions) != 2 || bonds.Companions[1].Layout != lay || bonds.Companions[1].Records == 0 {
		t.Errorf("after the attach: %+v", bonds.Companions)
	}
	if _, err := s.changeAssetClasses(classesReq{Action: "attach_companion", Name: "scheduled_mortgages", Record: assets.RecordBondCallSchedule, File: calls}); err == nil {
		t.Error("a call schedule attached to a CML class")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "projection.yaml"))
	if !strings.Contains(string(raw), "formats/assets/scheduled_bonds_call_schedule.yaml") {
		t.Errorf("the model:\n%s", raw)
	}
}

// The rating scales the class pages offer are the engine's: a portfolio
// keying a rule on each grade of its scheme loads, and the loans' scale is
// the mortgage record's rating choices.
func TestSchemeGrades(t *testing.T) {
	dir := t.TempDir()
	for _, scheme := range []string{assets.RatingsLetters, assets.RatingsNAIC} {
		for _, g := range schemeGrades[scheme] {
			p := filepath.Join(dir, scheme+".yaml")
			os.WriteFile(p, []byte("format_version: 3\nratings: {scheme: "+scheme+"}\ndefaults: {method: par_decrement}\nsale_priority:\n  - {rating: \""+g+"\", value: 1}\n  - {value: 2}\n"), 0o644)
			if _, err := assets.LoadPortfolioAssumptions(p, nil); err != nil {
				t.Errorf("%s %s: %v", scheme, g, err)
			}
		}
	}
	f, ok := assetFieldOf(assets.RecordMortgageHoldings, "rating")
	if !ok || !slices.Equal(f.Choices, schemeGrades[assets.RatingsCM]) {
		t.Errorf("the loans' scale %v, the record's %v", schemeGrades[assets.RatingsCM], f.Choices)
	}
}

// The class pages' layout: a holdings field the class type fixes is shown
// fixed (Schedule BA debt's statement schedule), and a row's small line
// comes from the placement table.
func TestClassLayoutFixedAndSmall(t *testing.T) {
	find := func(typ, key string) *layoutItem {
		for _, sec := range classLayout(typ).Sections {
			for _, b := range sec.Blocks {
				for i := range b.Items {
					if b.Items[i].Key == key {
						return &b.Items[i]
					}
				}
			}
		}
		return nil
	}
	if it := find(assets.ClassScheduleBA, "statement_schedule"); it == nil || !it.Fixed || !it.Muted {
		t.Errorf("Schedule BA's statement schedule: %+v", it)
	}
	if it := find(assets.ClassBonds, "statement_schedule"); it == nil || it.Fixed {
		t.Errorf("a bond class's statement schedule: %+v", it)
	}
	if it := find(assets.ClassCML, "market_value"); it == nil || it.Help != "Each holding's spread is solved to match it" {
		t.Errorf("market value's small line: %+v", it)
	}
	if it := find(assets.ClassExternal, "require_scenario_cashflows"); it == nil || it.Label != "Cash flows for every scenario" {
		t.Errorf("the external class's switch: %+v", it)
	}
}

func TestMoneyWords(t *testing.T) {
	for x, want := range map[float64]string{1836.4e6: "$1,836.4m", 2.1e6: "$2.1m", 2.15e9: "$2,150.0m", 480000: "$480,000", 1e6: "$1.0m"} {
		if got := moneyWords(x); got != want {
			t.Errorf("moneyWords(%v) = %q, want %q", x, got, want)
		}
	}
}

// New asset class with a blank start writes a class file that loads (as
// every key blank) and checks clean on its page (AC1c: it was "EOF").
func TestNewClassBlankFileLoads(t *testing.T) {
	s, dir := scheduledModel(t)
	if _, err := s.changeAssetClasses(classesReq{Action: "create", Name: "New loans", Type: assets.ClassCML, Portfolio: "scheduled", Start: "blank"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, portfolioDir, classStem("New loans")+"_assumptions.yaml")
	if _, err := assets.LoadClassAssumptions(path, nil); err != nil {
		t.Errorf("the blank class file: %v", err)
	}
	if err := checkDoc(nil, docAssetClass, path); err != nil {
		t.Errorf("checked as its page saves it: %v", err)
	}
}
