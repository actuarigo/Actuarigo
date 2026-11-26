package gui

// An external class's Credit words (AC3d), on the class describers
// (describe_class.go): where Apply defaults is Yes the default rate cuts
// each projected payment, so the formula line says so and the read-back
// says how many holdings it is Yes for and the rates, in basis points.

import (
	"fmt"
	"slices"
	"strings"
)

// externalCreditFormula is the formula line: the portfolio's default
// method does not apply, the vendor's flows do.
func externalCreditFormula() described {
	var w words
	w.say("Where Apply defaults is Yes, the default rate × the year's multiplier cuts each projected payment, and the vendor's flows must carry no default loss of their own.")
	return w.done()
}

// bpsRange is the rates' range in basis points ("5 bps", "5 to 200 bps").
func bpsRange(rates []float64) string {
	lo, hi := slices.Min(rates), slices.Max(rates)
	if bps(lo) == bps(hi) {
		return bps(lo)
	}
	return strings.TrimSuffix(bps(lo), " bps") + " to " + bps(hi)
}

// ruleNumbers are the numbers a page's value of a rules key gives, one per
// rule (a rule scaling the base's value by an operator gives none).
func ruleNumbers(v any) []float64 {
	rules, _ := v.([]any)
	var out []float64
	for _, r := range rules {
		if m, ok := r.(map[string]any); ok {
			if x, err := num(m["value"]); err == nil {
				out = append(out, x)
			}
		}
	}
	return out
}

// describeExternalCredit is the read-back: the holdings defaults are
// applied to, then the rates.
func describeExternalCredit(c *classContext, values map[string]any) described {
	var w words
	s := c.ext
	if s == nil || !s.Exists {
		return c.noRecords()
	}
	yes := 0
	for v, n := range s.counts["apply_defaults"] {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "y", "yes", "true":
			yes += n
		}
	}
	switch {
	case yes == 0:
		w.say("Defaults are applied to ")
		w.bold("no holdings")
		w.say(": the vendor's flows are used as they are.")
		return w.done()
	case yes == s.Records:
		w.say("Defaults are applied to ")
		w.bold("every holding")
		w.say(".")
	default:
		w.say("Defaults are applied to ")
		w.bold(fmt.Sprintf("%s of %s holdings", thousands(int64(yes)), thousands(int64(s.Records))))
		w.say("; the others keep the vendor's flows as they are.")
	}
	net := "none"
	if xs := ruleNumbers(values["defaults.rate"]); len(xs) > 0 {
		net = bpsRange(xs) + " a year"
	}
	if f := s.Fields["default_rate"]; f != nil && f.Min != nil && f.Max != nil && f.Count > 0 && f.Blanks < s.Records {
		w.say(" A holding's own rate (" + bpsRange([]float64{*f.Min, *f.Max}) + " a year) is used where it has one, else the net default rate (")
		w.bold(net)
		w.say(").")
	} else {
		w.say(" The net default rate is ")
		w.bold(net)
		w.say(".")
	}
	return w.done()
}
