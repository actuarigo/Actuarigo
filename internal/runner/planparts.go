package runner

// A sales plan as the GUI's new-sales screens read it (ReadPlanParts: its
// keys in the order written, the mix's splits and values too) and what it
// issues on a projection's months (Plan.Preview).

import (
	"fmt"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// PlanParts is a sales plan's keys.
type PlanParts struct {
	Cells       string        `json:"cells,omitempty"`
	CellsLayout string        `json:"cells_layout,omitempty"`
	Issues      []PeriodParts `json:"issues"`
	Seasonality []float64     `json:"seasonality,omitempty"`
	IssueDay    string        `json:"issue_day,omitempty"`
	Size        string        `json:"size"`
	Mix         *MixParts     `json:"mix,omitempty"`
}

// PeriodParts is one entry of issues.
type PeriodParts struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	PerMonth *float64 `json:"policies_per_month,omitempty"`
	PerYear  *float64 `json:"policies_per_year,omitempty"`
	Growth   *float64 `json:"growth_per_year,omitempty"`
}

// MixParts is a mix: its every_policy pairs, splits and exceptions, in the
// order written.
type MixParts struct {
	EveryPolicy [][2]string  `json:"every_policy"`
	Splits      []SplitParts `json:"splits"`
	Only        []OnlyParts  `json:"only"`
}

// SplitParts is one split.
type SplitParts struct {
	Field  string    `json:"field"`
	Values []string  `json:"values"`
	Shares []float64 `json:"shares"`
}

// OnlyParts is one exception.
type OnlyParts struct {
	When  [][2]string `json:"when"`
	Field string      `json:"field"`
	Keep  []string    `json:"keep"`
}

// ReadPlanParts reads a sales plan's keys (and its extends chain), strictly,
// without its cells.
func ReadPlanParts(path string) (*PlanParts, error) {
	var f planFile
	if _, _, err := yamlx.LoadExtends(path, planPathKeys, &f); err != nil {
		return nil, err
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	out := &PlanParts{Cells: str(f.Cells), CellsLayout: str(f.CellsLayout), IssueDay: str(f.IssueDay), Size: str(f.Size), Seasonality: f.Seasonality, Issues: []PeriodParts{}}
	if out.Size == "" {
		out.Size = sizePolicies
	}
	for _, e := range f.Issues {
		out.Issues = append(out.Issues, PeriodParts{From: str(e.From), To: str(e.To), PerMonth: e.PoliciesPerMonth, PerYear: e.PoliciesPerYear, Growth: e.GrowthPerYear})
	}
	if m := f.Mix; m != nil {
		mp := &MixParts{EveryPolicy: [][2]string{}, Splits: []SplitParts{}, Only: []OnlyParts{}}
		for _, kv := range m.EveryPolicy {
			mp.EveryPolicy = append(mp.EveryPolicy, [2]string{kv.Key, kv.Value})
		}
		for _, sp := range m.Splits {
			mp.Splits = append(mp.Splits, SplitParts{Field: sp.Field, Values: sp.Values, Shares: sp.Shares})
		}
		for _, o := range m.Only {
			op := OnlyParts{Field: o.Field, Keep: o.Keep, When: [][2]string{}}
			for _, kv := range o.When {
				op.When = append(op.When, [2]string{kv.Key, kv.Value})
			}
			mp.Only = append(mp.Only, op)
		}
		out.Mix = mp
	}
	return out, nil
}

// PlanYear is what a plan issues in one calendar year of a projection: its
// amount in the plan's unit and its policies (the first and last years may
// be part years: Label "Nov–Dec 2026").
type PlanYear struct {
	Year     int     `json:"year"`
	Label    string  `json:"label"`
	Months   int     `json:"months"`
	Amount   float64 `json:"amount"`
	Policies float64 `json:"policies"`
}

// PlanPreview is a plan laid on a projection's months.
type PlanPreview struct {
	Years    []PlanYear `json:"years"`
	Warnings []string   `json:"warnings"`
}

// tally lays the plan on the months starting at starts and totals what it
// issues in each bucket, key of the issue date (amount in the plan's unit,
// policies from its model points); year names a bucket's PlanYear.Year. It
// returns the buckets, the issues and the schedule's warnings.
func (p *Plan) tally(starts []time.Time, key func(time.Time) int, year func(int) int) (map[int]*PlanYear, []planIssue, []string) {
	issues, warns, _ := p.schedule(starts)
	by := map[int]*PlanYear{}
	for _, is := range issues {
		k := key(starts[is.month])
		py := by[k]
		if py == nil {
			py = &PlanYear{Year: year(k)}
			by[k] = py
		}
		py.Amount += is.total
	}
	for _, mp := range p.modelPoints(issues, starts) {
		if py := by[key(mp.IssueDate)]; py != nil {
			py.Policies += mp.PolicyCount
		}
	}
	return by, issues, warns
}

// PreviewOwn lays the plan on its own months, from its first issue month
// to its last, with no projection's date or horizon: what each plan year
// issues (year 1 its first 12 months), labeled generically ("Year 1",
// "Year 2"; a last part year "Months 13–14"). It has no warnings of months
// outside a projection: it reads none.
func (p *Plan) PreviewOwn() PlanPreview {
	out := PlanPreview{Years: []PlanYear{}, Warnings: []string{}}
	if len(p.Periods) == 0 {
		return out
	}
	first, last := p.Periods[0].From, p.Periods[0].To
	for _, pp := range p.Periods {
		if pp.From.Before(first) {
			first = pp.From
		}
		if pp.To.After(last) {
			last = pp.To
		}
	}
	first = time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC)
	months := (last.Year()-first.Year())*12 + int(last.Month()) - int(first.Month()) + 1
	if months <= 0 || months > yamlx.MaxHorizonYears*12 {
		return out
	}
	starts := make([]time.Time, months)
	for t := range starts {
		starts[t] = first.AddDate(0, t, 0)
	}
	monthIndex := func(d time.Time) int { return (d.Year()-first.Year())*12 + int(d.Month()) - int(first.Month()) }
	byYear, _, _ := p.tally(starts, func(d time.Time) int { return monthIndex(d) / 12 }, func(k int) int { return k + 1 })
	for k := 0; k*12 < months; k++ {
		py := byYear[k]
		if py == nil {
			continue
		}
		py.Months = min(12, months-k*12)
		py.Label = fmt.Sprintf("Year %d", k+1)
		if py.Months < 12 {
			py.Label = fmt.Sprintf("Months %d–%d", k*12+1, k*12+py.Months)
		}
		out.Years = append(out.Years, *py)
	}
	return out
}
