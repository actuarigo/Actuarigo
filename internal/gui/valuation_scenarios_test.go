package gui

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
)

// valuationSetupOf is the EBS fixture copy's valuation file, loaded.
func valuationSetupOf(t *testing.T, dir string) reporting.Setup {
	t.Helper()
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "setup.yaml"), "ebs")
	if err != nil {
		t.Fatal(err)
	}
	return setup
}

// writeCurve writes a tenor,rate table at path.
func writeCurve(t *testing.T, path string, rows ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("tenor,rate\n"+strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The nine scenarios saved as from a file, and back to built, land in the
// close's curves file where EF1c reads them: the shock set the basis's
// market step runs on, with the file; built, none. The close had no curves
// file: the first save writes one of its own beside the valuation's file
// and names it in the close's entry.
func TestValuationScenarioSourceSaved(t *testing.T) {
	s, dir := valuationServer(t, false)
	file := filepath.Join(dir, "assets", "interest_scenarios.yaml")
	page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "file", "close:scenario_file": file}})
	setup := valuationSetupOf(t, dir)
	market, from := setup.Market("2026-01-31")
	if want := filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31.yaml"); market != want || from != "2026-01-31" {
		t.Fatalf("the close's curves file %q from %q, want %q", market, from, want)
	}
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	set, ok := snap.ShockSet("bma_sba")
	if !ok || set.File != file {
		t.Fatalf("the scenario set: %+v %v", set, ok)
	}
	if snap.ValuationDate.Format("2006-01-02") != "2026-01-31" {
		t.Fatalf("the curves file's date %v", snap.ValuationDate)
	}
	if r := valuationRowOf(page, "close:scenarios"); r["value"] != "file" {
		t.Fatalf("the choice reads %v", r["value"])
	}
	r := valuationRowOf(page, "close:scenario_file")
	if r["value"] != file || r["value_name"] != "interest_scenarios.csv" || !strings.HasSuffix(r["small"].(string), "tenors") || !strings.Contains(r["small"].(string), "scenario") {
		t.Fatalf("the scenario file row: %v", r)
	}
	// What a picked file holds, before it is saved, in the server's words.
	said := reportingOK(t, s, "POST", "/api/valuation/scenario-file?name=ebs", map[string]any{"path": file})
	if said["small"] != r["small"] || said["name"] != "interest_scenarios.csv" {
		t.Fatalf("a picked file: %v", said)
	}
	bad := reportingOK(t, s, "POST", "/api/valuation/scenario-file?name=ebs", map[string]any{"path": filepath.Join(dir, "nope.yaml")})
	if bad["error"] == nil || !strings.Contains(bad["error"].(string), "nope.yaml") {
		t.Fatalf("a file that cannot be read: %v", bad)
	}
	// Back to built: the set is named no more.
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "built"}})
	snap, err = scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := snap.ShockSet("bma_sba"); ok {
		t.Fatal("built from the risk-free curve, the close still names a scenario file")
	}
	if v := valuationRowOf(page, "close:scenarios")["value"]; v != nil {
		t.Fatalf("built reads %v", v)
	}
	// Saving the same again writes nothing.
	before, _ := os.ReadFile(market)
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "built"}})
	if after, _ := os.ReadFile(market); !bytes.Equal(before, after) {
		t.Fatalf("an unchanged save rewrote the curves file:\n%s\n%s", before, after)
	}
}

// A curve saved from its table lands in the close's curves file under the
// name the valuation's setting already gives it (every close reads the
// setting: it is never renamed); a blank setting is given the page's own
// name; two settings naming one curve both read the table, each row saying
// so; the rows read the table back by its name with the server's words.
func TestValuationCurveSaved(t *testing.T) {
	s, dir := valuationServer(t, false)
	setupFile := filepath.Join(dir, "reporting", "setup.yaml")
	raw, _ := os.ReadFile(setupFile)
	// The standard approach discount curve left blank.
	if err := os.WriteFile(setupFile, []byte(strings.Replace(string(raw), "  sa_curve: sa\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	rf := filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	writeCurve(t, rf, "1y,0.03", "5y,0.035", "10y,0.04")
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if page["new_tables"].(map[string]any)["sba_curve"] != filepath.Join(filepath.Dir(rf), "risk_free_2.csv") {
		t.Fatalf("a new risk-free table's file: %v", page["new_tables"])
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": rf, "setting:sa_curve": rf}})
	setup := valuationSetupOf(t, dir)
	// The risk-free curve shared its name (rf) with the risk margin curve
	// and no earlier close reads a curves file: it takes its own name, the
	// risk margin curve keeps rf (QA 2).
	if setup.Settings["ebs"]["sba_curve"] != "risk_free" || setup.Settings["ebs"]["rm_curve"] != "rf" || setup.Settings["ebs"]["sa_curve"] != "sa_discount" {
		t.Fatalf("the curve settings: %v", setup.Settings["ebs"])
	}
	market, _ := setup.Market("2026-01-31")
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"risk_free", "sa_discount"} {
		c, err := snap.Curve(name)
		if err != nil || len(c.Tenors) != 3 || c.Values[2] != 0.04 {
			t.Fatalf("curve %s: %+v %v", name, c, err)
		}
	}
	text, _ := os.ReadFile(market)
	if !strings.Contains(string(text), "file: 2026-01-31/risk_free.csv") {
		t.Fatalf("the curves file names its table relative to itself:\n%s", text)
	}
	r := valuationRowOf(page, "setting:sba_curve")
	if r["value"] != rf || r["value_name"] != "#risk_free" || r["table_shape"] != "curve" ||
		r["small"] != "Spot rates · 3 tenors · the base scenario follows its forward rates" {
		t.Fatalf("the risk-free row: %v", r)
	}
	if r := valuationRowOf(page, "setting:rm_curve"); r["value"] != nil || r["small"] != "Risk-free, with no illiquidity premium · Spot rates" {
		t.Fatalf("the risk margin row: %v", r)
	}
	if r := valuationRowOf(page, "see:rm_curve"); r["value"] != "None yet" || r["href"] != "scenarios" || r["small"] != "Set in Scenarios and rates" {
		t.Fatalf("Capital's risk margin curve: %v", r)
	}
	var groups []string
	for _, sec := range page["sections"].([]any) {
		for _, g := range sec.(map[string]any)["groups"].([]any) {
			groups = append(groups, g.(map[string]any)["heading"].(string))
		}
	}
	if !slices.Contains(groups, "Curves at 2026-01-31") {
		t.Fatalf("the curves' group heading: %v", groups)
	}
	// The curve's table page reads the curve shape: rows by tenor.
	in := reportingOK(t, s, "GET", "/api/table/input?key=sba_curve", nil)
	if in["shape"] != "curve" || in["default"] != "tenor" || in["index_pattern"] == nil {
		t.Fatalf("the curve's table input: %v", in)
	}
}

// A table that cannot be its curve (not a curve's columns, a rate not a
// number, a percent typed for a decimal, a file not there) refuses that
// row's change alone, in plain words naming the row and only the file's
// name; the rest of the save is written.
func TestValuationCurveTableRefused(t *testing.T) {
	s, dir := valuationServer(t, false)
	bad := map[string]string{
		"holdings.csv": "this table has no tenor and rate columns (holdings.csv)",
		"abc.csv":      "a rate in this table is not a number (abc.csv)",
		"percent.csv":  "a rate of 3 in this table looks like a percent; rates are decimals, 0.03 for 3% (percent.csv)",
		"gone.csv":     "gone.csv cannot be found",
	}
	tables := filepath.Join(dir, "reporting", "tables")
	writeCurve(t, filepath.Join(tables, "abc.csv"), "1y,abc")
	writeCurve(t, filepath.Join(tables, "percent.csv"), "1y,3", "10y,4")
	if err := os.WriteFile(filepath.Join(tables, "holdings.csv"), []byte("id,par\n1,100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for file, want := range bad {
		page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": filepath.Join(tables, file), "setting:coc_rate": 0.05}})
		refused, _ := page["refused"].([]any)
		if len(refused) != 1 {
			t.Fatalf("%s: refused %v", file, page["refused"])
		}
		x := refused[0].(map[string]any)
		if x["input"] != "setting:sba_curve" || !strings.HasPrefix(x["text"].(string), "Risk-free curve: ") || !strings.Contains(x["text"].(string), want) || strings.Contains(x["text"].(string), tables) {
			t.Fatalf("%s: %v", file, x)
		}
		if v := valuationRowOf(page, "setting:coc_rate")["value"]; v != 0.05 {
			t.Fatalf("%s: the rest of the save: cost of capital rate %v", file, v)
		}
		// Only a file that cannot be found is said as one (the page's red).
		if (x["file"] == true) != (file == "gone.csv") {
			t.Fatalf("%s: said as a file that cannot be found: %v", file, x["file"])
		}
		if m, _ := valuationSetupOf(t, dir).Market("2026-01-31"); m != "" {
			t.Fatalf("%s: a curves file was written: %s", file, m)
		}
	}
	// A percent typed for the cost of capital rate and a word typed for it:
	// each refused alone, the modified ECR beside them saved. (A curve left
	// blank is never refused: TestValuationCurveBlankKeepsTheUsersRates.)
	for _, c := range []struct {
		in   string
		v    any
		want string
	}{
		{"setting:coc_rate", 6, "Cost of capital rate: 6 looks like a percent; rates are decimals, 0.06 for 6%."},
		{"setting:coc_rate", "abc", "Cost of capital rate: abc is not a finite number"},
	} {
		page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{c.in: c.v}, "members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": 7000}}})
		refused, _ := page["refused"].([]any)
		if len(refused) != 1 || refused[0].(map[string]any)["input"] != c.in || refused[0].(map[string]any)["text"] != c.want {
			t.Fatalf("%s %v: refused %v", c.in, c.v, page["refused"])
		}
		if m := valuationMemberValue(valuationRowOf(page, "setting:ecr"), "reinsurer_a"); m != 7000.0 {
			t.Fatalf("%s %v: the rest of the save: modified ECR %v", c.in, c.v, m)
		}
	}
	if v := valuationSetupOf(t, dir).Settings["ebs"]["coc_rate"]; v != 0.05 {
		t.Fatalf("the cost of capital rate after its refusals: %v", v)
	}
}

// A curve saved into a curves file the close names already (the user's
// own) writes its entry in place of the curve's item and leaves the rest of the
// file, comments and layout included, as it was; saving it again, and
// switching the scenarios to a file and back, leaves the text as before.
func TestValuationCurveKeepsTheCloseFile(t *testing.T) {
	s, dir := valuationServer(t, false)
	market := filepath.Join(dir, "reporting", "market.yaml")
	if err := reporting.SetCloseMarket(filepath.Join(dir, "reporting", "setup.yaml"), "2026-01-31", market); err != nil {
		t.Fatal(err)
	}
	was, _ := os.ReadFile(market)
	rf := filepath.Join(dir, "reporting", "rf.csv")
	writeCurve(t, rf, "3m,0.025", "1y,0.03", "5y,0.035", "10y,0.04", "30y,0.045")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": rf}})
	now, _ := os.ReadFile(market)
	// The risk-free curve shared rf with the risk margin curve and no
	// earlier close reads a curves file: it takes a name of its own, its
	// entry after the file's curves; every other line is as it was.
	if want := string(was) + "  - file: rf.csv\n    name: risk_free\n"; string(now) != want {
		t.Fatalf("the close's curves file:\n%s", now)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": rf}})
	if again, _ := os.ReadFile(market); !bytes.Equal(again, now) {
		t.Fatalf("saved again:\n%s", again)
	}
	file := filepath.Join(dir, "assets", "interest_scenarios.yaml")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "file", "close:scenario_file": file}})
	if snap, err := scenarios.LoadSnapshot(market); err != nil {
		t.Fatal(err)
	} else if set, ok := snap.ShockSet("bma_sba"); !ok || set.File != file {
		t.Fatalf("the scenario file in the user's file: %+v", set)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "built"}})
	if again, _ := os.ReadFile(market); !bytes.Equal(again, now) && !bytes.Equal(again, append(slices.Clone(now), []byte("shock_sets:\n")...)) {
		t.Fatalf("after file and back:\n%s", again)
	}
}

// A second close shows the first's curves, scenarios and modified ECR as
// carried; replacing one writes the second close's own entry and leaves
// the first close's entry and files as they were.
func TestValuationSecondCloseCarried(t *testing.T) {
	s, dir := valuationServer(t, false)
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	marketFile := filepath.Join(dir, "reporting", "market.yaml")
	model := period.Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml"), Files: map[string][]string{"market": {marketFile}}}
	if _, err := f.New(model, "2026-01-31", ""); err != nil {
		t.Fatal(err)
	}
	model.Files = nil
	if _, err := f.New(model, "2026-02-28", "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	marketBefore, _ := os.ReadFile(marketFile)
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if page["date"] != "2026-02-28" {
		t.Fatalf("the current close %v", page["date"])
	}
	ecr := valuationRowOf(page, "setting:ecr")["members"].([]any)[0].(map[string]any)
	if ecr["value"] != 5000.0 || ecr["small"] != "Carried from 2026-01-31" {
		t.Fatalf("the modified ECR at the second close: %v", ecr)
	}
	// The curves, given by their rates in the first close's curves file,
	// shown as values: their names, their tenors, carried.
	r := valuationRowOf(page, "setting:sba_curve")
	if !strings.HasSuffix(r["small"].(string), "· carried from 2026-01-31") || r["value_name"] != "#rf" || r["inline"] != true || r["value"] != marketFile+"/rf" ||
		!strings.HasPrefix(r["small"].(string), "Spot rates · 5 tenors") {
		t.Fatalf("the risk-free curve at the second close: %v", r)
	}
	if r := valuationRowOf(page, "setting:sa_curve"); r["value_name"] != "#sa" || !strings.HasPrefix(r["small"].(string), "Spot rates · 240 tenors") {
		t.Fatalf("the standard approach curve at the second close: %v", r)
	}
	if r := valuationRowOf(page, "see:rm_curve"); r["value"] != "#rf" {
		t.Fatalf("Capital's risk margin curve at the second close: %v", r)
	}
	// Its table page reads it from the curves file.
	g := reportingOK(t, s, "GET", "/api/table/grid?key=sba_curve&path="+url.QueryEscape(marketFile+"/rf"), nil)
	if rows, _ := g["rows"].([]any); len(rows) != 5 || g["error"] != nil {
		t.Fatalf("the carried curve's table: %v", g)
	}
	// Saved unchanged: nothing written.
	setupBefore, _ := os.ReadFile(filepath.Join(dir, "reporting", "setup.yaml"))
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{
		"values":  map[string]any{"setting:sba_curve": marketFile + "/rf"},
		"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": 5000}},
	})
	if raw, _ := os.ReadFile(filepath.Join(dir, "reporting", "setup.yaml")); !bytes.Equal(raw, setupBefore) {
		t.Fatalf("an unchanged save at the second close wrote the valuation's file:\n%s", raw)
	}
	// Replace the modified ECR and a curve at the second close.
	rf := filepath.Join(dir, "reporting", "ebs", "curves", "2026-02-28", "risk_free.csv")
	writeCurve(t, rf, "1y,0.031", "10y,0.041")
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{
		"values":  map[string]any{"setting:sba_curve": rf},
		"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": 6000}},
	})
	after := valuationSetupOf(t, dir)
	if v, from := after.Market("2026-01-31"); v != marketFile || from != "2026-01-31" {
		t.Fatalf("the first close's curves file %q from %q", v, from)
	}
	if raw, _ := os.ReadFile(marketFile); !bytes.Equal(raw, marketBefore) {
		t.Fatal("the first close's curves file was written")
	}
	first, _ := after.AtClose["2026-01-31"]["ecr"].(map[string]any)
	if ent, _ := first["entities"].(map[string]any); ent["reinsurer_a"] != uint64(5000) && ent["reinsurer_a"] != 5000 && ent["reinsurer_a"] != 5000.0 {
		t.Fatalf("the first close's modified ECR: %#v", after.AtClose["2026-01-31"])
	}
	second, from := after.Market("2026-02-28")
	if from != "2026-02-28" || second == marketFile {
		t.Fatalf("the second close's curves file %q from %q", second, from)
	}
	snap, err := scenarios.LoadSnapshot(second)
	if err != nil {
		t.Fatal(err)
	}
	// The curve keeps its name: the valuation's settings are as they were.
	if after.Settings["ebs"]["sba_curve"] != "rf" || after.Settings["ebs"]["sa_curve"] != "sa" || after.Settings["ebs"]["rm_curve"] != "rf" {
		t.Fatalf("the curve settings: %v", after.Settings["ebs"])
	}
	if c, err := snap.Curve("rf"); err != nil || len(c.Tenors) != 2 {
		t.Fatalf("the second close's rf: %+v %v", c, err)
	}
	if _, err := snap.Curve("sa"); err != nil {
		t.Fatalf("the second close's sa: %v", err)
	}
	if m := valuationMemberValue(valuationRowOf(page, "setting:ecr"), "reinsurer_a"); m != 6000.0 {
		t.Fatalf("the second close's modified ECR %v", m)
	}
	if r := valuationRowOf(page, "setting:sba_curve"); r["value_name"] != "#risk_free" || strings.Contains(r["small"].(string), "carried") || r["inline"] == true {
		t.Fatalf("the replaced curve: %v", r)
	}
	// The first close still runs, read again from its files after the save.
	setup, err = period.LoadValuation(set, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	if f, err = period.Open(setup, proj, period.Options{Version: "test", Workers: 1}); err != nil {
		t.Fatal(err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Refresh(nil); err != nil {
		t.Fatalf("the first close's refresh: %v", err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Failed) > 0 || len(run.Open) > 0 {
		t.Fatalf("the first close after a save at the second: %v failed %v open %v", err, run.Failed, run.Open)
	}
	// The modified ECR per entity per close.
	ent, _ := after.AtClose["2026-02-28"]["ecr"].(map[string]any)
	if e, _ := ent["entities"].(map[string]any); e["reinsurer_a"] != uint64(6000) && e["reinsurer_a"] != 6000 && e["reinsurer_a"] != 6000.0 {
		t.Fatalf("the second close's entry: %#v", after.AtClose["2026-02-28"])
	}
}

// ebsCloses are the EBS fixture copy's closes folder and a run of its
// close of date, refreshed from its files first; balances are the close's
// balances as written (name, block or entity, value), sorted.
type ebsCloses struct {
	t     *testing.T
	dir   string
	proj  string
	model period.Model
}

func newEBSCloses(t *testing.T, dir string) *ebsCloses {
	proj := filepath.Join(dir, "projection.yaml")
	return &ebsCloses{t: t, dir: dir, proj: proj, model: period.Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml")}}
}

func (c *ebsCloses) folder() *period.Folder {
	c.t.Helper()
	set, err := projection.LoadSettings(c.proj)
	if err != nil {
		c.t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "ebs")
	if err != nil {
		c.t.Fatal(err)
	}
	f, err := period.Open(setup, c.proj, period.Options{Version: "test", Workers: 1})
	if err != nil {
		c.t.Fatal(err)
	}
	return f
}

func (c *ebsCloses) newClose(date, prior string, market string) {
	c.t.Helper()
	m := c.model
	if market != "" {
		m.Files = map[string][]string{"market": {market}}
	}
	if _, err := c.folder().New(m, date, prior); err != nil {
		c.t.Fatal(err)
	}
}

// run refreshes and runs the close of date; its balances.
func (c *ebsCloses) run(date string) string {
	c.t.Helper()
	p, err := c.folder().Get(date)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := p.Refresh(nil); err != nil {
		c.t.Fatalf("refresh %s: %v", date, err)
	}
	r, err := p.Run(context.Background())
	if err != nil || len(r.Failed) > 0 {
		c.t.Fatalf("run %s: %v failed %v", date, err, r.Failed)
	}
	raw, err := os.ReadFile(filepath.Join(p.Dir, "balances.run.csv"))
	if err != nil {
		c.t.Fatal(err)
	}
	var rows []string
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		f := strings.Split(l, ",")
		rows = append(rows, f[2]+","+f[4]+","+f[6])
	}
	slices.Sort(rows)
	return strings.Join(rows, "\n")
}

// The answer to question 26: at a new close, a carried curve's table is
// saved as a copy of the close's own. The page says so and offers the copy
// in the current close's folder; the save points the current close's
// curve at it; the earlier close's table, curves file and numbers stay as
// they were (its close refreshed and run again after the edit).
func TestValuationCarriedTableCopied(t *testing.T) {
	s, dir := valuationServer(t, false)
	c := newEBSCloses(t, dir)
	marketFile := filepath.Join(dir, "reporting", "market.yaml")
	c.newClose("2026-01-31", "", marketFile)
	// The first close's risk-free curve as a table of its rates.
	first := filepath.Join(dir, "reporting", "rf_first.csv")
	writeCurve(t, first, "3m,0.025", "1y,0.03", "5y,0.035", "10y,0.04", "30y,0.045")
	page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": first}})
	if r := valuationRowOf(page, "setting:sba_curve"); r["copy_on_save"] != true {
		// The table is outside the close's own folder: it is copied too.
		t.Fatalf("the first close's table, picked from elsewhere: %v", r)
	}
	before := c.run("2026-01-31")
	firstText, _ := os.ReadFile(first)
	marketText, _ := os.ReadFile(marketFile)

	c.newClose("2026-02-28", "2026-01-31", "")
	page = reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	r := valuationRowOf(page, "setting:sba_curve")
	if r["value"] != first || r["copy_on_save"] != true || !strings.HasPrefix(r["source_words"].(string), "Carried from 2026-01-31") {
		t.Fatalf("the carried curve at the second close: %v", r)
	}
	copyTo := page["new_tables"].(map[string]any)["sba_curve"].(string)
	if copyTo != filepath.Join(dir, "reporting", "ebs", "curves", "2026-02-28", "risk_free.csv") {
		t.Fatalf("the second close's copy: %s", copyTo)
	}
	// The table page's save: the edited table written as the copy, the
	// curve pointed at it.
	writeCurve(t, copyTo, "3m,0.025", "1y,0.03", "5y,0.036", "10y,0.04", "30y,0.045")
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": copyTo}})
	if r := valuationRowOf(page, "setting:sba_curve"); r["value"] != copyTo || r["copy_on_save"] == true {
		t.Fatalf("the second close's curve after the save: %v", r)
	}
	if raw, _ := os.ReadFile(first); !bytes.Equal(raw, firstText) {
		t.Fatal("the first close's table was written")
	}
	if raw, _ := os.ReadFile(marketFile); !bytes.Equal(raw, marketText) {
		t.Fatal("the first close's curves file was written")
	}
	if after := c.run("2026-01-31"); after != before {
		t.Fatalf("the first close's numbers moved:\n%s\n--\n%s", before, after)
	}
	second, _ := valuationSetupOf(t, dir).Market("2026-02-28")
	if snap, err := scenarios.LoadSnapshot(second); err != nil {
		t.Fatal(err)
	} else if cv, err := snap.Curve("risk_free"); err != nil || cv.Values[2] != 0.036 {
		// (The first close's save gave the risk-free curve its own name:
		// rf was the risk margin curve's too, and no earlier close read a
		// curves file then.)
		t.Fatalf("the second close's risk-free curve: %+v %v", cv, err)
	} else if rm, err := snap.Curve("rf"); err != nil || rm.Values[2] != 0.035 {
		t.Fatalf("the second close's risk margin curve: %+v %v", rm, err)
	}
	// The risk margin curve kept rf, carried as it was.
	if s := valuationSetupOf(t, dir).Settings["ebs"]; s["sba_curve"] != "risk_free" || s["rm_curve"] != "rf" {
		t.Fatalf("the curve settings: %v", s)
	}
	if r := valuationRowOf(page, "setting:rm_curve"); r["value_name"] != "#rf" || strings.Contains(r["small"].(string), "same curve") {
		t.Fatalf("the risk margin row at the second close: %v", r)
	}
}

// A curve that shares its name with another curve (the fixture's rf: the
// risk-free and risk margin curves) is saved under a name of its own when
// no earlier close reads a curves file, so only what the user changed
// moves (a real close before and after: the best estimate liability and
// lapse cost as they were, the risk margin changed). With an earlier close
// reading a curves file the settings cannot be renamed without that close
// losing the curve (they are the valuation's, read by every close): the
// row says a table saved there changes both, and the earlier close still
// runs.
func TestValuationSharedCurveSplit(t *testing.T) {
	s, dir := valuationServer(t, false)
	c := newEBSCloses(t, dir)
	market := filepath.Join(dir, "reporting", "market.yaml")
	c.newClose("2026-01-31", "", market)
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if r := valuationRowOf(page, "setting:rm_curve"); !strings.HasSuffix(r["small"].(string), "the same curve as the risk-free curve until a table is saved here") {
		t.Fatalf("the risk margin row before: %v", r)
	}
	before := c.run("2026-01-31")
	flat := filepath.Join(dir, "reporting", "flat5.csv")
	writeCurve(t, flat, "1y,0.05", "30y,0.05")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:rm_curve": flat}})
	if st := valuationSetupOf(t, dir).Settings["ebs"]; st["sba_curve"] != "rf" || st["rm_curve"] != "risk_margin" {
		t.Fatalf("the curve settings: %v", st)
	}
	after := c.run("2026-01-31")
	field := func(bal, block, name string) string {
		for _, l := range strings.Split(bal, "\n") {
			if strings.HasPrefix(l, block+","+name+",") {
				return l
			}
		}
		return ""
	}
	for _, n := range []string{"bel", "lapc"} {
		if field(before, "deal_7", n) == "" || field(before, "deal_7", n) != field(after, "deal_7", n) {
			t.Fatalf("%s moved: %q → %q", n, field(before, "deal_7", n), field(after, "deal_7", n))
		}
	}
	if field(before, "deal_7", "rm") == field(after, "deal_7", "rm") {
		t.Fatalf("the risk margin did not move: %q", field(after, "deal_7", "rm"))
	}
	t.Logf("deal_7: %s → %s", field(before, "deal_7", "rm"), field(after, "deal_7", "rm"))

	// A second close: the first reads a curves file, so a shared curve
	// cannot take its own name; the row says so.
	setupFile := filepath.Join(dir, "reporting", "setup.yaml")
	raw, _ := os.ReadFile(setupFile)
	if err := os.WriteFile(setupFile, []byte(strings.Replace(string(raw), "rm_curve: risk_margin", "rm_curve: rf", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	c.newClose("2026-02-28", "2026-01-31", "")
	page = reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if r := valuationRowOf(page, "setting:rm_curve"); !strings.Contains(r["small"].(string), "the same curve as the risk-free curve: a table saved here changes both") {
		t.Fatalf("the risk margin row at the second close: %v", r)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:rm_curve": flat}})
	if st := valuationSetupOf(t, dir).Settings["ebs"]; st["sba_curve"] != "rf" || st["rm_curve"] != "rf" {
		t.Fatalf("the curve settings at the second close: %v", st)
	}
	c.run("2026-01-31")
}

// The answer to question 27: a cost of capital rate left blank is saved
// as 0, so the risk margin comes out zero (D31); no engine default. A file
// giving no rate is shown as a blank and the page's next save of any input
// writes it as 0, so the page and the run agree (QA 2).
func TestValuationCostOfCapitalBlankSavesZero(t *testing.T) {
	s, dir := valuationServer(t, false)
	setupFile := filepath.Join(dir, "reporting", "setup.yaml")
	raw, _ := os.ReadFile(setupFile)
	if err := os.WriteFile(setupFile, []byte(strings.Replace(string(raw), "  coc_rate: 0.06\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	r := valuationRowOf(page, "setting:coc_rate")
	// A file with no rate is shown as a blank, which the page saves as 0.
	if r["value"] != nil || r["blank"] != "0, so the risk margin is zero" || r["small"] != "Blank: 0, so the risk margin is zero" {
		t.Fatalf("a file with no rate: %v", r)
	}
	c := newEBSCloses(t, dir)
	c.newClose("2026-01-31", "", filepath.Join(dir, "reporting", "market.yaml"))
	if bal := c.run("2026-01-31"); bal != "" {
		t.Logf("with no rate in the file, never saved:\n%s", bal)
	} else {
		t.Logf("with no rate in the file, never saved: no balances")
	}
	// The page's next save of any input (here the modified ECR) writes the
	// rate as 0.
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": 5100}}})
	if v := valuationSetupOf(t, dir).Settings["ebs"]["coc_rate"]; v != 0.0 && v != uint64(0) && v != 0 {
		t.Fatalf("the rate after a save of another input: %#v", v)
	}
	if r := valuationRowOf(page, "setting:coc_rate"); r["value"] != 0.0 || r["blank"] != "0, so the risk margin is zero" {
		t.Fatalf("the rate after the save: %v", r)
	}
	bal := c.run("2026-01-31")
	if !strings.Contains(bal, "deal_7,rm,0\n") && !strings.Contains(bal, "deal_7,rm,0") {
		t.Fatalf("the risk margin with a rate of 0:\n%s", bal)
	}
	if !strings.Contains(bal, "deal_7,bel,") || !strings.Contains(bal, "deal_7,tp,") {
		t.Fatalf("the balances:\n%s", bal)
	}
}

// A table the close's curves file names that cannot be found is that
// curve's one red line alone, naming only the table file; the other curves
// show as they are, and Capital's pointer still names the risk margin
// curve.
func TestValuationCurveTableMissingAlone(t *testing.T) {
	s, dir := valuationServer(t, false)
	market := filepath.Join(dir, "reporting", "market.yaml")
	if err := reporting.SetCloseMarket(filepath.Join(dir, "reporting", "setup.yaml"), "2026-01-31", market); err != nil {
		t.Fatal(err)
	}
	sa := filepath.Join(dir, "reporting", "sa_discount.csv")
	writeCurve(t, sa, "1y,0.035", "10y,0.04")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sa_curve": sa}})
	if err := os.Remove(sa); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if r := valuationRowOf(page, "setting:sa_curve"); r["error"] != "Standard approach discount curve: sa_discount.csv cannot be found." || r["value_name"] != "#sa_discount" {
		t.Fatalf("the standard approach curve: %v", r)
	}
	for _, in := range []string{"setting:sba_curve", "setting:rm_curve"} {
		if r := valuationRowOf(page, in); r["error"] != nil || r["value_name"] != "#rf" || !strings.Contains(r["small"].(string), "5 tenors") {
			t.Fatalf("%s: %v", in, r)
		}
	}
	if r := valuationRowOf(page, "see:rm_curve"); r["value"] != "#rf" {
		t.Fatalf("Capital's pointer: %v", r)
	}
}

// QA 3: a close's curves file that cannot be found stops no other input's
// save. The horizon saves as on the base; a curve changed in the same
// save is refused alone, its one red line in plain words naming only the
// file the user gave (never a page-written file's name or a path), and
// the horizon is saved all the same. A curves file the page wrote is said
// as the close's.
func TestValuationCurvesFileMissingSavesTheRest(t *testing.T) {
	s, dir := valuationServer(t, false)
	setupFile := filepath.Join(dir, "reporting", "setup.yaml")
	market := filepath.Join(dir, "reporting", "market.yaml")
	if err := reporting.SetCloseMarket(setupFile, "2026-01-31", market); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(market); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"file:horizon_years": 20}})
	if page["refused"] != nil || valuationRowOf(page, "file:horizon_years")["value"] != 20.0 {
		t.Fatalf("the horizon alone: refused %v, %v", page["refused"], valuationRowOf(page, "file:horizon_years"))
	}
	words := "The curves file market.yaml cannot be found."
	if r := valuationRowOf(page, "setting:sba_curve"); r["error"] != words {
		t.Fatalf("the risk-free curve's red line: %v", r["error"])
	}
	table := filepath.Join(dir, "reporting", "rf_new.csv")
	writeCurve(t, table, "1y,0.03", "10y,0.04")
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"file:horizon_years": 25, "setting:sba_curve": table}})
	refused, _ := page["refused"].([]any)
	if len(refused) != 1 {
		t.Fatalf("refused: %v", page["refused"])
	}
	if x := refused[0].(map[string]any); x["input"] != "setting:sba_curve" || x["text"] != words || x["file"] != true {
		t.Fatalf("the curve's refusal: %v", x)
	}
	if v := valuationRowOf(page, "file:horizon_years")["value"]; v != 25.0 {
		t.Fatalf("the horizon with a curve refused: %v", v)
	}
	if v := valuationSetupOf(t, dir).Settings["ebs"]["sba_curve"]; v != "rf" {
		t.Fatalf("the curve setting: %v", v)
	}

	// A curves file the page wrote (the close's own, beside the valuation's
	// file), gone: said as the close's, never by its file's name.
	s, dir = valuationServer(t, false)
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "file", "close:scenario_file": filepath.Join(dir, "assets", "interest_scenarios.yaml")}})
	own, from := valuationSetupOf(t, dir).Market("2026-01-31")
	if own != filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31.yaml") || from != "2026-01-31" {
		t.Fatalf("the close's curves file %q from %q", own, from)
	}
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"file:horizon_years": 30, "close:scenarios": "built"}})
	refused, _ = page["refused"].([]any)
	words = "The close's curves file, written by these pages, cannot be found."
	if len(refused) != 1 || refused[0].(map[string]any)["text"] != words || valuationRowOf(page, "file:horizon_years")["value"] != 30.0 {
		t.Fatalf("a page-written curves file gone: refused %v, horizon %v", page["refused"], valuationRowOf(page, "file:horizon_years")["value"])
	}
	if r := valuationRowOf(page, "setting:sba_curve"); r["error"] != words {
		t.Fatalf("its red line: %v", r["error"])
	}
}

// QA 3: blanking a curve never deletes rates the user wrote. At a first
// close reading the user's own curves file, the standard approach discount
// curve left blank names no curve (its setting blank) and the file, its
// 240 rates included, is byte for byte as it was; the close runs before
// and after. A blank is never refused: the risk-free curve left blank
// while the risk margin curve shares its name (rf) is saved for it alone,
// the risk margin curve still reading rf.
func TestValuationCurveBlankKeepsTheUsersRates(t *testing.T) {
	s, dir := valuationServer(t, false)
	setupFile := filepath.Join(dir, "reporting", "setup.yaml")
	market := filepath.Join(dir, "reporting", "market.yaml")
	c := newEBSCloses(t, dir)
	c.newClose("2026-01-31", "", market)
	text, _ := os.ReadFile(market)
	before := c.run("2026-01-31")

	page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sa_curve": nil}})
	if page["refused"] != nil || page["said"] != nil {
		t.Fatalf("refused %v, said %v", page["refused"], page["said"])
	}
	if raw, _ := os.ReadFile(market); !bytes.Equal(raw, text) {
		t.Fatalf("the user's curves file was written:\n%s", raw)
	}
	if st := valuationSetupOf(t, dir).Settings["ebs"]; st["sa_curve"] != nil || st["sba_curve"] != "rf" || st["rm_curve"] != "rf" {
		t.Fatalf("the curve settings: %v", st)
	}
	if r := valuationRowOf(page, "setting:sa_curve"); r["value"] != nil || r["error"] != nil {
		t.Fatalf("the blank curve's row: %v", r)
	}
	after := c.run("2026-01-31")
	t.Logf("the standard approach discount curve left blank:\nbefore\n%s\nafter\n%s", before, after)

	// Shared: the risk-free curve left blank, the risk margin curve
	// keeping rf.
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": nil}})
	if page["refused"] != nil {
		t.Fatalf("a shared curve's blank refused: %v", page["refused"])
	}
	if raw, _ := os.ReadFile(market); !bytes.Equal(raw, text) {
		t.Fatalf("the user's curves file was written:\n%s", raw)
	}
	if st := valuationSetupOf(t, dir).Settings["ebs"]; st["sba_curve"] != nil || st["rm_curve"] != "rf" {
		t.Fatalf("the curve settings: %v", st)
	}
	if r := valuationRowOf(page, "setting:rm_curve"); r["value_name"] != "#rf" || r["error"] != nil {
		t.Fatalf("the risk margin curve: %v", r)
	}
	_ = setupFile
}

// QA 3: a curve's blank clears only what the page wrote. A table saved
// for the standard approach discount curve (an entry the page wrote, its
// table in the close's own folder) and then left blank: the entry goes,
// every curve the user wrote stays. At a later close, where an earlier
// close reads the curve, a blank cannot be kept without the engine: it is
// saved as nothing written, and the row's one line says what the run
// reads.
func TestValuationCurveBlankClearsThePagesOwn(t *testing.T) {
	s, dir := valuationServer(t, false)
	market := filepath.Join(dir, "reporting", "market.yaml")
	if err := reporting.SetCloseMarket(filepath.Join(dir, "reporting", "setup.yaml"), "2026-01-31", market); err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31", "sa_discount.csv")
	writeCurve(t, table, "1y,0.035", "10y,0.04")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sa_curve": table}})
	if raw, _ := os.ReadFile(market); !strings.Contains(string(raw), "ebs/curves/2026-01-31/sa_discount.csv") {
		t.Fatalf("the table's entry:\n%s", raw)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sa_curve": nil}})
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snap.Curve("sa"); err == nil {
		t.Fatal("the page's entry stayed")
	}
	if c, err := snap.Curve("rf"); err != nil || len(c.Tenors) != 5 {
		t.Fatalf("the user's risk-free curve: %+v %v", c, err)
	}
	if _, err := os.Stat(table); err != nil {
		t.Fatalf("the table file: %v", err)
	}

	// A later close, an earlier one reading a curves file.
	c := newEBSCloses(t, dir)
	c.newClose("2026-01-31", "", "")
	c.newClose("2026-02-28", "2026-01-31", "")
	text, _ := os.ReadFile(market)
	page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:rm_curve": nil}})
	if page["refused"] != nil {
		t.Fatalf("refused: %v", page["refused"])
	}
	said, _ := page["said"].(map[string]any)
	if said["setting:rm_curve"] != "Not left blank: an earlier close reads this curve, so the run reads #rf at this close too." {
		t.Fatalf("the row's line: %v", page["said"])
	}
	if raw, _ := os.ReadFile(market); !bytes.Equal(raw, text) {
		t.Fatalf("the curves file was written:\n%s", raw)
	}
	if st := valuationSetupOf(t, dir).Settings["ebs"]; st["rm_curve"] != "rf" {
		t.Fatalf("the curve settings: %v", st)
	}
	c.run("2026-01-31")
}

// QA 3: why a scenario file cannot be read, in plain words naming only
// files by name: its data CSV gone (picked, and after it was saved), a
// data file chosen for its description, a description that is not one.
func TestValuationScenarioFileWords(t *testing.T) {
	s, dir := valuationServer(t, false)
	// A copy of the fixture's scenario file and its data, which the
	// projection does not read.
	assets := filepath.Join(dir, "scenario_copy")
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatal(err)
	}
	orig := filepath.Join(dir, "assets", "interest_scenarios.yaml")
	origData, err := scenarios.InterestDataFile(orig)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{orig, origData} {
		raw, _ := os.ReadFile(p)
		if err := os.WriteFile(filepath.Join(assets, filepath.Base(p)), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	desc := filepath.Join(assets, "interest_scenarios.yaml")
	data, err := scenarios.InterestDataFile(desc)
	if err != nil || filepath.Dir(data) != assets {
		t.Fatalf("the copy's data %q: %v", data, err)
	}
	broken := filepath.Join(assets, "broken.yaml")
	if err := os.WriteFile(broken, []byte("format_version: 1\nlayout: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	said := func(p string) string {
		r := reportingOK(t, s, "POST", "/api/valuation/scenario-file?name=ebs", map[string]any{"path": p})
		e, _ := r["error"].(string)
		if strings.Contains(e, dir) || strings.Contains(e, "see ") || strings.Contains(e, "GUI") {
			t.Errorf("%s: %q names a path or the reader's text", p, e)
		}
		return e
	}
	if e := said(data); e != filepath.Base(data)+" is a scenario data file, not its description: choose it again to describe it." {
		t.Errorf("a data file: %q", e)
	}
	if e := said(broken); e != "broken.yaml cannot be read as interest rate scenarios." {
		t.Errorf("not a description: %q", e)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "file", "close:scenario_file": desc}})
	if err := os.Rename(data, data+".gone"); err != nil {
		t.Fatal(err)
	}
	want := "The scenario file's data, " + filepath.Base(data) + ", cannot be found."
	if e := said(desc); e != want {
		t.Errorf("its data gone, picked: %q", e)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if r := valuationRowOf(page, "close:scenario_file"); r["error"] != want {
		t.Errorf("its data gone, saved: %v", r["error"])
	}
}

// QA 3: one table two curves read (the risk-free and risk margin curves'
// rf), not found: one red line, on the first of them.
func TestValuationSharedTableMissingOnce(t *testing.T) {
	s, dir := valuationServer(t, false)
	market := filepath.Join(dir, "reporting", "market.yaml")
	if err := reporting.SetCloseMarket(filepath.Join(dir, "reporting", "setup.yaml"), "2026-01-31", market); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(market)
	next := strings.Replace(string(raw), "  - {name: rf, source: synthetic fixture, values: {3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}}\n", "  - {name: rf, file: rf_gone.csv}\n", 1)
	if next == string(raw) {
		t.Fatal("the fixture's rf entry moved")
	}
	if err := os.WriteFile(market, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if r := valuationRowOf(page, "setting:sba_curve"); r["error"] != "Risk-free curve: rf_gone.csv cannot be found." {
		t.Fatalf("the first curve: %v", r["error"])
	}
	if r := valuationRowOf(page, "setting:rm_curve"); r["error"] != nil || r["value_name"] != "#rf_gone" {
		t.Fatalf("the second curve: %v", r)
	}
}

// QA 3: with no curves file the curve rows have no curve, so none says it
// is the same curve as another.
func TestValuationNoCurveNoSharedWords(t *testing.T) {
	s, _ := valuationServer(t, false)
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	for _, in := range []string{"setting:sba_curve", "setting:sa_curve", "setting:rm_curve"} {
		r := valuationRowOf(page, in)
		if r["value"] != nil || strings.Contains(r["small"].(string), "the same curve") {
			t.Errorf("%s: %v", in, r["small"])
		}
	}
}

// QA 3: the words the Scenarios and rates page draws of its own are the
// server's: the scenario file's row before a file is chosen, a curve's
// table page saving a new table, a table page with no curve, and each
// curve's new table's file (no page-made path).
func TestValuationScenariosPageWords(t *testing.T) {
	s, _ := valuationServer(t, false)
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	words, _ := page["words"].(map[string]any)
	for k, want := range map[string]string{"new_table_saved": "Saved as a new table of this close's.", "no_table": "No table here.", "choose_file": "Choose a file"} {
		if words[k] != want {
			t.Errorf("words[%s] = %v", k, words[k])
		}
	}
	if r := valuationRowOf(page, "close:scenario_file"); r["small"] != "Blank: no scenario file, so the nine are built from the risk-free curve" {
		t.Errorf("the scenario file's row: %v", r["small"])
	}
	tables, _ := page["new_tables"].(map[string]any)
	for _, k := range []string{"sba_curve", "sa_curve", "rm_curve"} {
		if p, _ := tables[k].(string); !strings.HasSuffix(p, ".csv") {
			t.Errorf("the new table of %s: %v", k, tables[k])
		}
	}
}
