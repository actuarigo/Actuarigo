package gui

// The words of the structured classes' (CMBS, CLO, ABS, Structured) Principal,
// Coupon and Calls pages that have no equivalent in the loans' or bonds'
// (AC3c), in the class describers' form (describe_class.go): the payment
// rule, the window ends read-back, the floating rule in a tranche's words
// and the calls' rule. The balloon extension's formula is the loans' (it
// words a CMBS's); the Coupon read-back is the loans' too.

import (
	"strings"

	"github.com/actuarigo/actuarigo/assets"
)

// structuredType reports whether typ is a CMBS, CLO, ABS or Structured class.
func structuredType(typ string) bool {
	return typ == assets.ClassStructured || typ == assets.ClassCMBS || typ == assets.ClassCLO || typ == assets.ClassABS
}

func describeWindowFormula(_ *classContext, _ map[string]any) described {
	var w words
	w.say("Principal is paid in equal parts on the payment dates from the ")
	w.bold("window start")
	w.say(" (a CLO: the first after its ")
	w.bold("reinvestment end")
	w.say(") to the ")
	w.bold("window end")
	w.say(".")
	return w.done()
}

func describeTrancheCallFormula(_ *classContext, _ map[string]any) described {
	var w words
	w.say("The balance left is repaid at par on the first payment date on or after the ")
	w.bold("expected call date")
	w.say(". It is part of the expected schedule the book yield and market spread are solved on.")
	return w.done()
}

// describeWindows is the Principal read-back: the earliest and latest window
// end and, for a CLO, how many tranches are still reinvesting.
func describeWindows(c *classContext, _ map[string]any) described {
	if c.bonds == nil {
		return c.noRecords()
	}
	first, last := "", ""
	reinvests, latest := 0, ""
	for i := range c.bonds {
		b := &c.bonds[i]
		if !b.Maturity.IsZero() {
			d := b.Maturity.Format("2006-01-02")
			if first == "" || d < first {
				first = d
			}
			if d > last {
				last = d
			}
		}
		if b.Structured != nil && !b.Structured.ReinvestmentEnd.IsZero() {
			reinvests++
			if d := b.Structured.ReinvestmentEnd.Format("2006-01-02"); d > latest {
				latest = d
			}
		}
	}
	var w words
	one, many := classNoun(c.typ)
	noun := many
	if len(c.bonds) == 1 {
		noun = one
	}
	w.bold(thousands(int64(len(c.bonds))))
	w.say(" " + noun)
	switch {
	case first == "":
		w.say(" have no window end.")
	case first == last:
		w.say(": the window ends " + first + ".")
	default:
		w.say(": the window ends run from ")
		w.bold(first)
		w.say(" to ")
		w.bold(last)
		w.say(".")
	}
	if reinvests > 0 {
		w.say(" ")
		w.bold(thousands(int64(reinvests)))
		w.say(" " + map[bool]string{true: "has a reinvestment end", false: "have a reinvestment end, the latest"}[reinvests == 1] + " ")
		w.bold(latest)
		w.say(": no principal is paid on them before it.")
	}
	return w.done()
}

// yellowNoteText is a structured class page's one note: how many of its
// tranches are rated below A (the letters in any case; a blank counts), in
// AM3d's words ("" for none).
func yellowNoteText(bonds []assets.Bond) string {
	n := 0
	for i := range bonds {
		b := bonds[i]
		b.Rating = strings.ToUpper(strings.TrimSpace(b.Rating))
		if b.BelowYellowLine() {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "1 tranche " + assets.YellowLineMessage
	}
	return thousands(int64(n)) + " tranches " + assets.YellowLineMessage
}
