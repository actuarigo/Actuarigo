package gui

// The schema the page builds its forms from, on top of the field table:
// every field gets a plain name, the feature (toggle) that owns it, the
// field it depends on, and, for the parts of a decrement (mortality,
// lapse, paid-up lapse, COI), the composite it belongs to and its role
// there (how a decrement is edited, not where it sits: the product's
// layout places it, layout.go). They are filled by rules (placeField), so a
// key that arrives from another branch gets them without a hand edit; a
// field can still set any of them itself.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
)

// Composite roles: the parts of a decrement the decrement editor shows.
const (
	roleBase     = "base"     // the rates: a table or a vector by policy year
	roleScale    = "scale"    // × the rates
	roleAdditive = "additive" // added to the rate after the scale
	roleShape    = "shape"    // everything else that changes the rates' shape
)

// fieldPart names one part of a field's widget that the form draws with a
// name and help of its own (a kindRate field's floor).
type fieldPart struct {
	Name string `json:"name"`
	Help string `json:"help"`
}

// dependsOn is a field shown only while another field (a key of the same
// document) has one of the values.
type dependsOn struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
	// Keep writes the field's value whatever the other field's value: the
	// page shows it only with one of Values, but the loader takes it with
	// any, and a record may need it.
	Keep bool `json:"keep,omitempty"`
}

// suffixIs reports whether a dotted key is, or ends with, one of the names.
func suffixIs(key string, names ...string) bool {
	for _, n := range names {
		if key == n || strings.HasSuffix(key, "."+n) {
			return true
		}
	}
	return false
}

// compositeFor gives a key's decrement and role, or "" when it is not part
// of one.
func compositeFor(key string) (composite, role string) {
	switch key {
	case "mortality.table":
		return "mortality", roleBase
	case "mortality.scalar":
		return "mortality", roleScale
	case "mortality.additive":
		return "mortality", roleAdditive
	case "mortality.rated_age_grade_off.start_age", "mortality.rated_age_grade_off.end_age", "mortality.monthly_conversion", "mortality.improvement", "post_level_term.deterioration_effectiveness",
		"post_level_term.deterioration_method", "post_level_term.flat_multiple", "post_level_term.excess_lapse_reference":
		return "mortality", roleShape
	case "lapse_by_policy_year", "lapse.rates_by_policy_year":
		return "lapse", roleBase
	case "lapse_scalar", "lapse.scalar":
		return "lapse", roleScale
	case "lapse_additive", "lapse.additive":
		return "lapse", roleAdditive
	case "lapse.dynamic":
		return "", "" // last in Lapse, after the paid-up surrenders: a block of its own
	case "lapse.rates_table":
		return "", "" // the rates from a file, in place of the base: a field of its own
	case "lapse_monthly_conversion", "lapse_skew_by_policy_year", "dynamic_lapse",
		"post_level_term.shock_lapse_per_jump_ratio", "post_level_term.shock_lapse_max", "post_level_term.jump_ratio_lapse",
		"post_level_term.shock_lapse_by_jump_ratio", "post_level_term.shock_lapse_basis":
		return "lapse", roleShape
	case "paid_up_lapse_by_policy_year", "paid_up_lapse.rates_by_policy_year":
		return "paid_up_lapse", roleBase
	case "paid_up_lapse_scalar", "paid_up_lapse.scalar":
		return "paid_up_lapse", roleScale
	case "paid_up_lapse_additive", "paid_up_lapse.additive":
		return "paid_up_lapse", roleAdditive
	}
	switch {
	case strings.HasPrefix(key, "lapse."):
		return "lapse", roleShape
	case suffixIs(key, "lapse_when_guaranteed_zero_av_by_policy_year", "lapse_scalar_while_guaranteed"):
		return "lapse", roleShape
	case strings.HasSuffix(key, ".coi.table") && !strings.Contains(key, "[]"):
		return strings.TrimSuffix(key, ".table"), roleBase
	case strings.HasSuffix(key, ".coi.scalar"):
		return strings.TrimSuffix(key, ".scalar"), roleScale
	case strings.HasSuffix(key, ".coi.additive"):
		return strings.TrimSuffix(key, ".additive"), roleAdditive
	}
	return "", ""
}

// feature is an optional capability a product can switch on: a toggle on
// the form that owns its keys. Off means gone and zero: the keys take None
// (a key not in None is left out of the file).
type feature struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// Keys are the blocks and keys the feature owns (a field is the
	// feature's when its key is one of them or under one).
	Keys []string `json:"keys"`
	// None are the values its keys take when it is off, by key; a key
	// missing here is left out of the file.
	None map[string]any `json:"none,omitempty"`
	// List features (riders, secondary guarantees) are toggled in Riders and
	// guarantees, and switching one off asks first: it removes the items.
	List bool `json:"list,omitempty"`
	// Page is where the feature lives when it is not on the assumption form
	// (new business: Projections › Settings).
	Page string `json:"page,omitempty"`
	// Products take the feature: filled from the feature table.
	Products []string `json:"products,omitempty"`
	// Fields are the in-force fields read only while the feature is on
	// (projection.FieldKeys under a key it owns), in catalogue order:
	// filled from the feature table.
	Fields []string `json:"fields,omitempty"`
	// Home is the section whose toggle switches the feature, when not the
	// section of its first field on the page (post-level term: Premiums).
	Home string `json:"home,omitempty"`
	// Pick: the feature is switched by its checklist entry (chargebacks),
	// not a toggle of its own.
	Pick string `json:"pick,omitempty"`
	// All: the feature is on only while every one of these keys holds a
	// value, not any of its keys (an asset class's balloon extension: the
	// engine's off unless trigger, share and months are all given), or
	// since it was switched on on the page.
	All []string `json:"all,omitempty"`
	// KeepsOn: a sensitivity cannot switch the feature off over a file that
	// has it on (the loader takes no blank block of its keys, and a merge
	// cannot remove one), with why; its switch's Off is not offered there
	// (SN3a: an asset class's balloon extension).
	KeepsOn string `json:"keeps_on,omitempty"`
}

// features is the feature registry.
var features = []feature{
	{Name: "post_level_term", Label: "Post-level term", Keys: []string{"post_level_term"}, Home: "Premiums",
		Description: "Annual renewable term after the level period, with a shock lapse at the premium jump and the mortality deterioration of the select lives who stay."},
	{Name: "premium_bonus", Label: "Premium bonus", Keys: []string{"premium.bonus_by_policy_year"},
		Description: "A share of each premium credited to the account value on top of the premium, by policy year."},
	{Name: "front_end_load", Label: "Front-end load", Keys: []string{"premium.front_end_load_by_policy_year"},
		Description: "A share of each premium kept by the company before it reaches the account value, by policy year."},
	{Name: "improvement", Label: "Mortality improvement", Keys: []string{"mortality.improvement"},
		None:        map[string]any{"mortality.improvement": map[string]any{"rate": 0.0, "type": "generational", "base_year": 2015}},
		Description: "Mortality improving by a flat rate or a scale by attained age and calendar year."},
	{Name: "skew", Label: "Shock lapse at an anniversary", Keys: []string{"lapse.skew_by_policy_year"},
		None:        map[string]any{"lapse.skew_by_policy_year": []any{}},
		Description: "A share of a policy year's lapses (surrenders) falls in its first month, at the anniversary: the year's rate is unchanged."},
	{Name: "dynamic_lapse", Label: "Dynamic lapse", Keys: []string{"lapse.dynamic"},
		Description: "Surrenders rise when the credited rate falls below a market rate."},
	{Name: "cash_values", Label: "Cash values", Keys: []string{"cash_values"},
		Description: "What a lapse is paid, and what reduced paid-up buys, other than the nonforfeiture minimum."},
	{Name: "death_benefit_options", Label: "Face amount over time", Keys: []string{"death_benefit"},
		Description: "How the face changes: growth at the record's face growth rate, or a face schedule by policy year (decreasing term)."},
	{Name: "mva", Label: "Market value adjustment", Keys: []string{"account_value.contract.market_value_adjustment",
		"interest_sensitive_whole_life.market_value_adjustment", "fixed_indexed_annuity.contract.market_value_adjustment"},
		Description: "Adjusts the value paid for the gap between the contract’s reference rate and the market rate today."},
	{Name: "minimum_cash_value", Label: "Minimum cash value", Keys: []string{"account_value.contract.minimum_cash_value", "fixed_indexed_annuity.contract.minimum_cash_value"},
		None: map[string]any{
			"account_value.contract.minimum_cash_value.premium_pct": 0.0, "account_value.contract.minimum_cash_value.rate": 0.0, "account_value.contract.minimum_cash_value.annual_fee": 0.0,
			"fixed_indexed_annuity.contract.minimum_cash_value.premium_pct": 0.0, "fixed_indexed_annuity.contract.minimum_cash_value.rate": 0.0, "fixed_indexed_annuity.contract.minimum_cash_value.annual_fee": 0.0,
		},
		Description: "A guaranteed minimum cash value: a share of premiums accumulated at a rate, less a fee."},
	{Name: "partial_withdrawals", Label: "Partial withdrawals", Keys: []string{
		"account_value.contract.partial_withdrawal_by_policy_year", "account_value.contract.partial_withdrawal_table",
		"fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year", "fixed_indexed_annuity.contract.partial_withdrawal_table",
		"universal_life.partial_withdrawal_by_policy_year", "universal_life.partial_withdrawal_table",
		"indexed_universal_life.partial_withdrawal_by_policy_year", "indexed_universal_life.partial_withdrawal_table"},
		None: map[string]any{
			"account_value.contract.partial_withdrawal_by_policy_year":         []any{},
			"fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year": []any{},
			"universal_life.partial_withdrawal_by_policy_year":                 []any{},
			"indexed_universal_life.partial_withdrawal_by_policy_year":         []any{},
		},
		Description: "Withdrawals the policyholder takes from the account value each policy year, as a share of it, typed or from a table."},
	{Name: "glwb", Label: "GLWB rider", Keys: []string{"account_value.contract.glwb", "fixed_indexed_annuity.contract.glwb"},
		Description: "A guaranteed lifetime withdrawal benefit: withdrawals from a benefit base for life, paid by the company once the account value is exhausted."},
	{Name: "secondary_guarantees", Label: "Secondary guarantees", List: true,
		Keys: []string{"universal_life.secondary_guarantees", "universal_life.test_frequency", "universal_life.zero_av_charges", "universal_life.deficit_interest_rate",
			"indexed_universal_life.secondary_guarantees", "indexed_universal_life.test_frequency", "indexed_universal_life.zero_av_charges", "indexed_universal_life.deficit_interest_rate",
			"lapse.when_guaranteed_zero_av_by_policy_year", "lapse.scalar_while_guaranteed"},
		Description: "No-lapse guarantees: a policy whose account value is exhausted stays in force while a guarantee passes its test."},
	{Name: "premium_load_at_target", Label: "Premium load at target", Keys: []string{
		"universal_life.charges.premium_load_up_to_target_by_policy_year", "universal_life.charges.premium_load_excess_by_policy_year",
		"indexed_universal_life.charges.premium_load_up_to_target_by_policy_year", "indexed_universal_life.charges.premium_load_excess_by_policy_year"},
		Description: "The premium load split at the record's target premium, as an alternative to the single load: one rate on the premiums paid in the policy year up to the target, another above it. Leave the single load empty while this is on."},
	{Name: limitedKey, Label: "Limited death benefit", Keys: []string{limitedKey}, Description: limitedDescription},
	{Name: "dividends", Label: "Dividends and bonuses", Keys: []string{"dividends"},
		Description: "A participating line: a dividend scale with dividend options, or reversionary (with-profits) bonuses attached to the sum assured."},
	{Name: "dividend_interest_adjustment", Label: "Dividends follow interest rates", Keys: []string{"dividends.interest_adjustment"},
		Description: "Adds (dividend rate − scale rate) × the interest base to each dividend, so dividends fall when rates fall. Leave off to keep the scale fixed in every scenario."},
	{Name: "survival_benefits", Label: "Survival benefits", Keys: []string{"endowment.survival_benefits", "endowment.face_after_survival_benefit"},
		None:        map[string]any{"endowment.survival_benefits": []any{}, "endowment.face_after_survival_benefit": "unchanged"},
		Description: "Money-back benefits paid during the term to the policies in force, each at the end of its policy year, as a share of face."},
	{Name: "riders", Label: "Riders", Keys: []string{"riders"}, List: true,
		Description: "Benefits a record attaches by name: accidental death, term on the insured or a second life, claim cost riders (waiver of premium) and accelerated critical illness."},
	{Name: "policy_loans", Label: "Policy loans", Keys: []string{"policy_loans"},
		Description: "The loans policies hold at the valuation date: the rate they grow at, what the collateral earns, and what happens when a loan reaches the cash value. No new loans are taken."},
	{Name: "commissions_on_av", Label: "Commission on account value", Keys: []string{"commissions.upfront_pct_of_av", "commissions.trail_pct_of_av_by_policy_year"}, Pick: "on_av",
		Description: "A commission on the account value: an upfront share in policy year 1 and a trail by policy year."},
	{Name: "chargebacks", Label: "Commission chargebacks", Keys: []string{"commissions.chargebacks"}, Pick: "chargebacks",
		Description: "A share of the commission paid back to the company on an early death or lapse."},
}

// Feature is one entry of the feature registry as the drift checks read it
// (internal/drift, "off == absent"): its name, the keys it owns and the
// values they take when it is off (a key not in None is left out).
type Feature struct {
	Name string
	Keys []string
	None map[string]any
}

// Features lists the feature registry, for the drift checks.
func Features() []Feature {
	out := make([]Feature, len(features))
	for i, f := range features {
		out[i] = Feature{Name: f.Name, Keys: slices.Clone(f.Keys), None: maps.Clone(f.None)}
	}
	return out
}

// featureOf is the feature that owns a key: the one with the longest key
// it is, or is under; "" for a field that is always on.
func featureOf(key string) string {
	best, bestLen := "", 0
	for _, f := range features {
		for _, k := range f.Keys {
			if (key == k || strings.HasPrefix(key, k+".")) && len(k) > bestLen {
				best, bestLen = f.Name, len(k)
			}
		}
	}
	return best
}

// dependsFor is the field a key's field depends on, or nil.
func dependsFor(f assumptionField) *dependsOn {
	key := f.Key
	switch {
	case f.Method != "":
		return &dependsOn{Key: "dividends.method", Values: []string{f.Method}}
	case key == "premium.pct_of" || key == "premium.pct_by_policy_year":
		return &dependsOn{Key: "premium.type", Values: []string{"fixed_pct"}}
	case key == "interest_sensitive_whole_life.pua_purchase_rate.table":
		// With credited_to_fund it is still the cash value table's default,
		// for the increased sum assured a record already holds.
		return &dependsOn{Key: "interest_sensitive_whole_life.increase", Values: []string{"paid_up_additions"}, Keep: true}
	case strings.HasSuffix(key, ".deficit_interest_rate"):
		return &dependsOn{Key: strings.TrimSuffix(key, "deficit_interest_rate") + "zero_av_charges", Values: []string{"deficit"}}
	}
	return nil
}

// plainName is a field's name on the page: its label without the product
// it belonged to, and the decrement roles in the vocabulary of the page.
func plainName(f assumptionField) string {
	switch f.Role {
	case roleScale:
		return "Scale"
	case roleAdditive:
		return "Addition to the rate"
	}
	name := f.Label
	for _, p := range []string{" (UL)", " (IUL)", " (FDA)", " (FIA)"} {
		name = strings.ReplaceAll(name, p, "")
	}
	return name
}

// productNames are names a field takes for some products: a deferred
// annuity's lapse rates are its surrender rates (a payout annuity has no
// lapses; universal life, IUL and ISWL keep lapse).
func productNames(f assumptionField) map[string]string {
	if f.Composite == "lapse" && f.Role == roleBase {
		return map[string]string{"fda": "Surrender rates by policy year", "fia": "Surrender rates by policy year"}
	}
	return nil
}

// placeField fills a field's schema from the rules, keeping what the field
// sets itself.
func placeField(f *assumptionField) {
	if f.Section == "" || !slices.Contains(Sections, f.Section) {
		f.Section = sectionFor(f.Key) // the fallback's (layout_fallback.go)
	}
	if f.Composite == "" {
		f.Composite, f.Role = compositeFor(f.Key)
	}
	if f.Feature == "" {
		f.Feature = featureOf(f.Key)
	}
	if f.DependsOn == nil {
		f.DependsOn = dependsFor(*f)
	}
	if f.Name == "" {
		f.Name = plainName(*f)
	}
	if f.Names == nil {
		f.Names = productNames(*f)
	}
	if f.Block == "" {
		f.Block = blockFor(f.Key) // the fallback's
	}
	if f.Pick == "" {
		f.Pick = pickOf(f.Key)
	}
	if f.Role == roleAdditive {
		switch f.Composite {
		case "mortality":
			f.Unit, f.Help = "annual q", additiveHelp+" 0.0005 is 0.5 per 1,000, e.g. excess deaths."
		case "lapse", "paid_up_lapse":
			f.Unit, f.Help = "annual lapse rate", "Added after the rates and scale; not scaled. 0.01 is 1% a year."
		default:
			f.Unit, f.Help = "annual, per 1 of NAR", additiveHelp+" 0.0005 is 0.5 per 1,000 of net amount at risk."
		}
	}
	f.Rate, f.Share = rateUnit(f.Unit)
}

// rateUnit says from a field's unit whether its value is a rate or a
// share (typed as a decimal, 0.1 is 10%, with its percent echo), and
// whether it is a share (a value above 1 gets a hint): "annual" and the
// annual rates ("annual q", "annual lapse rate", "annual, per 1 of NAR",
// "annual, share of book value", "annual, over the curve"), "rate", and
// every "share of ..." / "share ceded". Amounts ("annual, per 1,000 of
// NAR", "per year"), multiples ("× table") and counts are not.
func rateUnit(unit string) (rate, share bool) {
	switch {
	case strings.HasPrefix(unit, "share"):
		return true, true
	case unit == "rate":
		return true, false
	case unit == "annual" || strings.HasPrefix(unit, "annual ") || strings.HasPrefix(unit, "annual,"):
		if strings.Contains(unit, "1,000") {
			return false, false
		}
		return true, strings.Contains(unit, "share")
	}
	return false, false
}

// blockKinds are the composite kinds: a Varying block of keys the page
// draws with a widget of its own, as a block (its name above, its rows
// under it). Each has a widget registered in the browser
// (TestBlockKindsHaveWidgets).
var blockKinds = map[string]bool{kindVCrediting: true, kindVMVA: true, kindVDynamicLapse: true, kindVImprove: true,
	kindVART: true, kindVCashValue: true, kindVDeathBenefit: true, kindVLimitedDeathBenefit: true, kindVAgeBands: true}

// markBlocks sets the block flag on the fields drawn as a block of their
// own: a composite kind, a list or block of items. Their items' fields
// too.
func markBlocks(fields []assumptionField) {
	for i := range fields {
		f := &fields[i]
		f.IsBlock = blockKinds[f.Kind] || len(f.Item) > 0
		markBlocks(f.Item)
	}
}

// additiveHelp is the help of every Addition to the rate.
const additiveHelp = "Added after the table, scale and improvement; not improved."

// pick is an entry of the Expenses and commissions checklist: a kind of
// expense or commission. The product page draws the expenses in use as a
// table and the commissions as one schedule (commissions.go); overrides
// mode and a search draw the list as tick boxes, a kind's fields shown only
// while it is ticked. A kind is in use (ticked) on open when any of its
// fields holds a value other than the default; removing it (unticking)
// puts them back to the default.
type pick struct {
	ID    string   `json:"id"`
	List  string   `json:"list"`  // expenses or commissions
	Group string   `json:"group"` // the group it is under: At issue, Annual, ...
	Label string   `json:"label"`
	Keys  []string `json:"keys,omitempty"`
	// Per is an expense's unit in words, after its amount ("$60 per year")
	// or its share ("0.02 of each premium (2%)").
	Per string `json:"per,omitempty"`
	// Feature: the box switches a feature (its fields drawn as a block of
	// their own while on) instead of keys.
	Feature string `json:"feature,omitempty"`
	// With: the box is offered only once one of these is ticked (expense
	// inflation applies to per-policy amounts): the expenses table's Grows
	// with inflation column.
	With []string `json:"with,omitempty"`
	// NotFor: products the kind does not apply to (per 1,000 of face: the
	// annuities); offered for them only when it holds a value.
	NotFor []string `json:"not_for,omitempty"`
}

// picks is the checklist, in the page's order.
var picks = []pick{
	{ID: "acq_per_policy", List: "expenses", Group: "Acquisition", Label: "Per policy", Per: "per policy", Keys: []string{"expenses.acquisition.per_policy"}},
	{ID: "acq_per_1000_face", List: "expenses", Group: "Acquisition", Label: "Per 1,000 of face", Per: "per 1,000 of face", Keys: []string{"expenses.acquisition.per_1000_face"},
		NotFor: []string{projection.ProductSPIA, projection.ProductFDA, projection.ProductFIA}},
	{ID: "acq_pct_of_first_year_premium", List: "expenses", Group: "Acquisition", Label: "Share of first-year premium", Per: "of first-year premium", Keys: []string{"expenses.acquisition.pct_of_first_year_premium"}},
	{ID: "per_policy", List: "expenses", Group: "Each year", Label: "Per policy per year", Per: "per year", Keys: []string{"expenses.per_policy_annual"}},
	{ID: "pct_of_premium", List: "expenses", Group: "Each year", Label: "Share of each premium", Per: "of each premium", Keys: []string{"expenses.pct_of_premium"}},
	{ID: "pct_of_av", List: "expenses", Group: "Each year", Label: "Share of account value per year", Per: "of account value per year", Keys: []string{"expenses.pct_of_av"}},
	{ID: "premium_tax", List: "expenses", Group: "Each year", Label: "Premium tax", Per: "of each premium", Keys: []string{"expenses.premium_tax"}},
	{ID: "inflation", List: "expenses", Group: "Inflation", Label: "Expense inflation", Per: "per year", Keys: []string{"expenses.inflation"}, With: []string{"per_policy", "acq_per_policy"}},
	{ID: "upfront", List: "commissions", Label: "Upfront % of premium", Keys: []string{"commissions.upfront_pct_of_premium"}},
	{ID: "trail", List: "commissions", Label: "Trail % of premium by policy year", Keys: []string{"commissions.trail_pct_of_premium_by_policy_year"}},
	{ID: "on_av", List: "commissions", Label: "% of account value (upfront, trail)", Keys: []string{"commissions.upfront_pct_of_av", "commissions.trail_pct_of_av_by_policy_year"}},
	{ID: "up_to_target", List: "commissions", Label: "On premium up to target, by policy year",
		Keys: []string{"universal_life.commissions_on_premium.up_to_target_by_policy_year", "indexed_universal_life.commissions_on_premium.up_to_target_by_policy_year"}},
	{ID: "excess", List: "commissions", Label: "On premium above target, by policy year",
		Keys: []string{"universal_life.commissions_on_premium.excess_by_policy_year", "indexed_universal_life.commissions_on_premium.excess_by_policy_year"}},
	{ID: "chargebacks", List: "commissions", Label: "Chargebacks", Feature: "chargebacks"},
}

// pickOf is the checklist entry a key is shown by, or "".
func pickOf(key string) string {
	for _, p := range picks {
		if slices.Contains(p.Keys, key) {
			return p.ID
		}
	}
	return ""
}

// checkSchema reports what the schema rules leave inconsistent: a section
// not on the kind's list (sections), a feature not in the registry, a
// composite without exactly one base, a dependency on a key the document
// does not have.
func checkSchema(fields []assumptionField, sections []string) []error {
	var errs []error
	keys := map[string]bool{}
	for _, f := range fields {
		keys[f.Key] = true
	}
	bases := map[string]int{}
	for _, f := range fields {
		if !slices.Contains(sections, f.Section) {
			errs = append(errs, fmt.Errorf("%s: section %q is not one of %v", f.Key, f.Section, sections))
		}
		if f.Feature != "" && !slices.ContainsFunc(features, func(x feature) bool { return x.Name == f.Feature }) && !slices.ContainsFunc(classFeatures, func(x feature) bool { return x.Name == f.Feature }) {
			errs = append(errs, fmt.Errorf("%s: feature %q is not in the registry", f.Key, f.Feature))
		}
		if f.Composite != "" {
			if !slices.Contains([]string{roleBase, roleScale, roleAdditive, roleShape}, f.Role) {
				errs = append(errs, fmt.Errorf("%s: role %q", f.Key, f.Role))
			}
			if f.Role == roleBase {
				bases[f.Composite]++
			} else if _, ok := bases[f.Composite]; !ok {
				bases[f.Composite] += 0
			}
		}
		if f.DependsOn != nil && !keys[f.DependsOn.Key] {
			errs = append(errs, fmt.Errorf("%s depends on %s, which is not a field", f.Key, f.DependsOn.Key))
		}
	}
	for c, n := range bases {
		if n != 1 {
			errs = append(errs, fmt.Errorf("composite %s has %d base fields, want 1", c, n))
		}
	}
	return errs
}

func init() {
	for i := range assumptionFields {
		placeField(&assumptionFields[i])
	}
	orderFields(assumptionFields)
	for i := range features {
		var products []string
		for _, k := range features[i].Keys {
			for _, p := range productsTaking(fieldBlock(k)) {
				if !slices.Contains(products, p) {
					products = append(products, p)
				}
			}
		}
		features[i].Products = products
		features[i].Fields = featureFields(features[i].Name)
	}
}

// featureFields are the in-force fields read under a key the feature owns
// (projection.FieldKeys, featureOf), in catalogue order.
func featureFields(name string) []string {
	var out []string
	for _, c := range projection.InforceCatalogue().Fields {
		if slices.ContainsFunc(projection.FieldKeys(c.Name), func(k string) bool { return featureOf(k) == name }) {
			out = append(out, c.Name)
		}
	}
	return out
}
