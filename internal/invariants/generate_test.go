package invariants

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// seed fixes the generator: the same record set on every run.
const seed = 40

// valuations are the valuation dates records are generated at: month-ends
// of a 31-, a 30-, a 28- and a 29-day month. A projection file is valued at
// a month-end (SPEC_G2a): a mid-month date is refused when it loads.
var valuations = []time.Time{
	date(2026, 1, 31), date(2026, 4, 30), date(2026, 2, 28), date(2028, 2, 29),
}

// goldenValuation is the golden runs' valuation date: the templates'
// durations are taken at it.
var goldenValuation = date(2026, 1, 31)

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// issueDays are the days of the month records are issued on; a day past
// the end of a short month is its last day.
var issueDays = []int{1, 15, 28, 29, 30, 31}

// issueMonths are the issue month's place relative to the valuation
// month, in months: two before (the anniversary passed this policy year),
// on it (an anniversary at the valuation date's month), one after (an
// anniversary at the projection start) and three after (to come).
var issueMonths = []int{-2, 0, 1, 3}

// The product states a record may be put in (template.states says which
// a line's basis takes).
const (
	stNone            = ""
	stThinAV          = "thin_av"          // account value 1% of the template's
	stBelowDeductions = "below_deductions" // account value 0.50: below one month's deductions
	stDeficit         = "deficit"          // a zero account value carrying a guarantee deficit
	stLoanNear        = "loan_near"        // an opening loan at 90% of the cash value
	stBaseAboveAV     = "base_above_av"    // a GLWB benefit base three times the account value
	stGLWBStarted     = "glwb_started"     // lifetime withdrawals started
	stGLWBNotStarted  = "glwb_not_started" // not started
)

// Paid status.
const (
	payKeep   = ""
	payPaidUp = "paid_up" // premiums ended before the valuation date
	payPaying = "paying"  // premiums still due
)

var spiaTimings = []string{"immediate", "due"}

// genCase is one generated record's choices.
type genCase struct {
	valuation time.Time
	template  int // the template record
	day       int
	month     int // issueMonths
	mode      string
	paid      string
	state     string
	timing    string // a payout annuity's
	freq      string // a payout annuity's
}

func (c genCase) String() string {
	s := fmt.Sprintf("val %s rec %d day %d month %+d", c.valuation.Format(time.DateOnly), c.template, c.day, c.month)
	for _, x := range []string{c.mode, c.paid, c.state, c.timing, c.freq} {
		if x != "" {
			s += " " + x
		}
	}
	return s
}

// generated is a line's generated records, by valuation date.
type generated struct {
	tp       *template
	byVal    map[time.Time][]record
	cases    map[string]genCase // by record id
	replaced int                // unsupported states replaced by the template state
}

// generate builds a template line's records: the pairwise set over the
// valuation date, the template record, the issue day and month, the
// premium mode, the paid status and the product state (or, for a payout
// annuity, its timing and frequency); -invariants.full takes every
// combination of the date dimensions instead (generateCases).
func generate(t *testing.T, tp *template) *generated {
	t.Helper()
	g := &generated{tp: tp, byVal: map[time.Time][]record{}, cases: map[string]genCase{}}
	cases := generateCases(tp)
	next := len(cases)
	add := func(c genCase, i int) bool {
		r, ok := buildRecord(tp, c, i)
		if ok {
			g.byVal[c.valuation] = append(g.byVal[c.valuation], r)
			g.cases[r["id"]] = c
		}
		return ok
	}
	for i, c := range cases {
		if add(c, i) {
			continue
		}
		// Keep the date, template and every non-state pair even when the
		// chosen state is impossible (for example a loan on a new sale).
		base := c
		base.state = stNone
		if c.state == stNone || !add(base, i) {
			t.Fatalf("%s: cannot generate %s", tp.name, c)
		}
		g.replaced++
		if *full {
			continue
		}
		// State eligibility depends on template and issue month. Preserve
		// each feasible pair with the state by varying just one of those
		// dimensions. Extra IDs start after the original covering array.
		alt := c
		for alt.template = range tp.records {
			if add(alt, next) {
				next++
				break
			}
		}
		alt = c
		for _, alt.month = range issueMonths {
			if add(alt, next) {
				next++
				break
			}
		}
	}
	return g
}

func dimensions(tp *template) [][]string {
	dims := [][]string{}
	add := func(vals ...string) { dims = append(dims, vals) }
	vals := make([]string, len(valuations))
	for i := range valuations {
		vals[i] = strconv.Itoa(i)
	}
	add(vals...)
	recs := make([]string, len(tp.records))
	for i := range tp.records {
		recs[i] = strconv.Itoa(i)
	}
	add(recs...)
	days := make([]string, len(issueDays))
	for i, d := range issueDays {
		days[i] = strconv.Itoa(d)
	}
	add(days...)
	months := make([]string, len(issueMonths))
	for i, m := range issueMonths {
		months[i] = strconv.Itoa(m)
	}
	add(months...)
	if tp.spia {
		add(spiaTimings...)
		add(periodic...)
	} else {
		add(append([]string{""}, tp.modes...)...)
		if tp.modes != nil {
			add(payKeep, payPaidUp, payPaying)
		} else {
			add(payKeep)
		}
		add(append([]string{stNone}, tp.states...)...)
	}
	return dims
}

// generateCases is the cases for a template line.
func generateCases(tp *template) []genCase {
	rng := rand.New(rand.NewPCG(seed, uint64(len(tp.name))*7919+uint64(tp.name[0])))
	dims := dimensions(tp)
	var rows [][]int
	if *full {
		rows = fullRows(dims, rng)
	} else {
		rows = pairwise(dims, rng)
	}
	var out []genCase
	for _, row := range rows {
		v := func(d int) string { return dims[d][row[d]] }
		vi, _ := strconv.Atoi(v(0))
		ri, _ := strconv.Atoi(v(1))
		day, _ := strconv.Atoi(v(2))
		mo, _ := strconv.Atoi(v(3))
		c := genCase{valuation: valuations[vi], template: ri, day: day, month: mo}
		if tp.spia {
			c.timing, c.freq = v(4), v(5)
		} else {
			c.mode, c.paid, c.state = v(4), v(5), v(6)
		}
		out = append(out, c)
	}
	return out
}

// pairwise is a covering array of strength 2 over dims (each a list of
// values): every pair of values of two dimensions is in some row. Greedy
// (AETG): each row is the best of a few candidates built from an uncovered
// pair, the other dimensions filled one at a time with the value covering
// the most new pairs.
func pairwise(dims [][]string, rng *rand.Rand) [][]int {
	type pair struct{ d1, v1, d2, v2 int }
	uncovered := map[pair]bool{}
	for a := range dims {
		for b := a + 1; b < len(dims); b++ {
			for i := range dims[a] {
				for j := range dims[b] {
					uncovered[pair{a, i, b, j}] = true
				}
			}
		}
	}
	newPairs := func(row []int, set []bool) int {
		n := 0
		for a := range dims {
			for b := a + 1; b < len(dims); b++ {
				if set[a] && set[b] && uncovered[pair{a, row[a], b, row[b]}] {
					n++
				}
			}
		}
		return n
	}
	var rows [][]int
	for len(uncovered) > 0 {
		// The uncovered pairs in a fixed order, so that the rng's draws
		// alone decide.
		keys := make([]pair, 0, len(uncovered))
		for p := range uncovered {
			keys = append(keys, p)
		}
		slices.SortFunc(keys, func(x, y pair) int {
			if c := (x.d1*1000 + x.v1) - (y.d1*1000 + y.v1); c != 0 {
				return c
			}
			return (x.d2*1000 + x.v2) - (y.d2*1000 + y.v2)
		})
		var best []int
		bestN := -1
		for range 20 {
			p := keys[rng.IntN(len(keys))]
			row := make([]int, len(dims))
			set := make([]bool, len(dims))
			row[p.d1], row[p.d2] = p.v1, p.v2
			set[p.d1], set[p.d2] = true, true
			for _, d := range rng.Perm(len(dims)) {
				if set[d] {
					continue
				}
				set[d] = true
				bv, bn := 0, -1
				for _, v := range rng.Perm(len(dims[d])) {
					row[d] = v
					if n := newPairs(row, set); n > bn {
						bv, bn = v, n
					}
				}
				row[d] = bv
			}
			all := make([]bool, len(dims))
			for i := range all {
				all[i] = true
			}
			if n := newPairs(row, all); n > bestN {
				best, bestN = row, n
			}
		}
		for a := range dims {
			for b := a + 1; b < len(dims); b++ {
				delete(uncovered, pair{a, best[a], b, best[b]})
			}
		}
		rows = append(rows, best)
	}
	return rows
}

// fullRows is every combination of the first four dimensions (valuation,
// record, issue day and month), each row given the other dimensions'
// values in turn (cycling, so every value appears with many date
// combinations): the date dimensions exhaustive, where the wave's findings
// were, the features many times over.
func fullRows(dims [][]string, rng *rand.Rand) [][]int {
	var rows [][]int
	k := 0
	for a := range dims[0] {
		for b := range dims[1] {
			for c := range dims[2] {
				for d := range dims[3] {
					row := []int{a, b, c, d}
					for e := 4; e < len(dims); e++ {
						row = append(row, (k+rng.IntN(1+e))%len(dims[e]))
					}
					rows = append(rows, row)
					k++
				}
			}
		}
	}
	return rows
}

// templateDuration is a template record's months in force at the golden
// valuation date, and whether it is a new sale (issued on that date).
func templateDuration(r record) (months int, newSale bool) {
	issue, err := time.Parse(time.DateOnly, r["issue_date"])
	if err != nil {
		return 0, false
	}
	if issue.Equal(goldenValuation) {
		return 0, true
	}
	return monthsBetween(issue, goldenValuation), false
}

// monthsBetween is the calendar months from a's month to b's.
func monthsBetween(a, b time.Time) int {
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
}

// clampDay is year-month-day, the day cut to the month's last.
func clampDay(y int, m time.Month, d int) time.Time {
	first := date(y, m, 1)
	last := first.AddDate(0, 1, -1).Day()
	return date(first.Year(), first.Month(), min(d, last))
}

// buildRecord is a case's record from its template record; false when the
// case does not apply to it (a state the record cannot take).
func buildRecord(tp *template, c genCase, i int) (record, bool) {
	src := tp.records[c.template]
	r := src.clone()
	r["id"] = fmt.Sprintf("G%03d_%s", i, src["id"])
	dur, newSale := templateDuration(src)
	if newSale {
		// A new sale stays one: issued on the valuation date.
		r["issue_date"] = c.valuation.Format(time.DateOnly)
	} else {
		years := max(1, (dur+6)/12)
		target := c.valuation.AddDate(0, 0, 1-c.valuation.Day()) // the valuation month's 1st
		target = target.AddDate(-years, c.month, 0)
		issue := clampDay(target.Year(), target.Month(), c.day)
		if !issue.Before(c.valuation) {
			issue = issue.AddDate(-1, 0, 0)
		}
		shift := monthsBetween(mustDate(src["issue_date"]), issue)
		r["issue_date"] = issue.Format(time.DateOnly)
		if fp := src["first_payment_date"]; fp != "" {
			f := mustDate(fp)
			moved := clampDay(f.Year(), f.Month()+time.Month(shift), f.Day())
			r["first_payment_date"] = moved.Format(time.DateOnly)
		}
	}
	if tp.spia {
		r["payment_timing"] = c.timing
		r["annuity_frequency"] = c.freq
		// A payment per period: the template's monthly payment × the
		// months in a period, so that the annual income is the same.
		if pay := num(src["annuity_payment"]); pay > 0 {
			r["annuity_payment"] = fmtNum(pay * float64(monthsPer(c.freq)) / float64(monthsPer(orDefault(src["annuity_frequency"], "monthly"))))
		}
		return r, true
	}
	if c.mode != "" && src["premium_mode"] != "single" && num(src["modal_premium"]) > 0 {
		old := orDefault(src["premium_mode"], "annual")
		annual := num(src["modal_premium"]) * float64(12/monthsPer(old))
		if c.mode == "single" {
			r["premium_mode"], r["pay_years"] = "single", "1"
			r["modal_premium"] = fmtNum(annual * 5)
		} else {
			r["premium_mode"] = c.mode
			r["modal_premium"] = fmtNum(annual * float64(monthsPer(c.mode)) / 12)
		}
	}
	// A post-level term record pays level premiums for its whole level
	// term: its paying period is not varied.
	if c.paid != payKeep && r["premium_mode"] != "single" && !newSale && r["pay_years"] != "" && r["plt_to_age"] == "" {
		completed := completedYears(mustDate(r["issue_date"]), c.valuation)
		limit := 200
		if cy := num(r["coverage_years"]); cy > 0 {
			limit = int(cy)
		}
		if ca := num(r["coverage_to_age"]); ca > 0 {
			limit = int(ca) - int(num(r["issue_age"]))
		}
		switch c.paid {
		case payPaidUp:
			// At least two years: one year of periodic premiums is not a
			// traditional policy the engine projects.
			if completed >= 2 {
				r["pay_years"] = strconv.Itoa(min(completed, limit))
			}
		case payPaying:
			if py := int(num(r["pay_years"])); py <= completed {
				r["pay_years"] = strconv.Itoa(min(completed+3, limit))
			}
		}
	}
	if newSale && c.state != stNone {
		return r, false // a new sale's account value is 0: no state to put it in
	}
	if c.state == stLoanNear && !slices.Contains(tp.fields, "account_value") && monthsBetween(mustDate(r["issue_date"]), c.valuation) < dur {
		// The loan is 90% of the template's cash value at the golden
		// valuation date: a traditional record younger than it can have a
		// lower cash value than its loan (overloaned at the valuation
		// date, a row error), so it is not generated. (An account value
		// record keeps its template's values, so its loan stays within.)
		return r, false
	}
	return applyState(tp, r, c.state)
}

// applyState puts a record in a product state.
func applyState(tp *template, r record, state string) (record, bool) {
	av := accountValue(r)
	switch state {
	case stNone:
	case stThinAV:
		if av <= 0 {
			return r, false
		}
		setAccountValue(r, av*0.01)
	case stBelowDeductions:
		setAccountValue(r, 0.5)
	case stDeficit:
		if r["sg_status"] == "lost" {
			return r, false
		}
		setAccountValue(r, 0)
		r["sg_deficit"] = "250"
	case stLoanNear:
		cv := openingCashValue(tp, r)
		if cv <= 0 {
			return r, false
		}
		r["loan_balance"] = fmtNum(0.9 * cv)
	case stBaseAboveAV:
		if av <= 0 {
			return r, false
		}
		r["glwb_benefit_base"] = fmtNum(3 * av)
	case stGLWBStarted:
		r["glwb_withdrawals_started"] = "Y"
		if r["minimum_cash_value"] == "" {
			if av <= 0 {
				return r, false
			}
			r["minimum_cash_value"] = fmtNum(0.85 * av)
		}
	case stGLWBNotStarted:
		r["glwb_withdrawals_started"], r["glwb_start_age"] = "N", ""
	}
	return r, true
}

func mustDate(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(fmt.Sprintf("generated record: date %q: %v", s, err))
	}
	return d
}

// completedYears are the policy years completed from an issue date to a
// valuation date, on the issue month's 1st (the SPEC_39 snap).
func completedYears(issue, valuation time.Time) int {
	return (monthsBetween(issue, valuation) + 1) / 12
}

func monthsPer(freq string) int {
	switch freq {
	case "annual":
		return 12
	case "semiannual":
		return 6
	case "quarterly":
		return 3
	}
	return 1
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// accountValue is a record's account value per policy: its account_value,
// or the sum of its strategy values.
func accountValue(r record) float64 {
	if s := r["account_value"]; s != "" {
		return num(s)
	}
	sum := 0.0
	for _, v := range strings.Split(r["strategy_values"], "|") {
		sum += num(v)
	}
	return sum
}

// setAccountValue sets a record's account value per policy, its strategy
// values scaled to sum to it (equal shares when they summed to 0), and an
// opening loan cut to 90% of it (the loan's collateral is in it).
func setAccountValue(r record, av float64) {
	if l := num(r["loan_balance"]); l > 0.9*av {
		r["loan_balance"] = fmtNum(0.9 * av)
	}
	if s := r["strategy_values"]; s != "" {
		parts := strings.Split(s, "|")
		old := accountValue(record{"strategy_values": s})
		for i, p := range parts {
			share := 1 / float64(len(parts))
			if old > 0 {
				share = num(p) / old
			}
			parts[i] = fmtNum(av * share)
		}
		r["strategy_values"] = strings.Join(parts, "|")
		if r["account_value"] != "" {
			r["account_value"] = fmtNum(av)
		}
		return
	}
	r["account_value"] = fmtNum(av)
}

// openingCashValue is a record's cash value per policy at the golden
// valuation date, from the golden run's policy summary of its template
// record (near enough for a loan "near the loanable value" at a duration
// a few months away).
func openingCashValue(tp *template, r record) float64 {
	id := r["id"]
	if i := strings.Index(id, "_"); i >= 0 {
		id = id[i+1:]
	}
	rows, err := readCSVFile(filepath.Join(expectedDir, tp.run, tp.golden, "policy_summary.csv"))
	if err != nil {
		return 0
	}
	ic, cc, nc := slices.Index(rows[0], "id"), slices.Index(rows[0], "opening_cash_value_total"), slices.Index(rows[0], "policy_count")
	for _, row := range rows[1:] {
		if row[ic] == id && num(row[nc]) > 0 {
			return num(row[cc]) / num(row[nc])
		}
	}
	return 0
}

// log writes a line's generated record set to the test log (-v):
// the seed and the counts by valuation date (dumpOnFailure writes the
// records themselves when a test fails).
func (g *generated) log(t *testing.T) {
	t.Helper()
	var parts []string
	n := 0
	for _, v := range valuations {
		parts = append(parts, fmt.Sprintf("%s:%d", v.Format(time.DateOnly), len(g.byVal[v])))
		n += len(g.byVal[v])
	}
	t.Logf("generated %s (seed %d, %s): %d records (%s), %d unsupported states replaced", g.tp.name, seed, map[bool]string{false: "pairwise", true: "full"}[*full], n, strings.Join(parts, " "), g.replaced)
}

// dumpOnFailure writes the generated records on failure and logs their path.
func (g *generated) dumpOnFailure(t *testing.T, v time.Time) {
	t.Helper()
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		path := filepath.Join(os.TempDir(), fmt.Sprintf("invariants_%s_%s.csv", g.tp.name, v.Format("20060102")))
		fields := writeInforceFields(g.tp, g.byVal[v])
		rows := [][]string{fields}
		for _, r := range g.byVal[v] {
			row := make([]string, len(fields))
			for j, f := range fields {
				row[j] = r[f]
			}
			rows = append(rows, row)
		}
		if err := writeCSVFile(path, rows); err != nil {
			t.Errorf("write records (seed %d) to %s: %v", seed, path, err)
			return
		}
		t.Logf("the records (seed %d) are in %s", seed, path)
	})
}

// Test the records actually built, not just the rows selected before
// ruling out states a template cannot take.
func TestGeneratedRecords(t *testing.T) {
	for _, tp := range templates(t) {
		g := generate(t, tp)
		g.log(t)
		dims := dimensions(tp)
		type pair struct {
			i, j int
			a, b string
		}
		pairs := map[pair]bool{}
		dates := map[[4]string]bool{}
		values := make([]map[string]bool, len(dims))
		for i := range dims {
			values[i] = map[string]bool{}
		}
		for _, c := range g.cases {
			date := [4]string{strconv.Itoa(slices.Index(valuations, c.valuation)), strconv.Itoa(c.template), strconv.Itoa(c.day), strconv.Itoa(c.month)}
			dates[date] = true
			row := append(date[:], c.mode, c.paid, c.state)
			if tp.spia {
				row = append(date[:], c.timing, c.freq)
			}
			for i, a := range row {
				values[i][a] = true
				if !*full {
					for j, b := range row[:i] {
						pairs[pair{i, j, a, b}] = true
					}
				}
			}
		}
		if *full {
			want := len(valuations) * len(tp.records) * len(issueDays) * len(issueMonths)
			if len(dates) != want || len(g.cases) != want {
				t.Errorf("%s: %d distinct date combinations in %d cases, want %d", tp.name, len(dates), len(g.cases), want)
			}
		}
		for i, dim := range dims {
			for _, a := range dim {
				if !values[i][a] {
					t.Errorf("%s: missing dimension %d value %q", tp.name, i, a)
				}
				if *full {
					continue
				}
				for j, other := range dims[:i] {
					for _, b := range other {
						if !pairs[pair{i, j, a, b}] && feasiblePair(tp, i, j, a, b) {
							t.Errorf("%s: missing pair %d=%q and %d=%q", tp.name, i, a, j, b)
						}
					}
				}
			}
		}
	}
}

// Only product state can conflict with another dimension. Probe every
// possible completion of the template or month before accepting a gap.
func feasiblePair(tp *template, i, j int, a, b string) bool {
	const templateDim, monthDim, stateDim = 1, 3, 6
	if i != stateDim || (j != templateDim && j != monthDim) {
		return true
	}
	for r := range tp.records {
		for _, m := range issueMonths {
			if (j == templateDim && strconv.Itoa(r) != b) || (j == monthDim && strconv.Itoa(m) != b) {
				continue
			}
			c := genCase{valuation: valuations[0], template: r, day: 1, month: m, state: a}
			if _, ok := buildRecord(tp, c, 0); ok {
				return true
			}
		}
	}
	return false
}
