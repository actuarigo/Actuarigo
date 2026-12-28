package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const bonusYAML = `dividends:
  method: reversionary_bonus
  bonus:
    kind: super_compound
    rate_by_policy_year:
      - {plan: P2, value: [0.01]}
      - {value: [0.02, 0.025]}
    rate_on_bonuses_by_policy_year: [0.04]
    cash_value_rate: {table: bonus_cv.csv}
  terminal_bonus:
    pct_of_total_by_policy_year: [0, 0.1]
    on: [death, surrender]
    from_year: 2
`

// writeBonusBasis writes validYAML plus a dividends block, with the bonus
// cash value tables beside it.
func writeBonusBasis(t *testing.T, div string) string {
	t.Helper()
	p := writeParBasis(t, div)
	for name, body := range map[string]string{
		"bonus_cv.csv":     "years_to_maturity,rate\n0,1\n1,0.96\n2,0.92\n",
		"bonus_cv_ag.csv":  "attained_age,rate\n40,0.3\n41,0.31\n",
		"bonus_cv_bad.csv": "issue_age,issue_age,rate\n40,40,0.3\n",
		"bonus_cv_hi.csv":  "attained_age,rate\n40,30\n",
	} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(p), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestLoadBonus(t *testing.T) {
	b, err := LoadBasis(writeBonusBasis(t, bonusYAML))
	if err != nil {
		t.Fatal(err)
	}
	d := b.Dividends
	if d.Method != DividendMethodBonus || d.Bonus == nil || d.Bonus.Kind != "super_compound" || d.Bonus.Interim != "pro_rata" ||
		!flatIs(d.FirstDividendYear, 1) || d.Bonus.Cash || d.PostMortem != "none" ||
		!d.Bonus.TerminalOnDeath || d.Bonus.TerminalOnMaturity || !d.Bonus.TerminalOnSurrender || !flatIs(d.Bonus.TerminalFromYear, 2) {
		t.Fatalf("bonus %+v, dividends %+v", d.Bonus, d)
	}
	pb, err := b.For(Policy{IssueAge: 35, PlanCode: "P1"})
	if err != nil {
		t.Fatal(err)
	}
	pd := pb.Dividends
	if len(pd.BonusRate) != 2 || pd.BonusRate[1] != 0.025 || pd.BonusRateOnBonuses[0] != 0.04 || pd.TerminalBonusPct[1] != 0.1 || pd.Scale != nil {
		t.Errorf("policy bonus %+v", pd)
	}
	// The cash value table: by years to maturity, the nearest rate outside.
	cv := pd.BonusCashValues
	if cv.By != "years_to_maturity" || cv.Rate(1) != 0.96 || cv.Rate(-3) != 1 || cv.Rate(40) != 0.92 {
		t.Errorf("cash values %+v", cv)
	}
	if pb2, _ := b.For(Policy{IssueAge: 35, PlanCode: "P2"}); pb2.Dividends.BonusRate[0] != 0.01 {
		t.Errorf("plan P2 rate %v", pb2.Dividends.BonusRate)
	}

	// The defaults: compound, terminal bonus on death and maturity, and the
	// terminal bonus written as one string (as the GUI writes it).
	b, err = LoadBasis(writeBonusBasis(t, `dividends:
  method: reversionary_bonus
  bonus:
    rate_by_policy_year: [0.02]
    cash_value_rate: {table: bonus_cv_ag.csv}
    bonuses_on_paid_up: false
    interim_bonus: none
    first_bonus_year: 3
  terminal_bonus:
    pct_of_total_by_policy_year: [0.1]
    on: "maturity, surrender"
  cash_bonus: true
`))
	if err != nil {
		t.Fatal(err)
	}
	d = b.Dividends
	if d.Bonus.Kind != "compound" || d.Bonus.Interim != "none" || !flatIs(d.FirstDividendYear, 3) || !d.Bonus.Cash ||
		d.Bonus.TerminalOnDeath || !d.Bonus.TerminalOnMaturity || !d.Bonus.TerminalOnSurrender {
		t.Errorf("defaults %+v", d.Bonus)
	}
	if cv := d.Bonus.CashValueRate.Values()[0]; cv.By != "attained_age" || cv.Rate(30) != 0.3 {
		t.Errorf("cash values by age %+v", cv)
	}
}

// A blank terminal_bonus.on, however it is written, pays on death and
// maturity: an empty list too, which the product page wrote through 0.3.0.
func TestTerminalBonusOnBlank(t *testing.T) {
	for _, on := range []string{"", "    on: ~\n", "    on: []\n", "    on: \"\"\n"} {
		b, err := LoadBasis(writeBonusBasis(t, "dividends:\n  method: reversionary_bonus\n  bonus: {rate_by_policy_year: [0.02]}\n  terminal_bonus:\n    pct_of_total_by_policy_year: [0.1]\n"+on))
		if err != nil {
			t.Errorf("%q: %v", on, err)
			continue
		}
		if x := b.Dividends.Bonus; !x.TerminalOnDeath || !x.TerminalOnMaturity || x.TerminalOnSurrender {
			t.Errorf("%q: paid on death %v, maturity %v, surrender %v; want death and maturity", on, x.TerminalOnDeath, x.TerminalOnMaturity, x.TerminalOnSurrender)
		}
	}
}

func TestLoadBonusRejectsBadBlocks(t *testing.T) {
	base := `dividends:
  method: reversionary_bonus
  bonus:
    rate_by_policy_year: [0.02]
    cash_value_rate: {table: bonus_cv.csv}
`
	for _, c := range []struct{ name, yaml, want string }{
		{"scale keys under bonuses", base + "  scale: {table: scale.csv}\n  accumulation_rate: 0.03\n",
			"dividends.accumulation_rate applies to method: scale only; this one is method: reversionary_bonus"},
		{"bonus keys under the scale", dividendsYAML + "  cash_bonus: true\n  terminal_bonus: {pct_of_total_by_policy_year: [0.1]}\n",
			"dividends.cash_bonus applies to method: reversionary_bonus only; this one is method: scale"},
		{"bad kind", base + "    kind: reversionary\n", `dividends.bonus.kind "reversionary"`},
		{"rate on bonuses for compound", base + "    rate_on_bonuses_by_policy_year: [0.03]\n", "is for kind super_compound only"},
		{"calendar year declarations", base + "    declared_at: calendar_year_end\n", "calendar_year_end is not yet supported"},
		{"percent rate", strings.Replace(base, "[0.02]", "[2]", 1), "outside [0, 1]"},
		{"bad interim", base + "    interim_bonus: half\n", "dividends.bonus.interim_bonus"},
		{"bad exit", base + "  terminal_bonus: {pct_of_total_by_policy_year: [0.1], on: [lapse]}\n", `terminal_bonus.on "lapse"`},
		{"first year 0", base + "    first_bonus_year: 0\n", "first_bonus_year = 0"},
		{"cash value header", strings.Replace(base, "bonus_cv.csv", "bonus_cv_bad.csv", 1), "two columns name issue_age"},
		{"cash value per 1,000", strings.Replace(base, "bonus_cv.csv", "bonus_cv_hi.csv", 1), "rate 30 is outside the table's bounds (from 0 to 1)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := LoadBasis(writeBonusBasis(t, c.yaml))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// Reduced paid-up is not supported (SPEC_V2): dividends_on_paid_up and
// bonuses_on_paid_up true are refused, naming the key; false loads.
func TestOnPaidUpRefused(t *testing.T) {
	bonus := func(v string) string {
		return strings.Replace(bonusYAML, "  bonus:\n", "  bonus:\n    bonuses_on_paid_up: "+v+"\n", 1)
	}
	if _, err := LoadBasis(writeBonusBasis(t, bonus("false"))); err != nil {
		t.Fatalf("bonuses_on_paid_up false: %v", err)
	}
	if _, err := LoadBasis(writeBonusBasis(t, bonus("true"))); err == nil || !strings.Contains(err.Error(), "bonus.bonuses_on_paid_up: "+NoReducedPaidUp) {
		t.Errorf("bonuses_on_paid_up true: err %v", err)
	}
	if _, err := LoadBasis(writeParBasis(t, dividendsYAML+"  dividends_on_paid_up: false\n")); err != nil {
		t.Fatalf("dividends_on_paid_up false: %v", err)
	}
	if _, err := LoadBasis(writeParBasis(t, dividendsYAML+"  dividends_on_paid_up: true\n")); err == nil || !strings.Contains(err.Error(), "dividends_on_paid_up: "+NoReducedPaidUp) {
		t.Errorf("dividends_on_paid_up true: err %v", err)
	}
}
