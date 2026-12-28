package compile

// The close's one note on the actual amounts it takes as expected (owner,
// 2026-12-12): each cohort's node says, per product and item, that no
// actual amount is given (IFRS17ExpectedPremiumsText,
// IFRS17ExpectedAmountsText); the close folds them into one line
// (ifrs17FoldExpected, called by RunInformation), in the place of the
// first. With no actuals at all it reads IFRS17NoActualsText; otherwise it
// names what is missing, by product.

import (
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// IFRS17NoActualsText is the close's one note when its actuals give none
// of the items of the period.
const IFRS17NoActualsText = "No actuals are given; expected amounts are used."

// IFRS17ExpectedNoteLine matches the close's one note (IFRS17ExpectedNote,
// with what the cohorts add after it, ifrs17FoldNotes), for a page
// that looks for it.
var IFRS17ExpectedNoteLine = regexp.MustCompile(`^No actual(?:s| .+?) are given(?: for .+)?; expected amounts are used\.(?: (?:` + ifrs17Notes[0].head + `|` + ifrs17Notes[1].head + `|` + ifrs17Notes[2].head + `|` + ifrs17Notes[3].head + `).+)?$`)

// IFRS17ExpectedLine matches a close's information on amounts taken as
// expected: the one note, or the lines per product and item a close run
// before it keeps (IFRS17ExpectedPremiumsText, IFRS17ExpectedAmountsText).
var IFRS17ExpectedLine = regexp.MustCompile(IFRS17ExpectedNoteLine.String() + "|" + ifrs17ExpectedPremiumsLine.String() + "|" + ifrs17ExpectedAmountsLine.String())

// ifrs17ActualsStep is the IFRS 17 plan's actuals step (its scalars are
// actuals.<item>, actualsResult); ifrs17ActualKinds are the items a
// cohort takes as expected when none is given, in words and in the order
// the note names them, with the actuals file's item of each.
const ifrs17ActualsStep = "actuals"

var ifrs17ActualKinds = []struct{ words, item string }{
	{"premiums", "premiums"},
	{"investment components", "investment_components"},
	{"claims", "claims"},
	{"expenses", "expenses"},
	{"insurance acquisition cash flows", "acquisition"},
}

// The nodes' lines, read back: a product and the item's words.
var (
	ifrs17ExpectedPremiumsLine = regexp.MustCompile("^" + strings.Replace(regexp.QuoteMeta(IFRS17ExpectedPremiumsText("LINE")), "LINE", "(.+)", 1) + "$")
	ifrs17ExpectedAmountsLine  = regexp.MustCompile("^" + strings.NewReplacer("LINE", "(.+)", "WHAT", "(.+)").Replace(regexp.QuoteMeta(IFRS17ExpectedAmountsText("LINE", "WHAT"))) + "$")
)

// ifrs17ExpectedOf reads a node's line on an item taken as expected: its
// product and the item's index in ifrs17ActualKinds.
func ifrs17ExpectedOf(s string) (line string, kind int, ok bool) {
	if m := ifrs17ExpectedPremiumsLine.FindStringSubmatch(s); m != nil {
		return m[1], 0, true
	}
	if m := ifrs17ExpectedAmountsLine.FindStringSubmatch(s); m != nil {
		for i, k := range ifrs17ActualKinds {
			if k.words == m[2] {
				return m[1], i, true
			}
		}
	}
	return "", 0, false
}

// ifrs17ActualsGiven are the actuals items the close's actuals step gives
// for any product or cohort.
func ifrs17ActualsGiven(rep *rungraph.Report) map[string]bool {
	given := map[string]bool{}
	for _, n := range rep.Nodes {
		o, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		if r, ok := o.(*Result); ok {
			for _, s := range r.Scalars {
				if item, ok := strings.CutPrefix(s.Name, ifrs17ActualsStep+"."); ok {
					given[item] = true
				}
			}
		}
	}
	return given
}

// ifrs17FoldExpected replaces the nodes' lines on items taken as expected
// with the close's one note, in the place of the first; lines without one
// are returned as they are.
func ifrs17FoldExpected(lines []string, given map[string]bool) []string {
	at := -1
	missing := map[string][]bool{}
	var order []string
	out := make([]string, 0, len(lines))
	for _, s := range lines {
		l, k, ok := ifrs17ExpectedOf(s)
		if !ok {
			out = append(out, s)
			continue
		}
		if at < 0 {
			at = len(out)
		}
		if missing[l] == nil {
			missing[l] = make([]bool, len(ifrs17ActualKinds))
			order = append(order, l)
		}
		missing[l][k] = true
	}
	if at < 0 {
		return lines
	}
	return slices.Insert(out, at, IFRS17ExpectedNote(order, missing, given))
}

// IFRS17ExpectedNote is the close's one note on the items it takes as
// expected: missing, by product (in order), says which of
// ifrs17ActualKinds each lacks; given are the actuals items the close's
// actuals give for any product. No actuals at all: IFRS17NoActualsText.
// Otherwise one sentence naming what is missing for which products
// ("No actual claims or expenses are given for bm_fia and bm_spia;
// expected amounts are used.").
func IFRS17ExpectedNote(order []string, missing map[string][]bool, given map[string]bool) string {
	every := func(ks []bool) bool { return !slices.Contains(ks, false) }
	all := true
	for _, l := range order {
		all = all && every(missing[l])
	}
	anyKind := false
	for _, k := range ifrs17ActualKinds {
		anyKind = anyKind || given[k.item]
	}
	if all && !anyKind {
		if len(given) == 0 {
			return IFRS17NoActualsText
		}
		// The actuals give only other items (outstanding claims).
		return "No actual " + kindWords(missing[order[0]]) + " are given; expected amounts are used."
	}
	// The products by what they lack, in the order first said.
	type clause struct {
		kinds []bool
		lines []string
	}
	var clauses []*clause
	for _, l := range order {
		i := slices.IndexFunc(clauses, func(c *clause) bool { return slices.Equal(c.kinds, missing[l]) })
		if i < 0 {
			clauses = append(clauses, &clause{kinds: missing[l]})
			i = len(clauses) - 1
		}
		clauses[i].lines = append(clauses[i].lines, l)
	}
	parts := make([]string, len(clauses))
	for i, c := range clauses {
		what := "actual " + kindWords(c.kinds)
		if every(c.kinds) {
			what = "actuals"
		}
		parts[i] = "no " + what + " are given for " + listWords(c.lines, "and")
	}
	// Two clauses take a comma too: each names its own products.
	text := listWords(parts, "and")
	if len(parts) == 2 {
		text = parts[0] + ", and " + parts[1]
	}
	return "N" + text[1:] + "; expected amounts are used."
}

// kindWords are the kinds a product lacks, in words ("claims or
// expenses").
func kindWords(ks []bool) string {
	var words []string
	for i, k := range ifrs17ActualKinds {
		if ks[i] {
			words = append(words, k.words)
		}
	}
	return listWords(words, "or")
}
