package period

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

func write(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	raw, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	write(t, to, string(raw))
}

// testPlan is the fixture's plan: one snapshot, one run of the base LCF
// and one compose sum, over a PV at the market snapshot's curve.
const testPlan = `format_version: 1
regime: t
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.flat_test}}
  - {id: total, kind: compose, fn: sum, level: entity, of: [pv]}
`

// fixture is a model folder of one term line, every path relative, with
// reporting on: setup, the plan package, a market snapshot, an entity.
// It returns the model and the setup.
func fixture(t *testing.T, plan string) (Model, reporting.Setup) {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	m := filepath.Join(root, "model")
	copyFile(t, filepath.Join(td, "modelpoints_term.csv"), filepath.Join(m, "inforce", "term.csv"))
	copyFile(t, filepath.Join(td, "inforce", "actuarigo_standard.yaml"), filepath.Join(m, "inforce", "layout.yaml"))
	copyFile(t, filepath.Join(td, "liability_assumptions_term.yaml"), filepath.Join(m, "term.yaml"))
	copyFile(t, filepath.Join(td, "..", "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"), filepath.Join(root, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"))
	copyFile(t, filepath.Join(td, "reporting", "market", "snapshot.yaml"), filepath.Join(m, "market", "snapshot.yaml"))
	write(t, filepath.Join(m, "entities.yaml"), "format_version: 1\nentities:\n  - {name: re_bm, year_end: 12-31}\n")
	write(t, filepath.Join(m, "regimes", "t", "plan.yaml"), plan)
	write(t, filepath.Join(m, "reporting.yaml"), "format_version: 1\nbasis: regimes/t\nhorizon_years: 10\ncloses: periods\n")
	proj := write(t, filepath.Join(m, "projection.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n"+
		"valuations: [{name: v, file: reporting.yaml}]\nstructure: {entities: entities.yaml}\nlines_of_business:\n"+
		"  - name: term\n    product: term\n    inforce: inforce/term.csv\n    inforce_layout: inforce/layout.yaml\n    assumptions: term.yaml\n")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	return Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none",
		Files: map[string][]string{"market": {filepath.Join(m, "market", "snapshot.yaml")}}}, setup
}

func open(t *testing.T, setup reporting.Setup, m Model) *Folder {
	t.Helper()
	f, err := Open(setup, m.Projection, Options{Version: "test", Workers: 1, now: func() time.Time { return time.Date(2026, 2, 3, 9, 12, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func total(t *testing.T, dir string) float64 {
	t.Helper()
	o, err := rungraph.ReadScalars(filepath.Join(dir, ResultsFolder), "t/total")
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Scalars) != 1 {
		t.Fatalf("total: %+v", o)
	}
	return o.Scalars[0].Value
}

// New → Run → Sign → Verify.
func TestLifeOfAPeriod(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	// A close's date is its own (EB2a §2): not a month-end is the model
	// key's own rule, a month-end other than the model's file's date is a
	// close of its own.
	if _, err := f.New(m, "2026-03-30", ""); err == nil || !strings.Contains(err.Error(), "is not the last day of its month") {
		t.Errorf("a date not a month-end: %v", err)
	}
	if _, err := os.Stat(filepath.Join(setup.Periods, "2026-03-30.tmp")); !os.IsNotExist(err) {
		t.Errorf("a refused close left a folder: %v", err)
	}
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Dir != filepath.Join(setup.Periods, "2026-01-31.tmp") || p.Meta.Label != "2026 Q1" || p.Meta.Prior != "none" ||
		!slices.Equal(p.Meta.Bases, []string{"t"}) || !slices.Equal(p.Meta.Entities, []string{"re_bm"}) {
		t.Errorf("period %s: %+v", p.Dir, p.Meta)
	}
	in, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]int{}
	for _, r := range in {
		roles[r.Role]++
		if !f.st.Has(r.Hash) {
			t.Errorf("%s is not in the store", r.File)
		}
	}
	for _, r := range []string{RoleModel, "inforce", "layout", "assumptions", "table", "structure", RoleSetup, RolePlan, RoleInput + "market"} {
		if roles[r] == 0 {
			t.Errorf("no %s input: %v", r, roles)
		}
	}
	if _, err := f.New(m, "2026-01-31", ""); err == nil {
		t.Error("a second New of one date")
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "run it first") {
		t.Errorf("sign before a run: %v", err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, WorkFolder)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("work/ left after the run: %v", err)
	}
	v := total(t, p.Dir)
	if v == 0 {
		t.Error("total is 0")
	}
	// A re-run writes the same results.
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if total(t, p.Dir) != v {
		t.Error("a re-run moved the total")
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	signed := filepath.Join(setup.Periods, "2026-01-31")
	if p.Dir != signed {
		t.Errorf("signed in %s", p.Dir)
	}
	for _, name := range []string{PeriodFile, InputsFile, RequirementsFile, RunLogFile, SignedFile, filepath.Join(ResultsFolder, "t__total.scalars.yaml")} {
		if _, err := os.Stat(filepath.Join(signed, name)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(signed, ResultsFolder, ".tmp")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("results/.tmp in the signed period: %v", err)
	}
	h, err := Hash(signed)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := p.Signed(); got != h {
		t.Errorf("SIGNED %q, the folder hashes to %q", got, h)
	}
	g, err := f.Get("2026-01-31")
	if err != nil || g.Meta.Signed == nil || g.Meta.Signed.By != "A. Actuary" {
		t.Fatalf("signed period: %+v %v", g, err)
	}
	if err := g.Sign("B"); err == nil {
		t.Error("signed twice")
	}
	if _, err := g.Run(context.Background()); err == nil {
		t.Error("a signed period ran in place")
	}
	ver, err := f.Verify(context.Background(), "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if ver.Files < 4 || len(ver.Differ) != 0 {
		t.Errorf("verify %+v", ver)
	}
	// Another engine version: refused.
	f2 := open(t, setup, m)
	f2.o.Version = "9.9.9"
	if _, err := f2.Verify(context.Background(), "2026-01-31"); err == nil || !strings.Contains(err.Error(), "a re-run on a newer version is a new run, never the signed one") {
		t.Errorf("verify on another version: %v", err)
	}
	// A changed file in the signed folder: refused.
	write(t, filepath.Join(signed, RunLogFile), "edited\n")
	if _, err := f.Verify(context.Background(), "2026-01-31"); err == nil || !strings.Contains(err.Error(), "changed since sign-off") {
		t.Errorf("verify of an edited period: %v", err)
	}
	list, err := f.List()
	if err != nil || len(list) != 1 || list[0].State != StateSigned || list[0].Label != "2026 Q1" {
		t.Errorf("list %+v %v", list, err)
	}
}

// A model edited after New: the run reads the snapshot (results unchanged)
// and the period reports the change; Refresh takes it.
func TestModelEditedAfterNew(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	v := total(t, p.Dir)
	assumptions := filepath.Join(filepath.Dir(m.Projection), "term.yaml")
	raw, _ := os.ReadFile(assumptions)
	write(t, assumptions, strings.Replace(string(raw), "per_policy_annual: 60.00", "per_policy_annual: 90.00", 1))
	ch, err := p.InputsChanged()
	if err != nil {
		t.Fatal(err)
	}
	if len(ch) != 1 || ch[0].File != assumptions || ch[0].Now == "" {
		t.Errorf("changes %+v", ch)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if total(t, p.Dir) != v {
		t.Error("the run read the edited model, not the snapshot")
	}
	files, err := p.Files()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Refresh(files); err != nil {
		t.Fatal(err)
	}
	if ch, _ := p.InputsChanged(); len(ch) != 0 {
		t.Errorf("changes after refresh %+v", ch)
	}
	if err := p.Sign("x"); err == nil {
		t.Error("signed after a refresh without a run")
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if total(t, p.Dir) == v {
		t.Error("the refreshed run did not take the edit")
	}
}

// Sign-off waits for an open requirement; a node a gate turned off does
// not hold it.
func TestSignWaits(t *testing.T) {
	m, setup := fixture(t, testPlan+"  - {id: extra, kind: derived, fn: no_such_function, of: [base]}\n")
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) == 0 {
		t.Fatal("no open requirement")
	}
	if err := p.Sign("x"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("signed with an open requirement: %v", err)
	}
	// The run still wrote the rest.
	if total(t, p.Dir) == 0 {
		t.Error("no total")
	}

	gated := testPlan + `  - {id: small, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}}
  - {id: more, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.upward_test}, when: "not small"}
`
	m2, setup2 := fixture(t, gated)
	f2 := open(t, setup2, m2)
	p2, err := f2.New(m2, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err = p2.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := res.Report.Node("t/more"); !ok || n.State != rungraph.NotNeeded {
		t.Fatalf("t/more: %+v (open %v, failed %v)", n, res.Open, res.Failed)
	}
	if err := p2.Sign("x"); err != nil {
		t.Errorf("a gated-off node held sign-off: %v", err)
	}
}

// Sign-off interrupted after the rename: the list sees it; signing again
// completes it.
func TestInterruptedSign(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	afterRename = func() error { return errors.New("killed") }
	err = p.Sign("x")
	afterRename = nil
	if err == nil || err.Error() != "killed" {
		t.Fatalf("sign: %v", err)
	}
	list, err := f.List()
	if err != nil || len(list) != 1 || list[0].State != StateInterrupted || list[0].Note != "sign-off interrupted: sign again" {
		t.Fatalf("list %+v %v", list, err)
	}
	g, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Sign("x"); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.List(); len(list) != 1 || list[0].State != StateSigned {
		t.Errorf("list %+v", list)
	}
	if _, err := f.Verify(context.Background(), "2026-01-31"); err != nil {
		t.Error(err)
	}
}

// zipDir zips a folder's files, paths relative to it.
func zipDir(t *testing.T, dir, to string) {
	t.Helper()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	out.Close()
}

func unzip(t *testing.T, from, dir string) {
	t.Helper()
	zr, err := zip.OpenReader(from)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, filepath.FromSlash(f.Name)), string(raw))
	}
}

// A signed period zipped with its blobs and unzipped elsewhere verifies,
// with the model folder gone.
func TestZippedPeriodVerifies(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.Sign("x"); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	zipDir(t, p.Dir, filepath.Join(tmp, "period.zip"))
	zipDir(t, filepath.Join(f.StoreDir, "blobs"), filepath.Join(tmp, "blobs.zip"))
	if err := os.RemoveAll(filepath.Dir(filepath.Dir(m.Projection))); err != nil { // the model, its periods and its store
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	unzip(t, filepath.Join(tmp, "period.zip"), filepath.Join(elsewhere, "periods", "2026-01-31"))
	unzip(t, filepath.Join(tmp, "blobs.zip"), filepath.Join(elsewhere, "store", "blobs"))
	g, err := Open(reporting.Setup{Periods: filepath.Join(elsewhere, "periods")}, filepath.Join(elsewhere, "projection.yaml"), f.o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Verify(context.Background(), "2026-01-31"); err != nil {
		t.Fatal(err)
	}
}

func TestLabel(t *testing.T) {
	for _, c := range []struct{ date, ye, want string }{
		{"2026-09-30", "12-31", "2026 Q3"},
		{"2026-03-31", "12-31", "2026 Q1"},
		{"2026-12-31", "12-31", "2026 Q4"},
		{"2026-09-30", "03-31", "FY2027 Q2"},
		{"2026-03-31", "03-31", "FY2026 Q4"},
		{"2026-04-30", "03-31", "FY2027 Q1"},
		{"2026-06-30", "03-31", "FY2027 Q1"},
		{"2026-06-30", "06-30", "FY2026 Q4"},
		{"2026-07-31", "06-30", "FY2027 Q1"},
	} {
		d, _ := time.Parse(time.DateOnly, c.date)
		got, err := Label(d, c.ye)
		if err != nil || got != c.want {
			t.Errorf("Label(%s, %s) = %q, %v; want %q", c.date, c.ye, got, err, c.want)
		}
	}
}
