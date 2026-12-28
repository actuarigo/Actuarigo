package projection

import (
	"slices"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The calendar the band checks read has the engine's months.
func TestConfigCalendarIsTheEngines(t *testing.T) {
	for _, v := range []time.Time{date(2025, 12, 31), date(2026, 3, 15), date(2026, 1, 30)} {
		cfg := Config{HorizonMonths: 26, ValuationDate: v, Product: ProductTerm}
		e, err := NewEngine(&assumptions.Basis{}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if c := cfg.Calendar(); !slices.Equal(c.Starts, e.PeriodStarts()) || !c.End.Equal(e.monthStart(e.n)) || !c.Valuation.Equal(v) {
			t.Errorf("%v: %v, the engine %v", v, c, e.PeriodStarts())
		}
	}
}

// The band check's issue date for a record in force is the projection's own:
// the record's, or by its duration for a record with none.
func TestInforceIssuedIsTheEngines(t *testing.T) {
	for _, v := range []time.Time{date(2025, 12, 31), date(2026, 3, 15), {}} {
		cfg := Config{HorizonMonths: 12, ValuationDate: v}
		e := &Engine{cfg: cfg, hasDates: !v.IsZero()}
		if e.hasDates {
			e.calStart = cfg.ProjectionStart()
		}
		for _, mp := range []ModelPoint{{IssueDate: date(2018, 3, 1), DurationMonths: 5}, {DurationMonths: 94}, {}} {
			if got, want := InforceIssued(v)(mp.IssueDate, mp.DurationMonths), e.issueDateOf(&mp); !got.Equal(want) {
				t.Errorf("valuation %v, %v: %v, the engine %v", v, mp.DurationMonths, got, want)
			}
		}
	}
	if got := InforceIssued(date(2025, 12, 31))(time.Time{}, 94); !got.Equal(date(2018, 3, 1)) {
		t.Errorf("94 months before 2026-01-01: %v", got)
	}
}
