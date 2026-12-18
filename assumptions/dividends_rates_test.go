package assumptions

import (
	"strings"
	"testing"
	"time"
)

// The dividends block's review fixes (SPEC 2c): the accumulation rate's
// floor, the interest adjustment, the changes by calendar year and the
// bonus declarations.

// accumulation_rate takes an optional floor, on a tenor or a specified
// rate; a bare rate and a rate without one have none.
func TestDividendsAccumulationFloor(t *testing.T) {
	file := scenarioOptions(t, "interest_scenarios_3.yaml", "")
	load := func(rate string) (*Dividends, error) {
		b, err := LoadBasisWith(writeParBasis(t, strings.Replace(dividendsYAML, "accumulation_rate: 0.03", "accumulation_rate: "+rate, 1)), file)
		if err != nil {
			return nil, err
		}
		return b.Dividends, nil
	}
	d, err := load("{tenor: 5y, scalar: 1, spread: 0, floor: 0.015}")
	if err != nil {
		t.Fatal(err)
	}
	if r := oneRate(d.AccumulationRate); r.Floor == nil || *r.Floor != 0.015 || r.Source.Tenor != "5y" {
		t.Fatalf("rate %+v floor %v", r.Source, r.Floor)
	}
	for _, rate := range []string{"0.03", "{rate: 0.03}", "{tenor: 5y}"} {
		d, err := load(rate)
		if err != nil {
			t.Fatal(err)
		}
		if r := oneRate(d.AccumulationRate); r.Floor != nil {
			t.Errorf("%s: floor %v, want none", rate, *r.Floor)
		}
	}
	if d, err := load("{rate: 0.03, floor: 0.04}"); err != nil || *oneRate(d.AccumulationRate).Floor != 0.04 || oneRate(d.AccumulationRate).Source.Rate != 0.03 {
		t.Errorf("a specified rate with a floor: %v %+v", err, d)
	}
	for rate, want := range map[string]string{
		"{tenor: 5y, floor: -1}":     "dividends.accumulation_rate.floor = -1 must be greater than -1",
		"{tenor: 5y, flor: 0.01}":    "flor",
		"{tenor: 5y, floor: [0.01]}": "dividends.accumulation_rate.floor takes one value (a number), not a list",
	} {
		if _, err := load(rate); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", rate, err, want)
		}
	}
}

// interest_adjustment: its defaults, the reserve tables, a tenor that makes
// the line read the scenarios, and the errors.
func TestDividendsInterestAdjustment(t *testing.T) {
	const withFile = "  # the projection's interest_scenarios_3.yaml\n"
	load := func(block string) (*Basis, error) {
		var opts LoadOptions
		if strings.HasSuffix(block, withFile) {
			opts = scenarioOptions(t, "interest_scenarios_3.yaml", "")
		}
		return LoadBasisWith(writeParBasis(t, dividendsYAML+"  interest_adjustment:\n"+block), opts)
	}
	b, err := load("    dividend_rate: 0.05\n    scale_rate: 0.0525\n")
	if err != nil {
		t.Fatal(err)
	}
	a := b.Dividends.InterestAdjustment
	if a == nil || a.BaseKind != "cash_value" || a.PUABase != "none" || !flatIs(a.ScaleRate, 0.0525) || oneRate(a.DividendRate).Source.Rate != 0.05 || a.Reserve != nil || b.ReadsScenario() {
		t.Fatalf("adjustment %+v", a)
	}
	b, err = load("    dividend_rate: {tenor: 10y, spread: -0.01, floor: 0.02}\n    scale_rate: 0.06\n    pua_base: pua_cash_value\n" +
		"    base: {kind: reserve_table, table: scale.csv, net_premium: {table: np.csv}}\n" + withFile)
	if err != nil {
		t.Fatal(err)
	}
	a = b.Dividends.InterestAdjustment
	if a.BaseKind != "reserve_table" || a.PUABase != "pua_cash_value" || *oneRate(a.DividendRate).Floor != 0.02 || oneRate(a.DividendRate).Source.Tenor != "10y" || !b.ReadsScenario() {
		t.Fatalf("adjustment %+v", a)
	}
	// (scale.csv at y − 1 = 2) + (np.csv at issue age 35)
	if v, err := a.Base(35, 3, true); err != nil || v != 2.5+4.0 {
		t.Errorf("base(35, 3) = %v, %v; want 6.5", v, err)
	}
	if v, err := a.Base(36, 1, true); err != nil || v != 4.5 {
		t.Errorf("base(36, 1) = %v, %v; want the net premium 4.5", v, err)
	}
	if _, err := a.Base(35, 5, true); err == nil {
		t.Error("a policy year outside the reserve table: no error")
	}
	for block, want := range map[string]string{
		"    dividend_rate: 0.05\n    scale_rate: -1\n":                                                       "scale_rate = -1 must be greater than -1",
		"    dividend_rate: {tenor: 7y}\n    scale_rate: 0.05\n" + withFile:                                   "tenor 7y is not in",
		"    dividend_rate: {tenor: 10y}\n    scale_rate: 0.05\n":                                             "reads a tenor",
		"    dividend_rate: 0.05\n    scale_rate: 0.05\n    base: {table: scale.csv}\n":                       "are for kind reserve_table (this is cash_value)",
		"    dividend_rate: 0.05\n    scale_rate: 0.05\n    base: {kind: asset_share}\n":                      `base.kind "asset_share" must be cash_value or reserve_table`,
		"    dividend_rate: 0.05\n    scale_rate: 0.05\n    pua_base: pua_face\n":                             `pua_base "pua_face" must be none or pua_cash_value`,
		"    dividend_rate: 0.05\n    scale_rate: 0.05\n    base: {kind: reserve_table, table: nofile.csv}\n": "nofile.csv",
	} {
		if _, err := load(block); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", block, err, want)
		}
	}
}

// interest_adjustment is for the scale: under reversionary bonuses it is an
// error.
func TestDividendsInterestAdjustmentNotForBonuses(t *testing.T) {
	_, err := LoadBasis(writeBonusBasis(t, bonusYAML+"  interest_adjustment: {dividend_rate: 0.05, scale_rate: 0.05}\n"))
	if err == nil || !strings.Contains(err.Error(), "dividends.interest_adjustment applies to method: scale only; this one is method: reversionary_bonus") {
		t.Errorf("error %v", err)
	}
}

// scale_scalar_by_calendar_year: a map of calendar years, each entry's
// multiplier holding until the next.
func TestDividendsScaleByCalendarYear(t *testing.T) {
	b, err := LoadBasis(writeParBasis(t, dividendsYAML+"  scale_scalar_by_calendar_year: {2028: 0.85, 2027: 0.90}\n"))
	if err != nil {
		t.Fatal(err)
	}
	d := b.Dividends
	for year, want := range map[int]float64{2026: 1, 2027: 0.9, 2028: 0.85, 2040: 0.85} {
		if got := d.CalendarScalar(year); got != want {
			t.Errorf("%d: %v, want %v", year, got, want)
		}
	}
	for body, want := range map[string]string{
		"  scale_scalar_by_calendar_year: {next: 0.9}\n": `"next" must be a calendar year`,
		"  scale_scalar_by_calendar_year: {2027: -1}\n":  "scale_scalar_by_calendar_year[2027] = -1 must not be negative",
		"  scale_scalar_by_calendar_year: [2027, 0.9]\n": "dividends.scale_scalar_by_calendar_year takes a block of keys, not a list",
	} {
		if _, err := LoadBasis(writeParBasis(t, dividendsYAML+body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", body, err, want)
		}
	}
	if _, err := LoadBasis(writeBonusBasis(t, bonusYAML+"  scale_scalar_by_calendar_year: {2027: 0.9}\n")); err == nil || !strings.Contains(err.Error(), "dividends.scale_scalar_by_calendar_year applies to method: scale only") {
		t.Errorf("under bonuses: %v", err)
	}
}

// bonus.rate_by_declaration and terminal_bonus.pct_by_declaration: lists of
// dated entries in date order, varying by plan.
func TestBonusDeclarations(t *testing.T) {
	body := strings.Replace(bonusYAML, "    rate_by_policy_year:", "    rate_by_declaration:\n      - {plan: P2, value: [{from: 2030-01-01, rate: 0.05, rate_on_bonuses: 0.06}]}\n"+
		"      - {value: [{from: 2027-04-01, rate: 0.04, rate_on_bonuses: 0.045}, {from: 2028-04-01, rate: 0.03, rate_on_bonuses: 0.035}]}\n    rate_by_policy_year:", 1)
	body = strings.Replace(body, "    from_year: 2\n", "    from_year: 2\n    pct_by_declaration: [{from: 2027-01-01, pct: 0.2}]\n", 1)
	b, err := LoadBasis(writeBonusBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	pd, err := b.Dividends.For(Policy{IssueAge: 35, PlanCode: "P1"})
	if err != nil {
		t.Fatal(err)
	}
	date := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	if _, ok := pd.BonusDeclared(date("2027-03-31")); ok {
		t.Error("a declaration before the first entry")
	}
	if d, ok := pd.BonusDeclared(date("2027-04-01")); !ok || d.Rate != 0.04 || d.RateOnBonuses != 0.045 {
		t.Errorf("on the first entry's date: %+v %v", d, ok)
	}
	if d, ok := pd.BonusDeclared(date("2031-01-01")); !ok || d.Rate != 0.03 {
		t.Errorf("after the last: %+v %v", d, ok)
	}
	if d, ok := pd.TerminalDeclared(date("2027-01-01")); !ok || d.Value != 0.2 {
		t.Errorf("terminal: %+v %v", d, ok)
	}
	if pd2, _ := b.Dividends.For(Policy{IssueAge: 35, PlanCode: "P2"}); len(pd2.BonusDeclarations) != 1 || pd2.BonusDeclarations[0].Rate != 0.05 {
		t.Errorf("by plan: %+v", pd2.BonusDeclarations)
	}
	decl := func(entries string) string {
		return strings.Replace(bonusYAML, "    rate_by_policy_year:", "    rate_by_declaration: "+entries+"\n    rate_by_policy_year:", 1)
	}
	for body, want := range map[string]string{
		decl("[{from: 2027-04-01, rate: 0.04, rate_on_bonuses: 2}]"):                                                           "outside [0, 1]",
		decl("[{from: 1 April 2027, rate: 0.04, rate_on_bonuses: 0.04}]"):                                                      "must be a date, YYYY-MM-DD",
		decl("[{from: 2028-01-01, rate: 0.04, rate_on_bonuses: 0.04}, {from: 2027-01-01, rate: 0.03, rate_on_bonuses: 0.03}]"): "must be after the entry before's",
		decl("[]"): "is empty",
		strings.Replace(bonusYAML, "    from_year: 2\n", "    from_year: 2\n    pct_by_declaration: [{from: 2027-01-01, pct: 6}]\n", 1): "outside [0, 5]",
	} {
		if _, err := LoadBasis(writeBonusBasis(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", body, err, want)
		}
	}
}

// interim_bonus full; terminal_bonus.base and the per 1,000 form, one or
// the other.
func TestBonusInterimAndTerminalBases(t *testing.T) {
	load := func(body string) (*Basis, error) { return LoadBasis(writeBonusBasis(t, body)) }
	b, err := load(strings.Replace(bonusYAML, "    cash_value_rate:", "    interim_bonus: full\n    cash_value_rate:", 1))
	if err != nil || b.Dividends.Bonus.Interim != "full" || b.Dividends.Bonus.TerminalBase != "sa_plus_attached" || b.Dividends.Bonus.TerminalPer1000 {
		t.Fatalf("interim full: %v %+v", err, b.Dividends.Bonus)
	}
	terminal := func(lines string) string {
		return strings.Replace(bonusYAML, "    pct_of_total_by_policy_year: [0, 0.1]\n", lines, 1)
	}
	b, err = load(terminal("    pct_of_total_by_policy_year: [0.1]\n    base: attached\n"))
	if err != nil || b.Dividends.Bonus.TerminalBase != "attached" {
		t.Fatalf("base attached: %v %+v", err, b.Dividends.Bonus)
	}
	for _, lines := range []string{"    per_1000_of_sa_by_policy_year: [0, 440]\n", "    pct_of_total_by_policy_year: []\n    per_1000_of_sa_by_policy_year: [0, 440]\n    base: sa\n",
		"    per_1000_of_sa_by_policy_year: [440]\n    base: sa_plus_attached\n    per_1000_by_declaration: [{from: 2027-01-01, per_1000: 450}]\n"} {
		b, err := load(terminal(lines))
		if err != nil {
			t.Fatalf("%q: %v", lines, err)
		}
		if bo := b.Dividends.Bonus; !bo.TerminalPer1000 || bo.TerminalBase != "sa" {
			t.Errorf("%q: %+v", lines, bo)
		}
	}
	for lines, want := range map[string]string{
		"    pct_of_total_by_policy_year: [0.1]\n    per_1000_of_sa_by_policy_year: [440]\n":                         "give one or the other",
		"    per_1000_of_sa_by_policy_year: [440]\n    base: attached\n":                                             "per 1,000 of the sum assured (base sa)",
		"    pct_of_total_by_policy_year: [0.1]\n    base: face\n":                                                   `terminal_bonus.base "face" must be sa_plus_attached, sa or attached`,
		"    per_1000_of_sa_by_policy_year: [20000]\n":                                                               "per_1000_of_sa_by_policy_year[0] = 20000 is outside",
		"    per_1000_of_sa_by_policy_year: [440]\n    pct_by_declaration: [{from: 2027-01-01, pct: 0.1}]\n":         "with per_1000_of_sa_by_policy_year give per_1000_by_declaration",
		"    pct_of_total_by_policy_year: [0.1]\n    per_1000_by_declaration: [{from: 2027-01-01, per_1000: 450}]\n": "goes with per_1000_of_sa_by_policy_year",
		"    per_1000_of_sa_by_policy_year: [440]\n    per_1000_by_declaration: [{from: 2027-01-01, pct: 0.1}]\n":    "give per_1000",
	} {
		if _, err := load(terminal(lines)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", lines, err, want)
		}
	}
}
