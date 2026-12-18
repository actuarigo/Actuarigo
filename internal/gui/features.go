package gui

// Product features on every product (UI01_3d; mockups ul_features_page,
// ul_death_benefit_subpage, ul_surrender_subpage,
// ul_secondary_guarantees_subpage, wl_features_page): the section's
// blocks for each product family, the small line under each sub-page's
// row (its summary, featureSummaries) and the section's read-back
// (featureReadBacks). Each is a function of the block prefix or the
// product, for every layout to compose.

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// widgetCorridor draws a UL corridor on a kit page: GPT / Table / None,
// and while Table its table as a sub-row (web/features.js).
const widgetCorridor = "corridor_rows"

// featuresReadBackKey is the read-back key of a product's Product
// features page (its describer in featureReadBacks); summaryKey a
// sub-page's row's summary.
func featuresReadBackKey(prefix string) string { return "features:" + prefix }

func featureSummaryKey(prefix, sub string) string { return "summary:" + prefix + sub }

// narOnOptions are the net amount at risk's bases in the page's words.
var narOnOptions = []choiceItem{
	{Value: string(assumptions.NAROnStartOfMonth), Label: "At the start of the month"},
	{Value: string(assumptions.NAROnAfterPremium), Label: "After the premium"},
	{Value: string(assumptions.NAROnAfterPremiumAndCharges), Label: "After the premium and charges"},
}

// ulDeathBenefitKeys are the keys the UL death benefit page's words read.
func ulDeathBenefitKeys(p string) []string {
	return []string{p + "corridor", p + "maturity_age", p + "nar_discount_rate", p + "nar_on"}
}

// ulSurrenderKeys are the UL surrender charges page's keys.
func ulSurrenderKeys(p string) []string {
	return []string{p + "surrender_charge_per_1000.table", p + "surrender_charge_grading"}
}

// ulFeaturesBlocks is UL's and IUL's Product features: three sub-pages
// (Death benefit, Surrender charges, Secondary guarantees), each a row
// with its summary. The page has no read-back of its own: each row's
// summary and sub-page read-back already say it (UI02_3f).
func ulFeaturesBlocks(p string) []layoutBlock {
	var out []layoutBlock
	out = append(out, subPage("death_benefit", "Death benefit", featureSummaryKey(p, "death_benefit"), "",
		layoutBlock{Heading: "Amount", Items: []layoutItem{
			inforceSource("db_option", "Death benefit option", "A / B"),
		}},
		layoutBlock{Heading: "Corridor", Items: []layoutItem{
			blankStart(p + "corridor").rows(widgetCorridor),
			field(p + "nar_discount_rate").varied(),
			field(p + "nar_on").label("Net amount at risk taken").options(narOnOptions...).dropdown(),
		}},
		layoutBlock{Heading: "Maturity", Items: []layoutItem{
			blankStart(p + "maturity_age").help("The attained age at which the contract matures and pays its account value. Blank: one year past the last age of the COI table (121 for a table that ends at 120).").varied(),
		}},
		readBackBlock(featureSummaryKey(p, "death_benefit_words"), ulDeathBenefitKeys(p)...))...)
	out = append(out, subPage("surrender", "Surrender charges", featureSummaryKey(p, "surrender"), "",
		layoutBlock{Items: []layoutItem{
			blankStart(p + "surrender_charge_per_1000.table").label("Surrender charge per 1,000 of face"),
			field(p+"surrender_charge_grading").label("Charge steps down").
				options(choiceItem{Value: string(assumptions.SCGradingAnnual), Label: "Each anniversary"}, choiceItem{Value: string(assumptions.SCGradingMonthly), Label: "Each month"}),
		}},
		readBackBlock(featureSummaryKey(p, "surrender_words"), ulSurrenderKeys(p)...))...)
	out = append(out, ulSecondaryGuaranteesBlock(p).summary(featureSummaryKey(p, "secondary_guarantees")))
	return quietAll(out, sgLapseScalarKey, sgLapseByYearKey)
}

// The life products' Product features (whole life, preneed, term,
// endowment; mockup wl_features_page).

// lifeFeatureKeys are the keys a life product's Product features
// read-back reads (those the product takes).
var lifeFeatureKeys = []string{"maturity_age", "death_benefit", "cash_values", "eti_election", "eti_amount", "eti_mortality_scalar", limitedKey}

// faceChangesSwitch is the face amount over time: a switch, its editor
// under it.
func faceChangesSwitch(help string) layoutItem {
	db := field("death_benefit").readBack()
	if help != "" {
		db = db.help(help)
	}
	return pageSwitch("death_benefit_options", db).label("Face amount changes over time")
}

// returnOfPremiumRow and gradedRow are a term's or an endowment's return
// of premium and graded death benefit (UI02_3e): set per policy in the
// in-force file (rop, graded; their years, shares and paid-on columns on
// Policies), each an in-force row. Whole life and preneed take neither:
// their limit is the limited death benefit.
func returnOfPremiumRow() layoutItem { return inforceSource("rop", "Return of premium", "Y / N") }

func gradedRow() layoutItem { return inforceSource("graded", "Graded death benefit", "Y / N") }

// lifeMaturity is a life product's maturity age.
func lifeMaturity() layoutItem { return blankStart("maturity_age").help(lifeMaturityHelp).varied() }

// cashValuesPage is the cash values' sub-page, under its master switch.
func cashValuesPage() layoutBlock {
	return layoutBlock{Heading: "Cash values", Items: []layoutItem{masterChunk("cash_values", field("cash_values").readBack())}}.
		sub("cash_values").switched("cash_values").summary(featureSummaryKey("", "cash_values"))
}

// limitedPage is the limited death benefit's sub-page, under its master
// switch.
func limitedPage() layoutBlock {
	return layoutBlock{Heading: "Limited death benefit", Items: []layoutItem{masterChunk(limitedKey, field(limitedKey).readBack())}}.
		sub("limited_death_benefit").switched(limitedKey).summary(featureSummaryKey("", limitedKey))
}

// nonforfeitureGroup is the Nonforfeiture group (SPEC_V2): the cash
// values' row (a sub-page), then what a policy that stops paying during
// the premium period takes, the cash value or extended term
// (eti_election), and with extended term what it covers and its
// mortality, as sub-rows. Reduced paid-up is not supported (retiredKeys).
func nonforfeitureGroup() layoutBlock {
	eti := etiElected()
	return layoutBlock{Heading: "Nonforfeiture", Items: []layoutItem{
		subRow("cash_values"),
		field("eti_election").label("When a policy stops paying during the premium period").
			options(choiceItem{Value: "0", Label: "Lapses"}, choiceItem{Value: "1", Label: "Extended term"}).pick(),
		field("eti_amount").label("Extended term covers").options(choiceItem{Value: "face_less_debt", Label: "Face less loan"}, choiceItem{Value: "face", Label: "Face"}).pick().indented().when(eti),
		field("eti_mortality_scalar").label("Mortality on extended term").indented().varied().when(eti),
	}}
}

// lifeFeaturesBlocks is a traditional life product's Product features:
// first its benefits group (benefits), then Nonforfeiture, the groups
// after it (more: Limited death benefit, Post-level term), the page's
// read-back, then the sub-pages (cash values, and subs).
func lifeFeaturesBlocks(benefits layoutBlock, more []layoutBlock, subs ...layoutBlock) []layoutBlock {
	out := append([]layoutBlock{benefits, nonforfeitureGroup()}, more...)
	out = append(out, readBackBlock(featuresReadBackKey("life"), lifeFeatureKeys...), cashValuesPage())
	return quietAll(append(out, subs...))
}

// wholeLifeFeatures is whole life's (and, with its face pattern first,
// preneed's) Product features.
func wholeLifeFeatures(product string) []layoutBlock {
	items := []layoutItem{faceChangesSwitch(""), lifeMaturity()}
	if product == projection.ProductPreneed {
		items = []layoutItem{faceChangesSwitch(preneedDeathBenefitHelp), lifeMaturity()}
	}
	return lifeFeaturesBlocks(layoutBlock{Heading: "Benefits and maturity", Items: items},
		[]layoutBlock{{Heading: "Limited death benefit", Items: []layoutItem{subRow("limited_death_benefit")}}},
		limitedPage())
}

// termFeatures is term's Product features: no maturity age; post-level
// term a sub-page under its master switch, the guaranteed renewable term
// scale (the US statutory reserve's) beside the current one.
func termFeatures() []layoutBlock {
	plt := layoutBlock{Heading: "Post-level term", Items: []layoutItem{
		masterChunk("post_level_term",
			layoutItem{Kind: itemField, Key: "post_level_term.art_premium_per_1000", BlankStart: true}.subhead("Premium"),
			field("post_level_term.art_policy_fee_annual").varied(),
			blankStart("post_level_term.guaranteed_art_premium_per_1000"), field("post_level_term.guaranteed_art_policy_fee_annual").varied(),
			field("post_level_term.art_modal_factors"),
			field("post_level_term.level_policy_fee_annual"), field("post_level_term.jump_ratio_basis"),
			blankStart("post_level_term.shock_lapse_per_jump_ratio").subhead("Shock lapse").varied(), blankStart("post_level_term.shock_lapse_max").varied(),
			field("post_level_term.jump_ratio_lapse"), field("post_level_term.shock_lapse_by_jump_ratio"), field("post_level_term.shock_lapse_basis"),
			field("post_level_term.deterioration_method").subhead("Mortality deterioration"), blankStart("post_level_term.deterioration_effectiveness").varied(),
			field("post_level_term.flat_multiple"), field("post_level_term.excess_lapse_reference")),
	}}.sub("post_level_term").switched("post_level_term")
	return lifeFeaturesBlocks(layoutBlock{Heading: "Benefits", Items: []layoutItem{
		returnOfPremiumRow(), gradedRow(),
		faceChangesSwitch("How the face changes: growth at each record's face growth rate (compound or simple, monthly or at anniversaries, optionally stopped or capped), or a schedule by policy year as a multiple of the face at issue (decreasing term). Off or blank: each record's own face growth, monthly compound at its rate from the in-force file."),
	}}, []layoutBlock{{Heading: "Post-level term", Items: []layoutItem{subRow("post_level_term")}}}, plt)
}

// endowmentFeatures is the endowment's Product features (SPEC_V12): the
// face and its changes, the cash values' row, then Benefits: the survival
// benefits (a switch, their payment table and what follows one as its
// rows), what maturity and a death pay; the page's read-back is the
// endowment block's (describeEndowment).
func endowmentFeatures() []layoutBlock {
	return quietAll([]layoutBlock{
		{Heading: "Benefits and maturity", Items: []layoutItem{returnOfPremiumRow(), gradedRow(), faceChangesSwitch("")}},
		{Heading: "Nonforfeiture", Items: []layoutItem{subRow("cash_values")}},
		{Heading: "Benefits", Items: []layoutItem{
			pageSwitch("survival_benefits",
				blankStart(endowmentSurvivalKey).widget(widgetSurvivalBenefits),
				field(endowmentAfterKey).label("After a survival benefit, the death benefit").pick().
					help("Falls by the share paid: the survival benefits must then add up to at most 1 of the face.").
					options(choiceItem{Value: "unchanged", Label: "Stays the full face"}, choiceItem{Value: "reduced", Label: "Falls by the share paid"})),
			field(endowmentMaturityKey).label("At maturity").varied(),
			field(endowmentDeathKey).label("On death").pick().
				help("The face: the face, with any growth, grading or return of premium. Nothing: a pure endowment, with no benefit on death; deaths still leave the projection.").
				options(choiceItem{Value: "face", Label: "The face"}, choiceItem{Value: "none", Label: "Nothing (pure endowment)"}),
		}},
		readBackBlock(endowmentMaturityKey, endowmentBlockKeys...),
		cashValuesPage(),
	})
}

// iswlFeatures is interest-sensitive whole life's Product features: three
// sub-pages, as UL's (Death benefit, Surrender value, Excess interest),
// each a row with its summary and no page read-back (UI02_3f).
func iswlFeatures() []layoutBlock {
	const p = "interest_sensitive_whole_life."
	var out []layoutBlock
	out = append(out, subPage("death_benefit", "Death benefit", featureSummaryKey(p, "death_benefit"), "",
		layoutBlock{Heading: "Amount", Items: []layoutItem{
			inforceSource("db_option", "Death benefit option", "A / B"),
			field(p + "death_benefit_fund_factor").varied(),
		}})...)
	out = append(out, subPage("surrender", "Surrender value", featureSummaryKey(p, "surrender"), "",
		layoutBlock{Items: []layoutItem{
			blankStart(p + "surrender_charge_by_policy_year").varied().help("Share of the fund charged on surrender, by policy year; none after the last. Blank: none; or the charge per 1,000 below."),
			field(p + "surrender_charge_per_1000.table"),
			field(p + "surrender_value_factor_while_paying").varied(),
			pageSwitch("mva", layoutItem{Kind: itemField, Key: p + "market_value_adjustment", BlankStart: true}.parts(mvaParts...)),
		}})...)
	out = append(out, subPage("excess_interest", "Excess interest", featureSummaryKey(p, "excess_interest"), "",
		layoutBlock{Items: []layoutItem{
			field(p+"increase").label("Interest above the guaranteed rate").
				options(choiceItem{Value: "paid_up_additions", Label: "Buys paid-up additions"}, choiceItem{Value: "credited_to_fund", Label: "Credited to the fund"}).pick(),
			blankStart(p + "pua_purchase_rate.table").when(valueIs(p+"increase", "paid_up_additions")),
			field(p + "pua_cash_value_rate.table"),
		}})...)
	return quietAll(out)
}

// The deferred annuities' Product features (UI02_3e): one row per
// feature, each a sub-page, composed by each layout (layout_fda.go,
// layout_fia.go) and gathered by deferredFeatures. The page has no
// read-back of its own: each row's summary says its feature (UI02_3f). An FDA and an FIA pay their account value on death, with no
// choice of death benefit, so neither has a death benefit row.

// deferredFeatures is an FIA's or FDA's Product features: rows, the
// sub-pages the layout composes (surrenderChargeRow, mvaRow,
// minimumCashValueRow), as one group of rows.
func deferredFeatures(c string, rows ...[]layoutBlock) []layoutBlock {
	var out []layoutBlock
	for _, r := range rows {
		out = append(out, r...)
	}
	return quietAll(out)
}

// surrenderChargeRow is the Surrender charge row (SPEC_V7, surrender.go):
// the charge by policy year, the free amount and whether a full surrender
// takes it, the formula in words and the read-back of what a surrender
// pays by charge and free amount (the MVA and the minimum cash value
// are rows of their own, with their own summaries).
func surrenderChargeRow(c string) []layoutBlock {
	charge := c + "surrender_charge_by_policy_year"
	return []layoutBlock{layoutBlock{Heading: "Surrender charge", Items: []layoutItem{
		blankStart(charge).label("Surrender charge by policy year").column("% of account value").varied().
			help("A share of the account value above the free amount, by policy year; none after the last range."),
		field(c + "free_withdrawal").label("Free amount").varied().
			help("A share of the account value a year that pays no surrender charge (and no MVA)."),
		{Kind: itemField, Key: c + "free_withdrawal_on_full_surrender", Label: "Free on a full surrender",
			Options: []choiceItem{{Value: "true", Label: "Yes"}, {Value: "false", Label: "No, withdrawals only"}},
			Help:    "No: a full surrender is charged on the whole account value; the free amount is free only as a withdrawal."},
		blockReadBack(charge, charge, c+"free_withdrawal", c+"free_withdrawal_on_full_surrender").formula("surrender_value"),
	}}.sub("surrender").summary(featureSummaryKey(c, "surrender"))}
}

// mvaParts are a market value adjustment's inner keys, as its rows name
// them.
var mvaParts = []itemPart{
	{"market_rate", "MVA market rate"}, {"period_months", "MVA period"}, {"floor", "MVA floor"}, {"cap", "MVA cap"},
	{"formula", "MVA formula"}, {"renews", "MVA renews"},
}

// mvaRow is a deferred annuity's MVA row under the mva master switch.
func mvaRow(c string) []layoutBlock {
	parts := mvaParts
	help := "Its period is the crediting's guarantee period, written from it."
	if c == fiaContract {
		parts = append(append([]itemPart{}, parts...), itemPart{"reference_rate", "MVA reference rate"})
		help = "The reference rate defaults to the fixed account’s guaranteed rate. With neither, there is no adjustment."
	}
	return []layoutBlock{layoutBlock{Heading: "Market value adjustment", Items: []layoutItem{masterChunk("mva",
		layoutItem{Kind: itemField, Key: c + "market_value_adjustment", BlankStart: true,
			Label: "Its terms", Help: help}.parts(parts...))}}.
		sub("mva").switched("mva").summary(featureSummaryKey(c, "mva"))}
}

// minimumCashValueRow is the minimum cash value's row, under its master
// switch: its three numbers, then the Model 805 options
// (assumptions/model805.go), each optional; the present value test an
// FDA's only (the loader refuses it on an FIA). Every number is a source
// field (a value, an in-force column, or varied by policy).
func minimumCashValueRow(c string) []layoutBlock {
	mcv := c + "minimum_cash_value."
	model805 := []layoutItem{field(mcv + "fee_timing"), field(mcv + "premium_tax_pct").varied(),
		field(mcv + "redetermination.every_years").varied(), field(mcv + "redetermination.cmt_series")}
	if c == fdaContract {
		model805 = append(model805, field(mcv+"present_value_test.maturity_years").varied(), field(mcv+"present_value_test.max_rate_over_contract").varied())
	}
	model805 = append(model805, field(mcv+"maturity_income.mortality"), field(mcv+"maturity_income.rate").varied(), field(mcv+"maturity_income.maturity_years").varied())
	mins := append([]layoutItem{blankStart(mcv + "premium_pct").label("Never less than").unitAs("of premiums").varied().
		help("A share of premiums, less withdrawals, accumulated at the rate below."),
		blankStart(mcv + "rate").label("Growing at").unitAs("rate / yr").varied(),
		blankStart(mcv + "annual_fee").label("Less a fee of").unitAs("$ / yr").varied()}, model805...)
	return []layoutBlock{layoutBlock{Heading: "Minimum cash value", Items: []layoutItem{masterChunk("minimum_cash_value", mins...)}}.
		sub("minimum_cash_value").switched("minimum_cash_value").summary(featureSummaryKey(c, "minimum_cash_value"))}
}

// ---- words ---------------------------------------------------------------

// featureWords are the Product features' read-backs and sub-page
// summaries, by key: given the page's values of the keys the block names.
func featureWords() map[string]describer {
	out := map[string]describer{}
	for _, p := range []string{ulPrefix, iulPrefix} {
		p := p
		out[featureSummaryKey(p, "death_benefit")] = blockWords(func(r *blockReader) string { return ulDeathBenefitSummary(r, p) })
		out[featureSummaryKey(p, "death_benefit_words")] = blockWords(func(r *blockReader) string { return ulDeathBenefitWords(r, p) })
		out[featureSummaryKey(p, "surrender")] = blockWords(func(r *blockReader) string { return ulSurrenderSummary(r, p) })
		out[featureSummaryKey(p, "surrender_words")] = blockWords(func(r *blockReader) string { return ulSurrenderWords(r, p) })
		out[featureSummaryKey(p, "secondary_guarantees")] = blockWords(func(r *blockReader) string { return sgFeatureSummary(r, p) })
	}
	out[featureSummaryKey("", "cash_values")] = valueWords("cash_values", describeCashValues, "A lapsing policy is paid ")
	out[featureSummaryKey("", limitedKey)] = valueWords(limitedKey, describeLimitedDeathBenefit, "")
	out[featuresReadBackKey("life")] = describer{Block: describeLifeFeatures}
	const i = "interest_sensitive_whole_life."
	out[featureSummaryKey(i, "death_benefit")] = blockWords(func(r *blockReader) string { return iswlDeathBenefitSummary(r) })
	out[featureSummaryKey(i, "surrender")] = blockWords(iswlSurrenderSummary)
	out[featureSummaryKey(i, "excess_interest")] = blockWords(iswlExcessSummary)
	for _, c := range []string{fdaContract, fiaContract} {
		c := c
		// The row's summary: the charge and the free amount only (the MVA
		// and the minimum cash value are rows of their own).
		out[featureSummaryKey(c, "surrender")] = describer{Block: func(req describeRequest) described {
			d := surrenderWordsOf(only(req, c+"surrender_charge_by_policy_year", c+"free_withdrawal", c+"free_withdrawal_on_full_surrender"), c+"surrender_charge_by_policy_year")
			d.Text = strings.TrimSuffix(firstSentence(d.Text), ".")
			return d
		}}
		out[featureSummaryKey(c, "mva")] = describer{Block: func(req describeRequest) described { return mvaSummaryOf(req, c) }}
		// The row's summary: the minimum alone, "Never less than 0.875 of
		// premiums, less withdrawals, growing at 0.01 per year".
		out[featureSummaryKey(c, "minimum_cash_value")] = describer{Block: func(req describeRequest) described {
			mcv := c + "minimum_cash_value."
			vals, _ := only(req, mcv+"premium_pct", mcv+"rate", mcv+"annual_fee").Value.(map[string]any)
			t, errs := surrenderTerms(c, vals)
			out := described{Errors: errs}
			if t != nil {
				s := minimumWords(&t.MinimumCashValue, false)
				out.Text = strings.ToUpper(s[:min(1, len(s))]) + s[min(1, len(s)):]
			}
			return out
		}}
	}
	for k, d := range dividendSummaries() {
		out[k] = d
	}
	return out
}

func init() {
	for k, d := range featureWords() {
		describers[k] = d
	}
}

// blockWords is a describer of a block's values through a blockReader.
func blockWords(words func(r *blockReader) string) describer {
	return describer{Block: func(req describeRequest) described {
		vals, _ := req.Value.(map[string]any)
		r := &blockReader{values: vals, product: req.Product}
		text := words(r)
		return described{Text: text, Errors: append([]describeError{}, r.errs...)}
	}}
}

// valueWords is a sub-page's summary from a field's describer: its first
// sentence, without the lead words cut.
func valueWords(key string, d func(assumptionField, string, any, string) described, cut string) describer {
	return describer{Block: func(req describeRequest) described {
		vals, _ := req.Value.(map[string]any)
		f, _ := fieldByKey(key)
		out := d(f, req.Product, vals[key], key)
		s := strings.TrimPrefix(firstSentence(out.Text), cut)
		out.Text = strings.TrimSuffix(strings.ToUpper(s[:min(1, len(s))])+s[min(1, len(s)):], ".")
		return out
	}}
}

// surrenderWordsOf is describeSurrender's words for the page's values,
// asked on key.
func surrenderWordsOf(req describeRequest, key string) described {
	vals, _ := req.Value.(map[string]any)
	if vals == nil {
		vals = map[string]any{}
	}
	f, _ := fieldByKey(key)
	return describeSurrender(f, req.Product, vals, key)
}

// only is req with its block's values cut to keys.
func only(req describeRequest, keys ...string) describeRequest {
	vals, _ := req.Value.(map[string]any)
	cut := map[string]any{}
	for _, k := range keys {
		if v, ok := vals[k]; ok {
			cut[k] = v
		}
	}
	req.Value = cut
	return req
}

// mvaSummaryOf is the MVA row's summary: its formula and market rate,
// "Standard, against the 5y scenario rate plus 0.005" (its period is the
// crediting's guarantee period, not repeated); "" while off.
func mvaSummaryOf(req describeRequest, c string) described {
	key := c + "market_value_adjustment"
	vals, _ := only(req, key).Value.(map[string]any)
	t, errs := surrenderTerms(c, vals)
	out := described{Errors: errs}
	if t == nil {
		return out
	}
	switch mvas := t.MVA.Values(); {
	case len(mvas) == 0 || mvas[0] == nil:
	case !t.MVA.IsFlat():
		out.Text = "Varies by policy"
	default:
		f := string(mvas[0].Formula)
		out.Text = strings.ToUpper(f[:min(1, len(f))]) + f[min(1, len(f)):] + ", against " + marketWords(mvas[0].Market)
	}
	return out
}

// firstSentence is a text's first sentence ("" for none).
func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i >= 0 {
		return s[:i+1]
	}
	return s
}

// text is a text field's value ("" when not given).
func (r *blockReader) text(key string) string {
	v, ok := pageSingle(r.values[key])
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// choiceOr is a choice's value, def when not given.
func (r *blockReader) choiceOr(key, def string) string {
	if s := r.text(key); s != "" {
		return s
	}
	return def
}

// fileName is a table file's name as the page shows it; a flat rate in
// place of the file (UI03) "a flat 40".
func fileName(path string) string {
	if x, ok := assumptions.FlatRate(path); ok {
		return "a flat " + fmtNum(x)
	}
	return filepath.Base(strings.ReplaceAll(path, "\\", "/"))
}

// corridorOf is a UL corridor in words: the summary's ("GPT", "none",
// "from x.csv") and the sentence's end.
func corridorOf(r *blockReader, p string) (short, words string) {
	switch c := r.choiceOr(p+"corridor", "gpt"); strings.ToLower(c) {
	case "gpt":
		return "corridor GPT", "never below the account value times the GPT corridor factor"
	case "none":
		return "no corridor", "never below the account value"
	default:
		return "corridor from " + fileName(c), "never below the account value times the corridor factor from " + fileName(c)
	}
}

// ulMaturityOf is a UL maturity age in words ("121", or the age after the
// COI table's last age, PolicyUniversalLife.MaturityAge).
func ulMaturityOf(r *blockReader, p string) string {
	switch x, err := r.number(p + "maturity_age"); {
	case errors.Is(err, errVaries):
		return "an age that varies by policy"
	case err == nil && x > 0:
		return "age " + strconv.FormatFloat(x, 'f', -1, 64)
	}
	return "one year past the last age of the COI table"
}

// ulDeathBenefitSummary: "Option from the in-force file · corridor GPT ·
// matures at age 121".
func ulDeathBenefitSummary(r *blockReader, p string) string {
	c, _ := corridorOf(r, p)
	return "Option from the in-force file · " + c + " · matures at " + ulMaturityOf(r, p)
}

// narOnWords is the account value the net amount at risk is taken on.
func narOnWords(v string) string {
	switch v {
	case string(assumptions.NAROnAfterPremium):
		return "after the month's premium"
	case string(assumptions.NAROnAfterPremiumAndCharges):
		return "after the month's premium and charges"
	}
	return "at the start of the month"
}

// ulDeathBenefitWords is the death benefit page's read-back.
func ulDeathBenefitWords(r *blockReader, p string) string {
	_, c := corridorOf(r, p)
	words := "Each policy's death benefit is its face amount under option A, or face plus account value under option B, as the in-force file says, " + c + ". Policies mature at " + ulMaturityOf(r, p) + "."
	nar := "The net amount at risk is not discounted"
	switch x, err := r.number(p + "nar_discount_rate"); {
	case errors.Is(err, errVaries):
		nar = "The net amount at risk is discounted at a rate that varies by policy"
	case err == nil && x != 0:
		nar = "The net amount at risk is discounted at " + shareWord(x) + " a year"
	}
	return words + " " + nar + ", and is taken on the account value " + narOnWords(r.choiceOr(p+"nar_on", string(assumptions.NAROnStartOfMonth))) + "."
}

// steps is the surrender charge's grading in words.
func steps(r *blockReader, p string) (short, words string) {
	if r.choiceOr(p+"surrender_charge_grading", string(assumptions.SCGradingAnnual)) == string(assumptions.SCGradingMonthly) {
		return "monthly steps", "each month"
	}
	return "annual steps", "at each anniversary"
}

// ulSurrenderSummary: "Per 1,000 table · annual steps".
func ulSurrenderSummary(r *blockReader, p string) string {
	t := r.text(p + "surrender_charge_per_1000.table")
	if t == "" {
		return "No surrender charge"
	}
	s, _ := steps(r, p)
	return "Per 1,000 from " + fileName(t) + " · " + s
}

// ulSurrenderWords is the surrender charges page's read-back.
func ulSurrenderWords(r *blockReader, p string) string {
	t := r.text(p + "surrender_charge_per_1000.table")
	if t == "" {
		return "A surrender pays the account value: no surrender charge table is set."
	}
	_, w := steps(r, p)
	return "A surrender pays the account value less a charge per 1,000 of face from " + fileName(t) + ". The charge steps down " + w + "."
}

// sgKindShort are the guarantee kinds in the summary's words.
var sgKindShort = map[string]string{"shadow_account": "shadow account", "cumulative_premium": "minimum premium guarantee", "specified_premium": "specified premium guarantee"}

// sgSummary: "One shadow account, tested monthly"; none while off.
func sgFeatureSummary(r *blockReader, p string) string {
	list, _ := r.values[sgListKey(p)].([]any)
	if len(list) == 0 {
		return ""
	}
	tested := "tested monthly"
	if r.choiceOr(p+"test_frequency", "monthly") == string(assumptions.SGTestAnnual) {
		tested = "tested at each anniversary"
	}
	if len(list) == 1 {
		m, _ := list[0].(map[string]any)
		kind := sgKindShort[fmt.Sprint(m["kind"])]
		if kind == "" {
			kind = "guarantee"
		}
		return "One " + kind + ", " + tested
	}
	return strconv.Itoa(len(list)) + " guarantees, " + tested
}

// iswlDeathBenefitSummary: "Option from the in-force file · at least 1 ×
// the fund".
func iswlDeathBenefitSummary(r *blockReader) string {
	x, err := r.number("interest_sensitive_whole_life.death_benefit_fund_factor")
	if errors.Is(err, errVaries) {
		return "Option from the in-force file · at least a multiple of the fund that varies by policy"
	}
	if err != nil || x == 0 {
		x = 1
	}
	return "Option from the in-force file · at least " + timesWord(x) + " × the fund"
}

// iswlSurrenderSummary: the charge's years, and the MVA.
func iswlSurrenderSummary(r *blockReader) string {
	const p = "interest_sensitive_whole_life."
	var parts []string
	switch xs, err := r.vector(p + "surrender_charge_by_policy_year"); {
	case errors.Is(err, errVaries):
		parts = append(parts, "Charge varies by policy")
	case len(xs) > 0 && !allZeros(xs):
		parts = append(parts, "Charge for "+strconv.Itoa(len(xs))+" policy years")
	default:
		parts = append(parts, "No charge by policy year")
	}
	if t := r.text(p + "surrender_charge_per_1000.table"); t != "" {
		parts = append(parts, "per 1,000 from "+fileName(t))
	}
	if r.values[p+"market_value_adjustment"] != nil {
		parts = append(parts, "MVA")
	}
	return strings.Join(parts, " · ")
}

// iswlExcessSummary: what interest above the guaranteed rate does.
func iswlExcessSummary(r *blockReader) string {
	if r.choiceOr("interest_sensitive_whole_life.increase", "") == "credited_to_fund" {
		return "Credited to the fund"
	}
	return "Buys paid-up additions"
}

// describeLifeFeatures is a life product's Product features read-back:
// the face and maturity, the cash values, what a policy that stops paying
// takes (describeStops), and the limited death benefit.
func describeLifeFeatures(req describeRequest) described {
	out := described{Errors: []describeError{}}
	vals, _ := req.Value.(map[string]any)
	if vals == nil {
		vals = map[string]any{}
	}
	r := &blockReader{values: vals, product: req.Product}
	face := "Each policy pays its in-force face amount on death"
	if vals["death_benefit"] != nil {
		face = "Each policy's face amount changes over time, as set above"
	}
	if r.takes("maturity_age") {
		switch x, err := r.number("maturity_age"); {
		case errors.Is(err, errVaries):
			face += ", maturing at an age that varies by policy"
		case err == nil && x > 0:
			face += ", maturing at " + strconv.FormatFloat(x, 'f', -1, 64)
		default:
			face += ", running to the end of the mortality table"
		}
	}
	words := []string{face + "."}
	// The cash values and the limited death benefit have rows of their own
	// with their own summaries: their words are not said again here, only
	// the loader's errors.
	if vals["cash_values"] != nil {
		f, _ := fieldByKey("cash_values")
		out.Errors = append(out.Errors, describeCashValues(f, req.Product, vals["cash_values"], "cash_values").Errors...)
	}
	if r.takes("eti_election") {
		f, _ := fieldByKey("eti_election")
		d := describeStops(f, req.Product, vals["eti_election"], vals, "eti_election")
		out.Errors = append(out.Errors, d.Errors...)
		if d.Text != "" {
			words = append(words, d.Text)
		}
	}
	out.Errors = append(out.Errors, r.errs...)
	out.Text = strings.Join(words, " ")
	return out
}
