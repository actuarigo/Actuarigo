package runner

// A sales plan as the GUI's new-sales screens read it (ReadPlanParts: its
// keys in the order written, the mix's splits and values too) and what it
// issues on a projection's months (Plan.Preview).

import (
	"fmt"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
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

// Preview lays the plan on the months of a projection starting the day
// after valuation, for months months: what each calendar year issues, and
// the warnings a run would give (months before the start or past the
// horizon).
func (p *Plan) Preview(valuation time.Time, months int) PlanPreview {
	start := projection.Config{ValuationDate: valuation}.ProjectionStart()
	starts := make([]time.Time, months)
	for t := range starts {
		starts[t] = projection.AddMonths(start, t)
	}
	issues, warns, _ := p.schedule(starts)
	out := PlanPreview{Years: []PlanYear{}, Warnings: warns}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	byYear := map[int]*PlanYear{}
	monthsIn := map[int]map[int]bool{}
	mps := p.modelPoints(issues, starts)
	for _, is := range issues {
		y := starts[is.month].Year()
		py := byYear[y]
		if py == nil {
			py = &PlanYear{Year: y}
			byYear[y] = py
			monthsIn[y] = map[int]bool{}
			out.Years = append(out.Years, PlanYear{})
		}
		py.Amount += is.total
		monthsIn[y][int(starts[is.month].Month())] = true
	}
	for _, mp := range mps {
		byYear[mp.IssueDate.Year()].Policies += mp.PolicyCount
	}
	i := 0
	for y := range 3000 {
		py := byYear[y]
		if py == nil {
			continue
		}
		py.Months = len(monthsIn[y])
		py.Label = fmt.Sprint(y)
		if py.Months < 12 {
			lo, hi := 13, 0
			for m := range monthsIn[y] {
				lo, hi = min(lo, m), max(hi, m)
			}
			f := func(m int) string { return time.Month(m).String()[:3] }
			if lo == hi {
				py.Label = fmt.Sprintf("%s %d", f(lo), y)
			} else {
				py.Label = fmt.Sprintf("%s–%s %d", f(lo), f(hi), y)
			}
		}
		out.Years[i] = *py
		i++
	}
	return out
}
