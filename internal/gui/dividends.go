package gui

// The Dividends section (SPEC_V13, on the kit since UI01_4e:
// dividendsSection): the dividends chunk's fields and the interest
// adjustment's switch, each placed once, as any field. "Declared
// as" picks a dividend scale or reversionary bonuses, each showing only its
// own inputs: for a scale, how much is declared (a note, the formula in
// words with a worked example, the scale file, the first dividend, the
// scale multiple and its changes by calendar year, the interest
// adjustment), what policyholders do with the dividends (the dividend
// option, for every policy or each policy's own from the in-force file,
// then the inputs of the options in use), the terminal dividend, deaths and
// exits; for bonuses, how they are declared and the terminal bonus. The
// block ends in its read-back (describeDividends), the block's values read
// through the loader (assumptions.ReadDividends).

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// dividendsBlockKey is the block's read-back key (describeDividends);
// dividendsInUseKey, in its value, the dividend options the in-force file
// holds (engine values), when the page knows them.
const (
	dividendsBlockKey = "dividends_block"
	dividendsInUseKey = "inforce_options"
)

// widgetRate draws a rate with a floor (kindVRate) as its rows, each number
// the standard source field and the whole rate varying by policy
// (web/rates.js).
const widgetRate = "rate_rows"

// dividendsSection is the Dividends page (UI01_4e, mockup
// wl_dividends_page), under the section's master switch: Declared as (a
// scale or reversionary bonuses, each method's own rows by the field's
// Method), the dividend option's row and sub-page, More (the terminal
// dividend or bonus, the interest adjustment under its own master switch,
// deaths, lapses and anniversaries), each a sub-page with its summary, and
// the page's read-back (describeDividends). Shared by whole life, preneed
// and endowment.
func dividendsSection(product string) []layoutBlock {
	items := map[string]layoutItem{}
	for _, it := range dividendItems() {
		items[it.Key] = it
	}
	pick := func(keys ...string) []layoutItem {
		var out []layoutItem
		for _, k := range keys {
			if it, ok := items["dividends."+k]; ok && productTakes(it.Key, product) {
				it.Subhead = ""
				// A scalar or a schedule that can vary (Rule 4): its source
				// field, or the inline grid, with Varies by.
				if f, _ := fieldByKey(it.Key); f.Kind == kindVNumber || f.Kind == kindVVector || f.Kind == kindVVectorEnding {
					it = it.varied()
				}
				it.Muted = false
				out = append(out, it)
			}
		}
		return out
	}
	// The keys are the dividends feature's: its chunk, under the section's
	// master switch.
	on := func(its ...layoutItem) []layoutItem { return []layoutItem{masterChunk("dividends", its...)} }
	scale := valueIs("dividends.method", assumptions.DividendMethodScale)
	option := func(values string) *shownWhen {
		return valueIs("dividends.option", values+"|"+assumptions.DividendOptionInforce)
	}
	when := func(w *shownWhen, its []layoutItem) []layoutItem {
		for i := range its {
			its[i] = its[i].when(w)
		}
		return its
	}
	declared := pick("method", "scale.table", "dividend_scale_scalar", "scale_scalar_by_calendar_year", "first_dividend_year",
		"bonus.kind", "bonus.rate_by_policy_year", "bonus.rate_on_bonuses_by_policy_year", "bonus.rate_by_declaration", "bonus.declared_at",
		"bonus.first_bonus_year", "bonus.cash_value_rate.table", "cash_bonus")
	for i, it := range declared {
		switch it.Key {
		case "dividends.method":
			declared[i] = it.options(choiceItem{Value: assumptions.DividendMethodScale, Label: "Dividend scale"},
				choiceItem{Value: assumptions.DividendMethodBonus, Label: "Reversionary bonus"})
		case "dividends.scale.table":
			declared[i] = it.label("Dividend scale").tablePage("scale_table")
		case "dividends.dividend_scale_scalar":
			declared[i] = it.unitAs("× scale")
		}
	}
	optionPage := append(pick("option"), when(option("pua"), pick("pua_purchase_rate.table", "pua_purchase_age", "pua_cash_value_rate.table", "pua_scale_by", "pua_scale.table"))...)
	optionPage = append(optionPage, when(option("accumulate"), pick("accumulation_rate", "accumulation_withdrawal_by_policy_year"))...)
	optionPage = append(optionPage, when(option("premium_reduction"), pick("premium_reduction_without_premiums", "premium_credit_on_exit"))...)
	for i, it := range optionPage {
		if it.Key == "dividends.option" {
			it.Pick = false
			optionPage[i] = it.dropdown() // five options
		}
	}
	terminal := pick("terminal_dividend_per_1000_by_policy_year", "terminal_dividend_from_year", "terminal_dividend_scalar", "terminal_dividend_on_maturity",
		"terminal_bonus.pct_of_total_by_policy_year", "terminal_bonus.base", "terminal_bonus.per_1000_of_sa_by_policy_year", "terminal_bonus.pct_by_declaration",
		"terminal_bonus.per_1000_by_declaration", "terminal_bonus.on", "terminal_bonus.from_year")
	exits := pick("post_mortem_dividend", "anniversary_exits_get_dividend", "bonus.interim_bonus")
	sum := func(id string) string { return featureSummaryKey("dividends.", id) }
	blocks := []layoutBlock{
		{Heading: "Declared as", Items: on(declared...)},
		// The sub-page rows hold no keys: the section's master switch
		// draws nothing else while off.
		{Heading: "Option", Items: []layoutItem{subRow("option").when(scale)}},
		{Heading: "More", Items: []layoutItem{subRow("terminal"), subRow("interest_adjustment").when(scale), subRow("exits")}},
		{Heading: "Dividend option", Items: on(optionPage...)},
		{Heading: "Terminal dividend", Items: on(terminal...)},
		{Heading: "Interest adjustment", Items: []layoutItem{dividendInterestChunk(product)}},
		{Heading: "On death, lapse and anniversaries", Items: on(exits...)},
		{Heading: "Dividend scale", Sub: "scale_table", TableOf: "dividends.scale.table"},
		readBackBlock(dividendsBlockKey, dividendKeys(product)...),
	}
	blocks[3] = blocks[3].sub("option").summary(sum("option"))
	blocks[4] = blocks[4].sub("terminal").summary(sum("terminal"))
	blocks[5] = blocks[5].sub("interest_adjustment").switched("dividend_interest_adjustment")
	blocks[6] = blocks[6].sub("exits").summary(sum("exits"))
	return quietAll(blocks)
}

// dividendSummaries are the Dividends page's sub-page rows' summaries:
// the dividend option ("Paid-up additions · purchase rates from
// wl_pua.csv"), the terminal dividend or bonus ("From year 15", "None"),
// deaths and exits.
func dividendSummaries() map[string]describer {
	const d = "dividends."
	// def is a key's default, as the page holds it when the file leaves
	// the key out.
	def := func(k string) string { f, _ := fieldByKey(k); return fmt.Sprint(f.Default) }
	return map[string]describer{
		featureSummaryKey(d, "option"): blockWords(func(r *blockReader) string {
			opt := r.choiceOr(d+"option", assumptions.DividendOptionInforce)
			words := map[string]string{"pua": "Paid-up additions", "cash": "Paid in cash", "accumulate": "Left to accumulate",
				"premium_reduction": "Reduce premiums", assumptions.DividendOptionInforce: "Each policy's own, from the in-force file"}[opt]
			if words == "" {
				words = strings.ReplaceAll(opt, "_", " ")
			}
			if t := r.text(d + "pua_purchase_rate.table"); t != "" && (opt == "pua" || opt == assumptions.DividendOptionInforce) {
				words += " · purchase rates from " + fileName(t)
			}
			return words
		}),
		featureSummaryKey(d, "terminal"): blockWords(func(r *blockReader) string {
			from, by := d+"terminal_dividend_from_year", d+"terminal_dividend_per_1000_by_policy_year"
			if r.choiceOr(d+"method", assumptions.DividendMethodScale) == assumptions.DividendMethodBonus {
				from, by = d+"terminal_bonus.from_year", d+"terminal_bonus.pct_of_total_by_policy_year"
			}
			xs, err := r.vector(by)
			if err != nil || allZeros(xs) {
				if errors.Is(err, errVaries) {
					return "Varies by policy"
				}
				return "None"
			}
			if _, err := r.number(from); errors.Is(err, errVaries) {
				return "From a year that varies by policy"
			}
			if y, err := r.number(from); err == nil && y > 1 {
				return "From year " + strconv.FormatFloat(y, 'f', -1, 64)
			}
			return "From year 1"
		}),
		featureSummaryKey(d, "exits"): blockWords(func(r *blockReader) string {
			if r.choiceOr(d+"method", assumptions.DividendMethodScale) == assumptions.DividendMethodBonus {
				return "Bonus for the year of death: " + strings.ReplaceAll(r.choiceOr(d+"bonus.interim_bonus", def(d+"bonus.interim_bonus")), "_", " ")
			}
			pm := map[string]string{"none": "no post-mortem dividend", "full": "a full post-mortem dividend", "pro_rata": "a pro rata post-mortem dividend"}[r.choiceOr(d+"post_mortem_dividend", def(d+"post_mortem_dividend"))]
			if pm == "" {
				pm = "post-mortem dividend " + r.text(d+"post_mortem_dividend")
			}
			ann := "exits at the anniversary get that year's dividend"
			if r.choiceOr(d+"anniversary_exits_get_dividend", def(d+"anniversary_exits_get_dividend")) == "false" {
				ann = "exits at the anniversary don't"
			}
			return strings.ToUpper(pm[:1]) + pm[1:] + ", " + ann
		}),
	}
}

// dividendKeys are the dividends keys the product takes, the read-back's.
func dividendKeys(product string) []string {
	var out []string
	for _, it := range dividendItems() {
		if productTakes(it.Key, product) {
			out = append(out, it.Key)
		}
	}
	return out
}

// The dividend option's choices on the page, in its order.
var dividendOptionItems = []choiceItem{
	{Value: "pua", Label: "All buy paid-up additions"},
	{Value: "cash", Label: "All in cash"},
	{Value: "accumulate", Label: "All accumulate"},
	{Value: "premium_reduction", Label: "All reduce premiums"},
	{Value: assumptions.DividendOptionInforce, Label: "From the in-force file", Description: "Each policy's own dividend_option; a blank cell buys paid-up additions."},
}

// dividendItems are the dividends chunk's fields in the page's order, with
// the page's words: the scale's (how much is declared, what policyholders
// do with them, the terminal dividend, deaths and exits), then the
// reversionary bonuses'. Each method's keys show only under it (the
// field's Method).
func dividendItems() []layoutItem {
	d := func(k string) layoutItem { return field("dividends." + k) }
	return []layoutItem{
		d("method").label("Declared as").options(choiceItem{Value: assumptions.DividendMethodScale, Label: "A dividend scale"},
			choiceItem{Value: assumptions.DividendMethodBonus, Label: "Reversionary bonuses"}).pick().
			help("A dividend scale the company declares, applied as declared; or bonuses declared as a share of the sum assured, attached to the policy. A product takes one or the other."),
		// A dividend scale.
		d("scale.table").label("Dividend scale file").subhead("How much is declared").
			help("Per 1,000 of face, by issue age and policy year; it must cover every issue age and policy year in force, or the run stops."),
		d("first_dividend_year").label("First dividend at the end of policy year").varied(),
		d("dividend_scale_scalar").label("Scale multiple").help("0.80 is a 20% cut.").muted(),
		d("scale_scalar_by_calendar_year").label("Scale multiple changes from a calendar year").help("The multiple from each calendar year on (2027 with 0.90: every dividend declared from 2027 is cut by 10%), on top of the scale multiple."),
		d("option").label("Dividend option").subhead("What policyholders do with them").options(dividendOptionItems...).pick().
			help("One option for every policy, or each policy's own from the in-force file (its dividend_option; a blank cell buys paid-up additions)."),
		d("pua_purchase_rate.table").label("Purchase rates").subhead("Paid-up additions").help("Used when buying: the single premium per 1 of paid-up additions face, by attained age."),
		d("pua_purchase_age").label("Purchase age").options(choiceItem{Value: "next", Label: "Age in the year starting"}, choiceItem{Value: "last", Label: "Age in the year ended"}),
		d("pua_cash_value_rate.table").label("Cash values").help("Paid with a surrender: per 1 of paid-up additions face, by attained age. Blank: the purchase rates."),
		d("pua_scale_by").label("Dividends on additions").options(choiceItem{Value: "issue_age_duration", Label: "Base scale, by issue age and year"},
			choiceItem{Value: "attained_age", Label: "Own scale, by attained age"}).pick().
			help("Additions earn dividends on the base scale, by the policy's issue age and year, or on a scale of their own by attained age (the scale for additions)."),
		d("pua_scale.table").label("Scale for additions"),
		d("accumulation_rate").label("Accumulation rate").subhead("Left to accumulate").rows(widgetRate),
		d("accumulation_withdrawal_by_policy_year").label("Withdrawals by policy year").column("Share withdrawn per year").varied(),
		d("premium_reduction_without_premiums").label("With no premium due, the credit is").subhead("Reduce premiums").
			options(choiceItem{Value: "hold", Label: "Held a year"}, choiceItem{Value: "cash", Label: "Paid in cash"}, choiceItem{Value: "pua", Label: "Buys additions"}).pick(),
		d("premium_credit_on_exit").label("On death, lapse or paid-up").
			options(choiceItem{Value: "refund", Label: "Refunded"}, choiceItem{Value: "next_anniversary", Label: "Paid at the next anniversary"}, choiceItem{Value: "forfeit", Label: "Forfeited"}).pick(),
		d("terminal_dividend_per_1000_by_policy_year").label("Terminal dividend per 1,000 by policy year").subhead("Terminal dividend").column("Per 1,000 of face").varied(),
		d("terminal_dividend_from_year").label("From policy year").varied(),
		d("terminal_dividend_scalar").label("Scale multiple").muted(),
		d("terminal_dividend_on_maturity").label("At maturity"),
		d("post_mortem_dividend").label("On death mid-year").subhead("Deaths and exits").
			options(choiceItem{Value: "none", Label: "None"}, choiceItem{Value: "full", Label: "The full year's"}, choiceItem{Value: "pro_rata", Label: "Pro rata"}).pick(),
		d("anniversary_exits_get_dividend").label("Exits at the anniversary").
			options(choiceItem{Value: "true", Label: "Get that year's dividend"}, choiceItem{Value: "false", Label: "Don't"}),
		// Reversionary bonuses.
		d("bonus.kind").label("Bonus").subhead("How bonuses are declared").options(
			choiceItem{Value: "simple", Label: "Simple", Description: "Each year's bonus is the rate times the sum assured."},
			choiceItem{Value: "compound", Label: "Compound", Description: "Each year's bonus is the rate times the sum assured plus the bonuses attached."},
			choiceItem{Value: "super_compound", Label: "Super compound", Description: "Each year's bonus is the rate times the sum assured, plus the rate on attached bonuses times the bonuses attached."}).pick(),
		d("bonus.rate_by_policy_year").label("Bonus rates by policy year").column("Bonus rate"),
		d("bonus.rate_on_bonuses_by_policy_year").label("Rate on attached bonuses by policy year").column("Rate on attached bonuses"),
		d("bonus.rate_by_declaration").label("Declared from a date"),
		d("bonus.declared_at"),
		d("bonus.first_bonus_year").label("First bonus at the end of policy year").varied(),
		d("bonus.interim_bonus").label("Bonus for the year of death").
			options(choiceItem{Value: "pro_rata", Label: "Pro rata"}, choiceItem{Value: "full", Label: "The full year's"}, choiceItem{Value: "none", Label: "None"}).pick(),
		d("bonus.cash_value_rate.table").label("Bonus cash value table"),
		d("cash_bonus").label("Cash bonus"),
		d("terminal_bonus.pct_of_total_by_policy_year").label("Terminal bonus share by policy year").subhead("Terminal bonus").column("Share"),
		d("terminal_bonus.base").label("Share of").options(choiceItem{Value: "sa_plus_attached", Label: "Sum assured plus attached"},
			choiceItem{Value: "sa", Label: "Sum assured"}, choiceItem{Value: "attached", Label: "Attached"}),
		d("terminal_bonus.per_1000_of_sa_by_policy_year").label("Terminal bonus per 1,000 of sum assured").column("Per 1,000 of sum assured"),
		d("terminal_bonus.pct_by_declaration").label("Share declared from a date"),
		d("terminal_bonus.per_1000_by_declaration").label("Per 1,000 declared from a date"),
		d("terminal_bonus.on").label("Paid on"),
		d("terminal_bonus.from_year").label("From policy year").varied(),
	}
}

// dividendInterestChunk: dividends following interest rates, its
// sub-page's keys with the page's words under its master switch.
func dividendInterestChunk(product string) layoutItem {
	ia := func(k string) layoutItem { return field("dividends.interest_adjustment." + k) }
	var items []layoutItem
	for _, it := range []layoutItem{
		ia("dividend_rate").label("Dividend interest rate").help("A rate, or a tenor of the interest rate scenarios: read at the start of each policy year.").rows(widgetRate),
		ia("scale_rate").label("The rate the scale was built on").varied(),
		ia("base.kind").label("The interest base").options(choiceItem{Value: "cash_value", Label: "Cash value plus the year's premium"},
			choiceItem{Value: "reserve_table", Label: "Reserve plus net premium"}).pick(),
		ia("base.table").label("Reserve table"),
		ia("base.net_premium.table").label("Net premium table"),
		ia("pua_base").label("Adjust dividends on additions").options(choiceItem{Value: "none", Label: "No"},
			choiceItem{Value: "pua_cash_value", Label: "Yes, on their cash value"}).pick(),
	} {
		if productTakes(it.Key, product) {
			items = append(items, it)
		}
	}
	return masterChunk("dividend_interest_adjustment", items...)
}

// readDividendsBlock writes the page's values of the block's keys (by key;
// a key not given is left out, the loader's default) as a file saved from
// the page writes them (emitGeneric) and reads the block through the
// loader, its tables relative to path (the liability file's).
func readDividendsBlock(values map[string]any, path string) (*assumptions.Dividends, error) {
	values = maps.Clone(values)
	var fs []assumptionField
	for _, f := range dividendFields {
		// The other method's keys (a page's read-back holds them all) are
		// left out, as a save leaves them out.
		if v, ok := values[f.Key]; !ok || v == nil || !depOK(withDepends(f), values) {
			continue
		}
		if item, shape := listShape(f.Key); item != nil {
			f.Item, f.Shape = item, shape
		} else if f.Kind == kindVItemList {
			// Terminal declarations still hold the file list inside one page rule.
			values[f.Key] = oneValue(values[f.Key])
		}
		if f.Item != nil && omitted(f, values[f.Key], "") {
			continue
		}
		fs = append(fs, f)
	}
	text, err := emitGeneric(documentSchema{Fields: fs, Header: "#\n"}, values, "")
	if err != nil {
		return nil, err
	}
	if path == "" {
		path = "page.yaml"
	}
	return assumptions.ReadDividends(text, path)
}

// withDepends is f with its schema's depends_on (dependsFor: a dividend
// key's method).
func withDepends(f assumptionField) assumptionField {
	if f.DependsOn == nil {
		f.DependsOn = dependsFor(f)
	}
	return f
}

// describeDividends is the block's read-back: req.Value holds the page's
// values by key (and dividendsInUseKey, the options the in-force file
// holds). For example "Dividends follow div_scale_2026.csv unchanged into
// the future, from the end of year 2, at 1.00 times the scale. Policies buy
// paid-up additions or take cash, as the in-force file says; additions earn
// dividends on the base scale. A death mid-year gets a pro rata dividend;
// policies leaving at an anniversary get that year's dividend."
func describeDividends(req describeRequest) described {
	out := described{Errors: []describeError{}}
	values, _ := req.Value.(map[string]any)
	d, err := readDividendsBlock(values, req.Path)
	if err != nil {
		for _, m := range splitErr(err) {
			out.Errors = append(out.Errors, describeError{Key: dividendKeyIn(m), Message: m})
		}
		return out
	}
	if d.Method == assumptions.DividendMethodBonus {
		out.Text = bonusWords(d)
		return out
	}
	var inUse []string
	if xs, ok := values[dividendsInUseKey].([]any); ok {
		for _, x := range xs {
			if s, ok := x.(string); ok {
				inUse = append(inUse, s)
			}
		}
	}
	out.Text = dividendScaleWords(d, inUse)
	return out
}

// dividendKeyIn is the block's key a loader error names ("dividends.x: ..."
// or "...: dividends.x ..."), "" when none.
func dividendKeyIn(msg string) string {
	at := strings.Index(msg, "dividends.")
	if at < 0 {
		return ""
	}
	rest := msg[at:]
	end := strings.IndexAny(rest, " :=\"[")
	if end >= 0 {
		rest = rest[:end]
	}
	for _, f := range dividendFields {
		if f.Key == rest {
			return f.Key
		}
	}
	return ""
}

// optionVerbs are the dividend options as what policies do with their
// dividends.
var optionVerbs = map[string]string{
	"pua":               "buy paid-up additions",
	"cash":              "take cash",
	"accumulate":        "leave them to accumulate",
	"premium_reduction": "reduce their premiums",
}

// timesWords is a multiple in words, at full precision: "1 times",
// "0.875 times" (the projection uses the multiple unrounded).
func timesWords(x float64) string { return timesWord(x) + " times" }

// dividendScaleWords is a dividend scale's read-back: how much is declared, what
// policyholders do with it (inUse: the options the in-force file holds,
// when known), and deaths and exits.
func dividendScaleWords(d *assumptions.Dividends, inUse []string) string {
	var s []string
	scale := "the dividend scale"
	if sc, ok := flatOf(d.Scale); ok && sc != nil && sc.Name != "" {
		scale = filepath.Base(sc.Name)
	} else if !d.Scale.IsFlat() {
		scale = "each policy's dividend scale"
	}
	head := "Dividends follow " + scale
	if len(d.ScaleByCalendarYear) == 0 && d.InterestAdjustment == nil {
		head += " unchanged into the future"
	}
	head += ", from " + yearWords(d.FirstDividendYear, "the end of year %d", "the end of a year that varies by policy")
	if m, ok := flatOf(d.ScaleScalar); ok {
		head += ", at " + timesWords(m) + " the scale"
	} else {
		head += ", at a multiple of the scale that varies by policy"
	}
	s = append(s, head+".")
	if n := len(d.ScaleByCalendarYear); n > 0 {
		var parts []string
		for _, c := range d.ScaleByCalendarYear {
			parts = append(parts, fmt.Sprintf("from %d, %s", c.Year, timesWords(c.Scalar)))
		}
		s = append(s, "The multiple changes by calendar year: "+strings.Join(parts, "; ")+".")
	}
	if a := d.InterestAdjustment; a != nil {
		base := "the cash value plus the year's premium"
		if a.BaseKind == "reserve_table" {
			base = "the reserve plus the net premium"
		}
		rate := "the dividend interest rate"
		if r, ok := flatOf(a.DividendRate); ok && !r.Source.ReadsScenario() {
			rate = shareWord(fixedRate(r))
		}
		s = append(s, fmt.Sprintf("Each dividend adds (%s − %s) × %s.", rate, varWords(a.ScaleRate, shareWord, "the scale rate"), base))
	}
	var how string
	switch {
	case d.Option != "" && d.Option != assumptions.DividendOptionInforce:
		how = "Every policy " + strings.Replace(optionVerbs[d.Option], "buy ", "buys ", 1)
		how = strings.NewReplacer("take cash", "takes cash", "leave them", "leaves them", "reduce their", "reduces its").Replace(how)
		if d.Option == "accumulate" {
			how += accumulationRateWords(d)
		}
	case len(inUse) > 0:
		var vs []string
		for _, o := range []string{"pua", "cash", "accumulate", "premium_reduction"} {
			if slices.Contains(inUse, o) {
				vs = append(vs, optionVerbs[o])
			}
		}
		how = "Policies " + joinOr(vs) + ", as the in-force file says"
	default:
		how = "Each policy takes its dividends as the in-force file says (a blank cell buys paid-up additions)"
	}
	puas := d.Option == "pua" || d.Option == assumptions.DividendOptionInforce || d.Option == "" || d.Option == "premium_reduction" && d.ReductionWithoutPremiums == "pua"
	if puas {
		switch {
		case d.PUAScaleByAge != nil:
			how += "; additions earn dividends on their own scale, by attained age"
		case d.PUAScale != nil:
			how += "; additions earn dividends on their own scale, " + filepath.Base(d.PUAScale.Name)
		default:
			how += "; additions earn dividends on the base scale"
		}
	}
	s = append(s, how+".")
	if td, ok := flatOf(d.TerminalDividend); !ok || len(td) > 0 {
		w := "A terminal dividend is paid on death or surrender from " + yearWords(d.TerminalFromYear, "policy year %d", "a policy year that varies by policy")
		if d.TerminalOnMaturity {
			w += ", and at maturity"
		}
		s = append(s, w+".")
	}
	death := map[string]string{"none": "A death mid-year gets no dividend for that year", "full": "A death mid-year gets the full year's dividend",
		"pro_rata": "A death mid-year gets a pro rata dividend"}[d.PostMortem]
	if d.AnniversaryExits {
		death += "; policies leaving at an anniversary get that year's dividend."
	} else {
		death += "; policies leaving at an anniversary do not get that year's dividend."
	}
	return strings.Join(append(s, death), " ")
}

// accumulationRateWords is " at 3% per year" (a rate read from the
// scenarios: " at the scenario's rate"; one that varies by policy: " at a
// rate that varies by policy").
func accumulationRateWords(d *assumptions.Dividends) string {
	r, ok := flatOf(d.AccumulationRate)
	switch {
	case !ok:
		return " at a rate that varies by policy"
	case r.Source.ReadsScenario():
		return " at the scenario's rate"
	}
	return " at " + shareWord(fixedRate(r)) + " per year"
}

// fixedRate is a fixed rate as the run uses it: its floor where that is the
// higher.
func fixedRate(r assumptions.FlooredRate) float64 {
	if r.Floor != nil {
		return max(r.Source.Rate, *r.Floor)
	}
	return r.Source.Rate
}

// joinOr is "a", "a or b", "a, b or c".
func joinOr(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " or " + xs[len(xs)-1]
}

// bonusWords is reversionary bonuses' read-back.
func bonusWords(d *assumptions.Dividends) string {
	b := d.Bonus
	kind := map[string]string{"simple": "simple: each year's rate times the sum assured",
		"compound":       "compound: each year's rate times the sum assured plus the bonuses attached",
		"super_compound": "super compound: each year's rate times the sum assured, plus the rate on attached bonuses times the bonuses attached"}[b.Kind]
	s := []string{fmt.Sprintf("Bonuses are %s, declared from %s", kind, yearWords(d.FirstDividendYear, "the end of year %d", "the end of a year that varies by policy"))}
	if b.Cash {
		s[0] += ", and paid in cash."
	} else {
		s[0] += ", and attached to the policy."
	}
	if decl, ok := flatOf(b.RateByDeclaration); !ok || len(decl) > 0 {
		s = append(s, "Rates declared from a date replace the rates by policy year from that date.")
	}
	s = append(s, map[string]string{"pro_rata": "A death between declarations gets a pro rata bonus for the year.",
		"full": "A death between declarations gets the full year's bonus.", "none": "A death between declarations gets no bonus for the year."}[b.Interim])
	pct, ok := flatOf(b.TerminalPct)
	decl, okd := flatOf(b.TerminalByDeclaration)
	if !ok || len(pct) > 0 || !okd || len(decl) > 0 {
		var on []string
		for _, x := range []struct {
			on   bool
			word string
		}{{b.TerminalOnDeath, "death"}, {b.TerminalOnMaturity, "maturity"}, {b.TerminalOnSurrender, "surrender"}} {
			if x.on {
				on = append(on, x.word)
			}
		}
		of := map[string]string{"sa_plus_attached": "a share of the sum assured plus the bonuses attached", "sa": "a share of the sum assured", "attached": "a share of the bonuses attached"}[b.TerminalBase]
		if b.TerminalPer1000 {
			of = "an amount per 1,000 of sum assured"
		}
		s = append(s, fmt.Sprintf("A terminal bonus of %s is paid on %s, from %s.", of, joinAnd(on), yearWords(b.TerminalFromYear, "policy year %d", "a policy year that varies by policy")))
	}
	return strings.Join(s, " ")
}

// varWords is a number that can vary by policy in words: its one value
// through words, else varied.
func varWords(v assumptions.Varying[float64], words func(float64) string, varied string) string {
	if x, ok := flatOf(v); ok { // 0 for none
		return words(x)
	}
	return variesWords(v, varied, words)
}

// yearWords is a whole-number year that can vary by policy in words: one
// format's %d with its value, else varied as it is.
func yearWords(v assumptions.Varying[float64], one, varied string) string {
	if x, ok := flatOf(v); ok {
		return fmt.Sprintf(one, int(x))
	}
	return varied
}
