package assets

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestTG1aHoldingTenorSortedAndInterpolated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenor.csv")
	body := "rating,tenor,value\nA,30y,0.03\nA,6m,0.006\nA,3m,0.003\nA,1y,0.012\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := LoadSpreadTable(path, "table")
	if err != nil {
		t.Fatal(err)
	}
	for term, want := range map[float64]float64{0: 0.003, 3.0 / 12: 0.003, 4.5 / 12: 0.0045, 9.0 / 12: 0.009, 1: 0.012, 100: 0.03} {
		if got, ok := table.At("A", term); !ok || math.Abs(got-want) > 1e-12 {
			t.Errorf("term %v: %v, %v; want %v", term, got, ok, want)
		}
	}
	d := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	k := holdingClock{val: d, maturity: addMonths(d, 9)}
	if got := k.at(assumptions.IndexTenor, d); got != 9 {
		t.Errorf("tenor = %v months, want 9", got)
	}
}

func TestTG1aHoldingTwoIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rates.csv")
	body := "rating,tenor,projection_year,value\nA,1y,2,0.04\nA,6m,2,0.03\nA,1y,1,0.02\nA,6m,1,0.01\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := assumptions.LoadHoldingTable(path, "defaults.rate", "", assumptions.HoldingIndexes)
	if err != nil {
		t.Fatal(err)
	}
	d := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	k := holdingClock{val: d, maturity: addMonths(d, 21)}
	sc := table.Schedule(assumptions.Holding{Rating: "A"})
	for month, want := range map[int]float64{1: 0.02, 12: 0.01, 13: 0.03, 24: 0.03} {
		if got := k.scheduleValue(sc, addMonths(d, month)); got != want {
			t.Errorf("month %d = %v, want %v", month, got, want)
		}
	}
	once, err := assumptions.LoadHoldingTable(path, "calls.threshold", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := once.ForHolding(assumptions.Holding{Rating: "A"}); err != nil || got != 0.01 {
		t.Errorf("first cell = %v, %v; want 0.01", got, err)
	}
}

func TestTG1aHoldingTwoIndexValidationNamesTheCell(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rates.csv")
	body := "projection_year,time_held,value\n1,0,0.01\n1,1,0.02\n2,0,0.03\n2,1,0.9\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := assumptions.LoadHoldingTable(path, "investment_expense", "", assumptions.HoldingIndexes)
	if err != nil {
		t.Fatal(err)
	}
	errs := table.Validate(func(value float64) error {
		if value > 0.1 {
			return errors.New("rate outside bounds")
		}
		return nil
	})
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "projection_year 2, time_held 1: rate outside bounds") {
		t.Fatalf("validation = %v, want the invalid value's coordinates", errs)
	}
}
