//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// A part of each kind of block and list set from a new table of its own runs
// as the same number typed in the file (ACT-427): the table's one value in
// place of {from_table: …} gives the same results, and not those of before.
func TestPartFromItsTableRunsAsTyped(t *testing.T) {
	std := func(t *testing.T) *env { return newEnvWith(t, featuresProjection) }
	const fdaMVA = "\naccount_value:\n  contract:\n    market_value_adjustment: {formula: standard, period_months: 12, renews: true, market_rate: {tenor: 5y, scalar: 1.0, spread: 0.0}, floor: -0.10, cap: 0.10}\n"
	for _, c := range []struct {
		name            string
		env             func(*testing.T) *env
		line, page, key string
		value           string
		seed            string // the file the line then reads, over its own
	}{
		{"expense", newItemSrcEnv, "endowment", "expenses", "expenses.items[3].rate", "70", ""},
		{"commission", newItemSrcEnv, "endowment", "commissions", "commissions.items[0].to_policy_year", "3", ""},
		{"rider", newItemSrcEnv, "rterm", "riders", "riders[0].commission_pct_of_premium", "0.02", ""},
		{"FIA income rider", newItemSrcEnv, "fiag", "riders", "fixed_indexed_annuity.contract.glwb.roll_up.rate", "0.02", ""},
		{"FDA income rider", newItemSrcEnv, "fdag", "riders", "account_value.contract.glwb.roll_up.rate", "0.02", ""},
		{"strategy", newItemSrcEnv, "fia", "fixed", "fixed_indexed_annuity.strategies[12].declared_rate_by_policy_year.spread", "0.002", ""},
		{"crediting", newItemSrcEnv, "fdag", "crediting", "account_value.crediting.floor", "0.06", ""},
		{"MVA", std, "fda", "features", "account_value.contract.market_value_adjustment.floor", "-0.001", fdaMVA},
		{"dynamic lapse", std, "ul", "lapse", "lapse.dynamic.cap", "1.1", "\nlapse:\n  dynamic: {market_rate: {tenor: 5y, scalar: 1.0, spread: 0.02}, sensitivity: 20, floor: 0.5, cap: 3.0}\n"},
		{"secondary guarantee", std, "ulsg", "features", "universal_life.secondary_guarantees[0].policy_fee_monthly", "9", ""},
		{"guaranteed maximum", std, "ul", "charges", "universal_life.charges.guaranteed.policy_fee_monthly", "50", ""},
		{"improvement", std, "fda", "mortality", "mortality.improvement.base_year", "2002", ""},
		{"rate with a floor", newItemSrcEnv, "endowment", "dividends", "dividends.accumulation_rate.floor", "0.06", "PAR"},
		{"mode factors", std, "term", "features", "post_level_term.art_modal_factors.monthly", "0.2", "PLT"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t)
			file := e.lineFile(c.line)
			base := file
			if c.seed != "" {
				file = "act427_seed.yaml"
				from, seed := base, c.seed
				if seed == "PAR" { // participating, its dividends left to accumulate
					from, seed = "endowment_par.yaml", "\ndividends:\n  option: accumulate\n  accumulation_rate: {rate: 0.05, floor: 0.04}\n"
				}
				if seed == "PLT" { // renewable after its level term, on ART premiums with no mode factors
					from, seed = "liability_assumptions_term_plt.yaml", "\npost_level_term:\n  art_modal_factors: ~\n"
				}
				e.writeTable(file, "format_version: 2\nextends: "+from+"\n"+seed)
				proj := e.readFile("e2e_projection.yaml")
				e.writeTable("e2e_projection.yaml", regexp.MustCompile(`(\{name: `+c.line+`,.*assumptions: )`+regexp.QuoteMeta(base)).ReplaceAllString(proj, "${1}"+file))
				base = file
			}
			before := e.act427Numbers(c.line, base, file)
			e.open("/product/" + c.line + "/" + c.page + "/table:" + c.key + "?new=1")
			e.wait(`!!document.querySelector("[data-table-page-of] table.tsheet")`)
			e.typeIn(`[data-table-page-of] input[data-row='0'][data-col='0']`, c.value)
			if msg := e.isSave(); msg != "" {
				t.Fatalf("Save: %s", msg)
			}
			got := e.readFile(file)
			own := regexp.MustCompile(`\{from_table: "?tables/[^}]+\}`)
			if n := len(own.FindAllString(got, -1)); n != 1 {
				t.Fatalf("%d tables in the file:\n%s", n, got)
			}
			table := e.act427Numbers(c.line, base, file)
			if err := os.WriteFile(filepath.Join(e.td, "act427_typed.yaml"), []byte(own.ReplaceAllString(got, c.value)), 0o644); err != nil {
				t.Fatal(err)
			}
			if !act258Same(t, "from its table against typed", table, e.act427Numbers(c.line, base, "act427_typed.yaml")) {
				t.Error("the part runs differently from a table")
			}
			// (No policy of the fixtures pays an ART premium in a mode with a
			// factor: the mode factors are held to the same run alone.)
			if c.name != "mode factors" && act258Same(nil, "", before, table) {
				t.Errorf("%s moves no number here: the comparison proves nothing", c.name)
			}
			e.noErrors(c.name)
		})
	}
}
