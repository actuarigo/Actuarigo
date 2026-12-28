package gui

// Company set rates › Crediting (SPEC_V15): a fixed account's crediting
// rules (an FDA's and a UL's crediting, an ISWL's accumulation rate) drawn
// as one block by web/crediting.js: how often the rate is declared and the
// guaranteed minimum (contractual), the current (stub) rate with the
// in-force file's current rates, the renewal rate (declared, scenario,
// earned rate, or the current rate maintained), the new business rate and
// the ceiling, then the block's read-back (describeCrediting, under the
// rules' key in describers). An ISWL adds its guaranteed fund rate, drawn
// by the same widget (draws).

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// widgetCrediting draws the crediting block (web/crediting.js); its
// read-back's extra is the page's in-force context (creditingCtx keys).
const widgetCrediting = "crediting"

// The page's context the block's read-back is given beside the block's
// values (web/crediting.js): what the in-force file holds of current
// rates. Not liability keys: never written to the file.
const (
	// creditingCtxColumn is where the in-force file's credited_rate is read
	// ("" while the format does not read it).
	creditingCtxColumn = "$crediting.current_column"
	// creditingCtxBlanks is the records whose current rate is blank;
	// absent while unknown.
	creditingCtxBlanks = "$crediting.current_blanks"
)

// iswlGuaranteedRateKey is ISWL's guaranteed fund rate, drawn in its
// crediting block.
const iswlGuaranteedRateKey = "interest_sensitive_whole_life.guaranteed_rate"

// creditingSection is the Crediting rates page of the rules at key
// (UI01_3a, mockup ul_crediting_page): one block whose widget draws its
// own kit groups (Current rate, Renewal rate, Guarantee, New sales; with
// years, a MYGA's guarantee period in years while it holds; draws, the
// other keys it draws, each an item of the block too: ISWL's guaranteed
// fund rate), the blocks after it (UL's account value bonus), then the
// Read-back.
func creditingSection(key string, years *shownWhen, draws []string, after ...layoutBlock) []layoutBlock {
	it := layoutItem{Kind: itemField, Key: key, BlankStart: true, GuaranteeYears: years}.
		rows(widgetCrediting, draws...).parts(creditingParts...)
	items := []layoutItem{it}
	for _, k := range draws { // placed, and drawn on its own while searching
		items = append(items, blankStart(k).label("Guaranteed fund rate").varied().
			help("The guaranteed fund grows at this rate; it is a separate fund, not a minimum on the credited rate."))
	}
	rb := blockReadBack(key, append([]string{key}, draws...)...)
	rb.Extra = widgetCrediting
	// The account value at the valuation date is on Current balances
	// (CB1, balances.go).
	out := []layoutBlock{{Heading: "Crediting", Groups: true, Items: items}}
	out = append(out, after...)
	return append(out, layoutBlock{Heading: "Read-back", Items: []layoutItem{rb}})
}

// creditingParts are a crediting block's inner keys, as its groups name
// them.
var creditingParts = []itemPart{
	{"stub", "Current credited rate"}, {"issue", "New business credited rate"}, {"renewal", "Renewal rate"},
	{"guarantee_months", "Guarantee period"}, {"floor", "Guaranteed minimum rate"}, {"ceiling", "Ceiling rate"},
	{"hold_stub", "Keep the current rate"}, {"scenario", "Scenario"},
}

// describeCrediting is the Crediting block's read-back: value is the
// page's values of the block's keys, by key, with the page's context
// (creditingCtx keys). For example "Policies earn 0.0425 to the end of
// their 12-month period, then the 5-year scenario rate less 0.01, never
// below the guaranteed 0.01 or above 0.2. New sales start at 0.045."
func describeCrediting(f assumptionField, product string, value any, key string) described {
	out := described{Errors: []describeError{}}
	values, _ := value.(map[string]any)
	v := values[f.Key]
	if v == nil {
		return out
	}
	one := oneValue(v)
	if one == nil {
		rules, _ := v.([]any)
		out.Text = fmt.Sprintf("The crediting varies by policy (%d rules): each rule's rates are set in its own row.", len(rules))
		return out
	}
	one, reads := creditingReads(one)
	text, err := emitCrediting(one)
	if err == nil {
		var c assumptions.AVCrediting
		c, err = assumptions.ReadCrediting([]byte(text), f.Key)
		if err == nil {
			out.Text = creditingWords(c, values, product, reads)
			return out
		}
	}
	for _, m := range splitErr(err) {
		out.Errors = append(out.Errors, describeError{Key: f.Key, Message: m})
	}
	return out
}

// creditingLeaves are the numbers of a crediting block that a policy can have
// its own of, by key (renewal.spread), as the loader declares them.
var creditingLeaves = sync.OnceValue(func() []string {
	var out []string
	for _, n := range assumptions.BlockNumbers() {
		if n.Block == assumptions.CreditingBlocks[0] {
			out = append(out, n.Key)
		}
	}
	return out
})

// creditingReads is the rules with each number read per policy
// ({from_inforce: a, default: d}, {from_table: f}, which ReadCrediting's
// plain decode does not take; the loader reads it per record,
// assumptions/blockleaves.go) set to its blank cells' number, else left out
// (the loader's own blank; a rate 0, as a source with nothing in it is another
// rate's), for the words, and the reads by key (renewal.spread); the rules as given without
// one.
func creditingReads(one any) (any, map[string]assumptions.ReadSource) {
	m, ok := one.(map[string]any)
	if !ok {
		return one, nil
	}
	m = maps.Clone(m)
	reads := map[string]assumptions.ReadSource{}
	for _, key := range creditingLeaves() {
		in, k := m, key
		if src, part, nested := strings.Cut(key, "."); nested {
			if in, ok = m[src].(map[string]any); !ok {
				continue
			}
			in, k = maps.Clone(in), part
			m[src] = in
		}
		r, _ := in[k].(map[string]any)
		s := assumptions.ReadSource{Column: stringOf(r["from_inforce"]), Table: stringOf(r["from_table"])}
		if s.Column == "" && s.Table == "" {
			continue
		}
		delete(in, k)
		if k == "rate" {
			in[k] = 0.0
		}
		if d, err := num(r["default"]); r["default"] != nil && err == nil {
			s.Default, s.HasDefault, in[k] = d, true, d
		}
		reads[key] = s
	}
	if is, _ := m["issue"].(map[string]any); len(is) == 0 { // blank: the renewal rate's
		for _, part := range []string{".rate", ".scalar", ".spread"} {
			if s, ok := reads["renewal"+part]; ok {
				reads["issue"+part] = s
			}
		}
	}
	return m, reads
}

// creditingWords is the crediting in words, with what the in-force file
// holds of current rates (values' creditingCtx keys) and the numbers read
// per policy (reads, by key).
func creditingWords(c assumptions.AVCrediting, values map[string]any, product string, reads map[string]assumptions.ReadSource) string {
	column, _ := values[creditingCtxColumn].(string)
	blanks, known := ctxCount(values[creditingCtxBlanks])
	period := fmt.Sprintf("%d-month period", c.GuaranteeMonths)
	if s, ok := reads["guarantee_months"]; ok {
		period = "guarantee period (" + readWords(s, nil) + ")"
	}
	stub, renewal, issue := creditReadWords(c.Stub, reads, "stub"), creditReadWords(c.Renewal, reads, "renewal"), creditReadWords(c.Issue, reads, "issue")
	var first string
	switch {
	case c.HoldStub && column != "" && known && blanks == 0:
		first = "Policies keep their current rate from the in-force file for the whole projection"
	case c.HoldStub && column != "":
		first = "Policies keep their current rate from the in-force file (" + stub + " where none is given) for the whole projection"
	case c.HoldStub:
		first = "Policies keep their current rate, " + stub + ", for the whole projection"
	case column != "" && known && blanks == 0:
		first = "Policies keep their current rate from the in-force file to the end of their " + period + ", then " + renewal
	case column != "":
		first = "Policies keep their current rate from the in-force file (" + stub + " where none is given) to the end of their " + period + ", then " + renewal
	default:
		first = "Policies earn " + stub + " to the end of their " + period + ", then " + renewal
	}
	bounds := ", never below the guaranteed " + shareWord(c.Floor)
	if floor, ok := reads["floor"]; ok {
		bounds = ", never below each policy's guaranteed minimum from the in-force file"
		if floor.Table != "" {
			bounds = ", never below each policy's guaranteed minimum from the table " + filepath.Base(floor.Table)
		}
		if floor.HasDefault {
			bounds += " (" + shareWord(floor.Default) + " where none is given)"
		}
	}
	if s, ok := reads["ceiling"]; ok {
		bounds += " or above a ceiling " + readWords(s, shareWord)
	} else if c.Ceiling != nil {
		bounds += " or above " + shareWord(*c.Ceiling)
	}
	sentences := []string{first + bounds + "."}
	if product == projection.ProductISWL {
		if v, one := pageSingle(values[iswlGuaranteedRateKey]); !one {
			sentences = append(sentences, "The guaranteed fund grows at a rate that varies by policy.")
		} else if r, ok := v.(float64); ok {
			sentences = append(sentences, "The guaranteed fund grows at "+shareWord(r)+".")
		}
	}
	switch {
	case c.NoIssue:
		sentences = append(sentences, "A policy issued in the projection has no first rate: give the at-issue rate.")
	case c.HoldStub:
		sentences = append(sentences, "New sales start at "+issue+" and keep it.")
	case c.Issue != c.Renewal || issue != renewal:
		sentences = append(sentences, "New sales start at "+issue+".")
	}
	return strings.Join(sentences, " ")
}

// creditWords is a crediting source in words: "0.0425", "the 5-year
// scenario rate less 0.01", "0.9 × the net earned rate (NIER) plus 0.005".
func creditWords(s scenarios.RateSource) string { return creditReadWords(s, nil, "") }

// creditReadWords is creditWords for the rules' source at key, the numbers
// of it read per policy (reads) named with where they come from.
func creditReadWords(s scenarios.RateSource, reads map[string]assumptions.ReadSource, key string) string {
	var w string
	switch {
	case s.Portfolio && s.Gross:
		w = "the gross earned rate"
	case s.Portfolio:
		w = "the net earned rate (NIER)"
	case s.ReadsScenario():
		w = "the " + tenorWords(s.Tenor) + " scenario rate"
	default:
		if r, ok := reads[key+".rate"]; ok {
			return "a rate " + readWords(r, shareWord)
		}
		return shareWord(s.Rate)
	}
	if r, ok := reads[key+".scalar"]; ok {
		w += " × a scale " + readWords(r, nil)
	} else if s.Scalar != 0 && s.Scalar != 1 {
		w = timesWord(s.Scalar) + " × " + w
	}
	r, ok := reads[key+".spread"]
	switch {
	case ok:
		w += " plus a spread " + readWords(r, shareWord)
	case s.Spread < 0:
		w += " less " + shareWord(-s.Spread)
	case s.Spread > 0:
		w += " plus " + shareWord(s.Spread)
	}
	return w
}

// tenorWords is a tenor as an adjective: 5y is 5-year, 3m 3-month.
func tenorWords(t string) string {
	if n, ok := strings.CutSuffix(t, "y"); ok {
		return n + "-year"
	}
	if n, ok := strings.CutSuffix(t, "m"); ok {
		return n + "-month"
	}
	return t
}
