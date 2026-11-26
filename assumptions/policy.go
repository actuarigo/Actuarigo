package assumptions

import (
	"fmt"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Policy holds the policy attributes an assumption can vary by.
type Policy struct {
	Sex      Sex
	IssueAge int
	PlanCode string
	UWClass  UWClass      // "" when the in-force file does not give one
	Smoker   SmokerStatus // "" when the in-force file does not give one
	Cohort   string
	// Attrs are the in-force attributes the line's layout declares
	// (attributes:), by name, as text; nil when it declares none.
	Attrs map[string]string
	// Numbers are the attributes the layout declares kind: number, whose
	// cells a rule compares as numbers (the layout's list, shared).
	Numbers []string
	// Clock places the policy's months in time, for a list read from a
	// table by calendar or projection year (ListIndexFor); zero where no
	// projection sets it (a check, the GUI).
	Clock PolicyClock
	// LevelMonths is the policy's level term in months (its coverage
	// period), where a list by post-level year starts (ForFrom); 0 where
	// none is set.
	LevelMonths int
}

// PolicyClock is where a policy's months fall in time: Start is the
// projection start's month (year × 12 + month − 1), Duration the policy's
// months since issue at the projection start, so policy month k is
// projection month k − Duration (0 the first) and falls in calendar month
// Start + k − Duration, as the engine dates months (calYearOf).
type PolicyClock struct{ Start, Duration int }

func (p Policy) String() string {
	s := fmt.Sprintf("sex %v, issue age %d, plan %q, uw class %q, smoker %q, cohort %q",
		p.Sex, p.IssueAge, p.PlanCode, p.UWClass, p.Smoker, p.Cohort)
	names := make([]string, 0, len(p.Attrs))
	for n := range p.Attrs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s += fmt.Sprintf(", %s %q", n, p.Attrs[n])
	}
	return s
}

// TableKey is the policy's key into a keyed table: its sex, smoker status
// and class.
func (p Policy) TableKey() TableKey {
	return TableKey{Sex: p.Sex, Smoker: p.Smoker, UWClass: p.UWClass}
}

// UWClass is an underwriting (risk) class. The empty class means the policy
// has none: it matches only rules that do not name a class.
type UWClass string

const (
	Substandard    UWClass = "substandard"
	Standard       UWClass = "standard"
	StandardPlus   UWClass = "standard_plus"
	Preferred      UWClass = "preferred"
	SuperPreferred UWClass = "super_preferred"
)

// UWClasses lists the underwriting classes, from highest mortality to lowest.
var UWClasses = []UWClass{Substandard, Standard, StandardPlus, Preferred, SuperPreferred}

// ParseUWClass accepts a class name in any case, with spaces, hyphens or
// underscores between words ("Standard Plus", "super-preferred"),
// "standard+" for standard plus, and the SOA's residual standard (the
// standard class of a preferred structure: "residual", "residual
// standard", "RS") for standard.
func ParseUWClass(s string) (UWClass, error) {
	n := normUWClass(s)
	if n == "standard+" {
		return StandardPlus, nil
	}
	if residualNames[n] {
		return Standard, nil
	}
	for _, c := range UWClasses {
		if n == string(c) {
			return c, nil
		}
	}
	// Not Choice: spaces and hyphens read as _, and standard+ and residual
	// standard are aliases.
	names := make([]string, len(UWClasses))
	for i, c := range UWClasses {
		names[i] = string(c)
	}
	return "", fmt.Errorf("%w (residual standard is read as standard)", yamlx.ChoiceError("uw_class", s, names...))
}

// normUWClass is a class cell lower case, its words joined by _.
func normUWClass(s string) string {
	return uwClassSeparators.Replace(strings.ToLower(strings.TrimSpace(s)))
}

// residualNames are the spellings of the SOA's residual standard class,
// after normUWClass: read as standard.
var residualNames = map[string]bool{"residual": true, "residual_standard": true, "rs": true}

// isResidualStandard reports whether a class cell names the class as the
// SOA's residual standard (it reads as standard): the loaders use it to
// name a table or rule list holding standard twice, once by each name.
func isResidualStandard(s string) bool { return residualNames[normUWClass(s)] }

// uwClassSeparators and smokerSeparators are built once: the in-force
// reader parses a class and a status on every record. A Replacer is safe
// for concurrent use.
var (
	uwClassSeparators = strings.NewReplacer(" ", "_", "-", "_")
	smokerSeparators  = strings.NewReplacer("-", "", "_", "", " ", "")
)

// SmokerStatus is a smoker or nonsmoker status. The empty status means the
// policy has none: it matches only rules that do not name a status.
type SmokerStatus string

const (
	Smoker    SmokerStatus = "smoker"
	Nonsmoker SmokerStatus = "nonsmoker"
)

// ParseSmokerStatus accepts smoker or nonsmoker (also non-smoker, non_smoker)
// in any case, or the codes S (also SM, as the SOA tables write it) and NS.
func ParseSmokerStatus(s string) (SmokerStatus, error) {
	switch smokerSeparators.Replace(strings.ToLower(strings.TrimSpace(s))) {
	case "smoker", "s", "sm":
		return Smoker, nil
	case "nonsmoker", "ns":
		return Nonsmoker, nil
	}
	// Not Choice: separators are dropped, and S and NS are aliases.
	return "", yamlx.ChoiceError("smoker", s, string(Smoker), string(Nonsmoker))
}
