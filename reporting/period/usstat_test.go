package period

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// usStatFixture is testdata/reporting/us_stat in a temporary model folder
// (its store and closes are written there), the rest of testdata and the
// tables linked beside it as the fixture's paths read them.
func usStatFixture(t *testing.T) (Model, reporting.Setup, string) {
	t.Helper()
	dir := reportingFixture(t, "us_stat")
	proj := filepath.Join(dir, "projection.yaml")
	settings, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	return Model{Projection: proj, Nonforfeiture: "none", Financials: "none"}, setup, dir
}

// reportingFixture copies testdata/reporting/<name> into a temporary tree
// laid out as the repository is (its tables and the rest of testdata linked
// beside it, so the fixture's relative paths read), and returns the copy's
// folder.
func reportingFixture(t *testing.T, name string) string {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata", "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	dir := filepath.Join(root, "testdata/reporting", name)
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting", name))); err != nil {
		t.Fatal(err)
	}
	return dir
}

// lineReserves are a formula_reserve node's opening reserves by line.
func lineReserves(t *testing.T, dir, node string) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	name := strings.TrimPrefix(node[:strings.LastIndex(node, "/")], "us_stat/")
	for _, s := range nodeOut(t, dir, node).Scalars {
		if s.Name == name {
			out[s.Owner] += s.Value
		}
	}
	return out
}

// todays is each line's opening reserve as the projection gives it today
// (no reporting), on the records keep keeps (nil: every record).
func todays(t *testing.T, proj string, line string, keep func(*projection.ModelPoint) bool) float64 {
	t.Helper()
	return todaysTotal(t, proj, line, keep).OpeningReserve
}

// todaysTotal is the line's total as the projection gives it today (no
// reporting), on the records keep keeps (nil: every record).
func todaysTotal(t *testing.T, proj string, line string, keep func(*projection.ModelPoint) bool) *projection.Aggregate {
	t.Helper()
	m, err := runner.LoadModel(runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	r := runner.LineRun{Line: line}
	if keep != nil {
		r.Filter, r.FilterHash = keep, "test"
	}
	v, err := m.ProjectLine(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return v.Total()
}

func before(d string) func(*projection.ModelPoint) bool {
	cut, err := time.Parse(time.DateOnly, d)
	if err != nil {
		panic(err)
	}
	return func(mp *projection.ModelPoint) bool { return mp.IssueDate.Before(cut) }
}

// US2b §7.1, §7.2, §7.5: a US stat valuation over the us_stat fixture lines.
// Each line's legacy reserve is today's us_stat reserve of the line's
// records the rule table sends to legacy, exactly; an entity whose records
// are all legacy has the sum of its lines' as its reserve; a VM-20 record
// is the requirement naming VM-20's missing steps; a VM-22-row record with
// the transition left blank reads legacy, said once; the notice is on the
// results.
func TestUSStatLegacyEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	ctx := context.Background()
	model, setup, _ := usStatFixture(t)
	folder := open(t, setup, model)
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(ctx)
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	// us_legacy: every record legacy (the SPIA, FDA and FIA 2026 issues by
	// VM-22's transition, left blank).
	// Each line's reserve before reinsurance (OT2a: the legacy chapter's
	// reserve_pre; its reserve is after reinsurance, below).
	legacy, after := map[string]float64{}, map[string]float64{}
	for _, b := range []string{"preneed", "annuity", "life"} {
		for line, v := range lineReserves(t, p.Dir, "us_stat/legacy.reserve_pre/block="+b) {
			legacy[line] = v
		}
		for line, v := range lineReserves(t, p.Dir, "us_stat/legacy.reserve/block="+b) {
			after[line] = v
		}
	}
	// OT2a §1: the coinsured whole life line's credit is its 40% ceded
	// reserve at the valuation date, by hand, and its reserve after
	// reinsurance the reserve less it; a line with no treaty has no credit.
	credit := lineReserves(t, p.Dir, "us_stat/legacy.credit/block=life")
	wl := todaysTotal(t, model.Projection, "us_wl", before("2020-01-01"))
	if want := 0.40 * wl.OpeningReserve; !near(credit["us_wl"], want) || want <= 0 || !near(after["us_wl"], wl.OpeningReserve-want) {
		t.Errorf("us_wl: credit %v, want 40%% of %v = %v; after reinsurance %v", credit["us_wl"], wl.OpeningReserve, want, after["us_wl"])
	}
	for _, line := range []string{"us_preneed", "us_spia", "us_fda", "us_fia", "us_term", "us_endowment", "us_ul"} {
		if after[line] != legacy[line] {
			t.Errorf("%s (no treaty): after reinsurance %v, before %v", line, after[line], legacy[line])
		}
	}
	// The block's three balances: before, credit, after.
	lb := map[string]float64{}
	for _, n := range []string{"legacy_reserve", "legacy_reserve_pre", "legacy_credit"} {
		lb[n] = scalar(t, p.Dir, "us_stat/"+n+"/block=life")
	}
	if !near(lb["legacy_reserve_pre"], legacy["us_wl"]+legacy["us_term"]+legacy["us_endowment"]+legacy["us_ul"]) || !near(lb["legacy_credit"], credit["us_wl"]) ||
		!near(lb["legacy_reserve"], lb["legacy_reserve_pre"]-lb["legacy_credit"]) {
		t.Errorf("life block legacy balances %v, lines %v, credit %v", lb, legacy, credit)
	}
	for _, line := range []string{"us_preneed", "us_spia", "us_fda", "us_fia"} {
		want := todays(t, model.Projection, line, nil)
		if got, ok := legacy[line]; !ok || got != want || want == 0 {
			t.Errorf("%s: legacy reserve %v (%v), today's %v", line, got, ok, want)
		}
	}
	// us_life: legacy are the records before 2017 (2017-2019 too: VM-20's
	// early election left blank), the rest VM-20 (2020 on).
	for _, line := range []string{"us_wl", "us_term", "us_endowment", "us_ul"} {
		want := todays(t, model.Projection, line, before("2020-01-01"))
		if got := legacy[line]; got != want {
			t.Errorf("%s: legacy reserve %v, today's on the records before 2020 %v", line, got, want)
		}
	}
	preneed := scalar(t, p.Dir, "us_stat/reserve/block=preneed")
	annuity := scalar(t, p.Dir, "us_stat/reserve/block=annuity")
	if preneed != legacy["us_preneed"] || annuity != legacy["us_spia"]+legacy["us_fda"]+legacy["us_fia"] {
		t.Errorf("block reserves %v %v, lines %v", preneed, annuity, legacy)
	}
	if e := scalar(t, p.Dir, "us_stat/reserve_entity/entity=us_legacy"); e != preneed+annuity {
		t.Errorf("entity reserve %v, blocks %v + %v", e, preneed, annuity)
	}
	// OT2a §3: with no treaty, the reserve before reinsurance is the reserve.
	for _, b := range []string{"preneed", "annuity"} {
		if pre := scalar(t, p.Dir, "us_stat/reserve_pre/block="+b); pre != scalar(t, p.Dir, "us_stat/reserve/block="+b) {
			t.Errorf("block %s: before reinsurance %v", b, pre)
		}
	}
	if e := scalar(t, p.Dir, "us_stat/reserve_pre_entity/entity=us_legacy"); e != preneed+annuity {
		t.Errorf("entity reserve before reinsurance %v, blocks %v + %v", e, preneed, annuity)
	}
	// VM-20's records: the life block and its entity are not computed, a
	// requirement naming VM-20's missing steps; the legacy entity is not.
	req := readText(t, filepath.Join(p.Dir, "requirements.yaml"))
	for _, step := range []string{"vm20.npr", "vm20.dr", "vm20.sr"} {
		if !strings.Contains(req, step) {
			t.Errorf("requirements do not name %s:\n%s", step, req)
		}
	}
	if o := nodeOut(t, p.Dir, "us_stat/reserve/block=life"); !strings.Contains(o.NotComputed, "not computed") {
		t.Errorf("life block computed with VM-20 records: %+v", o)
	}
	if !strings.Contains(req, "are valued under legacy formula reserves: the entity has not elected VM-22 for 2026-2028 issues (left blank, the transition).") {
		t.Errorf("no transition line:\n%s", req)
	}
	if !strings.Contains(req, "us_spia issued 2026-01-01 to 2026-01-01") {
		t.Errorf("the transition line does not name the SPIA records:\n%s", req)
	}
	// The life block's starting assets are split between its two chapters
	// (§5; TestAssetSplit checks the shares); the others are not split.
	if o := nodeOut(t, p.Dir, "us_stat/asset_split/block=life"); len(o.Scalars) != 2 || math.Abs(o.Scalars[0].Value+o.Scalars[1].Value-1) > 1e-12 {
		t.Errorf("life block split %+v", o)
	}
	for _, b := range []string{"preneed", "annuity"} {
		if _, err := rungraph.ReadScalars(filepath.Join(p.Dir, ResultsFolder), "us_stat/asset_split/block="+b); err == nil {
			t.Errorf("block %s of one chapter's records is split", b)
		}
	}
	// The notice (P10) on the close's results and its requirements.
	const notice = yamlx.UnvettedNote
	for _, node := range []string{"us_stat/reserve_entity/entity=us_legacy", "us_stat/legacy.reserve/block=annuity", "us_stat/reserve/block=life"} {
		if !strings.Contains(strings.Join(nodeOut(t, p.Dir, node).Notes, "\n"), notice) {
			t.Errorf("%s: no unvetted notice", node)
		}
	}
	if !strings.Contains(req, notice) {
		t.Errorf("no unvetted notice in the requirements")
	}
}

// US2b §2.1, §7.2: with VM-22 elected early, the 2026 SPIA issues are VM-22's,
// a requirement in labels; with VM-20 elected early, the 2017-2019 life
// issues leave legacy.
func TestUSStatElections(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	ctx := context.Background()
	model, _, dir := usStatFixture(t)
	file := filepath.Join(dir, "valuations/us_stat.yaml")
	write(t, file, readText(t, file)+"settings:\n  elections: {entities: {us_legacy: [vm22_early], us_life: [vm20_early]}}\n"+
		"us_stat:\n  vm20:\n    subgroups:\n      - {name: pool, blocks: [life, annuity]}\n")
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(ctx)
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	req := readText(t, filepath.Join(p.Dir, "requirements.yaml"))
	if !strings.Contains(req, "records of us_spia issued 2026-01-01 to 2026-01-01 are not valued: VM-22 is not available in this version; these contracts are valued under the legacy method only if the entity elects the transition") {
		t.Errorf("no VM-22 requirement:\n%s", req)
	}
	if !strings.Contains(req, "Subgroup pool keeps the blocks of us_life: annuity is in us_legacy, so it is left out (a group lies within one entity).") {
		t.Errorf("no subgroup line:\n%s", req)
	}
	// The VM-20 categories are labels on VM-20's records (§3.2, §2.4).
	groups := readText(t, filepath.Join(p.Dir, "groups.csv"))
	for _, row := range []string{"vm20_category,us_ul,UL_SG_M45,ulsg", "vm20_category,us_ul,UL_SG_F40,ulsg", "vm20_category,us_term,T20_M40_C,term", "vm20_category,us_wl,WL_F40_C,all_other"} {
		if !strings.Contains(groups, row) {
			t.Errorf("groups.csv has no %s:\n%s", row, groups)
		}
	}
	if strings.Contains(groups, "UL_SG_M55_ZEROAV") {
		t.Errorf("a legacy record has a VM-20 category:\n%s", groups)
	}
	legacy := lineReserves(t, p.Dir, "us_stat/legacy.reserve/block=life")
	for _, line := range []string{"us_term", "us_ul"} {
		if want := todays(t, model.Projection, line, before("2017-01-01")); legacy[line] != want {
			t.Errorf("%s legacy %v, today's before 2017 %v", line, legacy[line], want)
		}
	}
}

// US2b §5.2 (kickback 1): a first close of a block of legacy and VM-20
// records signs. The asset split's opening reserves are missing on a first
// close; that is the declared fallback (the records' legacy reserve, said
// once in the information), never a requirement. VM-20's steps are not
// built, so the test runs the built-in as a plan folder (P10) whose VM-20
// chapter values its records on their own basis; the balances path is the
// period's own. The next close reads the openings the first one signed.
func TestUSStatMixedBlockFirstCloseSigns(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	ctx := context.Background()
	model, _, dir := usStatFixture(t)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(dir, "us_stat_plan")
	if err := os.CopyFS(pkg, os.DirFS(filepath.Join(repo, "regimes/us_stat"))); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(pkg, "vm20/plan.yaml"), `format_version: 1
regime: us_stat_vm20
label: VM-20
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: run, kind: run, per: block}
  - {id: reserve_pre, kind: derived, per: block, fn: formula_reserve, of: [run], args: {method: line}}
  - {id: reserve, kind: derived, per: block, fn: formula_reserve, of: [run], args: {method: line}}
  - {id: reserve_block, label: VM-20 reserve, kind: compose, per: block, level: block, fn: sum, of: [reserve]}
`)
	write(t, filepath.Join(dir, "valuations/us_stat.yaml"), "format_version: 1\nbasis: ../us_stat_plan\nhorizon_years: 15\ncloses: closes\nentities: [us_life]\n")
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(ctx)
	if err != nil || len(run.Failed) > 0 || len(run.Open) > 0 {
		t.Fatalf("first close: open %v failed %v %v\n%s", run.Open, run.Failed, err, readText(t, filepath.Join(p.Dir, "requirements.yaml")))
	}
	req := readText(t, filepath.Join(p.Dir, "requirements.yaml"))
	if !strings.Contains(req, "Block life has no opening statutory reserve of legacy formula reserves, VM-20 from a prior close: its contracts' legacy reserve stands in for the starting asset split.") {
		t.Errorf("no stand-in line:\n%s", req)
	}
	if strings.Contains(req, "import opening balances") {
		t.Errorf("the split's opening is a requirement:\n%s", req)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatalf("a first close of a mixed block does not sign: %v", err)
	}
	next, err := f.New(model, "2027-01-31", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	run, err = next.Run(ctx)
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("next close: %v %v", run.Failed, err)
	}
	o := nodeOut(t, next.Dir, "us_stat/asset_split/block=life")
	if notes := strings.Join(o.Notes, "\n"); strings.Contains(notes, "stands in") || len(o.Scalars) != 2 {
		t.Errorf("the next close's split does not read the signed openings: %+v", o)
	}
}

// PJ1b: a US stat valuation values its legacy records on the product's
// statutory_basis whatever the product's reserve_method says; the projection's
// own reserve follows reserve_method. us_preneed on pv_cash_flows keeps the
// legacy reserve of the fixture (us_stat), while the projection reserves it
// at the present value of its cash flows.
func TestUSStatLegacyReadsStatutoryBasis(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	ctx := context.Background()
	legacy := func(edit bool) (map[string]float64, Model) {
		model, setup, dir := usStatFixture(t)
		if edit {
			proj := filepath.Join(dir, "projection.yaml")
			text := readText(t, proj)
			const from = "assumptions: ../../us_stat/fixture_preneed.yaml\n    reserve_method: us_stat\n"
			if !strings.Contains(text, from) {
				t.Fatalf("the fixture's us_preneed line has moved:\n%s", text)
			}
			text = strings.Replace(text, from, "assumptions: ../../us_stat/fixture_preneed.yaml\n    reserve_method: pv_cash_flows\n", 1)
			if err := os.WriteFile(proj, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		p, err := open(t, setup, model).New(model, "2026-01-31", "")
		if err != nil {
			t.Fatal(err)
		}
		if run, err := p.Run(ctx); err != nil || len(run.Failed) > 0 {
			t.Fatalf("run %+v %v", run, err)
		}
		return lineReserves(t, p.Dir, "us_stat/legacy.reserve_pre/block=preneed"), model
	}
	base, baseModel := legacy(false)
	got, model := legacy(true)
	if got["us_preneed"] != base["us_preneed"] || base["us_preneed"] == 0 {
		t.Errorf("us_preneed legacy reserve on pv_cash_flows %v, on us_stat %v", got["us_preneed"], base["us_preneed"])
	}
	pv, stat := todays(t, model.Projection, "us_preneed", nil), todays(t, baseModel.Projection, "us_preneed", nil)
	if pv == stat || pv == 0 {
		t.Errorf("us_preneed projection reserve on pv_cash_flows %v, on us_stat %v: the projection does not follow reserve_method", pv, stat)
	}
}
