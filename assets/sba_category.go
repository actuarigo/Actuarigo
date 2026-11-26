package assets

import "strings"

// SBACategory is a user's eligibility tag. Its byte representation occupies
// existing holding padding; it never widens the monthly projection's Bond copy.
// The zero value is uncategorised. Text is decoded only at input/output boundaries.
type SBACategory uint8

const (
	SBAUncategorised SBACategory = iota
	SBAAcceptable
	SBAApproval
	SBALimited
	SBANotEligible
)

// String returns the canonical holdings-file label, or blank for no category.
func (c SBACategory) String() string {
	if c == SBAUncategorised || int(c) > len(sbaCategoryField.Choices) {
		return ""
	}
	return sbaCategoryField.Choices[int(c)-1]
}

func parseSBACategory(text string) (SBACategory, bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return SBAUncategorised, true
	}
	for i, choice := range sbaCategoryField.Choices {
		if text == choice {
			return SBACategory(i + 1), true
		}
	}
	return SBAUncategorised, false
}
