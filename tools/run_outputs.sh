#!/bin/sh
# Runs the CLI on every shipped test line and every check/*.py script, and writes every output
# under OUT, so two trees can be compared with tools/compare_outputs.sh:
#
#   tools/run_outputs.sh /tmp/baseline       # before a change
#   tools/run_outputs.sh /tmp/after          # after it
#   tools/compare_outputs.sh /tmp/baseline /tmp/after
#
# Run from the repository root. Inputs are the frozen fixtures in testdata/. It exits non-zero,
# after writing everything, when a check script fails.
#
# The product overviews' worked examples are not run here: go test ./internal/docscheck runs each
# one (its inputs in testdata/docs/<product>/) and compares the figures the document tags.
#
# On arm64 (Apple silicon) Go fuses a*b + c into one rounding (FMA) where the compiler chooses,
# and which product it fuses can change when unrelated code moves, so a pure refactor can move
# the last digit of a result. amd64 has no implicit FMA, so to check that a refactor moves no
# number, compare amd64 runs (under Rosetta on a Mac):
#
#   GOARCH=amd64 tools/run_outputs.sh /tmp/baseline_amd64
set -eu

OUT=${1:?usage: tools/run_outputs.sh OUT_DIR}
ROOT=$(pwd)
# Inputs and the generated run config live at a fixed path, whatever the checkout: outputs record
# their paths and SHA-256s.
CFG=${TMPDIR:-/tmp}/actuarigo_run_outputs
TD="$CFG/testdata"
rm -rf "$OUT" "$CFG"
mkdir -p "$OUT" "$CFG"
cp -R "$ROOT/testdata" "$ROOT/tables" "$CFG/"
BIN="$CFG/actuarigo"
go build -o "$BIN" ./cmd/actuarigo

# line NAME PRODUCT INFORCE LAYOUT ASSUMPTIONS [RESERVES [REINSURANCE]]: one line_of_business
# entry; a blank RESERVES uses the run's.
line() {
	printf '  - name: %s\n    product: %s\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n' \
		"$1" "$2" "$TD/$3" "$TD/inforce/$4" "$TD/$5"
	if [ $# -ge 6 ] && [ -n "$6" ]; then printf '    reserves: %s\n' "$6"; fi
	if [ $# -ge 7 ]; then printf '    reinsurance: %s\n' "$TD/$7"; fi
}
header() {
	printf 'valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n'
}

printf 'method: account_value\n' >"$CFG/reserves_av.yaml"

{
	header
	line preneed preneed modelpoints.csv actuarigo_standard.yaml liability_assumptions.yaml
	line whole_life whole_life modelpoints_wl.csv actuarigo_standard.yaml liability_assumptions_wl.yaml
	line term term modelpoints_term.csv actuarigo_standard.yaml liability_assumptions_term.yaml
	line spia spia modelpoints_spia.csv actuarigo_spia.yaml liability_assumptions_spia.yaml
} >"$CFG/traditional.yaml"

{
	header
	line fda_pv fda modelpoints_fda.csv actuarigo_fda.yaml liability_assumptions_fda.yaml "$TD/reserves/reserves.yaml"
	line fda_av fda modelpoints_fda.csv actuarigo_fda.yaml liability_assumptions_fda.yaml "$CFG/reserves_av.yaml"
	line fda_flex fda modelpoints_fda_flex.csv actuarigo_fda.yaml liability_assumptions_fda_flex.yaml
} >"$CFG/fda.yaml"

{
	header
	line fda_3 fda modelpoints_fda.csv actuarigo_fda.yaml fda_three_scenarios.yaml
} >"$CFG/fda_three.yaml"

{
	header
	line ul ul modelpoints_ul.csv actuarigo_ul.yaml liability_assumptions_ul.yaml "$CFG/reserves_av.yaml"
} >"$CFG/ul.yaml"

# Universal life with secondary guarantees: monthly and annual tests.
{
	header
	line ulsg ul modelpoints_ulsg.csv actuarigo_ulsg.yaml liability_assumptions_ulsg.yaml "$CFG/reserves_av.yaml"
	line ulsg_annual ul modelpoints_ulsg.csv actuarigo_ulsg.yaml ulsg_annual.yaml "$CFG/reserves_av.yaml"
} >"$CFG/ulsg.yaml"

# Universal life with secondary guarantees, the conventions: loans in the tests, the deficit while
# guaranteed, and the shadow account conventions (a fourth tier). Their own run, so ulsg's outputs
# are unchanged.
{
	header
	line ulsg_loans ul modelpoints_ulsg_loans.csv actuarigo_ulsg_ext.yaml liability_assumptions_ulsg_loans.yaml "$CFG/reserves_av.yaml"
	line ulsg_deficit ul modelpoints_ulsg_deficit.csv actuarigo_ulsg_ext.yaml ulsg_deficit.yaml "$CFG/reserves_av.yaml"
	line ulsg_deficit_all ul modelpoints_ulsg.csv actuarigo_ulsg.yaml ulsg_deficit.yaml "$CFG/reserves_av.yaml"
	line ulsg_shadow ul modelpoints_ulsg_shadow.csv actuarigo_ulsg.yaml ulsg_shadow.yaml "$CFG/reserves_av.yaml"
} >"$CFG/ulsg_conventions.yaml"

{
	header
	line wl_par whole_life modelpoints_wl_par.csv actuarigo_par.yaml liability_assumptions_wl_par.yaml
} >"$CFG/par.yaml"

# Interest-sensitive whole life: paid-up additions, excess credited to the fund, and the surrender
# charge per 1,000.
{
	header
	line iswl iswl modelpoints_iswl.csv actuarigo_iswl.yaml liability_assumptions_iswl.yaml "$CFG/reserves_av.yaml"
	line iswl_credited iswl modelpoints_iswl.csv actuarigo_iswl.yaml iswl_credited_to_fund.yaml "$CFG/reserves_av.yaml"
	line iswl_per_1000 iswl modelpoints_iswl.csv actuarigo_iswl.yaml iswl_per_1000.yaml "$CFG/reserves_av.yaml"
} >"$CFG/iswl.yaml"

{
	header
	line iswl_mva iswl modelpoints_iswl_mva.csv actuarigo_iswl_mva.yaml iswl_mva.yaml "$CFG/reserves_av.yaml"
	line iswl_mva_credited iswl modelpoints_iswl_mva.csv actuarigo_iswl_mva.yaml iswl_mva_credited.yaml "$CFG/reserves_av.yaml"
} >"$CFG/iswl_mva.yaml"

{
	header
	line fia fia modelpoints_fia.csv actuarigo_fia.yaml liability_assumptions_fia.yaml "$CFG/reserves_av.yaml"
	line fia_flex fia modelpoints_fia_flex.csv actuarigo_fia.yaml fia_flex.yaml "$CFG/reserves_av.yaml"
} >"$CFG/fia.yaml"

# Indexed universal life: deductions pro rata (6-strategy cells, a shadow account guarantee) and
# from the fixed strategies first.
{
	header
	line iul iul modelpoints_iul.csv actuarigo_iul.yaml liability_assumptions_iul.yaml "$CFG/reserves_av.yaml"
	line iul_fixed_first iul modelpoints_iul.csv actuarigo_iul.yaml iul_fixed_first.yaml "$CFG/reserves_av.yaml"
} >"$CFG/iul.yaml"

# GLWB riders on an FIA and an FDA, the FDA line also 50% coinsured.
{
	header
	line fia_glwb fia modelpoints_fia_glwb.csv actuarigo_fia_glwb.yaml fia_glwb.yaml "$CFG/reserves_av.yaml"
	line fda_glwb fda modelpoints_fda_glwb.csv actuarigo_fda_glwb.yaml fda_glwb.yaml "$TD/reserves/reserves.yaml"
	line fda_glwb_re fda modelpoints_fda_glwb.csv actuarigo_fda_glwb.yaml fda_glwb.yaml "$TD/reserves/reserves.yaml" reinsurance_fda_glwb.yaml
} >"$CFG/glwb.yaml"

# A GLWB with the benefit-base features of income FIAs (base bonus, credited interest roll-up,
# income increase, income start conditions, annual fee), on its own so the line above is unchanged.
{
	header
	line fia_glwb_income fia modelpoints_fia_glwb_income.csv actuarigo_fia_glwb.yaml fia_glwb_income.yaml "$CFG/reserves_av.yaml"
} >"$CFG/glwb_income.yaml"

# The reinsured test lines, with the unreinsured preneed line beside them: coinsurance and YRT
# on preneed, modco on the three-scenario FDA.
{
	header
	line preneed preneed modelpoints.csv actuarigo_standard.yaml liability_assumptions.yaml
	line preneed_re preneed modelpoints.csv actuarigo_standard.yaml liability_assumptions.yaml "" reinsurance_preneed.yaml
	line fda_re fda modelpoints_fda.csv actuarigo_fda.yaml fda_three_scenarios.yaml "$TD/reserves/reserves.yaml" reinsurance_fda.yaml
} >"$CFG/reinsurance.yaml"

# The traditional lines and the FDA line on the asset trading curves (the same scenario file as the
# trading portfolios, so scenario n is one rate path on both sides), for the asset trading runs.
{
	header
	line preneed preneed modelpoints.csv actuarigo_standard.yaml liability_assumptions.yaml
	line whole_life whole_life modelpoints_wl.csv actuarigo_standard.yaml liability_assumptions_wl.yaml
	line term term modelpoints_term.csv actuarigo_standard.yaml liability_assumptions_term.yaml
	line spia spia modelpoints_spia.csv actuarigo_spia.yaml liability_assumptions_spia.yaml
	line fda_3 fda modelpoints_fda.csv actuarigo_fda.yaml fda_trading_scenarios.yaml
} >"$CFG/trading.yaml"

# Endowments: level, limited and single pay, to an age, and money-back (cash value reserves on
# the reduced line, the run's PV reserves otherwise), then participating. The run's nonforfeiture
# basis does not apply to them.
{
	header
	line endowment endowment modelpoints_endowment.csv actuarigo_standard.yaml liability_assumptions_endowment.yaml
	line endowment_reduced endowment modelpoints_endowment.csv actuarigo_standard.yaml endowment_reduced.yaml "$TD/reserves/cash_value.yaml"
	line endowment_pure endowment modelpoints_endowment.csv actuarigo_standard.yaml endowment_pure.yaml
} >"$CFG/endowment.yaml"

{
	header
	line endowment_par endowment modelpoints_endowment_par.csv actuarigo_par.yaml endowment_par.yaml
} >"$CFG/endowment_par.yaml"

# Riders: an accidental death benefit and waiver of premium on preneed, spouse (secondary life) and
# insured term riders and an ADB on term (coinsured and YRT), accelerated CI on whole life (residual
# group with premiums waived or continuing, or none), an ADB on UL.
{
	header
	line riders_preneed preneed modelpoints_riders_preneed.csv actuarigo_riders.yaml riders_preneed.yaml
	line riders_term term modelpoints_riders_term.csv actuarigo_riders.yaml riders_term.yaml "" reinsurance_riders_term.yaml
	line riders_wl whole_life modelpoints_riders_wl.csv actuarigo_riders.yaml riders_wl.yaml
	line riders_ul ul modelpoints_riders_ul.csv actuarigo_ul_riders.yaml riders_ul.yaml "$CFG/reserves_av.yaml"
} >"$CFG/riders.yaml"
# Reversionary bonuses (with-profits): a UK-style compound endowment, an Indian-style money-back
# on a simple bonus and a super-compound whole life, each reinsured, and the whole life with its
# bonus paid in cash (one cell).
{
	header
	line endowment_uk endowment modelpoints_bonus_endowment.csv actuarigo_par.yaml bonus_endowment_uk.yaml "" reinsurance_bonus.yaml
	line money_back endowment modelpoints_bonus_money_back.csv actuarigo_par.yaml bonus_money_back.yaml "" reinsurance_bonus.yaml
	line wl_bonus whole_life modelpoints_bonus_wl.csv actuarigo_par.yaml bonus_wl.yaml "" reinsurance_bonus.yaml
	line wl_bonus_cash whole_life modelpoints_bonus_wl_cash.csv actuarigo_par.yaml bonus_wl_cash.yaml
} >"$CFG/bonus.yaml"

# Modified premiums: final-expense-style modified whole life (level years 1-5, x1.6 from year 6,
# on a cash value table, as the SNFL basis takes no modified premiums), a record schedule with a
# premium holiday, and a UL cell with a scheduled planned premium.
{
	header
	line wl_modprem whole_life modelpoints_wl_modprem.csv actuarigo_modprem.yaml wl_modprem.yaml
	line ul_sched ul modelpoints_ul_sched.csv actuarigo_ul_modprem.yaml liability_assumptions_ul.yaml "$CFG/reserves_av.yaml"
} >"$CFG/modprem.yaml"

# Policy loans: whole life (cash values from the run's nonforfeiture basis; the run's pv_cash_flows
# reserve, which values the loans, and the cash value reserve, which does not; a variable loan rate;
# reinsured) and universal life (account value reserves; a variable rate on the account value
# basis; reinsured). Each in-force file has opening balances and an overloan case.
{
	header
	line wl_loans whole_life modelpoints_wl_loans.csv actuarigo_loans.yaml wl_loans.yaml
	line wl_loans_cv whole_life modelpoints_wl_loans.csv actuarigo_loans.yaml wl_loans.yaml "$TD/reserves/cash_value.yaml"
	line wl_loans_var whole_life modelpoints_wl_loans.csv actuarigo_loans.yaml wl_loans_variable.yaml "$TD/reserves/cash_value.yaml"
	line wl_loans_re whole_life modelpoints_wl_loans.csv actuarigo_loans.yaml wl_loans.yaml "$TD/reserves/cash_value.yaml" reinsurance_loans.yaml
	line ul_loans ul modelpoints_ul_loans.csv actuarigo_ul_loans.yaml ul_loans.yaml "$CFG/reserves_av.yaml"
	line ul_loans_var ul modelpoints_ul_loans.csv actuarigo_ul_loans.yaml ul_loans_variable.yaml "$CFG/reserves_av.yaml"
	line ul_loans_re ul modelpoints_ul_loans.csv actuarigo_ul_loans.yaml ul_loans.yaml "$CFG/reserves_av.yaml" reinsurance_loans.yaml
} >"$CFG/loans.yaml"

# The IUL review keys (SPEC_4): an IUL with index credit multipliers, an account value bonus and
# participating loans charged by policy year; a UL with a bonus; UL loans with both rates by policy
# year; UL participating loans. Their own run, so the other lines' outputs are unchanged.
{
	header
	line iul_review iul modelpoints_iul.csv actuarigo_iul.yaml iul_review.yaml "$CFG/reserves_av.yaml"
	line ul_bonus ul modelpoints_ul.csv actuarigo_ul.yaml ul_bonus.yaml "$CFG/reserves_av.yaml"
	line ul_loans_by_year ul modelpoints_ul_loans.csv actuarigo_ul_loans.yaml ul_loans_by_year.yaml "$CFG/reserves_av.yaml"
	line ul_loans_part ul modelpoints_ul_loans.csv actuarigo_ul_loans.yaml ul_loans_participating.yaml "$CFG/reserves_av.yaml"
} >"$CFG/iul_review.yaml"

# Commission chargebacks (made-up rates): an FDA line (one record with its own commission_paid, one
# issued at the valuation date) on PV and account value reserves, UL (base all) and term (by plan,
# lapses only, coinsured and YRT).
{
	header
	line fda_cb fda modelpoints_fda_chargebacks.csv actuarigo_fda_chargebacks.yaml chargebacks_fda.yaml "$TD/reserves/reserves.yaml"
	line fda_cb_av fda modelpoints_fda_chargebacks.csv actuarigo_fda_chargebacks.yaml chargebacks_fda.yaml "$CFG/reserves_av.yaml"
	line ul_cb ul modelpoints_ul.csv actuarigo_ul.yaml chargebacks_ul.yaml "$CFG/reserves_av.yaml"
	line term_cb term modelpoints_term.csv actuarigo_standard.yaml chargebacks_term.yaml "" reinsurance_riders_term.yaml
} >"$CFG/chargebacks.yaml"

# In-force attributes (layout attributes:): the term records with attribute columns, assumptions
# that vary by them (the mortality table by code, the lapse scalar by channel) and that read values
# from them (the mortality scalar, the bank channel's lapse scalar). Their own run, so the term
# line's outputs are unchanged.
{
	header
	line attributes term inforce_attributes.csv ../inforce_attributes_layout.yaml liability_assumptions_attributes.yaml
	line attribute_values term inforce_attributes.csv ../inforce_attributes_layout.yaml liability_assumptions_attributes_values.yaml
} >"$CFG/attributes.yaml"

# Post-level term (SPEC_3b): the fixture's ART fee and modal factors, study jump ratio, shock
# lapse table as the year's total and cohort deterioration, YRT above a retention, and a line that
# shock-lapses at every ART anniversary. Its own run, so the term line's outputs are unchanged.
{
	header
	line term_plt term modelpoints_term_plt.csv actuarigo_term_plt.yaml liability_assumptions_term_plt.yaml "" reinsurance_term_plt.yaml
	line term_plt_every_jump term modelpoints_term_plt_every_jump.csv actuarigo_term_plt.yaml liability_assumptions_term_plt_every_jump.yaml
} >"$CFG/plt.yaml"

# Guaranteed maximum COI and charges (SPEC_36): a UL line and an IUL line whose maximums cap some
# charges, at some durations. Their own run, so the ul and iul lines' outputs are unchanged.
{
	header
	line ul_guaranteed ul modelpoints_ul.csv actuarigo_ul.yaml liability_assumptions_ul_guaranteed.yaml "$CFG/reserves_av.yaml"
	line iul_guaranteed iul modelpoints_iul.csv actuarigo_iul.yaml iul_guaranteed.yaml "$CFG/reserves_av.yaml"
} >"$CFG/guaranteed.yaml"

# Premiums from a rate table (SPEC_44b): the term records on a rate book per 1,000 of face keyed by
# sex and smoker (the T20 plan on a table stepping at policy year 11), a policy fee and modal
# factors, some records with no modal_premium. Its own run, so the term line's outputs are unchanged.
{
	header
	line term_rates term modelpoints_term_rates.csv actuarigo_standard.yaml liability_assumptions_term_rates.yaml
} >"$CFG/rates.yaml"

run() {
	name=$1
	shift
	"$BIN" -reserves "$TD/reserves/reserves.yaml" -nonforfeiture "$TD/nonforfeiture/preneed_us_snfl.yaml" \
		-workers 1 -out "$OUT/$name" "$@" >"$OUT/$name.stdout" 2>&1 || {
		echo "run $name failed:" >&2
		cat "$OUT/$name.stdout" >&2
		exit 1
	}
	# The log names the output folder and the run time; neither is a result.
	sed -e "s|$OUT|OUT|g" -e 's/ in [0-9.]*[mµn]*s$/ in (time)/' "$OUT/$name.stdout" >"$OUT/$name.tmp"
	mv "$OUT/$name.tmp" "$OUT/$name.stdout"
}

run traditional -projection "$CFG/traditional.yaml" -financials "$TD/financials.yaml" -detail all
run traditional_seriatim -projection "$CFG/traditional.yaml" -financials "$TD/financials.yaml" -seriatim
run traditional_assets -projection "$CFG/traditional.yaml" -financials "$TD/financials_assets.yaml" -lines preneed,whole_life
run fda -projection "$CFG/fda.yaml" -financials "$TD/financials.yaml" -detail all
run fda_three -projection "$CFG/fda_three.yaml" -financials "$TD/financials.yaml" -scenarios all -detail SP7_M60_A
run ul -projection "$CFG/ul.yaml" -financials "$TD/financials.yaml" -detail all
run ulsg -projection "$CFG/ulsg.yaml" -financials "$TD/financials.yaml" -detail all
run ulsg_scenarios -projection "$CFG/ulsg.yaml" -financials "$TD/financials.yaml" -scenarios all -detail SG_RS
run ulsg_sensitivity -projection "$CFG/ulsg.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_ulsg.yaml"
run ulsg_conventions -projection "$CFG/ulsg_conventions.yaml" -financials "$TD/financials.yaml" -detail all
run fia -projection "$CFG/fia.yaml" -financials "$TD/financials.yaml" -detail all
run fia_scenarios -projection "$CFG/fia.yaml" -financials "$TD/financials.yaml" -scenarios all -detail NINE_M65
run fia_sensitivity -projection "$CFG/fia.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_fia.yaml"
run iul -projection "$CFG/iul.yaml" -financials "$TD/financials.yaml" -detail all
run iul_scenarios -projection "$CFG/iul.yaml" -financials "$TD/financials.yaml" -scenarios 1-3 -detail SIX_M50_A
run iul_sensitivity -projection "$CFG/iul.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_iul.yaml"
run glwb -projection "$CFG/glwb.yaml" -financials "$TD/financials.yaml" -detail all
run glwb_scenarios -projection "$CFG/glwb.yaml" -financials "$TD/financials.yaml" -lines fia_glwb -scenarios all -detail EXHAUST_M75
run glwb_income -projection "$CFG/glwb_income.yaml" -financials "$TD/financials.yaml" -detail all
run glwb_sensitivity -projection "$CFG/glwb.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_glwb.yaml"
# The preneed line with its ledger, reserves anchored to it (the later -reserves wins).
run ledger -projection "$TD/projection_ledger.yaml" -financials "$TD/financials.yaml" -reserves "$TD/reserves/pv_anchored.yaml"
run reinsurance -projection "$CFG/reinsurance.yaml" -financials "$TD/financials.yaml" -scenarios all -detail all
# Asset trading: invest-new-money and target mix, each in three scenarios.
run trading_fixed -projection "$CFG/trading.yaml" -financials "$TD/financials_assets_trading.yaml" -scenarios 1-3
run trading_mix -projection "$CFG/trading.yaml" -financials "$TD/financials_assets_mix.yaml" -scenarios 1-3
# Invest new money with two external assets beside the bonds (one with a cash flow path per scenario).
run trading_external -projection "$CFG/trading.yaml" -financials "$TD/financials_assets_external.yaml" -scenarios 1-3
run par -projection "$CFG/par.yaml" -financials "$TD/financials.yaml" -detail all
run endowment -projection "$CFG/endowment.yaml" -financials "$TD/financials.yaml" -detail all
run endowment_sensitivity -projection "$CFG/endowment.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_endowment.yaml"
run endowment_par -projection "$CFG/endowment_par.yaml" -financials "$TD/financials.yaml" -detail all
run endowment_par_sensitivity -projection "$CFG/endowment_par.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_endowment_par.yaml"
run bonus -projection "$CFG/bonus.yaml" -financials "$TD/financials.yaml" -detail all
run bonus_sensitivity -projection "$CFG/bonus.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_bonus.yaml"
run iswl -projection "$CFG/iswl.yaml" -financials "$TD/financials.yaml" -detail all
run iswl_scenarios -projection "$CFG/iswl.yaml" -financials "$TD/financials.yaml" -scenarios all -detail ISWL_LEVEL_M40_NEW
run iswl_sensitivity -projection "$CFG/iswl.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_iswl.yaml"
run iswl_mva -projection "$CFG/iswl_mva.yaml" -financials "$TD/financials.yaml" -scenarios 1-3 -detail all
run riders -projection "$CFG/riders.yaml" -financials "$TD/financials.yaml" -detail all
run riders_scenarios -projection "$CFG/riders.yaml" -financials "$TD/financials.yaml" -scenarios all -detail RU_B_F40
run riders_sensitivity -projection "$CFG/riders.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_riders.yaml"
run modprem -projection "$CFG/modprem.yaml" -financials "$TD/financials.yaml" -detail all
run modprem_sensitivity -projection "$CFG/modprem.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_modprem.yaml"
# New business: the preneed, reinsured term and three-scenario FDA lines with their sales plans
# (<line>_nb), with statements, every scenario and sales down 20%.
run newbusiness -projection "$TD/projection_nb.yaml" -financials "$TD/financials.yaml" -scenarios all -sensitivities "$TD/sensitivities_nb.yaml" -detail 3_202703
# The same plans as linked new-sales lines (new_sales_of): the same outputs as the old form above.
run newbusiness_linked -projection "$TD/projection_nb_linked.yaml" -financials "$TD/financials.yaml" -scenarios all -sensitivities "$TD/sensitivities_nb.yaml" -detail 3_202703
# Policy loans under both statement treatments (liability_offset, the default, and asset).
run loans -projection "$CFG/loans.yaml" -financials "$TD/financials.yaml" -detail all
run loans_asset -projection "$CFG/loans.yaml" -financials "$TD/financials_loans_asset.yaml"
run loans_scenarios -projection "$CFG/loans.yaml" -financials "$TD/financials.yaml" -lines wl_loans_var -scenarios all -detail WL20_M35_A
run loans_sensitivity -projection "$CFG/loans.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_loans.yaml"
# The IUL review keys, with statements and every record's monthly detail.
run iul_review -projection "$CFG/iul_review.yaml" -financials "$TD/financials.yaml" -detail all
# Commission chargebacks, with statements, every interest scenario on the lines that read one, and
# the sensitivities file of the term line (lapses up).
run chargebacks -projection "$CFG/chargebacks.yaml" -financials "$TD/financials.yaml" -detail all
run chargebacks_sensitivity -projection "$CFG/chargebacks.yaml" -financials "$TD/financials.yaml" -sensitivities "$TD/sensitivities_chargebacks.yaml"
run chargebacks_scenarios -projection "$CFG/chargebacks.yaml" -financials "$TD/financials.yaml" -lines fda_cb -scenarios all -detail SP7_F55_B
# Post-level term, with reserves, statements and every record's monthly detail.
run plt -projection "$CFG/plt.yaml" -financials "$TD/financials.yaml" -detail all
# In-force attributes, with statements and every record's monthly detail.
run attributes -projection "$CFG/attributes.yaml" -financials "$TD/financials.yaml" -detail all
# Guaranteed maximum charges, with statements and every record's monthly detail.
run guaranteed -projection "$CFG/guaranteed.yaml" -financials "$TD/financials.yaml" -detail all
# Premiums from a rate table, with statements and every record's monthly detail.
run rates -projection "$CFG/rates.yaml" -financials "$TD/financials.yaml" -detail all
# US statutory (USL01_5a): the us_stat fixture lines (whole life coinsured, preneed, endowment,
# term, SPIA, FDA on method us_stat), with statements and every record's monthly detail. Its own
# run, so no other line's outputs change.
run us_stat -projection "$TD/us_stat/projection_us_stat.yaml" -financials "$TD/financials.yaml" -detail all
# VM-20 net premium reserve, Term (US1b): the vm20_npr fixture line (10-year level term with a
# guaranteed post-level scale, 20-year level term ceded YRT, a monthly payer), with statements and
# every record's monthly detail; checked by check/independent_vm20_npr.py. Its own run, so no other
# line's outputs change.
run us_vm20_term -projection "$TD/us_stat/fixture_vm20_term.yaml" -financials "$TD/financials.yaml" -detail all
# VM-20 net premium reserve, ULSG and All Other (US1c): the ULSG fixture line (a specified premium
# guarantee fully funded, funded at the minimum, past its end, and funded well ahead of the minimum
# with a small account value, where the reserve with the guarantee binds; checked by
# check/independent_vm20_npr.py) and the All Other lines (whole life and endowment on the CRVM basic
# reserve), with statements and every record's monthly detail. Their own runs, so no other line's
# outputs change.
run us_vm20_ulsg -projection "$TD/us_stat/fixture_vm20_ulsg.yaml" -financials "$TD/financials.yaml" -detail all
run us_vm20_wl -projection "$TD/us_stat/fixture_vm20_wl.yaml" -financials "$TD/financials.yaml" -detail all

# The check scripts read their inputs from the model folder they are given (check/README.md): the
# frozen fixtures copied above, so a clean checkout, with no config/ or examples/, runs them. Each
# one runs the engine binary built above (ACTUARIGO_BIN) on its own inputs, into its own temporary
# folders.
mkdir -p "$OUT/check"
# Each check script gates (exits non-zero above its tolerance, printing FAIL); a failure is
# reported, the other scripts still run, and the summary below lists every failure. A line marked
# "FAIL (known: <finding>)" is a known engine defect awaiting its fix (check/README.md).
# check/independent_crvm.py (US statutory net premium reserves, USL01_2a), independent_carvm.py
# (CARVM, USL01_3d; gate 1 Appendix A D1 and D2) and independent_payout_reserve.py (the payout
# reserve, USL01_2c; gate 1 Appendix A's P examples) recompute the model's us_stat lines, the
# fixture lines testdata/us_stat/projection_us_stat.yaml (USL01_5a), and fail when none of their
# records is recomputed; independent_financials.py and independent_reinsurance.py check the
# statements and the coinsured whole life line on them, each on its own output line.
# check/independent_scheduled_assets.py (AM2d) runs the scheduled asset model
# testdata/assets_scheduled/projection.yaml (sinking funds, calls, mortgage loans; AM4d: prepayment
# and penalties, extension, structured windows) on its own.
passed=0
failed=""
for f in check/*.py; do
	if ACTUARIGO_SHIPPED_FIXTURES=1 ACTUARIGO_BIN="$BIN" python3 "$f" "$ROOT" "$TD" >"$OUT/check/$(basename "$f" .py).txt" 2>&1; then
		passed=$((passed + 1))
	else
		echo "check $f exited non-zero (see $OUT/check/$(basename "$f" .py).txt)" >&2
		failed="$failed $(basename "$f")"
	fi
done

rm -rf "$CFG"
echo "outputs written to $OUT"
if [ -n "$failed" ]; then
	echo "check scripts: $passed passed; FAILED:$failed" >&2
	exit 1
fi
echo "check scripts: $passed passed"
