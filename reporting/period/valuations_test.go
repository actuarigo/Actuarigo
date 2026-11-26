package period

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// ebsTwo is a copy of the EBS fixture with the two-entity fixture
// (testdata/reporting/ebs_two) laid over it, beside a copy of the program's
// regimes folder (for a plan-folder basis); it returns the model folder.
func ebsTwo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "regimes"), os.DirFS(filepath.Join(repo, "regimes"))); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "testdata/reporting/ebs")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting/ebs"))); err != nil {
		t.Fatal(err)
	}
	two := filepath.Join(repo, "testdata/reporting/ebs_two")
	err = filepath.WalkDir(two, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(two, path)
		copyFile(t, path, filepath.Join(dir, rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	copyFile(t, filepath.Join(repo, "tables/USA_Mortality/2015_preneed_basic_alb.csv"), filepath.Join(root, "tables/USA_Mortality/2015_preneed_basic_alb.csv"))
	return dir
}

// valuationsOf writes the model's projection file name listing the
// valuations given ("name: file" pairs, in order) and returns its model.
func valuationsOf(t *testing.T, dir, name string, valuations ...string) Model {
	t.Helper()
	raw := readText(t, filepath.Join(dir, "projection.yaml"))
	start := strings.Index(raw, "\nvaluations:") + 1
	end := strings.Index(raw, "\nstructure:") + 1
	if start == 0 || end <= start {
		t.Fatal("the fixture's projection has no valuations: list before structure:")
	}
	list := "valuations:\n"
	for _, v := range valuations {
		n, f, _ := strings.Cut(v, ": ")
		list += "  - {name: " + n + ", file: " + f + "}\n"
	}
	proj := write(t, filepath.Join(dir, name), raw[:start]+list+raw[end:])
	return Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml"),
		Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}
}

// folderOf opens the model's valuation named name.
func folderOf(t *testing.T, m Model, name string) *Folder {
	t.Helper()
	set, err := projection.LoadSettings(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, name)
	if err != nil {
		t.Fatal(err)
	}
	return open(t, setup, m)
}

// closeOf creates and runs a close; with signIt, signs it.
func closeOf(t *testing.T, f *Folder, m Model, date, prior string, signIt bool) (*Period, *RunResult) {
	t.Helper()
	p, err := f.New(m, date, prior)
	if err != nil {
		t.Fatalf("new %s %s: %v", f.setup.Name, date, err)
	}
	res := run(t, p)
	if signIt {
		sign(t, f, date)
		if p, err = f.Get(date); err != nil {
			t.Fatal(err)
		}
	}
	return p, res
}

func information(t *testing.T, p *Period) string {
	t.Helper()
	return readText(t, filepath.Join(p.Dir, RequirementsFile))
}

// balanceValues are a signed close's balances by entity, block and name,
// for the names given.
func balanceValues(t *testing.T, p *Period, names ...string) map[string]float64 {
	t.Helper()
	rows, err := ReadBalances(filepath.Join(p.Dir, BalancesFile))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, r := range rows {
		if slices.Contains(names, r.Name) {
			out[r.Entity+"/"+r.Block+"/"+r.Name] = r.Value
		}
	}
	return out
}

// EB2a §7.1: two valuations, one per entity, give each entity's BEL, lapse
// cost, risk margin and technical provisions exactly as one valuation
// listing both entities does.
func TestValuationsOnePerEntity(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	dir := ebsTwo(t)
	two := valuationsOf(t, dir, "projection.yaml", "reinsurer_a_ebs: reporting/re.yaml", "company_b_ebs: reporting/life.yaml")
	both := valuationsOf(t, dir, "projection_both.yaml", "both_ebs: reporting/both.yaml")
	names := []string{"bel", "lapc", "rm", "tp"}
	whole, _ := closeOf(t, folderOf(t, both, "both_ebs"), both, "2026-01-31", "", true)
	want := balanceValues(t, whole, names...)
	got := map[string]float64{}
	for _, name := range []string{"reinsurer_a_ebs", "company_b_ebs"} {
		p, _ := closeOf(t, folderOf(t, two, name), two, "2026-01-31", "", true)
		for k, v := range balanceValues(t, p, names...) {
			if _, twice := got[k]; twice {
				t.Errorf("%s: written by both valuations", k)
			}
			got[k] = v
		}
	}
	if len(want) == 0 || len(got) != len(want) {
		t.Fatalf("one valuation %v\ntwo valuations %v", want, got)
	}
	entities := map[string]bool{}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %v by entity, %v from one valuation", k, got[k], v)
		}
		entities[strings.Split(k, "/")[0]] = true
	}
	if !entities["reinsurer_a"] || !entities["company_b"] {
		t.Errorf("the control values only %v", entities)
	}
}

// signedHashes are the SIGNED hashes of a folder's closes.
func signedHashes(t *testing.T, f *Folder) map[string]string {
	t.Helper()
	list, err := f.List()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range list {
		h, err := readSigned(s.Dir)
		if err != nil {
			t.Fatal(err)
		}
		out[s.Date] = h
	}
	return out
}

// EB2a §7.2 and §7.3: each valuation's chain is its own, and retention sees
// every valuation's closes.
func TestValuationsCloseSeparately(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	dir := ebsTwo(t)
	m := valuationsOf(t, dir, "projection.yaml", "reinsurer_a_ebs: reporting/re.yaml", "company_b_ebs: reporting/life.yaml")
	a, b := folderOf(t, m, "reinsurer_a_ebs"), folderOf(t, m, "company_b_ebs")
	if a.StoreDir != b.StoreDir || a.StoreDir != filepath.Join(dir, "store") || a.Dir == b.Dir {
		t.Fatalf("stores %s %s, closes %s %s", a.StoreDir, b.StoreDir, a.Dir, b.Dir)
	}
	closeOf(t, a, m, "2026-01-31", "", true)
	closeOf(t, b, m, "2026-01-31", "", true)
	// B's April reads a curves file lacking the curve its standard BEL
	// discounts at: a requirement outstanding.
	bad := filepath.Join(dir, "reporting/market_without_sa.yaml")
	write(t, bad, strings.Replace(readText(t, filepath.Join(dir, "reporting/market.yaml")), "  - name: sa\n", "  - name: not_sa\n", 1))
	mb := m
	mb.Files = map[string][]string{"market": {bad}}
	pb, err := b.New(mb, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	res, err := pb.Run(context.Background())
	if err != nil || len(res.Open) == 0 {
		t.Fatalf("B's April has no requirement outstanding: %+v %v", res, err)
	}
	// A's April signs while B's is open.
	closeOf(t, a, m, "2026-04-30", "2026-01-31", true)
	// Retention after A's sign-off kept what B's open close references: its
	// re-run projects no line.
	before := runner.EngineRuns()
	if _, err := pb.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := runner.EngineRuns() - before; n != 0 {
		t.Errorf("B's open close projected %d lines again after A signed", n)
	}
	// Re-opening B's January leaves A's closes as they were.
	hashes := signedHashes(t, a)
	if _, err := b.Reopen("2026-01-31", "a test of separate chains"); err != nil {
		t.Fatal(err)
	}
	if got := signedHashes(t, a); len(got) != 2 || got["2026-01-31"] != hashes["2026-01-31"] || got["2026-04-30"] != hashes["2026-04-30"] {
		t.Fatalf("A's closes moved when B's was re-opened: %v, then %v", hashes, got)
	}
	// A's July runs on A's signed April; B's April is still open.
	if _, err := a.New(m, "2026-07-31", "2026-04-30"); err != nil {
		t.Fatal(err)
	}
	pa, err := a.Get("2026-07-31")
	if err != nil {
		t.Fatal(err)
	}
	run(t, pa)
	if pa.Meta.PriorSigned != hashes["2026-04-30"] {
		t.Errorf("A's July opened on %q, want A's April %q", pa.Meta.PriorSigned, hashes["2026-04-30"])
	}
	if pb, err = b.Get("2026-04-30"); err != nil || !pb.Open() {
		t.Fatalf("B's April: %v %v", pb, err)
	}
	ia, err := Scan(a.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ia.Periods {
		if e.State == StateNeedsRerun {
			t.Errorf("A's %s needs a re-run after B's re-open", e.Date)
		}
	}
}

// EB2a §7.3: retention gathers every valuation's closes. A close of another
// basis (a plan folder of the same steps, P10) on the same entity shares
// the line projections; while it is open, signing the other valuation's
// next close sweeps none of them.
func TestValuationsRetentionSeesEveryValuation(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	dir := ebsTwo(t)
	write(t, filepath.Join(dir, "reporting/re_folder.yaml"), strings.Replace(strings.Replace(readText(t, filepath.Join(dir, "reporting/re.yaml")),
		"basis: ebs\n", "basis: ../../../../regimes/ebs\n", 1), "closes: re_closes\n", "closes: folder_closes\n", 1))
	m := valuationsOf(t, dir, "projection.yaml", "reinsurer_a_ebs: reporting/re.yaml", "re_folder: reporting/re_folder.yaml")
	a, b := folderOf(t, m, "reinsurer_a_ebs"), folderOf(t, m, "re_folder")
	closeOf(t, a, m, "2026-01-31", "", true)
	shared := periodKeys(t, filepath.Join(a.Dir, "2026-01-31"))
	pb, _ := closeOf(t, b, m, "2026-01-31", "", false)
	common := 0
	for k := range periodKeys(t, pb.Dir) {
		if shared[k] {
			common++
		}
	}
	if common == 0 {
		t.Fatal("the two valuations share no stored result")
	}
	// A's April makes A's January an older signed close: retention keeps
	// what B's open January references.
	closeOf(t, a, m, "2026-04-30", "2026-01-31", true)
	before := runner.EngineRuns()
	run(t, pb)
	if n := runner.EngineRuns() - before; n != 0 {
		t.Errorf("B's open close projected %d lines again: retention swept what it references", n)
	}
}

// EB2a §7.4: a valuation's horizon is its own and its date is the close's.
func TestValuationOwnDateAndHorizon(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	dir := ebsTwo(t)
	write(t, filepath.Join(dir, "reporting/life30.yaml"), strings.Replace(strings.Replace(readText(t, filepath.Join(dir, "reporting/life.yaml")),
		"horizon_years: 15\n", "horizon_years: 30\n", 1), "closes: life_closes\n", "closes: life30_closes\n", 1))
	m15 := valuationsOf(t, dir, "projection.yaml", "company_b_ebs: reporting/life.yaml")
	m30 := valuationsOf(t, dir, "projection_30.yaml", "life30: reporting/life30.yaml")
	p15, _ := closeOf(t, folderOf(t, m15, "company_b_ebs"), m15, "2026-01-31", "", false)
	p30, _ := closeOf(t, folderOf(t, m30, "life30"), m30, "2026-01-31", "", false)
	k15, k30 := lcfKeys(t, p15), lcfKeys(t, p30)
	if len(k15) == 0 || len(k15) != len(k30) {
		t.Fatalf("LCF keys %v %v", k15, k30)
	}
	for line, k := range k15 {
		if k30[line] == "" || k30[line] == k {
			t.Errorf("%s: the same stored key at horizons 15 and 30", line)
		}
	}
	if n15, n30 := pathYears(t, p15, "ebs/bel_sa/block=general"), pathYears(t, p30, "ebs/bel_sa/block=general"); n30 <= n15 || n15 == 0 {
		t.Errorf("the 30-year cash flow has %d years, the 15-year %d", n30, n15)
	}
	if strings.Contains(information(t, p15), "own valuation date") {
		t.Error("a close on the model's own date says the dates differ")
	}
	// A close a quarter after the model file's date runs, and says so once.
	pa, _ := closeOf(t, folderOf(t, m15, "company_b_ebs"), m15, "2026-04-30", "", false)
	line := "The model's own valuation date is 31 Jan 2026; this close values its in-force and holdings files at 30 Apr 2026."
	if got := information(t, pa); strings.Count(got, line) != 1 {
		t.Errorf("the date line said %d times:\n%s", strings.Count(got, line), got)
	}
	if pa.Meta.Label != "2026 Q2" {
		t.Errorf("label %q, want the close's quarter", pa.Meta.Label)
	}
}

// lcfKeys are a close's LCF nodes' keys by line node.
func lcfKeys(t *testing.T, p *Period) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(p.Dir, ResultsFolder, "*lcf*.scalars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		if m := keyLine.FindStringSubmatch(readText(t, f)); m != nil {
			out[filepath.Base(f)] = m[1]
		}
	}
	return out
}

// pathYears are the years of a node's annual path (its BEL's, valued to
// the horizon).
func pathYears(t *testing.T, p *Period, node string) int {
	t.Helper()
	path, err := rungraph.ReadPath(filepath.Join(p.Dir, ResultsFolder), node)
	if err != nil {
		t.Fatal(err)
	}
	return len(path)
}

// EB2a §7.5: per-close values by date, carried and kept.
func TestValuationCarriedValues(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	dir := ebsTwo(t)
	m := valuationsOf(t, dir, "projection.yaml", "company_b_ebs: reporting/life.yaml")
	f := folderOf(t, m, "company_b_ebs")
	jan, _ := closeOf(t, f, m, "2026-01-31", "", true)
	if strings.Contains(information(t, jan), "carried") {
		t.Errorf("January reads its own entry:\n%s", information(t, jan))
	}
	apr, _ := closeOf(t, f, m, "2026-04-30", "2026-01-31", true)
	if got := information(t, apr); !strings.Contains(got, "Modified ECR carried from 31 Jan 2026.") {
		t.Errorf("April's information:\n%s", got)
	}
	if !strings.Contains(readText(t, filepath.Join(dir, "reporting/life.yaml")), "2026-04-30:") {
		t.Error("April's curves file is not recorded in its at_close entry")
	}
	rm := balanceValues(t, apr, "rm")
	// A December ECR typed after April signed: April keeps what it was
	// signed with.
	life := filepath.Join(dir, "reporting/life.yaml")
	write(t, life, strings.Replace(readText(t, life), "  2026-04-30:\n", "  2026-04-30:\n    ecr: {entities: {company_b: 9000}}\n", 1))
	if _, err := f.Verify(context.Background(), "2026-04-30"); err != nil {
		t.Fatalf("the signed close no longer verifies: %v", err)
	}
	if again := balanceValues(t, apr, "rm"); len(again) == 0 || again["company_b//rm"] != rm["company_b//rm"] {
		t.Errorf("signed numbers moved: %v, then %v", rm, again)
	}
	// July reads April's entry.
	jul, _ := closeOf(t, f, m, "2026-07-31", "2026-04-30", false)
	if got := information(t, jul); !strings.Contains(got, "Modified ECR carried from 30 Apr 2026.") {
		t.Errorf("July's information:\n%s", got)
	}
	set, err := projection.LoadSettings(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "company_b_ebs")
	if err != nil {
		t.Fatal(err)
	}
	plans, err := compile.LoadPlans(setup, compile.StoreBuiltins(f.StoreDir))
	if err != nil {
		t.Fatal(err)
	}
	at, _, err := compile.ForClose(setup, plans, "2026-07-31")
	if err != nil || at.Settings["ebs"]["ecr"] == nil {
		t.Fatalf("July's ECR: %v %v", at.Settings, err)
	}
}

// EB2a §7.6: an entity listed by two valuations on one basis belongs to the
// first; the second leaves it out and says so; swapping the model's order
// swaps which.
func TestValuationEntityListedTwice(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	dir := ebsTwo(t)
	all := filepath.Join(dir, "reporting/all.yaml")
	write(t, all, strings.Replace(readText(t, filepath.Join(dir, "reporting/both.yaml")), "closes: both_closes\n", "closes: all_closes\n", 1))
	line := "company_b is valued under Bermuda EBS by Company B EBS, so it is left out here."
	for _, order := range [][]string{{"company_b_ebs: reporting/life.yaml", "all_ebs: reporting/all.yaml"}, {"all_ebs: reporting/all.yaml", "company_b_ebs: reporting/life.yaml"}} {
		m := valuationsOf(t, dir, "projection.yaml", order...)
		date := map[bool]string{true: "2026-01-31", false: "2026-04-30"}[strings.HasPrefix(order[0], "company_b")]
		lifeFirst := date == "2026-01-31"
		pl, _ := closeOf(t, folderOf(t, m, "company_b_ebs"), m, date, "", false)
		pa, _ := closeOf(t, folderOf(t, m, "all_ebs"), m, date, "", false)
		lifeInfo, allInfo := information(t, pl), information(t, pa)
		lifeBlocks, allBlocks := blocksIn(t, pl), blocksIn(t, pa)
		if lifeFirst {
			if !strings.Contains(allInfo, line) || strings.Count(allInfo, line) != 1 || allBlocks["general"] || !allBlocks["deal_7"] || !lifeBlocks["general"] {
				t.Errorf("life first: all's information\n%s\nblocks all %v life %v", allInfo, allBlocks, lifeBlocks)
			}
			continue
		}
		want := "company_b is valued under Bermuda EBS by All EBS, so it is left out here; this valuation values no entity, so nothing runs."
		if !strings.Contains(lifeInfo, want) || len(lifeBlocks) != 0 || !allBlocks["general"] || !allBlocks["deal_7"] {
			t.Errorf("all first: life's information\n%s\nblocks all %v life %v", lifeInfo, allBlocks, lifeBlocks)
		}
	}
}

// TestValuationLabel: a valuation named after a built-in basis, on that
// basis or on one not known yet, is the basis's label; any other name its
// words capitalised, the regime's word in capitals.
func TestValuationLabel(t *testing.T) {
	for _, c := range []struct{ name, regime, want string }{
		{"us_stat", "us_stat", "US statutory"},
		{"us_stat", "", "US statutory"},
		{"ebs", "ebs", "Bermuda EBS"},
		{"bermuda_ebs", "ebs", "Bermuda EBS"},
		{"reinsurer_a_ebs", "ebs", "Reinsurer A EBS"},
		{"us_stat", "ebs", "Us Stat"},
		{"us_new", "us_stat", "Us New"},
	} {
		if got := ValuationLabel(c.name, c.regime); got != c.want {
			t.Errorf("ValuationLabel(%q, %q) = %q, want %q", c.name, c.regime, got, c.want)
		}
	}
}

// blocksIn are the blocks a close's results value.
func blocksIn(t *testing.T, p *Period) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(p.Dir, ResultsFolder, "*block-*.scalars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".scalars.yaml")
		for _, part := range strings.Split(name, "__") {
			if b, ok := strings.CutPrefix(part, "block-"); ok {
				out[b] = true
			}
		}
	}
	return out
}
