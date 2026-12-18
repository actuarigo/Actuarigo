package projection

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestDatesAreTheLeafs: a projection's dates (DateKeys) are read only from
// the file a run names, never from a file it extends; a file that extends
// nothing reads its own as always; two projections over one model each
// read their own.
func TestDatesAreTheLeafs(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	model := write("model.yaml", "valuation_date: 2025-12-31\nhorizon_years: 40\ntime_step: monthly\ncash_flow_timing: 0.25\nlines_of_business: []\n")
	bare := write("bare.projection.yaml", "extends: model.yaml\n")
	q4 := write("q4.projection.yaml", "extends: model.yaml\nvaluation_date: 2026-12-31\nhorizon_years: 30\ncash_flow_timing: 0.5\n")
	q1 := write("q1.projection.yaml", "extends: model.yaml\nvaluation_date: 2026-03-31\nhorizon_years: 20\n")
	chained := write("chained.projection.yaml", "extends: q4.projection.yaml\n")

	load := func(p string) Settings {
		t.Helper()
		s, err := LoadSettings(p)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(p), err)
		}
		return s
	}
	date := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }

	// A file that extends nothing is its own leaf: as today.
	if s := load(model); !s.ValuationDate.Equal(date("2025-12-31")) || s.HorizonYears != 40 || s.CashFlowTiming != 0.25 || s.TimeStep != "monthly" {
		t.Errorf("the model named directly: %v %d %v %s", s.ValuationDate, s.HorizonYears, s.CashFlowTiming, s.TimeStep)
	}
	// A leaf that sets none reads none of its base's.
	if s := load(bare); !s.ValuationDate.IsZero() || s.HorizonYears != 0 || s.CashFlowTiming != DefaultCashFlowTiming || s.TimeStep != "monthly" {
		t.Errorf("a leaf with no dates: %v %d %v %s", s.ValuationDate, s.HorizonYears, s.CashFlowTiming, s.TimeStep)
	}
	// Two projections of one model, each its own.
	if s := load(q4); !s.ValuationDate.Equal(date("2026-12-31")) || s.HorizonYears != 30 || s.CashFlowTiming != 0.5 {
		t.Errorf("q4: %v %d %v", s.ValuationDate, s.HorizonYears, s.CashFlowTiming)
	}
	if s := load(q1); !s.ValuationDate.Equal(date("2026-03-31")) || s.HorizonYears != 20 || s.CashFlowTiming != DefaultCashFlowTiming {
		t.Errorf("q1 (its cash flow timing blank, not its base's): %v %d %v", s.ValuationDate, s.HorizonYears, s.CashFlowTiming)
	}
	// Not through a longer chain either.
	if s := load(chained); !s.ValuationDate.IsZero() || s.HorizonYears != 0 {
		t.Errorf("a leaf extending a projection: %v %d", s.ValuationDate, s.HorizonYears)
	}
	// A leaf's own date is checked as always.
	bad := write("bad.projection.yaml", "extends: model.yaml\nvaluation_date: 2026-03-15\n")
	if _, err := LoadSettings(bad); err == nil {
		t.Error("a leaf's mid-month valuation date loaded")
	}
}
