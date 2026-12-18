package compile

// IFRS 17's risk adjustment supplied as an amount, said at each close with
// its change split over the steps of the analysis of change (IF2c §3.3):
// ifrs17_ra_split, a reads function over the lines' supplied amounts
// (ifrs17_ra_amount) on opening, on each step in the analysis of change's
// order and at the close. Before the non-financial assumptions step a
// line's amount moves with its PV of outflows, so the steps up to it carry
// the runoff, the contracts recognized in the period and the experience,
// and that step the rest of the change the user made.

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/reporting/plan"
)

// ifrs17RASplitFunction is ifrs17_ra_split: of: [<amounts>@opening, the
// amounts on each step of the analysis of change in its order, <amounts>]
// (the last read the close's). Its value is the lines' change since the
// opening (0 with none); it says one line per line at the close.
var ifrs17RASplitFunction = ReadsFunction{
	Spec: plan.FuncSpec{Name: "ifrs17_ra_split", TakesAbsent: true},
	Run: func(reads []Read, _ map[string]any) (float64, error) {
		total := 0.0
		for _, s := range raSplits(reads) {
			if s.hasOpening {
				total += s.close - s.opening
			}
		}
		return total, nil
	},
	Say: func(reads []Read, _ map[string]any) []string {
		var out []string
		for _, s := range raSplits(reads) {
			out = append(out, s.text())
		}
		return out
	},
}

// raSplit is one line's supplied amount at the close, its opening and the
// changes on the steps of the analysis of change (rung "" a change after
// the last step read).
type raSplit struct {
	line           string
	opening, close float64
	hasOpening     bool
	parts          []raSplitPart
}

type raSplitPart struct {
	rung   string
	change float64
}

// raByLine is a read's values by line (its scalars' owners).
func raByLine(r Read) map[string]float64 {
	out := map[string]float64{}
	if r.Absent == "" && r.Result != nil {
		for _, s := range r.Result.Scalars {
			out[s.Owner] += s.Value
		}
	}
	return out
}

// raSplits are the lines of the close's read, each with its opening and
// its changes step by step when the opening read has the line (a step read
// with no value is passed over).
func raSplits(reads []Read) []raSplit {
	if len(reads) == 0 || reads[len(reads)-1].Absent != "" {
		return nil
	}
	closing := raByLine(reads[len(reads)-1])
	var opening map[string]float64
	if _, rung, ok := plan.SplitRungRef(reads[0].Ref); ok && rung == "opening" {
		opening = raByLine(reads[0])
	}
	var out []raSplit
	for _, line := range slices.Sorted(maps.Keys(closing)) {
		s := raSplit{line: line, close: closing[line]}
		if o, ok := opening[line]; ok {
			s.hasOpening, s.opening = true, o
			prev := o
			for _, r := range reads[1 : len(reads)-1] {
				if r.Absent != "" {
					continue
				}
				_, rung, _ := plan.SplitRungRef(r.Ref)
				v := raByLine(r)[line]
				s.parts = append(s.parts, raSplitPart{rung: rung, change: v - prev})
				prev = v
			}
			s.parts = append(s.parts, raSplitPart{change: s.close - prev})
		}
		out = append(out, s)
	}
	return out
}

// raSplitWords are the steps of the analysis of change in a split's words
// (%s the signed change).
var raSplitWords = map[string]string{
	"model_setup":          "model changes %s",
	"expected":             "runoff %s (insurance revenue)",
	"new_business":         "contracts recognized in the period %s",
	"experience_liability": "experience %s",
	"experience_asset":     "asset experience %s",
	"non_economic":         "an assumption change %s (adjusts the CSM)",
	"economic":             "economic changes %s",
	"":                     "other changes %s",
}

// text is the close's line for the split.
func (s raSplit) text() string {
	head := s.line + ": the risk adjustment was supplied as an amount"
	if !s.hasOpening {
		return fmt.Sprintf("%s, %s at this close.", head, raAmountWord(s.close))
	}
	var parts []string
	for _, p := range s.parts {
		if math.Round(p.change) == 0 {
			continue
		}
		words, ok := raSplitWords[p.rung]
		if !ok {
			words = strings.ReplaceAll(p.rung, "_", " ") + " %s"
		}
		parts = append(parts, fmt.Sprintf(words, raSignedWord(p.change)))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s, %s, unchanged since the last close.", head, raAmountWord(s.close))
	}
	return fmt.Sprintf("%s. Its change of %s is split as %s.", head, raAmountWord(s.close-s.opening), listWords(parts, "and"))
}

// raAmountWord is an amount rounded, with thousands separators and a
// minus sign when negative.
func raAmountWord(x float64) string {
	if math.Round(x) < 0 {
		return "−" + thousands(-x)
	}
	return thousands(x)
}

// raSignedWord is a change rounded, signed.
func raSignedWord(x float64) string {
	if math.Round(x) < 0 {
		return raAmountWord(x)
	}
	return "+" + thousands(x)
}

// listWords joins phrases as a list with conj: "a", "a and b", "a, b,
// and c" (conj "and"; "or" for "a, b, or c").
func listWords(xs []string, conj string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	case 2:
		return xs[0] + " " + conj + " " + xs[1]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + ", " + conj + " " + xs[len(xs)-1]
}
