package gui

// The endowment's Benefits block (SPEC_V12): survival benefits, the
// maturity benefit, the death benefit and the death benefit after a
// survival benefit, read back as one block. The page's values of the four
// keys are written as the file would hold them (emitField) and read
// through the loader (assumptions.ReadEndowment); the words are built from
// what it builds, rule by rule, each rule's condition from the page's. The
// widgets are web/endowment.js.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The Benefits block's keys, in the order the block draws them.
const (
	endowmentSurvivalKey = endowmentKeys + ".survival_benefits"
	endowmentMaturityKey = endowmentKeys + ".maturity_pct_of_face"
	endowmentDeathKey    = endowmentKeys + ".death_benefit"
	endowmentAfterKey    = endowmentKeys + ".face_after_survival_benefit"
)

// endowmentBlockKeys are the keys the block's read-back reads.
var endowmentBlockKeys = []string{endowmentSurvivalKey, endowmentMaturityKey, endowmentDeathKey, endowmentAfterKey}

// readEndowmentBlock writes the page's values of the block's keys (by
// key; a key not given is left out, the loader's default) as a file saved
// from the page writes them (emitGeneric) and reads the block through the
// loader.
func readEndowmentBlock(values map[string]any) (*assumptions.Endowment, error) {
	var fs []assumptionField
	for _, f := range endowmentFields {
		if !slices.Contains(endowmentBlockKeys, f.Key) {
			continue
		}
		if item, shape := listShape(f.Key); item != nil {
			f.Item, f.Shape = item, shape // as the liability schema has it: the list is written as saved
		}
		fs = append(fs, f)
	}
	text, err := emitGeneric(documentSchema{Fields: fs, Header: "#\n"}, values, "")
	if err != nil {
		return nil, err
	}
	return assumptions.ReadEndowment(text)
}

// describeEndowment is the Benefits block's read-back: value is the page's
// values of the block's keys, by key. For example "Plan MB20 pays 0.2 of
// face at the end of years 5, 10 and 15, and the full face at maturity.
// Every other plan pays nothing before maturity. Deaths pay the full face,
// including after a survival benefit."
func describeEndowment(_ assumptionField, _ string, value any, _ string) described {
	out := described{Errors: []describeError{}}
	values, _ := value.(map[string]any)
	e, err := readEndowmentBlock(values)
	if err != nil {
		for _, m := range splitErr(err) {
			out.Errors = append(out.Errors, describeError{Key: endowmentKeyIn(m), Message: m})
		}
		return out
	}
	survival := endowmentRules(values[endowmentSurvivalKey])
	maturity := endowmentRules(values[endowmentMaturityKey])
	schedules := e.SurvivalBenefits.Values()
	pcts := e.MaturityPct.Values()
	if len(schedules) != len(survival) {
		survival, schedules = nil, nil // set in the file in a form the page does not draw
	}
	if len(pcts) != len(maturity) {
		maturity, pcts = nil, nil
	}
	anySurvival := slices.ContainsFunc(schedules, func(s []assumptions.SurvivalBenefit) bool { return len(s) > 0 })

	var sentences []string
	flatMaturity := len(maturity) <= 1 && (len(maturity) == 0 || len(maturity[0].When) == 0)
	maturityWords := "the full face"
	if flatMaturity && len(pcts) == 1 {
		maturityWords = maturityWord(pcts[0])
	}
	switch {
	case len(schedules) == 0:
		sentences = append(sentences, "The policy pays "+maturityWords+" at maturity. Its survival benefits are set in the file as it stands.")
	case len(schedules) == 1 && len(survival[0].When) == 0:
		if !anySurvival {
			sentences = append(sentences, "The policy pays "+maturityWords+" at maturity, and no survival benefits before it.")
		} else {
			sentences = append(sentences, "The policy pays "+survivalScheduleWords(schedules[0])+", and "+maturityWords+" at maturity.")
		}
	default:
		for i, s := range schedules {
			subj, plural := subjectOf(survival, i)
			verb := " pays "
			if plural {
				verb = " pay "
			}
			w := subj + verb
			if len(s) == 0 {
				w += "nothing before maturity"
			} else {
				w += survivalScheduleWords(s)
			}
			if i == 0 && flatMaturity {
				w += ", and " + maturityWords + " at maturity"
			}
			sentences = append(sentences, w+".")
		}
	}
	if !flatMaturity {
		parts := make([]string, len(pcts))
		for i, x := range pcts {
			subj, _ := subjectOf(maturity, i)
			parts[i] = lowerFirst(subj) + ": " + maturityWord(x)
		}
		sentences = append(sentences, "At maturity, "+strings.Join(parts, "; ")+".")
	}
	switch {
	case e.DeathBenefit == "none":
		sentences = append(sentences, "Deaths pay nothing: a pure endowment.")
	case !anySurvival:
		sentences = append(sentences, "Deaths pay the face.")
	case e.FaceAfterSurvival == "reduced":
		sentences = append(sentences, "Deaths pay the face less the share of face already paid as survival benefits.")
	default:
		sentences = append(sentences, "Deaths pay the full face, including after a survival benefit.")
	}
	out.Text = strings.Join(sentences, " ")
	return out
}

// describeSurvivalBenefit is one survival benefit's words (a list item:
// {policy_year, pct_of_face}), read through the loader: "0.2 of face at
// the end of policy year 5".
func describeSurvivalBenefit(_ assumptionField, _ string, item map[string]any, _, _ string) described {
	out := described{Errors: []describeError{}}
	e, err := readEndowmentBlock(map[string]any{endowmentSurvivalKey: []any{map[string]any{"when": map[string]any{}, "value": []any{item}}}})
	if err != nil {
		for _, m := range splitErr(err) {
			out.Errors = append(out.Errors, describeError{Message: m})
		}
		return out
	}
	vs := e.SurvivalBenefits.Values()
	if len(vs) != 1 || len(vs[0]) != 1 {
		return out
	}
	sb := vs[0][0]
	out.Summary = shareWord(sb.PctOfFace) + " of face at the end of policy year " + strconv.Itoa(sb.PolicyYear)
	out.Text = "Pays " + out.Summary + " to the policies in force then."
	return out
}

// endowmentKeyIn is the block key a loader error names ("" for none).
func endowmentKeyIn(msg string) string {
	for _, k := range endowmentBlockKeys {
		if strings.Contains(msg, k) {
			return k
		}
	}
	return ""
}

// endowmentRules are a varies-by value's rules as the page holds them: no
// value, or no rules (a list saved empty), is one value for every policy
// (the loader's default, or the empty list); none for a value held as the
// file gave it (read from the in-force file).
func endowmentRules(v any) []rule {
	rules, err := decodeRules(v)
	if v == nil || err == nil && len(rules) == 0 {
		return []rule{{When: map[string]any{}}}
	}
	if err != nil || len(rules) == 1 && rules[0].Raw != nil {
		return nil
	}
	return rules
}

// maturityWord is a maturity benefit as a share of face: 1 is "the full
// face", 0 "nothing", 0.4 "0.4 of face".
func maturityWord(x float64) string {
	switch x {
	case 1:
		return "the full face"
	case 0:
		return "nothing"
	}
	return shareWord(x) + " of face"
}

// survivalScheduleWords is a survival benefit schedule in words, equal shares
// together, in the order they are first paid: "0.2 of face at the end of
// years 5, 10 and 15", "0.1 of face at the end of year 5 and 0.2 of face
// at the end of years 10 and 15".
func survivalScheduleWords(s []assumptions.SurvivalBenefit) string {
	var shares []float64
	years := map[float64][]string{}
	for _, b := range s {
		if _, ok := years[b.PctOfFace]; !ok {
			shares = append(shares, b.PctOfFace)
		}
		years[b.PctOfFace] = append(years[b.PctOfFace], strconv.Itoa(b.PolicyYear))
	}
	parts := make([]string, len(shares))
	for i, x := range shares {
		ys := years[x]
		word := "year "
		if len(ys) > 1 {
			word = "years "
		}
		parts[i] = shareWord(x) + " of face at the end of " + word + andList(ys)
	}
	return andList(parts)
}

// subjectOf is rule i's policies as a sentence's subject, and whether it
// is plural: "Plan MB20", "Plans MB20 and MB20L", "Policies with sex F",
// and for the last rule with no condition "Every other plan" (when every
// other rule is by plan) or "Every other policy".
func subjectOf(rules []rule, i int) (string, bool) {
	when := rules[i].When
	if len(when) == 0 {
		byPlan := len(rules) > 1
		for j, r := range rules {
			if j == i {
				continue
			}
			if _, ok := r.When["plan"]; !ok || len(r.When) != 1 {
				byPlan = false
			}
		}
		if byPlan {
			return "Every other plan", false
		}
		return "Every other policy", false
	}
	if plans, ok := when["plan"]; ok && len(when) == 1 {
		var names []string
		switch p := plans.(type) {
		case string:
			names = []string{p}
		case []any:
			for _, x := range p {
				names = append(names, fmt.Sprint(x))
			}
		}
		if len(names) == 1 {
			return "Plan " + names[0], false
		}
		if len(names) > 1 {
			return "Plans " + andList(names), true
		}
	}
	cond, err := emitWhen(when)
	if err != nil {
		return "Some policies", true
	}
	w := strings.TrimPrefix(whenWords(cond), "For ")
	w = strings.NewReplacer("[", "", "]", "").Replace(w)
	return "Policies with " + w, true
}
