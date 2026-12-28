package projection

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// coiTableTimes is ulCOITable's rates times k, divided by div (12: the
// same rates as monthly ones).
func coiTableTimes(t *testing.T, k, div float64) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	f := func(x float64) string { return strconv.FormatFloat(x*k/div, 'g', -1, 64) }
	for a := 0; a <= 110; a++ {
		addSelectTestRates(&sb, a, f(2), f(3), f(math.Max(5+float64(a+2-40)/10, 0)))
	}
	tbl, err := assumptions.ReadCOITableCSV("coi x"+strconv.FormatFloat(k, 'g', -1, 64), strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// capTestBasis is ulTestBasis on q and w with a % of account value charge
// of 0.4% a year and every guaranteed maximum at k times the current
// charge (the COI table's rates too): k 1 is maximums at current.
func capTestBasis(t *testing.T, q, w, k float64) *assumptions.Basis {
	b := ulTestBasis(t, q, w)
	ul := b.UniversalLife
	ul.PctOfAVAnnual = assumptions.Flat(0.004)
	ul.GuaranteedCOITable = assumptions.Flat(coiTableTimes(t, k, 1))
	ul.Guaranteed = assumptions.GuaranteedCharges{
		PremiumLoad:        assumptions.Flat([]float64{0.06 * k}),
		PolicyFeeMonthly:   assumptions.Flat(10 * k),
		Per1000FaceMonthly: assumptions.Flat([]float64{0.08 * k, 0}),
		PctOfAVAnnual:      assumptions.Flat(0.004 * k),
	}
	return b
}

// noCaps is b without its maximums.
func noCaps(b *assumptions.Basis) *assumptions.Basis {
	out := *b
	ul := *b.UniversalLife
	ul.GuaranteedCOITable, ul.Guaranteed = assumptions.Varying[*assumptions.SelectUltimateTable]{}, assumptions.GuaranteedCharges{}
	out.UniversalLife = &ul
	return &out
}

// Maximums equal to the current charges: every existing column is the same,
// bit for bit, as without them, and no month is capped (capped means the
// maximum strictly below the current charge).
func TestULMaximumsAtCurrent(t *testing.T) {
	b := capTestBasis(t, 0.002, 0.03, 1)
	for _, mp := range []ModelPoint{ulPoint(0, 0), ulPoint(30, 9000)} {
		with, without := projectUL(t, mp, b, 360), projectUL(t, mp, noCaps(b), 360)
		sameColumns(t, &with.Flows, &without.Flows)
		c := with.Flows.Caps
		if c == nil || without.Flows.Caps != nil {
			t.Fatal("the maximums' columns: only with maximums")
		}
		if i := slices.IndexFunc(c.CappedInForce, func(x float64) bool { return x != 0 }); i >= 0 {
			t.Fatalf("month %d capped with maximums at current", i+1)
		}
		if with.Summary.Capped != nil {
			t.Fatalf("tally %+v, want none", with.Summary.Capped)
		}
		// The maximums' amounts are the charges (no month exhausts).
		f := &with.Flows
		for m := range 120 {
			for _, x := range []struct {
				name      string
				max, have float64
			}{{"COI", c.COI[m], f.COICharges[m]}, {"policy fees", c.PolicyFees[m], f.PolicyFees[m]}, {"per 1,000", c.Per1000[m], f.Per1000Charges[m]},
				{"M&E", c.MEFees[m], f.MEFees[m]}, {"loads", c.FrontEndLoads[m], f.FrontEndLoads[m]}} {
				if !relNear(x.max, x.have, 1e-12) {
					t.Fatalf("%s month %d: maximum %v, charge %v", x.name, m+1, x.max, x.have)
				}
			}
		}
	}
}

// capCell is a one-policy cell with no deaths or lapses that never runs
// out of account value.
func capCell() ModelPoint {
	mp := ulPoint(30, 9000)
	mp.PolicyCount = 1
	return mp
}

// Maximums above the current charges (the COI table 1.25 times, the policy
// fee 15 against 10, and so on): every existing column is the same, bit for
// bit, and each maximum's column is its charge times the ratio.
func TestULMaximumsAboveCurrent(t *testing.T) {
	b := capTestBasis(t, 0, 0, 1.25)
	b.UniversalLife.Guaranteed.PolicyFeeMonthly = assumptions.Flat(15.0)
	r, base := projectUL(t, capCell(), b, 240), projectUL(t, capCell(), noCaps(b), 240)
	sameColumns(t, &r.Flows, &base.Flows)
	f, c := &r.Flows, r.Flows.Caps
	for m := range f.InForce {
		for _, x := range []struct {
			name             string
			max, have, ratio float64
		}{{"COI", c.COI[m], f.COICharges[m], 1.25}, {"policy fees", c.PolicyFees[m], f.PolicyFees[m], 1.5}, {"per 1,000", c.Per1000[m], f.Per1000Charges[m], 1.25},
			{"M&E", c.MEFees[m], f.MEFees[m], 1.25}, {"loads", c.FrontEndLoads[m], f.FrontEndLoads[m], 1.25}} {
			if !relNear(x.max, x.ratio*x.have, 1e-12) {
				t.Fatalf("%s month %d: maximum %v, want %v × %v", x.name, m+1, x.max, x.ratio, x.have)
			}
		}
		if c.CappedInForce[m] != 0 {
			t.Fatalf("month %d capped", m+1)
		}
	}
	if f.FrontEndLoads[6] == 0 || f.Per1000Charges[6] != 0 || f.MEFees[6] == 0 {
		t.Fatal("the cell should pay a premium in month 7, have no per 1,000 charge after year 1 and an M&E fee")
	}
}

// Maximums below the current charges: each charge taken is its maximum's
// every month, and every policy in force is capped.
func TestULMaximumsBelowCurrent(t *testing.T) {
	b := capTestBasis(t, 0.002, 0.03, 0.8)
	r := projectUL(t, ulPoint(0, 0), b, 240)
	f, c := &r.Flows, r.Flows.Caps
	for m := range f.InForce {
		if f.COICharges[m] != c.COI[m] || f.PolicyFees[m] != c.PolicyFees[m] || f.Per1000Charges[m] != c.Per1000[m] {
			t.Fatalf("month %d: COI %v (max %v), fees %v (%v), per 1,000 %v (%v)", m+1, f.COICharges[m], c.COI[m], f.PolicyFees[m], c.PolicyFees[m], f.Per1000Charges[m], c.Per1000[m])
		}
		if !relNear(f.MEFees[m], c.MEFees[m], 1e-12) || !relNear(f.FrontEndLoads[m], c.FrontEndLoads[m], 1e-12) {
			t.Fatalf("month %d: M&E %v (max %v), loads %v (%v)", m+1, f.MEFees[m], c.MEFees[m], f.FrontEndLoads[m], c.FrontEndLoads[m])
		}
		if c.CappedInForce[m] != f.InForce[m] {
			t.Fatalf("month %d: capped in force %v, in force %v", m+1, c.CappedInForce[m], f.InForce[m])
		}
	}
	tally := r.Summary.Capped
	if tally == nil {
		t.Fatal("no tally")
	}
	for k := range capCharges {
		got := tally.Charges[k]
		want := 1 // every charge but the per premium charge, which has no maximum here
		if 1<<k == int(assumptions.MaxPerPremiumCharge) {
			want = 0
		}
		// Every charge is cut from the first month but the % of account
		// value charge, on no account value then: from the second.
		if got.Cells != want || want == 1 && (got.FirstIssueAge != 45 || got.FirstYear != 1 || !(got.Policies > 9.9 && got.Policies <= 10)) {
			t.Errorf("%s: %+v", CapChargeName(k), got)
		}
	}
}

// One charge capped at a time (on the increasing option, whose net amount
// at risk is the face, so the COI does not follow the account value): only
// that charge moves; the others stay, to rounding.
func TestULOneChargeCappedAtATime(t *testing.T) {
	mp := ulPoint(0, 0) // a new sale: the per 1,000 charge in year 1
	mp.PolicyCount = 1
	mp.UniversalLife.DBOption = DBIncreasing
	charges := func(f *CashFlows) map[string][]float64 {
		return map[string][]float64{"coi": f.COICharges, "fee": f.PolicyFees, "per1000": f.Per1000Charges, "me": f.MEFees, "load": f.FrontEndLoads}
	}
	for _, only := range []string{"coi", "fee", "per1000", "me", "load"} {
		b := ulTestBasis(t, 0, 0)
		ul := b.UniversalLife
		if only == "me" {
			ul.PctOfAVAnnual = assumptions.Flat(0.004)
		}
		switch only {
		case "coi":
			ul.GuaranteedCOITable = assumptions.Flat(coiTableTimes(t, 0.8, 1))
		case "fee":
			ul.Guaranteed.PolicyFeeMonthly = assumptions.Flat(8.0)
		case "per1000":
			ul.Guaranteed.Per1000FaceMonthly = assumptions.Flat([]float64{0.064, 0})
		case "me":
			ul.Guaranteed.PctOfAVAnnual = assumptions.Flat(0.0032)
		case "load":
			ul.Guaranteed.PremiumLoad = assumptions.Flat([]float64{0.048})
		}
		capped, base := projectUL(t, mp, b, 120), projectUL(t, mp, noCaps(b), 120)
		have, want := charges(&capped.Flows), charges(&base.Flows)
		for name := range have {
			moved := false
			for m := range have[name] {
				if !relNear(have[name][m], want[name][m], 1e-9) {
					moved = true
				}
			}
			if moved != (name == only) {
				t.Errorf("%s capped: %s moved %v", only, name, moved)
			}
		}
	}
}

// Mixed rate bases: the current table annual (divided by 12), the
// guaranteed one monthly with the current rates ÷ 12 × 1.1 (never caps) or
// × 0.9 (always caps, the charge the guaranteed exactly).
func TestULGuaranteedCOIMixedRateBases(t *testing.T) {
	mp := ulPoint(30, 9000)
	for _, k := range []float64{1.1, 0.9} {
		b := ulTestBasis(t, 0.002, 0.03)
		b.UniversalLife.GuaranteedCOITable = assumptions.Flat(coiTableTimes(t, k, 12))
		b.UniversalLife.GuaranteedCOIRateBasis = assumptions.COIMonthlyPer1000
		r := projectUL(t, mp, b, 240)
		f, c := &r.Flows, r.Flows.Caps
		if c.Set != assumptions.MaxCOI {
			t.Fatalf("set %b, want the COI alone", c.Set)
		}
		if k > 1 {
			base := projectUL(t, mp, noCaps(b), 240)
			sameColumns(t, f, &base.Flows)
		}
		for m := range f.InForce {
			if k > 1 && c.CappedInForce[m] != 0 {
				t.Fatalf("× %v month %d capped", k, m+1)
			}
			if k < 1 && (f.COICharges[m] != c.COI[m] || c.CappedInForce[m] != f.InForce[m]) {
				t.Fatalf("× %v month %d: COI %v, guaranteed %v; capped %v of %v", k, m+1, f.COICharges[m], c.COI[m], c.CappedInForce[m], f.InForce[m])
			}
		}
	}
}

// Vectors of different lengths: a 3-year current load against a 1-year
// maximum caps every year at it, years 4 and on included; [0] as the
// maximum charge per 1,000 caps it at 0, and [] is no maximum (ACT-362).
func TestULGuaranteedVectors(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.PremiumLoad = assumptions.Flat([]float64{0.08, 0.07, 0.06})
	b.UniversalLife.Guaranteed.PremiumLoad = assumptions.Flat([]float64{0.05})
	b.UniversalLife.Guaranteed.Per1000FaceMonthly = assumptions.Flat([]float64{0})
	mp := ulPoint(0, 0)
	r := projectUL(t, mp, b, 72)
	f := &r.Flows
	for y := range 6 {
		m := 12 * y // the anniversary: the annual premium
		if got := f.FrontEndLoads[m] / f.Premiums[m]; !near(got, 0.05, 1e-12) {
			t.Errorf("year %d: load %v, want 0.05", y+1, got)
		}
	}
	for m, x := range f.Per1000Charges {
		if x != 0 {
			t.Fatalf("month %d: per 1,000 charge %v, want 0 under a maximum of [0]", m+1, x)
		}
	}
	if f.Caps.Per1000[0] != 0 || f.Caps.CappedInForce[0] != f.InForce[0] {
		t.Fatalf("month 1: per 1,000 maximum %v, capped %v", f.Caps.Per1000[0], f.Caps.CappedInForce[0])
	}
	b.UniversalLife.Guaranteed.Per1000FaceMonthly = assumptions.Flat([]float64{})
	empty := projectUL(t, mp, b, 72)
	b.UniversalLife.Guaranteed.Per1000FaceMonthly = assumptions.Varying[[]float64]{}
	none := projectUL(t, mp, b, 72)
	if none.Flows.Per1000Charges[0] == 0 {
		t.Fatal("the fixture has no charge per 1,000")
	}
	sameColumns(t, &empty.Flows, &none.Flows)
}

// A load split at target: a single maximum caps both parts; a split one
// caps each part by its own.
func TestULGuaranteedLoadSplit(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(g *assumptions.GuaranteedCharges)
		want float64 // the year's load on 1,200, 1,000 of it up to target
	}{
		{"single", func(g *assumptions.GuaranteedCharges) { g.PremiumLoad = assumptions.Flat([]float64{0.07}) }, 1000*0.07 + 200*0.05},
		{"split", func(g *assumptions.GuaranteedCharges) {
			g.PremiumLoadUpToTarget, g.PremiumLoadExcess = assumptions.Flat([]float64{0.08}), assumptions.Flat([]float64{0.03})
		}, 1000*0.08 + 200*0.03},
		{"none", func(*assumptions.GuaranteedCharges) {}, 1000*0.1 + 200*0.05},
	} {
		b := ulTestBasis(t, 0, 0)
		ul := b.UniversalLife
		ul.HasLoadSplit, ul.PremiumLoad = true, assumptions.Flat([]float64{})
		ul.PremiumLoadUpToTarget, ul.PremiumLoadExcess = assumptions.Flat([]float64{0.1}), assumptions.Flat([]float64{0.05})
		c.set(&ul.Guaranteed)
		r := projectUL(t, ulPoint(0, 0), b, 12)
		if got := r.Flows.FrontEndLoads[0] / r.Flows.InForce[0]; !near(got, c.want, 1e-9) {
			t.Errorf("%s: load %v, want %v", c.name, got, c.want)
		}
	}
}

// readCOIGrid splits the fixture's comments, header and rate rows.
func readCOIGrid(t *testing.T, path string) (string, []string) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const header = "issue_age,policy_year,rate\n"
	comments, body, ok := strings.Cut(string(src), header)
	if !ok {
		t.Fatalf("%s: missing COI grid header", path)
	}
	return comments, strings.Split(strings.TrimSuffix(body, "\n"), "\n")
}

// writeCOICopy writes the UL fixture's COI table times k to dir.
func writeCOICopy(t *testing.T, dir, name string, k float64) string {
	t.Helper()
	comments, rows := readCOIGrid(t, "../testdata/ul_coi_select_ultimate.csv")
	for i, row := range rows {
		at := strings.LastIndexByte(row, ',')
		x, err := strconv.ParseFloat(row[at+1:], 64)
		if err != nil {
			t.Fatal(err)
		}
		rows[i] = row[:at+1] + strconv.FormatFloat(math.Min(x*k, 1000), 'g', -1, 64)
	}
	p := filepath.Join(dir, name)
	writeFile(t, p, comments+"issue_age,policy_year,rate\n"+strings.Join(rows, "\n")+"\n")
	return p
}

// fixtureULPoint is a standard nonsmoker male of the UL fixture's basis (COI
// scalar 1), issued at 35 two years before the valuation date.
func fixtureULPoint() ModelPoint {
	return ModelPoint{ID: "fx", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, UWClass: assumptions.Standard, IssueAge: 35, PolicyCount: 10, Face: 250000,
		PremiumMode: Annual, PayYears: 65, ModalPremium: 2400, DurationMonths: 24, AccountValue: AccountValueTerms{Value: 3000},
		UniversalLife: UniversalLifeTerms{DBOption: DBLevel, TargetPremium: 2000}}
}

// A sensitivity with the COI scalar × 1.5 and the policy fee × 2 on a basis
// whose maximums are the current charges × 1.2: both cap every month; the
// base run does not cap.
func TestULGuaranteedUnderSensitivity(t *testing.T) {
	dir := t.TempDir()
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	max := writeCOICopy(t, dir, "max.csv", 1.2)
	writeFile(t, filepath.Join(dir, "base.yaml"), "format_version: 2\nextends: "+td+"/liability_assumptions_ul.yaml\nbasis_name: max\nuniversal_life:\n"+
		"  coi:\n    guaranteed_table: "+max+"\n  charges:\n    guaranteed:\n      policy_fee_monthly: 10.8\n")
	writeFile(t, filepath.Join(dir, "sens.yaml"), "format_version: 2\nextends: base.yaml\nbasis_name: sens\nuniversal_life:\n"+
		"  coi:\n    scalar: {times: 1.5}\n  charges:\n    policy_fee_monthly: {times: 2}\n")
	for _, c := range []struct {
		file   string
		capped bool
	}{{"base.yaml", false}, {"sens.yaml", true}} {
		b, err := loadFixture(t, filepath.Join(dir, c.file))
		if err != nil {
			t.Fatal(err)
		}
		r := projectUL(t, fixtureULPoint(), b, 240)
		f, caps := &r.Flows, r.Flows.Caps
		for m := range f.InForce {
			if !(f.InForce[m] > 0) {
				break
			}
			if got := caps.CappedInForce[m] == f.InForce[m]; got != c.capped {
				t.Fatalf("%s month %d: capped %v, want %v", c.file, m+1, got, c.capped)
			}
			if c.capped && (f.COICharges[m] != caps.COI[m] || !near(f.PolicyFees[m], f.InForce[m]*10.8, 1e-9)) {
				t.Fatalf("%s month %d: COI %v (max %v), fees %v", c.file, m+1, f.COICharges[m], caps.COI[m], f.PolicyFees[m])
			}
		}
	}
}

// A keyed guaranteed COI table (sex, smoker) gives the same charges as one
// file per sex chosen by rules. Both cap: the fixture's COI scalars are 1
// for a standard male and 0.9 for a female.
func TestULGuaranteedKeyedTable(t *testing.T) {
	dir := t.TempDir()
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	m, f := writeCOICopy(t, dir, "m.csv", 0.8), writeCOICopy(t, dir, "f.csv", 0.85)
	comments, male := readCOIGrid(t, m)
	_, female := readCOIGrid(t, f)
	keyed := []string{"sex,smoker,issue_age,policy_year,rate"}
	for _, c := range []struct {
		sex  string
		rows []string
	}{{"M", male}, {"F", female}} {
		for _, row := range c.rows {
			keyed = append(keyed, c.sex+",nonsmoker,"+row)
		}
	}
	writeFile(t, filepath.Join(dir, "keyed.csv"), comments+strings.Join(keyed, "\n")+"\n")
	basis := func(name, table string) *assumptions.Basis {
		p := filepath.Join(dir, name+".yaml")
		writeFile(t, p, "format_version: 2\nextends: "+td+"/liability_assumptions_ul.yaml\nbasis_name: "+name+"\nuniversal_life:\n  coi:\n    guaranteed_table: "+table+"\n")
		b, err := loadFixture(t, p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	byKey := basis("keyed", "keyed.csv")
	byRule := basis("rules", "\n      - {sex: male, value: m.csv}\n      - {sex: female, value: f.csv}")
	for _, sex := range []assumptions.Sex{assumptions.Male, assumptions.Female} {
		mp := fixtureULPoint()
		mp.Sex = sex
		a, b := projectUL(t, mp, byKey, 240), projectUL(t, mp, byRule, 240)
		sameColumns(t, &a.Flows, &b.Flows)
		if !slices.Equal(a.Flows.Caps.COI, b.Flows.Caps.COI) || !slices.Equal(a.Flows.Caps.CappedInForce, b.Flows.Caps.CappedInForce) {
			t.Fatalf("%s: the guaranteed COI differs", sex)
		}
		if a.Flows.Caps.CappedInForce[0] == 0 {
			t.Fatalf("%s: a maximum below the current rates should cap", sex)
		}
	}
}

// The guaranteed COI table varies by plan: a plan without one (a blank
// table) has no maximum, and writes none of its columns.
func TestULGuaranteedByPlan(t *testing.T) {
	dir := t.TempDir()
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "plan.yaml")
	writeFile(t, p, "format_version: 2\nextends: "+td+"/liability_assumptions_ul.yaml\nbasis_name: plan\nuniversal_life:\n"+
		"  coi:\n    guaranteed_table:\n      - {plan: UL1, value: "+td+"/ul_guaranteed_coi.csv}\n      - {value: \"\"}\n")
	b, err := loadFixture(t, p)
	if err != nil {
		t.Fatal(err)
	}
	mp := fixtureULPoint()
	mp.PlanCode = "UL1"
	if r := projectUL(t, mp, b, 120); r.Flows.Caps == nil || r.Flows.Caps.Set != assumptions.MaxCOI {
		t.Fatal("plan UL1: want the COI maximum's columns")
	}
	other := mp
	other.PlanCode = "ULP"
	if r := projectUL(t, other, b, 120); r.Flows.Caps != nil {
		t.Fatalf("plan ULP: no maximum, want no columns; got set %b", r.Flows.Caps.Set)
	}
	// Into a buffer a UL1 policy wrote last: the written flags clear the
	// maximums' columns, so it is the projection into a new buffer, bit for
	// bit, and then back.
	e, err := NewEngine(b, Config{Product: ProductUL, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	shared := e.NewCashFlows()
	for _, p := range []ModelPoint{mp, other, mp} {
		want, err := e.Project(p)
		if err != nil {
			t.Fatal(err)
		}
		got, err := e.ProjectInto(p, shared)
		if err != nil {
			t.Fatal(err)
		}
		if d := bitDiff(reflect.ValueOf(got), reflect.ValueOf(want.Summary), "Summary"); d != "" {
			t.Fatalf("plan %s: %s", p.PlanCode, d)
		}
		if d := bitDiff(reflect.ValueOf(*shared), reflect.ValueOf(want.Flows), "CashFlows"); d != "" {
			t.Fatalf("plan %s: %s", p.PlanCode, d)
		}
	}
}

// IUL: maximums binding under pro_rata and fixed_first charge sourcing take
// the capped charges from the strategies, which sum to the account value;
// with one fixed strategy at the UL's rate the IUL is the UL, caps and all.
func TestIULGuaranteedCharges(t *testing.T) {
	ulb := capTestBasis(t, 0.002, 0.03, 0.8)
	mp := ulPoint(30, 9000)
	ul := projectUL(t, mp, ulb, 240)
	one := mp
	one.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{9000}}
	iul := projectIUL(t, one, iulFromUL(ulb, fixedStrategy("FIX", 0.04)), 240)
	sameColumns(t, &ul.Flows, &iul.Flows)
	if !slices.Equal(ul.Flows.Caps.COI, iul.Flows.Caps.COI) || !slices.Equal(ul.Flows.Caps.CappedInForce, iul.Flows.Caps.CappedInForce) {
		t.Fatal("the IUL's maximum columns differ from the UL's")
	}
	b := iulFromUL(ulb, fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0.06))
	mp.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{6000, 3000}, PremiumAllocation: []float64{0.5, 0.5}}
	for _, src := range []assumptions.ChargeSource{assumptions.ChargeProRata, assumptions.ChargeFixedFirst} {
		b.IndexedUniversalLife.ChargeSource = src
		r := projectIUL(t, mp, b, 240)
		f, c := &r.Flows, r.Flows.Caps
		for m := range f.InForce {
			// The charges are split over the strategies and added back: to rounding.
			if !relNear(f.COICharges[m], c.COI[m], 1e-12) || !relNear(f.PolicyFees[m], c.PolicyFees[m], 1e-12) || !relNear(f.Per1000Charges[m], c.Per1000[m], 1e-12) ||
				c.CappedInForce[m] != f.InForce[m] {
				t.Fatalf("%s month %d: the charges taken are not the maximums", src, m+1)
			}
			sum := 0.0
			for _, s := range f.FIA.Strategies {
				sum += s.AV[m]
			}
			if !relNear(sum, f.AccountValue[m], 1e-9) {
				t.Fatalf("%s month %d: strategies %v, account value %v", src, m+1, sum, f.AccountValue[m])
			}
		}
	}
}

// ULSG: the base's maximums leave the shadow accounts alone (they have
// their own charges).
func TestULGuaranteedLeavesShadowAccounts(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 0.5 + float64(i)/200
	}
	b := sgBasis(t, 0.002, 0.03, sgShadow("sg", 0.03, 5, coi))
	capped := *b
	ul := *b.UniversalLife
	ul.GuaranteedCOITable = assumptions.Flat(coiTableTimes(t, 0.5, 1))
	ul.Guaranteed.PolicyFeeMonthly = assumptions.Flat(4.0)
	capped.UniversalLife = &ul
	mp := sgPoint(36, 300)
	a, c := projectUL(t, mp, b, 240), projectUL(t, mp, &capped, 240)
	if a.Flows.SG == nil || c.Flows.SG == nil {
		t.Fatal("no shadow account columns")
	}
	for i := range a.Flows.SG.Guarantees {
		if x, y := a.Flows.SG.Guarantees[i].ShadowAtTiming, c.Flows.SG.Guarantees[i].ShadowAtTiming; !slices.Equal(x, y) {
			t.Fatalf("guarantee %d: shadow account values differ", i)
		}
	}
	if slices.Equal(a.Flows.COICharges, c.Flows.COICharges) {
		t.Fatal("the base's maximums should cap the policy's own COI")
	}
}
