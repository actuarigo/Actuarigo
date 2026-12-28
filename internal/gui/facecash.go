package gui

// The read-backs of the traditional life products' face amount over time
// (death_benefit) and cash value paid on lapse (cash_values), SPEC_V1:
// each varies-by rule's value is read through the loader
// (assumptions.ReadDeathBenefit, ReadCashValue) and the words are built
// from what it builds. The widgets are web/facecash.js.

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// faceDefaultWords is a death benefit left blank: the engine's default.
const faceDefaultWords = "Each policy's own face growth from the in-force file, monthly compound; level where the file has none."

// cashDefaultWords is a cash value left blank: the engine's default.
const cashDefaultWords = "A lapsing policy is paid the nonforfeiture minimum, or nothing when the run has no nonforfeiture basis."

// describeDeathBenefit puts a death_benefit value (the page's rule list)
// in words, rule by rule.
func describeDeathBenefit(f assumptionField, _ string, value any, key string) described {
	return describeRules(f, value, key, faceDefaultWords, func(raw []byte) (string, error) {
		s, reads, err := assumptions.ReadDeathBenefit(raw)
		if err != nil {
			return "", err
		}
		return faceWords(s, reads), nil
	})
}

// describeCashValues puts a cash_values value (the page's rule list) in
// words, rule by rule.
func describeCashValues(f assumptionField, _ string, value any, key string) described {
	return describeRules(f, value, key, cashDefaultWords, func(raw []byte) (string, error) {
		s, reads, err := assumptions.ReadCashValue(raw)
		if err != nil {
			return "", err
		}
		if src, ok := reads.Source("pct_of_face.by_policy_year"); ok {
			w := "a share of face by policy year"
			if s.Interpolate {
				w = "a share of face growing monthly to each year-end's, by policy year"
			}
			return "A lapsing policy is paid " + w + ", " + readWords(src, shareWord) + ".", nil
		}
		return "A lapsing policy is paid " + cashWords(s) + ".", nil
	})
}

// describeRules reads each rule's value as the file would hold it (the
// field's emitter) through read, and joins the words: one rule for every
// policy as it is; several, each after its condition ("For plan WL10:
// ...", the last "Every other policy: ..."). Blank (no rule, or one rule
// with no value) is blank's words. A rule held as the file gave it (read
// from the in-force file) is named so.
func describeRules(f assumptionField, value any, key, blank string, read func([]byte) (string, error)) described {
	out := described{Errors: []describeError{}}
	if value == nil {
		out.Text = blank
		return out
	}
	rules, err := decodeRules(value)
	if err != nil {
		out.Errors = errorsAt(key, []string{key + ": " + uiErr(err)})
		return out
	}
	if len(rules) == 0 || len(rules) == 1 && len(rules[0].When) == 0 && rules[0].Value == nil && rules[0].Raw == nil {
		out.Text = blank
		return out
	}
	var parts, msgs []string
	for i, r := range rules {
		var words string
		if r.Raw != nil {
			words = "set in the file as it stands."
		} else {
			text, err := emitValue(f.Kind, r.Value, "")
			if err == nil {
				words, err = read([]byte(text))
			}
			if err != nil {
				for _, m := range splitErr(err) {
					msgs = append(msgs, ruleKey(key, i, len(rules))+": "+m)
				}
				continue
			}
		}
		if len(rules) == 1 && len(r.When) == 0 {
			parts = append(parts, words)
			continue
		}
		cond, err := emitWhen(r.When)
		if err != nil {
			msgs = append(msgs, ruleKey(key, i, len(rules))+": "+uiErr(err))
			continue
		}
		parts = append(parts, whenWords(cond)+": "+lowerFirst(words))
	}
	if len(msgs) > 0 {
		out.Errors = errorsAt(key, msgs)
		return out
	}
	out.Text = strings.Join(parts, " ")
	return out
}

// ruleKey names a rule in an error: the field's key, with the rule's
// number when there are several.
func ruleKey(key string, i, n int) string {
	if n == 1 {
		return key
	}
	return key + " (rule " + strconv.Itoa(i+1) + ")"
}

// whenWords is a rule's condition (emitWhen's "plan: WL10, sex: F, ") in
// words: "For plan WL10, sex F"; none is "Every other policy".
func whenWords(cond string) string {
	cond = strings.TrimSuffix(strings.TrimSpace(cond), ",")
	if cond == "" {
		return "Every other policy"
	}
	// A condition's key is a field of the policy or an in-force attribute
	// the user named: its words, not the key (graded_schedule is "graded
	// schedule").
	cond = whenKey.ReplaceAllStringFunc(cond, func(m string) string {
		return strings.ReplaceAll(m, "_", " ")
	})
	r := strings.NewReplacer(": ", " ", `"`, "")
	return "For " + r.Replace(cond)
}

// whenKey is a condition's key in emitWhen's text, with what comes before
// it and its colon.
var whenKey = regexp.MustCompile(`(^|, )[A-Za-z_][A-Za-z0-9_]*: `)

// lowerFirst is s with its first letter lower case, after a rule's
// condition ("For plan WL10: face is level"); a cash value's sentence
// keeps its own.
func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// faceWords is a death benefit in words: "Face is level at the face at
// issue.", "Face grows at each policy's own rate, simple, at each
// anniversary, through policy year 10, never above 1.5 times the face at
// issue.", or a schedule by policy year. reads are its numbers read per
// policy, said with their source ("through a policy year set per policy by
// rules on sex").
func faceWords(s *assumptions.DeathBenefitSpec, reads assumptions.ItemReads) string {
	if src, ok := reads.Source("face_by_policy_year"); ok {
		return "Face is set by policy year as a multiple of the face at issue, " + readWords(src, timesWord) + "."
	}
	if s.FaceByPolicyYear != nil {
		if len(s.FaceByPolicyYear) == 1 && s.FaceByPolicyYear[0] == 1 {
			return "Face is level: the face at issue for the life of the policy."
		}
		return "Face is set by policy year as a multiple of the face at issue: " + yearsWords(s.FaceByPolicyYear, timesWord, false) + "."
	}
	basis, step := "compound", "monthly"
	if s.Simple {
		basis = "simple"
	}
	if s.Annual {
		step = "at each anniversary"
	}
	w := "Face grows at each policy's own rate, " + basis + ", " + step
	if src, ok := reads.Source("face_growth.to_policy_year"); ok {
		w += ", through a policy year " + readWords(src, nil)
	} else if s.ToPolicyYear > 0 {
		w += ", through policy year " + strconv.Itoa(s.ToPolicyYear)
	}
	if src, ok := reads.Source("face_growth.max_multiple"); ok {
		w += ", never above a multiple of the face at issue " + readWords(src, timesWord)
	} else if s.MaxMultiple > 0 {
		w += ", never above " + timesWord(s.MaxMultiple) + " times the face at issue"
	}
	return w + "."
}

// cashWords is a cash value as the object of "is paid": "the nonforfeiture
// minimum", "a share of face growing monthly to 0.02 at the end of year 2,
// 0.05 at the end of year 3, then 0.08", "the greater of ... and ...".
// A share of face that is 0 in every year is "nothing".
func cashWords(s *assumptions.CashValueSpec) string {
	switch s.Kind {
	case assumptions.CVNonforfeitureMinimum:
		return "the nonforfeiture minimum"
	case assumptions.CVPctOfFace:
		if allZero(s.ByPolicyYear) {
			return "nothing"
		}
		if s.Interpolate {
			return "a share of face growing monthly to " + yearsWords(s.ByPolicyYear, shareWord, true)
		}
		return "a share of face of " + yearsWords(s.ByPolicyYear, shareWord, false)
	case assumptions.CVGreatestOf, assumptions.CVLeastOf:
		which := "greater"
		if s.Kind == assumptions.CVLeastOf {
			which = "lesser"
		}
		if len(s.Of) == 1 {
			return cashWords(s.Of[0])
		}
		parts := make([]string, len(s.Of))
		for i, p := range s.Of {
			parts[i] = cashWords(p)
		}
		if len(parts) == 2 {
			return "the " + which + " of " + parts[0] + " and " + parts[1]
		}
		which = map[string]string{"greater": "greatest", "lesser": "least"}[which]
		return "the " + which + " of " + strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
	}
	return ""
}

func allZero(xs []float64) bool {
	for _, x := range xs {
		if x != 0 {
			return false
		}
	}
	return true
}

// yearsWords is a list by policy year (the last repeats) in words, equal
// years together: "1 in policy years 1 to 5, 0.9 in year 6, then 0.8";
// atEnd, values at each year's end, "0.02 at the end of year 2, then
// 0.08", leading years of 0 left out (nothing is paid before). One value
// is "0.05 in every year" ("0.05 at the end of year 1, then held").
func yearsWords(xs []float64, word func(float64) string, atEnd bool) string {
	type run struct {
		from, to int
		x        float64
	}
	var runs []run
	for i, x := range xs {
		if n := len(runs); n > 0 && runs[n-1].x == x {
			runs[n-1].to = i + 1
			continue
		}
		runs = append(runs, run{i + 1, i + 1, x})
	}
	if atEnd {
		for len(runs) > 1 && runs[0].x == 0 {
			runs = runs[1:]
		}
	}
	last := runs[len(runs)-1]
	if len(runs) == 1 {
		if atEnd {
			return word(last.x) + " at the end of year " + strconv.Itoa(last.from) + ", then held"
		}
		return word(last.x) + " in every year"
	}
	years := func(r run) string {
		lead := " in "
		if atEnd {
			lead = " at the end of "
		}
		if r.from == r.to {
			return word(r.x) + lead + "year " + strconv.Itoa(r.from)
		}
		return word(r.x) + lead + "years " + strconv.Itoa(r.from) + " to " + strconv.Itoa(r.to)
	}
	parts := make([]string, 0, len(runs))
	for i, r := range runs[:len(runs)-1] {
		p := years(r)
		if i == 0 && !atEnd {
			p = strings.Replace(p, " in year", " in policy year", 1)
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", ") + ", then " + word(last.x)
}
