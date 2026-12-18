package gui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	for _, p := range ps {
		for _, c := range p.Classes {
			if c.Name == name {
				return summarizeClass(s.files(), filepath.Dir(s.modelPath()), c, p, s.holdingsDate())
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
	if cml.Feeds == 0 {
		t.Errorf("feeds %d", cml.Feeds)
	}
	text := func(ps []wordPart) string {
		var b strings.Builder
		for _, p := range ps {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	if h := text(cml.Words.Holdings); !strings.Contains(h, " loans from mortgages.csv. ") || !strings.Contains(h, "feed input pages") {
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

// attach_companion puts a companion file in place of the one it names,
// keeping that one's format, or adds it (its format written beside the
// class's); a record the class type takes no file of is refused.
func TestAttachCompanion(t *testing.T) {
	s, dir := scheduledModel(t)
	calls := filepath.Join(dir, "call_schedule.csv")
	before := classSummaryOf(t, s, "scheduled_bonds").Companions
	kept, _ := os.ReadFile(before[1].Layout)
	q1 := filepath.Join(dir, "call_schedule_q1.csv")
	orig, _ := os.ReadFile(calls)
	os.WriteFile(q1, orig, 0o644)
	r, err := s.changeAssetClasses(classesReq{Action: "attach_companion", Name: "scheduled_bonds", Record: assets.RecordBondCallSchedule, File: q1, At: "call_schedule.csv"})
	if err != nil {
		t.Fatal(err)
	}
	if r["kept"] != true || r["layout"].(string) != before[1].Layout {
		t.Errorf("the replacement's format %v (kept %v), want %s", r["layout"], r["kept"], before[1].Layout)
	}
	bonds := classSummaryOf(t, s, "scheduled_bonds")
	if len(bonds.Companions) != 2 || bonds.Companions[1].Layout != before[1].Layout || bonds.Companions[1].File != q1 || bonds.Companions[1].Records == 0 {
		t.Errorf("after the replacement: %+v", bonds.Companions)
	}
	if after, _ := os.ReadFile(before[1].Layout); string(after) != string(kept) {
		t.Error("the replaced file's format changed")
	}
	// Added (in place of none): a format of its own.
	r, err = s.changeAssetClasses(classesReq{Action: "attach_companion", Name: "scheduled_bonds", Record: assets.RecordBondCallSchedule, File: calls})
	if err != nil {
		t.Fatal(err)
	}
	lay := r["layout"].(string)
	if lay != filepath.Join(dir, classFormatDir, "scheduled_bonds_call_schedule.yaml") {
		t.Errorf("the format %s", lay)
	}
	bonds = classSummaryOf(t, s, "scheduled_bonds")
	if len(bonds.Companions) != 3 || bonds.Companions[2].Layout != lay || bonds.Companions[2].Records == 0 {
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

// Choosing another holdings file for a class that has a format keeps the
// format, byte for byte, and the class goes on reading through it; a
// column the format names that the file lacks reads blank, said once
// (NoColumn). A class created with no file (a format reading no column)
// has none yet: its first file builds one by its headings.
func TestAttachClassKeepsFormat(t *testing.T) {
	s, dir := scheduledModel(t)
	before := classSummaryOf(t, s, "scheduled_mortgages")
	kept, err := os.ReadFile(before.Layout)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(before.Inforce)
	head, rest, _ := strings.Cut(string(raw), "\n")
	cols := strings.Split(head, ",")
	// The next quarter's file, without the format's property type column.
	drop := slices.IndexFunc(cols, func(c string) bool { return strings.TrimSpace(c) == before.Mapped["property_type"].Columns[0] })
	if drop < 0 {
		t.Fatalf("no property type column in %v (%+v)", cols, before.Mapped["property_type"])
	}
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimRight(head+"\n"+rest, "\n"), "\n") {
		cells := strings.Split(l, ",")
		b.WriteString(strings.Join(slices.Delete(cells, drop, drop+1), ",") + "\n")
	}
	q1 := filepath.Join(dir, "mortgages_q1.csv")
	os.WriteFile(q1, []byte(b.String()), 0o644)
	r, err := s.changeAssetClasses(classesReq{Action: "attach", Name: "scheduled_mortgages", File: q1})
	if err != nil {
		t.Fatal(err)
	}
	if r["kept"] != true || r["layout"].(string) != before.Layout {
		t.Errorf("format %v (kept %v), want %s", r["layout"], r["kept"], before.Layout)
	}
	if after, _ := os.ReadFile(before.Layout); string(after) != string(kept) {
		t.Errorf("the class's format changed:\n%s", after)
	}
	cml := classSummaryOf(t, s, "scheduled_mortgages")
	if cml.Inforce != q1 || cml.Layout != before.Layout || cml.Records == 0 {
		t.Errorf("after the choice: file %s, format %s, %d records (%s)", cml.Inforce, cml.Layout, cml.Records, cml.Error)
	}
	if !slices.Equal(cml.NoColumn, []string{"property_type"}) {
		t.Errorf("no column %v", cml.NoColumn)
	}
	// A new class with no file: its first file builds its format.
	if _, err := s.changeAssetClasses(classesReq{Action: "create", Name: "fresh_loans", Type: before.Type, Portfolio: "scheduled"}); err != nil {
		t.Fatal(err)
	}
	r, err = s.changeAssetClasses(classesReq{Action: "attach", Name: "fresh_loans", File: before.Inforce})
	if err != nil {
		t.Fatal(err)
	}
	if r["kept"] == true || len(r["matched"].(map[string][]string)) == 0 {
		t.Errorf("a new class's first file: %v", r)
	}
}

// A holdings format of fixed values only (no column read) is a format: a
// file chosen for its class keeps it byte for byte and the class goes on
// reading it, whether the format is the class's own or another class's
// too. Only the empty format a class with no file gets is replaced.
func TestAttachKeepsFixedValueClassFormat(t *testing.T) {
	s, dir := scheduledModel(t)
	cml := classSummaryOf(t, s, "scheduled_mortgages")
	fixed := "# Every loan the same, by hand.\nname: fixed loans\nrecord: mortgage_holdings\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n" +
		"  asset_id: {value: L1}\n  par: {value: 1000000}\n  coupon_rate: {value: 0.05}\n  maturity_date: {value: 2035-01-01}\n"
	if err := os.WriteFile(cml.Layout, []byte(fixed), 0o644); err != nil {
		t.Fatal(err)
	}
	// A second class, created with no file, then reading the same format.
	if _, err := s.changeAssetClasses(classesReq{Action: "create", Name: "loans_b", Type: cml.Type, Portfolio: "scheduled"}); err != nil {
		t.Fatal(err)
	}
	b := classSummaryOf(t, s, "loans_b")
	proj := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	rel, _ := filepath.Rel(dir, b.Layout)
	relShared, _ := filepath.Rel(dir, cml.Layout)
	if !strings.Contains(string(raw), rel) {
		t.Fatalf("the new class's format %s is not in the model:\n%s", rel, raw)
	}
	os.WriteFile(proj, []byte(strings.Replace(string(raw), rel, relShared, 1)), 0o644)
	for _, name := range []string{"scheduled_mortgages", "loans_b"} {
		r, err := s.changeAssetClasses(classesReq{Action: "attach", Name: name, File: cml.Inforce})
		if err != nil {
			t.Fatal(err)
		}
		if r["kept"] != true || r["layout"].(string) != cml.Layout {
			t.Errorf("%s: format %v (kept %v), want %s kept", name, r["layout"], r["kept"], cml.Layout)
		}
		if got, _ := os.ReadFile(cml.Layout); string(got) != fixed {
			t.Errorf("%s: the fixed-value format changed:\n%s", name, got)
		}
		if lay := classSummaryOf(t, s, name).Layout; lay != cml.Layout {
			t.Errorf("%s reads %s, want %s", name, lay, cml.Layout)
		}
	}
}

// The empty format a class created with no file gets is replaced by its
// first file's; the same template with anything changed, a comment added
// only, is the user's: kept byte for byte.
func TestEmptyClassFormatEditedIsKept(t *testing.T) {
	s, _ := scheduledModel(t)
	cml := classSummaryOf(t, s, "scheduled_mortgages")
	for _, c := range []struct {
		name string
		edit func(string) string
		kept bool
	}{
		{"loans_as_made", func(b string) string { return b }, false},
		{"loans_commented", func(b string) string { return b + "# Q1's loans come in mortgages_q1.csv.\n" }, true},
	} {
		if _, err := s.changeAssetClasses(classesReq{Action: "create", Name: c.name, Type: cml.Type, Portfolio: "scheduled"}); err != nil {
			t.Fatal(err)
		}
		lay := classSummaryOf(t, s, c.name).Layout
		raw, err := os.ReadFile(lay)
		if err != nil {
			t.Fatal(err)
		}
		edited := c.edit(string(raw))
		os.WriteFile(lay, []byte(edited), 0o644)
		r, err := s.changeAssetClasses(classesReq{Action: "attach", Name: c.name, File: cml.Inforce})
		if err != nil {
			t.Fatal(err)
		}
		after, _ := os.ReadFile(lay)
		if kept := r["kept"] == true; kept != c.kept || (c.kept && string(after) != edited) {
			t.Errorf("%s: kept %v, want %v; the format now:\n%s", c.name, kept, c.kept, after)
		}
	}
}

// A class's attributes whose columns the file lacks: one with a default is
// said absent with its column and the value read; one without reads no
// column (as a field the format does not map) and is named in the note.
func TestClassSummaryAbsentAttributes(t *testing.T) {
	s, _ := scheduledModel(t)
	cml := classSummaryOf(t, s, "scheduled_mortgages")
	raw, err := os.ReadFile(cml.Layout)
	if err != nil || !strings.Contains(string(raw), "attributes:\n") {
		t.Fatalf("not the format the test knows (%v)", err)
	}
	os.WriteFile(cml.Layout, []byte(strings.Replace(string(raw), "attributes:\n", "attributes:\n  region: {column: REG_Q4, default: south}\n  zone: {column: ZONE_Q4}\n", 1)), 0o644)
	got := classSummaryOf(t, s, "scheduled_mortgages")
	r := got.AttrMapped["region"]
	if r == nil || !r.Absent || !slices.Equal(r.AbsentColumns, []string{"REG_Q4"}) || r.Blank == nil || *r.Blank != "south" {
		t.Errorf("region %+v", r)
	}
	if got.AttrMapped["zone"] != nil || got.AttrColumns["zone"] != "" || !slices.Equal(got.NoColumnAttrs, []string{"zone"}) {
		t.Errorf("zone: mapped %+v, column %q, no column %v", got.AttrMapped["zone"], got.AttrColumns["zone"], got.NoColumnAttrs)
	}
}
