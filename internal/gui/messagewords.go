package gui

// Engine messages in the page's words (UI02_4, EM_1: messages use plain
// labels, never engine key names). Every engine message a page shows goes
// through uiMessage (an error) or uiText (a message already text): each
// key it names becomes its label, the input's place is returned beside it
// as a ref (the page links the message there), a decoder's quote of the
// file is cut to its line and column, a path to its file name (the full
// path kept for hovering), and the deprecated-key hints are dropped. The
// command line prints the engine's own text: only the GUI translates.
//
// The labels are the GUI's own, read once from every place that names
// an input: the product pages' layouts (their items' labels, and the
// inner keys a block field's widget draws, layoutItem.Parts), the
// assumption fields, the in-force fields, the projection, run, asset,
// portfolio, strategy, treaty and generator documents' rows (docmeta.go),
// and the prefixed forms the loaders write (a product block before a
// key, projection. before a projection key).

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// message is an engine message as a page shows it: Text in the page's
// words, Title the same with the full paths (for hovering; "" when no
// path was shortened), Refs the inputs it names, in order.
type message struct {
	Text  string       `json:"text"`
	Title string       `json:"title,omitempty"`
	Refs  []messageRef `json:"refs,omitempty"`
}

// messageRef is an input a message names: its key, its label, where it
// lives in words ("on Crediting rates", "on the projection's Scenarios
// card") and the route to it. Href may hold {line} (the product the
// message is about), which the page fills in (model.js refHref); "" when
// the input has no page.
type messageRef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Where string `json:"where,omitempty"`
	Href  string `json:"href,omitempty"`
}

// keyPlace is a key's label and where its input is.
type keyPlace struct {
	label, where, href string
}

var (
	keyPlacesOnce sync.Once
	keyPlaces     map[string]keyPlace
	optionValues  map[string]bool // the choices' values: a word that is one is a value, not a key
	blockPrefixes []string        // product blocks a loader writes before a key, longest first
)

// The places outside the product page.
const (
	whereScenarios  = "on the projection's Scenarios card"
	whereProjection = "on the projection's page"
	hrefProjection  = "#/projection" // the current projection's page
	hrefScenarios   = "#/projection?s=scenarios-card"
	whereInforce    = "on Policies › In-force file"
	hrefInforce     = "#/product/{line}/policies/inforce"
	// A product's reserve rows (keys of the model's file).
	whereValuationSettings = "on Valuation settings"
	hrefValuationSettings  = "#/product/{line}/valuation"
)

// messageKeyPlaces builds the one label map (keyPlaces), once.
func messageKeyPlaces() map[string]keyPlace {
	keyPlacesOnce.Do(func() {
		keyPlaces = map[string]keyPlace{}
		optionValues = map[string]bool{}
		for _, f := range assumptionFields {
			for _, o := range f.Options {
				optionValues[o] = true
			}
		}
		add := func(k, label, where, href string) {
			if label == "" || k == "" {
				return
			}
			if _, ok := keyPlaces[k]; ok {
				return
			}
			keyPlaces[k] = keyPlace{label, where, href}
		}
		// The product pages: each key where a layout places it, with the
		// page's label for it; a block field's inner keys by their parts.
		products := append([]string{}, projection.ProductTypes...)
		sort.Strings(products)
		labelOf := map[string]string{}
		for _, f := range assumptionFields {
			labelOf[f.Key] = f.Label
		}
		for _, p := range products {
			l := layoutFor(p)
			for _, sec := range l.Sections {
				where, href := "on "+sec.Title, "#/product/{line}/"+sec.ID
				one := pageLayout{Sections: []layoutSection{sec}}
				one.walk(func(it layoutItem, _ string) {
					if it.Key == "" || it.Kind == itemView || it.Kind == itemCrumb {
						return
					}
					label := labelOf[it.Key]
					if label == "" {
						label = it.Label
					}
					add(it.Key, label, where, href)
					for _, part := range it.Parts {
						add(it.Key+"."+part.Key, part.Label, where, href)
					}
				})
			}
		}
		// A product's reserve keys in the model's file: its Valuation
		// settings rows (PJ2b, web/pages/reserverows.js).
		for _, k := range [][2]string{{"reserve_method", "Reserve method"}, {"reserve_anchor", "Scale the opening reserve to the ledger"},
			{"reserve_anchor_missing_groups", "A group the ledger lacks"}, {"statutory_basis", "Legacy US statutory settings file"}} {
			add(k[0], k[1], whereValuationSettings, hrefValuationSettings)
		}
		for _, f := range assumptionFields {
			add(f.Key, f.Label, "", "")
		}
		// A minimum cash value's Model 805 rate, which no page types.
		for _, k := range [][2]string{{"cmt", "CMT"}, {"floor", "floor"}, {"indexed_extra_reduction", "extra reduction for an indexed account"}} {
			for _, b := range []string{"account_value", "fixed_indexed_annuity"} {
				add(b+".contract.minimum_cash_value.rate.model805."+k[0], "Minimum cash value rate, Model 805 "+k[1], "", "")
			}
		}
		for _, f := range projection.Catalog() {
			add(f.Name, f.Label, whereInforce, hrefInforce)
		}
		for _, c := range assets.Catalogs() { // the holdings and cash flow files' fields
			for _, f := range c.Fields {
				add(f.Name, f.Label, "", "")
			}
		}
		// The projection's keys, as the projection file writes them and
		// as the loaders name them (projection.scenarios.interest).
		for k, m := range projectionMeta {
			where, href := whereProjection, hrefProjection
			if strings.HasPrefix(k, "scenarios.") {
				where, href = whereScenarios, hrefScenarios
			}
			add(k, m.Name, where, href)
			add("projection."+k, m.Name, where, href)
		}
		for k, m := range runMeta {
			add(k, m.Name, whereProjection, hrefProjection)
		}
		// The other documents' keys, and the liability lists' items
		// (strategies[].renewal.budget): no page of their own to link.
		for _, metas := range []map[string]meta{portfolioMeta, classMeta, strategyMeta, assetMeta, treatyMeta, financialsMeta, planMeta, generatorMeta(), liabilityItemMeta, sensitivityMeta} {
			keys := make([]string, 0, len(metas))
			for k := range metas {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				add(k, metas[k].Name, "", "")
				for _, o := range metas[k].Options {
					optionValues[o] = true
				}
			}
		}
		seen := map[string]bool{}
		for _, p := range projection.ProductTypes {
			for _, b := range projection.ProductBlocks(p) {
				if !seen[b] {
					seen[b] = true
					blockPrefixes = append(blockPrefixes, b+".")
				}
			}
		}
		for _, f := range assumptionFields { // a block of a product type's own (fixed_indexed_annuity, account_value)
			if b, _, ok := strings.Cut(f.Key, "."); ok && f.Group == b && !seen[b] {
				seen[b] = true
				blockPrefixes = append(blockPrefixes, b+".")
			}
		}
		sort.Slice(blockPrefixes, func(i, j int) bool { return len(blockPrefixes[i]) > len(blockPrefixes[j]) })
	})
	return keyPlaces
}

// placeOf is the label and place of a key as a message writes it: the
// key itself, else without a product block's prefix (a key whose
// unprefixed form has a label), else without projection.; ok false when
// none has a label.
func placeOf(key string) (keyPlace, bool) {
	places := messageKeyPlaces()
	if p, ok := places[key]; ok {
		return p, true
	}
	for _, pre := range blockPrefixes {
		if rest, ok := strings.CutPrefix(key, pre); ok {
			if p, ok := places[rest]; ok {
				return p, true
			}
		}
	}
	if rest, ok := strings.CutPrefix(key, "projection."); ok {
		if p, ok := places[rest]; ok {
			return p, true
		}
	}
	return keyPlace{}, false
}

// keyChar is a character that continues a key (or a file name holding
// one).
func keyChar(r byte) bool {
	return r == '_' || r == '.' || r == '/' || r == '\\' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// The engine's phrasings the GUI says in its own words. Each runs on the
// message before its keys become labels.
var (
	// "x reads a tenor, so give projection.scenarios.interest"; "reads
	// tenor 5y, so give"; "a floater needs the interest rate scenarios:
	// give projection.scenarios.interest"; "is a floater, so give".
	readsTenor    = regexp.MustCompile(`reads a tenor, so give `)
	readsTenorN   = regexp.MustCompile(`reads tenor (\S+), so give `)
	readsIndex    = regexp.MustCompile(`: reads index (\S+) from the index scenarios, so give `)
	needsScenario = regexp.MustCompile(`(?:, so give|: give) (projection\.scenarios\.(?:interest|index))\b`)
	chooseKey     = regexp.MustCompile(`(?:: choose |^choose |; choose )(projection\.scenarios\.(?:interest|index))\b`)
	// "takes the setting eti_amount" (everyProductStops): the label as the
	// page has it, quoted, then where.
	takesSetting = regexp.MustCompile(`takes the setting ([a-z0-9_.]+)$`)
	// "fixed_indexed_annuity.strategies[0] (SP500_CAP).renewal.budget": an
	// item of a list, named.
	listItemPrefix  = regexp.MustCompile(`^.*?\b[a-z_]+\[\d+\](?: \([^)]*\))?: `)
	listItemMissing = regexp.MustCompile(`\b([a-z_]+)\[(\d+)\](?: \(([^)]*)\))?: missing required key "([a-z_]+)"(?: \((?:or ([a-z_ ]+)|\{[^}]*\})\))?`)
	// (A key past the list may hold digits after its first letter:
	// premium_per_1000.)
	listItemKey = regexp.MustCompile(`\b((?:[a-z_]+\.)*)([a-z_]+)\[(\d+)\](?: \(([^)]*)\))?((?:\.[a-z_][a-z0-9_]*)+)`)
	// A header column a file lacks, quoted as the file writes it: the
	// user's own name, never a label.
	quotedColumn = regexp.MustCompile(`(?:column|group|group names?) "[^"]*"(?: and "[^"]*")?`)
	cashflowID   = regexp.MustCompile(`cashflow_id (\S+) has`)
	// A US statutory basis with no method for a product (US4 question 10:
	// indexed UL and ISWL on the VM-20 chapter's net premium reserve).
	usStatNoMethod = regexp.MustCompile(`us_stat has no method for product ([a-z_]+)(?: yet \([^)]*\)|: not in this series \([^)]*\))?`)
	// A file that cannot be found or read (yamlx.FileError): its path is
	// kept, for the page names it as the product's file writes it
	// (model.js fileError).
	fileMessage = regexp.MustCompile(`cannot be (found|read)`)
)

// reserveMethodValue is a reserve method the engine names by its value
// ("reserve_method account_value"), said by its Valuation settings label.
var reserveMethodValue = regexp.MustCompile(`\breserve_method (pv_cash_flows|account_value|cash_value|us_stat)\b`)

// reserveMethodLabels are the methods' labels (the Reserve method
// dropdown's, productreserve.go reserveChoices).
func reserveMethodLabel(v string) string {
	for _, c := range reserveChoices {
		if c.Value == v {
			return c.Label
		}
	}
	return v
}

// reserveWords says the engine's refusals of a product's reserve keys
// (reserves.Basis.CheckLine, the methods' keys, the ledger, the settings
// file) in the Valuation settings rows' words (PJ2b); the keys left are
// labeled by messageWordsOf.
func reserveWords(msg string) string {
	acct := regexp.MustCompile(`reserve_method account_value is for products fda, fia, ul, iswl and iul, which have an account value; product ([a-z_]+) has none`)
	msg = acct.ReplaceAllStringFunc(msg, func(s string) string {
		return "the reserve method Account value is only for products with an account value; " + productLabel(acct.FindStringSubmatch(s)[1]) + " has none"
	})
	msg = strings.ReplaceAll(msg, "reserve_method cash_value needs cash values, which product spia does not have",
		"the reserve method Cash value needs cash values, which "+productLabel("spia")+" does not have")
	msg = strings.ReplaceAll(msg, "reserve_method cash_value needs cash values: give the line a nonforfeiture basis or its assumptions a cash_values block",
		"the reserve method Cash value needs cash values: give the product a nonforfeiture basis or cash values in its assumptions")
	msg = strings.ReplaceAll(msg, "(reserve_anchor: ledger)", "(Scale the opening reserve to the ledger)")
	msg = strings.ReplaceAll(msg, "statutory_basis: ", "Legacy US statutory settings file: ")
	msg = strings.ReplaceAll(msg, "give the product a reserve method (reserve_method)", "give the product a reserve method on its Valuation settings")
	return reserveMethodValue.ReplaceAllStringFunc(msg, func(s string) string {
		return "the reserve method " + reserveMethodLabel(reserveMethodValue.FindStringSubmatch(s)[1])
	})
}

// itemWords are the liability lists' items in words.
var itemWords = map[string]string{
	"strategies": "strategy", "secondary_guarantees": "secondary guarantee", "riders": "rider", "glwb": "income rider",
	"survival_benefits": "survival benefit", "treaties": "treaty", "templates": "purchase template",
	"expenses.items": "expense", "commissions.items": "commission",
	"lines_of_business": "product", "asset_portfolios": "asset portfolio",
}

// riderModeAlone is the rider loader's refusal of a premium mode with no
// rate per 1,000 (assumptions riderFile.build): the rider by its name
// (the loader's rider_N for one with none).
var riderModeAlone = regexp.MustCompile(`riders(?: |\[\d+\]\.?)([^:;]*): premium_mode goes with premium_per_1000 \(a premium as a share of the base premium is paid with the base's\)`)

// riderModeWords says that refusal in the rider page's labels: the mode is
// the input the rider cannot use while its rate per 1,000 is on Default
// (ACT-157). It names the rider's Premium mode for the message's link.
func riderModeWords(msg string, ref func(string)) string {
	return riderModeAlone.ReplaceAllStringFunc(msg, func(s string) string {
		name := strings.TrimSpace(riderModeAlone.FindStringSubmatch(s)[1])
		if name == "" {
			name = "a rider"
		} else {
			name = "rider " + name
		}
		ref("riders[].premium_mode")
		return "Premium mode of " + name + " is set with no rate per 1,000: a premium mode goes only with a rate per 1,000 (a premium charged as a share of the base premium is paid with the base's)"
	})
}

// noMethodWords says a US statutory basis's refusal of a product it has no
// method for in the product's label (uiText's; the reporting words read it
// first, before they name the basis).
func noMethodWords(msg string) string {
	return usStatNoMethod.ReplaceAllStringFunc(msg, func(s string) string {
		return "the US statutory reserve method is not available for " + productLabel(usStatNoMethod.FindStringSubmatch(s)[1]) + " in this version"
	})
}

// nothingToScale is the refusal of an operator over a value the base does
// not give (yamlx.NothingToApplyTo).
var nothingToScale = regexp.MustCompile(`: \{(?:times|plus): [^{}]*\}(?: then \{(?:times|plus): [^{}]*\})* has nothing to apply to \(the base does not set it\)`)

// nothingToScaleWords says that refusal by what the page calls the edit
// (Scale, Add), after the setting's label.
func nothingToScaleWords(s string) string {
	switch scale, add := strings.Contains(s, "{times:"), strings.Contains(s, "{plus:"); {
	case scale && add:
		return " has no value to scale or add to"
	case add:
		return " has no value to add to"
	}
	return " has no value to scale"
}

// premiumShareNeeds is the loader's refusal of a premium that is a share
// of the face or account value with no share given (assumptions.ReadPremium).
var premiumShareNeeds = regexp.MustCompile(`(?:premium\.)?type fixed_pct needs (?:premium\.)?pct_by_policy_year: the annual premium as a share of the (face|account value|face or account value), by policy year`)

// premiumShareWords says that refusal in the Premiums page's labels: its
// Scheduled premium row, never the premium type's value.
func premiumShareWords(msg string) string {
	return premiumShareNeeds.ReplaceAllString(msg, "Scheduled premium is blank: give the annual premium as a share of the $1, by policy year")
}

// nierKey is the statements' earned rate named as the loader names it
// (nier: …, nier = …): a key with no dot or underscore, so the label
// lookup passes it by.
var nierKey = regexp.MustCompile(`(^|[\s;])nier(:| =)`)

// nierWords says the loader's messages on the fixed earned rate (PJ1c) in
// the page's words: its name, the table's shape without its YAML form or
// column names.
func nierWords(msg string) string {
	msg = strings.ReplaceAll(msg, " ({from_table: file})", "")
	msg = strings.ReplaceAll(msg, "(columns projection_year and value)", "(a column of projection years and one of rates)")
	return nierKey.ReplaceAllString(msg, "${1}The fixed earned rate$2")
}

// survivalItem is the endowment loader's message on one survival benefit
// (buildSurvivalBenefits): its place in the list, then what is wrong.
var survivalItem = regexp.MustCompile(`survival_benefits: \[(\d+)\]: ([^;]*)`)

// survivalTerms are a survival benefit's keys in its table's words
// (endowment.js YEAR and SHARE).
var survivalTerms = strings.NewReplacer(
	"give policy_year and pct_of_face", "give the policy year it is paid at and its share of face",
	"policy_year", "policy year", "pct_of_face", "share of face")

// survivalWords says a survival benefit's message by its payment's number
// and the payment table's words, the list's key kept for its label.
func survivalWords(msg string) string {
	return survivalItem.ReplaceAllStringFunc(msg, func(s string) string {
		m := survivalItem.FindStringSubmatch(s)
		n, _ := strconv.Atoi(m[1])
		return "survival_benefits, payment " + strconv.Itoa(n+1) + ": " + survivalTerms.Replace(m[2])
	})
}

// iswlFloor is the loader's refusal of an ISWL guaranteed minimum other
// than the guaranteed fund rate (assumptions, checkFloor), the file before
// it: the line's own, which a sensitivity's value is not in.
var iswlFloor = regexp.MustCompile(`(?:\S+\.ya?ml: )?interest_sensitive_whole_life\.accumulation_rate\.floor = (\S+) must equal guaranteed_rate (\S+) with increase paid_up_additions, so the fund never falls below the guaranteed fund \(or use increase credited_to_fund\)`)

// iswlFloorWords says it in the page's words, both rates by their labels.
func iswlFloorWords(s string) string {
	return iswlFloor.ReplaceAllString(s, `interest_sensitive_whole_life.accumulation_rate.floor ($1) must equal the guaranteed fund rate ($2) while excess interest buys paid-up additions: set them equal, or credit excess interest to the fund`)
}

// productType is how the engine names a product by its type ("a ul product
// splits …") after a message has named the product itself (everyProductStops).
var productType = regexp.MustCompile(`^(Product [^:]+: )an? [a-z_]+ product `)

// The run's refusals of a line on the statements and bases it is set up on
// (runner's checkLineBasis), which a save of an every-product file says too.
var (
	earnedGross   = regexp.MustCompile(`crediting earned_rate income gross: the financials' investment_income is .*$`)
	earnedPool    = regexp.MustCompile(`(?:earned_rate: portfolio|a crediting earned_rate on asset_portfolio financials) reads the asset pool's earned rate, (?:so give|but the financials') .*$`)
	loansOnAssets = regexp.MustCompile(`(?:line [^:]+: )?(?:[^: ]*: )?policy loans are not yet supported with investment_income: .*$`)
	noPortfolios  = regexp.MustCompile(`investment income is asset_portfolio but this projection selects no portfolios`)
	notALine      = regexp.MustCompile(`, not a line of the projection \(lines ([^)]*)\)`)
	noETIBasis    = regexp.MustCompile(`eti_election is 1 but the line has no nonforfeiture basis.*$`)
)

// lineBasisWords says them in the page's words.
func lineBasisWords(s string) string {
	s = earnedGross.ReplaceAllString(s, "the crediting rate is a gross earned rate, and the financial statements earn a fixed rate, which has no net and gross: choose Net, or statements whose investment income is from the asset portfolios")
	s = earnedPool.ReplaceAllString(s, "the crediting reads the portfolio's earned rate: choose financial statements whose investment income is from the asset portfolios")
	s = loansOnAssets.ReplaceAllString(s, "policy loans are not yet supported with investment income from the asset portfolios: choose financial statements with a fixed rate on reserves")
	s = noPortfolios.ReplaceAllString(s, "the investment income is from the asset portfolios, and this projection selects none")
	s = notALine.ReplaceAllString(s, ", not a product of this projection ($1)")
	return noETIBasis.ReplaceAllString(s, "a policy that stops paying takes extended term, which needs a nonforfeiture basis: choose one, or have it take the cash value")
}

// A treaty's numbers refused beside, or without, another.
var (
	treatyEffective = regexp.MustCompile(`(?:treaties\[\d+\] \(([^)]*)\): )?a ceding commission at inception needs effective \(the date it is paid\)`)
	treatyPair      = regexp.MustCompile(`(?:treaties\[\d+\] \(([^)]*)\): )?give ([a-z_]+) or ([a-z_]+), not both`)
)

// treatyPairWords says them by the treaty page's labels.
func treatyPairWords(s string) string {
	named := func(name string) string {
		if name == "" {
			return ""
		}
		return "treaty " + name + ": "
	}
	s = treatyEffective.ReplaceAllStringFunc(s, func(x string) string {
		return named(treatyEffective.FindStringSubmatch(x)[1]) + "a ceding commission is paid when the treaty starts: set " + treatyMeta["treaties[].effective"].Name + " to the valuation date or a date, or clear the commission"
	})
	return treatyPair.ReplaceAllStringFunc(s, func(x string) string {
		m := treatyPair.FindStringSubmatch(x)
		a, b := treatyMeta["treaties[]."+m[2]].Name, treatyMeta["treaties[]."+m[3]].Name
		if a == "" || b == "" {
			return x
		}
		return named(m[1]) + "give " + a + " or " + b + ", not both"
	})
}

// uiText is a message the engine wrote, in the page's words.
func uiText(msg string) message {
	full := yamlx.ShortMessage(msg)
	full = productType.ReplaceAllString(full, "${1}this product type ")
	full = lineBasisWords(full)
	full = holdingsFieldWords(full)
	full = readsIndex.ReplaceAllString(full, " reads index $1 from the index scenarios: choose ")
	full = readsTenor.ReplaceAllString(full, "reads a scenario rate: choose ")
	full = readsTenorN.ReplaceAllString(full, "reads the $1 scenario rate: choose ")
	full = needsScenario.ReplaceAllString(full, ": choose $1")
	full = strings.ReplaceAll(full, "a floater needs the interest rate scenarios: choose", "a floater reads a scenario rate: choose")
	full = strings.ReplaceAll(full, "is a floater, so give", "is a floater, which reads a scenario rate: choose")
	// An external asset's cash flows, named by the holdings file's
	// cashflow_id column (it has no input of its own to name).
	full = cashflowID.ReplaceAllString(full, "its cash flows ($1) have")
	full = nothingToScale.ReplaceAllStringFunc(full, nothingToScaleWords)
	full = noMethodWords(full)
	full = iswlFloorWords(full)
	full = premiumShareWords(full)
	full = reserveWords(full)
	full = nierWords(full)
	full = survivalWords(full)
	full = decoderWords(full)
	full = treatyPairWords(full)
	var refs []messageRef
	ref := func(key string, p keyPlace) {
		if !slices.ContainsFunc(refs, func(r messageRef) bool { return r.Key == key }) {
			refs = append(refs, messageRef{Key: key, Label: p.label, Where: p.where, Href: p.href})
		}
	}
	full = riderModeWords(full, func(k string) {
		if p, ok := placeOf(k); ok {
			ref(k, p)
		}
	})
	// A list item's missing key: "treaty yrt_1 has no share ceded (or band
	// from (retention), or band up to (layer limit))".
	full = listItemMissing.ReplaceAllStringFunc(full, func(s string) string {
		m := listItemMissing.FindStringSubmatch(s)
		label := func(k string) (string, bool) {
			p, ok := placeOf(m[1] + "[]." + k)
			if ok {
				ref(m[1]+"[]."+k, p)
			}
			return labelInSentence(p.label, false), ok
		}
		first, ok := label(m[4])
		if !ok {
			return s
		}
		what := itemWords[m[1]]
		if what == "" {
			what = "item"
		}
		name := m[3]
		if name == "" {
			n, _ := strconv.Atoi(m[2])
			name = "number " + strconv.Itoa(n+1)
		}
		out := what + " " + name + " has no " + first
		var alts []string
		for _, k := range strings.Split(m[5], " or ") {
			if k = strings.TrimSpace(k); k == "" {
				continue
			}
			l, ok := label(k)
			if !ok {
				return s
			}
			alts = append(alts, l)
		}
		if len(alts) > 0 {
			out += " (or " + strings.Join(alts, ", or ") + ")"
		}
		return out
	})
	// A list's item: "Option budget at renewal of strategy SP500_CAP".
	full = listItemKey.ReplaceAllStringFunc(full, func(s string) string {
		m := listItemKey.FindStringSubmatch(s)
		list := m[2]
		if list == "items" { // the expenses' or commissions' items
			list = m[1] + list
		}
		key := list + "[]" + m[5]
		p, ok := placeOf(key)
		for !ok && strings.Contains(key, ".") { // the nearest labeled key above it
			key = key[:strings.LastIndexByte(key, '.')]
			p, ok = placeOf(key)
		}
		if !ok || strings.HasSuffix(key, "[]") {
			return s
		}
		ref(key, p)
		what := itemWords[list]
		if what == "" {
			what = "item"
		}
		name := m[4]
		n, _ := strconv.Atoi(m[3])
		if name == "" {
			name = "number " + strconv.Itoa(n+1)
		}
		return p.label + " of " + what + " " + name
	})
	// "choose projection.scenarios.interest": the label, then where.
	full = chooseKey.ReplaceAllStringFunc(full, func(s string) string {
		m := chooseKey.FindStringSubmatch(s)
		p, ok := placeOf(m[1])
		if !ok {
			return s
		}
		ref(m[1], p)
		lead := strings.TrimSuffix(s, m[1])
		out := lead + labelInSentence(p.label, false)
		if p.where != "" {
			out += " " + p.where
		}
		return out
	})
	full = takesSetting.ReplaceAllStringFunc(full, func(s string) string {
		k := takesSetting.FindStringSubmatch(s)[1]
		p, ok := placeOf(k)
		if !ok {
			return s
		}
		ref(k, p)
		return strings.TrimSpace(`takes the setting "` + p.label + `" ` + p.where)
	})
	// Keep a header column or a valuation's group as the file writes it: a
	// group's "/" ("<block>/<category>") is not a path's.
	var kept []string
	full = quotedColumn.ReplaceAllStringFunc(full, func(s string) string {
		kept = append(kept, s)
		return "\x00" + strconv.Itoa(len(kept)-1) + "\x00"
	})
	text, title := messageWordsOf(full, ref, !fileMessage.MatchString(full))
	for i, s := range kept {
		mark := "\x00" + strconv.Itoa(i) + "\x00"
		text, title = strings.ReplaceAll(text, mark, s), strings.ReplaceAll(title, mark, s)
	}
	out := message{Text: text, Refs: refs}
	if title != text {
		out.Title = title
	}
	return out
}

// messageWordsOf replaces each key the message names, standing as a word of its
// own, by its label (ref is told each), and each path by its file name;
// text is the message so, title the same with the paths kept. A message
// led by a path and then a key or another path ("<projection file>:
// projection.scenarios.interest: <file>: reason") loses the leading path.
func messageWordsOf(msg string, ref func(string, keyPlace), shorten bool) (text, title string) {
	type tok struct {
		s, e int
		path bool
	}
	var toks []tok
	for i := 0; i < len(msg); {
		if !keyChar(msg[i]) {
			i++
			continue
		}
		j := i
		for j < len(msg) && keyChar(msg[j]) {
			j++
		}
		e := j
		for e > i && msg[e-1] == '.' { // a sentence's full stop
			e--
		}
		t := msg[i:e]
		toks = append(toks, tok{i, e, strings.ContainsAny(t, `/\`) || isFileExt(filepath.Ext(t))})
		i = j
	}
	// The leading path before a key or a path.
	skip := -1
	if shorten && len(toks) > 1 && toks[0].s == 0 && toks[0].path && strings.HasPrefix(msg[toks[0].e:], ": ") && toks[1].s == toks[0].e+2 {
		if _, ok := placeOf(msg[toks[1].s:toks[1].e]); ok || toks[1].path {
			skip = 0
		}
	}
	var tb, hb strings.Builder
	last := 0
	for n, t := range toks {
		word := msg[t.s:t.e]
		tb.WriteString(msg[last:t.s])
		hb.WriteString(msg[last:t.s])
		last = t.e
		switch {
		case n == skip:
			hb.WriteString(word)
			last = t.e + 2 // ": "
			hb.WriteString(": ")
		case t.path && !shorten:
			tb.WriteString(word)
			hb.WriteString(word)
		case t.path:
			tb.WriteString(filepath.Base(filepath.FromSlash(strings.ReplaceAll(word, `\`, "/"))))
			hb.WriteString(word)
		default:
			p, ok := placeOf(word)
			if !ok || !strings.ContainsAny(word, "._") || !strings.Contains(word, ".") && optionValues[word] {
				tb.WriteString(word)
				hb.WriteString(word)
				continue
			}
			ref(word, p)
			quoted := t.s > 0 && msg[t.s-1] == '"'
			tb.WriteString(labelInSentence(p.label, quoted || strings.TrimSpace(tb.String()) == ""))
			hb.WriteString(labelInSentence(p.label, quoted || strings.TrimSpace(hb.String()) == ""))
		}
	}
	tb.WriteString(msg[last:])
	hb.WriteString(msg[last:])
	return tb.String(), hb.String()
}

// isFileExt reports whether ext ends a file name a message names.
func isFileExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".yaml", ".yml", ".csv", ".txt", ".parquet", ".json", ".xlsx", ".tsv", ".dat", ".prn":
		return true
	}
	return false
}

// decoderWords is a YAML decoder's reason in the page's words.
func decoderWords(msg string) string {
	r := strings.NewReplacer(
		"string was used where mapping is expected", "this is not a description file (a line of text where its keys are expected)",
		"string was used where sequence is expected", "a single value where a list is expected",
		"sequence was used where mapping is expected", "a list where keys are expected",
		"mapping was used where sequence is expected", "keys where a list is expected",
	)
	return r.Replace(msg)
}

// uiMessage is an engine error as a page shows it: one message, its
// lines (an errors.Join's errors, each one line once the decoder's quote
// is cut) joined by "; ". A file that cannot be found or read
// (yamlx.FileError) keeps its path: the page names it as the product's
// file writes it (model.js fileError). nil is the empty message.
func uiMessage(err error) message {
	ms := uiMessages(err)
	switch len(ms) {
	case 0:
		return message{}
	case 1:
		return ms[0]
	}
	out := ms[0]
	for _, m := range ms[1:] {
		out.Text += "; " + m.Text
		if out.Title != "" || m.Title != "" {
			t0, t1 := out.Title, m.Title
			if t1 == "" {
				t1 = m.Text
			}
			if t0 == "" {
				t0 = out.Text
			}
			out.Title = t0 + "; " + t1
		}
		for _, r := range m.Refs {
			if !slices.ContainsFunc(out.Refs, func(x messageRef) bool { return x.Key == r.Key }) {
				out.Refs = append(out.Refs, r)
			}
		}
	}
	return out
}

// uiMessages are an engine error's messages as a page shows them: one per
// error it joins (and per line of a single error, its decoder quote cut),
// each in the page's words (uiText), each once.
func uiMessages(err error) []message {
	var out []message
	seen := map[string]bool{}
	var named *yamlx.NamedItemError
	errors.As(err, &named)
	var mixed *yamlx.MixedItemError
	errors.As(err, &mixed)
	for _, raw := range splitErr(err) {
		if mixed != nil && strings.Contains(raw, mixed.Error()) {
			if m := (message{Text: mixedItemWords(mixed)}); !seen[m.Text] {
				seen[m.Text] = true
				out = append(out, m)
			}
			continue
		}
		if named != nil && strings.Contains(raw, fmt.Sprintf("replacement %q %s", named.Name, named.Reason)) {
			// A sensitivity's change to one expense by name, said in words.
			if m := (message{Text: namedItemWords(named)}); !seen[m.Text] {
				seen[m.Text] = true
				out = append(out, m)
			}
			continue
		}
		if ms, ok := holdingsLoadWords(raw); ok {
			for _, m := range ms {
				if !seen[m.Text] {
					seen[m.Text] = true
					out = append(out, m)
				}
			}
			continue
		}
		var fe *yamlx.FileError
		lines := []string{raw}
		switch {
		case !errors.As(err, &fe) || !strings.Contains(raw, "cannot be"):
			lines = strings.Split(yamlx.ShortMessage(raw), "\n")
		case holdingsFormatError(raw):
			// A holdings format's errors, a table that cannot be found
			// among them: each its own message, the file's path kept.
			lines = strings.Split(raw, "\n")
		}
		item := "" // a list item's "treaties[0] (yrt_1): ", for the lines it joins
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				continue
			}
			// A list item's errors joined under one prefix: each later
			// missing key gets the item's prefix, so it is said as one.
			if m := listItemPrefix.FindString(l); m != "" {
				item = m
			} else if item != "" && strings.HasPrefix(l, "missing required key ") {
				l = item + l
			}
			m := uiText(l)
			if strings.Contains(l, " cannot be found") || strings.Contains(l, " cannot be read") {
				// The page names the file (model.js fileError); a product's
				// legacy settings file by its row's label (PJ2b), a holdings
				// field's table by the field's label.
				m = message{Text: holdingsFieldWords(strings.Replace(l, "statutory_basis: ", "Legacy US statutory settings file: ", 1))}
			}
			if !seen[m.Text] {
				seen[m.Text] = true
				out = append(out, m)
			}
		}
	}
	return out
}

// holdingsNotLoaded is the run's refusal of holdings that do not load
// (runner deriveStructure, "structure: the holdings do not load: %w"); a
// projection file's path may stand before the holdings' own reasons.
var (
	holdingsNotLoaded = regexp.MustCompile(`^(.*?)structure: the holdings do not load: (?:\S+\.ya?ml: )?`)
	holdingEnded      = regexp.MustCompile(`^asset (\S+)(?: matures \S+|: window_end_date \S+ is) on or before the valuation date\b`)
)

// holdingsLinkRef is where the holdings are seen: Assets › Holdings files.
var holdingsLinkRef = messageRef{Key: "holdings", Label: "Holdings files", Where: "on Assets › Holdings files", Href: "#/assets/holdings"}

// holdingsLoadWords says the run's refusal of holdings that do not load
// in the page's words (12-09 #4, 12-10 #13): the holdings that mature on
// or before the valuation date are one message, counted with a few of
// their ids and linked to the holdings files; each other reason is its
// own message. ok is false for any other error.
func holdingsLoadWords(raw string) (out []message, ok bool) {
	m := holdingsNotLoaded.FindStringSubmatchIndex(raw)
	if m == nil {
		return nil, false
	}
	var ended []string
	var others []message
	for i, l := range strings.Split(yamlx.ShortMessage(raw[m[1]:]), "\n") {
		l = strings.TrimSpace(l)
		if i > 0 {
			l = holdingsNotLoaded.ReplaceAllString(l, "")
		}
		if l == "" {
			continue
		}
		if e := holdingEnded.FindStringSubmatch(l); e != nil {
			ended = append(ended, e[1])
			continue
		}
		t := uiText(l)
		t.Text = "The holdings do not load: " + t.Text
		if t.Title != "" {
			t.Title = "The holdings do not load: " + t.Title
		}
		t.Refs = append(t.Refs, holdingsLinkRef)
		others = append(others, t)
	}
	if len(ended) > 0 {
		ids := strings.Join(ended, ", ")
		if len(ended) > 3 {
			ids = strings.Join(ended[:3], ", ") + " and " + strconv.Itoa(len(ended)-3) + " more"
		}
		verb := "holdings mature"
		if len(ended) == 1 {
			verb = "holding matures"
		}
		out = append(out, message{Text: strconv.Itoa(len(ended)) + " " + verb + " on or before the valuation date (" + ids +
			"). A holding must mature after the valuation date: take these out of the holdings file (see Assets › Holdings files).",
			Refs: []messageRef{holdingsLinkRef}})
	}
	return append(out, others...), true
}

// ofProduct is the engine's name for the product an error is of, at its start
// (a decoder's "line 1, column 1" is a place in a file).
var ofProduct = regexp.MustCompile(`^line ([^:,]+): `)

// projectionMessages are why the projection does not run as it is, one
// message each (uiMessages), a product called one.
func projectionMessages(err error) []message {
	ms := uiMessages(err)
	for i := range ms {
		ms[i].Text = ofProduct.ReplaceAllString(ms[i].Text, "Product $1: ")
	}
	return ms
}

// uiTexts are uiMessages' texts.
func uiTexts(err error) []string {
	out := []string{}
	for _, m := range uiMessages(err) {
		out = append(out, m.Text)
	}
	return out
}

// uiErr is uiMessage's text: what a response's error field holds; "" for
// nil.
func uiErr(err error) string {
	if err == nil {
		return ""
	}
	return uiMessage(err).Text
}

// plainMessage is an engine message in the page's words (uiText's text).
func plainMessage(msg string) string { return uiText(msg).Text }

// labelInSentence is a label as it reads in a sentence: lower case but at
// its start, an acronym ("COI table", "GLWB") kept.
func labelInSentence(label string, start bool) string { return compile.LabelInSentence(label, start) }

// plainMessages is plainMessage on each message.
func plainMessages(msgs []string) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = plainMessage(m)
	}
	return out
}

// uiMessagesOrEmpty is uiMessages, [] for none (a response's list).
func uiMessagesOrEmpty(err error) []message {
	if ms := uiMessages(err); ms != nil {
		return ms
	}
	return []message{}
}

// addErr adds an engine error's messages to a document's errors.
func (r *docResp) addErr(err error) {
	for _, m := range uiMessages(err) {
		r.Errors = append(r.Errors, m.Text)
		r.Messages = append(r.Messages, m)
	}
}
