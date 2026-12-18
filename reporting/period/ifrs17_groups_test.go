package period

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The IFRS 17 groups and locked-in curves (IF2a), on the shipped plan:
// the payout case first, then the mixed fixture.

// ifrs17GroupsOf is a close's groups.csv rows of the IFRS 17 rule set, by line
// and record id ("line/id").
func ifrs17GroupsOf(t *testing.T, p *Period) map[string]string {
	t.Helper()
	g, err := readGroups(filepath.Join(p.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range g.Rows() {
		if r.Rules == "ifrs17_groups" {
			out[r.Line+"/"+r.ID] = r.Unit
		}
	}
	return out
}

// inforceRows are an in-force file's header and its rows by id.
func inforceRows(t *testing.T, path string) (string, map[string]string, []string) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(readText(t, path), "\n"), "\n")
	rows := map[string]string{}
	var ids []string
	for _, l := range lines[1:] {
		id, _, _ := strings.Cut(l, ",")
		rows[id] = l
		ids = append(ids, id)
	}
	return lines[0], rows, ids
}

// column is a row's value under the header's name.
func column(t *testing.T, header, row, name string) string {
	t.Helper()
	i := slices.Index(strings.Split(header, ","), name)
	if i < 0 {
		t.Fatalf("no column %s in %q", name, header)
	}
	return strings.Split(row, ",")[i]
}

// lockedCurve is a unit's locked-in curve as the close kept it: the ref
// its locked step's member gives (the close's balances write keeps it),
// read back from the blob store.
func lockedCurve(t *testing.T, f *Folder, run *RunResult, unit string, months int) (string, []float64) {
	t.Helper()
	r := reportResult(t, run.Report, "ifrs17/locked/unit="+unit)
	ref := r.Refs["locked_in_curve"]
	if ref == "" {
		t.Fatalf("%s: no locked-in curve (%+v)", unit, r)
	}
	found := false
	closing := reportResult(t, run.Report, "ifrs17/close")
	for _, b := range closing.Balances {
		if b.Name == "locked_in_curve" && b.Kind == "curve" && b.Ref == ref && b.Unit == unit {
			found = true
		}
	}
	if !found {
		t.Errorf("%s: the curve is not written by the close as the unit's balance: %+v", unit, closing.Balances)
	}
	snap, err := scenarios.LoadSnapshot(f.st.Path(store.Hash(ref)))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Curves) != 1 {
		t.Fatalf("%s: %d curves in the file", unit, len(snap.Curves))
	}
	spots, err := snap.Curves[0].SpotsTo(months)
	if err != nil {
		t.Fatal(err)
	}
	return ref, spots
}

// checkCurve compares a kept curve with a market curve plus a premium,
// spot by spot.
func checkCurve(t *testing.T, what string, got, market []float64, premium float64) {
	t.Helper()
	for m := 1; m < len(market); m++ {
		if math.Abs(got[m]-(market[m]+premium)) > 1e-12 {
			t.Errorf("%s: %dm spot %.10f, want %.10f + %.4f", what, m, got[m], market[m], premium)
			return
		}
	}
}

// handRatio is a single record's recognition ratio by hand at a close
// (date): the record alone in a copy of the fixture (sub, its files
// changed by prep when set), valued by the test plan (a group per line)
// at that date so its run's aggregate is the record's; its components at
// the current curve plus premium written out (handFCF), the premiums it
// paid before the close counted in inflows and premiums, no risk
// adjustment load: (FCF − paid) ÷ (premiums + paid).
func handRatio(t *testing.T, sub, date string, prep func(dir string), line, file, header, row, product string, months int, premium, paid float64) float64 {
	t.Helper()
	model, dir := ifrs17Groups(t, sub, "ifrs_rf", "")
	if prep != nil {
		prep(dir)
	}
	write(t, filepath.Join(dir, file), header+"\n"+row+"\n")
	f := open(t, ifrs17Setup(t, model), model)
	res := run(t, newPeriod(t, f, model, date, ""))
	a := unitAggregate(t, res, "ifrs17", line)
	market := filepath.Join(dir, "market", date+".yaml")
	if sub != "" {
		market = filepath.Join(dir, "..", "market", date+".yaml")
	}
	h := handFCF(a, handDiscount(curveSpots(t, market, "ifrs_rf", months), premium), productBasis[product])
	den := h["premiums"] + paid
	if den == 0 {
		den = h["outflows"]
	}
	return (h["fcf_pv"] - paid) / den
}

// band is a ratio's profitability label on the shipped rules: above 0
// onerous; from −margin (exclusive) to 0 other; at or below −margin no
// significant risk (margin nil: none).
func band(ratio float64, margin *float64) string {
	switch {
	case ratio > 0:
		return "onerous"
	case margin != nil && ratio <= -*margin:
		return "no_significant_risk"
	}
	return "other"
}

func TestIFRS17GroupsPayout(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "payout")
	f, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	header, rows, ids := inforceRows(t, filepath.Join(dir, "inforce", "spia.csv"))
	groups := ifrs17GroupsOf(t, p)
	if len(groups) != len(ids) {
		t.Fatalf("%d records grouped, the file has %d: %v", len(groups), len(ids), groups)
	}
	// Each record's ratio by hand puts it in the band its group says.
	units := map[string]bool{}
	for _, id := range ids {
		paid, err := strconv.ParseFloat(column(t, header, rows[id], "premiums_paid"), 64)
		if err != nil {
			t.Fatal(err)
		}
		ratio := handRatio(t, "payout", "2026-01-31", nil, "spia", "inforce/spia.csv", header, rows[id], "spia", 45*12, 0, paid)
		if want := "payout/spia/2026/" + band(ratio, nil) + "/payout_co"; groups["spia/"+id] != want {
			t.Errorf("%s: group %s, by hand (ratio %.6f) %s", id, groups["spia/"+id], ratio, want)
		}
		units[groups["spia/"+id]] = true
	}
	t.Logf("payout groups: %v", slices.Sorted(maps.Keys(units)))
	rf := ifrs17Requirements(t, p)
	if slices.ContainsFunc(rf.Information, func(s string) bool { return strings.Contains(s, "fresh start") }) {
		t.Errorf("a fresh-start line, every contract issued in the fiscal year: %q", rf.Information)
	}
	if !slices.Contains(rf.Information, compile.IFRS17NoRALoadText("spia", true)) {
		t.Errorf("no line for the onerous test without a risk adjustment load: %q", rf.Information)
	}
	// Each group's locked-in curve is the close's curve (the line has no
	// illiquidity premium), and the locked-in pass reads it: at the
	// group's first close it gives the current pass's value.
	market := curveSpots(t, filepath.Join(dir, "..", "market", "2026-01-31.yaml"), "ifrs_rf", 45*12)
	for unit := range units {
		_, spots := lockedCurve(t, f, run, unit, 45*12)
		checkCurve(t, unit, spots, market, 0)
		if got, want := scalar(t, p.Dir, "ifrs17/fcf_locked/unit="+unit), scalar(t, p.Dir, "ifrs17/fcf_current/unit="+unit); !nearCent(got, want) {
			t.Errorf("%s: fcf_locked %.2f, fcf_current %.2f at the group's first close", unit, got, want)
		}
	}

	// The premiums paid rebuilt from the premium (no premiums_paid field)
	// give the same groups.
	model2, _, dir2 := ifrs17Fixture(t, "payout")
	layout := filepath.Join(dir2, "..", "inforce", "spia_layout.yaml")
	text := readText(t, layout)
	if !strings.Contains(text, "  premiums_paid:     {column: premiums_paid}\n") {
		t.Fatal("the layout's premiums_paid line moved")
	}
	write(t, layout, strings.Replace(text, "  premiums_paid:     {column: premiums_paid}\n", "  modal_premium:     {column: premiums_paid}\n", 1))
	_, p2, run2 := ifrs17Close(t, model2)
	if len(run2.Failed) > 0 {
		t.Fatalf("failed %v", run2.Failed)
	}
	if g2 := ifrs17GroupsOf(t, p2); !mapsEqual(groups, g2) {
		t.Errorf("rebuilt premiums paid: groups %v, with the field %v", g2, groups)
	}
}

// mixedProducts are the mixed fixture's lines: product, the first two
// parts of its cohorts' labels (block and product type, IP1 §4.1) and
// in-force file.
var mixedProducts = map[string]struct{ product, prefix, file string }{
	"term": {"term", "general/term", "term.csv"}, "wl": {"whole_life", "general/whole_life", "wl.csv"},
	"spia": {"spia", "general/spia", "spia.csv"}, "term_coins": {"term", "deal_t/term", "term_coins.csv"},
}

// handPaid is a record's premiums paid before the close that count
// (P20, P22): a record issued in the period (on or after start) paid its
// single premium (premiums_paid) or, annual premiums, one at each policy
// anniversary on or before the close; a record issued before has none.
func handPaid(t *testing.T, header, row string, start, close time.Time) float64 {
	t.Helper()
	issued, err := time.Parse(yamlx.DateLayout, column(t, header, row, "issue_date"))
	if err != nil {
		t.Fatal(err)
	}
	if issued.Before(start) {
		return 0
	}
	if slices.Contains(strings.Split(header, ","), "premiums_paid") {
		v, err := strconv.ParseFloat(column(t, header, row, "premiums_paid"), 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if column(t, header, row, "premium_mode") != "annual" {
		t.Fatalf("hand premiums paid: annual premiums only (%q)", row)
	}
	p, err := strconv.ParseFloat(column(t, header, row, "modal_premium"), 64)
	if err != nil {
		t.Fatal(err)
	}
	paid := 0.0
	for k := 0; !issued.AddDate(0, k, 0).After(close); k += 12 {
		paid += p
	}
	return paid
}

// setIFRS17 adds keys under the valuation file's ifrs17: key (keys: lines
// of two-space indented YAML) and its line keys (lines: line → its keys).
func setIFRS17(t *testing.T, dir, keys string, lines map[string]string) {
	t.Helper()
	path := filepath.Join(dir, "valuations", "ifrs17.yaml")
	text := readText(t, path)
	if !strings.Contains(text, "ifrs17:\n  lines:\n    term: {}\n") {
		t.Fatal("the mixed fixture's ifrs17: key moved")
	}
	repl := "ifrs17:\n" + keys + "  lines:\n    term: {}\n"
	for _, l := range slices.Sorted(maps.Keys(lines)) {
		repl += "    " + l + ": {" + lines[l] + "}\n"
	}
	write(t, path, strings.Replace(text, "ifrs17:\n  lines:\n    term: {}\n", repl, 1))
}

// mixedMargin is the no-significant-risk margin the mixed tests give.
const mixedMargin = 0.3

func TestIFRS17Groups(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "")
	setIFRS17(t, dir, fmt.Sprintf("  groups: {no_significant_risk_margin: %v}\n", mixedMargin), nil)
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	groups := ifrs17GroupsOf(t, p)
	start, close := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	margin := mixedMargin
	bands, cohorts := map[string]bool{}, map[string]bool{}
	checked := map[string]bool{}
	n := 0
	for _, line := range slices.Sorted(maps.Keys(mixedProducts)) {
		lp := mixedProducts[line]
		header, rows, ids := inforceRows(t, filepath.Join(dir, "inforce", lp.file))
		for _, id := range ids {
			n++
			unit, ok := groups[line+"/"+id]
			if !ok {
				t.Errorf("%s %s: no group", line, id)
				continue
			}
			parts := strings.Split(unit, "/")
			cohort := column(t, header, rows[id], "issue_date")[:4]
			if len(parts) != 5 || parts[0]+"/"+parts[1] != lp.prefix || parts[2] != cohort || parts[4] != "ifrs_co" {
				t.Errorf("%s %s: cohort %s, want %s/%s/<profitability>/ifrs_co", line, id, unit, lp.prefix, cohort)
				continue
			}
			bands[parts[3]], cohorts[parts[2]] = true, true
			// A record issued before the period starts fresh: Other, not
			// tested for a loss (IP1 §1.1).
			if issued, err := time.Parse("2006-01-02", column(t, header, rows[id], "issue_date")); err == nil && issued.Before(start) {
				if parts[3] != "other" {
					t.Errorf("%s %s issued %s, before the period: group %s, want other", line, id, issued.Format("2006-01-02"), unit)
				}
				continue
			}
			// The first record of each group by hand: its ratio (the
			// record alone, valued at the current curve) in its band.
			if checked[unit] {
				continue
			}
			checked[unit] = true
			ratio := handRatio(t, "", "2026-01-31", nil, line, filepath.Join("inforce", lp.file), header, rows[id], lp.product, 15*12, 0, handPaid(t, header, rows[id], start, close))
			t.Logf("%s %s: ratio %.6f, group %s", line, id, ratio, unit)
			if want := band(ratio, &margin); parts[3] != want {
				t.Errorf("%s %s: group %s, by hand (ratio %.6f) %s", line, id, unit, ratio, want)
			}
		}
	}
	if len(groups) != n {
		t.Errorf("%d records grouped, the files have %d", len(groups), n)
	}
	for _, b := range []string{"no_significant_risk", "other", "onerous"} {
		if !bands[b] {
			t.Errorf("no record in a %s group (the fixture holds one of each)", b)
		}
	}
	if len(cohorts) < 2 {
		t.Errorf("cohorts %v: the fixture holds two or more", cohorts)
	}
	// A first close with contracts issued before the fiscal year: the
	// fresh-start line, once.
	rf := ifrs17Requirements(t, p)
	if want := compile.IFRS17FreshStartText(start); !slices.Contains(rf.Information, want) {
		t.Errorf("no fresh-start line %q: %q", want, rf.Information)
	}
}

// ifrs17Second signs the mixed fixture's first close and runs the second
// (2026-04-30) on the in-force files of the records issued to April.
func ifrs17Second(t *testing.T, f *Folder, model Model) (*Period, *RunResult) {
	t.Helper()
	sign(t, f, "2026-01-31")
	text := readText(t, model.Projection)
	for _, lp := range mixedProducts {
		if !strings.Contains(text, "inforce: inforce/"+lp.file+"\n") {
			t.Fatalf("the projection file's %s line moved", lp.file)
		}
		text = strings.Replace(text, "inforce: inforce/"+lp.file+"\n", "inforce: inforce/2026-04-30/"+lp.file+"\n", 1)
	}
	write(t, model.Projection, text)
	p := newPeriod(t, f, model, "2026-04-30", "2026-01-31")
	return p, run(t, p)
}

// lineOfCohort is the mixed fixture's line of a cohort (its label's block
// and product parts).
func lineOfCohort(t *testing.T, unit string) string {
	t.Helper()
	parts := strings.Split(unit, "/")
	if len(parts) < 2 {
		t.Fatalf("%s is no cohort's label", unit)
	}
	prefix := parts[0] + "/" + parts[1]
	if prefix == "deal_t/whole_block" {
		return "term_coins" // TestIFRS17LockedInCurve's second close
	}
	for line, lp := range mixedProducts {
		if lp.prefix == prefix {
			return line
		}
	}
	t.Fatalf("no line of the cohort %s", unit)
	return ""
}

// halveSpiaMortality is an assumption change that makes payout annuities
// dearer: the spia line's mortality scaled by 0.5.
func halveSpiaMortality(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, "assumptions", "spia.yaml")
	text := readText(t, path)
	if !strings.Contains(text, "  scalar: 1.00\n") {
		t.Fatal("the spia mortality scalar moved")
	}
	write(t, path, strings.Replace(text, "  scalar: 1.00\n", "  scalar: 0.50\n", 1))
}

func TestIFRS17GroupsSticky(t *testing.T) {
	margin := fmt.Sprintf("  groups: {no_significant_risk_margin: %v}\n", mixedMargin)
	model, _, dir := ifrs17Fixture(t, "")
	setIFRS17(t, dir, margin, nil)
	f, p1, run1 := ifrs17Close(t, model)
	if len(run1.Open) > 0 || len(run1.Failed) > 0 {
		t.Fatalf("open %v failed %v", run1.Open, run1.Failed)
	}
	g1 := ifrs17GroupsOf(t, p1)
	// The change would move records: a first close on it groups them
	// differently.
	model3, _, dir3 := ifrs17Fixture(t, "")
	setIFRS17(t, dir3, margin, nil)
	halveSpiaMortality(t, dir3)
	_, p3, _ := ifrs17Close(t, model3)
	g3 := ifrs17GroupsOf(t, p3)
	var moved []string
	for id, u := range g1 {
		if g3[id] != u {
			moved = append(moved, id)
		}
	}
	if len(moved) == 0 {
		t.Fatal("the assumption change moves no record: the test proves nothing")
	}
	// At the second close the records grouped at the first keep their
	// groups, the moved ones among them.
	halveSpiaMortality(t, dir)
	p2, _ := ifrs17Second(t, f, model)
	g2 := ifrs17GroupsOf(t, p2)
	for id, u := range g1 {
		if g2[id] != u {
			t.Errorf("%s: group %s at the second close, %s at the first", id, g2[id], u)
		}
	}
	t.Logf("records that would move: %v", slices.Sorted(slices.Values(moved)))
	// The second close's new records are grouped at its curve: the first
	// new record of each line by hand on the changed assumptions.
	start, close := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)
	m := mixedMargin
	for _, line := range slices.Sorted(maps.Keys(mixedProducts)) {
		lp := mixedProducts[line]
		header, rows, ids := inforceRows(t, filepath.Join(dir, "inforce", "2026-04-30", lp.file))
		for _, id := range ids {
			if _, old := g1[line+"/"+id]; old {
				continue
			}
			ratio := handRatio(t, "", "2026-04-30", func(d string) { halveSpiaMortality(t, d) }, line, filepath.Join("inforce", lp.file), header, rows[id], lp.product, 15*12, 0, handPaid(t, header, rows[id], start, close))
			if want := lp.prefix + "/2026/" + band(ratio, &m) + "/ifrs_co"; g2[line+"/"+id] != want {
				t.Errorf("%s %s (new): group %s, by hand (ratio %.6f) %s", line, id, g2[line+"/"+id], ratio, want)
			}
			break
		}
	}
}

func TestIFRS17LockedInCurve(t *testing.T) {
	premiums := map[string]float64{"term": 0, "wl": 0.002, "spia": 0.004, "term_coins": 0}
	model, _, dir := ifrs17Fixture(t, "")
	setIFRS17(t, dir, fmt.Sprintf("  groups: {no_significant_risk_margin: %v}\n", mixedMargin),
		map[string]string{"wl": "illiquidity_premium: 0.002", "spia": "illiquidity_premium: 0.004"})
	f, p1, run1 := ifrs17Close(t, model)
	if len(run1.Open) > 0 || len(run1.Failed) > 0 {
		t.Fatalf("open %v failed %v", run1.Open, run1.Failed)
	}
	months := 15 * 12
	market1 := curveSpots(t, filepath.Join(dir, "market", "2026-01-31.yaml"), "ifrs_rf", months)
	market2 := curveSpots(t, filepath.Join(dir, "market", "2026-04-30.yaml"), "ifrs_rf", months)
	if slices.Equal(market1, market2) {
		t.Fatal("the market's curve does not move between the closes")
	}
	refs := map[string]string{}
	locked := map[string][]float64{}
	for _, u := range ifrs17GroupsOf(t, p1) {
		if refs[u] != "" {
			continue
		}
		ref, spots := lockedCurve(t, f, run1, u, months)
		checkCurve(t, u+" at the first close", spots, market1, premiums[lineOfCohort(t, u)])
		refs[u], locked[u] = ref, spots
	}
	// The coinsured line's block takes cohorts by whole block from the
	// second close (IP1 §4.5): its new records' cohorts are first
	// recognized there, the records grouped at the first close keep
	// theirs, and the close says so once for the block.
	vpath := filepath.Join(dir, "valuations", "ifrs17.yaml")
	vtext := readText(t, vpath)
	if !strings.Contains(vtext, "ifrs17:\n") {
		t.Fatal("the valuation's ifrs17: key moved")
	}
	write(t, vpath, strings.Replace(vtext, "ifrs17:\n", "ifrs17:\n  blocks:\n    deal_t: {cohorts_by: whole_block}\n", 1))
	p2, run2 := ifrs17Second(t, f, model)
	said := 0
	for _, l := range ifrs17Requirements(t, p2).Information {
		if l == compile.IFRS17CohortsByChangedText("deal_t", "whole_block") {
			said++
		}
	}
	if said != 1 {
		t.Errorf("the block's change of cohorts said %d times, want once", said)
	}
	g1, g2 := ifrs17GroupsOf(t, p1), ifrs17GroupsOf(t, p2)
	for rec, u := range g1 {
		if strings.HasPrefix(u, "deal_t/") && g2[rec] != u {
			t.Errorf("%s: the first close's cohort %s of deal_t is now %s", rec, u, g2[rec])
		}
	}
	fresh := 0
	for _, u := range ifrs17GroupsOf(t, p2) {
		line := lineOfCohort(t, u)
		ref, spots := lockedCurve(t, f, run2, u, months)
		if was, ok := refs[u]; ok {
			// Kept, and rolled forward to the second close on its own
			// forwards (IF3a §2): the curve it was rolled from is the first
			// close's.
			if from := reportResult(t, run2.Report, "ifrs17/locked/unit="+u).Refs["locked_in_curve@opening"]; from != was || ref == was {
				t.Errorf("%s: the locked-in curve at the second close is %s rolled from %s, was %s", u, ref, from, was)
			}
			continue
		}
		if _, seen := locked[u]; seen {
			continue
		}
		locked[u] = spots
		fresh++
		checkCurve(t, u+" first recognized at the second close", spots, market2, premiums[line])
	}
	if fresh == 0 {
		t.Error("no group is first recognized at the second close")
	}
	// The locked-in pass reads the group's curve: a group of the first
	// close valued at its curve, rolled three months on its own forwards
	// (IF3a §2), by hand at the second.
	for _, u := range []string{"general/whole_life/2023/other/ifrs_co", "general/spia/2022/other/ifrs_co"} {
		line := lineOfCohort(t, u)
		vs := reportResult(t, run2.Report, "ifrs17/base/unit="+u).Lines[line]
		if len(vs) != 1 {
			t.Fatalf("%s: %d projections", u, len(vs))
		}
		checkComponents(t, p2.Dir, "ifrs17/fcf_locked/unit="+u, handFCF(vs[0].Total(), handDiscount(handRolled(locked[u], 3), 0), productBasis[mixedProducts[line].product]))
	}
}

// handRolled is a curve's annual effective spots by month term (spots[0]
// unused) seen k months on, on its own forwards: D(m) = (1 + s(m))^(−m/12),
// beyond the last term the last one-month forward held, and the rolled
// spot at m is (D(m + k) ÷ D(k))^(−12/m) − 1.
func handRolled(spots []float64, k int) []float64 {
	last := len(spots) - 1
	d := func(m int) float64 {
		if m <= last {
			return math.Pow(1+spots[m], -float64(m)/12)
		}
		dl, dp := math.Pow(1+spots[last], -float64(last)/12), math.Pow(1+spots[last-1], -float64(last-1)/12)
		return dl * math.Pow(dl/dp, float64(m-last))
	}
	out := make([]float64, len(spots))
	for m := 1; m <= last; m++ {
		out[m] = math.Pow(d(m+k)/d(k), -12/float64(m)) - 1
	}
	out[0] = out[1]
	return out
}

func TestIFRS17NoSignificantRiskBlank(t *testing.T) {
	model, _, _ := ifrs17Fixture(t, "")
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	g := ifrs17GroupsOf(t, p)
	for id, u := range g {
		if strings.HasSuffix(u, "/no_significant_risk") {
			t.Errorf("%s in %s with the margin blank", id, u)
		}
	}
	// W05's ratio (−0.387, TestIFRS17Groups) is other with no margin.
	if u := g["wl/W05"]; u != "general/whole_life/2026/other/ifrs_co" {
		t.Errorf("wl/W05 in %s, want general/whole_life/2026/other/ifrs_co", u)
	}
}

func TestIFRS17RecognitionCost(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "")
	f, _, run1 := ifrs17Close(t, model)
	if len(run1.Open) > 0 || len(run1.Failed) > 0 {
		t.Fatalf("open %v failed %v", run1.Open, run1.Failed)
	}
	all, added := 0, 0
	for _, lp := range mixedProducts {
		_, _, before := inforceRows(t, filepath.Join(dir, "inforce", lp.file))
		_, _, after := inforceRows(t, filepath.Join(dir, "inforce", "2026-04-30", lp.file))
		all += issuedFrom(t, filepath.Join(dir, "inforce", lp.file), mixedPeriodStart) // the rest start fresh (IP1 §1.1)
		for _, id := range after {
			if !slices.Contains(before, id) {
				added++
			}
		}
	}
	if got := reportResult(t, run1.Report, "ifrs17/groups").Notes; !slices.Contains(got, compile.RecognitionCostText(all)) {
		t.Errorf("first close: %q, want %q", got, compile.RecognitionCostText(all))
	}
	// The run's information says it in plain words.
	if got := reportResult(t, run1.Report, "ifrs17/groups").Information; !slices.Contains(got, compile.RecognitionCostText(all)) {
		t.Errorf("first close information: %q, want %q", got, compile.RecognitionCostText(all))
	}
	if want := "IFRS 17: 20 contracts recognized at this close were projected once more to test whether they are onerous."; compile.RecognitionCostText(all) != want {
		t.Errorf("the line reads %q, want %q", compile.RecognitionCostText(all), want)
	}
	_, run2 := ifrs17Second(t, f, model)
	if got := reportResult(t, run2.Report, "ifrs17/groups").Notes; !slices.Contains(got, compile.RecognitionCostText(added)) {
		t.Errorf("second close: %q, want %q (the new records only)", got, compile.RecognitionCostText(added))
	}
}

// mixedPeriodStart is the start of the mixed fixture's first close's
// period: a contract issued before it starts fresh, not tested for a loss.
var mixedPeriodStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// issuedFrom counts the records of an in-force file issued on or after
// start.
func issuedFrom(t *testing.T, path string, start time.Time) int {
	t.Helper()
	header, rows, ids := inforceRows(t, path)
	n := 0
	for _, id := range ids {
		d, err := time.Parse("2006-01-02", column(t, header, rows[id], "issue_date"))
		if err != nil {
			t.Fatal(err)
		}
		if !d.Before(start) {
			n++
		}
	}
	return n
}

// TestIFRS17RecordsProjected pins how often a close projects each record
// (IF2a, the choice of 2026-12-04): a record recognized in the
// period twice (once by the recognition measure, once in its group's base),
// a carried record once (in its group's base only), and at a fresh start
// a record issued before the period once (IP1 §1.1). No run of the
// recognition step projects the whole line.
func TestIFRS17RecordsProjected(t *testing.T) {
	// closeCount is the records a close projected.
	closeCount := func(t *testing.T, do func() *RunResult) int64 {
		t.Helper()
		before := runner.RecordsProjected()
		r := do()
		if len(r.Open) > 0 || len(r.Failed) > 0 {
			t.Fatalf("open %v failed %v", r.Open, r.Failed)
		}
		return runner.RecordsProjected() - before
	}
	t.Run("payout", func(t *testing.T) {
		model, _, dir := ifrs17Fixture(t, "payout")
		path := filepath.Join(dir, "inforce", "spia.csv")
		head, rows, ids := inforceRows(t, path)
		var f *Folder
		first := closeCount(t, func() *RunResult {
			var r *RunResult
			f, _, r = ifrs17Close(t, model)
			return r
		})
		if want := int64(2 * len(ids)); first != want {
			t.Errorf("first close projected %d records, want %d (each of the %d records twice)", first, want, len(ids))
		}
		// Six contracts issued in February to April are new at the second
		// close; the 36 of the first are carried.
		var b strings.Builder
		b.WriteString(head + "\n")
		for _, id := range ids {
			b.WriteString(rows[id] + "\n")
		}
		cols := strings.Split(head, ",")
		at, idAt := slices.Index(cols, "issue_date"), slices.Index(cols, "id")
		for i := range 6 {
			r := strings.Split(rows[ids[i]], ",")
			r[idAt] = fmt.Sprintf("N%02d", i+1)
			r[at] = fmt.Sprintf("2026-%02d-1%d", 2+i/2, i)
			b.WriteString(strings.Join(r, ",") + "\n")
		}
		write(t, filepath.Join(dir, "inforce", "spia_2026-04-30.csv"), b.String())
		text := readText(t, model.Projection)
		if !strings.Contains(text, "inforce: inforce/spia.csv\n") {
			t.Fatal("the projection file's spia line moved")
		}
		write(t, model.Projection, strings.Replace(text, "inforce: inforce/spia.csv\n", "inforce: inforce/spia_2026-04-30.csv\n", 1))
		second := closeCount(t, func() *RunResult {
			sign(t, f, "2026-01-31")
			return run(t, newPeriod(t, f, model, "2026-04-30", "2026-01-31"))
		})
		if want := int64(len(ids) + 2*6); second != want {
			t.Errorf("second close projected %d records, want %d (%d carried once, 6 new twice)", second, want, len(ids))
		}
	})
	t.Run("mixed", func(t *testing.T) {
		model, _, dir := ifrs17Fixture(t, "")
		all, inPeriod, after, added := 0, 0, 0, 0
		for _, lp := range mixedProducts {
			_, _, was := inforceRows(t, filepath.Join(dir, "inforce", lp.file))
			_, _, now := inforceRows(t, filepath.Join(dir, "inforce", "2026-04-30", lp.file))
			all += len(was)
			inPeriod += issuedFrom(t, filepath.Join(dir, "inforce", lp.file), mixedPeriodStart)
			after += len(now)
			for _, id := range now {
				if !slices.Contains(was, id) {
					added++
				}
			}
		}
		var f *Folder
		first := closeCount(t, func() *RunResult {
			var r *RunResult
			f, _, r = ifrs17Close(t, model)
			return r
		})
		if want := int64(all + inPeriod); first != want {
			t.Errorf("first close projected %d records, want %d (each of the %d records once, the %d issued in the period twice)", first, want, all, inPeriod)
		}
		if added == 0 {
			t.Fatal("the second close's in-force adds no record")
		}
		second := closeCount(t, func() *RunResult {
			_, r := ifrs17Second(t, f, model)
			return r
		})
		if want := int64(after + added); second != want {
			t.Errorf("second close projected %d records, want %d (%d carried once, %d new twice)", second, want, after-added, added)
		}
	})
}

func TestIFRS17OpeningGiven(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "payout")
	path := filepath.Join(dir, "valuations", "ifrs17.yaml")
	write(t, path, readText(t, path)+"ifrs17:\n  opening: given\n")
	// The imported groups: P01-P10 in a group with a curve (flat 2%),
	// P11-P12 in one with none.
	withCurve, noCurve := "spia/2026/imported_a", "spia/2026/imported_b"
	var groups strings.Builder
	groups.WriteString("rules,line,id,unit,formed,basis\n")
	for i := 1; i <= 12; i++ {
		u := withCurve
		if i > 10 {
			u = noCurve
		}
		fmt.Fprintf(&groups, "ifrs17_groups,spia,P%02d,%s,initial,result:recognition\n", i, u)
	}
	model.Files = map[string][]string{"groups": {write(t, filepath.Join(dir, "opening_groups.csv"), groups.String())}}
	months := 45 * 12
	flat := make([]float64, months+1)
	for m := range flat {
		flat[m] = 0.02
	}
	text, err := scenarios.SpotCurveFile("imported", "", time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), flat)
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, ifrs17Setup(t, model), model)
	h, _, err := f.st.Put(strings.NewReader(string(text)))
	if err != nil {
		t.Fatal(err)
	}
	model.Opening = write(t, filepath.Join(dir, "opening_balances.csv"), "basis,entity,block,unit,name,kind,value,ref,node\n"+
		"ifrs17,payout_co,payout,"+withCurve+",locked_in_curve,curve,0,"+string(h)+",\n")
	p := newPeriod(t, f, model, "2026-01-31", "")
	res := run(t, p)
	g := ifrs17GroupsOf(t, p)
	for i := 1; i <= 36; i++ {
		id := fmt.Sprintf("spia/P%02d", i)
		switch u := g[id]; {
		case i <= 10 && u != withCurve, i > 10 && i <= 12 && u != noCurve:
			t.Errorf("%s (imported): group %s", id, u)
		case i > 12 && (u == withCurve || u == noCurve || !strings.HasPrefix(u, "payout/spia/2026/")):
			t.Errorf("%s (not imported): group %s, want a group recognized at this close", id, u)
		}
	}
	// The imported curve is kept; the group with none takes this close's
	// curve, said once.
	// The imported curve is dated a month before the close: it is kept,
	// rolled forward the month on its own (flat) forwards (IF3a §2).
	_, spots := lockedCurve(t, f, res, withCurve, months)
	if from := reportResult(t, res.Report, "ifrs17/locked/unit="+withCurve).Refs["locked_in_curve@opening"]; from != string(h) {
		t.Errorf("%s: curve rolled from %s, imported %s", withCurve, from, h)
	}
	checkCurve(t, withCurve, spots, flat, 0)
	_, spots = lockedCurve(t, f, res, noCurve, months)
	checkCurve(t, noCurve, spots, curveSpots(t, filepath.Join(dir, "..", "market", "2026-01-31.yaml"), "ifrs_rf", months), 0)
	rf := ifrs17Requirements(t, p)
	said := 0
	for _, s := range rf.Information {
		if s == compile.IFRS17ImportedGroupNoCurveText(noCurve) {
			said++
		}
	}
	if said != 1 {
		t.Errorf("the group with no imported curve said %d times: %q", said, rf.Information)
	}
	// The locked-in pass of the imported group reads its imported curve.
	vs := reportResult(t, res.Report, "ifrs17/base/unit="+withCurve).Lines["spia"]
	if len(vs) != 1 {
		t.Fatalf("%d projections", len(vs))
	}
	checkComponents(t, p.Dir, "ifrs17/fcf_locked/unit="+withCurve, handFCF(vs[0].Total(), handDiscount(flat, 0), productBasis["spia"]))
	// No fresh-start line: the groups are given.
	if slices.ContainsFunc(rf.Information, func(s string) bool { return strings.Contains(s, "fresh start") }) {
		t.Errorf("a fresh-start line with the opening given: %q", rf.Information)
	}
}

// A margin of 0 puts every contract whose ratio is at or below 0 in the
// no-significant-risk group, leaving the remaining group empty; a negative
// margin is read as 0, said once. The onerous edge stays at 0 either way.
func TestIFRS17NoSignificantRiskZero(t *testing.T) {
	var zero map[string]string
	for _, margin := range []string{"0", "-0.2"} {
		model, _, dir := ifrs17Fixture(t, "")
		setIFRS17(t, dir, "  groups: {no_significant_risk_margin: "+margin+"}\n", nil)
		_, p, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("margin %s: open %v failed %v", margin, run.Open, run.Failed)
		}
		g := ifrs17GroupsOf(t, p)
		if len(g) == 0 {
			t.Fatalf("margin %s: nothing grouped", margin)
		}
		// Hand ratios (TestIFRS17Groups; contracts issued in the period,
		// the ones tested for a loss): W25 −0.245, S05 −0.150, T05 1.097.
		for id, want := range map[string]string{"wl/W25": "general/whole_life/2026/no_significant_risk/ifrs_co", "spia/S05": "general/spia/2026/no_significant_risk/ifrs_co", "term/T05": "general/term/2026/onerous/ifrs_co"} {
			if g[id] != want {
				t.Errorf("margin %s: %s in %s, want %s", margin, id, g[id], want)
			}
		}
		for id, u := range g {
			if strings.HasSuffix(u, "/other") {
				t.Errorf("margin %s: %s in %s, a group that is empty at margin 0", margin, id, u)
			}
		}
		said := 0
		for _, s := range ifrs17Requirements(t, p).Information {
			if s == compile.IFRS17NegativeMarginText(-0.2) {
				said++
			}
		}
		if want := map[string]int{"0": 0, "-0.2": 1}[margin]; said != want {
			t.Errorf("margin %s: the negative margin said %d times, want %d", margin, said, want)
		}
		if zero == nil {
			zero = g
		} else if !mapsEqual(zero, g) {
			t.Errorf("a negative margin groups differently from 0")
		}
	}
}

// The close's recognition ratio is the hand value, to 1e-8: a record with
// two policies (its premiums paid counted twice) moves to the
// no-significant-risk group exactly as the margin passes minus its hand
// ratio.
func TestIFRS17RecognitionRatioValue(t *testing.T) {
	_, _, dir := ifrs17Fixture(t, "payout")
	header, rows, _ := inforceRows(t, filepath.Join(dir, "inforce", "spia.csv"))
	cols := strings.Split(rows["P01"], ",")
	cols[slices.Index(strings.Split(header, ","), "policy_count")] = "2"
	row := strings.Join(cols, ",")
	paid, err := strconv.ParseFloat(column(t, header, row, "premiums_paid"), 64)
	if err != nil {
		t.Fatal(err)
	}
	ratio := handRatio(t, "payout", "2026-01-31", nil, "spia", "inforce/spia.csv", header, row, "spia", 45*12, 0, 2*paid)
	if ratio >= 0 {
		t.Fatalf("P01's hand ratio %.10f: the test needs a profitable record", ratio)
	}
	for _, c := range []struct {
		margin float64
		want   string
	}{{-ratio - 1e-8, "payout/spia/2026/no_significant_risk/payout_co"}, {-ratio + 1e-8, "payout/spia/2026/other/payout_co"}} {
		model, _, d := ifrs17Fixture(t, "payout")
		path := filepath.Join(d, "inforce", "spia.csv")
		write(t, path, strings.Replace(readText(t, path), rows["P01"]+"\n", row+"\n", 1))
		vpath := filepath.Join(d, "valuations", "ifrs17.yaml")
		write(t, vpath, readText(t, vpath)+fmt.Sprintf("ifrs17:\n  groups: {no_significant_risk_margin: %s}\n", strconv.FormatFloat(c.margin, 'g', -1, 64)))
		_, p, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("open %v failed %v", run.Open, run.Failed)
		}
		if got := ifrs17GroupsOf(t, p)["spia/P01"]; got != c.want {
			t.Errorf("margin %.10f (hand ratio %.10f): P01 in %s, want %s", c.margin, ratio, got, c.want)
		}
	}
}
