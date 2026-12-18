package compile

// An imported opening at an IFRS 17 first close (opening: given, IP2c
// §3): the cohorts the opening balances file gives, and the contracts
// issued before the period whose cohorts it leaves out, which start fresh
// (IP1 §1, D1).

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// IFRS17RowNames reports whether a balances row is a unit's: the unit
// itself, or an IFRS 17 cohort by its label in words (IFRS17CohortWords,
// "Whole life 2025 · Other"; a cohort sorted onerous also as shown not
// onerous, ifrs17NamesCohort) on a row of its block (or treaty) and
// entity (a row with no entity matches any).
func IFRS17RowNames(b BalanceRow, unit string) bool {
	if b.Unit == unit {
		return true
	}
	c, ok := ParseIFRS17Cohort(unit)
	return ok && b.Unit != "" && b.Block == c.Block && (c.Entity == "" || b.Entity == c.Entity) && ifrs17NamesCohort(b.Unit, unit)
}

// openingNames are the balances an imported opening gives a cohort's
// measurement by: a cohort with either is opened from the file
// (csmInputs.openingCSM), one with neither is recognized at this close.
var openingNames = []string{"csm", IFRS17LossComponent}

// givenOpening reports whether the close is a first close whose opening
// is imported (the valuation's opening: given).
func (c *compiler) givenOpening() bool {
	return c.firstClose() && c.setup.IFRS17.Opening == "given"
}

// openingGives is, at a first close with an imported opening, whether the
// opening balances file gives a cohort to a record of line l issued
// before the period, read before the record's profitability is known: a
// record is given when the file gives a CSM or a loss component to a
// cohort of the record's block, product (or whole block), fiscal issue
// year and entity, at any profitability. A record with none starts fresh.
// nil when the close's opening is not imported or the line's facts cannot
// be read (every older record then starts fresh).
func (c *compiler) openingGives(basis, dir string, l projection.Line) func(*projection.ModelPoint) bool {
	if !c.givenOpening() {
		return nil
	}
	var rows []BalanceRow
	if or, ok := c.in.Balances.(OpeningRows); ok {
		for _, r := range or.OpeningRows() {
			if r.Basis == basis && r.Unit != "" && slices.Contains(openingNames, r.Name) {
				rows = append(rows, r)
			}
		}
	}
	facts, err := c.ifrs17LineFacts(dir)
	if err != nil {
		return nil
	}
	f, ok := facts[l.Name]
	if !ok {
		return nil
	}
	block, entity, _ := c.cohortPlace(l.Name)
	ye, _ := c.yearEnd(l.Name)
	if ye.Month == 0 {
		ye = projection.MonthDay{Month: 12, Day: 31}
	}
	years := map[int]bool{}
	return func(mp *projection.ModelPoint) bool {
		y := projection.FiscalYear(mp.IssueDate, ye)
		given, seen := years[y]
		if seen {
			return given
		}
		for _, p := range IFRS17Profitabilities {
			key := strings.Join([]string{block, f.CohortProduct, strconv.Itoa(y), p, entity}, "/")
			if slices.ContainsFunc(rows, func(r BalanceRow) bool { return IFRS17RowNames(r, key) }) {
				given = true
				break
			}
		}
		years[y] = given
		return given
	}
}

// IFRS17OpeningOmittedText is the close's line, said once, at a first
// close with imported balances whose file leaves out a cohort of
// contracts issued before the period (IP2c §3.2; IP1 §1, D1).
func IFRS17OpeningOmittedText(start time.Time) string {
	return fmt.Sprintf("IFRS 17 cohorts of contracts issued before %s that the opening balances file does not give start at this close with no history (a fresh start): contracts of an issue year the file gives no cohort of are not tested for a loss, and each such cohort opens with no loss component and, where it is a liability, no contractual service margin.", start.Format(yamlx.DateLayout))
}
