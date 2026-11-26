package gui

import (
	"regexp"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// Before close_results.yaml, a completed test with no pass scalar could
// record its outcome only in a node note. Decode those four historical
// forms for the Results reader of an old close.
func legacyExclusionOutcome(notes []string) compile.ExclusionOutcome {
	for _, note := range notes {
		for _, outcome := range legacyExclusionOutcomes {
			if outcome.note.MatchString(note) {
				return outcome.value
			}
		}
	}
	return ""
}

var legacyExclusionOutcomes = []struct {
	note  *regexp.Regexp
	value compile.ExclusionOutcome
}{
	{regexp.MustCompile(`\bcertified as passing\b`), compile.ExclusionCertified},
	{regexp.MustCompile(`\belects not to run\b`), compile.ExclusionNotRun},
	{regexp.MustCompile(`\bmay not be used for term\b`), compile.ExclusionTerm},
	{regexp.MustCompile(`\bdoes not pass\b`), compile.ExclusionMaterialGuarantee},
}

// legacyExclusionTest reads the ratio and outcome from an old node file.
// An explicit pass scalar takes precedence over the historical note.
func legacyExclusionTest(n period.NodeReadback, ratio, pass string) (*float64, compile.ExclusionOutcome) {
	var v *float64
	var outcome compile.ExclusionOutcome
	for _, s := range n.Scalars {
		switch s.Name {
		case ratio:
			if ratio != "" {
				x := s.Value
				v = &x
			}
		case pass:
			outcome = compile.ExclusionFailed
			if s.Value == 1 {
				outcome = compile.ExclusionPassed
			}
		}
	}
	if outcome == "" {
		outcome = legacyExclusionOutcome(n.Notes)
	}
	return v, outcome
}
