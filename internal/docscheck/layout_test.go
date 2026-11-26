package docscheck

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Sections are a product overview's ## headings, in order (the skill's
// "The product overview"). A heading may carry its number ("## 1. What it
// covers"); if it does, the number is its place.
var Sections = []string{
	"What it covers",
	"Inputs",
	"The month, in order",
	"Reserves and valuation",
	"A worked example",
	"What it does not do",
	"How it was checked",
}

var (
	numberedRe     = regexp.MustCompile(`^(\d+)\.\s+(.*)$`)
	lastReviewedRe = regexp.MustCompile(`^Last reviewed: \d{4}-\d{2}-\d{2}, \S.*\.$`)
)

// CheckLayout checks one product overview's text: its ## headings are
// Sections, in order, and its last line is "Last reviewed: <date>,
// <release>.".
func CheckLayout(text string) error {
	var got []string
	lines := splitLines(text)
	var errs []error
	forEachProse(lines, func(i int) {
		m := headingRe.FindStringSubmatch(lines[i])
		if m == nil || len(m[1]) != 2 {
			return
		}
		h := m[2]
		if n := numberedRe.FindStringSubmatch(h); n != nil {
			if n[1] != fmt.Sprint(len(got)+1) {
				errs = append(errs, fmt.Errorf("line %d: ## %s is section %d", i+1, h, len(got)+1))
			}
			h = n[2]
		}
		got = append(got, h)
	})
	if strings.Join(got, "|") != strings.Join(Sections, "|") {
		errs = append(errs, fmt.Errorf("## headings %q, want %q", got, Sections))
	}
	last := ""
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			last = s
			break
		}
	}
	if !lastReviewedRe.MatchString(last) {
		errs = append(errs, fmt.Errorf("the last line is %q, want \"Last reviewed: <YYYY-MM-DD>, <release>.\"", last))
	}
	return errors.Join(errs...)
}
