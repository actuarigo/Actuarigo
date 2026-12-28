package gui

// The names and help of the liability documents' keys: a reinsurance
// treaty file's, and the items of the liability assumptions' lists.

import (
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// treatyForms are the treaty forms in words; onForms shows a treaty key
// only for the forms that take it (the loader refuses it on the others).
var (
	treatyForms = labeled(string(reinsurance.Coinsurance), "Coinsurance", string(reinsurance.Modco), "Modco or funds withheld", string(reinsurance.YRT), "YRT")
	onCeding    = &dependsOn{Key: "form", Values: names(reinsurance.Coinsurance, reinsurance.Modco)}
	onModco     = &dependsOn{Key: "form", Values: names(reinsurance.Modco)}
	onYRT       = &dependsOn{Key: "form", Values: names(reinsurance.YRT)}
)

// recaptureHelp is both recapture keys' help (one choice on the page).
const recaptureHelp = "When the company takes the business back. Under coinsurance the reinsurer hands back assets equal to the ceded reserve."

// The help of the paired keys (one value with a unit switch on the page).
const (
	commissionHelp    = "What the reinsurer pays you for the block on the date the treaty takes effect."
	commissionExample = "A ceded reserve of 50,000,000 at 2.5% means the reinsurer pays you 1,250,000 on that date."
	feeHelp           = "What the company pays to take the business back: an amount per policy in force, or a share of the ceded reserve, at the recapture."
	feeExample        = "2% of a ceded reserve of 10,000,000 is 200,000: under coinsurance it comes off the assets the reinsurer hands back."
)

var treatyMeta = map[string]meta{
	"deal":                           {Name: "Deal", Section: "Reinsurance", Help: "The deal's name, when this file is a deal: treaties several products name together, a label only."},
	"assets":                         {Name: "Deal assets", Section: "Reinsurance", Help: "The assets the deal holds on its own, when this file is a deal: a trust account, or the funds the cedant withholds (modco only). Structure reads it; a deal with assets is its own block."},
	"assets.kind":                    {Name: "Kind", Kind: kindChoice, Options: []string{reinsurance.AssetsTrust, reinsurance.AssetsFundsWithheld}, Choices: labeled(reinsurance.AssetsTrust, "Trust account", reinsurance.AssetsFundsWithheld, "Funds withheld"), Help: "Trust: the reinsurer's assets held for the cedant. Funds withheld: the cedant keeps the assets (every treaty modco).", Example: "Trust."},
	"assets.portfolio":               {Name: "Asset portfolio", Help: "The name of the asset portfolio that holds the deal's assets (one of the model's asset_portfolios).", Example: "tr07"},
	"intercompany.assumed_by":        {Name: "Intercompany: assumed by", Kind: kindTextList, Section: "Reinsurance", Help: "When this deal is ceded to another entity of the model: the products in that entity that model the business it assumes, each in another entity than every product ceding under the deal. Consolidation removes them and keeps the ceding products' gross business; the two sides are compared month by month, never adjusted.", Example: "deal7_assumed_wl"},
	"treaties":                       {Name: "Treaties", Section: "Reinsurance", Help: "The product's treaties, applied to every policy they cover in this order."},
	"treaties[].name":                {Name: "Name", Prefill: true, Help: "The treaty's name in the outputs and in the in-force treaty field: letters, digits, _ and -.", Example: "quota_share_1"},
	"treaties[].reinsurer":           {Name: "Reinsurer", Help: "The reinsurer's name, a label no calculation reads.", Example: "Reinsurer A"},
	"treaties[].form":                {Name: "Basis", Kind: kindChoice, Options: names(reinsurance.Coinsurance, reinsurance.Modco, reinsurance.YRT), Choices: treatyForms, Prefill: true, Help: "How the treaty cedes: coinsurance shares every cash flow and the reserve, modco or funds withheld shares them while you keep the reserve, YRT cedes the death claims only.", Example: "Under 80% coinsurance the reinsurer takes 80 of every 100 of premium, claims and surrenders and holds 80 of every 100 of reserve."},
	"treaties[].quota_share":         {Name: "Share ceded", Unit: "share ceded", Help: "The part of every policy (or of the band) the reinsurer takes.", Example: "80%: the reinsurer takes 80 of every 100 of premium, claims and surrenders it shares; you keep 20."},
	"treaties[].excess_of_retention": {Name: "Band from (retention)", Unit: "per life", Help: "You keep the amount below this on each life; the treaty works above it.", Example: "1,000,000: on a policy of 1,500,000 the treaty works on the 500,000 above it."},
	"treaties[].layer_limit":         {Name: "Band up to (layer limit)", Unit: "per life", Help: "The treaty cedes nothing above this amount: the top of its band.", Example: "10,000,000: on a policy of 15,000,000 the 5,000,000 above it is left to the next band."},
	"treaties[].allowance_pct_of_premium_by_policy_year":        {Name: "Allowance by policy year", VecStart: 1, Unit: "share of ceded premium", DependsOn: onCeding, Help: "What the reinsurer pays back as a share of the premium ceded, each policy year; the last year repeats.", Example: "1.00 in year 1 hands back all of the first-year premium ceded, to cover your acquisition costs."},
	"treaties[].recapture_after_policy_year":                    {Name: "Recapture after policy year", Help: recaptureHelp, Example: "10: the treaty ends for each policy after its tenth policy year."},
	"treaties[].recapture_date":                                 {Name: "Recapture on a date", Kind: kindDate, Help: recaptureHelp, Example: "2036-12-31: every policy's share ends from the month containing that date."},
	"treaties[].recapture_fee":                                  {Name: "Recapture fee", Unit: "per policy", Help: feeHelp, Example: feeExample},
	"treaties[].recapture_fee_pct_of_ceded_reserve":             {Name: "Recapture fee (% of ceded reserve)", Unit: "share of ceded reserve", Help: feeHelp, Example: feeExample},
	"treaties[].effective":                                      {Name: "Takes effect", Help: "When the treaty starts: always (each policy from issue), on the valuation date, or on a date, when an in-force block is ceded.", Example: "valuation_date: on the valuation date you pay the reinsurer the ceded reserve and receive the ceding commission."},
	"treaties[].initial_ceding_commission":                      {Name: "Ceding commission", Unit: "per policy", DependsOn: onCeding, Help: commissionHelp, Example: commissionExample},
	"treaties[].initial_ceding_commission_pct_of_ceded_reserve": {Name: "Ceding commission (% of ceded reserve)", Unit: "share of ceded reserve", DependsOn: onCeding, Help: commissionHelp, Example: commissionExample},
	"treaties[].applies_to_treaty_field":                        {Name: "Only records tagged with it", Help: "The treaty covers only the records whose in-force treaty field names it.", Example: "A record whose treaty field is \"pool_a; pool_b\" is covered by those two treaties only."},
	"treaties[].applies_to":                                     {Name: "Covers", Kind: kindChoice, Options: names(reinsurance.ScopeAll, reinsurance.ScopeInforceOnly, reinsurance.ScopeNewBusinessOnly), Choices: labeled(string(reinsurance.ScopeAll), "All", string(reinsurance.ScopeInforceOnly), "In-force only", string(reinsurance.ScopeNewBusinessOnly), "New business only"), Help: "Which policies the treaty covers: all of them, the in-force only, or the new business only. With a start date, each policy's issue date is compared with it: issued before it is in force, issued on it or later is new business. Otherwise they are judged on the valuation date.", Example: "In-force only, taking effect 2026-03-15: a block deal on the policies issued up to March 14, none issued from March 15 on."},
	"treaties[].modco_rate":                                     {Name: "Interest credited", Kind: kindRateSource, DependsOn: onModco, Help: "The rate earned on the reserve you hold for the reinsurer (the funds withheld).", Example: "On 1,000,000 withheld at 4.25%, the reinsurer is credited about 42,500 a year."},
	"treaties[].retention_basis":                                {Name: "Retention follows the amount at risk", Kind: kindChoice, Options: names(reinsurance.RetentionProportional, reinsurance.RetentionConstant), Choices: labeled(string(reinsurance.RetentionConstant), "Constant: the band on the amount at risk each month", string(reinsurance.RetentionProportional), "Held as a share of the face at the start"), DependsOn: onYRT, Help: "Whether the band's edges apply to the amount at risk each month, or the share of the face ceded is fixed at the start; blank: constant beside coinsurance or modco or where the death benefit varies, else held at the start.", Example: "Constant at 1,000,000: as the amount at risk falls from 1,500,000 to 1,200,000 the ceded amount falls from 500,000 to 200,000."},
	"treaties[].nar_basis":                                      {Name: "Net amount at risk", Kind: kindChoice, Options: names(reinsurance.NARBases...), Choices: labeled(string(reinsurance.NARDeathBenefit), "The death benefit", string(reinsurance.NARLessCashValue), "The death benefit less the cash value", string(reinsurance.NARLessAccountValue), "The death benefit less the account value", string(reinsurance.NARLessReserve), "The death benefit less the reserve"), DependsOn: onYRT, Help: "What YRT premiums are charged on, per policy at the start of each month, floored at 0.", Example: "A death benefit of 500,000 less a cash value of 120,000 is 380,000 at risk."},
	"treaties[].applies_to_retained":                            {Name: "Works on what the treaties above leave you", DependsOn: onYRT, Help: "Only what the coinsurance and modco treaties leave you, or the whole policy.", Example: "Beside 50% coinsurance, a YRT band from 500,000 works on the 50% you keep: on a policy of 2,000,000, on the 500,000 of your 1,000,000 above it."},
	"treaties[].rates":                                          {Name: "YRT rates", DependsOn: onYRT, Help: "The YRT premium rates per 1,000 of net amount at risk: a rate table times a scalar.", Example: "A rate of 1.20 per 1,000 on 380,000 at risk is 456 a year."},
	"treaties[].rates_not_guaranteed":                           {Name: "Rates are not guaranteed", DependsOn: onYRT, Help: "Yes when the reinsurer may change the YRT rates. The VM-20 modeled reserves are then taken before reinsurance, less the treaty's reserve credit (VM-20 8.C.18). No or blank: the rates are guaranteed, and the treaty is part of the VM-20 modeled reserves.", Example: "Rates the reinsurer may raise at any time are not guaranteed."},
	"treaties[].per_policy_annual":                              {Name: "Treaty fee per policy", Unit: "per year", DependsOn: onYRT, Help: "A fee the company pays the reinsurer each year for each policy ceded.", Example: "1.00 on 10,000 policies is 10,000 a year."},
	"treaties[].experience_refund":                              {Name: "Experience refund", Section: advanced, Legacy: true},
	"treaties[].counterparty_haircut":                           {Name: "Counterparty haircut", Section: advanced, Legacy: true},
	"treaties[].expense_charges":                                {Name: "Expense charges", Section: advanced, Legacy: true},
	"treaties[].new_business_only":                              {Name: "New business only (old key)", Section: advanced, Legacy: true, Help: "Replaced by Covers."},
}

// kindChoices are a list item's kinds as Add asks for them: the value, its
// plain name and one line on what it is, by triples.
func kindChoices(triples ...string) []productTypeInfo {
	out := make([]productTypeInfo, 0, len(triples)/3)
	for i := 0; i+2 < len(triples); i += 3 {
		out = append(out, productTypeInfo{ID: triples[i], Label: triples[i+1], Description: triples[i+2]})
	}
	return out
}

// riderKindChoices and sgKindChoices: the riders' and secondary
// guarantees' kinds in words.
var (
	riderKindChoices = kindChoices(
		string(assumptions.RiderAccidentalDeath), "Accidental death", "Pays the rider's face on an accidental death.",
		string(assumptions.RiderTerm), "Term", "Term cover on the insured or a second life.",
		string(assumptions.RiderClaimCost), "Claim cost", "A benefit costed per 1,000, for example waiver of premium.",
		string(assumptions.RiderAcceleratedCI), "Accelerated critical illness", "Pays part of the face early on a diagnosis.")
	sgKindChoices = kindChoices(
		string(assumptions.SGShadowAccount), "Shadow account", "A shadow account, credited and charged at its own rates, stays at or above 0.",
		string(assumptions.SGCumulativePremium), "Minimum premiums", "Premiums paid, less withdrawals, are at least the minimum premiums due, both optionally with interest.",
		string(assumptions.SGSpecifiedPremium), "Specified premium", "Premiums paid are at least a specified premium each year, with no interest.")
)

// onFormula shows a key for the methods built from a cap, participation
// and spread.
var onFormula = &dependsOn{Key: "method", Values: []string{"cap", "participation", "spread"}}

// liabilityItemMeta names the keys of the liability lists' items: FIA and
// IUL strategies, secondary guarantees, riders, a GLWB, survival benefits.
var liabilityItemMeta = map[string]meta{
	"strategies[].name":                             {Name: "Name", Prefill: true, Help: "The strategy's name, as the in-force strategies field names it."},
	"strategies[].method":                           {Name: "Method", Kind: kindChoice, Options: names(assumptions.FIACap, assumptions.FIAParticipation, assumptions.FIASpread, assumptions.FIATrigger, assumptions.FIAFixed, assumptions.FIASpecified, assumptions.FIAMonthlySum), Prefill: true, Help: "How the strategy credits. 'cap', 'participation', 'spread': the index return times participation, less the spread, between the floor and cap. 'trigger': the trigger rate when the return reaches the trigger level. 'fixed': a declared rate. 'specified': set credits. 'monthly sum': capped monthly moves added up."},
	"strategies[].term_months":                      {Name: "Crediting term", Unit: "months", Help: "The crediting term: 12 for annual point to point."},
	"strategies[].index":                            {Name: "Index", Kind: kindIndexRef, Help: "The index the strategy credits on, from the projection's index scenarios; a fixed growth rate a year (fixed_growth), its level (1 + growth)^(months/12) from the projection start in every scenario; or set returns by policy year. A total-return index takes a dividend yield (dividend_yield), taken off its levels as (1 − yield)^(months/12) from the term's start."},
	"strategies[].cap_by_policy_year":               {Name: "Cap by policy year", VecStart: 1, Help: "The most a term's index credit can be, by the policy year the term starts in."},
	"strategies[].participation":                    {Name: "Participation rate", Help: "The share of the index return credited, the same every year."},
	"strategies[].participation_by_policy_year":     {Name: "Participation by policy year", VecStart: 1, Help: "The share of the index return credited, by the policy year the term starts in."},
	"strategies[].spread":                           {Name: "Spread", Help: "Taken off the index return before it is credited, the same every year."},
	"strategies[].spread_by_policy_year":            {Name: "Spread by policy year", VecStart: 1, Help: "Taken off the index return before it is credited, by the policy year the term starts in."},
	"strategies[].spread_applies":                   {Name: "Spread applies", Kind: kindChoice, Options: []string{assumptions.SpreadBeforeParticipation, assumptions.SpreadAfterParticipation}, Help: "'before participation': the spread comes off the index return first. 'after participation': it comes off the participated return."},
	"strategies[].floor":                            {Name: "Index credit floor", Help: "The least a term's index credit can be: 0 for no loss."},
	"strategies[].trigger_rate_by_policy_year":      {Name: "Trigger rate by policy year", VecStart: 1, DependsOn: &dependsOn{Key: "method", Values: []string{"trigger"}}, Help: "The rate credited when the term's index return reaches the trigger level, by policy year; else the floor."},
	"strategies[].trigger_level":                    {Name: "Trigger level", DependsOn: &dependsOn{Key: "method", Values: []string{"trigger"}}, Help: "The index return a term must reach for the trigger rate: 0 credits it on any gain or no change."},
	"strategies[].declared_rate_by_policy_year":     {Name: "Declared rate", DependsOn: &dependsOn{Key: "method", Values: []string{"fixed"}}, Help: "The declared rate, by policy year, or a tenor of the interest rate scenarios, or an earned rate less a target spread: the earned rate a tenor of the scenarios, or the asset pool's earned rate (earned_rate: portfolio, net; {income: gross} for gross) in the month before each anniversary."},
	"strategies[].ceiling":                          {Name: "Declared rate ceiling", DependsOn: &dependsOn{Key: "method", Values: []string{"fixed"}}, Help: "The most the declared rate can be, whatever its source. Blank: 20%."},
	"strategies[].credit_by_policy_year":            {Name: "Credit by policy year", VecStart: 1, DependsOn: &dependsOn{Key: "method", Values: []string{"specified"}}, Help: "The credit at each term end, by policy year, whatever the index does."},
	"strategies[].option_budget_pct_by_policy_year": {Name: "Option budget by policy year", VecStart: 1, Help: "The cost of the index options as a share of the account value, for the option budget column."},
	"strategies[].monthly_cap_by_policy_year":       {Name: "Monthly cap by policy year", VecStart: 1, DependsOn: &dependsOn{Key: "method", Values: []string{"monthly_sum"}}, Help: "The most each month's index move counts for, by policy year; the term's capped moves are added up, floored at the floor."},
	"strategies[].credit_multiplier_by_policy_year": {Name: "Index credit multiplier", VecStart: 1, First: 1.0, DependsOn: &dependsOn{Key: "method", Values: []string{"cap", "participation", "spread", "trigger", "specified", "monthly_sum"}},
		Help: "Multiplies each index credit after the cap and floor, by the policy year the term starts in: 1.3 turns 10% into 13%. Usually funded by an asset charge, set under charges."},
	"strategies[].renewal.solve": {Name: "Solved at renewal", Kind: kindChoice, Options: names(assumptions.SolveCap, assumptions.SolveParticipation, assumptions.SolveSpread), DependsOn: onFormula,
		Help: "The part set at each renewal so the term's options cost the option budget; the other parts keep their rates. The term in progress at the start keeps its current rate."},
	"strategies[].renewal.guaranteed": {Name: "Guaranteed", DependsOn: onFormula, Help: "The contract's limit on the solved part: the least cap or participation rate, or the most spread.", Example: "A guaranteed cap of 1%: a renewal never sets the cap below 1%, even when the budget buys less."},
	"strategies[].renewal.limit":      {Name: "Company limit", DependsOn: onFormula, Help: "The company's own other bound on the solved part: the most cap or participation rate, or the least spread. Blank: none (a spread's least is 0)."},
	"strategies[].renewal.budget": {Name: "Option budget at renewal", DependsOn: &dependsOn{Key: "method", Values: []string{"cap", "participation", "spread", "specified"}},
		Help: "What each renewal spends on options, as a share of the account value: specified (the option budget by policy year), an earned rate less a target spread (the earned rate a scenario rate, or the asset pool's earned rate in the month before the term, earned_rate: portfolio), or a scenario rate. Floored at 0. On a specified credit strategy it is the credit itself: each term credits its option budget."},
	"strategies[].renewal.pricing.volatility":     {Name: "Volatility", Unit: "annual", DependsOn: onFormula, Help: "The index's implied volatility the options are priced at, the same for every strike and term."},
	"strategies[].renewal.pricing.risk_free":      {Name: "Risk-free rate", Kind: kindRateSource, DependsOn: onFormula, Help: "The rate the options are priced at: a tenor of the interest rate scenarios at the term's start, or a typed rate."},
	"strategies[].renewal.pricing.dividend_yield": {Name: "Dividend yield for pricing", Unit: "annual", DependsOn: onFormula, Help: "The dividend yield the options are priced with; 0 when blank. Not the index's dividend yield, which lowers a total-return index's projected return."},

	"secondary_guarantees[].name":                                     {Name: "Name", Prefill: true, Help: "The guarantee's name, in outputs."},
	"secondary_guarantees[].kind":                                     {Name: "Kind", Kind: kindChoice, Options: names(assumptions.SGShadowAccount, assumptions.SGCumulativePremium, assumptions.SGSpecifiedPremium), Choices: sgKindChoices, Prefill: true, Help: "The guarantee's test. 'shadow account': a shadow account, with its own rates and charges, stays at or above 0. 'cumulative premium': premiums paid are at least the minimum premiums due. 'specified premium': the same on a flat specified premium, with no interest."},
	"secondary_guarantees[].to_policy_year":                           {Name: "Policy years", Help: "The guarantee holds to the end of this policy year; or give an age, or tick lifetime."},
	"secondary_guarantees[].to_age":                                   {Name: "To age", Help: "The guarantee holds to the policy anniversary at this attained age; or give a policy year, or tick lifetime."},
	"secondary_guarantees[].lifetime":                                 {Name: "Lifetime", Help: "Yes: the guarantee holds for life, in place of a policy year or an age."},
	"secondary_guarantees[].catch_up":                                 {Name: "Catch-up", Kind: kindChoice, Options: []string{"allowed", "not_allowed"}, Help: "'allowed': a failed test can pass again later, for example once premiums catch up. 'not allowed': the guarantee is lost the first month its test fails."},
	"secondary_guarantees[].loans":                                    {Name: "Loans in the test", Kind: kindChoice, Options: []string{string(assumptions.SGLoansSubtract), string(assumptions.SGLoansVoid), string(assumptions.SGLoansIgnore)}, Help: "How the test treats policy loans, needed when the product has loans. 'subtract': the loan balance comes off the shadow account or the premiums paid. 'void': the guarantee is lost the first month a loan is outstanding. 'ignore': loans are left out."},
	"secondary_guarantees[].credited_rate_by_policy_year":             {Name: "Shadow credited rate", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "The annual rate the shadow account is credited, by policy year, or a tenor of the interest rate scenarios."},
	"secondary_guarantees[].interest_bonus_from_year":                 {Name: "Interest bonus from year", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "The first policy year the interest bonus below is added to the shadow credited rate."},
	"secondary_guarantees[].interest_bonus":                           {Name: "Interest bonus", Unit: "annual", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "Added to the shadow credited rate from the policy year above."},
	"secondary_guarantees[].premium_load_by_policy_year":              {Name: "Shadow premium load by policy year", VecStart: 1, Unit: "share of premium", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "Share of each premium the shadow account keeps as its load, by policy year."},
	"secondary_guarantees[].premium_load_up_to_target_by_policy_year": {Name: "Shadow premium load up to target", VecStart: 1, Unit: "share of premium", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "In place of the single shadow load: the share of the premiums paid in the policy year up to the record's target premium, by policy year."},
	"secondary_guarantees[].premium_load_excess_by_policy_year":       {Name: "Shadow premium load on excess", VecStart: 1, Unit: "share of premium", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "With the shadow load up to target: the share of the premiums paid in the policy year above the target premium, by policy year."},
	"secondary_guarantees[].negative_balance_rate":                    {Name: "Negative balance rate", Unit: "annual", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "The annual rate the shadow account grows at while below 0. Blank: its credited rate."},
	"secondary_guarantees[].coi_on":                                   {Name: "Shadow COI on", Legacy: true, Kind: kindChoice, Options: []string{string(assumptions.SGCOIOnShadow), string(assumptions.SGCOIOnShadowFloored)}, DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "An older key: both options take the shadow net amount at risk on the shadow account floored at 0."},
	"secondary_guarantees[].per_1000_face_monthly_by_policy_year":     {Name: "Shadow charge per 1,000 by policy year", VecStart: 1, DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "Monthly shadow charge per 1,000 of face, by policy year."},
	"secondary_guarantees[].policy_fee_monthly":                       {Name: "Shadow policy fee", Unit: "per month", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "The shadow account's policy fee, each month."},
	"secondary_guarantees[].pct_of_av_annual":                         {Name: "Shadow charge % of value", Unit: "annual", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "Annual shadow charge as a share of the shadow account, deducted monthly."},
	"secondary_guarantees[].coi.table":                                {Name: "Shadow COI table", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "The shadow COI rate table, laid out as a mortality table: annual rates per 1,000 of net amount at risk. Or give rates by attained age below."},
	"secondary_guarantees[].coi.rate_basis":                           {Name: "COI rate basis", Kind: kindChoice, Options: names(assumptions.COIAnnualDividedBy12, assumptions.COIMonthlyPer1000, assumptions.COIAnnualConstantForce), DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "What the shadow COI table's rates per 1,000 are, as for the policy's COI table. 'annual divided by 12': annual rates, a twelfth each month. 'monthly per 1000': monthly rates. 'annual constant force': annual rates, converted to monthly at a constant force of mortality. Blank: the policy's COI rate basis. Not read by rates by attained age, which are annual."},
	"secondary_guarantees[].coi.additive":                             {Name: "Shadow COI addition to the rate", Unit: "annual, per 1 of NAR", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "Added to the shadow COI rate after the table and scale: 0.0005 is 0.5 per 1,000 of net amount at risk."},
	"secondary_guarantees[].coi.scalar":                               {Name: "Shadow COI scale", Unit: "× table", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "Multiplies every shadow COI rate (1.00 = table as given)."},
	"secondary_guarantees[].coi_by_attained_age":                      {Name: "Shadow COI by attained age", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "In place of a table: shadow COI rates per 1,000 by attained age, from a start age."},
	"secondary_guarantees[].minimum_premium_annual":                   {Name: "Minimum premium", DependsOn: &dependsOn{Key: "kind", Values: []string{"cumulative_premium"}}, Help: "The annual minimum premium: an amount, or a table per 1,000 of face by issue age and policy year."},
	"secondary_guarantees[].accrual":                                  {Name: "Accrual", Kind: kindChoice, Options: names(assumptions.SGAccrueMonthly, assumptions.SGAccrueAnnual), DependsOn: &dependsOn{Key: "kind", Values: []string{"cumulative_premium"}}, Help: "When the minimum premium falls due. 'monthly': a twelfth of it each month. 'annual': all of it at each policy anniversary."},
	"secondary_guarantees[].interest_rate":                            {Name: "Interest on premiums", Unit: "annual", DependsOn: &dependsOn{Key: "kind", Values: []string{"cumulative_premium"}}, Help: "Annual rate premiums paid and minimum premiums due both accumulate at. Blank: 0."},
	"secondary_guarantees[].withdrawals_reduce_premiums_paid":         {Name: "Withdrawals reduce premiums paid", DependsOn: &dependsOn{Key: "kind", Values: []string{"cumulative_premium"}}, Help: "Yes: partial withdrawals are taken off the premiums paid. No: they are not."},
	"secondary_guarantees[].specified_premium_annual":                 {Name: "Specified premium", Unit: "per year", DependsOn: &dependsOn{Key: "kind", Values: []string{"specified_premium"}}, Help: "The annual specified premium the premiums paid are tested against. Blank: the record's own specified premium."},
	"secondary_guarantees[].opening_value":                            {Name: "Opening shadow account value", Unit: "$", DependsOn: &dependsOn{Key: "kind", Values: []string{"shadow_account"}}, Help: "The shadow account's value per policy at the valuation date. May be negative. Blank: rebuilt from issue."},
	"secondary_guarantees[].premiums_paid":                            {Name: "Guarantee premiums paid", Unit: "$", DependsOn: &dependsOn{Key: "kind", Values: []string{"cumulative_premium", "specified_premium"}}, Help: "Premiums paid less withdrawals per policy, accumulated to the valuation date, for this guarantee's test. Blank: rebuilt."},
	"secondary_guarantees[].minimum_due":                              {Name: "Guarantee premiums due", Unit: "$", DependsOn: &dependsOn{Key: "kind", Values: []string{"cumulative_premium", "specified_premium"}}, Help: "Minimum or specified premiums due per policy, accumulated to the valuation date, for this guarantee's test. Blank: rebuilt."},

	"riders[].name":                        {Name: "Name", Prefill: true, Help: "The rider's name, which the in-force file's codes are matched to (Policy details › Riders)."},
	"riders[].kind":                        {Name: "Kind", Kind: kindChoice, Options: []string{string(assumptions.RiderAccidentalDeath), string(assumptions.RiderTerm), string(assumptions.RiderClaimCost), string(assumptions.RiderAcceleratedCI)}, Choices: riderKindChoices, Prefill: true, Help: "How the rider pays. 'accidental death': a benefit on accidental death. 'term': term cover on the insured or a second life. 'claim cost': a benefit costed per 1,000, waiver of premium for one. 'accelerated ci': part of the face paid early on critical illness."},
	"riders[].claim_rate":                  {Name: "Claim rate", Kind: kindVRiderRate, DependsOn: &dependsOn{Key: "kind", Values: []string{"accidental_death"}}, Help: "The annual rate of accidental death claims per 1 of the rider's face: a table by attained age or by issue age, and its scale."},
	"riders[].claim_cost_per_1000":         {Name: "Claim cost per 1,000", Kind: kindVRiderRate, DependsOn: &dependsOn{Key: "kind", Values: []string{"claim_cost"}}, Help: "The annual claim cost per 1,000 of the benefit: a table by attained age or by issue age, and its scale."},
	"riders[].benefit_basis":               {Name: "Per", Kind: kindChoice, Options: names(assumptions.BenefitAnnualPremium, assumptions.BenefitFace, assumptions.BenefitFixed), Choices: labeled(string(assumptions.BenefitAnnualPremium), "Annual premium", string(assumptions.BenefitFace), "Face", string(assumptions.BenefitFixed), "Fixed"), DependsOn: &dependsOn{Key: "kind", Values: []string{"claim_cost"}}, Help: "What the claim cost is per 1,000 of: the base's annual premium, the base's face, or the rider's own amount from the in-force file."},
	"riders[].incidence":                   {Name: "Incidence", Kind: kindVRiderRate, DependsOn: &dependsOn{Key: "kind", Values: []string{"accelerated_ci"}}, Help: "The annual critical illness incidence rate per 1: a table by attained age or by issue age, and its scale."},
	"riders[].acceleration":                {Name: "Acceleration", Legacy: true, Kind: kindChoice, Options: []string{"from_amount"}, DependsOn: &dependsOn{Key: "kind", Values: []string{"accelerated_ci"}}, Help: "'from amount': the claim is paid out of the base's face."},
	"riders[].residual_death_benefit":      {Name: "Residual death benefit", Default: assumptions.BlankResidualDeathBenefit, DependsOn: &dependsOn{Key: "kind", Values: []string{"accelerated_ci"}}, Help: "Yes: a claimant stays in force on the face not accelerated. No: the claim ends the policy."},
	"riders[].premiums_after_claim":        {Name: "Premiums after a claim", Kind: kindChoice, Options: []string{"waived", "continue"}, Choices: labeled("waived", "Waived", "continue", "Continue on the face left"), DependsOn: &dependsOn{Key: "kind", Values: []string{"accelerated_ci"}}, Help: "With a residual death benefit: no more premiums after a claim, or premiums on the face left."},
	"riders[].life":                        {Name: "Life covered", Kind: kindChoice, Options: names(assumptions.LifeInsured, assumptions.LifeSecondary), Choices: labeled(string(assumptions.LifeInsured), "The insured", string(assumptions.LifeSecondary), "A second life"), DependsOn: &dependsOn{Key: "kind", Values: []string{"term"}}, Help: "Whose death the term rider pays on: the base policy's life, or a second life, whose sex and issue age the in-force file gives."},
	"riders[].mortality":                   {Name: "Mortality", Kind: kindVRiderRate, DependsOn: &dependsOn{Key: "kind", Values: []string{"term"}}, Help: "The second life's annual mortality per 1: a table and its scale. Blank: the base's mortality on the second life's sex and issue age."},
	"riders[].premium_per_1000":            {Name: "Rate per 1,000", Kind: kindVRiderRate, Help: "The rider's premium per 1,000 of its face: a table, and whether it is read at the attained age each year or at the issue age, level."},
	"riders[].premium_pct_of_base_premium": {Name: "Share of the base premium", Unit: "share of premium", Help: "The rider's premium as a share of the base premium: 0.06 is 6%."},
	"riders[].commission_pct_of_premium":   {Name: "Commission", Unit: "share of premium", Help: "Commission on the rider's premiums, as a share of them. Blank: the base's commission rates."},
	"riders[].expense_pct_of_premium":      {Name: "Premium expense", Unit: "share of premium", Help: "Premium expense on the rider's premiums, as a share of them. Blank: the base's premium expense rates."},
	"riders[].to_age":                      {Name: "Ends at age", Help: "The rider ends at the policy anniversary at this attained age, of the second life for a second-life term rider. Blank: no limit."},
	"riders[].term_years":                  {Name: "Or after", Unit: "years", Help: "The rider ends this many years after issue, if sooner. Blank: no limit."},
	"riders[].premium_years":               {Name: "Paid for", Unit: "years", Help: "The rider's premiums stop this many years after issue; a rate per 1,000 is paid on past the base's premiums, on the rider's own mode. Blank: while the base pays premiums (on a single premium base, the rider's cover)."},
	"riders[].premium_mode":                {Name: "Premium mode", Kind: kindChoice, Options: []string{"annual", "semiannual", "quarterly", "monthly"}, Help: "How often a premium per 1,000 is paid once the base pays no more premiums (from issue on a single premium base). Blank: the base's mode, annual on a single premium base."},

	"glwb[].name":                                  {Name: "Name", Help: "A design's name in a list of income riders: the in-force file's glwb_rider codes are matched to it. One rider every policy holds has none."},
	"glwb[].roll_up.rate":                          {Name: "Roll-up rate", Unit: "annual", Help: "The annual roll-up rate of the benefit base. 0: none, unless it rolls up on credited interest."},
	"glwb[].roll_up.type":                          {Name: "Roll-up type", Kind: kindChoice, Options: []string{string(assumptions.RollUpCompound), string(assumptions.RollUpSimple), string(assumptions.RollUpCreditedInterest)}, Choices: labeled(string(assumptions.RollUpCompound), "Compound", string(assumptions.RollUpSimple), "Simple", string(assumptions.RollUpCreditedInterest), "Multiple of credited"), Help: "How the benefit base rolls up at each anniversary: compound, by the rate on the base; simple, by the rate on the premiums; or by the rate plus a multiple of the year's credited rate."},
	"glwb[].roll_up.multiplier":                    {Name: "Multiple of credited", DependsOn: &dependsOn{Key: "roll_up.type", Values: []string{string(assumptions.RollUpCreditedInterest)}}, Help: "The multiple of the policy year's credited rate the roll-up adds; it also drives the income increase on credited interest."},
	"glwb[].roll_up.years":                         {Name: "Roll-up years", Unit: "years", Help: "How many anniversaries roll the benefit base up, counted from where the roll-up starts."},
	"glwb[].roll_up.until_first_withdrawal":        {Name: "Stops at the first withdrawal", Default: assumptions.BlankRollUpUntilFirstWithdrawal, Help: "Yes: a policy's roll-up stops once it starts withdrawing."},
	"glwb[].roll_up.from":                          {Name: "Roll-up from", Kind: kindChoice, Options: []string{string(assumptions.RollUpFromIssue), string(assumptions.RollUpFromValuation)}, Choices: labeled(string(assumptions.RollUpFromIssue), "Issue", string(assumptions.RollUpFromValuation), "Valuation"), Help: "Where the roll-up years count from: the issue date or the valuation date."},
	"glwb[].ratchet":                               {Name: "Step-ups", Kind: kindChoice, Options: []string{string(assumptions.RatchetAnnual), string(assumptions.RatchetNone)}, Choices: labeled(string(assumptions.RatchetAnnual), "At each anniversary", string(assumptions.RatchetNone), "None"), Help: "At each anniversary the benefit base steps up to the account value when that is higher; or no step-ups."},
	"glwb[].ratchet_after_withdrawals":             {Name: "Step-ups after withdrawals start", Default: assumptions.BlankRatchetAfterWithdrawals, Help: "Yes: step-ups continue after withdrawals start. No: they stop. Blank: yes."},
	"glwb[].withdrawal_pct_by_age":                 {Name: "Withdrawal % of the base", Kind: kindAgeSteps, Help: "The annual guaranteed withdrawal as a share of the benefit base, by attained age at the first withdrawal: each share applies from its age. Or give a table by age and years waited."},
	"glwb[].withdrawal_pct_table":                  {Name: "Withdrawal % table", Kind: kindPath, Help: "In place of by age: a CSV of the share by attained age at the first withdrawal (rows) and years waited, whole policy years from issue (columns, the header naming each)."},
	"glwb[].utilization_by_age":                    {Name: "Share taking income by age", Kind: kindAgeSteps, Help: "The cumulative share of policies withdrawing, by attained age, each share from its age; it may not fall. Or give it by policy year."},
	"glwb[].utilization_by_policy_year":            {Name: "Share taking income by policy year", VecStart: 1, Help: "In place of by age: the cumulative share of policies withdrawing, by policy year; it may not fall."},
	"glwb[].efficiency":                            {Name: "Share of income taken", Unit: "share of the guaranteed amount", Help: "The share of the guaranteed amount a withdrawing policy takes. Blank: 1."},
	"glwb[].excess_treatment":                      {Name: "Excess withdrawals cut the base", Kind: kindChoice, Options: []string{string(assumptions.ExcessProRata), string(assumptions.ExcessDollarForDollar)}, Choices: labeled(string(assumptions.ExcessProRata), "Pro rata", string(assumptions.ExcessDollarForDollar), "Dollar for dollar"), Help: "How a withdrawal above the guaranteed amount reduces the benefit base: in the share the excess takes of the account value, or by the excess itself."},
	"glwb[].fee_pct":                               {Name: "Fee", Unit: "annual", Help: "The annual rider fee, a share of the benefit base or of the account value, deducted from the account value."},
	"glwb[].fee_base":                              {Name: "Fee on", Kind: kindChoice, Options: []string{"benefit_base", "account_value"}, Choices: labeled("benefit_base", "Benefit base", "account_value", "Account value"), Help: "What the fee rate is charged on: the benefit base, or the account value after the month's premium. Blank: the benefit base."},
	"glwb[].fee_years":                             {Name: "Fee for", Unit: "years", Help: "The fee stops after this many policy years. Blank: for life."},
	"glwb[].lapse_factor_by_moneyness":             {Name: "Surrenders by moneyness", Help: "Multiplies the surrender rate by moneyness, the benefit base divided by the account value: each factor applies from its moneyness. Blank: no change."},
	"glwb[].lapse_factor_by_moneyness[].moneyness": {Name: "Moneyness", Help: "The benefit base divided by the account value from which the factor applies."},
	"glwb[].lapse_factor_by_moneyness[].value":     {Name: "Lapse factor", Help: "The factor the surrender rate is multiplied by from this moneyness."},
	"glwb[].lives":                                 {Name: "Lives", Legacy: true, Kind: kindChoice, Options: []string{"single"}, Help: "'single': the rider covers one life."},
	"glwb[].benefit_base_bonus_pct":                {Name: "Bonus on premiums", Unit: "share of premium", Help: "A bonus on each premium paid in the bonus period, credited to the benefit base only: 0.35 adds 35%. Blank: none."},
	"glwb[].benefit_base_bonus_months":             {Name: "Bonus period", Unit: "months", Help: "The policy months from issue in which premiums get the benefit base bonus. Blank: 12."},
	"glwb[].income_increase":                       {Name: "Income then", Kind: kindChoice, Options: []string{string(assumptions.IncomeIncreaseNone), string(assumptions.IncomeIncreaseCredited)}, Choices: labeled(string(assumptions.IncomeIncreaseNone), "Stays level", string(assumptions.IncomeIncreaseCredited), "Rises with credited interest"), Help: "How the guaranteed income grows once withdrawals start: it stays level, or rises at each anniversary by the multiple of the year's credited rate."},
	"glwb[].income_available.after_policy_years":   {Name: "Income after policy years", Unit: "years", Help: "Lifetime withdrawals may start after this many policy years. Blank: from issue."},
	"glwb[].income_available.min_age":              {Name: "Income from age", Help: "Lifetime withdrawals may start from this attained age. Blank: any age."},
	"glwb[].fee_timing":                            {Name: "Fee taken", Kind: kindChoice, Options: []string{"monthly", "annual"}, Choices: labeled("monthly", "Monthly", "annual", "Annually"), Help: "Monthly: the fee is taken each month. Annually: the year's fee is taken once, in the last month of the policy year."},

	"rate_by_declaration[].from":            {Name: "From", Kind: kindDate, Blank: "From the start", Help: "Enter dates in increasing order."},
	"rate_by_declaration[].rate":            {Name: "Bonus rate", Help: "Enter a decimal from 0 to 1. For example, 0.02 means 2%."},
	"rate_by_declaration[].rate_on_bonuses": {Name: "Rate on bonuses", Help: "For super compound bonuses only. Enter a decimal from 0 to 1."},

	"survival_benefits[].policy_year": {Name: "Policy year", Prefill: true, Help: "The policy year at whose end the benefit is paid."},
	"survival_benefits[].pct_of_face": {Name: "Share of face", Prefill: true, Help: "The benefit as a share of the face: 0.1 pays 10% of the face."},

	"expenses.items[].name":                   {Name: "Name", Prefill: true, Help: "The expense's name, as the read-back and the messages say it. Blank: named by its place in the list."},
	"expenses.items[].counts_as":              {Name: "Counts as", Kind: kindChoice, Options: []string{assumptions.CountsMaintenance, assumptions.CountsAcquisition}, Choices: labeled(assumptions.CountsMaintenance, "Maintenance", assumptions.CountsAcquisition, "Acquisition"), Prefill: true, Help: "Acquisition: charged at issue (per policy, per 1,000 of face) or on policy year 1 premiums, and reported as acquisition expenses. Maintenance: charged each month the policy is in force."},
	"expenses.items[].charged_on":             {Name: "Charged on", Kind: kindChoice, Options: costBaseNames(assumptions.ExpenseBases), Choices: costBaseChoices(assumptions.ExpenseBases), Prefill: true, PrefillWith: []string{string(assumptions.BlankBase("expenses"))}, Help: "What the rate is charged on: " + costBaseUnits + " Blank: per policy."},
	"expenses.items[].rate":                   {Name: "Rate", Prefill: true, Help: "The amount or share, by what the item is charged on: " + costBaseUnits},
	"expenses.items[].rate_by_policy_year":    {Name: "Rate by policy year", Help: "The rate by policy year from the item's first year, the last repeating; in place of one rate."},
	"expenses.items[].inflation":              {Name: "Inflation", Unit: "annual", Help: "Grows the item's amount, on any base, compounded monthly from the projection start."},
	"expenses.items[].from_policy_year":       {Name: "From policy year", Unit: "policy year", Help: "The first policy year the item is charged in."},
	"expenses.items[].to_policy_year":         {Name: "To policy year", Unit: "policy year", Help: "The last policy year the item is charged in."},
	"commissions.items[].name":                {Name: "Name", Prefill: true, Help: "The commission's name, as the read-back and the messages say it. Blank: named by its place in the list."},
	"commissions.items[].charged_on":          {Name: "Charged on", Kind: kindChoice, Options: costBaseNames(assumptions.CommissionBases), Choices: costBaseChoices(assumptions.CommissionBases), Prefill: true, PrefillWith: []string{string(assumptions.BlankBase("commissions")), string(assumptions.OnPremiumUpToTarget)}, Help: "What the rate is charged on: " + costBaseUnits + " Blank: premium."},
	"commissions.items[].rate":                {Name: "Rate", Prefill: true, Help: "The share, by what the item is charged on: " + costBaseUnits},
	"commissions.items[].rate_by_policy_year": {Name: "Rate by policy year", Help: "The rate by policy year from the item's first year, the last repeating; in place of one rate."},
	"commissions.items[].inflation":           {Name: "Inflation", Unit: "annual", Help: "Grows the commission's amount, on any base, compounded monthly from the projection start."},
	"commissions.items[].from_policy_year":    {Name: "From policy year", Unit: "policy year", Help: "The first policy year the commission is paid in."},
	"commissions.items[].to_policy_year":      {Name: "To policy year", Unit: "policy year", Help: "The last policy year the commission is paid in."},
	"commissions.items[].heaped":              {Name: "Heaped", Kind: kindChoice, Options: []string{"yes", "no"}, Choices: labeled("yes", "Yes", "no", "No"), Help: "Yes: the commission is heaped (upfront) in every policy year it is paid in; no: it is a renewal (trail) commission in every year. IFRS 17 counts heaped commissions as acquisition cash flows and renewal commissions as expenses, whatever the policy year. Blank: heaped in policy year 1, renewal after."},
	"commissions.items[].charged_back":        {Name: "Charged back", Kind: kindChoice, Options: []string{"yes", "no"}, Choices: labeled("yes", "Yes", "no", "No"), Help: "No: the commission is never charged back on an early death or lapse, and its amounts stay out of the chargebacks' base. Blank: yes."},
}

// costBaseUnits is the unit of an expense or commission item's rate by its
// base, in words.
const costBaseUnits = "per policy, an amount per year (an acquisition item: once, at issue); per 1,000 of face, an amount per 1,000 a year (an acquisition item: per 1,000 at issue); premium, a share of each premium (an acquisition item: of policy year 1 premiums); premium up to or in excess of target, a share of the policy year's premium up to, or above, the target premium; premiums paid to date, an annual share of the premiums paid since issue, charged monthly; account value, indexed account value and fixed account value, an annual share of the whole account value, of the indexed strategies' or of the fixed strategies', charged monthly."

// costBaseNames are bases as a choice's options.
func costBaseNames(bases []assumptions.CostBase) []string {
	out := make([]string, len(bases))
	for i, b := range bases {
		out[i] = string(b)
	}
	return out
}

// costBaseChoices are bases as a choice's labels.
func costBaseChoices(bases []assumptions.CostBase) []productTypeInfo {
	out := make([]productTypeInfo, len(bases))
	for i, b := range bases {
		l := assumptions.BaseLabel(b)
		out[i] = productTypeInfo{ID: string(b), Label: strings.ToUpper(l[:1]) + l[1:]}
	}
	return out
}
