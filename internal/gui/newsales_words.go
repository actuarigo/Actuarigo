package gui

// The words for a sales plan the run cannot read (UI02_2c): the engine's
// messages (runner.LoadPlan, planmix.go) keyed by the plan's keys, said
// with the page's labels, in one place. A message no rule matches is kept
// as the engine wrote it, less the file name.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// planWordRule rewrites the messages its pattern matches.
type planWordRule struct {
	re    *regexp.Regexp
	words func(m []string) string
}

// planFilePrefix is the plan file's name the engine puts first.
var planFilePrefix = regexp.MustCompile(`^[^:\s]+\.ya?ml: `)

// planPeriod is a sales period's number on the page (issues[i] is i+1).
func planPeriod(i string) string {
	n, _ := strconv.Atoi(i)
	return strconv.Itoa(n + 1)
}

// planPct writes a share the loader's message gives as text as a
// percentage, through the one formatter (shareWord): 0.9 as 90%,
// 1.2000000000000002 as 120%.
func planPct(s string) string {
	x, err := yamlx.ParseFinite(s)
	if err != nil {
		return s
	}
	return shareWord(x)
}

// splitLabel is a mix field's label as the page shows it, in a sentence.
func splitLabel(field string) string {
	switch field {
	case "modal_premium":
		return "scheduled premium"
	case "face":
		return "face amount"
	}
	for _, c := range projection.Catalogue() {
		if c.Name == field && c.Label != "" {
			return strings.ToLower(c.Label[:1]) + c.Label[1:]
		}
	}
	return strings.ReplaceAll(field, "_", " ")
}

var planWordRules = []planWordRule{
	{regexp.MustCompile(`^mix\.splits\.(\w+): the shares add up to (\S+), not 1$`), func(m []string) string {
		return fmt.Sprintf("The %s split adds up to %s, not 100%%.", splitLabel(m[1]), planPct(m[2]))
	}},
	{regexp.MustCompile(`^mix\.splits\.(\w+)\.(.*): share (\S+) must not be negative$`), func(m []string) string {
		return fmt.Sprintf("The %s split: %s has a share below 0.", splitLabel(m[1]), m[2])
	}},
	{regexp.MustCompile(`^mix\.splits\.(\w+): (.*) is listed twice$`), func(m []string) string {
		return fmt.Sprintf("The %s split lists %s twice.", splitLabel(m[1]), m[2])
	}},
	{regexp.MustCompile(`^mix\.splits\.(\w+): give at least one value$`), func(m []string) string {
		return fmt.Sprintf("The %s split has no values.", splitLabel(m[1]))
	}},
	{regexp.MustCompile(`^mix\.splits\.issue_age: (\S+) overlaps (\S+)$`), func(m []string) string {
		return fmt.Sprintf("The issue age bands %s and %s overlap.", m[2], m[1])
	}},
	{regexp.MustCompile(`^mix\.splits\.issue_age: band "(.*)" ends before it starts$`), func(m []string) string {
		return fmt.Sprintf("The issue age band %s ends before it starts.", m[1])
	}},
	{regexp.MustCompile(`^mix\.splits\.issue_age: "(.*)" is not an age or a band lo-hi$`), func(m []string) string {
		return fmt.Sprintf("The issue age %s is not an age or a band such as 60-64.", m[1])
	}},
	{regexp.MustCompile(`^mix\.(?:every_policy|splits)\.\w+: (\w+) is set twice`), func(m []string) string {
		return fmt.Sprintf("The %s is set both on Every policy and as a split.", splitLabel(m[1]))
	}},
	{regexp.MustCompile(`^mix\.only\[(\d+)\]: it removes every policy where (.*): keep at least one value of (\w+) that has a share$`), func(m []string) string {
		return fmt.Sprintf("Exception %s removes every policy where %s: keep at least one %s.", planPeriod(m[1]), m[2], splitLabel(m[3]))
	}},
	{regexp.MustCompile(`^mix\.only\[(\d+)\]`), func(m []string) string {
		return fmt.Sprintf("Exception %s is not finished: choose its split, its value and the values kept.", planPeriod(m[1]))
	}},
	{regexp.MustCompile(`^issues\[(\d+)\] overlaps issues\[(\d+)\]`), func(m []string) string {
		return fmt.Sprintf("Sales periods %s and %s overlap: each month is in one period.", planPeriod(m[2]), planPeriod(m[1]))
	}},
	{regexp.MustCompile(`^issues\[(\d+)\]: to (\S+) is before from (\S+)$`), func(m []string) string {
		return fmt.Sprintf("Sales period %s ends before it starts.", planPeriod(m[1]))
	}},
	{regexp.MustCompile(`^issues\[(\d+)\]\.(from|to): "(.*)" must be a month, YYYY-MM$`), func(m []string) string {
		which := map[string]string{"from": "first", "to": "last"}[m[2]]
		return fmt.Sprintf("Sales period %s: its %s month, %s, is not a month such as 2027-01.", planPeriod(m[1]), which, m[3])
	}},
	{regexp.MustCompile(`^missing required key "issues\[(\d+)\]\.(from|to)"`), func(m []string) string {
		which := map[string]string{"from": "first", "to": "last"}[m[2]]
		return fmt.Sprintf("Sales period %s has no %s month.", planPeriod(m[1]), which)
	}},
	{regexp.MustCompile(`^issues\[(\d+)\]\.policies_per_(?:month|year) = \S+ must not be negative$`), func(m []string) string {
		return fmt.Sprintf("Sales period %s: the amount is below 0.", planPeriod(m[1]))
	}},
	{regexp.MustCompile(`^issues\[(\d+)\]\.growth_per_year = \S+ must be greater than -1$`), func(m []string) string {
		return fmt.Sprintf("Sales period %s: the growth must be above -100%% a year.", planPeriod(m[1]))
	}},
	{regexp.MustCompile(`^seasonality shares sum to (\S+), not 1$`), func(m []string) string {
		return fmt.Sprintf("The 12 months' shares add up to %s, not 100%%.", planPct(m[1]))
	}},
	{regexp.MustCompile(`^seasonality has \d+ shares`), func([]string) string {
		return "Give each of the 12 months' share."
	}},
	{regexp.MustCompile(`^seasonality\[(\d+)\] = \S+ must not be negative$`), func(m []string) string {
		n, _ := strconv.Atoi(m[1])
		return fmt.Sprintf("%s's share is below 0.", time.Month(n+1))
	}},
	{regexp.MustCompile(`^mix cell (\d+): (?:cell: )?(.*)$`), func(m []string) string {
		return fmt.Sprintf("Kind of policy %s: %s", m[1], m[2])
	}},
}

// planWords are the engine's messages on a sales plan in the page's words,
// one per line of each.
func planWords(msgs []string) []string {
	var out []string
	for _, msg := range msgs {
		for _, line := range strings.Split(yamlx.ShortMessage(msg), "\n") {
			line = strings.TrimSpace(planFilePrefix.ReplaceAllString(strings.TrimSpace(line), ""))
			if line == "" {
				continue
			}
			for _, r := range planWordRules {
				if m := r.re.FindStringSubmatch(line); m != nil {
					line = r.words(m)
					break
				}
			}
			out = append(out, plainMessage(line))
		}
	}
	return out
}
