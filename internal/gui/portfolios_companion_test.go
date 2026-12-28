package gui

import (
	"context"
	"encoding/csv"
	"io/fs"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// The principal schedule companion line of both of testdata/assets_scheduled's
// portfolios.
const scheduleCompanion = "          - {file: principal_schedule.csv, layout: formats/principal_schedule.yaml}\n"

// unscheduledModel is scheduledModel without its principal schedule: the
// companion line taken out of both portfolios, the file and its format
// left in the folder.
func unscheduledModel(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := runnableScheduledModel(t)
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	if strings.Count(string(raw), scheduleCompanion) != 2 {
		t.Fatalf("the fixture's principal schedule lines moved:\n%s", raw)
	}
	os.WriteFile(p, []byte(strings.ReplaceAll(string(raw), scheduleCompanion, "")), 0o644)
	return s, dir
}

// runnableScheduledModel is scheduledModel with the file its whole life
// line extends beside the folder, so the model runs.
func runnableScheduledModel(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := scheduledModel(t)
	if out, err := exec.Command("cp", "../../testdata/liability_assumptions_wl.yaml", filepath.Dir(dir)).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	tables, _ := filepath.Abs("../../tables")
	// The test's models share the folder above theirs.
	if err := os.Symlink(tables, filepath.Join(filepath.Dir(filepath.Dir(dir)), "tables")); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	return s, dir
}

// folderBytes is every file under dir but skip, by path relative to dir.
func folderBytes(t *testing.T, dir string, skip ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		for _, s := range skip {
			if rel == s || strings.HasPrefix(rel, s+string(filepath.Separator)) {
				return nil
			}
		}
		b, _ := os.ReadFile(p)
		out[rel] = string(b)
		return nil
	})
	return out
}

// classCompanions are each class's companions in projection.yaml, by
// portfolio and class name, as file|layout; rest is the file with every
// companions list taken out.
func classCompanionsOf(t *testing.T, path string) (companions map[string][]string, rest map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &rest); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	companions = map[string][]string{}
	ps, _ := rest["asset_portfolios"].([]any)
	for _, p := range ps {
		pm := p.(map[string]any)
		cs, _ := pm["classes"].([]any)
		for _, c := range cs {
			cm := c.(map[string]any)
			key := pm["name"].(string) + "/" + cm["name"].(string)
			fs, _ := cm["companions"].([]any)
			for _, f := range fs {
				fm := f.(map[string]any)
				companions[key] = append(companions[key], fm["file"].(string)+"|"+fm["layout"].(string))
			}
			delete(cm, "companions")
		}
	}
	return companions, rest
}

// fileRowOf is portfolio name's file row of record rec on Holdings.
func fileRowOf(t *testing.T, s *Server, name, rec string) *assetFileRow {
	t.Helper()
	for _, p := range listOf(t, s).Portfolios {
		if p.Name != name {
			continue
		}
		for i := range p.Files {
			if p.Files[i].Record == rec {
				return &p.Files[i]
			}
		}
	}
	return nil
}

// runAssets runs the model's scheduled portfolio held to maturity on
// the statements check/independent_scheduled_assets.py runs it on, and
// returns scenario 1's asset_cashflows.csv.
func runAssets(t *testing.T, dir string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	fin, _ := filepath.Abs("../../testdata/financials_assets_scheduled.yaml")
	o := runner.Options{Projection: filepath.Join(dir, "projection.yaml"), Portfolios: "scheduled", Strategy: "none", Nonforfeiture: "none", Financials: fin, Out: out}
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("run %s: %v", dir, err)
	}
	b, err := os.ReadFile(filepath.Join(out, "scenario_1", "asset_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// columnByMonth is a CSV's column col by its month column.
func columnByMonth(t *testing.T, text, col string) map[int]float64 {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("asset_cashflows.csv: %v", err)
	}
	ci, mi := -1, -1
	for i, h := range rows[0] {
		switch h {
		case col:
			ci = i
		case "month":
			mi = i
		}
	}
	if ci < 0 || mi < 0 {
		t.Fatalf("no %s or month column in %v", col, rows[0])
	}
	out := map[int]float64{}
	for _, r := range rows[1:] {
		m, _ := strconv.Atoi(r[mi])
		out[m], _ = strconv.ParseFloat(r[ci], 64)
	}
	return out
}

// Holdings › Add › Bond principal schedules: the format it offers (record
// bond_principal_schedule) is taken, the file joins the portfolio's bond
// class as a companion, the rest of the model is as it was, the file reads
// back after the server is opened again, and the run's asset cash flows are
// those of the model that lists the schedule directly, and of the one that
// adds it from Bonds › Holdings › Principal schedule. The scheduled
// principal the schedule adds is its rows, month by month.
func TestHoldingsAddPrincipalSchedule(t *testing.T) {
	s, dir := unscheduledModel(t)
	proj := filepath.Join(dir, "projection.yaml")
	format := filepath.Join(dir, "formats", "principal_schedule.yaml")
	// The file under a name with a space, with Windows line ends.
	orig, _ := os.ReadFile(filepath.Join(dir, "principal_schedule.csv"))
	sched := filepath.Join(dir, "principal schedule.csv")
	os.WriteFile(sched, []byte(strings.ReplaceAll(string(orig), "\n", "\r\n")), 0o644)
	before := folderBytes(t, dir)
	wantCompanions, wantRest := classCompanionsOf(t, proj)

	if ok, errs := changeP(t, s, portfoliosReq{Action: "add_file", Name: "scheduled", File: sched, Layout: format}); !ok {
		t.Fatalf("Holdings › Add refused the principal schedule: %v", errs)
	}
	got, rest := classCompanionsOf(t, proj)
	wantCompanions["scheduled/scheduled_bonds"] = append(wantCompanions["scheduled/scheduled_bonds"], "principal schedule.csv|formats/principal_schedule.yaml")
	if !reflect.DeepEqual(got, wantCompanions) {
		t.Errorf("companions %v, want %v", got, wantCompanions)
	}
	if !reflect.DeepEqual(rest, wantRest) {
		t.Errorf("the rest of projection.yaml changed:\n got %v\nwant %v", rest, wantRest)
	}
	after := folderBytes(t, dir)
	delete(before, "projection.yaml")
	delete(after, "projection.yaml")
	if !maps.Equal(before, after) {
		t.Error("a file other than projection.yaml changed, or a file was written")
	}

	check := func(s *Server, when string) {
		t.Helper()
		r := fileRowOf(t, s, "scheduled", assets.RecordPrincipalSchedule)
		if r == nil || r.File != sched || r.Layout != format || r.Error != "" || r.Rows != 4 || r.Accepted != 4 || r.Rejected != 0 || r.Assets != 1 {
			t.Errorf("%s: the schedule's row %+v", when, r)
		}
		c := classSummaryOf(t, s, "scheduled_bonds")
		var recs []string
		for _, cp := range c.Companions {
			recs = append(recs, cp.Record)
			if cp.Record == assets.RecordPrincipalSchedule && (cp.File != sched || cp.Records != 4 || cp.Error != "" || len(cp.ids) != 1 || cp.ids[0] != "S3") {
				t.Errorf("%s: the bond class's schedule %+v", when, cp)
			}
		}
		if strings.Join(recs, " ") != "bond_principal_schedule bond_call_schedule" {
			t.Errorf("%s: the bond class's companions %v", when, recs)
		}
	}
	check(s, "saved")
	// Closed and opened again: a new server on the same run file.
	check(&Server{prefs: prefs{RunFile: s.prefs.RunFile}}, "reopened")

	// Added twice: refused, nothing written.
	saved, _ := os.ReadFile(proj)
	if ok, _ := changeP(t, s, portfoliosReq{Action: "add_file", Name: "scheduled", File: sched, Layout: format}); ok {
		t.Error("the same schedule added twice")
	}
	if now, _ := os.ReadFile(proj); string(now) != string(saved) {
		t.Error("a refused add changed projection.yaml")
	}

	// The numbers: the model that lists the schedule directly (the fixture),
	// the one Bonds › Holdings › Principal schedule makes, and the one
	// without it.
	_, directDir := runnableScheduledModel(t)
	cs, csDir := unscheduledModel(t)
	if _, err := cs.changeAssetClasses(classesReq{Action: "attach_companion", Name: "scheduled_bonds", Record: assets.RecordPrincipalSchedule, File: filepath.Join(csDir, "principal_schedule.csv")}); err != nil {
		t.Fatalf("Bonds › Holdings › Principal schedule: %v", err)
	}
	_, noneDir := unscheduledModel(t)

	viaAdd := runAssets(t, dir)
	viaDirect := runAssets(t, directDir)
	viaClass := runAssets(t, csDir)
	without := runAssets(t, noneDir)
	if viaAdd != viaDirect {
		t.Error("asset_cashflows.csv through Holdings › Add differs from the model listing the schedule")
	}
	if viaClass != viaDirect {
		t.Error("asset_cashflows.csv through Bonds › Holdings › Principal schedule differs from the model listing the schedule")
	}
	if without == viaDirect {
		t.Fatal("the schedule moves no number: the comparison shows nothing")
	}
	// The scheduled principal the file adds is its rows, each in its month
	// (valuation 2026-01-31: month 1 is February 2026), on the par left by
	// S3's defaults (haircut, AA 0.0002 a year in class_assumptions.yaml:
	// 0.9998^(m/12)); at its maturity (2033-09-30, month 92) the 550,000
	// the rows repaid is not repaid again.
	survive := func(m int) float64 { return math.Pow(1-0.0002, float64(m)/12) }
	want := map[int]float64{20: 100000 * survive(20), 28: 50000 * survive(28), 38: 250000 * survive(38), 71: 150000 * survive(71), 92: -550000 * survive(92)}
	with, none := columnByMonth(t, viaAdd, "scheduled_principal"), columnByMonth(t, without, "scheduled_principal")
	for m := range with {
		if d := with[m] - none[m]; math.Abs(d-want[m]) > 0.005 {
			t.Errorf("month %d: the schedule moves scheduled principal by %.6f, want %.6f", m, d, want[m])
		}
	}
}

// Holdings › Add takes each record a portfolio file can hold, in its part
// (the Role its Add button has), and refuses a format whose record no
// portfolio file holds, a companion with no class to join, and a file
// added twice, writing nothing.
func TestHoldingsAddByRecord(t *testing.T) {
	s, dir := hmModel(t)
	proj := filepath.Join(dir, "projection.yaml")
	formats := filepath.Join(dir, "formats")
	if ok, errs := changeP(t, s, portfoliosReq{Action: "create", Name: "added"}); !ok {
		t.Fatalf("create: %v", errs)
	}
	saved, _ := os.ReadFile(proj)
	unchanged := func(what string) {
		t.Helper()
		if now, _ := os.ReadFile(proj); string(now) != string(saved) {
			t.Errorf("%s changed projection.yaml", what)
		}
	}
	// A principal schedule with no bond class to join.
	ps := filepath.Join(dir, "principal_schedule.csv")
	os.WriteFile(ps, []byte("asset_id,date,amount\nB1,2030-06-30,1000\n"), 0o644)
	psFormat := filepath.Join(formats, "principal_schedule.yaml")
	os.WriteFile(psFormat, []byte("name: Principal schedule\nrecord: bond_principal_schedule\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  asset_id: {column: asset_id}\n  date: {column: date}\n  amount: {column: amount}\n"), 0o644)
	if ok, errs := changeP(t, s, portfoliosReq{Action: "add_file", Name: "added", File: ps, Layout: psFormat}); ok || len(errs) != 1 || !strings.Contains(errs[0], "has no holdings that take") {
		t.Errorf("a schedule with no bonds: ok %v, %v", ok, errs)
	}
	unchanged("a schedule with no bonds")
	// A purchase universe is an asset record no portfolio file holds; an
	// in-force format is no asset format.
	universe := filepath.Join(formats, "universe.yaml")
	os.WriteFile(universe, []byte("name: Universe\nrecord: purchase_universe\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  name: {column: name}\n  term_years: {column: term_years}\n  frequency: {column: frequency}\n  rating: {column: rating}\n"), 0o644)
	inforce, _ := filepath.Abs("../../testdata/inforce/actuarigo_standard.yaml")
	for layout, want := range map[string]string{universe: "universe.yaml reads purchase_universe files, not holdings or cash flows", inforce: "does not load as an asset file format"} {
		if ok, errs := changeP(t, s, portfoliosReq{Action: "add_file", Name: "added", File: filepath.Join(dir, "bonds.csv"), Layout: layout}); ok || len(errs) != 1 || !strings.Contains(errs[0], want) {
			t.Errorf("%s: ok %v, %v", filepath.Base(layout), ok, errs)
		}
		unchanged(filepath.Base(layout))
	}

	// Holdings, then the companion and the cash flows that join them.
	for _, c := range []struct{ file, format string }{
		{"bonds.csv", "bonds.yaml"},
		{"principal_schedule.csv", "principal_schedule.yaml"},
		{"external.csv", "external.yaml"},
		{"external_flows.csv", "external_flows.yaml"},
	} {
		if ok, errs := changeP(t, s, portfoliosReq{Action: "add_file", Name: "added", File: filepath.Join(dir, c.file), Layout: filepath.Join(formats, c.format)}); !ok {
			t.Fatalf("%s: %v", c.file, errs)
		}
	}
	got, _ := classCompanionsOf(t, proj)
	if c := got["added/bonds 2"]; len(c) != 1 || c[0] != "principal_schedule.csv|formats/principal_schedule.yaml" {
		t.Errorf("the bonds' companions %v", got)
	}
	var m struct {
		Portfolios []struct {
			Name    string `yaml:"name"`
			Classes []struct {
				Name      string           `yaml:"name"`
				File      string           `yaml:"file"`
				Cashflows []map[string]any `yaml:"cashflows"`
			} `yaml:"classes"`
		} `yaml:"asset_portfolios"`
	}
	raw, _ := os.ReadFile(proj)
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	p := m.Portfolios[len(m.Portfolios)-1]
	if p.Name != "added" || len(p.Classes) != 2 || p.Classes[0].File != "bonds.csv" || p.Classes[1].File != "external.csv" ||
		len(p.Classes[1].Cashflows) != 1 || p.Classes[1].Cashflows[0]["file"] != "external_flows.csv" {
		t.Errorf("the portfolio as written: %+v", p)
	}
	roles := map[string]string{}
	for _, f := range listOf(t, s).Portfolios[len(m.Portfolios)-1].Files {
		roles[f.Record] = f.Role
		if f.Error != "" {
			t.Errorf("%s: %s", f.File, f.Error)
		}
	}
	if want := map[string]string{assets.RecordBondHoldings: "holdings", assets.RecordPrincipalSchedule: "holdings", assets.RecordExternalHoldings: "holdings", assets.RecordExternalCashflows: "cashflows"}; !maps.Equal(roles, want) {
		t.Errorf("the files' roles %v, want %v", roles, want)
	}
}

// A schedule's bad rows are the reader's: the file is added (as Bonds ›
// Holdings › Principal schedule adds it) and its row on Holdings counts
// each bad row rejected, with the reader's reason.
func TestHoldingsAddPrincipalScheduleBadRows(t *testing.T) {
	for _, c := range []struct{ name, body, reason string }{
		{"date", "asset_id,date,amount\nS3,2027-13-45,100000\n", "does not match its date_format"},
		{"amount", "asset_id,date,amount\nS3,2027-09-30,-100000\n", "must be positive"},
		{"column", "asset_id,when,amount\nS3,2027-09-30,100000\n", "must be YYYY-MM-DD"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dir := unscheduledModel(t)
			bad := filepath.Join(dir, "bad.csv")
			os.WriteFile(bad, []byte(c.body), 0o644)
			if ok, errs := changeP(t, s, portfoliosReq{Action: "add_file", Name: "scheduled", File: bad, Layout: filepath.Join(dir, "formats", "principal_schedule.yaml")}); !ok {
				t.Fatalf("refused: %v", errs)
			}
			r := fileRowOf(t, s, "scheduled", assets.RecordPrincipalSchedule)
			if r == nil || r.Accepted != 0 || r.Rejected != 1 || len(r.Rejects) != 1 || !strings.Contains(r.Rejects[0], c.reason) {
				t.Errorf("the row %+v", r)
			}
		})
	}
}
