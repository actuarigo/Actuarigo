package gui

// A valuation close's requirement lines in its basis's words (VP3a, D28,
// QA 1 and 2): what a blank input leaves not calculated, said by the
// input's label, the member it is blank for and the results the close
// reports, by their labels; no basis key, no engine key, no node id.
//
// One rule reads every requirement the engine writes (compile's
// requirement and consequence sentences, period's opening line): its
// cause (a setting not set, for a block or entity or not; no curves; the
// earlier close not signed off) and the steps it leaves not computed (the
// nodes it lists, the step it names). A close's run log (closeReport)
// says one line per cause, its steps gathered from every line with that
// cause; a page (plain) says each line as it comes. A line whose cause is
// none of these is left to plain's general replacements.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

var (
	// A trailing list of the nodes or steps left not computed.
	requirementNodes = regexp.MustCompile(`^(.*?)(?: \(([^()]+)\))?$`)
	// The causes, found anywhere in a sentence (a consequence repeats
	// its cause after its own leads).
	causeSetting  = regexp.MustCompile(`(?:^|: )(?:curve setting )?([a-z][a-z0-9_]*) is not set(?: to a market snapshot curve name)?(?: for (block|entity) ([^\s:]+))?:`)
	causeNoMarket = regexp.MustCompile(`(?:^|: )(?:(scenario set|curve) \S+: )?no market snapshot is named`)
	causePrior    = regexp.MustCompile(`the prior period (\S+) is not signed: its closing balances are not final \(sign it, then run this period\)`)
	// The step a sentence names: "<step> for <member> not computed".
	causeStep = regexp.MustCompile(`: ([a-z][a-z0-9_.]*) for \S+ not computed`)
	// A result a sentence names in words: "…: risk margin not computed".
	causeResult = regexp.MustCompile(`: ([a-z][a-z ]+) not computed$`)

	// The solves' line on asset rules left blank (compile's
	// overlayInformationNode): its words, by the pages that hold the rules.
	rulesBlankLine = regexp.MustCompile(`^\S+ · [^:]+: the solves used the segment's own (.+): (?:the .+ file \S+ leaves them blank|no .+ file is given)$`)

	// An engine date, "31 Jan 2041" (compile.DayText): written
	// year-month-day (D13).
	engineDate = regexp.MustCompile(`\b(\d{1,2}) (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) (\d{4})\b`)
)

// resultWords are the plan's short labels written out, as a sentence
// names a result (compile.ResultWords).
var resultWords = compile.ResultWords

// The sentences.
const (
	reqBlankWords = compile.BlankWords
	// unreadRequirementWords is what a requirement the rule cannot read
	// says.
	unreadRequirementWords = "Something could not be calculated; see the close's log"
	reqBlankForWord        = compile.BlankForWords
	reqNoCurves            = compile.NoCurvesWords
	reqReadsIt             = compile.ReadsItWords
	reqNoCurvesScenarios   = "No curves are given for this close, so the scenarios are not built"
	rulesBlankWords        = "Assets and Reinvestment: the solves used each portfolio's own %s, as left blank"
	// priorUnsignedWords is the opening's line: the earlier close's date
	// and what that leaves.
	priorUnsignedWords = "The %s close before it has not been signed off, so %s"
)

// reqCause is what a requirement line says is missing.
type reqCause struct {
	kind   string // "setting", "curves" or "prior"
	ref    string // a setting's name
	member string // the block or entity it is blank for, "" for none
	date   string // the earlier close's date
}

func (c reqCause) key() string { return c.kind + "\x00" + c.ref + "\x00" + c.member + "\x00" + c.date }

// parseRequirement reads a requirement line: its cause and the steps it
// leaves not computed (by id), false when its cause is none of the three.
func parseRequirement(msg string) (reqCause, []string, []string, bool) {
	m := requirementNodes.FindStringSubmatch(msg)
	if m == nil { // a message of several lines: not a requirement line
		return reqCause{}, nil, nil, false
	}
	body := m[1]
	var c reqCause
	switch {
	case causePrior.MatchString(body):
		c = reqCause{kind: "prior", date: causePrior.FindStringSubmatch(body)[1]}
	case causeSetting.MatchString(body):
		x := causeSetting.FindStringSubmatch(body)
		c = reqCause{kind: "setting", ref: x[1], member: x[3]}
	case causeNoMarket.MatchString(body):
		c = reqCause{kind: "curves"}
	default:
		return reqCause{}, nil, nil, false
	}
	var steps, words []string
	if m[2] != "" {
		for _, id := range strings.Split(m[2], ", ") {
			steps = append(steps, strings.TrimSpace(id))
		}
	}
	if x := causeStep.FindStringSubmatch(body); x != nil {
		steps = append(steps, x[1])
	}
	if x := causeResult.FindStringSubmatch(body); x != nil && !strings.Contains(x[1], " is ") && x[1] != "affected value" {
		words = append(words, x[1])
	}
	return c, steps, words, true
}

// requirementWords is a requirement line in the basis's words, false when
// it is not one the rule reads (plain's first step).
func (w *reportingWords) requirementWords(msg string) (string, bool) {
	if line, ok := w.noCohortsLine(msg); ok {
		return line, true
	}
	if x := rulesBlankLine.FindStringSubmatch(msg); x != nil {
		return fmt.Sprintf(rulesBlankWords, x[1]), true
	}
	c, steps, words, ok := parseRequirement(msg)
	if !ok {
		return "", false
	}
	return w.causeSentence(c, steps, words, causeNoMarket.FindStringSubmatch(msg)), true
}

// causeSentence is one cause in words with what it leaves not calculated.
func (w *reportingWords) causeSentence(c reqCause, steps, words []string, market []string) string {
	results := w.reported(steps)
	if len(results) == 0 {
		results = words
	}
	what, verb := resultList(results)
	switch c.kind {
	case "prior":
		if len(results) == 0 {
			return fmt.Sprintf(priorUnsignedWords, c.date, "its closing balances are not final")
		}
		return fmt.Sprintf(priorUnsignedWords, c.date, what+" "+verb+" not calculated")
	case "curves":
		if len(results) == 0 && market != nil && market[1] == "scenario set" {
			return reqNoCurvesScenarios
		}
		if len(results) == 0 {
			what = "the values that read them"
		}
		return fmt.Sprintf(reqNoCurves, what, verb)
	}
	if c.member != "" {
		return fmt.Sprintf(reqBlankForWord, w.settingWords(c.ref), c.member, what, verb)
	}
	return fmt.Sprintf(reqBlankWords, w.settingWords(c.ref), what, verb)
}

// closeReport is a close's requirements file for its run's log: its
// information lines and what it left not calculated, one line for each
// cause (its steps gathered from every line saying it), in the basis's
// words. The earlier close's sign-off with no step reading its balances
// leaves nothing uncalculated (sign-off is not on the pages, P1): it is
// not said.
func (w *reportingWords) closeReport(entries []period.RequirementEntry) (info, notCalc []string) {
	info, causes := w.closeCauses(entries)
	for _, c := range causes {
		notCalc = append(notCalc, c.text)
	}
	return info, notCalc
}

// closeCause is one line of what a close left not calculated: its words
// and its cause (known false for the one plain line a requirement the
// rule cannot read says), and the results it names (VP3b: a page says a
// cause only where it shows one of them).
type closeCause struct {
	text    string
	cause   reqCause
	known   bool
	results []string
	// wholeClose: the line is about the whole close, every figure (an
	// IFRS 17 close that formed no cohorts): a roll-forward's Results says
	// it in its note when it links to an input left blank, else under This
	// run (rollForwardResults).
	wholeClose bool
}

// closeCauses are closeReport's lines with the cause each says (VP3b: a
// page links each to where its input is entered).
func (w *reportingWords) closeCauses(entries []period.RequirementEntry) (info []string, notCalc []closeCause) {
	type group struct {
		cause        reqCause
		steps, words []string
		market       []string
	}
	var order []*group
	groups := map[string]*group{}
	add := func(list *[]string, t string) {
		if !slices.Contains(*list, t) {
			*list = append(*list, t)
		}
	}
	addCause := func(c closeCause) {
		if !slices.ContainsFunc(notCalc, func(x closeCause) bool { return x.text == c.text }) {
			notCalc = append(notCalc, c)
		}
	}
	for _, e := range entries {
		if e.Category == "information" {
			add(&info, w.lineStart(w.plain(e.Text)))
			continue
		}
		if e.Plain {
			// An IFRS 17 close's one line when it formed no cohorts, already
			// in the page's words: a blank input's, linked to where it is
			// entered, else the close's sentence.
			text := e.Text
			if lead, rest, ok := strings.Cut(text, ": "); ok {
				if _, isRegime := w.regimes[lead]; isRegime {
					text = rest
				}
			}
			c := closeCause{text: text, wholeClose: true}
			switch e.Kind {
			case "setting":
				c.cause, c.known = reqCause{kind: "setting", ref: e.Ref, member: e.Member}, true
			case compile.NoMarketKind:
				c.cause, c.known = reqCause{kind: "curves"}, true
			}
			addCause(c)
			continue
		}
		c, steps, words, ok := parseRequirement(e.Text)
		if !ok {
			// A requirement the rule cannot read is said by its own words
			// where they name no engine key or node (ACT-53: what stops
			// sign-off is named); otherwise one plain line for them all
			// (QA 3).
			addCause(closeCause{text: w.unreadWords(e.Text)})
			continue
		}
		if c.kind == "prior" && len(steps) == 0 && len(e.Nodes) == 0 {
			continue
		}
		g, ok := groups[c.key()]
		if !ok {
			g = &group{cause: c}
			groups[c.key()] = g
			order = append(order, g)
		}
		g.steps = append(append(g.steps, steps...), e.Nodes...)
		g.words = append(g.words, words...)
		if g.market == nil {
			g.market = causeNoMarket.FindStringSubmatch(e.Text)
		}
	}
	for _, g := range order {
		results := w.reported(g.steps)
		if len(results) == 0 {
			results = g.words
		}
		addCause(closeCause{text: plainMessage(w.causeSentence(g.cause, g.steps, g.words, g.market)), cause: g.cause, known: true, results: results})
	}
	return info, notCalc
}

// unreadWords is a requirement line the rule cannot read, in its own words
// without its basis or run lead and its trailing node list, when it is a
// step's not-computed reason (a basis or run lead, and "not computed" at its
// start or end) whose words hold no engine key or node id ("/", "=", a
// rule's braces or a dotted key); else, and for a message of several lines,
// unreadRequirementWords.
func (w *reportingWords) unreadWords(text string) string {
	if line, ok := w.noCohortsLine(text); ok {
		return line
	}
	m := requirementNodes.FindStringSubmatch(text)
	if m == nil { // a message of several lines (an internal error's, with its stack)
		return unreadRequirementWords
	}
	body := m[1]
	lead, rest, ok := strings.Cut(body, ": ")
	if _, isRegime := w.regimes[lead]; !ok || !isRegime && lead != "run" {
		return unreadRequirementWords
	}
	body = strings.TrimSpace(rest)
	reason, isReason := strings.CutPrefix(body, "not computed: ")
	if !isReason && !strings.HasSuffix(body, "not computed") {
		return unreadRequirementWords
	}
	body = strings.TrimSpace(reason)
	if body == "" || strings.ContainsAny(body, "/={}") || dottedKey.MatchString(body) {
		return unreadRequirementWords
	}
	return lineStart(plainMessage(body))
}

// noCohortsLine is an IFRS 17 close's one line when it formed no cohorts
// (period's requirements file: "<basis>: " and the close's one sentence,
// compile.IFRS17NoCohortsText), which is already in the page's words.
func (w *reportingWords) noCohortsLine(msg string) (string, bool) {
	lead, rest, ok := strings.Cut(msg, ": ")
	if !ok || rest != compile.IFRS17NoCohortsText {
		return "", false
	}
	if _, isRegime := w.regimes[lead]; !isRegime {
		return "", false
	}
	return rest, true
}

// dottedKey is an engine key written with a dot ("setting.sba_curve").
var dottedKey = regexp.MustCompile(`\w\.\w`)

// lineStart is a log line starting with a capital ("These calculations
// have not been vetted. …"), unless it starts with a name ("fda: …", a product's
// name as written, or "wl (whole life): …", a name with its product type)
// or a number.
func lineStart(line string) string {
	first, _, _ := strings.Cut(line, " ")
	if line == "" || strings.HasSuffix(first, ":") || line[0] < 'a' || line[0] > 'z' || namedLead.MatchString(line) {
		return line
	}
	return strings.ToUpper(line[:1]) + line[1:]
}

// namedLead is a line led by a name and its product type in brackets
// ("wl (whole life): …"), which lineStart keeps as written.
var namedLead = regexp.MustCompile(`^[a-z0-9_]+ \([^()]*\): `)

// settingWords is a setting's label as a sentence starts with it.
func (w *reportingWords) settingWords(key string) string {
	return compile.SettingWords(w.settings[key], key)
}

// stepOf is the step a node id or step id names, nil for none.
func (w *reportingWords) stepOf(id string) *plan.Step {
	if strings.Contains(id, "/") {
		return period.Declaration(w.plans, id)
	}
	for _, p := range w.plans {
		if p == nil {
			continue
		}
		for i := range p.Steps {
			if p.Steps[i].ID == id {
				return &p.Steps[i]
			}
		}
	}
	return nil
}

// stepLabel is a step's label, else the label of the step that composes
// it alone (an unlabeled block step summed per entity, "Lapse cost").
func (w *reportingWords) stepLabel(id string) string {
	return compile.StepLabel(w.plans, w.stepOf, id)
}

// closeResults are the results a basis's close writes, by their labels,
// in the order a sentence names them: what is summed from the others
// last ("best estimate liability, lapse cost, risk margin and technical
// provisions").
func (w *reportingWords) closeResults() []string {
	return compile.CloseResults(w.plans, w.stepOf)
}

// reported are the results steps leave not computed, by their labels:
// those the close reports, in its order, when any is among them; else
// every labeled one, once each.
func (w *reportingWords) reported(steps []string) []string {
	return compile.Reported(w.plans, w.stepOf, steps)
}

// resultList is results named in a sentence, "the a", "the a and b",
// "the a, b and c", with its verb.
func resultList(results []string) (string, string) { return compile.ResultList(results) }

// isoDates writes the engine's dates year-month-day (D13).
func isoDates(msg string) string {
	months := map[string]string{"Jan": "01", "Feb": "02", "Mar": "03", "Apr": "04", "May": "05", "Jun": "06", "Jul": "07", "Aug": "08", "Sep": "09", "Oct": "10", "Nov": "11", "Dec": "12"}
	return engineDate.ReplaceAllStringFunc(msg, func(s string) string {
		x := engineDate.FindStringSubmatch(s)
		d := x[1]
		if len(d) == 1 {
			d = "0" + d
		}
		return x[3] + "-" + months[x[2]] + "-" + d
	})
}
