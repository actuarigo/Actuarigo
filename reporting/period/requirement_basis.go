package period

import (
	"slices"
	"strings"
)

// RequirementBasis reads persisted requirement sentences using their wire
// grammar: an exact regime prefix, or a node ID whose slash-separated path
// contains a known regime. A mention elsewhere in the sentence is never an
// attribution; a requirement without a basis belongs to shared inputs.
func RequirementBasis(text string, bases []string) string {
	prefix, _, found := strings.Cut(text, ":")
	if !found {
		return ""
	}
	if slices.Contains(bases, prefix) {
		return prefix
	}
	for _, segment := range strings.Split(prefix, "/") {
		if slices.Contains(bases, segment) {
			return segment
		}
	}
	return ""
}
