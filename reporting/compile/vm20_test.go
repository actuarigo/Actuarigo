package compile

import (
	"context"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// US4: the VM-20 chapter end to end, on testdata/reporting/vm20 (one entity,
// three blocks: tb term ceded YRT, ub ULSG beside whole life, wb whole life),
// US1a's made-up GOES files and a prudent-estimate overlay.

var vm20Dir, _ = filepath.Abs("../../testdata/reporting/vm20")

var vm20Sets string

func vm20Model(t *testing.T) *runner.Model {
	t.Helper()
	m, err := runner.LoadModel(runner.Options{Projection: filepath.Join(vm20Dir, "projection.yaml"), Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// vm20Setup is the fixture's valuation, changed by edit.
func vm20Setup(t *testing.T, edit func(*reporting.ChapterChoices)) reporting.Setup {
	t.Helper()
	s, err := reporting.LoadSetup(filepath.Join(vm20Dir, "valuation.yaml"), "us_stat")
	if err != nil {
		t.Fatal(err)
	}
	s.Regime = "us_stat"
	if edit != nil {
		ch := s.USStat.Chapters["vm20"]
		edit(&ch)
		s.USStat.Chapters["vm20"] = ch
	}
	return s
}

// vm20Run compiles and runs the built-in US stat basis on the fixture;
// vm20Sets is the folder its named scenario sets were written to.
func vm20Run(t *testing.T, setup reporting.Setup, m *runner.Model) (*rungraph.Graph, Requirements, *rungraph.Report) {
	t.Helper()
	p := load(t, registry(t), "../../regimes/us_stat/plan.yaml")
	vm20Sets = t.TempDir()
	in := Inputs{Files: map[string][]string{"market": {goesSetsMarket}}, ScenarioSets: vm20Sets, Balances: openings{}}
	g, req, err := Compile(setup, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g, req, rep
}

// vm20Call is what a stubbed solve of the chapter solves: the scenario set
// (sert, dr or sr, from its interest file), the scenario, gross or net, the
// company's strategy or the alternative, and its lines joined.
type vm20Call struct {
	set      string
	scenario int
	gross    bool
	alt      bool
	lines    string
}

func vm20CallOf(t *testing.T, c solveCall) vm20Call {
	t.Helper()
	company, err := assets.LoadOverlay(filepath.Join(vm20Dir, "vm20_rules.yaml")) // the valuation's asset rules
	if err != nil {
		t.Fatal(err)
	}
	k := vm20Call{gross: c.bs.Gross, lines: strings.Join(c.lines, ",")}
	switch base := filepath.Base(c.bs.Interest); {
	case strings.Contains(base, "vm20_exclusion"):
		k.set = "sert"
	case strings.Contains(base, "vm20_deterministic"):
		k.set = "dr"
	case strings.Contains(base, "vm20_stochastic"):
		k.set = "sr"
	default:
		t.Fatalf("a solve on %s", c.bs.Interest)
	}
	if len(c.bs.Scenarios) == 1 {
		k.scenario = c.bs.Scenarios[0]
	}
	k.alt = c.bs.Overlay != nil && c.bs.Overlay.SHA256() != company.SHA256()
	return k
}

func vm20Out(t *testing.T, rep *rungraph.Report, id string) *Result {
	t.Helper()
	return excResult(t, rep, id)
}

// vm20Ran reports whether a gated step's member ran: it has a value (a
// member whose gate is false collects none).
func vm20Ran(t *testing.T, rep *rungraph.Report, id string) bool {
	t.Helper()
	o, ok := rep.Output(id)
	if !ok {
		t.Fatalf("no node %s", id)
	}
	r, isResult := o.(*Result)
	return isResult && r.NotComputed == "" && len(r.Scalars) > 0
}

// vm20GroupOf is a minimum reserve step's value and parts for group g.
func vm20GroupOf(t *testing.T, rep *rungraph.Report, step, g string) (float64, []VM20Part) {
	t.Helper()
	r := vm20Out(t, rep, "us_stat/vm20."+step)
	if r.NotComputed != "" {
		t.Fatalf("%s: %s", step, r.NotComputed)
	}
	var parts []VM20Part
	for _, p := range r.VM20 {
		if p.Group == g {
			parts = append(parts, p)
		}
	}
	for _, s := range r.Scalars {
		if s.Owner == g {
			return s.Value, parts
		}
	}
	t.Fatalf("%s: no group %s in %+v", step, g, r.Scalars)
	return 0, nil
}

func vm20Value(t *testing.T, rep *rungraph.Report, id string) float64 {
	t.Helper()
	r := vm20Out(t, rep, id)
	if r.NotComputed != "" || len(r.Scalars) == 0 {
		t.Fatalf("%s: %+v", id, r)
	}
	v := 0.0
	for _, s := range r.Scalars {
		v += s.Value
	}
	return v
}

// vm20Gates: the whole life group's exclusion ratio is 0 (every scenario
// alike) and it passes the DET; the ULSG group's spreads by scenario (fails
// the SET, and a ULSG group not elected non-material fails the DET); the
// term group passes the SET and is refused the DET. The DR is 3,000 on the
// alternative and 2,000 on the company's strategy for term, 1,000 and 4,000
// elsewhere; the SR 5,000; gross solves 10% more.
func vm20Gates(t *testing.T) func(solveCall) float64 {
	return func(c solveCall) float64 {
		k := vm20CallOf(t, c)
		g := 1.0
		if k.gross {
			g = 1.1
		}
		switch k.set {
		case "sert":
			if strings.Contains(k.lines, "vm20_ulsg") {
				return g * (1000 + 50000*float64(k.scenario))
			}
			return g * 1000
		case "dr":
			if k.lines == "vm20_term" {
				if k.alt {
					return g * 3000
				}
				return g * 2000
			}
			if k.alt {
				return g * 1000
			}
			return g * 4000
		}
		return g * 5000
	}
}

// US4 §6.3: the whole life group passes the SET and the DET (the NPR only);
// the ULSG group fails the SET (all three); the term group always runs its
// DR (and, passing the SET, no SR). On stubbed solves, to make the ULSG
// group fail the SET: solved for real (TestVM20GatesReal) every group of
// the fixture passes it.
func TestVM20Gates(t *testing.T) {
	solveHook(t, vm20Gates(t))
	_, _, rep := vm20Run(t, vm20Setup(t, nil), vm20Model(t))
	for unit, want := range map[string][2]bool{"wb/all_other": {false, false}, "ub/ulsg": {true, true}, "tb/term": {true, false}} {
		if dr, sr := vm20Ran(t, rep, "us_stat/vm20.dr/unit="+unit), vm20Ran(t, rep, "us_stat/vm20.sr/unit="+unit); dr != want[0] || sr != want[1] {
			t.Errorf("%s: DR ran %v, SR ran %v; want %v", unit, dr, sr, want)
		}
	}
	if _, p := vm20GroupOf(t, rep, "minimum", "wb/all_other"); len(p) != 1 || p[0].HasDR || p[0].HasSR || p[0].Reserve != p[0].NPR || p[0].NPR <= 0 {
		t.Errorf("whole life: %+v, want the NPR alone", p)
	}
}

// US4 §6.3 on real solves (OT1a: the earned-rate solves settle on every
// block of the fixture at its 15 years, every election blank): each
// group's stochastic exclusion test is computed, net and gross, and
// passed; the whole life groups pass the DET too and hold the NPR alone;
// the ULSG group (not elected non-material) and the term group fail or are
// refused the DET, so their DR runs under both strategies, and, passing the
// SET, no SR.
func TestVM20GatesReal(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	_, req, rep := vm20Run(t, vm20Setup(t, nil), vm20Model(t))
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	for _, unit := range vm20Units {
		for _, sfx := range []string{"", "_gross"} {
			o := vm20Out(t, rep, "us_stat/vm20.set_ok"+sfx+"/unit="+unit)
			if o.NotComputed != "" || len(o.Scalars) == 0 || !strings.Contains(strings.Join(o.Notes, " "), "passes against") {
				t.Errorf("%s: stochastic exclusion test%s: %+v", unit, sfx, o)
			}
		}
		wantDR := unit == "tb/term" || unit == "ub/ulsg"
		for _, step := range []string{"dr", "dr_alt", "dr_gross", "dr_alt_gross"} {
			if ran := vm20Ran(t, rep, "us_stat/vm20."+step+"/unit="+unit); ran != wantDR {
				t.Errorf("%s: %s ran %v, want %v", unit, step, ran, wantDR)
			}
		}
		if vm20Ran(t, rep, "us_stat/vm20.sr/unit="+unit) || vm20Ran(t, rep, "us_stat/vm20.sr_gross/unit="+unit) {
			t.Errorf("%s: its SR ran, though it passes the stochastic exclusion test", unit)
		}
		v, p := vm20GroupOf(t, rep, "minimum", unit)
		switch {
		case len(p) != 1 || p[0].HasSR || p[0].HasDR != wantDR || p[0].NPR <= 0:
			t.Errorf("%s: %+v", unit, p)
		case !wantDR && p[0].Reserve != p[0].NPR:
			t.Errorf("%s: reserve %v, want the NPR alone %v", unit, p[0].Reserve, p[0].NPR)
		case wantDR:
			if want := vm20Hand(t, rep, unit, "", false, 0, 0); math.Abs(v-want) > 1e-6*want {
				t.Errorf("%s: minimum reserve %v, 2.A by hand %v", unit, v, want)
			}
		}
	}
}

// vm20Units are the fixture's exclusion test groups when none is elected.
var vm20Units = []string{"tb/term", "ub/ulsg", "ub/all_other", "wb/all_other"}

// vm20Hand is a group's minimum reserve by VM-20 2.A, from the steps'
// results: the NPR step's lines (opening NPR less the opening credit,
// pre-reinsurance the gross NPR; the opening deferred premium asset), the
// DR and SR steps' values where their gates ran them, less the PIMR and
// plus the SR's additional amount.
func vm20Hand(t *testing.T, rep *rungraph.Report, unit, suffix string, pre bool, pimr, add float64) float64 {
	t.Helper()
	npr, dpa := 0.0, 0.0
	for _, v := range vm20Out(t, rep, "us_stat/vm20.npr/unit="+unit).Records {
		npr += v.Gross
		if !pre {
			npr = npr - v.Gross + v.Value
		}
		dpa += v.DPA
	}
	x, has := 0.0, false
	if id := "us_stat/vm20.dr" + suffix + "/unit=" + unit; vm20Ran(t, rep, id) {
		x, has = vm20Value(t, rep, "us_stat/vm20.dr_max"+suffix+"/unit="+unit)-pimr, true
	}
	if id := "us_stat/vm20.sr" + suffix + "/unit=" + unit; vm20Ran(t, rep, id) {
		x = math.Max(x, vm20Value(t, rep, "us_stat/vm20.sr_max"+suffix+"/unit="+unit)+add-pimr)
	}
	if !has {
		return npr
	}
	return npr + math.Max(0, x-(npr-dpa))
}

// US4 §6.4: each group's minimum reserve against 2.A's formulas computed
// here from the steps' results; the entity reserve is their sum; with a
// PIMR and an additional amount supplied for the ULSG group, its DR and SR
// move by them.
func TestVM20MinimumReserve(t *testing.T) {
	solveHook(t, vm20Gates(t))
	for _, amounts := range []map[string]reporting.GroupAmounts{nil, {"ub/ulsg": {Additional: 700, PIMR: 300}}} {
		_, _, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) { c.Amounts = amounts }), vm20Model(t))
		total := 0.0
		for _, u := range vm20Units {
			a := amounts[u]
			want := vm20Hand(t, rep, u, "", false, a.PIMR, a.Additional)
			got, _ := vm20GroupOf(t, rep, "minimum", u)
			if math.Abs(got-want) > 1e-6*math.Max(1, want) {
				t.Errorf("amounts %v, %s: minimum reserve %v, by hand %v", amounts, u, got, want)
			}
			total += want
		}
		if e := vm20Value(t, rep, "us_stat/reserve_entity/entity=co"); math.Abs(e-total) > 1e-6*total {
			t.Errorf("entity reserve %v, the groups' sum %v", e, total)
		}
		// The ULSG group's excess is its DR or SR over NPR − DPA, which
		// moves with its amounts.
		if _, p := vm20GroupOf(t, rep, "minimum", "ub/ulsg"); len(p) != 1 || !p[0].HasDR || !p[0].HasSR || p[0].SR != 5000+amounts["ub/ulsg"].Additional-amounts["ub/ulsg"].PIMR {
			t.Errorf("amounts %v: ULSG part %+v", amounts, p)
		}
	}
}

// US4 §6.5: the alternative strategy binds for the term block (3,000 over
// the company's 2,000) and not for the ULSG group (1,000 under 4,000); with
// the demonstration elected only the company's runs.
func TestVM20AlternativeStrategy(t *testing.T) {
	calls := solveHook(t, vm20Gates(t))
	_, _, rep := vm20Run(t, vm20Setup(t, nil), vm20Model(t))
	if tb, ub := vm20Value(t, rep, "us_stat/vm20.dr_max/unit=tb/term"), vm20Value(t, rep, "us_stat/vm20.dr_max/unit=ub/ulsg"); tb != 3000 || ub != 4000 {
		t.Errorf("DR term %v (want the alternative's 3000), ULSG %v (want the company's 4000)", tb, ub)
	}
	alt := 0
	for _, c := range *calls {
		if vm20CallOf(t, c).alt {
			alt++
		}
	}
	if alt == 0 {
		t.Fatal("no solve on the alternative strategy")
	}
	*calls = nil
	_, _, rep = vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) { c.AltDemonstrated = true }), vm20Model(t))
	for _, c := range *calls {
		if vm20CallOf(t, c).alt {
			t.Fatalf("demonstrated, yet a solve on the alternative: %+v", vm20CallOf(t, c))
		}
	}
	if tb := vm20Value(t, rep, "us_stat/vm20.dr_max/unit=tb/term"); tb != 2000 {
		t.Errorf("demonstrated: term DR %v, want the company's 2000", tb)
	}
}

// US4 §6.7: each group's and category's allocated reserves sum to its
// reserve, each policy's its minimum NPR plus its part of the excess in
// proportion to its minimum NPR; a policy in a group with no excess (whole
// life, NPR only) gets its NPR exactly.
func TestVM20Allocation(t *testing.T) {
	solveHook(t, vm20Gates(t))
	_, _, rep := vm20Run(t, vm20Setup(t, nil), vm20Model(t))
	recs := vm20Out(t, rep, "us_stat/vm20.allocation").VM20Records
	if len(recs) == 0 {
		t.Fatal("no records allocated")
	}
	for _, u := range vm20Units {
		_, parts := vm20GroupOf(t, rep, "minimum", u)
		for _, p := range parts {
			sum, npr := 0.0, 0.0
			for _, r := range recs {
				if r.Group == p.Group && r.Category == p.Category {
					sum += r.Reserve
					npr += r.NPR
				}
			}
			if math.Abs(sum-p.Reserve) > 1e-6*math.Max(1, p.Reserve) || math.Abs(npr-p.NPR) > 1e-6*math.Max(1, p.NPR) {
				t.Errorf("%s %s: policies' reserves %v (NPRs %v), the group's %v (%v)", u, p.Category, sum, npr, p.Reserve, p.NPR)
			}
			for _, r := range recs {
				if r.Group != p.Group || r.Category != p.Category {
					continue
				}
				if want := r.NPR + p.Excess*r.NPR/p.NPR; math.Abs(r.Reserve-want) > 1e-6*math.Max(1, want) {
					t.Errorf("%s: reserve %v, want %v", r.ID, r.Reserve, want)
				}
				if u == "wb/all_other" && r.Reserve != r.NPR {
					t.Errorf("%s: no excess, yet reserve %v is not its NPR %v", r.ID, r.Reserve, r.NPR)
				}
			}
		}
	}
	// The blocks' and the entity's are the policies' sums.
	block := map[string]float64{}
	for _, r := range recs {
		block[r.Block] += r.Reserve
	}
	for b, v := range block {
		if got := vm20Value(t, rep, "us_stat/vm20.reserve/block="+b); math.Abs(got-v) > 1e-6*v {
			t.Errorf("block %s: %v, policies %v", b, got, v)
		}
	}
}

// US4 §6.8: the YRT-ceded term group, net and gross: the gross SERT spreads
// by scenario so the gross group fails it and runs its SR while the net
// passes and does not (8.D.2.a); the credit is pre less post.
func TestVM20GrossAndNet(t *testing.T) {
	base := vm20Gates(t)
	solveHook(t, func(c solveCall) float64 {
		if k := vm20CallOf(t, c); k.set == "sert" && k.gross && k.lines == "vm20_term" {
			return 1000 + 50000*float64(k.scenario)
		}
		return base(c)
	})
	_, _, rep := vm20Run(t, vm20Setup(t, nil), vm20Model(t))
	if vm20Ran(t, rep, "us_stat/vm20.sr/unit=tb/term") || !vm20Ran(t, rep, "us_stat/vm20.sr_gross/unit=tb/term") {
		t.Error("the term group's gates: want the gross SR alone")
	}
	pre, _ := vm20GroupOf(t, rep, "minimum_gross", "tb/term")
	post, _ := vm20GroupOf(t, rep, "minimum", "tb/term")
	if want := vm20Hand(t, rep, "tb/term", "_gross", true, 0, 0); math.Abs(pre-want) > 1e-6*want {
		t.Errorf("pre-reinsurance %v, by hand %v", pre, want)
	}
	// The entity's credit (only the term group is ceded) is pre less post.
	credit := 0.0
	for _, sc := range vm20Out(t, rep, "us_stat/vm20.allocation").Scalars {
		if sc.Name == "vm20_credit" {
			credit += sc.Value
		}
	}
	if math.Abs(credit-(pre-post)) > 1e-6*pre || pre == post {
		t.Errorf("credit %v, pre %v, post %v", credit, pre, post)
	}
}

// US4 §6.1: each policy's NPR in the chapter (vm20_reserves' pre-reinsurance
// NPR, the gross NPR) equals US1b's and US1c's for the same records: the
// fixture lines' policy summaries on the US1b term and US1c All Other and
// ULSG bases (the same Moody's series and seed), read from
// policy_summary.csv; the minimum NPR is less the credit, which the YRT-ceded
// term record has.
func TestVM20NPRPerPolicy(t *testing.T) {
	solveHook(t, vm20Gates(t))
	m := vm20Model(t)
	_, _, rep := vm20Run(t, vm20Setup(t, nil), m)
	us, _ := filepath.Abs("../../testdata/us_stat")
	bases := map[string]string{"vm20_term": "fixture_vm20_reserves.yaml", "vm20_ulsg": "fixture_vm20_other_reserves.yaml", "vm20_wl_u": "fixture_vm20_other_reserves.yaml", "vm20_wl": "fixture_vm20_other_reserves.yaml"}
	want := map[string]map[string]string{}
	for line, b := range bases {
		v, err := m.RecordResults(context.Background(), runner.LineRun{Line: line, ReserveBasis: filepath.Join(us, b)}, []string{"opening_reserve"})
		if err != nil {
			t.Fatal(err)
		}
		want[line] = v["opening_reserve"]
	}
	recs := vm20Out(t, rep, "us_stat/vm20.allocation").VM20Records
	credited := 0
	for _, r := range recs {
		w, err := strconv.ParseFloat(want[r.Line][r.ID], 64)
		if err != nil {
			t.Fatalf("%s %s: %v", r.Line, r.ID, err)
		}
		if math.Abs(r.NPRPre-w) > 1e-6*math.Max(1, w) {
			t.Errorf("%s %s: NPR %v, US1b/US1c's %v", r.Line, r.ID, r.NPRPre, w)
		}
		if r.NPR < r.NPRPre-1e-9 {
			credited++
		}
	}
	if len(recs) != 11 || credited == 0 {
		t.Errorf("%d records, %d with a credit for reinsurance", len(recs), credited)
	}
}

// US4 §6.6: two categories in one block, one elected exclusion test group
// over it (ULSG and whole life), failing the SET: its DR (3,000) is
// allocated to the categories in proportion to their own DRs (1,000 and
// 500: 2,000 and 1,000; 4.C); each category takes its own stand-alone SR
// (6,000 and 2,500; 5.G), not the group's 9,000.
func TestVM20TwoCategories(t *testing.T) {
	solveHook(t, func(c solveCall) float64 {
		k := vm20CallOf(t, c)
		both := k.lines == "vm20_ulsg,vm20_wl_u"
		switch {
		case k.set == "sert" && both:
			return 1000 + 50000*float64(k.scenario)
		case k.set == "sert":
			return 1000
		case k.set == "dr" && both:
			return 3000
		case k.set == "dr" && k.lines == "vm20_ulsg":
			return 1000
		case k.set == "dr" && k.lines == "vm20_wl_u":
			return 500
		case k.set == "sr" && both:
			return 9000
		case k.set == "sr" && k.lines == "vm20_ulsg":
			return 6000
		case k.set == "sr" && k.lines == "vm20_wl_u":
			return 2500
		}
		return 100
	})
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_ub", Blocks: []string{"ub"}}}
	})
	_, _, rep := vm20Run(t, setup, vm20Model(t))
	_, parts := vm20GroupOf(t, rep, "minimum", "g_ub")
	if len(parts) != 2 {
		t.Fatalf("parts %+v", parts)
	}
	want := map[string][2]float64{"ulsg": {2000, 6000}, "all_other": {1000, 2500}}
	for _, p := range parts {
		w := want[p.Category]
		if !p.HasDR || !p.HasSR || math.Abs(p.DR-w[0]) > 1e-9 || p.SR != w[1] {
			t.Errorf("%s: DR %v SR %v, want %v", p.Category, p.DR, p.SR, w)
		}
	}
	for _, u := range []string{"g_ub/ulsg", "g_ub/all_other"} {
		if !vm20Ran(t, rep, "us_stat/vm20.dr_category/unit="+u) || !vm20Ran(t, rep, "us_stat/vm20.sr_category/unit="+u) {
			t.Errorf("%s: its own DR and SR did not run", u)
		}
	}
}

// US4 §6.6's 4.C on real solves (OT1a): the elected group over the block of
// ULSG and whole life, every test run for real. It passes the SET and, a
// ULSG group, not the DET: its DR runs and its SR does not. The group's DR
// (the larger of its two strategies) is allocated to the two categories in
// proportion to each category's own DR, solved for real on its own lines;
// the parts sum to the group's. (5.G on real solves:
// TestVM20StandAloneSRReal.)
func TestVM20TwoCategoriesReal(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_ub", Blocks: []string{"ub"}}}
	})
	_, req, rep := vm20Run(t, setup, vm20Model(t))
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	group := vm20Value(t, rep, "us_stat/vm20.dr_max/unit=g_ub")
	own := map[string]float64{}
	total := 0.0
	for _, cat := range []string{"ulsg", "all_other"} {
		own[cat] = vm20Value(t, rep, "us_stat/vm20.dr_category/unit=g_ub/"+cat)
		total += own[cat]
	}
	_, parts := vm20GroupOf(t, rep, "minimum", "g_ub")
	if len(parts) != 2 || group <= 0 || own["ulsg"] <= 0 || own["all_other"] >= 0 || total <= 0 {
		t.Fatalf("group DR %v, own %v, parts %+v", group, own, parts)
	}
	sum := 0.0
	for _, p := range parts {
		want := group * own[p.Category] / total
		if !p.HasDR || p.HasSR || math.Abs(p.DR-want) > 1e-9*math.Abs(want) {
			t.Errorf("%s: DR %v (has SR %v), want the group's %v × %v / %v = %v", p.Category, p.DR, p.HasSR, group, own[p.Category], total, want)
		}
		sum += p.DR
	}
	if math.Abs(sum-group) > 1e-9*group {
		t.Errorf("the categories' DRs sum to %v, the group's is %v", sum, group)
	}
}

// vm20SetFile is the interest scenario file the chapter wrote for a named
// set of the market snapshot.
func vm20SetFile(t *testing.T, set string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(vm20Sets, "*", "market_"+set+".yaml"))
	if len(files) != 1 {
		t.Fatalf("scenario set %s: %v", set, files)
	}
	return files[0]
}

// US4 §6.2: the term block's DR (solved for real on the fixture's
// holdings) equals a direct asset-side collar solve of the same block on
// scenario 12 with the same arguments typed out here: collar 98% / 102%,
// its upper end at least the group's NPR net of its deferred premium asset
// (7.D.3, summed here from the NPR step's records), the terminal month,
// and the earned rate with the borrowing-rate fallback under VM-20's asset rules; and, with the SET not run, its SR is
// CTE 70 of its kept scenario reserves computed here.
func TestVM20TermDRAndSR(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	ctx := context.Background()
	m := vm20Model(t)
	_, _, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) { c.Tests = map[string]bool{"run_set": false} }), m)
	got := vm20Value(t, rep, "us_stat/vm20.dr/unit=tb/term")
	ov, err := assets.LoadOverlay(filepath.Join(vm20Dir, "vm20_rules.yaml")) // the valuation's asset rules
	if err != nil {
		t.Fatal(err)
	}
	pe := filepath.Join(vm20Dir, "pe.yaml") // the prudent-estimate overlay, the term line's lapse margin
	v, err := m.ProjectLine(ctx, runner.LineRun{Line: "vm20_term", Sensitivity: pe})
	if err != nil {
		t.Fatal(err)
	}
	upper := vm20NPRNet(t, rep, "tb/term", false)
	out, err := m.SolveBlock(ctx, runner.BlockSolve{Block: "tb", Scenarios: []int{1}, Overlay: ov, Interest: vm20SetFile(t, "vm20_deterministic"), Sensitivity: pe,
		Target: &assets.Collar{
			Low: 0.98, High: 1.02, UpperAtLeast: &upper, Observation: assets.ObserveEnd,
			Discount: assets.Discount{Kind: assets.DiscountEarnedRate}, EarnedBaseShare: assets.CollarEarnedBaseShareDefault,
			NoEarnedBase: assets.NoEarnedBaseBorrowingRate, Statistic: assets.Statistic{Kind: assets.StatisticNone},
		},
		Results: []map[string]*runner.LineValue{{"vm20_term": v}}})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Settled || got != out.Reserve || got <= 0 {
		t.Errorf("chapter's term DR %v, the direct solve's %v (settled %v)", got, out.Reserve, out.Settled)
	}
	sr := vm20Out(t, rep, "us_stat/vm20.sr/unit=tb/term/block=tb")
	var kept []float64
	for _, s := range sr.ScenarioScalars {
		if strings.HasSuffix(s.Name, KeptReserve) {
			kept = append(kept, s.Value)
		}
	}
	if len(kept) < 2 || len(sr.Scalars) != 1 {
		t.Fatalf("SR %+v", sr)
	}
	// CTE 70: the mean of the largest 30% of the scenario reserves, a
	// fractional scenario taking its share.
	sort.Sort(sort.Reverse(sort.Float64Slice(kept)))
	k := 0.3 * float64(len(kept))
	sum, left := 0.0, k
	for _, x := range kept {
		w := math.Min(1, left)
		if w <= 0 {
			break
		}
		sum += w * x
		left -= w
	}
	if want := sum / k; math.Abs(sr.Scalars[0].Value-want) > 1e-9*math.Abs(want) {
		t.Errorf("SR %v, CTE 70 of the kept %v by hand %v", sr.Scalars[0].Value, kept, want)
	}
}

// InformationFunctions (the analysis of change takes no movement of their
// scalars) are each a registered derived function.
func TestInformationFunctionsRegistered(t *testing.T) {
	reg := registry(t)
	for _, fn := range InformationFunctions {
		if f, ok := reg.Function(fn); !ok || f.Use != plan.UseDerived {
			t.Errorf("%s is not a registered derived function", fn)
		}
	}
}

// vm20NPRNet is a group's NPR net of its deferred premium asset, from the
// NPR step's records: each policy's minimum NPR (net of the credit for
// reinsurance ceded), or pre the NPR before reinsurance, less its deferred
// premium asset.
func vm20NPRNet(t *testing.T, rep *rungraph.Report, unit string, pre bool) float64 {
	t.Helper()
	sum := 0.0
	recs := vm20Out(t, rep, "us_stat/vm20.npr/unit="+unit).Records
	if len(recs) == 0 {
		t.Fatalf("%s: the NPR step has no records", unit)
	}
	for _, v := range recs {
		if pre {
			sum += v.Gross - v.DPA
		} else {
			sum += v.Value - v.DPA
		}
	}
	return sum
}

// OT1a, P1 (VM-20 7.D.3): every solve of an exclusion test group (the
// exclusion test's, the DR's and the SR's, under both strategies, net and
// gross) is given the collar 98% / 102% with its upper end at least the
// group's NPR net of its deferred premium asset: net of the credit for
// reinsurance for a net solve, before it for a gross one (the YRT-ceded
// term group's two differ). A solve by category (4.C, 5.G) is given the
// category's own.
func TestVM20CollarUpperEnd(t *testing.T) {
	calls := solveHook(t, vm20Gates(t))
	_, _, rep := vm20Run(t, vm20Setup(t, nil), vm20Model(t))
	units := map[string]string{"vm20_term": "tb/term", "vm20_ulsg": "ub/ulsg", "vm20_wl_u": "ub/all_other", "vm20_wl": "wb/all_other"}
	seen := map[string]int{}
	for _, c := range *calls {
		k := vm20CallOf(t, c)
		unit, col := units[k.lines], c.bs.Target.(*assets.Collar)
		if unit == "" {
			t.Fatalf("a solve of %s", k.lines)
		}
		want := vm20NPRNet(t, rep, unit, k.gross)
		if col.Low != 0.98 || col.High != 1.02 || col.UpperAtLeast == nil || math.Abs(*col.UpperAtLeast-want) > 1e-9*math.Abs(want) || want <= 0 {
			t.Errorf("%+v: collar %v / %v, upper end at least %v; want the NPR net of the premium asset %v", k, col.Low, col.High, col.UpperAtLeast, want)
		}
		seen[unit+" "+k.set]++
	}
	for _, key := range []string{"tb/term sert", "tb/term dr", "ub/ulsg sert", "ub/ulsg dr", "ub/ulsg sr", "ub/all_other sert", "wb/all_other sert"} {
		if seen[key] == 0 {
			t.Errorf("no solve of %s", key)
		}
	}
	if net, gross := vm20NPRNet(t, rep, "tb/term", false), vm20NPRNet(t, rep, "tb/term", true); net >= gross {
		t.Errorf("the term group's NPR net of reinsurance %v is not below its NPR before it %v", net, gross)
	}
	// One elected group over the block of two categories: the group's
	// solves are given the group's amount, each category's own solves the
	// category's (the two sum to the group's).
	*calls = nil
	_, _, rep = vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_ub", Blocks: []string{"ub"}}}
		c.Tests = map[string]bool{"run_set": false}
	}), vm20Model(t))
	group, category := 0, 0
	for _, c := range *calls {
		k := vm20CallOf(t, c)
		col := c.bs.Target.(*assets.Collar)
		switch k.lines {
		case "vm20_ulsg,vm20_wl_u":
			group++
			if want := vm20NPRNet(t, rep, "g_ub", k.gross); col.UpperAtLeast == nil || math.Abs(*col.UpperAtLeast-want) > 1e-9*want {
				t.Errorf("%+v: upper end at least %v, want %v", k, col.UpperAtLeast, want)
			}
		case "vm20_ulsg", "vm20_wl_u":
			category++
			unit := map[string]string{"vm20_ulsg": "g_ub/ulsg", "vm20_wl_u": "g_ub/all_other"}[k.lines]
			want := 0.0
			for _, v := range vm20Out(t, rep, "us_stat/vm20.npr_category/unit="+unit).Records {
				want += v.Value - v.DPA
			}
			if col.UpperAtLeast == nil || math.Abs(*col.UpperAtLeast-want) > 1e-9*want || want <= 0 || col.Low != 0.98 || col.High != 1.02 {
				t.Errorf("%+v: a category's own solve with the upper end at least %v, want its own NPR net of the premium asset %v", k, col.UpperAtLeast, want)
			}
		}
	}
	if group == 0 || category == 0 {
		t.Errorf("%d group solves, %d category solves", group, category)
	}
	byCat := 0.0
	for _, u := range []string{"g_ub/ulsg", "g_ub/all_other"} {
		for _, v := range vm20Out(t, rep, "us_stat/vm20.npr_category/unit="+u).Records {
			byCat += v.Value - v.DPA
		}
	}
	if want := vm20NPRNet(t, rep, "g_ub", false); math.Abs(byCat-want) > 1e-9*want {
		t.Errorf("the categories' NPR net of the premium asset sum to %v, the group's is %v", byCat, want)
	}
}

// US4 kickback 1: a term group listed as certified through the DET still
// runs its DR (6.B.1.b), said once in the information; its minimum reserve
// is not the NPR alone.
func TestVM20TermCertifiedRunsDR(t *testing.T) {
	solveHook(t, vm20Gates(t))
	_, _, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) { c.DetCertified = []string{"tb/term"} }), vm20Model(t))
	if !vm20Ran(t, rep, "us_stat/vm20.dr/unit=tb/term") {
		t.Fatal("the certified term group's DR did not run")
	}
	if _, p := vm20GroupOf(t, rep, "minimum", "tb/term"); len(p) != 1 || !p[0].HasDR {
		t.Errorf("term part %+v", p)
	}
	if info := strings.Join(vm20Out(t, rep, "us_stat/vm20.det_ok/unit=tb/term").Information, " "); !strings.Contains(info, "VM-20 does not exclude Term from the deterministic reserve") {
		t.Errorf("no information line: %q", info)
	}
}

// US4 kickback 1: a group of two categories certified through both tests
// runs no DR or SR of its categories.
func TestVM20CategoriesGated(t *testing.T) {
	solveHook(t, func(solveCall) float64 { return 100 })
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_ub", Blocks: []string{"ub"}}}
		c.SetCertified, c.DetCertified = []string{"g_ub"}, []string{"g_ub"}
		c.NonMaterialSG = []string{"g_ub"}
	})
	_, _, rep := vm20Run(t, setup, vm20Model(t))
	for _, id := range []string{"dr_category", "sr_category", "dr_category_gross", "sr_category_gross"} {
		for _, u := range []string{"g_ub/ulsg", "g_ub/all_other"} {
			if vm20Ran(t, rep, "us_stat/vm20."+id+"/unit="+u) {
				t.Errorf("%s ran for the certified %s", id, u)
			}
		}
	}
}

// US4 kickback 1 (P8): the general allocate step takes a step's per-record
// values as its driver (by: step:<id>): the total to every record of the
// step, pro rata to the record's value, each at the record level.
func TestAllocateByStepRecords(t *testing.T) {
	m := excModel(t, false)
	body := `format_version: 1
regime: s
steps:
  - {id: base, kind: run, scope: {line: [term]}}
  - {id: npr, kind: derived, fn: formula_reserve, of: [base], args: {method: line, records: true}, scope: {line: [term]}}
  - {id: total, kind: derived, fn: scale, args: {by: 1000}}
  - {id: alloc, kind: compose, fn: allocate, of: [total], by: "step:npr"}
`
	_, _, rep := excRun(t, reporting.Setup{}, body, m, Inputs{})
	recs := excResult(t, rep, "s/npr").Records
	parts := excResult(t, rep, "s/alloc").Scalars
	sum := 0.0
	for _, r := range recs {
		sum += r.Value
	}
	if len(recs) == 0 || len(parts) != len(recs) || sum <= 0 {
		t.Fatalf("records %d, parts %+v", len(recs), parts)
	}
	for i, r := range recs {
		want := 1000 * r.Value / sum
		if p := parts[i]; p.Owner != r.Line+"/"+r.ID || p.Level != runner.LevelRecord || math.Abs(p.Value-want) > 1e-9 {
			t.Errorf("record %s: %+v, want %v", r.ID, p, want)
		}
	}
}

// US4 kickback 1 (§6.5, §6.8 on real solves): the term block, YRT-ceded,
// solved for real (the company's asset rules on made-up NAIC tables, the
// prudent-estimate overlay), its SET not run so its DR and SR run under
// both strategies, net and gross (as every other group's: no group is
// certified). Each reserve is the larger of its two strategies; the
// minimum reserves, pre and post, are 2.A's by hand from the steps'
// results; the credit is pre less post, and the gross DR is not the net's.
func TestVM20TermRealPrePost(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) { c.Tests = map[string]bool{"run_set": false} })
	_, _, rep := vm20Run(t, setup, vm20Model(t))
	for _, sfx := range []string{"", "_gross"} {
		for _, k := range []string{"dr", "sr"} {
			company := vm20Value(t, rep, "us_stat/vm20."+k+sfx+"/unit=tb/term")
			alt := vm20Value(t, rep, "us_stat/vm20."+k+"_alt"+sfx+"/unit=tb/term")
			if got := vm20Value(t, rep, "us_stat/vm20."+k+"_max"+sfx+"/unit=tb/term"); got != math.Max(company, alt) || company == alt {
				t.Errorf("%s%s: %v, company %v, alternative %v", k, sfx, got, company, alt)
			}
		}
	}
	if net, gross := vm20Value(t, rep, "us_stat/vm20.dr/unit=tb/term"), vm20Value(t, rep, "us_stat/vm20.dr_gross/unit=tb/term"); net == gross {
		t.Errorf("the gross DR %v is the net's", gross)
	}
	pre, _ := vm20GroupOf(t, rep, "minimum_gross", "tb/term")
	post, _ := vm20GroupOf(t, rep, "minimum", "tb/term")
	if want := vm20Hand(t, rep, "tb/term", "_gross", true, 0, 0); math.Abs(pre-want) > 1e-6*want {
		t.Errorf("pre-reinsurance %v, by hand %v", pre, want)
	}
	if want := vm20Hand(t, rep, "tb/term", "", false, 0, 0); math.Abs(post-want) > 1e-6*want {
		t.Errorf("post-reinsurance %v, by hand %v", post, want)
	}
	credit := 0.0
	for _, sc := range vm20Out(t, rep, "us_stat/vm20.allocation").Scalars {
		if sc.Name == "vm20_credit" {
			credit += sc.Value
		}
	}
	if math.Abs(credit-(pre-post)) > 1e-6*pre || pre == post {
		t.Errorf("credit %v, pre %v, post %v", credit, pre, post)
	}
}

// US4 kickback 2: GroupWords is any chapter's: categories by the
// chapter's labels (a VM-22-like categories file), an unknown category in
// plain words, an elected group by its name, never recursing.
func TestGroupWordsAnyChapter(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "cats.yaml", "format_version: 1\nunits:\n  name: vm22_category\n  key:\n    - {line: product}\n  labels: {payout: Payout, accumulation: Accumulation}\n")
	p := load(t, registry(t), write(t, dir, "plan.yaml", "format_version: 1\nregime: vm22like\nsteps:\n  - {id: inforce, kind: snapshot, source: inforce}\n  - {id: categories, kind: derived, fn: group, of: [inforce], args: {rules: cats.yaml}}\n"))
	cats := CategoryWords(p)
	for in, want := range map[string]string{
		"ab/payout":                "block ab, Payout",
		"ab/longevity_reinsurance": "block ab, longevity reinsurance",
		"g_one":                    "group g_one",
		"g_one/accumulation":       "group g_one, Accumulation",
		"ab/payout/accumulation":   "block ab, Payout, Accumulation",
		"x/y/z/w":                  "block x/y, z, w",
	} {
		if got := GroupWords(in, []string{"g_one"}, cats); got != want {
			t.Errorf("GroupWords(%q) = %q, want %q", in, got, want)
		}
	}
	if got := GroupWords("ub/payout", nil, nil); got != "block ub, payout" {
		t.Errorf("an unknown category with no labels: %q", got)
	}
}

// US4 kickback 2 (§6.5 on real solves): the SET not run, every group's SR
// runs, solved for real, under the company's strategy and
// the alternative: the term block's company strategy (BBB reinvestment,
// strategy_bbb.yaml) gives the lower reserve, so the alternative binds; the
// ULSG group's (A reinvestment) the higher, so the company's binds.
func TestVM20AlternativeBindsRealSR(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	_, _, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) { c.Tests = map[string]bool{"run_set": false} }), vm20Model(t))
	for unit, altBinds := range map[string]bool{"tb/term": true, "ub/ulsg": false} {
		company := vm20Value(t, rep, "us_stat/vm20.sr/unit="+unit)
		alt := vm20Value(t, rep, "us_stat/vm20.sr_alt/unit="+unit)
		got := vm20Out(t, rep, "us_stat/vm20.sr_max/unit="+unit)
		if len(got.Scalars) != 1 || got.Scalars[0].Value != math.Max(company, alt) || (alt > company) != altBinds {
			t.Errorf("%s: SR %+v, company %v, alternative %v; want the alternative binding %v", unit, got.Scalars, company, alt, altBinds)
		}
		if note := strings.Join(got.Notes, " "); altBinds != strings.Contains(note, "binding variant: Stochastic reserve (alternative strategy)") {
			t.Errorf("%s: notes %q", unit, note)
		}
	}
}

// US4 kickback 2 (§6.6's 5.G on real solves): one elected group over the
// block of ULSG and whole life, the SET not run: each category's
// stand-alone SR is solved for real on its own lines from the block's
// assets, the same as that category's SR when it is its own group (no
// election), and differs from the group's SR.
func TestVM20StandAloneSRReal(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	notRun := func(c *reporting.ChapterChoices) { c.Tests = map[string]bool{"run_set": false} }
	_, _, alone := vm20Run(t, vm20Setup(t, notRun), vm20Model(t))
	_, _, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) {
		notRun(c)
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_ub", Blocks: []string{"ub"}}}
	}), vm20Model(t))
	group := vm20Value(t, rep, "us_stat/vm20.sr/unit=g_ub")
	for _, cat := range []string{"ulsg", "all_other"} {
		got := vm20Value(t, rep, "us_stat/vm20.sr_category/unit=g_ub/"+cat)
		want := vm20Value(t, alone, "us_stat/vm20.sr/unit=ub/"+cat)
		if math.Abs(got-want) > 1e-9*math.Abs(want) || got == group {
			t.Errorf("%s: stand-alone SR %v, its own group's %v, the elected group's %v", cat, got, want, group)
		}
	}
}
