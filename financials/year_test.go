package financials

import (
	"reflect"
	"testing"
	"time"
)

// TestMonthAndAddCoverEveryAmount checks that a month (Statement.Month)
// takes every amount of Year that the statement has by month, and that
// rolling it into a year (Year.add, Annual) carries every amount: a new
// statement line missing from either fails.
func TestMonthAndAddCoverEveryAmount(t *testing.T) {
	typ := reflect.TypeOf(Year{})
	st := reflect.TypeOf(Statement{})
	// The amounts that are not a column of the statement of their own.
	derived := map[string]bool{
		"Liabilities":     true, // Statement.Liabilities
		"OpeningSurplus":  true, // the month before's Surplus
		"BondsBook":       true, // Statement.AssetLines
		"AccruedInterest": true,
		"Cash":            true,
		"Borrowings":      true,
		"MarketValue":     true,
	}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Type.Kind() != reflect.Float64 {
			continue
		}
		var m Year
		reflect.ValueOf(&m).Elem().Field(i).SetFloat(1)
		var y Year
		y.add(m)
		if f.Name != "OpeningSurplus" && reflect.ValueOf(y).Field(i).Float() != 1 {
			t.Errorf("Year.add does not carry %s", f.Name)
		}
		if derived[f.Name] {
			continue
		}
		col, ok := st.FieldByName(f.Name)
		if !ok || col.Type != reflect.TypeOf([]float64(nil)) {
			t.Errorf("Year.%s has no monthly column of the same name in Statement: list it in derived", f.Name)
			continue
		}
		s := &Statement{PeriodStart: []time.Time{time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}, Loans: true, Taxed: true}
		sv := reflect.ValueOf(s).Elem()
		for j := 0; j < st.NumField(); j++ {
			if st.Field(j).Type == reflect.TypeOf([]float64(nil)) {
				sv.Field(j).Set(reflect.ValueOf([]float64{0}))
			}
		}
		sv.FieldByName(f.Name).Index(0).SetFloat(1)
		if got := reflect.ValueOf(s.Month(0)).Field(i).Float(); got != 1 {
			t.Errorf("Statement.Month does not take %s", f.Name)
		}
	}
}
