package drift

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// blankCases are runs that show a number or a list of numbers that can vary: the line, a typed value
// that moves an output, and the keys it needs beside it. A key of a block
// embedded in another has its run in embeddedCase.
var blankCases = map[string]operatorCase{
	"dividends.bonus.first_bonus_year":                                  {run: "par", line: "wl_bonus", male: 2},
	"dividends.dividend_scale_scalar":                                   {run: "par", line: "wl_par", male: 0.5},
	"dividends.first_dividend_year":                                     {run: "par", line: "wl_par", male: 60},
	"dividends.interest_adjustment.scale_rate":                          {run: "par", line: "wl_par", male: 0.02},
	"dividends.terminal_bonus.from_year":                                {run: "par", line: "wl_bonus", male: 60},
	"dividends.terminal_dividend_from_year":                             {run: "par", line: "wl_par", male: 60},
	"dividends.terminal_dividend_scalar":                                {run: "par", line: "wl_par", male: 0.5, with: map[string]string{"dividends.dividend_scale_scalar": "0.8"}},
	"endowment.maturity_pct_of_face":                                    {run: "main", line: "endowment", male: 0.5},
	"eti_election":                                                      {run: "wl", line: "wl", male: 1},
	"eti_mortality_scalar":                                              {run: "wl", line: "wl", male: 0.5},
	"expenses.premium_tax":                                              {run: "main", line: "preneed", male: 0.02},
	"expenses.scale":                                                    {run: "main", line: "preneed", male: 0.5},
	"fixed_indexed_annuity.rider_fee_pct_of_av":                         {run: "main", line: "fia", male: 0.02},
	"indexed_universal_life.charges.guaranteed.pct_of_av_annual":        {run: "main", line: "iul", male: 0},
	"indexed_universal_life.charges.guaranteed.per_premium_charge":      {run: "main", line: "iul", male: 0, with: map[string]string{"indexed_universal_life.charges.per_premium_charge": "4"}},
	"indexed_universal_life.charges.guaranteed.policy_fee_monthly":      {run: "main", line: "iul", male: 0},
	"interest_sensitive_whole_life.coi.additive":                        {run: "main", line: "iswl", male: 0.02},
	"interest_sensitive_whole_life.coi.scalar":                          {run: "main", line: "iswl", male: 0.5},
	"interest_sensitive_whole_life.death_benefit_fund_factor":           {run: "main", line: "iswl", male: 2},
	"interest_sensitive_whole_life.guaranteed_rate":                     {run: "av", line: "iswl", male: 0.03, with: map[string]string{"interest_sensitive_whole_life.increase": "credited_to_fund"}},
	"interest_sensitive_whole_life.pct_of_fund_annual":                  {run: "main", line: "iswl", male: 0.02},
	"interest_sensitive_whole_life.policy_fee_monthly":                  {run: "main", line: "iswl", male: 2},
	"interest_sensitive_whole_life.surrender_value_factor_while_paying": {run: "main", line: "iswl", male: 0.5},
	"lapse.additive":                                                    {run: "main", line: "preneed", male: 0.02},
	"lapse.scalar":                                                      {run: "main", line: "preneed", male: 0.5},
	"lapse.scalar_while_guaranteed":                                     {run: "main", line: "ulsg", male: 0.5},
	"maturity_age":                                                      {run: "wl", line: "wl", male: 100},
	"mortality.additive":                                                {run: "main", line: "preneed", male: 0.02},
	"mortality.scalar":                                                  {run: "main", line: "preneed", male: 0.5},
	"paid_up_lapse.additive":                                            {run: "main", line: "preneed", male: 0.02},
	"paid_up_lapse.scalar":                                              {run: "main", line: "preneed", male: 0.5},
	"policy_loans.credited_rate_on_collateral":                          {run: "main", line: "ulsg", male: 0.05},
	"post_level_term.art_policy_fee_annual":                             {run: "plt", line: "term_plt", male: 20},
	"post_level_term.deterioration_effectiveness":                       {run: "plt", line: "term_plt", male: 0.5},
	"post_level_term.level_policy_fee_annual":                           {run: "plt", line: "term_plt", male: 20},
	"post_level_term.shock_lapse_max":                                   {run: "main", line: "term", male: 0.5},
	"post_level_term.shock_lapse_per_jump_ratio":                        {run: "main", line: "term", male: 0.02},
	"premium.policy_fee_annual":                                         {run: "rates", line: "term_rates", male: 2},
	"account_value.contract.minimum_cash_value.premium_pct":             {run: "alm", line: "fda", male: 0.9, with: map[string]string{"account_value.contract.minimum_cash_value.rate": "0.05", "account_value.contract.surrender_charge_by_policy_year": years(0.5)}},
	"indexed_universal_life.net_cash_value_trigger_from_policy_year":    {run: "av", line: "iul", male: 60, with: map[string]string{"indexed_universal_life.lapse_trigger": "net_cash_value", "indexed_universal_life.charges.policy_fee_monthly": "400", "indexed_universal_life.secondary_guarantees": "null"}},
	"universal_life.net_cash_value_trigger_from_policy_year":            {run: "av", line: "ul", male: 60, with: map[string]string{"universal_life.lapse_trigger": "net_cash_value", "universal_life.charges.policy_fee_monthly": "400"}},
	"universal_life.grace_period_months":                                {run: "av", line: "ul", male: 4, with: map[string]string{"universal_life.charges.policy_fee_monthly": "900"}},
	"universal_life.maturity_age":                                       {run: "av", line: "ul", male: 100},
	// Lists by policy year: one rate, every year.
	"commissions.chargebacks.death_by_policy_year":                  {run: "main", line: "term", male: 0.5, typed: years(0.5)},
	"commissions.chargebacks.lapse_by_policy_year":                  {run: "main", line: "term", male: 0.5, typed: years(0.5)},
	"dividends.accumulation_withdrawal_by_policy_year":              {run: "par", line: "wl_par", male: 0.1},
	"dividends.bonus.rate_by_policy_year":                           {run: "par", line: "wl_bonus", male: 0.05},
	"dividends.bonus.rate_on_bonuses_by_policy_year":                {run: "par", line: "wl_bonus", male: 0.1},
	"dividends.terminal_bonus.pct_of_total_by_policy_year":          {run: "par", line: "wl_bonus", male: 0.5},
	"dividends.terminal_bonus.per_1000_of_sa_by_policy_year":        {run: "par", line: "wl_bonus", male: 5, with: map[string]string{"dividends.terminal_bonus.pct_of_total_by_policy_year": "null"}},
	"dividends.terminal_dividend_per_1000_by_policy_year":           {run: "par", line: "wl_par", male: 5},
	"interest_sensitive_whole_life.premium_load_by_policy_year":     {run: "main", line: "iswl", male: 0.2},
	"interest_sensitive_whole_life.surrender_charge_by_policy_year": {run: "main", line: "iswl", male: 0.5, typed: years(0.5)},
	"lapse.rates_by_policy_year":                                    {run: "main", line: "preneed", male: 0.2},
	"paid_up_lapse.rates_by_policy_year":                            {run: "wl", line: "wl", male: 0.2, with: map[string]string{"eti_election": "1"}},
	"premium.front_end_load_by_policy_year":                         {run: "main", line: "fia_flex", male: 0.2},
	"premium.bonus_by_policy_year":                                  {run: "main", line: "fia_flex", male: 0.2},
}

// blankNotShown are the declared numbers no run can show a value of, each
// with why.
var blankNotShown = map[string]string{
	"post_level_term.guaranteed_art_policy_fee_annual":              "read by the US statutory term reserve alone, which no golden line shows: TestBlankPostLevelFees (assumptions)",
	"fixed_indexed_annuity.contract.minimum_cash_value.premium_pct": "every FIA line's records hold a minimum cash value, so a run without the key is refused; the FDA's is the same block",
	"rpu_election":                                              "any value but 0 is refused: reduced paid-up is not supported",
	"rpu_min_premium_years":                                     "any value but 0 is refused: reduced paid-up is not supported",
	"policy_loans.max_loan_pct_of_available":                    "any value is refused: new loans are not modeled",
	"mortality.rated_age_grade_off.start_age":                   "needs both ages: TestBlankGradeOffIsFullRating (assumptions)",
	"mortality.rated_age_grade_off.end_age":                     "needs both ages: TestBlankGradeOffIsFullRating (assumptions)",
	"policy_loans.utilization_by_policy_year":                   "any value but 0 is refused: new loans are not modeled",
	"lapse.skew_by_policy_year":                                 "moves lapses within a year, which no line's output shows: TestBlankRuleLoads (internal/gui) compares the policies",
	"post_level_term.excess_lapse_reference":                    "no line's records reach it: a rule with no value and an empty list are the same list to it",
	"universal_life.charges.premium_load_excess_by_policy_year": "no UL line pays above a target; the IUL's is the same block",
	"premium.pct_by_policy_year":                                "must be given where premium.type is fixed_pct, and is refused elsewhere",
	"premium.scale_by_policy_year":                              "given at all, it adds the premium_scale_pattern column: TestBlankRuleLoads (internal/gui) compares the policies",
	"post_level_term.flat_multiple":                             "must be given where deterioration_method is flat_multiple, and is refused elsewhere: TestFlatMultipleDefaultSaves (internal/gui)",
	"fixed_indexed_annuity.contract.minimum_cash_value.present_value_test.maturity_years":         "an FDA's test only",
	"fixed_indexed_annuity.contract.minimum_cash_value.present_value_test.max_rate_over_contract": "an FDA's test only",
}

// declaredCase is the run that shows a declared number (blankCases, or the
// embedded block's own); no run when there is none.
func declaredCase(key string) operatorCase {
	c, ok := blankCases[key]
	if rest, ul := strings.CutPrefix(key, "universal_life."); !ok && ul {
		c = embeddedCase("indexed_universal_life." + rest)
		with := map[string]string{}
		for k, x := range c.with {
			with[strings.TrimPrefix(k, "indexed_")] = x
		}
		c.run, c.line, c.with = "main", "ulsg", with
		if in, ok := blankCases["indexed_"+key]; ok { // a guaranteed maximum: below the charge
			c.male, c.with = in.male, nil
			for k, x := range in.with {
				c.with = map[string]string{strings.TrimPrefix(k, "indexed_"): x}
			}
		}
	} else if !ok {
		c = embeddedCase(key)
	}
	return c
}

// A rule left blank runs as the key left out, on every number and list by year a
// file can vary, in both ways a file can hold one: `~`, and the number the page writes for it
// (the declared blank, where that is a number). So does a policy that a table has
// no row for, the key's or a rule's own (ACT-359). Every output file is
// compared, and a typed value must move one. The collateral rate may not be
// left out where loans read it, and a blank rule of it is 0.
func TestBlankRuleRunsAsLeftOut(t *testing.T) {
	t.Parallel()
	declared := map[string]assumptions.VariedNumber{}
	for _, n := range assumptions.VariedNumbers() {
		declared[n.Key] = n
	}
	for key := range blankNotShown {
		if _, ok := declared[key]; !ok {
			t.Errorf("%s is no declared number: take it off blankNotShown", key)
		}
	}
	for key, d := range declared {
		if _, ok := blankNotShown[key]; ok {
			continue
		}
		c := declaredCase(key)
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			without := "null"
			if key == "policy_loans.credited_rate_on_collateral" { // not left out where it is read: such a rule is 0
				without = "0"
			}
			blankForms(t, c, d, without, func(v variant, value string) map[string]string {
				keys := map[string]string{key: value}
				for k, x := range c.with {
					keys[k] = x
				}
				return keys
			})
		})
	}
}

// blankForms runs case c with number d left out (without), typed, and in
// each form that gives a policy no value: a blank rule and a table with no
// row for it. keys are the file's keys with the number at value.
func blankForms(t *testing.T, c operatorCase, d assumptions.VariedNumber, without string, keys func(v variant, value string) map[string]string) {
	t.Helper()
	if c.run == "" {
		t.Fatal("no run for it: add one to blankCases")
	}
	v := newVariant(t)
	r := goldenRuns[slices.IndexFunc(goldenRuns, func(r goldenRun) bool { return r.name == c.run })]
	lines := goldenLines(t, v.dir, r)
	i := slices.IndexFunc(lines, func(l projection.Line) bool { return l.Name == c.line })
	if i < 0 {
		t.Fatalf("no line %s in %s", c.line, c.run)
	}
	src, _ := filepath.Rel(v.dir, lines[i].Assumptions)
	v.write(t, cmtSeries, "year,cmt_5y\n2015,0.02\n2024,0.03\n2027,0.04\n2029,0.05\n2031,0.03\n")
	raw := v.read(t, r.projection)
	if c.records != nil {
		c.records(t, v)
	}
	runFile := func(name, value string) string {
		t.Helper()
		dir, err := runLineOn(t, v, r, raw, c.line, name)
		if err != nil {
			t.Fatalf("%s: %v", value, err)
		}
		return dir
	}
	run := func(name, value string) string {
		body := "format_version: 2\nextends: " + src + "\n" + nestKeys(t, keys(v, value))
		if err := os.WriteFile(v.path(name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return runFile(name, value)
	}
	// A blank cell of the in-force column the number is read from, with no
	// value given for one: the program stops and names it, or runs on.
	if err := os.WriteFile(v.path("cell.yaml"), []byte("format_version: 2\nextends: "+src+"\n"+nestKeys(t, keys(v, "{from_inforce: cell}"))), 0o644); err != nil {
		t.Fatal(err)
	}
	err := blankCell(t, v.path("cell.yaml"), lines[i].Product)
	if stops := slices.Contains(stopsOnBlankCell, d.Key); stops != (err != nil) || stops && !strings.Contains(err.Error(), "in-force attribute cell is blank, and from_inforce has no default") {
		t.Errorf("a record with a blank cell: %v; stopsOnBlankCell says it stops: %v", err, stops)
	}
	cmp := comparison{tol: relTol, ignore: provenance, paths: true}
	value := func(x float64) string {
		if c.typed != "" {
			return c.typed
		}
		if d.List {
			return fmt.Sprintf("[%v]", x)
		}
		return fmt.Sprint(x)
	}
	leftOut := run("left_out.yaml", without)
	typed := run("typed.yaml", "[{value: "+value(c.male)+"}]")
	if d, err := treeDiff(leftOut, typed, cmp); err != nil || d == "" {
		t.Fatalf("a typed %v moves no output of %s/%s: nothing is shown (%v)", c.male, c.run, c.line, err)
	}
	blanks := []string{"null"}
	if x, number := d.Number(); c.item { // a page writes an item's blank as null; a file may give the number
		if number && blankItemNumberRefused[d.Key] == "" {
			blanks = append(blanks, value(x))
		}
	} else if d.List { // what the page writes, and 0.3.0 wrote for a guaranteed maximum
		blanks = append(blanks, "[]")
		whole := run("whole.yaml", "[]") // for every policy, not in a rule
		if d, err := treeDiff(leftOut, whole, cmp); err != nil || d != "" {
			t.Errorf("[] is not the key left out: %s %v", d, err)
		}
	} else if number {
		blanks = append(blanks, d.Value)
	}
	for _, x := range blanks {
		blank := run("blank"+x+".yaml", "[{plan: NONE, value: "+value(c.male)+"}, {value: "+x+"}]")
		if d, err := treeDiff(leftOut, blank, cmp); err != nil || d != "" {
			t.Errorf("a rule of %s is not the key left out: %s %v", x, d, err)
		}
	}
	// A table with no row for the policy: read by the key, and by a rule.
	table := "plan_code,value\nNONE," + fmt.Sprint(c.male) + "\n"
	if d.List {
		table = "plan_code,policy_year,rate\nNONE,1," + fmt.Sprint(c.male) + "\n"
	}
	if err := os.WriteFile(v.path("misses.csv"), []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, read := range map[string]string{"table": "{from_table: misses.csv}", "rule_table": "[{from_table: misses.csv}]"} {
		missed := run(name+".yaml", read)
		if d, err := treeDiff(leftOut, missed, cmp); err != nil || d != "" {
			t.Errorf("a policy the table misses (%s) is not the key left out: %s %v", read, d, err)
		}
	}
	// Under an operator (owner, 2026-12-23): a blank that stands for a
	// number is that number, as the whole key left out is where the
	// loader takes an operator there; any other blank, and a list's,
	// is left alone. A policy a table misses is as one with a blank rule.
	if c.item { // an operator is refused inside a list item: a file replaces a list whole
		return
	}
	under := func(over string, op string) string {
		name := "under_" + over
		if err := os.WriteFile(v.path(name), []byte("format_version: 2\nextends: "+over+"\n"+nestKeys(t, map[string]string{d.Key: op})), 0o644); err != nil {
			t.Fatal(err)
		}
		return runFile(name, op+" over "+over)
	}
	same := func(what, a, b string) {
		t.Helper()
		if d, err := treeDiff(a, b, cmp); err != nil || d != "" {
			t.Errorf("%s: %s %v", what, d, err)
		}
	}
	if !c.block { // a key of its own (inside a block: assumptions/bad_part_test.go)
		// A code with no value is an error, not a blank: refused under an
		// operator and under a link as it is alone.
		bad := func(over, value string) error {
			name := "bad_" + over
			if err := os.WriteFile(v.path(name), []byte("format_version: 2\nextends: "+over+"\n"+nestKeys(t, map[string]string{d.Key: value})), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := runLineOn(t, v, r, raw, c.line, name)
			return err
		}
		alone := bad("typed.yaml", "{from_inforce: num, codes: {Y: null}, default: "+value(c.male)+"}")
		if alone == nil || !d.List && !strings.Contains(alone.Error(), "no value") {
			t.Errorf("a code with no value: %v", alone)
		}
		for _, over := range []string{"{times: 2}", "{plus: 1}", "[{plan: NONE, value: " + value(c.male) + "}, {from_base: true}]"} {
			if err := bad("bad_typed.yaml", over); err == nil || !d.List && !strings.Contains(err.Error(), "no value") {
				t.Errorf("a code with no value under %s: %v", over, err)
			}
		}
		// Policies with no rule: an operator that changes nothing leaves
		// the outcome as it was, with rows left on Base or not. Most keys
		// stop the run; a guaranteed maximum runs at its blank.
		write := func(name, over, value string) {
			if err := os.WriteFile(v.path(name), []byte("format_version: 2\nextends: "+over+"\n"+nestKeys(t, map[string]string{d.Key: value})), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write("none_cleared.yaml", "typed.yaml", "null")
		write("none.yaml", "none_cleared.yaml", "[{plan: NONE, value: "+value(c.male)+"}]")
		write("none_rows.yaml", "none.yaml", "[{plan: OTHER, value: "+value(c.male)+"}, {from_base: true}]")
		// A link with a rule after it is where the merge marks them.
		write("none_marked.yaml", "none.yaml", "[{sex: male, from_base: true}, {sex: female, from_base: true}, {value: "+value(c.male)+"}]")
		for _, over := range []string{"none.yaml", "none_rows.yaml", "none_marked.yaml"} {
			alone, stop := runLineOn(t, v, r, raw, c.line, over)
			if stop != nil && !strings.Contains(stop.Error(), d.Key+": no rule matches") {
				t.Errorf("no rule for a policy: %v", stop)
			}
			for _, op := range []string{"{times: 1}", "{plus: 0}"} {
				write("none_op.yaml", over, op)
				got, err := runLineOn(t, v, r, raw, c.line, "none_op.yaml")
				switch {
				case (stop == nil) != (err == nil) || err != nil && err.Error() != stop.Error():
					t.Errorf("no rule for a policy, %s under %s: %v; without it: %v", over, op, err, stop)
				case err == nil:
					if d, err := treeDiff(alone, got, cmp); err != nil || d != "" {
						t.Errorf("no rule for a policy, %s under %s: %s %v", over, op, d, err)
					}
				}
			}
		}
	}
	number, scales := d.Number()
	if d.From != "" { // another input's number: the ISWL fixture's floor
		number, scales = 0.015, true
	}
	if !scales || d.List {
		op := "{times: 1.1}"
		if last := d.Key[strings.LastIndex(d.Key, ".")+1:]; strings.Contains(last, "age") || strings.Contains(last, "every_years") || strings.Contains(last, "maturity_years") || c.whole { // a whole number
			op = "{plus: 1}"
		}
		over := []string{"blanknull.yaml", "table.yaml", "rule_table.yaml"}
		if d.Key == "eti_election" { // 0 or 1
			op, over = "{plus: 1}", []string{"blank_off.yaml"}
			run(over[0], "[{plan: NONE, value: 0}, {value: null}]")
		}
		for _, o := range over {
			same(o+" under "+op+" is not left alone", leftOut, under(o, op))
			if c.block { // a none held as 0 would be refused, or be a value
				same(o+" under {times: 1} is not left alone", leftOut, under(o, "{times: 1}"))
			}
		}
		if !scales && !d.List && !d.NeedsBase {
			same("the key left out under "+op+" is not left alone", leftOut, under("left_out.yaml", op))
		}
		return
	}
	ops := []string{fmt.Sprintf("{plus: %v}", c.male-number)} // to the value typed, which moves an output
	if number != 0 && c.male != 0 {
		ops = append(ops, fmt.Sprintf("{times: %v}", c.male/number))
	}
	if number == 0 { // a blank of 0 scaled is still 0, never refused
		run("blank_zero.yaml", fmt.Sprintf("[{plan: NONE, value: %v}, {value: null}]", c.male))
		same("a blank rule under {times: 1} is not the key left out", leftOut, under("blank_zero.yaml", "{times: 1}"))
	}
	if err := os.WriteFile(v.path("misses.csv"), fmt.Appendf(nil, "plan_code,value\nNONE,%v\n", number), 0o644); err != nil { // the row in range under them
		t.Fatal(err)
	}
	run("blank_under.yaml", fmt.Sprintf("[{plan: NONE, value: %v}, {value: null}]", number))
	for _, op := range ops {
		for _, o := range []string{"blank_under.yaml", "table.yaml", "rule_table.yaml"} {
			same(o+" under "+op+" is not the number typed", typed, under(o, op))
		}
		if !d.NeedsBase {
			same("the key left out under "+op+" is not the number typed", typed, under("left_out.yaml", op))
		}
	}
}
