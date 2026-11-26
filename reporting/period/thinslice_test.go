package period

import (
	"context"
	"encoding/csv"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// thinSlice copies the thin slice fixture and the regime package into a
// scratch folder (the periods and the store are written beside the setup).
func thinSlice(t *testing.T) (Model, reporting.Setup, string) {
	t.Helper()
	root := t.TempDir()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(root, "regimes"), os.DirFS(filepath.Join(repo, "regimes"))); err != nil {
		t.Fatal(err)
	}
	m := filepath.Join(root, "testdata", "reporting", "thin_slice")
	if err := os.CopyFS(m, os.DirFS(filepath.Join(repo, "testdata", "reporting", "thin_slice"))); err != nil {
		t.Fatal(err)
	}
	copyFile(t, filepath.Join(repo, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"), filepath.Join(root, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"))
	proj := filepath.Join(m, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	return Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none",
		Files: map[string][]string{"market": {filepath.Join(m, "reporting", "market.yaml")}}}, setup, m
}

// independentBEL discounts the base run's net cash flow (the company
// aggregate_cashflows.csv a plain CLI run writes) at the snapshot curve plus
// the spread, month t at (1+s)^-(t/12) with s the spot of t months.
func independentBEL(t *testing.T, m Model, market string, spread float64) float64 {
	t.Helper()
	out := t.TempDir()
	if err := runPlain(t, m, out); err != nil {
		t.Fatal(err)
	}
	fh, err := os.Open(filepath.Join(out, "aggregate_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	rows, err := csv.NewReader(fh).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	cf := map[int]float64{}
	for _, r := range rows[1:] {
		if r[col["group"]] == "ALL" { // the company row repeats the lines
			continue
		}
		mo, err := yamlx.ParseFinite(r[col["month"]])
		if err != nil {
			t.Fatal(err)
		}
		v, err := yamlx.ParseFinite(r[col["net_cash_flow"]])
		if err != nil {
			t.Fatal(err)
		}
		cf[int(mo)] += v
	}
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	nc, err := snap.Curve("ebs_sa")
	if err != nil {
		t.Fatal(err)
	}
	spots, err := nc.SpotsTo(len(cf))
	if err != nil {
		t.Fatal(err)
	}
	pv := 0.0
	for mo := 1; mo <= len(cf); mo++ {
		pv += cf[mo] / math.Pow(1+spots[min(mo, len(spots)-1)]+spread, float64(mo)/12)
	}
	return pv
}

// runPlain is the CLI's run of the model, no reporting: its output folder.
func runPlain(t *testing.T, m Model, out string) error {
	t.Helper()
	return runner.Run(context.Background(), runner.Options{Projection: m.Projection, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: out, Log: io.Discard, Workers: 1})
}

func scalar(t *testing.T, dir, node string) float64 {
	t.Helper()
	return value(t, dir, node)
}

// expectedResults reads the fixture's expected-results file: "name: value".
func expectedResults(t *testing.T, m string) map[string]float64 {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(m, "expected.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, ln := range strings.Split(string(raw), "\n") {
		if ln = strings.TrimSpace(ln); ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		k, v, _ := strings.Cut(ln, ":")
		x, err := yamlx.ParseFinite(strings.TrimSpace(v))
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSpace(k)] = x
	}
	return out
}

// The thin slice: the EBS standard approach package, New → Run → Sign →
// Verify, then a second period that opens on the first's close.
func TestGenericPVLegacyStandardOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, m := thinSlice(t)
	// This is the explicit generic-default control, retaining the original
	// expected.yaml unchanged; the EBS boundary is tested separately below.
	planFile := filepath.Join(setup.Bases[0], "plan.yaml")
	var document map[string]any
	if err := yaml.Unmarshal([]byte(readText(t, planFile)), &document); err != nil {
		t.Fatal(err)
	}
	for _, value := range document["steps"].([]any) {
		step := value.(map[string]any)
		if args, ok := step["args"].(map[string]any); ok {
			delete(args, "cashflow_sign")
			delete(args, "path_timing")
		}
	}
	encoded, err := yaml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	write(t, planFile, string(encoded))
	f := open(t, setup, model)
	ctx := context.Background()

	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	// results/: each node's scalars.
	for _, n := range []string{"ebs/bel/block=general", "ebs/tp/block=general", "ebs/tp_entity/entity=company", "ebs/opening_tp/block=general"} {
		if o := nodeOut(t, p.Dir, n); len(o.Scalars) != 1 {
			t.Errorf("%s: %+v", n, o.Scalars)
		}
	}
	bel := scalar(t, p.Dir, "ebs/bel/block=general")
	tp := scalar(t, p.Dir, "ebs/tp/block=general")
	// BEL is an independent PV at the exact-equivalence monthly SA curve.
	want := independentBEL(t, model, model.Files["market"][0], 0)
	if math.Abs(bel-want) > 1e-6*math.Abs(want) || bel == 0 {
		t.Errorf("BEL %v, an independent PV %v", bel, want)
	}
	handRM := handRMFromFlows(t, reportResult(t, res.Report, "ebs/base_sa/block=general"), model, 0.06, 1000)
	rm := scalar(t, p.Dir, "ebs/rm_entity/entity=company")
	legacyNotes := strings.Join(nodeOut(t, p.Dir, "ebs/rm_entity/entity=company").Notes, "\n")
	for _, text := range []string{"CoC rate: 0.06", "ECR at valuation: 1000", "Run-off years:", "ModECR0:", "Sum of discount factors:", yamlx.UnvettedNote} {
		if !strings.Contains(legacyNotes, text) {
			t.Fatalf("generic legacy note lost %s: %s", text, legacyNotes)
		}
	}
	if math.Abs(rm-handRM) > 1e-12*math.Max(1, math.Abs(handRM)) {
		t.Fatalf("CoC RM %.17g != independent future-flow formula %.17g", rm, handRM)
	}
	t.Logf("floored SA hand RM %.17g, engine RM %.17g; hand TP %.17g, engine TP %.17g; frozen BEL %.17g", handRM, rm, bel+handRM, tp, bel)
	if tp != bel+scalar(t, p.Dir, "ebs/rm/block=general") || scalar(t, p.Dir, "ebs/tp_entity/entity=company") != tp {
		t.Errorf("TP %v, BEL %v", tp, bel)
	}
	if bits := math.Float64bits(bel); bits != 0x40f38e9fe19d5b50 {
		t.Fatalf("standard BEL moved from main: %.17g (bits %x)", bel, bits)
	}
	if o := scalar(t, p.Dir, "ebs/opening_tp/block=general"); o != 0 {
		t.Errorf("opening TP on a first period: %v", o)
	}
	exp := expectedResults(t, m)
	for name, got := range map[string]float64{"bel": bel, "tp": tp} {
		if w, ok := exp[name]; !ok || math.Abs(got-w) > 1e-9*math.Abs(w) {
			t.Errorf("%s %v, expected.yaml %v", name, got, w)
		}
	}
	// The base run is on the risk-free curve rolled forward on its own
	// forwards (EB2b §2; before, sa_curve held level, VB01_11c): the set's
	// node stored its two files as blobs. The lines read no scenario, so
	// BEL is the plain run's (expected.yaml was frozen from the run on the
	// model's own scenario), to 1e-9 relative above.
	set := nodeOut(t, p.Dir, "ebs/scenarios=market.forward.ebs_risk_free")
	var blobs int
	var notice bool
	for _, n := range set.Notes {
		if n == yamlx.UnvettedNote {
			notice = true
			continue
		}
		h, ok := strings.CutPrefix(n, "blob ")
		if !ok || !f.st.Has(store.Hash(h)) {
			t.Errorf("the scenario set's %s is not in the store", n)
		} else {
			blobs++
		}
	}
	if blobs != 2 || !notice {
		t.Errorf("scenario set must retain both blobs and unvetted notice: %v", set.Notes)
	}

	// requirements.yaml is empty.
	raw, err := os.ReadFile(filepath.Join(p.Dir, RequirementsFile))
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.TrimSpace(string(raw)); strings.Contains(s, "name:") || strings.Contains(s, "what:") {
		t.Errorf("requirements.yaml:\n%s", s)
	}
	// Sign, then Verify reproduces the period to the bit.
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	ver, err := f.Verify(ctx, "2026-01-31")
	if err != nil || len(ver.Differ) != 0 || ver.Files < 4 {
		t.Fatalf("verify %+v %v", ver, err)
	}

	// Three months later, on the first as prior: opening TP is its close.
	proj, err := os.ReadFile(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	write(t, model.Projection, strings.Replace(string(proj), "valuation_date: 2026-01-31", "valuation_date: 2026-04-30", 1))
	p2, err := f.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	res2, err := p2.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Open) == 0 || len(res2.Failed) != 0 {
		t.Fatalf("second period must leave RM unavailable: open %v failed %v", res2.Open, res2.Failed)
	}
	if bel2 := reportResult(t, res2.Report, "ebs/bel_entity/entity=company"); bel2.NotComputed != "" || len(bel2.Path) == 0 || bel2.Path[0] != bel2.Scalars[0].Value || bel2.Path[0] > 0 {
		t.Fatalf("second-period signed BEL/path: %+v", bel2)
	}
	if rm2 := reportResult(t, res2.Report, "ebs/rm_entity/entity=company"); rm2.NotComputed == "" || len(rm2.Scalars) > 0 {
		t.Fatalf("nonpositive denominator computed RM: %+v", rm2)
	}
	if !strings.Contains(readText(t, filepath.Join(p2.Dir, RequirementsFile)), "BEL at valuation must be positive") {
		t.Fatal("second-period unavailable RM absent from artifact")
	}
	if err := p2.Sign("tester"); err == nil {
		t.Fatal("signed unavailable second-period RM")
	}
	if o := scalar(t, p2.Dir, "ebs/opening_tp/block=general"); o != tp {
		t.Errorf("opening TP %v, the first period's close %v", o, tp)
	}
}

// The original unscaled term/whole-life portfolio is profitable under the
// liability outgo-minus-premium sign. Its BEL stays signed and visible even
// though the supplied-capital driver cannot value a nonpositive entity.
func TestEBSStandardOnly(t *testing.T) {
	model, setup, fixture := thinSlice(t)
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Failed) != 0 {
		t.Fatalf("%+v %v", run, err)
	}
	bel := reportResult(t, run.Report, "ebs/bel/block=general")
	want := -expectedResults(t, fixture)["bel"]
	if len(bel.Scalars) != 1 || math.Float64bits(bel.Scalars[0].Value) != math.Float64bits(want) || bel.Scalars[0].Value >= 0 {
		t.Fatalf("EBS sign/default control changed: %+v want %.17g", bel, want)
	}
	rm := reportResult(t, run.Report, "ebs/rm_entity/entity=company")
	if rm.NotComputed == "" || len(rm.Scalars) != 0 || len(run.Open) == 0 {
		t.Fatalf("nonpositive entity invented RM: %+v %+v", rm, run)
	}
	view, err := p.ReadResults(ReadbackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range view[0].Rows {
		if row.Step == "bel" && row.Level == "block" {
			found = true
			if row.Value == nil || *row.Value != want || !row.Computed {
				t.Fatalf("signed BEL hidden by unavailable RM: %+v", row)
			}
		}
	}
	if !found {
		t.Fatal("missing BEL readback")
	}
	action, err := p.SignAction()
	if err != nil || action.Available || action.Reason == "" {
		t.Fatalf("missing quiet unavailable action: %+v %v", action, err)
	}
	if err := p.Sign("tester"); err == nil {
		t.Fatal("signed unavailable RM")
	}
}
