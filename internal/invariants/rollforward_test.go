package invariants

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// 1. Roll-forward. Project at a month-end valuation date V. From each
// record's monthly detail at the end of projection month 1, build its
// in-force record valued at V' (the last day of the next month): the
// policies in force, the account and strategy values, the loan, the GLWB
// state, the shadow accounts and guarantee premiums, the deficit, the
// credited rate and the index term's return to date, the paid-up additions
// and accumulations (rollState). Project those records at V' on the
// scenario files shifted one month (shiftScenarios). Every cash flow of the
// first run from month 2 on equals the second run's a month earlier: each
// record's detail and the line's aggregate (the first run's records cut to
// those carried forward).
//
// Where the in-force record cannot carry a piece of state the engine
// holds, the record is left out and the missing field listed: that list
// (gaps) is an output of the suite, the in-force format's gaps.
//
// Compared: every column the detail and aggregate files share but the
// reserves and what is carried from them (the PV of future cash flows
// reserve discounts to the horizon, which moves by a month), the PVs and
// the discount factors (which start at the valuation date). Each line runs
// with its treaties taken off: the treaties' settlements key on the
// reserves (zero reinsurance and the count scaling cover the treaties); and
// with expense inflation off (rollBasis): it compounds from the projection
// start, by convention. The month-end valuation dates only: V' is a
// month-end. New sales (issued on V) are compared apart, under their own
// key (roll-forward/new_sale/...).
func TestRollForward(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	gaps := map[string]map[string]int{} // by missing field, then line: records left out
	t.Cleanup(func() {
		if len(gaps) == 0 {
			return
		}
		var out []string
		for _, f := range slices.Sorted(maps.Keys(gaps)) {
			var by []string
			for _, l := range slices.Sorted(maps.Keys(gaps[f])) {
				by = append(by, fmt.Sprintf("%s %d", l, gaps[f][l]))
			}
			out = append(out, fmt.Sprintf("  %s: %s", f, strings.Join(by, ", ")))
		}
		t.Logf("roll-forward: gaps in the in-force format (state the record cannot carry; records left out, by line):\n%s", strings.Join(out, "\n"))
	})
	for _, tp := range templates(t) {
		t.Run(tp.name, func(t *testing.T) {
			t.Parallel()
			g := generate(t, tp)
			m := newModel(t)
			interest, index := shiftScenarios(t, m)
			rc := newRollContext(t, m, tp)
			for _, v := range valuations {
				if len(g.byVal[v]) == 0 {
					continue
				}
				t.Run(v.Format(time.DateOnly), func(t *testing.T) {
					g.dumpOnFailure(t, v)
					rr := newRollRun(t, m, tp, rc, v, interest, index, g.byVal[v])
					mu.Lock()
					for f, n := range rr.left {
						if gaps[f] == nil {
							gaps[f] = map[string]int{}
						}
						gaps[f][tp.name] += n
					}
					mu.Unlock()
					t.Logf("%d records carried forward (%d of them new sales), %d left out (%v)", len(rr.carried)+len(rr.newCarried), len(rr.newCarried),
						len(g.byVal[v])-len(rr.carried)-len(rr.newCarried), rr.left)
					// The in-force records, and apart the new sales (issued
					// on V): a new sale is not snapped to the 1st of its
					// month, an in-force record is (SPEC_39), so a new sale
					// rolled forward has its own key.
					for _, p := range []struct {
						label           string
						carried, rolled []record
					}{{"inforce", rr.carried, rr.rolled}, {"new_sale", rr.newCarried, rr.newRolled}} {
						t.Run(p.label, func(t *testing.T) {
							if len(p.carried) == 0 {
								t.Skip("no record could be carried forward")
							}
							d := rr.diff(t, p.label, p.carried, p.rolled, g.cases)
							check(t, "roll-forward/"+p.label+"/"+tp.name+"/"+v.Format(time.DateOnly), d)
						})
					}
				})
			}
		})
	}
}

// rollRun is a line's roll-forward at one valuation date: the first run
// (every record, with its detail), and each record carried forward to V'
// (or the state it could not carry, counted in left).
type rollRun struct {
	m                     *model
	tp                    *template
	v, next               time.Time
	stem, basis           string
	interest, index       string
	first                 string // the first run's output
	carried, rolled       []record
	newCarried, newRolled []record // new sales (issued on V)
	left                  map[string]int
}

func newRollRun(t *testing.T, m *model, tp *template, rc *rollContext, v time.Time, interest, index string, records []record) *rollRun {
	t.Helper()
	rr := &rollRun{m: m, tp: tp, v: v, next: v.AddDate(0, 0, 1).AddDate(0, 1, -1), // the last day of the next month
		stem: "roll_" + v.Format("20060102"), basis: rollBasis(t, m, tp), interest: interest, index: index, left: map[string]int{}}
	m.writeProjection(t, projectionSpec{file: rr.stem + "_v.yaml", valuation: v, lines: rr.line(records)})
	rr.first = m.run(t, rr.stem+"_v.yaml", runOpts{detail: true})
	for _, r := range records {
		rows, err := readCSVFile(filepath.Join(rr.first, tp.name, r["id"]+"_cashflows.csv"))
		if err != nil {
			continue // rejected, or not projected
		}
		out, missing := rollState(tp, rc, r, rows, v)
		if missing != "" {
			rr.left[missing]++
			continue
		}
		if r["issue_date"] == v.Format(time.DateOnly) {
			rr.newCarried, rr.newRolled = append(rr.newCarried, r), append(rr.newRolled, out...)
		} else {
			rr.carried, rr.rolled = append(rr.carried, r), append(rr.rolled, out...)
		}
	}
	if tp.product == "iul" || tp.product == "iswl" {
		rr.carryExactAccounts(t)
	}
	return rr
}

// carryExactAccounts corrects the precision lost in ten-place detail. An
// error in the printed survivor count is magnified by dividing large funds
// by that count. The roll file also gives the actual renewed rate even when
// the term return was zero. Keep the rest of the independently built record
// (including allocations, guarantees and index history) and compare the
// restarted projection with the original uninterrupted run.
func (rr *rollRun) carryExactAccounts(t *testing.T) {
	t.Helper()
	carried := slices.Concat(rr.carried, rr.newCarried)
	if len(carried) == 0 {
		return
	}
	file := rr.stem + "_accounts.yaml"
	rr.m.writeProjection(t, projectionSpec{file: file, valuation: rr.v, lines: rr.line(carried)})
	dir := t.TempDir()
	opts := runner.Options{Projection: rr.m.path(file), Nonforfeiture: rr.m.path("nonforfeiture/preneed_us_snfl.yaml"), Financials: "none", Workers: 1, Batch: batch}
	if err := runner.RollSnapshot(opts, 1, dir); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "rolled", rr.tp.name, "inforce_t1")
	_, records, err := readRecords(base+".csv", base+"_layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]record{}
	for _, r := range records {
		byID[r["id"]] = r
	}
	for _, r := range slices.Concat(rr.rolled, rr.newRolled) {
		exact := byID[r["id"]]
		if exact == nil {
			t.Fatalf("missing rolled survivor %s", r["id"])
		}
		checkSnapshotBalances(t, rr.first, rr.tp, exact)
		for _, key := range []string{"policy_count", "account_value", "guaranteed_fund", "increased_face", "loan_balance", "loan_collateral", "strategy_values", "strategy_current_rates", "shadow_account_value", "credited_rate"} {
			if v, ok := exact[key]; ok {
				r[key] = v
			}
		}
	}
}

// checkSnapshotBalances ties the restart to the uninterrupted run before
// using any snapshot fields. Multiply the per-policy openings back to
// totals so a rounded survivor count never appears in a denominator.
func checkSnapshotBalances(t *testing.T, first string, tp *template, r record) {
	t.Helper()
	rows, err := readCSVFile(filepath.Join(first, tp.name, r["id"]+"_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	end, next, ok := detailRows(rows)
	if !ok {
		t.Fatalf("%s: missing detail at restart", r["id"])
	}
	check := func(key string, got, want float64) {
		t.Helper()
		if !cellEqual(fmtNum(got), fmtNum(want), relTol, absTol) {
			t.Errorf("%s: snapshot %s total %.17g, uninterrupted %.17g", r["id"], key, got, want)
		}
	}
	count := num(r["policy_count"])
	check("policy_count", count, next.f("inforce_bom"))
	check("loan_balance", count*num(r["loan_balance"]), end.f("loan_balance_eom"))
	check("loan_collateral", count*num(r["loan_collateral"]), end.f("collateral_value_eom"))
	if tp.product == "iswl" {
		check("account_value", count*num(r["account_value"]), end.f("fund_eom"))
		check("guaranteed_fund", count*num(r["guaranteed_fund"]), end.f("guaranteed_fund_eom"))
		check("increased_face", count*num(r["increased_face"]), next.f("increased_face_bom"))
	} else {
		check("account_value", count*num(r["account_value"]), end.f("account_value_eom"))
	}
}

func (rr *rollRun) line(records []record) []genLine {
	return []genLine{{tp: rr.tp, records: records, basis: rr.basis, reinsurance: "none"}}
}

// diff projects the carried records at V (no detail) and the rolled ones at
// V' on the shifted scenarios, and compares the first from month 2 on with
// the second a month earlier: the line's aggregate, and each record's
// detail (but a record split into several, a joint annuity's states, which
// the aggregate compares). cases name the records in the report.
func (rr *rollRun) diff(t *testing.T, label string, carried, rolled []record, cases map[string]genCase) string {
	t.Helper()
	m, tp := rr.m, rr.tp
	file := rr.stem + "_" + label
	m.writeProjection(t, projectionSpec{file: file + "_carried.yaml", valuation: rr.v, lines: rr.line(carried)})
	m.writeProjection(t, projectionSpec{file: file + "_next.yaml", valuation: rr.next, interest: rr.interest, index: rr.index, lines: rr.line(rolled)})
	whole := m.run(t, file+"_carried.yaml", runOpts{})
	second := m.run(t, file+"_next.yaml", runOpts{detail: true})
	var diffs []string
	for line, n := range rejected(t, second) {
		diffs = append(diffs, fmt.Sprintf("%s: %d rolled-forward records rejected: %s", line, n, rejectReasons(t, filepath.Join(second, line, "rejected_records.csv"))))
	}
	if d := shiftedDiff(filepath.Join(whole, tp.name, "aggregate_cashflows.csv"), filepath.Join(second, tp.name, "aggregate_cashflows.csv"), "group"); d != "" {
		diffs = append(diffs, "aggregate_cashflows.csv: "+d)
	}
	rolledIDs := map[string]bool{}
	for _, r := range rolled {
		rolledIDs[r["id"]] = true
	}
	for _, r := range carried {
		a := filepath.Join(rr.first, tp.name, r["id"]+"_cashflows.csv")
		b := filepath.Join(second, tp.name, r["id"]+"_cashflows.csv")
		if tp.spia && !rolledIDs[r["id"]] {
			continue // split annuitant states have separate IDs and compare in aggregate
		}
		if d := shiftedDiff(a, b, ""); d != "" {
			diffs = append(diffs, r["id"]+" ("+cases[r["id"]].String()+"): "+d)
		}
	}
	if len(diffs) > 4 {
		diffs = append(diffs[:4], fmt.Sprintf("... and %d more records", len(diffs)-4))
	}
	return strings.Join(diffs, "\n")
}

// rollBasis is the line's basis with expense inflation off: inflation is
// compounded from the projection start (expenses.go), so a projection a
// month later starts its expenses a month's inflation lower, by
// convention, not by error. "" when the basis has no inflation. The
// expense items are written whole (a list replaces its base's), each
// without its inflation.
func rollBasis(t *testing.T, m *model, tp *template) string {
	t.Helper()
	tree, _ := plain(t, mergedBasis(t, m, tp)).(map[string]any)
	expenses, _ := tree["expenses"].(map[string]any)
	items, _ := expenses["items"].([]any)
	inflated := false
	for _, it := range items {
		if item, ok := it.(map[string]any); ok {
			if r, ok := item["inflation"]; ok {
				inflated = inflated || r != 0.0 && r != uint64(0) && r != int64(0)
				delete(item, "inflation")
			}
		}
	}
	if !inflated {
		return ""
	}
	body, err := yaml.Marshal(map[string]any{"expenses": map[string]any{"items": items}})
	if err != nil {
		t.Fatal(err)
	}
	file := "inv_roll_" + tp.name + ".yaml"
	m.write(t, file, "# Generated by internal/invariants: the basis with expense inflation off.\nformat_version: 2\nextends: "+tp.basis+"\n"+string(body))
	return file
}

// rolledIgnore are the columns the roll-forward does not compare: the keys,
// the reserves and what is carried from them, the PVs and the discount
// factors.
func rolledIgnore(column string) bool {
	if column == "month" || column == "group" {
		return true
	}
	for _, s := range []string{"reserve", "pv_", "discount_factor", "modco", "recapture", "initial_premium", "ceding_commission"} {
		if strings.Contains(column, s) {
			return true
		}
	}
	return false
}

// faceLessFund are the columns that are the face less the fund (a UL's or
// ISWL's net amount at risk), charged on it, or what is left of an ISWL's
// fund after that charge: two large amounts cancel and leave the large
// ones' round-off on a small result, which a policy carried forward repeats
// differently, so the gap stays near relTol of the face while the result
// shrinks (SPEC_V14, iswl_loans: the net amount at risk 1.2e-5 apart on a
// face of 5,000,000 at month 84, 2.1e-9 of the amount itself; on the full
// set, a thin single premium fund 1.8e-6 apart on 1,602.72, 1.1e-9). A UL's
// or IUL's account value is what is left after the COI on the net amount at
// risk, like an ISWL's fund (USL02_1 Phase 2, which puts UL's charges at the
// monthiversary for every cash_flow_timing: iul G038_TRIGGER_M58 1.6e-7
// apart on 36.18 at month 29, as main gives at cash_flow_timing 0).
var faceLessFund = map[string]bool{"net_amount_at_risk": true, "coi_charges": true,
	"fund_eom": true, "guaranteed_fund_eom": true, "account_value_eom": true, "account_value_bom": true}

// faceAllowance is the extra absolute tolerance on a faceLessFund column:
// relTol of the row's face for the net amount at risk and an ISWL's funds,
// and the same share of the charge for the COI (the face's round-off
// carried through the charge's rate, coi / net amount at risk). 0 for every
// other column, or when the row has no face or no net amount at risk.
func faceAllowance(column string, header, row []string) float64 {
	if !faceLessFund[column] {
		return 0
	}
	num := func(name string) float64 {
		i := slices.Index(header, name)
		if i < 0 || i >= len(row) {
			return 0
		}
		x, err := strconv.ParseFloat(row[i], 64)
		if err != nil {
			return 0
		}
		return math.Abs(x)
	}
	face := num("face")
	if column != "coi_charges" {
		return relTol * face
	}
	nar := num("net_amount_at_risk")
	if nar == 0 {
		return 0
	}
	return relTol * face * num(column) / nar
}

// shiftedDiff compares the first run's months 2.. with the second run's
// months 1.., keyed by key (a group column; "" for a detail file), every
// column both have but rolledIgnore's. It reports the first differing
// month of each column (at most four columns).
func shiftedDiff(firstFile, secondFile, key string) string {
	a, err := readCSVFile(firstFile)
	if err != nil {
		return err.Error()
	}
	b, err := readCSVFile(secondFile)
	if err != nil {
		return err.Error()
	}
	index := func(rows [][]string) map[string][]string {
		mc := slices.Index(rows[0], "month")
		kc := slices.Index(rows[0], key)
		out := map[string][]string{}
		for _, r := range rows[1:] {
			k := r[mc]
			if kc >= 0 {
				k = r[kc] + "/" + k
			}
			out[k] = r
		}
		return out
	}
	ia, ib := index(a), index(b)
	type firstDiff struct {
		month int
		text  string
	}
	diffs := map[string]firstDiff{}
	cols := map[string]int{}
	for j, h := range b[0] {
		cols[h] = j
	}
	for k, rb := range ib {
		grp, mo, _ := strings.Cut(k, "/")
		if key == "" {
			grp, mo = "", k
		}
		month, _ := strconv.Atoi(mo)
		ak := strconv.Itoa(month + 1)
		if key != "" {
			ak = grp + "/" + ak
		}
		ra, ok := ia[ak]
		if !ok {
			continue // past the first run's horizon
		}
		for j, h := range a[0] {
			if rolledIgnore(h) {
				continue
			}
			jb, ok := cols[h]
			if !ok || j >= len(ra) || jb >= len(rb) {
				continue
			}
			if !cellEqual(ra[j], rb[jb], relTol, absTol+faceAllowance(h, a[0], ra)) {
				if d, seen := diffs[h]; !seen || month < d.month {
					where := fmt.Sprintf("month %d", month)
					if grp != "" {
						where = "group " + grp + ", " + where
					}
					diffs[h] = firstDiff{month, fmt.Sprintf("%s: %s, rolled forward %s (%s)", h, ra[j], rb[jb], where)}
				}
			}
		}
	}
	var hs []string
	for h := range diffs {
		hs = append(hs, h)
	}
	sort.Slice(hs, func(i, j int) bool {
		if diffs[hs[i]].month != diffs[hs[j]].month {
			return diffs[hs[i]].month < diffs[hs[j]].month
		}
		return hs[i] < hs[j]
	})
	var out []string
	for _, h := range hs {
		out = append(out, diffs[h].text)
	}
	if len(out) > 4 {
		out = append(out[:4], fmt.Sprintf("and %d more columns", len(out)-4))
	}
	return strings.Join(out, "; ")
}

// detailRow is one month of a record's detail, by column.
type detailRow map[string]string

func (d detailRow) f(c string) float64 { return num(d[c]) }

func (d detailRow) has(c string) bool { _, ok := d[c]; return ok }

// rows reads a detail file's months 1 and 2.
func detailRows(rows [][]string) (detailRow, detailRow, bool) {
	if len(rows) < 3 {
		return nil, nil, false
	}
	mk := func(r []string) detailRow {
		d := detailRow{}
		for j, h := range rows[0] {
			if j < len(r) {
				d[h] = r[j]
			}
		}
		return d
	}
	return mk(rows[1]), mk(rows[2]), true
}

// rollState builds a record's in-force record (or records: a joint
// annuity's states are one record each) at the end of projection month 1
// from its detail, or names the state it cannot carry.
func rollState(tp *template, rc *rollContext, r record, rows [][]string, v time.Time) ([]record, string) {
	m1, m2, ok := detailRows(rows)
	if !ok {
		return nil, "a detail file shorter than two months"
	}
	count := m2.f("inforce_bom")
	out := r.clone()
	perPolicy := func(total float64) string {
		if count <= 0 {
			return "0"
		}
		return fmtNum(total / count)
	}
	// Every product: no state outside the in-force count that the record
	// cannot hold.
	for _, c := range []string{"rpu_inforce_bom", "eti_in_force"} {
		if m2.f(c) > 0 {
			return nil, "reduced paid-up or extended term status (" + c + ")"
		}
	}
	if m1.f("ci_claimants") > 0 || m2.f("ci_claimants") > 0 {
		return nil, "critical illness claimant status"
	}
	if m1.f("WP_claims") > 0 || m2.f("WP_claims") > 0 {
		return nil, "waiver of premium claim status"
	}
	for h := range m2 {
		if strings.HasSuffix(h, "_inforce_bom") && h != "inforce_bom" && !strings.Contains(h, "rpu") && h != "certain_inforce_bom" && h != "refund_inforce_bom" &&
			h != "residual_inforce_bom" && !strings.HasPrefix(h, "both_") && !strings.Contains(h, "_only_") && h != "pua_inforce_bom" {
			if math.Abs(m2.f(h)-count) > relTol*count+absTol && m2.f(h) != 0 {
				return nil, "a rider in force on fewer policies than the base (" + h + ")"
			}
		}
	}
	if tp.spia {
		return rollAnnuity(r, m1, m2)
	}
	if slices.Contains(tp.fields, "mva_reference_rate") && r["mva_reference_rate"] == "" && r["issue_date"] == v.Format(time.DateOnly) {
		// A new sale's market value adjustment period began at issue, on
		// a reference rate the engine set then: at V' the record must give
		// it, and the detail does not show it.
		return nil, "the reference rate of an MVA period begun at issue (mva_reference_rate, not in the detail)"
	}
	if count <= 0 {
		return nil, "no policy left in force"
	}
	out["policy_count"] = fmtNum(count)
	switch tp.product {
	case "preneed", "whole_life", "term", "endowment":
		out["face"] = m1["face"]
		if m1.has("loan_balance_eom") {
			out["loan_balance"] = perPolicy(m1.f("loan_balance_eom"))
		}
		if m2.has("pua_face_bom") {
			out["pua_face"] = perPolicy(m2.f("pua_face_bom"))
			out["dividend_accumulations"] = perPolicy(m1.f("accumulations_eom"))
			if r["dividend_option"] == "premium_reduction" || r["premium_credit"] != "" {
				return nil, "premium credit under premium reduction (premium_credit)"
			}
		}
		if r["commission_paid"] != "" {
			return nil, "commission paid to date (commission_paid)"
		}
	case "fda", "fia":
		if r["minimum_cash_value"] != "" {
			return nil, "minimum cash value (minimum_cash_value)"
		}
		if m1.f("partial_withdrawals") > 0 && m1.has("mcv_top_up") {
			// A blank minimum_cash_value is rebuilt from the premiums since
			// issue with no withdrawals (the field's rule): after month 1's
			// partial withdrawals it is not the minimum the projection
			// carries, which the detail does not write.
			return nil, "the minimum cash value after partial withdrawals (minimum_cash_value, not in the detail)"
		}
		if m1.has("credited_rate") && tp.product == "fda" {
			out["credited_rate"] = m1["credited_rate"]
		}
		if missing := rollGLWB(r, out, m1); missing != "" {
			return nil, missing
		}
		out["account_value"] = perPolicy(m1.f("account_value_eom"))
		if tp.product == "fia" {
			if missing := rollStrategies(rc, r, out, m1, perPolicy); missing != "" {
				return nil, missing
			}
		}
	case "ul", "iul":
		out["account_value"] = perPolicy(m1.f("account_value_eom"))
		if tp.product == "ul" {
			out["credited_rate"] = m1["credited_rate"]
		} else if missing := rollStrategies(rc, r, out, m1, perPolicy); missing != "" {
			return nil, missing
		}
		rc.rollLoan(out, m1, perPolicy)
		if missing := rollGuarantees(rc, r, out, rows[0], m1, perPolicy); missing != "" {
			return nil, missing
		}
	case "iswl":
		out["account_value"] = perPolicy(m1.f("fund_eom"))
		out["guaranteed_fund"] = perPolicy(m1.f("guaranteed_fund_eom"))
		out["increased_face"] = perPolicy(m2.f("increased_face_bom"))
		out["credited_rate"] = m1["credited_rate"]
		rc.rollLoan(out, m1, perPolicy)
	default:
		return nil, "a product the roll-forward does not know (" + tp.product + ")"
	}
	return []record{out}, ""
}

// Debt and collateral accrue at different rates. Carry both, including
// explicit zero collateral, so the loader need not infer it from debt.
func (rc *rollContext) rollLoan(out record, m1 detailRow, perPolicy func(float64) string) {
	if m1.has("loan_balance_eom") {
		out["loan_balance"] = perPolicy(m1.f("loan_balance_eom"))
		if !rc.participatingLoan && m1.has("collateral_value_eom") {
			out["loan_collateral"] = perPolicy(m1.f("collateral_value_eom"))
		}
	}
}

// rollGLWB carries a GLWB's state: the benefit base, and whether the
// policies withdraw. A cell partly withdrawing (utilization strictly
// between 0 and 1) is a mix of two states one record cannot hold.
func rollGLWB(r, out record, m1 detailRow) string {
	if !m1.has("glwb_benefit_base") {
		return ""
	}
	u := m1.f("glwb_utilization")
	switch {
	case u == 0:
		out["glwb_withdrawals_started"], out["glwb_start_age"] = "N", ""
	case u == 1:
		if r["minimum_cash_value"] == "" && r["glwb_withdrawals_started"] != "Y" {
			return "the minimum cash value once withdrawals have started (minimum_cash_value, not in the detail)"
		}
		out["glwb_withdrawals_started"] = "Y"
		if r["glwb_start_age"] == "" || r["glwb_withdrawals_started"] != "Y" {
			out["glwb_start_age"] = m1["attained_age"]
		}
	default:
		return "a GLWB cell partly withdrawing (utilization between 0 and 1)"
	}
	out["glwb_benefit_base"] = m1["glwb_benefit_base"]
	return ""
}

// rollStrategies carries an indexed account: each strategy's value, and
// the term in progress. The detail writes a term's index return only in the
// month the term ends, so the return to V' is rebuilt as the engine reads
// it: (1 + the return to V) × the index level at V' ÷ the level at V − 1,
// for a point-to-point strategy (cap, participation, spread, trigger); a
// strategy whose term ends in month 1 starts afresh at V' (its return and
// current rate blank); a fixed or specified strategy reads no index. A
// return in another measure (monthly_sum) cannot be rebuilt.
func rollStrategies(rc *rollContext, r, out record, m1 detailRow, perPolicy func(float64) string) string {
	if r["strategies"] == "" {
		// A record holding no strategy yet, on the basis' default
		// allocation: at V' its account value is held in the strategies a
		// premium went to; while it holds none (no premium yet), it is
		// given the strategies the default allocation will put its next
		// premium in, at 0, so that their terms carry their index return
		// from V (the engine reads a blank return to date from the
		// projection start).
		var held []string
		for _, n := range rc.order {
			if m1.f("av_"+n) != 0 {
				held = append(held, n)
			}
		}
		if len(held) == 0 {
			for _, n := range rc.order {
				if rc.defaultAllocation[n] > 0 {
					held = append(held, n)
				}
			}
		}
		if len(held) == 0 {
			return ""
		}
		r = r.clone()
		r["strategies"] = strings.Join(held, "|")
		out["strategies"] = r["strategies"]
		var alloc []string
		for _, n := range held {
			alloc = append(alloc, fmtNum(rc.defaultAllocation[n]))
		}
		out["strategy_premium_allocation"] = strings.Join(alloc, "|")
	}
	names := strings.Split(r["strategies"], "|")
	at := func(field string, i int) string {
		parts := strings.Split(r[field], "|")
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}
	values := make([]string, len(names))
	returns := make([]string, len(names))
	rates := make([]string, len(names))
	sum := 0.0
	for i, n := range names {
		if !m1.has("av_" + n) {
			return "strategy value of " + n
		}
		values[i] = perPolicy(m1.f("av_" + n))
		sum += num(values[i])
		if m1.f("term_return_"+n) != 0 || m1.f("index_credit_"+n) != 0 {
			continue // the term ended in month 1: a new term at V'
		}
		rates[i] = at("strategy_current_rates", i)
		st, ok := rc.strategies[n]
		if !ok {
			return "the basis of strategy " + n
		}
		switch st.method {
		case "fixed", "specified":
		case "cap", "participation", "spread", "trigger":
			l0, l1 := rc.level0[st.index], rc.level1[st.index]
			if l0 <= 0 {
				return "the level of index " + st.index
			}
			returns[i] = fmtNum((1+num(at("strategy_term_returns_to_date", i)))*l1/l0 - 1)
		default:
			return "an index return to date in the " + st.method + " measure (strategy_term_returns_to_date)"
		}
	}
	out["strategy_values"] = strings.Join(values, "|")
	if out["account_value"] != "" {
		out["account_value"] = fmtNum(sum)
	}
	out["strategy_term_returns_to_date"] = strings.Join(returns, "|")
	if r["strategy_current_rates"] != "" {
		out["strategy_current_rates"] = strings.Join(rates, "|")
	}
	// A blank premium allocation is the strategy values' shares at the
	// valuation date: at V' they have moved, so the allocation the record
	// stood for at V is given.
	if r["strategy_premium_allocation"] == "" && r["strategy_values"] != "" {
		var shares []string
		total := accountValue(record{"strategy_values": r["strategy_values"]})
		if total > 0 {
			for _, v := range strings.Split(r["strategy_values"], "|") {
				shares = append(shares, fmtNum(num(v)/total))
			}
			out["strategy_premium_allocation"] = strings.Join(shares, "|")
		}
	}
	if e := r["term_months_elapsed"]; e != "" {
		out["term_months_elapsed"] = strconv.Itoa(int(num(e)) + 1)
	}
	return ""
}

// rollContext is what the roll-forward reads beside a record's detail: the
// line's strategies (index and method) and the index levels at V and V'
// (projection months 0 and 1 of the run's scenario).
type rollContext struct {
	participatingLoan bool
	strategies        map[string]strategyInfo
	order             []string // the strategies in the basis' order
	// defaultAllocation is the basis' default_premium_allocation.
	defaultAllocation map[string]float64
	level0, level1    map[string]float64
	// sgInterest is each secondary guarantee's interest_rate (a cumulative
	// premium test's), by guarantee name.
	sgInterest map[string]float64
}

type strategyInfo struct{ index, method string }

// newRollContext reads a line's strategies from its merged basis and the
// golden index scenario's first two months.
func newRollContext(t *testing.T, m *model, tp *template) *rollContext {
	t.Helper()
	rc := &rollContext{strategies: map[string]strategyInfo{}, level0: map[string]float64{}, level1: map[string]float64{}}
	doc := mergedBasis(t, m, tp)
	if loans := doc.Get("policy_loans"); loans != nil {
		if kind := loans.Get("type"); kind != nil {
			rc.participatingLoan = kind.Str == "participating"
		}
	}
	rc.defaultAllocation, rc.sgInterest = map[string]float64{}, map[string]float64{}
	for _, block := range []string{"universal_life", "indexed_universal_life"} {
		if b := doc.Get(block); b != nil && b.Get("secondary_guarantees") != nil {
			for _, it := range b.Get("secondary_guarantees").Items {
				if n, r := it.Get("name"), it.Get("interest_rate"); n != nil && r != nil {
					rc.sgInterest[firstWord(n.Str+strings.Trim(n.Raw, `"`))] = num(r.Raw)
				}
			}
		}
	}
	for _, block := range []string{"fixed_indexed_annuity", "indexed_universal_life"} {
		b := doc.Get(block)
		if b == nil || b.Get("strategies") == nil {
			continue
		}
		if a := b.Get("default_premium_allocation"); a != nil {
			for i, k := range a.Keys {
				rc.defaultAllocation[k] = num(a.Values[i].Raw)
			}
		}
		for _, it := range b.Get("strategies").Items {
			str := func(k string) string {
				if n := it.Get(k); n != nil {
					return strings.TrimSpace(n.Str + strings.Trim(n.Raw, `"`))
				}
				return ""
			}
			name := str("name")
			if strings.Contains(name, " ") {
				name = strings.Fields(name)[0]
			}
			info := strategyInfo{index: firstWord(str("index")), method: firstWord(str("method"))}
			if ix := it.Get("index"); ix != nil && ix.Kind == yamlx.MapNode {
				// {specified_by_policy_year: [...]} reads no index;
				// {name: X, measure: M} reads X in its own measure.
				info.index = ""
				if n := ix.Get("name"); n != nil {
					info.index = firstWord(n.Str + strings.Trim(n.Raw, `"`))
				}
				switch {
				case ix.Get("specified_by_policy_year") != nil:
					info.method = "specified"
				case ix.Get("measure") != nil && firstWord(ix.Get("measure").Str+ix.Get("measure").Raw) != "point_to_point":
					info.method = firstWord(ix.Get("measure").Str + ix.Get("measure").Raw)
				}
			}
			rc.strategies[name] = info
			rc.order = append(rc.order, name)
		}
	}
	rows, err := readCSVFile(m.path("index_scenarios.csv"))
	if err != nil {
		t.Fatal(err)
	}
	sc, mc := slices.Index(rows[0], "scenario"), slices.Index(rows[0], "month")
	for _, r := range rows[1:] {
		if r[sc] != "1" {
			continue
		}
		for j, h := range rows[0] {
			if j == sc || j == mc {
				continue
			}
			switch r[mc] {
			case "0":
				rc.level0[h] = num(r[j])
			case "1":
				rc.level1[h] = num(r[j])
			}
		}
	}
	return rc
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}

// rollGuarantees carries a universal life record's secondary guarantees:
// each shadow account's value, each premium-based guarantee's premiums paid
// and due, the deficit. A guarantee lost while another holds cannot be
// carried (sg_status loses them all). The detail writes the premiums paid
// and due at τ of the month (CumulativePremiumGuarantee.Values), and the
// record carries them accumulated to the valuation date, so they are
// rolled to the month-end at the guarantee's interest rate.
func rollGuarantees(rc *rollContext, r, out record, header []string, m1 detailRow, perPolicy func(float64) string) string {
	var names []string
	for _, h := range header {
		if n, ok := strings.CutPrefix(h, "sg_"); ok && strings.HasSuffix(n, "_pass") {
			names = append(names, strings.TrimSuffix(n, "_pass"))
		}
	}
	if len(names) == 0 {
		return ""
	}
	if r["sg_status"] == "lost" {
		return ""
	}
	lost := 0
	var shadows, paid, due []string
	for _, n := range names {
		if m1.f("sg_"+n+"_passing") == 0 {
			lost++
		}
		if m1.has("shadow_" + n + "_value_eom") {
			shadows = append(shadows, perPolicy(m1.f("shadow_"+n+"_value_eom")))
		}
		if m1.has("sg_" + n + "_premiums_paid") {
			// The detail's values are at the contract's step, the
			// monthiversary (USL02_1 Phase 2): a whole month to the month-end.
			toEnd := math.Pow(1+rc.sgInterest[n], 1.0/12)
			paid = append(paid, fmtNum(m1.f("sg_"+n+"_premiums_paid")*toEnd))
			due = append(due, fmtNum(m1.f("sg_"+n+"_minimum_due")*toEnd))
		}
	}
	switch {
	case lost == len(names):
		// Every test failing at V' is not the same state as a guarantee
		// lost before the valuation date: the engine still reports the
		// exhaustion lapses as guarantee lapses (guarantee_lapses).
		return "a guarantee failing but not lost (sg_status is active or lost)"
	case lost > 0:
		return "one guarantee lost while another holds (sg_status is the record's)"
	}
	out["shadow_account_value"] = strings.Join(shadows, "|")
	out["sg_premiums_paid"] = strings.Join(paid, "|")
	out["sg_minimum_due"] = strings.Join(due, "|")
	if m1.has("guarantee_deficit") {
		// guarantee_deficit is the record's; sg_deficit is per policy.
		out["sg_deficit"] = perPolicy(m1.f("guarantee_deficit"))
	}
	return ""
}

// rollAnnuity carries a payout annuity: one record per state with
// contracts in it (both alive, one alive, deceased in a certain or refund
// period), the payments to date rebuilt from the schedule.
func rollAnnuity(r record, m1, m2 detailRow) ([]record, string) {
	if r["payments_to_date"] != "" || r["payment_basis"] == "current" {
		return nil, "payments to date or the current payment (payments_to_date, annuity_payment under payment_basis current)"
	}
	if m2.f("refund_inforce_bom") > 0 {
		return nil, "the installment refund group's payments to date by cohort"
	}
	joint := r["joint_issue_age"] != ""
	if joint && r["refund_type"] != "" && r["refund_type"] != "none" && m2.f("primary_only_bom")+m2.f("secondary_only_bom") > 0 {
		// Needed after a reducing first death (the field's help): the
		// survivors' payments are their own cohort's (refundLedger).
		return nil, "payments to date of a joint refund annuity's survivors (payments_to_date by cohort)"
	}
	states := []struct {
		status string
		count  float64
	}{}
	if joint {
		states = append(states, struct {
			status string
			count  float64
		}{"both_alive", m2.f("both_alive_bom")}, struct {
			status string
			count  float64
		}{"primary_only", m2.f("primary_only_bom")}, struct {
			status string
			count  float64
		}{"secondary_only", m2.f("secondary_only_bom")})
	} else {
		states = append(states, struct {
			status string
			count  float64
		}{"alive", m2.f("inforce_bom")})
	}
	states = append(states, struct {
		status string
		count  float64
	}{"deceased", m2.f("certain_inforce_bom")})
	var out []record
	for _, s := range states {
		if s.count <= 0 {
			continue
		}
		o := r.clone()
		o["policy_count"] = fmtNum(s.count)
		o["annuitant_status"] = s.status
		out = append(out, o)
	}
	if len(out) > 1 {
		// One record per state: the record's detail is theirs together,
		// compared through the aggregate.
		for _, o := range out {
			o["id"] += "_" + o["annuitant_status"]
		}
	}
	if len(out) == 0 {
		return nil, "no contract left in force"
	}
	return out, ""
}

// shiftScenarios writes the golden interest and index scenario files as
// seen from projection month 1 (month t of the copy is month t+1 of the
// file, as scenarios.Shift reads them) and returns their layouts.
func shiftScenarios(t *testing.T, m *model) (interest, index string) {
	t.Helper()
	shift := func(layout, csvFile, timeCol, out string) string {
		rows, err := readCSVFile(m.path(csvFile))
		if err != nil {
			t.Fatal(err)
		}
		sc, tc := slices.Index(rows[0], "scenario"), slices.Index(rows[0], timeCol)
		byScen := map[string]map[int][]string{}
		var order []string
		maxT := map[string]int{}
		for _, r := range rows[1:] {
			s := r[sc]
			if byScen[s] == nil {
				byScen[s] = map[int][]string{}
				order = append(order, s)
			}
			tm, _ := strconv.Atoi(r[tc])
			byScen[s][tm] = r
			maxT[s] = max(maxT[s], tm)
		}
		out2 := [][]string{rows[0]}
		for _, s := range order {
			var last []string
			dense := make([][]string, maxT[s]+1)
			for tm := 0; tm <= maxT[s]; tm++ {
				if r, ok := byScen[s][tm]; ok {
					last = r
				}
				dense[tm] = last
			}
			for tm := 1; tm < len(dense) || tm == 1; tm++ {
				src := dense[min(tm, len(dense)-1)]
				row := slices.Clone(src)
				row[tc] = strconv.Itoa(tm - 1)
				out2 = append(out2, row)
			}
		}
		if err := writeCSVFile(m.path(out+".csv"), out2); err != nil {
			t.Fatal(err)
		}
		body := strings.Replace(m.read(t, layout), "path: "+csvFile, "path: "+out+".csv", 1)
		if !strings.Contains(body, out+".csv") {
			t.Fatalf("%s: no path: %s", layout, csvFile)
		}
		m.write(t, out+".yaml", body)
		return out + ".yaml"
	}
	return shift("interest_scenarios_3.yaml", "interest_scenarios_3.csv", "time", "inv_interest_shifted"),
		shift("index_scenarios.yaml", "index_scenarios.csv", "month", "inv_index_shifted")
}
