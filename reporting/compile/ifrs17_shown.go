package compile

// A cohort's profitability as the close shows it (IF4 I, owner
// 2026-12-10): contracts are sorted into cohorts one by one by a test that
// adds a load standing in for the risk adjustment (onerousLoad), and the
// cohort is then measured with its own risk adjustment. The sorting
// stands (a cohort keeps its label and its contracts); what the close's
// files show follows the measure: a cohort sorted onerous that carries no
// loss component once measured is shown "Not onerous", and the close says
// so once for each product (IFRS17ShownInformation).

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// IFRS17NotOnerous is the profitability shown for a cohort sorted onerous
// that carries no loss component once measured.
const IFRS17NotOnerous = "Not onerous"

// ifrs17OnerousLabel is the sorting's onerous profitability (groups.yaml).
const ifrs17OnerousLabel = "onerous"

// IFRS17SortLoad is the onerous test load a line's contracts were sorted
// with at this close (onerousLoad): Given false when the test had none.
type IFRS17SortLoad struct {
	Load  float64
	Given bool
}

// measuredNotOnerous reports whether a cohort of contracts issued sorted
// onerous (prof) carries no loss component at the close (to the cent).
func (v *IFRS17CSMValues) measuredNotOnerous(prof string) bool {
	if v.Held || prof != ifrs17OnerousLabel {
		return false
	}
	lc := v.Items[IFRS17LossComponent]
	return !math.IsNaN(lc) && math.Abs(lc) < 0.005
}

// shownProfitability is the cohort's profitability (prof, its label's) in
// words as the close shows it: Not onerous for a cohort sorted onerous
// that carries no loss component, else its label's words.
func (v *IFRS17CSMValues) shownProfitability(prof string) string {
	if v.measuredNotOnerous(prof) {
		return IFRS17NotOnerous
	}
	return IFRS17ProfitabilityWords(prof)
}

// IFRS17ShownInformation are the close's lines, one per product, for the
// cohorts sorted onerous that carry no loss component once measured
// (shown Not onerous): those recognized at this close name the test's
// load; those recognized before say they were sorted when first
// recognized. None when sorting and measure agree.
func IFRS17ShownInformation(rep *rungraph.Report) []string {
	type count struct{ now, before, margin int }
	counts := map[string]*count{}
	loads := map[string]IFRS17SortLoad{}
	var order []string
	for _, n := range rep.Nodes {
		if strings.HasPrefix(n.ID, "aoc/") {
			continue
		}
		out, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		r, ok := out.(*Result)
		if !ok || r.NotComputed != "" || r.IFRS17CSM == nil {
			continue
		}
		v := r.IFRS17CSM
		c, ok := parseIFRS17CohortAs(strings.Split(v.Unit, "/"), v.Held)
		if !ok || !v.measuredNotOnerous(c.Profitability) {
			continue
		}
		for _, l := range v.Lines {
			k := counts[l]
			if k == nil {
				k = &count{}
				counts[l] = k
				order = append(order, l)
			}
			// Recognized at this close, or joined by contracts recognized
			// at this close (its new business item): sorted by this
			// close's load.
			if v.Initial || v.Items[IFRS17CSMNew] != 0 {
				k.now++
				loads[l] = v.SortLoads[l]
			} else {
				k.before++
			}
			if v.Items[IFRS17CSMPart] > 0 {
				k.margin++
			}
		}
	}
	var info []string
	for _, l := range order {
		k := counts[l]
		if k.now > 0 {
			info = append(info, IFRS17ShownNotOnerousText(l, k.now, loads[l], k.margin > 0))
		}
		if k.before > 0 {
			info = append(info, IFRS17ShownNotOnerousBeforeText(l, k.before))
		}
	}
	return info
}

// cohortsWord is n cohorts in words ("1 cohort was", "2 cohorts were").
func cohortsWord(n int) string {
	if n == 1 {
		return "1 cohort was"
	}
	return fmt.Sprintf("%d cohorts were", n)
}

// IFRS17ShownNotOnerousText is the close's line for a product's cohorts
// recognized at this close that the test sorted onerous and that carry no
// loss component once measured (margin: a contractual service margin).
func IFRS17ShownNotOnerousText(line string, n int, load IFRS17SortLoad, margin bool) string {
	test := "by the test without a risk adjustment"
	if load.Given {
		test = "by the test's risk adjustment load of " + strconv.FormatFloat(load.Load, 'g', 6, 64)
	}
	carries := "no loss component"
	if margin {
		carries = "a contractual service margin"
	}
	return fmt.Sprintf("%s: %s sorted as onerous %s but %s %s once measured, so %s shown as not onerous.",
		line, cohortsWord(n), test, carriesVerb(n), carries, itWord(n))
}

// IFRS17ShownNotOnerousBeforeText is the close's line for a product's
// cohorts recognized before this close, sorted onerous then, that carry
// no loss component at this close.
func IFRS17ShownNotOnerousBeforeText(line string, n int) string {
	return fmt.Sprintf("%s: %s sorted as onerous when first recognized but %s no loss component at this close, so %s shown as not onerous.",
		line, cohortsWord(n), carriesVerb(n), itWord(n))
}

func carriesVerb(n int) string {
	if n == 1 {
		return "carries"
	}
	return "carry"
}

func itWord(n int) string {
	if n == 1 {
		return "it is"
	}
	return "they are"
}

// sortLoads are the onerous test loads of a cohort's lines at this close
// (onerousLoad), by line: only for a cohort of contracts issued sorted
// onerous, nil otherwise.
func (c *compiler) sortLoads(fs *fstep, held bool, unit string, lines []string) map[string]IFRS17SortLoad {
	if held {
		return nil
	}
	co, ok := parseIFRS17CohortAs(strings.Split(unit, "/"), false)
	if !ok || co.Profitability != ifrs17OnerousLabel {
		return nil
	}
	facts, err := c.ifrs17LineFacts(fs.b.plan.Dir)
	if err != nil {
		return nil
	}
	out := map[string]IFRS17SortLoad{}
	for _, l := range lines {
		f, ok := facts[l]
		if !ok {
			continue
		}
		load, from := c.onerousLoad(fs, f)
		out[l] = IFRS17SortLoad{Load: load, Given: from != loadNone}
	}
	return out
}

// IFRS17NotOnerousWords is an onerous cohort's label in words as shown
// when it carries no loss component ("Universal life 2025 · Not
// onerous"); ok is false for a label that is no cohort of contracts
// issued sorted onerous.
func IFRS17NotOnerousWords(label string) (string, bool) {
	c, ok := ParseIFRS17Cohort(label)
	if !ok || c.Held || c.Profitability != ifrs17OnerousLabel {
		return "", false
	}
	return strings.TrimSuffix(IFRS17CohortWords(label), IFRS17ProfitabilityWords(ifrs17OnerousLabel)) + IFRS17NotOnerous, true
}

// ifrs17NamesCohort reports whether words name the cohort label: its
// label in words, or for a cohort sorted onerous its words as shown not
// onerous (a file written against a close that showed it so still
// matches).
func ifrs17NamesCohort(words, label string) bool {
	if words == IFRS17CohortWords(label) {
		return true
	}
	shown, ok := IFRS17NotOnerousWords(label)
	return ok && words == shown
}

// shownCohortWords is the cohort's label in words as the close shows it:
// Not onerous for a cohort sorted onerous that carries no loss component.
func (v *IFRS17CSMValues) shownCohortWords(prof string) string {
	if v.measuredNotOnerous(prof) {
		if w, ok := IFRS17NotOnerousWords(v.Unit); ok {
			return w
		}
	}
	return IFRS17CohortWords(v.Unit)
}

// IFRS17SortingWords are a cohort's words by its sorting: words shown not
// onerous ("Whole life 2026 · Not onerous") are its onerous cohort's
// ("Whole life 2026 · Onerous"); any other text is itself.
func IFRS17SortingWords(words string) string {
	if head, cut := strings.CutSuffix(words, " · "+IFRS17NotOnerous); cut {
		return head + " · " + IFRS17ProfitabilityWords(ifrs17OnerousLabel)
	}
	return words
}

// IFRS17SameCohortWords reports whether two of a block's cohort names name
// one cohort: equal, or one the other's as shown not onerous (a cohort's
// name may change between closes as its measure does).
func IFRS17SameCohortWords(a, b string) bool {
	return a == b || IFRS17SortingWords(a) == IFRS17SortingWords(b)
}
