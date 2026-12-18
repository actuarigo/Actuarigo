package gui

// The Premiums block (SPEC_V6), under Contractual terms: where the premium
// comes from (premium.type: each policy's premium in the in-force file, a
// rate per 1,000 of face, or a share of face or account value) with only
// the chosen source's inputs, the in-force file's premium mode and
// premium-paying years read only, the premium change by policy year as a
// switch, an account value product's premium bonus and front-end load as
// switches, and the block's read-back (describePremium), built through the
// loader (assumptions.ReadPremium). The modal factors are not drawn (an
// earlier decision): a file setting them keeps them, listed under "Also set
// in the file". The widgets are web/premiums.js.

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The premium block's keys.
const (
	premiumTypeKey  = "premium.type"
	premiumOfKey    = "premium.pct_of"
	premiumPctKey   = "premium.pct_by_policy_year"
	premiumTableKey = "premium.rate_table"
	premiumFeeKey   = "premium.policy_fee_annual"
	premiumModalKey = "premium.modal_factors"
	premiumScaleKey = "premium.scale_by_policy_year"
	premiumBonusKey = "premium.bonus_by_policy_year"
	premiumLoadKey  = "premium.front_end_load_by_policy_year"
	premiumModeKey  = "premium.mode"

	// premiumsPaidField is the in-force field of the premiums paid to date.
	premiumsPaidField = "premiums_paid"
)

// premiumBlockKeys are the keys the block's read-back reads, in the
// loader's order.
var premiumBlockKeys = []string{premiumTypeKey, premiumOfKey, premiumPctKey, premiumTableKey, premiumFeeKey, premiumModalKey,
	premiumScaleKey, premiumBonusKey, premiumLoadKey, premiumModeKey}

// The deferred annuities' premium type keys (a pick on Premiums,
// layout_fda.go and layout_fia.go): the read-back says single or flexible
// from them.
var deferredPremiumTypeKeys = []string{"account_value.premium_type", "fixed_indexed_annuity.premium_type"}

// premiumSources are premium.type's options in the page's words, the rate
// per 1,000 only for a product taking a rate table.
func premiumSources(product string) []choiceItem {
	out := []choiceItem{{Value: string(assumptions.FixedAmount), Label: "Each policy's premium in the in-force file",
		Description: "Each policy pays the premium its record gives, on each due date."}}
	if productTakes(premiumTableKey, product) {
		out = append(out, choiceItem{Value: string(assumptions.RatePer1000), Label: "A rate per 1,000 of face",
			Description: "The annual premium is a rate per 1,000 of the face at issue, by issue age and policy year, plus a policy fee."})
	}
	return append(out, choiceItem{Value: string(assumptions.FixedPct), Label: premiumShareLabel(product),
		Description: "The annual premium is a share of the " + strings.ToLower(strings.TrimPrefix(premiumShareLabel(product), "A share of ")) + ", by policy year."})
}

// premiumBases are premium.pct_of's options for a product: the face where
// its policies have one, the account value where the loader takes it (an
// account value product but interest-sensitive whole life, a fixed-premium
// contract).
func premiumBases(product string) []choiceItem {
	var out []choiceItem
	if takesFace(product) {
		out = append(out, choiceItem{Value: string(assumptions.PctOfFace), Label: "Face"})
	}
	if takesAVBase(product) {
		out = append(out, choiceItem{Value: string(assumptions.PctOfAccountValue), Label: "Account value"})
	}
	return out
}

// premiumShareLabel is the share option's label: of face, of account value,
// or of either.
func premiumShareLabel(product string) string {
	switch face, av := takesFace(product), takesAVBase(product); {
	case face && av:
		return "A share of face or account value"
	case av:
		return "A share of account value"
	}
	return "A share of face"
}

// takesFace reports whether a product's policies have a face; takesAVBase
// whether its premium may be a share of the account value.
func takesFace(product string) bool { return projection.ProductTakes(product, "face") }

func takesAVBase(product string) bool {
	return projection.ProductTakesAccountValue(product) && !productTakes("interest_sensitive_whole_life.premium_load_by_policy_year", product)
}

// premiumModeOptions are premium.mode's options in the page's words: the
// four modes, and single on a deferred annuity.
func premiumModeOptions(product string) []choiceItem {
	out := []choiceItem{{Value: "annual", Label: "Annual"}, {Value: "semiannual", Label: "Semiannual"}, {Value: "quarterly", Label: "Quarterly"}, {Value: "monthly", Label: "Monthly"}}
	if deferred(product) {
		out = append(out, choiceItem{Value: "single", Label: "Single"})
	}
	return out
}

// deferred reports whether a product is a deferred annuity (FDA, FIA),
// whose premium type is single or flexible.
func deferred(product string) bool {
	return product == projection.ProductFDA || product == projection.ProductFIA
}

// ulLike reports whether a product's premium is UL's planned premium
// (UL, IUL): its share of policies paying and its paying period to an age.
func ulLike(product string) bool {
	return product == projection.ProductUL || product == projection.ProductIUL
}

// prefixOf is a UL-like product's block prefix.
func prefixOf(product string) string {
	if product == projection.ProductIUL {
		return iulPrefix
	}
	return ulPrefix
}

// premiumsSection is every product's Premiums page (UI01_4e, composed
// from UL's, UI01_2; mockups ul_premiums_page_v4, wl_premiums_page,
// fia_premiums_page): the premium type (a deferred annuity's single or
// flexible) or where the premium comes from (premium.type), the scheduled
// premium (a source field: In-force modal_premium, Value a share), its
// mode (the choice source field: premium.mode, absent the in-force
// premium_mode), the premium-paying years (the in-force pay_years; UL's
// and IUL's paying period), the multiple by policy year (a grid, no
// switch: empty leaves premium.scale_by_policy_year out), the premium tax;
// on UL and IUL the Premium paid block (premiumPaidRows: the formula, the
// multiple and the share of policies paying) in its place; the bonus and
// load; the page's read-back.
func premiumsSection(product string) []layoutBlock {
	var out []layoutBlock
	flexible := (*shownWhen)(nil)
	switch {
	case deferred(product):
		t := deferredPremiumType(product)
		flexible = valueIs(t, "flexible")
		// A single premium is a new-sales input (Policies › New sales), not
		// an in-force one; the premiums paid to date are on Current
		// balances (CB1). Flexible: then the scheduled premium (future
		// deposits) and its mode, below.
		items := []layoutItem{field(t).label("Premium type").options(choiceItem{Value: "single", Label: "Single"}, choiceItem{Value: "flexible", Label: "Flexible"}).pick()}
		out = append(out, layoutBlock{Heading: "Premium type", Items: items})
	case product == projection.ProductUL:
		out = append(out, layoutBlock{Heading: "Premium type", Items: []layoutItem{premiumTypeItem(product)}})
	default:
		items := []layoutItem{premiumTypeItem(product)}
		if productTakes(premiumTableKey, product) {
			rate := valueIs(premiumTypeKey, string(assumptions.RatePer1000))
			items = append(items,
				field(premiumTableKey).label("Annual rates per 1,000").tablePage("rate_table").when(rate),
				field(premiumFeeKey).label("Annual policy fee").when(rate))
		}
		out = append(out, layoutBlock{Heading: "Premium", Items: items})
	}
	on := func(it layoutItem) layoutItem {
		if flexible != nil {
			return it.when(flexible)
		}
		return it
	}
	draws := []string{premiumOfKey}
	if deferred(product) {
		draws = append(draws, premiumTypeKey) // the scheduled premium's source is the type: In-force, or a share of the account value
	}
	premium := on(field(premiumPctKey).label("Scheduled premium").rows(widgetScheduledPremium, draws...))
	if productTakes(premiumTableKey, product) && !deferred(product) {
		premium = premium.when(valueIs(premiumTypeKey, string(assumptions.FixedAmount)+"|"+string(assumptions.FixedPct))) // a rate per 1,000 is the table's
	}
	sched := []layoutItem{
		premium,
		field(premiumOfKey).label("Share of").options(premiumBases(product)...),
	}
	// The premiums paid to date, each policy's own, are on Current
	// balances (CB1, balances.go).
	if deferred(product) {
		sched = append(sched, field(premiumTypeKey).options(premiumSources(product)...)) // drawn by the scheduled premium
	}
	sched = append(sched,
		on(field(premiumModeKey).label("Mode").options(premiumModeOptions(product)...).unitAs("mode")))
	if ulLike(product) {
		sched = append(sched, field(prefixOf(product)+"premium_stop_age").label("Paying period").rows(widgetPayingPeriod))
	} else {
		sched = append(sched, on(inforceSource("pay_years", "Premium-paying years", "years")))
	}
	scale := field(premiumScaleKey).label("Change to the scheduled premium, by policy year").column("× scheduled premium").varied().
		help("A multiple of every paying policy's scheduled premium in each policy year, for a planned premium that changes (for example 0.5 from year 11). Blank: no change.")
	switch {
	case productTakes("post_level_term.art_premium_per_1000", product):
		scale = scale.when(switchOff("post_level_term")) // post-level term's premiums are a pattern of their own
	case flexible != nil:
		scale = scale.when(flexible)
	}
	tax := field("expenses.premium_tax").unpicked().varied()
	if !ulLike(product) {
		sched = append(sched, scale) // UL's and IUL's is under Premium paid
	}
	if deferred(product) {
		// A deferred annuity's tax is on every premium, single ones too:
		// under the premium type, so that a single premium's page has no
		// Scheduled premium group holding the tax alone (UI02_4).
		out[0].Items = append(out[0].Items, tax)
	} else {
		sched = append(sched, tax)
	}
	out = append(out, layoutBlock{Heading: "Scheduled premium", Items: sched})
	if ulLike(product) {
		// What is paid of the scheduled premium (PP_1): the change by
		// policy year and the share of policies paying, under the formula.
		// Both stay: commissions and the target premium split read the
		// premium before the share paying (projection/expenses.go).
		out = append(out, premiumPaidRows(product, scale))
	}
	var bonus []layoutItem
	if productTakes(premiumBonusKey, product) {
		bonus = append(bonus, premiumBonusSwitch().label("Premium bonus").quiet())
	}
	if productTakes(premiumLoadKey, product) {
		bonus = append(bonus, premiumLoadSwitch().label("Front-end load").quiet())
	}
	if len(bonus) > 0 {
		out = append(out, layoutBlock{Heading: "Bonus and load", Items: bonus})
	}
	if ulLike(product) {
		p := prefixOf(product)
		return quietAll(append(out, readBackBlock(p+persistencyKey, ulPremiumsKeysOf(p)...)))
	}
	out = append(out, layoutBlock{Heading: "Read-back", Items: []layoutItem{premiumReadBack(product)}})
	if productTakes(premiumTableKey, product) && !deferred(product) {
		// The rate table's full-width page (tablepage.js), a sub-page not
		// listed as a row.
		out = append(out, layoutBlock{Heading: "Annual rates per 1,000", Sub: "rate_table", TableOf: premiumTableKey})
	}
	return quietAll(out)
}

// premiumTypeItem is where the premium comes from (premium.type), a
// pick-one of the product's sources in short words, changing the type
// through the page's choosePremiumType (web/premiums.js).
func premiumTypeItem(product string) layoutItem {
	srcs := premiumSources(product)
	short := map[string]string{string(assumptions.FixedAmount): "In-force file", string(assumptions.RatePer1000): "Rate per 1,000",
		string(assumptions.FixedPct): "S" + strings.TrimPrefix(premiumShareLabel(product), "A s")}
	label := "The premium comes from"
	if product == projection.ProductUL {
		short[string(assumptions.FixedAmount)], short[string(assumptions.FixedPct)] = "Planned premium", "Share of face or AV"
		label = "Premium type"
	}
	for i := range srcs {
		if w, ok := short[srcs[i].Value]; ok {
			srcs[i].Label = w
		}
	}
	return field(premiumTypeKey).label(label).options(srcs...).rows(widgetPremiumType)
}

// premiumBonusSwitch and premiumLoadSwitch are an account value product's
// premium bonus and front-end load, each a switch over a share of each
// premium by policy year.
func premiumBonusSwitch() layoutItem {
	return pageSwitch("premium_bonus", field(premiumBonusKey).label("Bonus by policy year").column("Share of each premium").varied())
}

func premiumLoadSwitch() layoutItem {
	return pageSwitch("front_end_load", field(premiumLoadKey).label("Load by policy year").column("Share of each premium").varied())
}

// premiumReadBack is the block's read-back over the premium keys the
// product takes, and the premiums answer's key where it has one; the
// modal factors, not drawn, are listed under Also set in the file when the
// file sets them.
func premiumReadBack(product string) layoutItem {
	var keys []string
	for _, k := range append(slices.Clone(premiumBlockKeys), append(slices.Clone(deferredPremiumTypeKeys), premiumModeKey, "expenses.premium_tax")...) {
		if productTakes(k, product) {
			keys = append(keys, k)
		}
	}
	it := blockReadBack(premiumTypeKey, keys...)
	if productTakes(premiumModalKey, product) {
		it.Also = []string{premiumModalKey}
	}
	return it
}

// premiumNotOnPage is the modal factors' entry in a layout's NotOnPage,
// for a product taking them.
func premiumNotOnPage(product string) []notOnPage {
	if !productTakes(premiumModalKey, product) {
		return nil
	}
	return []notOnPage{{premiumModalKey, "kept in the file only: the annual premium is split evenly over the due dates unless the file sets them"}}
}

// describePremium is the Premiums block's read-back: value holds the
// block's keys (premiumBlockKeys, and the premiums answer's) as the page
// holds them, by full key; a value that is not such a map is the field's
// own (key's). The keys whose condition does not hold (the rate table
// with a premium from the in-force file) are left out, as a save leaves
// them out.
func describePremium(_ assumptionField, product string, value any, key string) described {
	out := described{Errors: []describeError{}}
	vals, _ := value.(map[string]any)
	if vals == nil || !slices.ContainsFunc(premiumBlockKeys, func(k string) bool { _, ok := vals[k]; return ok }) {
		vals = map[string]any{key: value}
	}
	p, msgs := readPremiumBlock(vals, product)
	if p == nil && len(msgs) == 1 && premiumShareNeeds.MatchString(msgs[0]) {
		// A share with no share given: said in the words, in the page's
		// labels, not as an error under them.
		out.Text = premiumShareWords(msgs[0]) + "."
		return out
	}
	if p != nil {
		out.Text = premiumWords(p, vals, product)
		if t := taxWords(vals, product); t != "" {
			out.Text += " " + t
		}
	}
	out.Errors = errorsAt("premium", msgs)
	return out
}

// premiumFromFile is the read-back's words for each policy's premium from
// the in-force file; premiumNoColumn replaces them while the line's file
// gives no premium column (premiumColumnWords).
const (
	premiumFromFile = "Each policy pays its own premium from the in-force file"
	premiumNoColumn = "No in-force column gives each policy's premium yet, so each policy's premium is 0"
)

// premiumColumnWords is a premium read-back for the line's in-force file:
// while the file maps neither the premium nor the premium by policy year,
// the words say no column gives it (its blank, 0) instead of a premium
// from the file. Text unchanged without a line or a readable summary.
func (s *Server) premiumColumnWords(req describeRequest, text string) string {
	if req.Line == "" || !strings.Contains(text, premiumFromFile) {
		return text
	}
	sum, err := s.summaryFor("", "", req.Line)
	if err != nil || sum == nil || sum.Error != "" {
		return text
	}
	if sum.Mapped["modal_premium"] != nil || sum.Mapped["modal_premium_by_policy_year"] != nil {
		return text
	}
	return strings.Replace(text, premiumFromFile, premiumNoColumn, 1)
}

// readPremiumBlock reads the page's premium keys (premiumBlockKeys, by
// full key, those the product takes and whose condition holds) through
// the loader (assumptions.ReadPremium): the block, or nil and the
// messages of the keys that do not load.
func readPremiumBlock(vals map[string]any, product string) (*assumptions.Premium, []string) {
	var yml strings.Builder
	var msgs []string
	for _, k := range premiumBlockKeys {
		v := vals[k]
		f, ok := fieldByKey(k)
		if v == nil || !ok || !productTakes(k, product) || !depOK(f, vals) {
			continue
		}
		text, err := emitField(f, v, "", "")
		if errors.Is(err, errOmit) {
			continue
		}
		if err != nil {
			msgs = append(msgs, k+": "+uiErr(err))
			continue
		}
		fmt.Fprintf(&yml, "%s:%s\n", strings.TrimPrefix(k, "premium."), text)
	}
	if len(msgs) > 0 {
		return nil, msgs
	}
	if yml.Len() == 0 {
		yml.WriteString("{}\n") // no key set: the block's defaults
	}
	p, err := assumptions.ReadPremium([]byte(yml.String()))
	if err != nil {
		return nil, splitErr(err)
	}
	return p, nil
}

// premiumSingle reports whether the page's premiums answer is a single
// premium (a deferred annuity's premium_type, its default single).
func premiumSingle(vals map[string]any, product string) bool {
	for _, k := range deferredPremiumTypeKeys {
		if productTakes(k, product) {
			v := strings.TrimSpace(fmt.Sprint(vals[k]))
			return vals[k] == nil || v == "" || v == string(assumptions.SinglePremium)
		}
	}
	return false
}

// premiumWords puts a read premium block in words: where the premium comes
// from, how it changes by policy year, then the bonus and load, and when
// premiums are paid.
func premiumWords(p *assumptions.Premium, vals map[string]any, product string) string {
	var parts []string
	single := premiumSingle(vals, product)
	switch {
	case single:
		// In force, a single premium is paid (the premiums paid to date);
		// a new sale's is set on New sales (UI02_3c).
		parts = append(parts, "Each contract pays a single premium at issue: a contract in force has paid it (its premiums paid to date), a new sale pays the single premium set on New sales.")
	case p.Type == assumptions.RatePer1000:
		t := "Each policy pays the annual rate per 1,000 for its issue age and policy year"
		if ts := p.RateTable.Values(); p.RateTable.IsFlat() && len(ts) == 1 && ts[0] != nil && ts[0].Name() != "" {
			t += " (" + fileName(ts[0].Name()) + ")"
		} else if !p.RateTable.IsFlat() {
			t += " (tables that vary by policy)"
		}
		t += ", times its face at issue ÷ 1,000"
		switch fs := p.PolicyFee.Values(); {
		case !p.PolicyFee.IsFlat():
			t += ", plus a policy fee that varies by policy"
		case len(fs) == 1 && fs[0] != 0:
			t += ", plus " + dollars(fs[0])
		}
		parts = append(parts, t+scaleWords(p.ScaleByPolicyYear)+".")
	case p.Type == assumptions.FixedPct:
		base := "face"
		if p.PctOf == assumptions.PctOfAccountValue {
			base = "account value"
		}
		parts = append(parts, "Each policy's annual premium is "+byYearWords(p.PctByPolicyYear, "of its "+base)+", split evenly over its due dates.")
	default:
		parts = append(parts, premiumFromFile+scaleWords(p.ScaleByPolicyYear)+".")
	}
	if p.Type == assumptions.RatePer1000 && !single {
		if slices.ContainsFunc(p.ModalFactors.Values(), func(m assumptions.ModalFactors) bool { return m != assumptions.ModalFactors{} }) {
			parts = append(parts, "Each payment is the mode's share set in the file (mode factors).")
		} else {
			parts = append(parts, "The annual premium is split evenly over the due dates.")
		}
	}
	if productTakes(premiumBonusKey, product) {
		parts = append(parts, shareWords(p.Bonus, "A premium bonus of ", " is credited to the account value on top of each premium.", "No premium bonus."))
	}
	if productTakes(premiumLoadKey, product) {
		parts = append(parts, shareWords(p.FrontEndLoad, "A front-end load of ", " is kept from each premium.", "No front-end load."))
	}
	if !single {
		parts = append(parts, modeWords(p.Mode))
		parts = append(parts, "Premiums are paid for each policy's premium-paying years.")
	}
	return strings.Join(slices.DeleteFunc(parts, func(w string) bool { return w == "" }), " ")
}

// modeWords is premium.mode in words: "" left out (each record's own
// premium_mode), "Every policy pays monthly.", or that it varies.
func modeWords(v assumptions.Varying[string]) string {
	ms := v.Values()
	switch {
	case !v.IsFlat():
		return "The premium mode varies by policy."
	case len(ms) == 1 && ms[0] != "":
		return "Every policy pays " + ms[0] + "."
	}
	return ""
}

// taxWords is the premium tax in words, from the page's values: "" when
// the page does not hold it.
func taxWords(vals map[string]any, product string) string {
	if _, ok := vals["expenses.premium_tax"]; !ok {
		return ""
	}
	r := &blockReader{values: vals, product: product}
	switch x, err := r.number("expenses.premium_tax"); {
	case errors.Is(err, errVaries):
		return "Premium tax varies by policy."
	case err == nil && x != 0:
		return "Premium tax is " + shareWord(x) + " of each premium."
	}
	return "No premium tax."
}

// scaleWords is a premium change by policy year after the premium's words:
// "" when level, else ", and 1.6 times that from year 6".
func scaleWords(v assumptions.Varying[[]float64]) string {
	if !v.IsFlat() {
		return ", times a multiple by policy year that varies by policy"
	}
	xs := firstList(v)
	if assumptions.LevelScale(xs) {
		return ""
	}
	runs := yearRunsOf(xs)
	var out []string
	for i, r := range runs {
		if i == 0 && r.x == 1 {
			continue
		}
		out = append(out, timesWord(r.x)+" times that "+runYears(r, i == len(runs)-1))
	}
	if runs[0].x == 1 {
		return ", and " + joinAnd(out)
	}
	return ", " + joinAnd(out)
}

// byYearWords is a list by policy year (the last repeats) of shares in
// words, each with what it is of: "0.02 of its face in every year", "0.03
// of its face in years 1 to 5, then 0.02 from year 6".
func byYearWords(v assumptions.Varying[[]float64], of string) string {
	if !v.IsFlat() {
		return "a share " + of + " by policy year that varies by policy"
	}
	runs := yearRunsOf(firstList(v))
	if len(runs) == 1 {
		return shareWord(runs[0].x) + " " + of + " in every year"
	}
	var out []string
	for i, r := range runs {
		w := shareWord(r.x)
		if i == 0 {
			w += " " + of
		}
		out = append(out, w+" "+runYears(r, i == len(runs)-1))
	}
	return strings.Join(out[:len(out)-1], ", ") + ", then " + out[len(out)-1]
}

// shareWords is a bonus or load by policy year in words: lead, the shares
// (byYearWords, without the "of"), tail; none when every year is 0.
func shareWords(v assumptions.Varying[[]float64], lead, tail, none string) string {
	if !v.IsFlat() {
		return lead + "a share by policy year that varies by policy" + tail
	}
	xs := firstList(v)
	if allZeros(xs) {
		return none
	}
	runs := yearRunsOf(xs)
	var out []string
	for i, r := range runs {
		if i == len(runs)-1 && r.x == 0 {
			out = append(out, "none "+runYears(r, true))
			continue
		}
		out = append(out, shareWord(r.x)+" "+runYears(r, i == len(runs)-1))
	}
	return lead + strings.Join(out, ", ") + tail
}

// firstList is a flat Varying list's one list (none for none).
func firstList(v assumptions.Varying[[]float64]) []float64 {
	if xs := v.Values(); len(xs) > 0 {
		return xs[0]
	}
	return nil
}

// runYears is a run's policy years (yearRun, commissions.go) in words:
// "in year 3", "in years 1 to 5", or, for the last (open) run, "from year
// 6" ("in every year" from year 1).
func runYears(r yearRun, last bool) string {
	switch {
	case last && r.from == 1:
		return "in every year"
	case last:
		return "from year " + strconv.Itoa(r.from)
	case r.from == r.to:
		return "in year " + strconv.Itoa(r.from)
	}
	return "in years " + strconv.Itoa(r.from) + " to " + strconv.Itoa(r.to)
}

// yearRunsOf are a list's runs of equal values (policyYearRuns), one run
// of 0 for none.
func yearRunsOf(xs []float64) []yearRun {
	if len(xs) == 0 {
		return []yearRun{{1, 1, 0}}
	}
	return policyYearRuns(xs)
}

// dollars is an amount in words: "$60", "$12.50".
func dollars(x float64) string {
	if x == float64(int64(x)) {
		return "$" + strconv.FormatInt(int64(x), 10)
	}
	return "$" + strconv.FormatFloat(x, 'f', 2, 64)
}
