package period

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// actualsSlice is the thin slice with the actuals fixture laid over it
// (testdata/reporting/actuals/): its valuation file, the test plan and the
// two actuals files in the slice's reporting/ folder. setupBody, when
// given, replaces the fixture's valuation file. The model gives no files:
// the valuation file names the close's curves and actuals.
func actualsSlice(t *testing.T, setupBody string) (Model, reporting.Setup, string) {
	t.Helper()
	model, _, m := thinSlice(t)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	fx := filepath.Join(repo, "testdata", "reporting", "actuals")
	rep := filepath.Join(m, "reporting")
	copyFile(t, filepath.Join(fx, "plan", "plan.yaml"), filepath.Join(rep, "plan", "plan.yaml"))
	for _, f := range []string{"actuals_2026-01-31.csv", "actuals_2026-04-30.csv", "groups.csv"} {
		copyFile(t, filepath.Join(fx, f), filepath.Join(rep, f))
	}
	if setupBody == "" {
		setupBody = readText(t, filepath.Join(fx, "setup.yaml"))
	}
	write(t, filepath.Join(rep, "setup.yaml"), setupBody)
	return model, loadActualsSetup(t, model), m
}

func loadActualsSetup(t *testing.T, model Model) reporting.Setup {
	t.Helper()
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	return setup
}

// noFiles is the model with no snapshot sources given.
func noFiles(m Model) Model {
	m.Files = nil
	return m
}

func actualsScalars(t *testing.T, rep *rungraph.Report) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, s := range reportResult(t, rep, "act/actuals").Scalars {
		out[s.Level.String()+":"+s.Owner+":"+s.Name] = s.Value
	}
	return out
}

// The close's scalars are the file's rows, by line and by group; an item
// the file does not give is absent; a group that is not a unit of the close
// is kept against its line, said once.
func TestActualsRead(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, m := actualsSlice(t, "")
	f := open(t, setup, model)
	in := noFiles(model)
	in.Files = map[string][]string{compile.GroupsRole: {filepath.Join(m, "reporting", "groups.csv")}}
	p, err := f.New(in, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := actualsScalars(t, res.Report)
	want := map[string]float64{
		"line:term:actuals.premiums":                1200.5,
		"line:term:actuals.claims":                  300,
		"line:wl:actuals.premiums":                  40, // gone_group's row, kept against its line
		"entity:wl_2015:actuals.premiums":           5000,
		"entity:wl_2015:actuals.outstanding_claims": 250,
	}
	if len(got) != len(want) {
		t.Errorf("scalars %v, want %v", got, want)
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s = %v (%v), want %v", k, g, ok, v)
		}
	}
	for _, absent := range []string{"line:term:actuals.expenses", "line:wl:actuals.claims", "entity:wl_2015:actuals.claims"} {
		if _, ok := got[absent]; ok {
			t.Errorf("%s is given: an item not in the file is absent", absent)
		}
	}
	info := strings.Join(reportResult(t, res.Report, "act/actuals").Information, "\n")
	if strings.Count(info, "gone_group") != 1 || !strings.Contains(info, "kept against product wl as a whole") {
		t.Errorf("information %q", info)
	}
	if v := value(t, p.Dir, "act/total"); v != 1200.5+300+40+5000+250 {
		t.Errorf("the test plan's sum %v", v)
	}
	// The close keeps its actuals as actuals.csv.
	body := readText(t, filepath.Join(p.Dir, ActualsFile))
	if !strings.HasPrefix(body, "line,cohort,item,amount\nterm,,premiums,1200.5\n") || strings.Count(body, "\n") != 6 {
		t.Errorf("actuals.csv:\n%s", body)
	}
}

// A close with no actuals entry of its own reads none: the 2026-01-31
// entry's file is not carried, and nothing says it was.
func TestActualsNotCarried(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, _ := actualsSlice(t, "")
	if _, ok := setup.CloseValues("2026-04-30")[reporting.ActualsKey]; ok || setup.Actuals("2026-04-30") != "" {
		t.Fatalf("the 2026-04-30 close reads the earlier entry's actuals: %v", setup.CloseValues("2026-04-30"))
	}
	if _, ok := setup.CloseValues("2026-01-31")[reporting.ActualsKey]; !ok || setup.Actuals("2026-01-31") == "" {
		t.Fatal("the 2026-01-31 close does not read its own actuals")
	}
	f := open(t, setup, model)
	p, err := f.New(noFiles(model), "2026-04-30", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range mustInputs(t, p) {
		if in.Role == RoleInput+compile.ActualsRole {
			t.Errorf("the close snapshots %s as its actuals", in.File)
		}
	}
	if _, err := os.Stat(filepath.Join(p.Dir, ActualsFile)); err == nil {
		t.Error("the close has an actuals.csv")
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s := reportResult(t, res.Report, "act/actuals").Scalars; len(s) != 0 {
		t.Errorf("actuals read %v", s)
	}
	plans, err := compile.LoadPlans(setup, compile.StoreBuiltins(f.StoreDir))
	if err != nil {
		t.Fatal(err)
	}
	_, carried, err := compile.ForClose(setup, plans, "2026-04-30")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range carried {
		if strings.Contains(strings.ToLower(c.Text()), "actuals") {
			t.Errorf("carried line %q", c.Text())
		}
	}
	for _, n := range res.Report.Nodes {
		if o, ok := res.Report.Output(n.ID); ok {
			if r, ok := o.(*compile.Result); ok {
				for _, line := range r.Information {
					if strings.Contains(strings.ToLower(line), "actuals") {
						t.Errorf("%s says %q", n.ID, line)
					}
				}
			}
		}
	}
}

func mustInputs(t *testing.T, p *Period) []Input {
	t.Helper()
	in, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// Every message names the line a text editor shows: the header, '#'
// lines and blank lines counted, never the count of data rows.
func TestActualsLineNumbers(t *testing.T) {
	lines := []string{"term", "wl"}
	head := "# Actuals for the period.\n# One row per amount.\nline,cohort,item,amount\n\n"
	for _, c := range []struct{ name, body, want string }{
		{"unknown product", head + "term,,premiums,1\n# a note\nul,,premiums,2\n", "a.csv line 7: product ul is not a product of the model"},
		{"repeated", head + "wl,g,claims,1\n\nwl,g,claims,3\n", "a.csv line 7: product wl, cohort g, item claims is line 5's too"},
		{"whole and cohort", head + "wl,,premiums,1\n#\nwl,g,premiums,3\n", "a.csv: the rows on lines 5 and 7 both give premiums for product wl"},
		{"not finite", head + "term,,premiums,NaN\n", `a.csv line 5: amount "NaN" is not a finite number`},
	} {
		_, err := compile.ReadActuals(strings.NewReader(c.body), "a.csv", lines)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	rows, skipped, err := compile.ReadActualsSkipped(strings.NewReader(head+"term,,premiums,7\n# skip\n,,premiums,5\n"), "a.csv", lines)
	if err != nil || len(rows) != 1 || rows[0].Row != 5 || !slices.Equal(skipped, []int{7}) {
		t.Fatalf("rows %+v skipped %v: %v, want term on line 5 and line 7 left out", rows, skipped, err)
	}
	if got := compile.SkippedActualsText(skipped); got != "Actuals: the row on line 7 of the actuals file has an amount but no product or no item, so it is left out." {
		t.Errorf("the line left out: %q", got)
	}
}

// Each refusal names its line in the file; a file that cannot be found stops the close,
// naming its path.
func TestActualsErrors(t *testing.T) {
	lines := []string{"term", "wl"}
	for _, c := range []struct{ name, body, want string }{
		{"unknown line", "line,cohort,item,amount\nterm,,premiums,1\nul,,premiums,2\n", "line 3: product ul is not a product of the model"},
		{"repeated row", "line,cohort,item,amount\nwl,g,claims,1\nterm,,claims,2\nwl,g,claims,3\n", "line 4: product wl, cohort g, item claims is line 2's too"},
		{"line and group", "line,cohort,item,amount\nwl,,premiums,1\nterm,,claims,2\nwl,g,premiums,3\n", "the rows on lines 2 and 4 both give premiums for product wl"},
		{"group then line", "line,cohort,item,amount\nwl,g,premiums,1\nwl,,premiums,3\n", "the rows on lines 2 and 3 both give premiums for product wl"},
		{"not finite", "line,cohort,item,amount\nterm,,premiums,NaN\n", `line 2: amount "NaN" is not a finite number`},
		{"infinite", "line,item,amount\nterm,claims,+Inf\n", `line 2: amount "+Inf" is not a finite number`},
		{"unknown item", "line,cohort,item,amount\nterm,,commissions,1\n", `line 2: item "commissions" is not one of`},
		{"unknown column", "line,cohort,item,amount,basis\nterm,,premiums,1,x\n", `column "basis" is not one of`},
	} {
		_, err := compile.ReadActuals(strings.NewReader(c.body), "a.csv", lines)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	// Blanks never stop the close: a fully blank row is skipped, a blank
	// amount leaves its item absent (and repeats nothing, so a later row for
	// the same item, or for the line's groups, stands).
	blanks := "line,cohort,item,amount\n,,,\nterm,,premiums,\nterm,,premiums,7\nwl,,claims,\nwl,g,claims,2\n,,\n"
	if rows, err := compile.ReadActuals(strings.NewReader(blanks), "a.csv", lines); err != nil {
		t.Errorf("blanks: %v", err)
	} else if len(rows) != 2 || rows[0].Line != "term" || rows[0].Amount != 7 || rows[0].Row != 4 || rows[1].Group != "g" || rows[1].Amount != 2 {
		t.Errorf("blanks: rows %+v, want term premiums 7 (row 4) and wl g claims 2", rows)
	}
	// A blank amount does not excuse a row that names an unknown line or item.
	for _, body := range []string{"line,cohort,item,amount\nul,,premiums,\n", "line,group,item,amount\nterm,,commissions,\n"} {
		if _, err := compile.ReadActuals(strings.NewReader(body), "a.csv", lines); err == nil {
			t.Errorf("%q: no error", body)
		}
	}
	// A row with an amount but a blank line or a blank item is left out and
	// named; it repeats nothing. An unknown line or item beside the blank
	// still refuses the file.
	partial := "line,cohort,item,amount\nterm,,premiums,7\n,,premiums,5\nwl,g,,3\nterm,,premiums,\n,g,,4\n"
	if rows, skipped, err := compile.ReadActualsSkipped(strings.NewReader(partial), "a.csv", lines); err != nil {
		t.Errorf("partial rows: %v", err)
	} else if len(rows) != 1 || rows[0].Amount != 7 || !slices.Equal(skipped, []int{3, 4, 6}) {
		t.Errorf("partial rows: rows %+v skipped %v, want term premiums 7, rows 3, 4 and 6 left out", rows, skipped)
	}
	for _, body := range []string{"line,cohort,item,amount\nul,,,5\n", "line,group,item,amount\n,,commissions,5\n"} {
		if _, _, err := compile.ReadActualsSkipped(strings.NewReader(body), "a.csv", lines); err == nil {
			t.Errorf("%q: no error", body)
		}
	}
	// The kept copy writes amounts as plain decimals, a million or more
	// included, never with an exponent, and reads back to the same rows.
	big := []compile.ActualsRow{{Line: "term", Item: "premiums", Amount: 3107520.00, Row: 2}, {Line: "wl", Group: "g", Item: "claims", Amount: 12345678.25, Row: 3}, {Line: "wl", Item: "expenses", Amount: 1e21, Row: 4}, {Line: "wl", Item: "acquisition", Amount: 0.0000125, Row: 5}}
	kept := string(compile.ActualsBytes(big))
	if want := "line,cohort,item,amount\nterm,,premiums,3107520\nwl,g,claims,12345678.25\nwl,,expenses,1000000000000000000000\nwl,,acquisition,0.0000125\n"; kept != want {
		t.Errorf("ActualsBytes:\n%s\nwant:\n%s", kept, want)
	}
	if back, err := compile.ReadActuals(strings.NewReader(kept), "kept", lines); err != nil || !slices.Equal(back, big) {
		t.Errorf("the kept copy reads back %+v %v, want %+v", back, err, big)
	}
	// The template is a valid, empty actuals file.
	if rows, err := compile.ReadActuals(strings.NewReader(string(reporting.ActualsTemplate)), "template", lines); err != nil || len(rows) != 0 {
		t.Errorf("the template: %v %v", rows, err)
	}
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, m := actualsSlice(t, "")
	missing := filepath.Join(m, "reporting", "actuals_2026-01-31.csv")
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	f := open(t, setup, model)
	if _, err := f.New(noFiles(model), "2026-01-31", ""); err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("New with a missing actuals file: %v", err)
	}
	// A file the program does not understand stops it too.
	write(t, missing, "line,cohort,item,amount\nul,,premiums,1\n")
	if _, err := f.New(noFiles(model), "2026-01-31", ""); err == nil || !strings.Contains(err.Error(), "product ul is not a product of the model") {
		t.Errorf("New with an unknown line: %v", err)
	}
}

// History lays two signed closes' actuals end to end in date order.
func TestActualsHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	body := readText(t, filepath.Join("..", "..", "testdata", "reporting", "actuals", "setup.yaml")) + "  2026-04-30:\n    actuals: actuals_2026-04-30.csv\n"
	model, setup, _ := actualsSlice(t, body)
	f := open(t, setup, model)
	p1, err := f.New(noFiles(model), "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p1)
	p2, err := f.New(noFiles(model), "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p2)
	h, err := f.History("act", "", "2026-04-30")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.Header, compile.ActualsHeader) || len(h.Periods) != 2 || len(h.NoActuals) != 0 {
		t.Fatalf("history %+v", h)
	}
	if h.Periods[0].Date != "2026-01-31" || h.Periods[1].Date != "2026-04-30" {
		t.Fatalf("periods %s, %s", h.Periods[0].Date, h.Periods[1].Date)
	}
	if len(h.Periods[0].Rows) != 5 || !slices.Equal(h.Periods[0].Rows[0], []string{"term", "", "premiums", "1200.5"}) {
		t.Errorf("first close's rows %v", h.Periods[0].Rows)
	}
	want := [][]string{{"term", "", "premiums", "1100"}, {"wl", "", "premiums", "4800"}, {"wl", "", "expenses", "75"}}
	if len(h.Periods[1].Rows) != len(want) {
		t.Fatalf("second close's rows %v", h.Periods[1].Rows)
	}
	for i := range want {
		if !slices.Equal(h.Periods[1].Rows[i], want[i]) {
			t.Errorf("second close's row %d %v, want %v", i, h.Periods[1].Rows[i], want[i])
		}
	}
}

// A file given as -input actuals=FILE is recorded in the valuation's
// at_close entry, and gives the same snapshot and scalars as the file named
// there directly; Refresh takes a changed file, which InputsChanged sees.
func TestActualsInputFlagAndFile(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	type close struct {
		hash    string
		scalars map[string]float64
	}
	run := func(p *Period) close {
		t.Helper()
		res, err := p.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		c := close{scalars: actualsScalars(t, res.Report)}
		for _, in := range mustInputs(t, p) {
			if in.Role == RoleInput+compile.ActualsRole {
				c.hash = string(in.Hash)
			}
		}
		return c
	}
	// Named in the valuation file.
	model, setup, _ := actualsSlice(t, "")
	named, err := open(t, setup, model).New(noFiles(model), "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	direct := run(named)

	// Given as an input: no actuals entry until New writes it.
	noEntry := "format_version: 1\nbasis: ./plan\nhorizon_years: 15\ncloses: periods\nat_close:\n  2026-01-31:\n    market: market.yaml\n"
	model2, setup2, m2 := actualsSlice(t, noEntry)
	file := filepath.Join(m2, "reporting", "actuals_2026-01-31.csv")
	in := noFiles(model2)
	in.Files = map[string][]string{compile.ActualsRole: {file}}
	f2 := open(t, setup2, model2)
	given, err := f2.New(in, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := loadActualsSetup(t, model2).Actuals("2026-01-31"); got != file {
		t.Fatalf("the valuation's at_close entry names %q, want %q", got, file)
	}
	if text := readText(t, setup2.File); !strings.Contains(text, "actuals: actuals_2026-01-31.csv") {
		t.Errorf("the valuation file:\n%s", text)
	}
	flag := run(given)
	if direct.hash == "" || flag.hash != direct.hash {
		t.Errorf("snapshot hash %q, named directly %q", flag.hash, direct.hash)
	}
	if len(flag.scalars) == 0 || len(flag.scalars) != len(direct.scalars) {
		t.Errorf("scalars %v, named directly %v", flag.scalars, direct.scalars)
	}
	for k, v := range direct.scalars {
		if flag.scalars[k] != v {
			t.Errorf("%s = %v, named directly %v", k, flag.scalars[k], v)
		}
	}
	// A changed file: InputsChanged sees it, Refresh takes it.
	write(t, file, "line,cohort,item,amount\nterm,,premiums,999\n")
	changed, err := given.InputsChanged()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(changed, func(c Change) bool { return c.Role == RoleInput+compile.ActualsRole }) {
		t.Errorf("InputsChanged %v", changed)
	}
	if err := given.RefreshFromModel(given.Meta.Valuation); err != nil {
		t.Fatal(err)
	}
	if body := readText(t, filepath.Join(given.Dir, ActualsFile)); body != "line,cohort,item,amount\nterm,,premiums,999\n" {
		t.Errorf("actuals.csv after Refresh:\n%s", body)
	}
	if got := run(given).scalars; len(got) != 1 || got["line:term:actuals.premiums"] != 999 {
		t.Errorf("after Refresh %v", got)
	}
}

// A group the close's grouping step forms at this close is a unit of the
// close: its rows are the unit's scalars, not its line's.
func TestActualsGroupFormedAtClose(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, m := actualsSlice(t, "")
	rep := filepath.Join(m, "reporting")
	write(t, filepath.Join(rep, "plan", "plan.yaml"), `format_version: 1
regime: act
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: cats, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}}
  - {id: actuals, kind: snapshot, source: actuals, of: [cats]}
  - {id: total, kind: compose, fn: sum, level: entity, of: [actuals]}
`)
	write(t, filepath.Join(rep, "plan", "rules.yaml"), "units:\n  name: plans\n  sticky: true\n  key:\n    - map: {field: plan_code, values: {T10: ten, T20: twenty}, default: other}\n")
	write(t, filepath.Join(rep, "actuals_2026-01-31.csv"), "line,cohort,item,amount\nterm,ten,premiums,10\nterm,twenty,premiums,20\nterm,nope,premiums,3\n")
	setup = loadActualsSetup(t, model)
	p, err := open(t, setup, model).New(noFiles(model), "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := actualsScalars(t, res.Report)
	want := map[string]float64{"entity:ten:actuals.premiums": 10, "entity:twenty:actuals.premiums": 20, "line:term:actuals.premiums": 3}
	if len(got) != len(want) {
		t.Fatalf("scalars %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

// A grouping step that is not computed (here its rules name a field the
// in-force file does not have) affects only the unit split: every row is on
// its line, and the line scalars are still written.
func TestActualsGroupingNotComputed(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, m := actualsSlice(t, "")
	rep := filepath.Join(m, "reporting")
	write(t, filepath.Join(rep, "plan", "plan.yaml"), `format_version: 1
regime: act
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: cats, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}}
  - {id: actuals, kind: snapshot, source: actuals, of: [cats]}
`)
	write(t, filepath.Join(rep, "plan", "rules.yaml"), "units:\n  name: plans\n  key:\n    - map: {field: no_such_field, values: {T10: ten}, default: other}\n")
	write(t, filepath.Join(rep, "actuals_2026-01-31.csv"), "line,cohort,item,amount\nterm,ten,premiums,10\nterm,twenty,premiums,3\n")
	setup = loadActualsSetup(t, model)
	p, err := open(t, setup, model).New(noFiles(model), "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out, ok := res.Report.Output("act/cats"); ok {
		if r, _ := out.(*compile.Result); r == nil || r.NotComputed == "" {
			t.Fatalf("cats computed (%+v); the test needs a grouping step that is not", out)
		}
	}
	got := actualsScalars(t, res.Report)
	if len(got) != 1 || got["line:term:actuals.premiums"] != 13 {
		t.Fatalf("scalars %v, want line:term:actuals.premiums 13", got)
	}
}

// A row of the close's actuals file with an amount but no product or no item is
// left out, and the close says so once, naming the rows, in plain words; the
// rest of the file is read.
func TestActualsRowsLeftOut(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, m := actualsSlice(t, "")
	write(t, filepath.Join(m, "reporting", "actuals_2026-01-31.csv"), "line,cohort,item,amount\nterm,,premiums,10\n,,claims,4\nwl,,,6\nwl,,premiums,20\n")
	p, err := open(t, setup, model).New(noFiles(model), "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := actualsScalars(t, res.Report)
	if len(got) != 2 || got["line:term:actuals.premiums"] != 10 || got["line:wl:actuals.premiums"] != 20 {
		t.Errorf("scalars %v, want term and wl premiums 10 and 20", got)
	}
	text := "Actuals: the rows on lines 3 and 4 of the actuals file have an amount but no product or no item, so they are left out."
	rf := ifrs17Requirements(t, p)
	if n := strings.Count(strings.Join(rf.Information, "\n"), text); n != 1 {
		t.Errorf("the close says %q %d times, want once: %q", text, n, rf.Information)
	}
	if len(rf.Open) > 0 || len(rf.Failed) > 0 {
		t.Errorf("open %v failed %v: a row left out stops nothing", rf.Open, rf.Failed)
	}
}
