package compile

// The words a close's line on what it left not calculated is said in, on
// the valuation's pages and, for an IFRS 17 close that formed no cohorts,
// in its requirements file too (BlankInputSentence): one source for both
// (internal/gui's reporting words call these).

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The sentences on a blank input and what it leaves not calculated.
const (
	BlankWords    = "%s is blank, so %s %s not calculated"
	BlankForWords = "%s is blank for %s, so %s %s not calculated"
	NoCurvesWords = "No curves are given for this close, so %s %s not calculated"
	// ReadsItWords names what is not calculated when no result is known.
	ReadsItWords = "the values that read it"
)

// ResultWords are the plan's short labels written out, as a sentence
// names a result.
var ResultWords = map[string]string{
	"BEL": "best estimate liability", "SBA BEL": "scenario-based best estimate liability",
	"Standard approach BEL":    "standard approach best estimate liability",
	"BEL including lapse cost": "best estimate liability including lapse cost",
	"TP":                       "technical provisions", "Opening TP": "opening technical provisions",
}

// LabelInSentence is a label as it reads in a sentence: lower case but at
// its start, an acronym ("COI table", "GLWB") kept.
func LabelInSentence(label string, start bool) string {
	if start || len(label) < 2 {
		return label
	}
	r := []rune(label)
	if unicode.IsUpper(r[1]) {
		return label
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// ResultList is results named in a sentence, "the a", "the a and b",
// "the a, b and c", with its verb.
func ResultList(results []string) (string, string) {
	var words []string
	for _, r := range results {
		if full, ok := ResultWords[r]; ok {
			r = full
		}
		if r = LabelInSentence(r, false); !slices.Contains(words, r) {
			words = append(words, r)
		}
	}
	switch len(words) {
	case 0:
		return ReadsItWords, "are"
	case 1:
		verb := "is"
		if strings.HasSuffix(words[0], "provisions") {
			verb = "are"
		}
		return "the " + words[0], verb
	}
	return "the " + strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1], "are"
}

// csmWord is the abbreviation the close's step names and the plan's
// labels use for the contractual service margin.
var csmWord = regexp.MustCompile(`\bCSM\b`)

// FullWords writes the close's "CSM" in full, as the pages' columns name
// it (walk 19): "Changes in estimates that adjust the CSM" reads "...
// adjust the contractual service margin".
func FullWords(s string) string {
	s = strings.ReplaceAll(s, "contractual service margin (CSM)", "contractual service margin")
	s = csmWord.ReplaceAllString(s, "contractual service margin")
	if rest, ok := strings.CutPrefix(s, "contractual service margin"); ok {
		s = "Contractual service margin" + rest
	}
	return s
}

// SettingLabel is a setting's label: its plan's, else its name in words.
func SettingLabel(d plan.SettingDecl) string {
	if d.Label != "" {
		return d.Label
	}
	return strings.Join(strings.FieldsFunc(d.Name, func(r rune) bool { return r == '_' || r == '.' || r == '-' }), " ")
}

// SettingWords is a setting's label as a sentence starts with it, the
// plan's short words written out ("BEL method"); key is its name, said in
// words when it has no label.
func SettingWords(label, key string) string {
	if label == "" {
		label = strings.ReplaceAll(key, "_", " ")
	}
	words := strings.Fields(label)
	for i, x := range words {
		if full, ok := ResultWords[x]; ok {
			words[i] = full
		}
	}
	label = strings.Join(words, " ")
	return strings.ToUpper(label[:1]) + label[1:]
}

// StepLabel is the label of the step id names (stepOf finds it, nil for
// none), else of a step of plans that reads it alone; "" for none.
func StepLabel(plans []*plan.Plan, stepOf func(string) *plan.Step, id string) string {
	if st := stepOf(id); st != nil {
		if st.Label != "" {
			return st.Label
		}
		id = st.ID
	}
	for _, p := range plans {
		if p == nil {
			continue
		}
		for _, st := range p.Steps {
			if st.Label != "" && len(st.Of) == 1 && st.Of[0] == id {
				return st.Label
			}
		}
	}
	return ""
}

// CloseResults are the results a basis's close writes, by their labels,
// in the order a sentence names them: what is summed from the others
// last ("best estimate liability, lapse cost, risk margin and technical
// provisions").
func CloseResults(plans []*plan.Plan, stepOf func(string) *plan.Step) []string {
	var first, last []string
	for _, p := range plans {
		if p == nil {
			continue
		}
		for _, st := range p.Steps {
			if st.Balances == nil {
				continue
			}
			for _, id := range st.Balances.Write {
				label := StepLabel(plans, stepOf, id)
				if label == "" || slices.Contains(first, label) || slices.Contains(last, label) {
					continue
				}
				summed := false
				if s := stepOf(id); s != nil {
					for _, of := range s.Of {
						summed = summed || slices.Contains(st.Balances.Write, of)
					}
				}
				if summed {
					last = append(last, label)
				} else {
					first = append(first, label)
				}
			}
		}
	}
	return append(first, last...)
}

// Reported are the labels of steps (ids) a close reports, in its order
// (CloseResults); else every label of them.
func Reported(plans []*plan.Plan, stepOf func(string) *plan.Step, steps []string) []string {
	var labels []string
	for _, id := range steps {
		if l := StepLabel(plans, stepOf, id); l != "" && !slices.Contains(labels, l) {
			labels = append(labels, l)
		}
	}
	var out []string
	for _, l := range CloseResults(plans, stepOf) {
		if slices.Contains(labels, l) {
			out = append(out, l)
		}
	}
	if len(out) > 0 {
		return out
	}
	return labels
}

// PlanStep is the step of p whose id is id, nil for none.
func PlanStep(p *plan.Plan) func(string) *plan.Step {
	return func(id string) *plan.Step {
		if p == nil {
			return nil
		}
		for i := range p.Steps {
			if p.Steps[i].ID == id {
				return &p.Steps[i]
			}
		}
		return nil
	}
}

// BlankInputSentence is an IFRS 17 close's one line when it formed no
// cohorts for an input of its valuation left blank (the period's
// requirements file): the input's sentence in the pages' words, what it
// leaves not calculated being the steps (ids) the basis's requirements
// name, the contractual service margin written in full, with its final
// period; "" when in is no blank input (MissingInput.BlankInput) it can
// say.
func BlankInputSentence(p *plan.Plan, in MissingInput, steps []string) string {
	plans := []*plan.Plan{p}
	what, verb := ResultList(Reported(plans, PlanStep(p), steps))
	var s string
	switch {
	case in.Kind == "setting" && in.Ref != "":
		label := ""
		if p != nil {
			for _, d := range append(slices.Clone(p.Settings), p.Registered...) {
				if d.Name == in.Ref {
					label = SettingLabel(d)
					break
				}
			}
		}
		if in.Member != "" {
			s = fmt.Sprintf(BlankForWords, SettingWords(label, in.Ref), in.Member, what, verb)
		} else {
			s = fmt.Sprintf(BlankWords, SettingWords(label, in.Ref), what, verb)
		}
	case strings.Contains(in.What, NoMarketText):
		s = fmt.Sprintf(NoCurvesWords, what, verb)
	default:
		return ""
	}
	return FullWords(s) + "."
}
