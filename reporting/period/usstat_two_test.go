package period

import (
	"context"
	"encoding/csv"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
)

// The US5 acceptance fixture (testdata/reporting/us_stat_two_entities): two
// legal entities, each its own US stat valuation. Entity a: a term block of
// legacy (2015) and VM-20 (2021) issues on one segment, ceded YRT; a ULSG
// block; a whole life block; one SR aggregation subgroup joining the ULSG
// and whole life blocks; horizon 60 years. Entity b (jurisdiction NY, a
// label): a term block of 2022 issues; horizon 50 years. Every election
// blank. Nothing the program supplies is typed.
//
// A VM-20 close of this fixture finishes and signs as built: the collar's
// search starts from the segment's assets as held and reads a trial whose
// assets run out as too few (US4 open question 13, answered). The first
// closes are tested as built; the tests of several closes (the timetables
// here, the analysis of change) run on a copy at a 3-year horizon
// (shortened, below), every election still blank.

const usNotice = yamlx.UnvettedNote

// twoEntities is the fixture in a temporary model folder (the rest of
// testdata and the tables linked beside it, as its paths read them); it
// returns the model and the fixture's folder.
func twoEntities(t *testing.T) (Model, string) {
	t.Helper()
	return twoEntitiesIn(t, t.TempDir())
}

// twoEntitiesIn is twoEntities in the empty folder root.
func twoEntitiesIn(t *testing.T, root string) (Model, string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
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
	for _, d := range []string{"ebs", "vm20"} {
		if err := os.Symlink(filepath.Join(repo, "testdata/reporting", d), filepath.Join(root, "testdata/reporting", d)); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata/reporting/us_stat_two_entities")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting/us_stat_two_entities"))); err != nil {
		t.Fatal(err)
	}
	return Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}, dir
}

// shortened names each entity's shortened valuation file in the model's
// valuations: list (a/shortened.yaml, b/shortened.yaml, each extending its
// valuation.yaml): a 3-year horizon and nothing else, every election
// blank, so that a test of several closes, re-runs and verifications stays
// inside the test suite's time limit (at 60 and 50 years one such test
// runs past ten minutes).
func shortened(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, "projection.yaml")
	raw := readText(t, path)
	for _, e := range []string{"a", "b"} {
		if !strings.Contains(raw, "file: "+e+"/valuation.yaml}") {
			t.Fatalf("the fixture's projection does not list %s/valuation.yaml", e)
		}
		raw = strings.Replace(raw, "file: "+e+"/valuation.yaml}", "file: "+e+"/shortened.yaml}", 1)
	}
	write(t, path, raw)
}

// firstClose creates and runs a valuation's first close.
func firstClose(t *testing.T, m Model, name string) (*Folder, *Period, *RunResult) {
	t.Helper()
	f := folderOf(t, m, name)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil || len(res.Failed) > 0 {
		t.Fatalf("%s: failed %v %v", name, res.Failed, err)
	}
	return f, p, res
}

// informationLines are the close's information: lines, as written.
func informationLines(t *testing.T, p *Period) []string {
	t.Helper()
	raw := readText(t, filepath.Join(p.Dir, RequirementsFile))
	_, rest, ok := strings.Cut(raw, "\ninformation:\n")
	if !ok {
		return nil
	}
	var out []string
	for _, ln := range strings.Split(rest, "\n") {
		s, isItem := strings.CutPrefix(ln, "- ")
		if !isItem {
			break
		}
		if u, err := strconv.Unquote(s); err == nil {
			s = u
		}
		out = append(out, s)
	}
	return out
}

// readNode is a node's result file, or the error reading it.
func readNode(dir, node string) (*rungraph.NodeOutput, error) {
	return rungraph.ReadScalars(filepath.Join(dir, ResultsFolder), node)
}

// groupsOf are each valuation's exclusion test groups (blank: each
// category within each block).
var groupsOf = map[string][]string{"a_stat": {"a_term/term", "a_ulsg/ulsg", "a_wl/all_other"}, "b_stat": {"b_term/term"}}

// gatedSteps are the VM-20 chapter's steps a gate decides, per group.
var gatedSteps = []string{"dr", "dr_alt", "dr_max", "sr", "sr_alt", "sr_max", "dr_gross", "dr_alt_gross", "dr_max_gross", "sr_gross", "sr_alt_gross", "sr_max_gross"}

// gateDecisions checks §2.4: for every group and every gated step, the
// close's results hold the gate's decision: the step ran (it has a value),
// was not needed (requirements.yaml's not_needed names it with its gate's
// reason; a block's part, or a subgroup pool's share, counts for its
// group) or is undecided (an open requirement names it with the reason);
// and each group's exclusion tests hold their result or a reason.
func gateDecisions(t *testing.T, p *Period, name string) {
	t.Helper()
	req := readText(t, filepath.Join(p.Dir, RequirementsFile))
	for _, g := range groupsOf[name] {
		for _, s := range gatedSteps {
			node := "us_stat/vm20." + s + "/unit=" + g
			o, err := readNode(p.Dir, node)
			ran := err == nil && o.NotComputed == "" && len(o.Scalars) > 0
			listed := strings.Contains(req, node+": gate: ") || strings.Contains(req, node+"/block=") && strings.Contains(req, "gate: ") ||
				strings.Contains(req, node+"/pool=") && strings.Contains(req, "gate: ") ||
				strings.Contains(req, node+",") || strings.Contains(req, node+")")
			if !ran && !listed {
				t.Errorf("%s: %s neither ran nor is listed with its gate's decision", name, node)
			}
		}
		for _, s := range []string{"set_ok", "det_ok", "set_ok_gross"} {
			node := "us_stat/vm20." + s + "/unit=" + g
			o, err := readNode(p.Dir, node)
			if err != nil {
				t.Errorf("%s: no result %s: %v", name, node, err)
				continue
			}
			said := false // a decision said in words (certified; the DET refused for term)
			for _, n := range o.Notes {
				said = said || n != usNotice
			}
			if len(o.Scalars) == 0 && o.NotComputed == "" && !said {
				t.Errorf("%s: %s holds no decision: %+v", name, node, o)
			}
			if o.NotComputed != "" && !strings.Contains(req, node) {
				t.Errorf("%s: %s not computed (%s) and no requirement names it", name, node, o.NotComputed)
			}
		}
	}
}

// userFiles checks §2.1: the model folder holds the files the user
// supplied (the fixture's), the valuations' closes folders and the store,
// nothing else; and no supplied file was rewritten.
func userFiles(t *testing.T, dir string) {
	t.Helper()
	repo, err := filepath.Abs("../../testdata/reporting/us_stat_two_entities")
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() {
			if rel == "store" || rel == "a/closes" || rel == "b/closes" {
				return filepath.SkipDir
			}
			return nil
		}
		was, err := os.ReadFile(filepath.Join(repo, rel))
		switch {
		case err != nil:
			t.Errorf("the model holds %s, which the user did not supply", rel)
		case string(was) != readText(t, path):
			t.Errorf("%s was rewritten by a close", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// vm20Rows are vm20_reserves.csv's rows (the notices first, read past).
func vm20Rows(t *testing.T, p *Period) []map[string]string {
	t.Helper()
	raw := readText(t, filepath.Join(p.Dir, "vm20_reserves.csv"))
	var body []string
	for _, ln := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(ln, "#") {
			body = append(body, ln)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(strings.Join(body, "\n"))).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("vm20_reserves.csv: %v\n%s", err, raw)
	}
	var out []map[string]string
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, h := range rows[0] {
			m[h] = r[i]
		}
		out = append(out, m)
	}
	return out
}

func number(t *testing.T, s string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func near(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

// TestUSStatTwoEntities (US5 §2): each entity's first close, as built.
func TestUSStatTwoEntities(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	// As built (horizons 60 and 50, every election blank): every reserve is
	// computed and both closes sign; §2.1, §2.2, §2.4, §2.5 and §2.6.
	t.Run("as built", func(t *testing.T) {
		m, dir := twoEntities(t)
		fa, pa, resA := firstClose(t, m, "a_stat")
		fb, pb, resB := firstClose(t, m, "b_stat")
		// §2.1.
		userFiles(t, dir)
		// §2.2: the mixed term block's legacy records are reserved by
		// today's us_stat method exactly (the line's own basis on the
		// records before 2017).
		want := todaysTotal(t, m.Projection, "a_term", before("2017-01-01"))
		if got := lineReserves(t, pa.Dir, "us_stat/legacy.reserve_pre/block=a_term")["a_term"]; got != want.OpeningReserve || want.OpeningReserve <= 0 {
			t.Errorf("a_term legacy reserve before reinsurance %v, today's us_stat reserve of its 2015 records %v", got, want.OpeningReserve)
		}
		// OT2a §2: the YRT-ceded legacy records' credit is the line's one
		// year term reserve on the ceded amount at risk (the engine's,
		// checked by hand in reserves.TestLegacyYRTReserveCredit), and
		// the reserve after reinsurance the reserve less it.
		credit := lineReserves(t, pa.Dir, "us_stat/legacy.credit/block=a_term")["a_term"]
		after := lineReserves(t, pa.Dir, "us_stat/legacy.reserve/block=a_term")["a_term"]
		if credit != want.OpeningYRTCredit || credit <= 0 || want.OpeningReserveCredit != 0 || !near(after, want.OpeningReserve-credit) {
			t.Errorf("a_term legacy credit %v (today's YRT credit %v, coinsurance %v), after reinsurance %v", credit, want.OpeningYRTCredit, want.OpeningReserveCredit, after)
		}
		t.Logf("a_term legacy: before reinsurance %.2f, YRT credit %.2f, after %.2f", want.OpeningReserve, credit, after)
		// Its VM-20 records' NPR by the chapter, and each block's VM-20
		// reserve and the entity's reserve computed.
		npr := 0.0
		for _, sc := range nodeOut(t, pa.Dir, "us_stat/vm20.npr/unit=a_term/term").Scalars {
			if sc.Name == "vm20.npr" && sc.Owner == "a_term" {
				npr += sc.Value
			}
		}
		if npr <= 0 {
			t.Errorf("a_term VM-20 NPR %v", npr)
		}
		// UA2: a_term fails the stochastic exclusion test after
		// reinsurance, so its stochastic reserve runs. Before reinsurance
		// it passes (VF1a: the earned-rate discount includes realized
		// gains and the idle cash, ratio about 0.043 against 0.06), but
		// what the after-reinsurance side must calculate the
		// before-reinsurance side calculates too: the gross stochastic reserve runs, and the
		// pre-reinsurance minimum says why.
		if got := scalar(t, pa.Dir, "us_stat/vm20.sr/unit=a_term/term"); got <= 0 {
			t.Errorf("a_term VM-20 sr %v, want a positive stochastic reserve", got)
		}
		if got := scalar(t, pa.Dir, "us_stat/vm20.sr_gross/unit=a_term/term"); got <= 0 {
			t.Errorf("a_term VM-20 sr_gross %v, want a positive stochastic reserve: required after reinsurance", got)
		}
		passes := false // the pre-reinsurance test still runs and is reported as it is
		for _, n := range nodeOut(t, pa.Dir, "us_stat/vm20.set_ok_gross/unit=a_term/term").Notes {
			passes = passes || strings.HasPrefix(n, "stochastic exclusion ratio") && strings.Contains(n, " passes against ")
		}
		if !passes {
			t.Errorf("a_term's stochastic exclusion test before reinsurance does not pass")
		}
		said := false
		for _, n := range nodeOut(t, pa.Dir, "us_stat/vm20.minimum_gross").Notes {
			said = said || strings.Contains(n, "passes the stochastic exclusion test before reinsurance; its reserves before reinsurance are calculated because they are required after reinsurance")
		}
		if !said {
			t.Errorf("the pre-reinsurance minimum does not say a_term's reserves are required after reinsurance: %q", nodeOut(t, pa.Dir, "us_stat/vm20.minimum_gross").Notes)
		}
		// §2.2: the block's assets split between its chapters by the blank
		// driver (said once: checkInformation).
		o := nodeOut(t, pa.Dir, "us_stat/asset_split/block=a_term")
		if len(o.Scalars) != 2 || !near(o.Scalars[0].Value+o.Scalars[1].Value, 1) || o.Scalars[0].Value <= 0 || o.Scalars[1].Value <= 0 {
			t.Errorf("a_term split %+v", o.Scalars)
		}
		for _, b := range []string{"a_ulsg", "a_wl"} {
			if _, err := readNode(pa.Dir, "us_stat/asset_split/block="+b); err == nil {
				t.Errorf("block %s of one chapter's records is split", b)
			}
		}
		for name, c := range map[string]struct {
			f     *Folder
			p     *Period
			res   *RunResult
			nodes []string
		}{
			"a_stat": {fa, pa, resA, []string{"us_stat/vm20_reserve/block=a_term", "us_stat/vm20_reserve/block=a_ulsg", "us_stat/vm20_reserve/block=a_wl", "us_stat/reserve_entity/entity=a"}},
			"b_stat": {fb, pb, resB, []string{"us_stat/vm20_reserve/block=b_term", "us_stat/reserve_entity/entity=b"}},
		} {
			if len(c.res.Open) > 0 {
				t.Errorf("%s: open %v", name, c.res.Open)
			}
			for _, n := range c.nodes {
				o := nodeOut(t, c.p.Dir, n)
				if o.NotComputed != "" || len(o.Scalars) != 1 || !(o.Scalars[0].Value > 0) {
					t.Errorf("%s: %s: want one value above 0: %+v", name, n, o)
				}
			}
			// §2.4 and §2.6.
			gateDecisions(t, c.p, name)
			checkInformation(t, name, informationLines(t, c.p), name == "a_stat")
			// The rest of §2.2, §2.5, and §2.6 on the signed close.
			signsAndSums(t, m, name, c.f, c.p)
		}
	})

	// §2.3: the subgroup (5.A) over a_ulsg and a_wl, here also their one
	// exclusion test group, with the stochastic exclusion test not run so
	// that the SR runs. Its blocks are in different reserving categories,
	// and each category's records are one pool (5.G, ACT-17): each
	// category's SR is its stand-alone SR, the group's the two summed.
	// Horizon 60 as built.
	t.Run("subgroup", func(t *testing.T) {
		m, dir := twoEntities(t)
		path := filepath.Join(dir, "a/valuation.yaml")
		write(t, path, strings.Replace(readText(t, path), "      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n",
			"      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n    exclusion_groups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n    elections: {run_set: false}\n", 1))
		_, p, _ := firstClose(t, m, "a_stat")
		note := "Subgroup ulsg_and_wl holds more than one reserving category: its stochastic reserve is calculated for each category on its own, across the subgroup's blocks (VM-20 5.G)."
		if count := slices.Index(informationLines(t, p), note); count < 0 {
			t.Errorf("the information does not say %q", note)
		}
		alone := 0.0
		for _, cat := range []string{"ulsg", "all_other"} {
			o := nodeOut(t, p.Dir, "us_stat/vm20.sr_category/unit=ulsg_and_wl/"+cat)
			if o.NotComputed != "" || len(o.Scalars) != 1 || o.Scalars[0].Value <= 0 {
				t.Fatalf("%s's stand-alone SR (5.G): %+v", cat, o)
			}
			alone += o.Scalars[0].Value
		}
		group := nodeOut(t, p.Dir, "us_stat/vm20.sr/unit=ulsg_and_wl")
		sr := 0.0
		for _, sc := range group.Scalars {
			sr += sc.Value
		}
		if group.NotComputed != "" || len(group.Scalars) != 2 || !near(sr, alone) {
			t.Errorf("the group's SR %v (%+v), want its categories' stand-alone SRs summed %v", sr, group, alone)
		}
		// Each block is its category's pool, not solved with the group.
		for _, x := range []struct{ cat, block string }{{"ulsg", "a_ulsg"}, {"all_other", "a_wl"}} {
			o := nodeOut(t, p.Dir, "us_stat/vm20.sr/pool=ulsg_and_wl/"+x.cat)
			if o.NotComputed != "" || len(o.Scalars) != 1 || o.Scalars[0].Owner != x.block {
				t.Errorf("the %s pool: %+v", x.cat, o)
			}
		}
		// ACT-352: the categories' own deterministic reserves, about
		// 1,750,600 and −453,174, have opposite signs without nearly
		// canceling, so the group's 1,416,014 is in proportion to them.
		for block, want := range map[string]float64{"a_ulsg": 1910609.61, "a_wl": 292693.20} {
			if v := scalar(t, p.Dir, "us_stat/reserve/block="+block); math.Abs(v-want) > 0.01 {
				t.Errorf("%s: reserve %v, want %v", block, v, want)
			}
		}
		if _, err := readNode(p.Dir, "us_stat/vm20.sr/subgroup=ulsg_and_wl"); err == nil {
			t.Errorf("the group is solved across its categories too")
		}
	})
}

// signsAndSums is the rest of §2.2 and §2.5, and §2.6 on a signed close,
// for a valuation's first close p as built (run, nothing open): its term
// group's stochastic exclusion test is computed, a_term's VM-20 records are
// the chapter's, the close signs, vm20_reserves.csv sums to the balances by
// category before and after reinsurance, the entity reserve is legacy plus
// VM-20, and every output carries the notice.
func signsAndSums(t *testing.T, m Model, name string, f *Folder, p *Period) {
	t.Helper()
	// The term groups' stochastic exclusion tests are computed, not
	// elected (their gates rest on a ratio).
	term := map[string]string{"a_stat": "a_term/term", "b_stat": "b_term/term"}[name]
	if o := nodeOut(t, p.Dir, "us_stat/vm20.set_ok/unit="+term); o.NotComputed != "" || len(o.Scalars) == 0 {
		t.Errorf("%s: %s's stochastic exclusion test not computed: %+v", name, term, o)
	}
	entity := map[string]string{"a_stat": "a", "b_stat": "b"}[name]
	rows := vm20Rows(t, p)
	// §2.2: a_term's VM-20 records are the chapter's, its legacy
	// records are not.
	var policies []string
	for _, r := range rows {
		if r["line"] == "a_term" {
			policies = append(policies, r["policy"])
		}
	}
	sort.Strings(policies)
	if name == "a_stat" && !slices.Equal(policies, []string{"V10P_M40_2021", "V20_M35_2021"}) {
		t.Errorf("a_term's VM-20 policies %v", policies)
	}
	post, pre := map[string]float64{}, map[string]float64{}
	for _, r := range rows {
		cat := map[string]string{"term": "term", "ulsg": "ulsg", "all_other": "all_other", "Term": "term", "ULSG": "ulsg", "All Other": "all_other"}[r["category"]]
		if cat == "" {
			t.Fatalf("category %q", r["category"])
		}
		post[cat] += number(t, r["reserve"])
		pre[cat] += number(t, r["reserve_pre_reinsurance"])
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if p, err := f.Get("2026-01-31"); err != nil || p.Open() {
		t.Fatalf("%s: not signed: %v", name, err)
	}
	p, _ = f.Get("2026-01-31")
	// §2.5: vm20_reserves.csv sums to the VM-20 reserve by category,
	// before and after reinsurance; the entity reserve is legacy plus
	// VM-20.
	bal := map[string]float64{}
	rowsB, err := ReadBalances(filepath.Join(p.Dir, BalancesFile))
	if err != nil {
		t.Fatal(err)
	}
	legacy, legacyPre, legacyCredit, vm20, reservePre := 0.0, 0.0, 0.0, 0.0, 0.0
	for _, r := range rowsB {
		if r.Entity != entity {
			t.Errorf("%s: a balance of %s", name, r.Entity)
		}
		switch {
		case r.Block == "":
			bal[r.Name] = r.Value
		case r.Name == "legacy_reserve":
			legacy += r.Value
		case r.Name == "legacy_reserve_pre":
			legacyPre += r.Value
		case r.Name == "legacy_credit":
			legacyCredit += r.Value
		case r.Name == "vm20_reserve":
			vm20 += r.Value
		case r.Name == "reserve_pre":
			reservePre += r.Value
		}
	}
	sumPost, sumPre := 0.0, 0.0
	for _, cat := range []string{"term", "ulsg", "all_other"} {
		if !near(post[cat], bal["vm20_"+cat]) || !near(pre[cat], bal["vm20_"+cat+"_pre"]) {
			t.Errorf("%s %s: by policy %v / %v, balances %v / %v", name, cat, post[cat], pre[cat], bal["vm20_"+cat], bal["vm20_"+cat+"_pre"])
		}
		sumPost += post[cat]
		sumPre += pre[cat]
	}
	if !near(sumPost, vm20) || !near(sumPre, bal["vm20_reserve_pre"]) || !near(bal["vm20_credit"], sumPre-sumPost) {
		t.Errorf("%s: VM-20 %v (blocks %v), pre %v (%v), credit %v", name, sumPost, vm20, sumPre, bal["vm20_reserve_pre"], bal["vm20_credit"])
	}
	if name == "a_stat" {
		if post["term"] == pre["term"] || legacy <= 0 {
			t.Errorf("a_stat: the YRT-ceded term group's VM-20 reserve is the same before and after reinsurance (%v), legacy %v", post["term"], legacy)
		}
		want := todaysTotal(t, m.Projection, "a_term", before("2017-01-01"))
		if legacyPre != want.OpeningReserve || legacyCredit != want.OpeningYRTCredit || legacyCredit <= 0 || !near(legacy, legacyPre-legacyCredit) {
			t.Errorf("a_stat: legacy %v before reinsurance %v, credit %v; today's us_stat reserve of the 2015 records %v, YRT credit %v", legacy, legacyPre, legacyCredit, want.OpeningReserve, want.OpeningYRTCredit)
		}
	}
	// OT2a §1, §3: the entity reserve is after reinsurance on both
	// chapters, legacy after plus VM-20 after; before reinsurance, legacy
	// before plus vm20_reserve_pre, at block and entity level.
	e := scalar(t, p.Dir, "us_stat/reserve_entity/entity="+entity)
	if !near(e, legacy+sumPost) || e <= 0 {
		t.Errorf("%s: entity reserve %v, legacy %v + VM-20 %v", name, e, legacy, sumPost)
	}
	ePre := scalar(t, p.Dir, "us_stat/reserve_pre_entity/entity="+entity)
	if !near(ePre, legacyPre+bal["vm20_reserve_pre"]) || !near(reservePre, ePre) {
		t.Errorf("%s: entity reserve before reinsurance %v (blocks %v), legacy %v + VM-20 %v", name, ePre, reservePre, legacyPre, bal["vm20_reserve_pre"])
	}
	t.Logf("%s: legacy %.2f (before reinsurance %.2f, credit %.2f), VM-20 %.2f (before reinsurance %.2f); entity %.2f, before reinsurance %.2f", name, legacy, legacyPre, legacyCredit, sumPost, sumPre, e, ePre)
	// §2.6 on a signed close: every output carries the notice.
	for _, file := range []string{BalancesFile, "vm20_reserves.csv", RequirementsFile} {
		if !strings.Contains(readText(t, filepath.Join(p.Dir, file)), usNotice) {
			t.Errorf("%s: %s has no unvetted notice", name, file)
		}
	}
	files, _ := filepath.Glob(filepath.Join(p.Dir, ResultsFolder, "us_stat__*.scalars.yaml"))
	for _, file := range files {
		raw := readText(t, file)
		if strings.Contains(raw, "\nscalars:\n  - ") && !strings.Contains(raw, usNotice) {
			t.Errorf("%s: %s has values and no unvetted notice", name, filepath.Base(file))
		}
	}
	checkInformation(t, name, informationLines(t, p), name == "a_stat")
}

// checkInformation checks §2.6: the close's information holds the
// unvetted notice and the blanks that changed something (entity a's
// overlay gives its ULSG product no margins, the asset split uses its
// first-close stand-in, and the term SR has no additional amount),
// each once, and nothing it does not explain.
func checkInformation(t *testing.T, name string, info []string, a bool) {
	t.Helper()
	seen := map[string]bool{}
	for _, ln := range info {
		if seen[ln] {
			t.Errorf("%s: said twice: %q", name, ln)
		}
		seen[ln] = true
	}
	want := []string{usNotice}
	if a {
		want = append(want,
			"Prudent-estimate assumptions: pe.yaml gives nothing for a_ulsg, so those projections use the product's own assumptions.",
			"Block a_term has no opening statutory reserve of legacy formula reserves, VM-20 from a prior close: its contracts' legacy reserve stands in for the starting asset split.",
			"The VM-20 stochastic reserves have no additional amount for risks the models do not capture (VM-20 5.E): none is given, so it is 0.")
	}
	for _, w := range want {
		if !seen[w] {
			t.Errorf("%s: the information does not say %q:\n%s", name, w, strings.Join(info, "\n"))
		}
	}
	explained := []string{"us_stat · asset rules: VM-20 asset assumptions: ", "· asset rules: VM-20 maximum net spread adjustment: ", "· asset rules: VM-20 7.E.1.g's alternative investment strategy: "}
	for _, ln := range info {
		ok := slices.Contains(want, ln)
		for _, e := range explained {
			ok = ok || strings.Contains(ln, e)
		}
		if !ok {
			t.Errorf("%s: an information line the test does not explain: %q", name, ln)
		}
	}
}

// TestUSStatTwoEntitiesTimetables (US5 §3), on the shortened fixture (a
// 3-year horizon, for the suite's time; every election blank): a signs its
// first and
// second closes while b's first, opened before either, is open with a
// requirement outstanding
// (its GOES file left out); b then signs and re-opens; a's SIGNED hashes do
// not move; Verify passes on all four; retention keeps what b's open close
// needs and sweeps the rest (EB3 §2's checks, as today's retention allows).
func TestUSStatTwoEntitiesTimetables(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	ctx := context.Background()
	m, dir := twoEntities(t)
	shortened(t, dir)
	a, b := folderOf(t, m, "a_stat"), folderOf(t, m, "b_stat")
	verify := func(f *Folder, date string) {
		t.Helper()
		if v, err := f.Verify(ctx, date); err != nil {
			t.Errorf("verify %s %s: %v (%+v)", f.setup.Name, date, err, v)
		}
	}
	// b's first close: its GOES file left out (the close's market data
	// entry cleared), a requirement outstanding; open throughout a's first
	// and second sign-offs.
	bBase := filepath.Join(dir, "b/valuation.yaml")
	if err := reporting.ClearCloseMarket(bBase, "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	pb, err := b.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := pb.Run(ctx)
	if err != nil || len(res.Open) == 0 || !strings.Contains(strings.Join(res.Open, "\n"), "no market snapshot is named") {
		t.Fatalf("b's first close has no requirement for its GOES file: %+v %v", res, err)
	}
	// A re-run of b's open close now: what it projects again whatever
	// retention does (the VM-20 NPR's per-record projection has no stored
	// key, US4 QA 3).
	rerun := func() int64 {
		t.Helper()
		before := runner.EngineRuns()
		if _, err := pb.Run(ctx); err != nil {
			t.Fatal(err)
		}
		return runner.EngineRuns() - before
	}
	again := rerun()
	// a's first close signs while b's is open; retention keeps what b's
	// needs.
	closeOf(t, a, m, "2026-01-31", "", true)
	verify(a, "2026-01-31")
	if n := rerun(); n != again {
		t.Errorf("b's open close projected %d lines again after a's first sign-off, %d before", n, again)
	}
	// a's second close: the year's GOES files and NAIC tables (the asset
	// rules file names the new tables; a's first close keeps the ones it
	// snapshotted).
	rules := filepath.Join(dir, "a/asset_rules.yaml")
	write(t, rules, strings.ReplaceAll(readText(t, rules), "naic/2026-01-31/", "naic/2027-01-31/"))
	m2 := m
	m2.Files = map[string][]string{"market": {filepath.Join(dir, "market/2027-01-31.yaml")}}
	hashes := signedHashes(t, a)
	closeOf(t, a, m2, "2027-01-31", "2026-01-31", true)
	if got := signedHashes(t, a); got["2026-01-31"] != hashes["2026-01-31"] {
		t.Errorf("a's first close moved when its second signed: %v, then %v", hashes, got)
	}
	verify(a, "2026-01-31")
	verify(a, "2027-01-31")
	if pb, err = b.Get("2026-01-31"); err != nil || !pb.Open() {
		t.Fatalf("b's first close: %v", err)
	}
	// Retention after a's second sign-off kept what b's open close needs: a
	// re-run projects no line again.
	if n := rerun(); n != again {
		t.Errorf("b's open close projected %d lines again after a's second sign-off, %d before", n, again)
	}
	// b's GOES file entered: b runs and signs, then re-opens and signs again.
	if err := pb.Refresh(map[string][]string{"market": {filepath.Join(dir, "market/2026-01-31.yaml")}}); err != nil {
		t.Fatal(err)
	}
	if bFile := filepath.Join(dir, "b/shortened.yaml"); !strings.Contains(readText(t, bFile), "market: ../market/2026-01-31.yaml") {
		t.Errorf("b's valuation file does not record the close's market data:\n%s", readText(t, bFile))
	}
	run(t, pb)
	sign(t, b, "2026-01-31")
	verify(b, "2026-01-31")
	hashes = signedHashes(t, a)
	if _, err := b.Reopen("2026-01-31", "a test of separate timetables"); err != nil {
		t.Fatal(err)
	}
	if pb, err = b.Get("2026-01-31"); err != nil {
		t.Fatal(err)
	}
	run(t, pb)
	sign(t, b, "2026-01-31")
	verify(b, "2026-01-31")
	if got := signedHashes(t, a); len(got) != 2 || got["2026-01-31"] != hashes["2026-01-31"] || got["2027-01-31"] != hashes["2027-01-31"] {
		t.Errorf("a's closes moved when b's re-opened and signed: %v, then %v", hashes, got)
	}
	verify(a, "2026-01-31")
	verify(a, "2027-01-31")
	// Everything signed: every stored projection is one the last signed
	// close of a valuation references, and a's first close's own were swept.
	kept := map[string]bool{}
	for k := range periodKeys(t, filepath.Join(a.Dir, "2027-01-31")) {
		kept[k] = true
	}
	for k := range periodKeys(t, filepath.Join(b.Dir, "2026-01-31")) {
		kept[k] = true
	}
	stored, err := filepath.Glob(filepath.Join(a.StoreDir, "lcf", "*", "*.gob.gz"))
	if err != nil || len(stored) == 0 {
		t.Fatalf("no stored projections: %v", err)
	}
	for _, f := range stored {
		if k := strings.TrimSuffix(filepath.Base(f), ".gob.gz"); !kept[k] {
			t.Errorf("stored projection %s: no close references it", k)
		}
	}
	swept := 0
	for k := range periodKeys(t, filepath.Join(a.Dir, "2026-01-31")) {
		if !kept[k] && !exists(filepath.Join(a.StoreDir, "lcf", k[:2], k+".gob.gz")) && len(nodeEntries(a.StoreDir, k)) == 0 {
			swept++
		}
	}
	if swept == 0 {
		t.Error("retention swept nothing of a's first close")
	}
}
