package period

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// noWork fails when the period's work/ folder is left.
func noWork(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, WorkFolder)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("work/ left in %s: %v", dir, err)
	}
}

// inputOf is the period's input of a role whose file ends in suffix.
func inputOf(t *testing.T, p *Period, role, suffix string) Input {
	t.Helper()
	in, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range in {
		if r.Role == role && strings.HasSuffix(r.File, suffix) {
			return r
		}
	}
	t.Fatalf("no %s input %s in %+v", role, suffix, in)
	return Input{}
}

// A corrupted blob fails the run, naming it; the failed run leaves no
// work/, and the blob in the store is never a work file (copies only).
func TestCorruptedBlobFailsRun(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	table := inputOf(t, p, "table", ".csv")
	blob := f.st.Path(table.Hash)
	raw, err := os.ReadFile(blob)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blob, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, blob, strings.Replace(string(raw), "0.", "9.", 1))
	_, err = p.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), string(table.Hash)) || !strings.Contains(err.Error(), "corrupted") {
		t.Fatalf("a run on a corrupted blob: %v", err)
	}
	noWork(t, p.Dir)
}

// runOnly is a plan of run steps only: Verify has nothing derived to
// compare, so the LCF and run nodes' own outputs must carry the numbers.
const runOnly = `format_version: 1
regime: t
steps:
  - {id: base, kind: run}
`

// A signed period whose scratch re-run projects other numbers under the
// same node keys (a result altered in the re-run) fails Verify, naming the
// node: the LCF and run nodes write their lines' scalars and digests.
func TestVerifyComparesProjectedNumbers(t *testing.T) {
	m, setup := fixture(t, runOnly)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	if err := p.Sign("x"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Verify(context.Background(), "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	// The scratch re-run's projection altered in its last bits, its node
	// keys unchanged: only the projected numbers differ.
	alterLine = func(v *runner.LineValue) {
		if t := v.Total(); t != nil && len(t.DeathBenefits) > 1 {
			t.DeathBenefits[1] = math.Nextafter(t.DeathBenefits[1], math.Inf(1))
		}
	}
	defer func() { alterLine = nil }()
	_, err = f.Verify(context.Background(), "2026-01-31")
	if err == nil || !strings.Contains(err.Error(), "does not reproduce") || !strings.Contains(err.Error(), "node t/base") {
		t.Fatalf("verify of a re-run on other numbers: %v", err)
	}
}

// A plan path key naming a file outside the package folder: the file is
// snapshotted (role plan) and the run reads it from the snapshot; named
// by an absolute path, New refuses the model.
func TestPlanFileOutsidePackage(t *testing.T) {
	plan := strings.Replace(testPlan, "{id: market, kind: snapshot, source: market}", "{id: market, kind: snapshot, source: market, overlay: ../../shared/overlay.yaml}", 1)
	m, setup := fixture(t, plan)
	overlay := write(t, filepath.Join(filepath.Dir(m.Projection), "shared", "overlay.yaml"), "format_version: 1\n")
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if in := inputOf(t, p, RolePlan, "overlay.yaml"); in.File != overlay {
		t.Errorf("overlay snapshotted as %+v", in)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	noWork(t, p.Dir)

	abs := strings.Replace(testPlan, "{id: market, kind: snapshot, source: market}", "{id: market, kind: snapshot, source: market, overlay: "+overlay+"}", 1)
	m2, setup2 := fixture(t, abs)
	write(t, filepath.Join(filepath.Dir(m2.Projection), "shared", "overlay.yaml"), "format_version: 1\n")
	write(t, overlay, "format_version: 1\n")
	f2 := open(t, setup2, m2)
	if _, err := f2.New(m2, "2026-01-31", ""); err == nil || !strings.Contains(err.Error(), "outside the period's snapshot") {
		t.Errorf("a plan naming a file by an absolute path: %v", err)
	}
}

// A model naming an input by an absolute path is refused at New and at
// Refresh, with Run's message.
func TestAbsolutePathRefusedAtNew(t *testing.T) {
	m, setup := fixture(t, testPlan)
	dir := filepath.Dir(m.Projection)
	raw, err := os.ReadFile(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	relative := string(raw)
	absolute := strings.Replace(relative, "assumptions: term.yaml", "assumptions: "+filepath.Join(dir, "term.yaml"), 1)
	write(t, m.Projection, absolute)
	f := open(t, setup, m)
	const msg = "from outside the period's snapshot: it is named by an absolute path"
	if _, err := f.New(m, "2026-01-31", ""); err == nil || !strings.Contains(err.Error(), msg) {
		t.Errorf("New on a model naming a file by an absolute path: %v", err)
	}
	if _, err := os.Stat(f.openDir("2026-01-31")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused New left its folder: %v", err)
	}
	write(t, m.Projection, relative)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	write(t, m.Projection, absolute)
	files, err := p.Files()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Refresh(files); err == nil || !strings.Contains(err.Error(), msg) {
		t.Errorf("Refresh on a model naming a file by an absolute path: %v", err)
	}
}

// The monthly tier is a cache: retention after signing a later period may
// prune an older signed period's monthly detail, and it still verifies.
func TestRetentionKeepsOlderPeriodVerifiable(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The monthly tier as a node would write it (none does yet).
	monthly := filepath.Join(p.Dir, ResultsFolder, "t__base.monthly.csv.gz")
	write(t, monthly, "monthly detail\n")
	if err := p.Sign("x"); err != nil {
		t.Fatal(err)
	}
	monthly = filepath.Join(p.Dir, ResultsFolder, "t__base.monthly.csv.gz")
	if _, err := f.Verify(context.Background(), "2026-01-31"); err != nil {
		t.Fatal(err)
	}

	// The next quarter: the same model a period later, signed; retention
	// runs after it.
	raw, _ := os.ReadFile(m.Projection)
	write(t, m.Projection, strings.Replace(string(raw), "valuation_date: 2026-01-31", "valuation_date: 2026-04-30", 1))
	q, err := f.New(m, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if q.Meta.PriorSigned == "" {
		t.Error("no prior_signed")
	}
	if _, err := q.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := q.Sign("x"); err != nil {
		t.Fatal(err)
	}
	// Retention pruned the older period's monthly file, leaving a marker.
	if _, err := os.Stat(monthly); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("retention kept %s: %v", monthly, err)
	}
	if _, err := os.Stat(strings.TrimSuffix(monthly, ".csv.gz") + ".removed"); err != nil {
		t.Errorf("no retention marker: %v", err)
	}
	if _, err := f.Verify(context.Background(), "2026-01-31"); err != nil {
		t.Errorf("the older signed period after retention: %v", err)
	}
	if _, err := f.Verify(context.Background(), "2026-04-30"); err != nil {
		t.Error(err)
	}
}

// A model with no structure (the runner's default entity) or no entities:
// the label is the calendar year's quarter.
func TestLabelWithoutEntities(t *testing.T) {
	m, setup := fixture(t, testPlan)
	raw, _ := os.ReadFile(m.Projection)
	write(t, m.Projection, strings.Replace(string(raw), "structure: {entities: entities.yaml}\n", "", 1))
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Meta.Label != "2026 Q1" {
		t.Errorf("label %q entities %v", p.Meta.Label, p.Meta.Entities)
	}
	var meta File
	meta.apply(&snapshot{label: "2026 Q1", labels: map[string]string{}})
	if meta.Label != "2026 Q1" || len(meta.Entities) != 0 {
		t.Errorf("no entities: label %q", meta.Label)
	}
	g, err := f.Get("2026-01-31")
	if err != nil || g.Meta.Label != "2026 Q1" {
		t.Errorf("period.yaml label: %+v %v", g, err)
	}
}

// A crashed sign-off that left an open period's period.yaml saying signed:
// the next run clears it.
func TestRunClearsCrashedSignature(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	p.Meta.Signed = &Signature{At: time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC).Format(time.RFC3339), By: "x"}
	if err := p.writeMeta(); err != nil {
		t.Fatal(err)
	}
	g, err := f.Get("2026-01-31")
	if err != nil || g.Meta.Signed == nil {
		t.Fatalf("set-up: %+v %v", g, err)
	}
	if _, err := g.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	h, err := f.Get("2026-01-31")
	if err != nil || h.Meta.Signed != nil {
		t.Errorf("after the run: %+v %v", h.Meta, err)
	}
}

// An absolute mapping reference must follow the table into the snapshot.
// Removing the original after New cannot change what the close reads.
func TestAbsoluteMappingTableSnapshot(t *testing.T) {
	m, setup := fixture(t, testPlan)
	dir := filepath.Dir(m.Projection)
	const amounts = "plan_code,value\nT10,200000\nT20,200000\nT2065,200000\nT30,200000\nT65,200000\nTDEC,200000\n"
	table := write(t, filepath.Join(dir, "face amounts.csv"), amounts)
	layout := filepath.Join(dir, "inforce", "layout.yaml")
	raw, err := os.ReadFile(layout)
	if err != nil {
		t.Fatal(err)
	}
	write(t, layout, strings.Replace(string(raw), "{column: face}", "{from_table: '"+table+"'}", 1))
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	inputOf(t, p, "table", "face amounts.csv")
	if err := os.Remove(table); err != nil {
		t.Fatal(err)
	}
	run := func() float64 {
		t.Helper()
		res, err := p.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Open) != 0 || len(res.Failed) != 0 {
			t.Fatalf("open %v failed %v", res.Open, res.Failed)
		}
		return total(t, p.Dir)
	}
	before := run()
	write(t, table, strings.ReplaceAll(amounts, "200000", "300000"))
	if got := run(); got != before {
		t.Fatalf("live edit moved the snapshot total from %g to %g", before, got)
	}
	files, err := p.Files()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Refresh(files); err != nil {
		t.Fatal(err)
	}
	after := run()
	if after == before {
		t.Fatal("refresh missed the edit to the absolute table")
	}
	t.Logf("snapshot total before and after refresh: %g -> %g", before, after)
}
