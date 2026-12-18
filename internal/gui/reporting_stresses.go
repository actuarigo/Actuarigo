package gui

import (
	"net/http"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

type reportingStressPair = period.StressPairReadback
type reportingStressEdit = period.StressEditReadback
type reportingStress = period.StressReadback

func (s *Server) stressReadbackReader(set projection.Settings) period.StressReadbackReader {
	return period.StressReadbackReader{ReadFile: s.files().Read, LiabilityOptions: valuationLiabilityOptions(set)}
}

// stressesQuietNote is the engine's quiet note for a declared stress that
// cannot be made with the current inputs, and stressesNote the page's words
// for it (VP3c: nothing on a page is called Reporting).
const (
	stressesQuietNote = "Some reporting stresses are unavailable with the current inputs."
	stressesNote      = "Some of the valuation's required stresses are unavailable with the current inputs."
)

// reportingStresses are the stresses the bases of the model's valuations
// declare, each valuation read by its name and its messages put in its own
// basis's words (VP3c: no page reads only the first); a basis two
// valuations share is one group, a stress both declare one row holding
// each valuation's blocks (mergeStressGroups). The answer is in plain
// words already (wordsDone).
func (s *Server) reportingStresses(r *http.Request) (any, error) {
	set, err := valuationModelSettings(s.modelPath())
	if err != nil {
		return nil, err
	}
	if !set.ReportingOn() {
		return nil, notFound(period.ErrNoReporting)
	}
	st := set // the model as a valuation reads it (valuation_model.go)
	var parts []stressPart
	for _, v := range set.Reporting {
		setup, err := valuationSetup(&set, v.Name)
		if err != nil {
			return nil, err
		}
		plans, err := s.reportingPlans(setup)
		if err != nil {
			return nil, err
		}
		groups, err := s.stressReadbackReader(st).Read(setup, plans, st)
		if err != nil {
			return nil, err
		}
		parts = append(parts, stressPart{groups, s.reportingWordsOf(v.Name)})
	}
	return wordsDone{stressesOf(parts)}, nil
}

// stressPart is one valuation's stress read-back and its basis's words.
type stressPart struct {
	groups *period.StressGroupsReadback
	words  *reportingWords
}

// stressesOf is the page's answer from each valuation's read-back: each in
// its own words (stressWords), then merged in the model's order.
func stressesOf(parts []stressPart) *period.StressGroupsReadback {
	var out *period.StressGroupsReadback
	for _, p := range parts {
		stressWords(p.groups, p.words)
		if out == nil {
			out = p.groups
			continue
		}
		out = mergeStressGroups(out, p.groups)
	}
	return out
}

// stressWords puts a valuation's stress read-back in its basis's words:
// the strings reportingWords.response would (notes, quiet_note, a pair's
// text and consequence), the quiet note the page's own (stressesNote).
func stressWords(g *period.StressGroupsReadback, w *reportingWords) {
	if g.QuietNote == stressesQuietNote {
		g.QuietNote = stressesNote
	}
	g.QuietNote = w.plain(g.QuietNote)
	for i := range g.Bases {
		for j := range g.Bases[i].Stresses {
			row := &g.Bases[i].Stresses[j]
			for k := range row.Notes {
				row.Notes[k] = w.plain(row.Notes[k])
			}
			for k := range row.Pairs {
				row.Pairs[k].Text = w.plain(row.Pairs[k].Text)
				row.Pairs[k].Consequence = w.plain(row.Pairs[k].Consequence)
			}
		}
	}
}

// mergeStressGroups is a's groups with b's: a basis already in a takes b's
// stresses; a stress it already lists (by name and file: one written from a
// change has no file) takes b's products, blocks, edits and notes it does
// not list; another is added after.
func mergeStressGroups(a, b *period.StressGroupsReadback) *period.StressGroupsReadback {
	for _, g := range b.Bases {
		i := slices.IndexFunc(a.Bases, func(x period.StressBasisReadback) bool { return x.Regime == g.Regime && x.Label == g.Label })
		if i < 0 {
			a.Bases = append(a.Bases, g)
			continue
		}
		for _, row := range g.Stresses {
			j := slices.IndexFunc(a.Bases[i].Stresses, func(x period.StressReadback) bool { return x.Name == row.Name && x.File == row.File })
			if j < 0 {
				a.Bases[i].Stresses = append(a.Bases[i].Stresses, row)
				continue
			}
			mergeStress(&a.Bases[i].Stresses[j], row)
		}
	}
	if a.QuietNote == "" {
		a.QuietNote = b.QuietNote
	}
	return a
}

// mergeStress puts b, the same stress read from another valuation, into a.
func mergeStress(a *period.StressReadback, b period.StressReadback) {
	added := false
	for _, l := range b.Lines {
		if !slices.Contains(a.Lines, l) {
			a.Lines, added = append(a.Lines, l), true
		}
	}
	if added {
		a.LinesText = strings.Join(a.Lines, ", ")
	}
	for _, p := range b.Pairs {
		if !slices.ContainsFunc(a.Pairs, func(x period.StressPairReadback) bool { return x.Member == p.Member && x.Setting == p.Setting }) {
			a.Pairs = append(a.Pairs, p)
		}
	}
	for _, e := range b.Edits {
		if !slices.ContainsFunc(a.Edits, func(x period.StressEditReadback) bool { return x.Line == e.Line && x.Path == e.Path }) {
			a.Edits = append(a.Edits, e)
		}
	}
	for _, n := range b.Notes {
		if !slices.Contains(a.Notes, n) {
			a.Notes = append(a.Notes, n)
		}
	}
	if a.Requirement == "" {
		a.Requirement = b.Requirement
	}
	if !b.Filled && a.Filled {
		a.Filled, a.Status = false, b.Status
	}
}
