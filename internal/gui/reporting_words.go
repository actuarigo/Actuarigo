package gui

// Reporting messages in the page's words (UI02: plain labels, never engine
// key names). The engine's requirement and gate sentences name settings,
// steps, regimes and node ids; the pages show each by the label its plan
// declares. Only words are replaced: the sentences stay the engine's.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// reportingWords are the labels the plans declare: settings, steps (by id,
// nested ones by their dotted id) and regimes.
type reportingWords struct {
	plans    []*plan.Plan
	settings map[string]string
	steps    map[string]string
	regimes  map[string]string
	// missing are the functions a plan names that this version does not
	// have, in words: the plan's label and the step's ("VM-20's net
	// premium reserve"; US2b's declared VM-20 steps).
	missing map[string]string
	words   []string // settings, steps and regimes with a label, longest first
	// categories are the chapters' reserving categories in words
	// (compile.CategoryWords), elected the valuation's exclusion test
	// groups (US4): a unit's words.
	categories map[string]string
	elected    []string
}

func newReportingWords(plans []*plan.Plan) *reportingWords {
	w := &reportingWords{plans: plans, settings: map[string]string{}, steps: map[string]string{}, regimes: map[string]string{}, missing: map[string]string{},
		categories: compile.CategoryWords(plans...)}
	for _, p := range plans {
		if p == nil {
			continue
		}
		if p.Label != "" {
			w.regimes[p.Regime] = p.Label
		}
		for _, d := range append(append([]plan.SettingDecl(nil), p.Settings...), p.Registered...) {
			if _, ok := w.settings[d.Name]; !ok {
				w.settings[d.Name] = reportingSettingLabel(d)
			}
		}
		var visit func(*plan.Plan, string)
		visit = func(pl *plan.Plan, prefix string) {
			for _, m := range pl.Missing {
				if m.Kind != plan.MissingFunction {
					continue
				}
				for _, st := range pl.Steps {
					if st.ID == m.Step && st.Label != "" {
						label := strings.ToLower(st.Label[:1]) + st.Label[1:]
						if pl.Label != "" {
							label = pl.Label + "'s " + label
						}
						w.missing[m.Name] = label
					}
				}
			}
			for _, st := range pl.Steps {
				if st.Label != "" {
					if _, ok := w.steps[prefix+st.ID]; !ok {
						w.steps[prefix+st.ID] = st.Label
					}
					// A nested step's own id, as its plan's gates name it
					// (US4: "not set_ok"), when no other step has it.
					if _, ok := w.steps[st.ID]; !ok && prefix != "" && strings.Contains(st.ID, "_") {
						w.steps[st.ID] = st.Label
					}
				}
				if st.Nested != nil && st.Nested.Loaded != nil {
					for _, d := range st.Nested.Loaded.Settings { // a chapter's own settings (US4)
						if _, ok := w.settings[d.Name]; !ok {
							w.settings[d.Name] = reportingSettingLabel(d)
						}
					}
					visit(st.Nested.Loaded, prefix+st.ID+".")
				}
			}
		}
		visit(p, "")
	}
	seen := map[string]bool{}
	for _, m := range []map[string]string{w.settings, w.steps, w.regimes} {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				w.words = append(w.words, k)
			}
		}
	}
	sort.SliceStable(w.words, func(i, j int) bool {
		if len(w.words[i]) != len(w.words[j]) {
			return len(w.words[i]) > len(w.words[j])
		}
		return w.words[i] < w.words[j]
	})
	return w
}

// reportingSettingLabel is a setting's declared label, else its name in
// words ("lapse_sigma" reads "lapse sigma").
func reportingSettingLabel(d plan.SettingDecl) string {
	if d.Label != "" {
		return d.Label
	}
	return strings.Join(strings.FieldsFunc(d.Name, func(r rune) bool { return r == '_' || r == '.' || r == '-' }), " ")
}

var (
	reportingNodeID       = regexp.MustCompile(`\b[A-Za-z0-9_.\-]+(?:/[A-Za-z0-9_.=\-]+)+`)
	reportingSettingOf    = regexp.MustCompile(`\bsetting\.?\s*([A-Za-z0-9_]+)(?: of ([A-Za-z0-9_]+))?`)
	reportingMember       = regexp.MustCompile(`\b(block|entity|unit|stress|scenario)=([A-Za-z0-9_.\-]+)`)
	reportingWhenFalse    = regexp.MustCompile(`^Not applicable: when .* is false(?: for (.+))?$`)
	reportingNotAvailable = regexp.MustCompile(`function ([A-Za-z0-9_]+) is not available`)
	// The close's line on rules left blank names the valuation's asset
	// rules file, which the user never gives or sees (D14, VP2c QA 1): said
	// as "the valuation's <label> leave them blank".
	reportingRulesFileBlank = regexp.MustCompile(`the ([A-Za-z][A-Za-z ]*?) file [^\s;:]+\.ya?ml leaves them blank`)
	// A dynamic gate's reasons (compile's whenGate): undecided, and the
	// gate's values when the step is not needed.
	reportingGateUndecided = regexp.MustCompile(`the gate [^:]*: ((?:[a-z0-9_]+(?:, )?)+) (?:is|are) not computed, so the step is not run`)
	reportingGateNotNeeded = regexp.MustCompile(`gate: ((?:[a-z0-9_]+ is (?:true|false)(?:, )?)+)$`)
	// Engine phrases a solve or a scenario set says, in words.
	reportingPhrases  = strings.NewReplacer("use a scenario_column or curve discount", "discount at a scenario's rate or a curve instead")
	reportingFuncLead = regexp.MustCompile(`^([a-z]+_[a-z_]+|difference|scale|ratio|gate|group): `)
	// The holdings a filter left out (compile's holdings lines): count,
	// noun, segment, the rest, block.
	reportingSegmentHoldings = regexp.MustCompile(`^(\d[\d,]*) (holdings?) in segment \S+ (.*); block (\S+)$`)
	// An opening waiting for the prior close's sign-off (period's
	// priorClose): its date and the steps it leaves not computed, if named.
	reportingPriorUnsigned = regexp.MustCompile(`^(?:[A-Za-z0-9_ ]+: )?the prior period (\S+) is not signed: its closing balances are not final \(sign it, then run this period\)(?: \((.+)\))?$`)
)

var memberWords = period.MemberWords

// scalar is a scalar's name in words: its step's label (a part after the
// step's id in words), else the setting's, else the name with spaces.
func (w *reportingWords) scalar(name string) string {
	if w == nil {
		return strings.ReplaceAll(name, "_", " ")
	}
	step, part, _ := strings.Cut(name, ".")
	if l, ok := w.steps[name]; ok {
		return l
	}
	if l, ok := w.steps[step]; ok {
		if part == "" {
			return l
		}
		return l + " · " + strings.ReplaceAll(strings.ReplaceAll(part, "_", " "), ".", " ")
	}
	if l, ok := w.settings[name]; ok {
		return l
	}
	return strings.ReplaceAll(strings.ReplaceAll(name, "_", " "), ".", " · ")
}

// nodeTitle is a node's title on the page: its label and members in words,
// the id itself when no plan declares it.
func (w *reportingWords) nodeTitle(id string) string {
	if w == nil {
		return id
	}
	return w.node(id)
}

// node is a node id in words: its step's label and its member.
func (w *reportingWords) node(id string) string {
	label := ""
	if st := period.Declaration(w.plans, id); st != nil {
		label = st.Label
	}
	if label == "" {
		if strings.HasPrefix(id, "lcf/") {
			label = "Liability projection"
		} else {
			return id
		}
	}
	var members []string
	parts := strings.Split(id, "/")
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if u, ok := strings.CutPrefix(part, "unit="); ok {
			// A unit's name may hold "/" (US4: an exclusion test group's
			// block and category): the parts up to the next member's.
			for i+1 < len(parts) && !strings.Contains(parts[i+1], "=") {
				u += "/" + parts[i+1]
				i++
			}
			if strings.Contains(u, "/") || slices.Contains(w.elected, u) {
				members = append(members, compile.GroupWords(u, w.elected, w.categories))
				continue
			}
		}
		if set, ok := strings.CutPrefix(part, "set="); ok {
			if words := scenarioSetWords(set); words != "" {
				members = append(members, words)
				continue
			}
		}
		if strings.Contains(part, "=") {
			members = append(members, memberWords(part))
		}
	}
	if len(members) > 0 {
		label += " for " + strings.Join(members, ", ")
	}
	return label
}

// scenarioSetWords is a named scenario set a node is projected on (its
// member set=<market step>.<set>) by the label of the valuation's row
// that gives its file ("stochastic scenarios"), "" for a set no row
// places.
func scenarioSetWords(ref string) string {
	_, name, ok := strings.Cut(ref, ".")
	if !ok {
		return ""
	}
	for _, h := range valuationHomes {
		if h.In == vinMarket && h.Key == "shock_sets."+name {
			return labelInSentence(h.Label, false)
		}
	}
	return ""
}

// plain is a reporting message in the page's words, its dates
// year-month-day (D13).
func (w *reportingWords) plain(msg string) string { return isoDates(w.plainWords(msg)) }

// plainWords is plain before the dates are written.
func (w *reportingWords) plainWords(msg string) string {
	if msg == "" || w == nil {
		return plainMessage(closeWords(msg))
	}
	// A requirement line a close writes: in the basis's words whole
	// (reporting_words_close.go).
	if out, ok := w.requirementWords(msg); ok {
		return plainMessage(out)
	}
	// A line the engine heads with the basis's key ("ebs · …"): the
	// key is no word of the page's (D28).
	if key, rest, ok := strings.Cut(msg, " · "); ok {
		if _, isRegime := w.regimes[key]; isRegime {
			msg = rest
		}
	}
	msg = reportingRulesFileBlank.ReplaceAllString(msg, "the valuation's $1 leave them blank")
	if l, ok := w.steps[msg]; ok { // a step's id alone (an omitted step)
		return l
	}
	if m := reportingWhenFalse.FindStringSubmatch(msg); m != nil {
		if m[1] != "" {
			return "Not needed for " + memberWords(m[1]) + " with its current settings."
		}
		return "Not needed with the current settings."
	}
	// A function the plan names that this version does not have: its
	// step in words, the whole sentence (the nodes it holds are the
	// requirement's, listed beside it).
	if m := reportingNotAvailable.FindStringSubmatch(msg); m != nil {
		if l, ok := w.missing[m[1]]; ok {
			return l + " is not available in this version"
		}
	}
	// A gate's reasons (US4): what it waits for, or why the step is not
	// needed, in words (its refs are made labels below).
	if m := reportingGateUndecided.FindStringSubmatch(msg); m != nil {
		msg = strings.Replace(msg, m[0], "it waits for "+m[1]+", which is not computed", 1)
	}
	if m := reportingGateNotNeeded.FindStringSubmatch(msg); m != nil {
		msg = strings.Replace(msg, m[0], "not needed: "+m[1], 1)
	}
	msg = noMethodWords(msg) // before the basis's id is its label
	msg = reportingPhrases.Replace(msg)
	msg = reportingFuncLead.ReplaceAllString(msg, "")
	msg = reportingNodeID.ReplaceAllStringFunc(msg, func(id string) string {
		if strings.ContainsAny(id, "\\") || strings.HasSuffix(id, ".csv") || strings.HasSuffix(id, ".yaml") || strings.HasSuffix(id, ".yml") {
			return id
		}
		if st := period.Declaration(w.plans, id); st == nil && !strings.HasPrefix(id, "lcf/") {
			return id
		}
		return w.node(id)
	})
	msg = reportingSettingOf.ReplaceAllStringFunc(msg, func(s string) string {
		m := reportingSettingOf.FindStringSubmatch(s)
		label, ok := w.settings[m[1]]
		if !ok {
			return s
		}
		out := "the " + labelInSentence(label, false) + " setting"
		if m[2] != "" {
			out += " of " + w.regimeLabel(m[2])
		}
		return out
	})
	msg = reportingMember.ReplaceAllString(msg, "$1 $2")
	for _, k := range w.words {
		if !strings.Contains(msg, k) {
			continue
		}
		// A step or regime id is replaced bare only when it cannot be an
		// ordinary word ("base", "total"): with a dot or an underscore.
		label := ""
		if strings.ContainsAny(k, "._") {
			label = w.steps[k]
		}
		if l, ok := w.settings[k]; ok {
			label = labelInSentence(l, false)
		} else if l, ok := w.regimes[k]; ok && label == "" && strings.ContainsAny(k, "._") {
			label = l
		}
		if label == "" || label == k {
			continue
		}
		msg = replaceWord(msg, k, label)
	}
	return plainMessage(closeWords(msg))
}

// closeWords says two close lines in a valuation's words (VP3a, D28): the
// holdings a filter left out, by the block they back (the engine's line
// names the block's asset segment, a word no page shows); and an opening
// waiting for the earlier close's sign-off, which the pages do not offer
// (P1): what it leaves not calculated, never "period" or "sign it".
func closeWords(msg string) string {
	if x := rulesBlankLine.FindStringSubmatch(msg); x != nil {
		return fmt.Sprintf(rulesBlankWords, x[1])
	}
	if m := reportingSegmentHoldings.FindStringSubmatch(msg); m != nil {
		return m[1] + " " + m[2] + " of block " + m[4] + " " + m[3]
	}
	if m := reportingPriorUnsigned.FindStringSubmatch(msg); m != nil {
		if m[2] == "" {
			return fmt.Sprintf(priorUnsignedWords, m[1], "its closing balances are not final")
		}
		verb := "is"
		if strings.Contains(m[2], ", ") {
			verb = "are"
		}
		return fmt.Sprintf(priorUnsignedWords, m[1], labelInSentence(m[2], false)+" "+verb+" not calculated")
	}
	return msg
}

func (w *reportingWords) regimeLabel(regime string) string {
	if l, ok := w.regimes[regime]; ok {
		return l
	}
	return regime
}

// replaceWord replaces key where it stands as a word of its own (not
// inside a file name or a longer key).
func replaceWord(msg, key, label string) string {
	var b strings.Builder
	rest := msg
	for {
		i := strings.Index(rest, key)
		if i < 0 {
			b.WriteString(rest)
			return b.String()
		}
		end := i + len(key)
		pre := i > 0 && keyChar(rest[i-1])
		post := end < len(rest) && keyChar(rest[end]) && !(rest[end] == '.' && (end+1 == len(rest) || rest[end+1] == ' ' || rest[end+1] == '\n'))
		b.WriteString(rest[:i])
		if pre || post {
			b.WriteString(key)
		} else {
			b.WriteString(label)
		}
		rest = rest[end:]
	}
}

// reportingMessageKeys are the response keys whose strings are engine
// messages; everything else (ids, names, values, files) is left as it is.
var reportingMessageKeys = map[string]bool{
	"note": true, "notes": true, "quiet_note": true, "skipped_reason": true, "explanation": true,
	"requirements": true, "checks": true, "consequence": true, "path_not_computed": true,
	"not_computed": true, "preview_note": true, "sign_reason": true, "waiting": true, "failed": true,
	"open": true, "not_needed": true, "information": true, "text": true, "reason": true, "error": true, "omitted": true,
}

// reportingSkipKeys are the keys under which the user's own words or the
// technical record are kept as written.
var reportingSkipKeys = map[string]bool{"history": true, "technical": true, "content": true, "documents": true}

// response is a response with every engine message in it in plain words.
func (w *reportingWords) response(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	return w.walk(tree, false), nil
}

func (w *reportingWords) walk(v any, message bool) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if reportingSkipKeys[k] {
				continue
			}
			x[k] = w.walk(e, reportingMessageKeys[k])
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = w.walk(e, message)
		}
		return x
	case string:
		if message {
			return w.plain(x)
		}
	}
	return v
}
