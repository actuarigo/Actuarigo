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

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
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
	// entities are the model's entity names: the last piece of an IFRS 17
	// cohort's label (groupPart).
	entities []string
	// members are the model's own products, blocks and legal entities,
	// each by the name its pages show it by (a product and a block as
	// written, an entity by its label): a close's line led by one keeps
	// it as that name, on every basis (owner, 2026-12-10; memberLead).
	members map[string]string
	// ifrs17: every plan is IFRS 17's, whose pages say product for a
	// line of the model (IP_overview's Terms).
	ifrs17 bool
}

func newReportingWords(plans []*plan.Plan) *reportingWords {
	w := &reportingWords{plans: plans, settings: map[string]string{}, steps: map[string]string{}, regimes: map[string]string{}, missing: map[string]string{},
		categories: compile.CategoryWords(plans...)}
	w.ifrs17 = slices.ContainsFunc(plans, func(p *plan.Plan) bool { return p != nil }) &&
		!slices.ContainsFunc(plans, func(p *plan.Plan) bool { return p != nil && p.Regime != reporting.IFRS17Regime })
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
func reportingSettingLabel(d plan.SettingDecl) string { return compile.SettingLabel(d) }

var (
	reportingNodeID       = regexp.MustCompile(`\b[A-Za-z0-9_.\-]+(?:/[A-Za-z0-9_.=@\-]+)+`)
	reportingSettingOf    = regexp.MustCompile(`\bsetting\.?\s*([A-Za-z0-9_]+)(?: of ([A-Za-z0-9_]+))?`)
	reportingMember       = regexp.MustCompile(`\b(block|entity|unit|stress|scenario|line|portfolio)=([A-Za-z0-9_.@\-]+(?:/[A-Za-z0-9_.@\-]+)*)`)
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
	// A line's lead of names, one or several ("us_wl, us_ulsg: "), with a
	// product type in brackets after it ("us_wl (whole life): "), or a
	// name and a space ("us_preneed is …"): memberLead keeps it when every
	// name is a model member's.
	reportingNamesLead = regexp.MustCompile(`^([A-Za-z0-9_.\-]+(?:, [A-Za-z0-9_.\-]+)*)((?: \([^()]*\))?: | )`)
	// The holdings a filter left out (compile's holdings lines): count,
	// noun, segment, the rest, block.
	reportingSegmentHoldings = regexp.MustCompile(`^(\d[\d,]*) (holdings?) in segment \S+ (.*); block (\S+)$`)
	// An opening waiting for the prior close's sign-off (period's
	// priorClose): its date and the steps it leaves not computed, if named.
	reportingPriorUnsigned = regexp.MustCompile(`^(?:[A-Za-z0-9_ ]+: )?the prior period (\S+) is not signed: its closing balances are not final \(sign it, then run this period\)(?: \((.+)\))?$`)
)

// setModel records the model's entities (groupPart) and its own members'
// names as the pages show them (memberLead).
func (w *reportingWords) setModel(st *projection.Settings) {
	w.entities = structureEntities(st.Structure)
	w.members = map[string]string{}
	for _, l := range st.Lines {
		w.members[l.Name] = l.Name
	}
	if st.Structure == nil {
		return
	}
	for _, b := range st.Structure.Blocks {
		if _, ok := w.members[b.Name]; !ok {
			w.members[b.Name] = b.Name
		}
	}
	for _, e := range st.Structure.Entities {
		if _, ok := w.members[e.Name]; ok {
			continue
		}
		w.members[e.Name] = e.Name
		if e.Label != "" {
			w.members[e.Name] = e.Label
		}
	}
}

// memberLead splits a line led by the model's own members' names ("us:
// …", "us_wl, us_ulsg: …", "us_wl (whole life): …", "us_preneed is …")
// into the lead, each name as its page shows it, and the rest; false when
// the line has no such lead or a name in it is no member's.
func (w *reportingWords) memberLead(msg string) (lead, rest string, ok bool) {
	if w == nil || len(w.members) == 0 {
		return "", "", false
	}
	m := reportingNamesLead.FindStringSubmatch(msg)
	if m == nil {
		return "", "", false
	}
	names := strings.Split(m[1], ", ")
	for i, n := range names {
		shown, ok := w.members[n]
		if !ok {
			return "", "", false
		}
		names[i] = shown
	}
	return strings.Join(names, ", ") + m[2], msg[len(m[0]):], true
}

// lineStart is lineStart, keeping a line led by the model's own members'
// names as their pages show them ("us_preneed is not valued …", never
// "Us_preneed").
func (w *reportingWords) lineStart(line string) string {
	if _, _, ok := w.memberLead(line); ok {
		return line
	}
	return lineStart(line)
}

// memberWords is a member in a message's words (period.MemberWords): a
// cohort's or group's label, whose parts "/" joins, has them as a list, since a
// message's words show a path's last part only.
func memberWords(m string) string {
	if u, ok := strings.CutPrefix(m, "unit="); ok && strings.Contains(u, "/") {
		return compile.GroupLabelWords(u)
	}
	return period.MemberWords(m)
}

// ifrs17MemberWords is memberWords in IFRS 17's words (IP_overview's
// Terms): a line of the model is a product ("product term").
func ifrs17MemberWords(m string) string {
	if l, ok := strings.CutPrefix(m, "line="); ok {
		return "product " + l
	}
	return memberWords(m)
}

// messageMember is a member in a message's words, in the basis's: a
// product on an IFRS 17 valuation's pages, else memberWords.
func (w *reportingWords) messageMember(m string) string {
	if w.ifrs17 {
		return ifrs17MemberWords(m)
	}
	return memberWords(m)
}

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
	if w.regimeOf(id) == reporting.IFRS17Regime {
		// A read of a step's part ("csm.outstanding_claims@opening"):
		// the part in words before the step.
		for _, p := range parts {
			if strings.Contains(p, "=") {
				break
			}
			step, _, _ := strings.Cut(p, "@")
			if _, part, ok := strings.Cut(step, "."); ok {
				if words := compile.IFRS17PartWords(part); words != "" {
					label = strings.ToUpper(words[:1]) + words[1:] + " (" + label + ")"
				}
			}
		}
	}
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if u, ok := strings.CutPrefix(part, "unit="); ok {
			// A unit's name may hold "/" (US4: an exclusion test group's
			// block and category): the parts up to the next member's.
			for i+1 < len(parts) && !strings.Contains(parts[i+1], "=") {
				u += "/" + parts[i+1]
				i++
			}
			if strings.Contains(u, "/") && w.regimeOf(id) == reporting.IFRS17Regime {
				// An IFRS 17 cohort's label (block, product, issue
				// year, profitability, entity), not an exclusion test
				// group; a part of the cohort's node after it ("…/ifrs_co/
				// outstanding_claims") is said in words before the step.
				if group, part, ok := w.groupPart(u); ok {
					words := compile.IFRS17PartWords(part)
					label = strings.ToUpper(words[:1]) + words[1:] + " (" + label + ")"
					u = group
				}
				members = append(members, memberWords("unit="+u))
				continue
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
			if w.regimeOf(id) == reporting.IFRS17Regime {
				members = append(members, ifrs17MemberWords(part))
			} else {
				members = append(members, memberWords(part))
			}
		}
	}
	if len(members) > 0 {
		label += " for " + strings.Join(members, ", ")
	}
	return label
}

// groupPart splits an IFRS 17 unit's name into the cohort's label and the
// part of its node after it ("general/spia/2026/other/ifrs_co/claims": the
// cohort general/spia/2026/other/ifrs_co, the part claims); ok is false
// for a cohort's own node. A label the program forms has five pieces
// (block, product, issue year, profitability, entity), a cohort of
// reinsurance held four (held, treaty, issue year, entity); one imported
// under opening: given may have one fewer (no entity). So a piece past the
// full label that names a part is a part, and a last piece of a full
// label's length that names a part is one unless it is an entity of the
// model (an entity named like a part). The pages always know the model's
// entities (a structure that names none has the one entity company); with
// none known (words built from plans alone) such a piece that names a
// part is read as the part, so no part's name is ever shown as an entity:
// only an entity named exactly like a part would then read as one, which
// the entities tell apart.
func (w *reportingWords) groupPart(u string) (group, part string, ok bool) {
	pieces := strings.Split(u, "/")
	last := pieces[len(pieces)-1]
	if len(pieces) < 2 || compile.IFRS17PartWords(last) == "" {
		return "", "", false
	}
	// A full label (it has an entity) whose last piece is an entity of
	// the model: the cohort's own node. Held and issued labels are told
	// apart by the model's entities, else by their shape
	// (compile.IFRS17Known): a block may be named held.
	known := compile.IFRS17Known{Entities: w.entities}
	if c, ok := known.Parse(u); ok && c.Entity != "" && slices.Contains(w.entities, last) {
		return "", "", false
	}
	group = strings.Join(pieces[:len(pieces)-1], "/")
	if _, ok := known.Parse(group); !ok {
		return "", "", false
	}
	return group, last, true
}

// regimeOf is the regime of the plan that declares the node id ("" when
// none does).
func (w *reportingWords) regimeOf(id string) string {
	parts := strings.Split(id, "/")
	if len(parts) > 3 && parts[0] == "aoc" {
		parts = parts[3:]
	}
	for _, p := range w.plans {
		if p != nil && p.Regime == parts[0] {
			return p.Regime
		}
	}
	return ""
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
	// A lead that names the model's own products, blocks or legal
	// entities is kept, each by the name its page shows (owner,
	// 2026-12-10); any other lead of that shape is a function's name.
	if lead, rest, ok := w.memberLead(msg); ok {
		msg = lead + rest
	} else {
		msg = reportingFuncLead.ReplaceAllString(msg, "")
	}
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
	msg = reportingMember.ReplaceAllStringFunc(msg, w.messageMember) // a unit reads "cohort" (IFRS 17) or "group"; a line "product" (IFRS 17)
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
