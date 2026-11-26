package invariants

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// glwbUtilisation is the heterogeneous split's u: the share of a cell
// withdrawing from the projection start on.
const glwbUtilisation = 0.4

// glwbBlock is where each GLWB line's basis holds its glwb block.
var glwbBlock = map[string]string{"fda_glwb": "account_value", "fia_glwb": "fixed_indexed_annuity"}

// 3. Heterogeneous split. A GLWB cell at a utilisation u (every contract
// not yet withdrawing, the basis' utilisation u from the first policy year
// on, so that a share u starts in the first projection month) equals the
// same contracts as two cells: u × count with withdrawals started at the
// same age, and (1 − u) × count on the basis with no utilisation. The
// company totals of the two runs (aggregate_cashflows.csv summed over the
// lines, month by month) must agree (SPEC_40a's identity).
//
// An accelerated critical illness cell against its claimants and
// non-claimants cannot be built: the in-force record carries no claimant
// state (a CI claim is a decrement the engine projects, ciStep), so the
// relation lists that field as missing.
func TestHeterogeneousSplit(t *testing.T) {
	t.Parallel()
	for name, block := range glwbBlock {
		t.Run("glwb/"+name, func(t *testing.T) {
			t.Parallel()
			d := splitDiff(t, newModel(t), templateNamed(t, name), block, glwbUtilisation, nil)
			check(t, "heterogeneous split/glwb/"+name, d)
		})
	}
	t.Run("accelerated_ci", func(t *testing.T) {
		t.Skip("gap in the in-force format: no field carries a record's critical illness claimant state, so a cell cannot be split into claimants and non-claimants")
	})
}

// monthlyTotalsDiff compares two aggregate_cashflows.csv files summed over
// their groups, month by month: every column the first has, at relTol
// (absTol for amounts near zero). It reports the first month each column
// differs in (at most eight columns).
func monthlyTotalsDiff(want, got string) (string, error) {
	sum := func(path string) (map[int]map[string]float64, []string, error) {
		rows, err := readCSVFile(path)
		if err != nil {
			return nil, nil, err
		}
		h := rows[0]
		mc := slices.Index(h, "month")
		out := map[int]map[string]float64{}
		for _, r := range rows[1:] {
			mo, _ := strconv.Atoi(r[mc])
			if out[mo] == nil {
				out[mo] = map[string]float64{}
			}
			for j := mc + 1; j < len(h) && j < len(r); j++ {
				if h[j] == "period_start" {
					continue
				}
				out[mo][h[j]] += num(r[j])
			}
		}
		return out, h, nil
	}
	a, h, err := sum(want)
	if err != nil {
		return "", err
	}
	b, _, err := sum(got)
	if err != nil {
		return "", err
	}
	first := map[string]string{}
	for _, mo := range slices.Sorted(maps.Keys(a)) {
		for _, c := range h {
			x, ok := a[mo][c]
			if !ok {
				continue
			}
			y := b[mo][c]
			if _, seen := first[c]; seen {
				continue
			}
			if !closeTo(x, y) {
				first[c] = fmt.Sprintf("column %s: first differs in month %d: one cell %s, two cells %s", c, mo, fmtNum(x), fmtNum(y))
			}
		}
	}
	var out []string
	for _, c := range h {
		if d, ok := first[c]; ok {
			out = append(out, d)
		}
	}
	if len(out) > 8 {
		out = append(out[:8], fmt.Sprintf("... and %d more columns", len(out)-8))
	}
	return strings.Join(out, "\n"), nil
}

// closeTo compares two amounts at relTol, or absTol near zero, allowing
// for the six decimals the aggregate files are written to.
func closeTo(x, y float64) bool {
	d := x - y
	if d < 0 {
		d = -d
	}
	m := max(x, -x, y, -y)
	return d <= relTol*m+absTol+2e-6
}

// splitDiff runs a GLWB line's records (not yet withdrawing) as one cell
// on a basis with utilisation u, and as two cells, u × the policies
// withdrawing and the rest on a basis with no utilisation, and compares
// the company's monthly totals; plant, when set, changes the two cells'
// records.
func splitDiff(t *testing.T, m *model, tp *template, block string, u float64, plant func(started, never []record) ([]record, []record)) string {
	t.Helper()
	v := goldenValuation
	var mixed, started, never []record
	for _, r := range tp.records {
		av := accountValue(r)
		dur, newSale := templateDuration(r)
		age := int(num(r["issue_age"])) + dur/12
		if r["glwb_withdrawals_started"] == "Y" || av <= 0 || newSale || age < 60 {
			continue
		}
		count := 1.0
		if r["policy_count"] != "" {
			count = num(r["policy_count"])
		}
		base := r.clone()
		base["glwb_withdrawals_started"], base["glwb_start_age"] = "N", ""
		if base["minimum_cash_value"] == "" {
			// Given, so that the withdrawing cell (which needs it)
			// and the others start from the same floor.
			base["minimum_cash_value"] = fmtNum(0.85 * av)
		}
		mixed = append(mixed, base)
		s := base.clone()
		s["id"] += "_W"
		s["policy_count"] = fmtNum(u * count)
		s["glwb_withdrawals_started"], s["glwb_start_age"] = "Y", strconv.Itoa(age)
		if u > 0 {
			started = append(started, s)
		}
		n := base.clone()
		n["id"] += "_N"
		n["policy_count"] = fmtNum((1 - u) * count)
		never = append(never, n)
	}
	if len(mixed) == 0 {
		t.Fatalf("%s: no template record to split", tp.name)
	}
	basisWith := func(file string, u float64) string {
		m.write(t, file, fmt.Sprintf("# Generated by internal/invariants: a constant GLWB utilisation.\nformat_version: 2\nextends: %s\n%s:\n  contract:\n    glwb:\n      utilisation_by_age: null\n      utilisation_by_policy_year: [%s]\n",
			tp.basis, block, fmtNum(u)))
		return file
	}
	bu := basisWith("inv_"+tp.name+"_u.yaml", u)
	b0 := basisWith("inv_"+tp.name+"_0.yaml", 0)
	m.writeProjection(t, projectionSpec{file: "split_mixed.yaml", valuation: v, lines: []genLine{{tp: tp, name: "mixed", records: mixed, basis: bu, reinsurance: "none"}}})
	if plant != nil {
		started, never = plant(started, never)
	}
	m.writeProjection(t, projectionSpec{file: "split_two.yaml", valuation: v, lines: []genLine{
		{tp: tp, name: "withdrawing", records: started, basis: bu, reinsurance: "none"},
		{tp: tp, name: "not_withdrawing", records: never, basis: b0, reinsurance: "none"},
	}})
	a := m.run(t, "split_mixed.yaml", runOpts{})
	b := m.run(t, "split_two.yaml", runOpts{})
	d, err := monthlyTotalsDiff(filepath.Join(a, "aggregate_cashflows.csv"), filepath.Join(b, "aggregate_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}
