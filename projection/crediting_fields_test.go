package projection

import (
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TestCreditingRateCarriesEveryField sets every field of a crediting block
// to a non-zero value and checks creditingRate carries each one, so a field
// added to assumptions.AVCrediting and not carried to CreditingRate fails.
func TestCreditingRateCarriesEveryField(t *testing.T) {
	var c assumptions.AVCrediting
	fillNonZero(t, reflect.ValueOf(&c).Elem(), "AVCrediting")
	current := 0.03
	got := creditingRate(c, &current)
	checkNonZero(t, reflect.ValueOf(got), "CreditingRate")
	if got.Current != &current {
		t.Errorf("Current is not the record's current rate")
	}
}

// fillNonZero sets every leaf of v to a non-zero value.
func fillNonZero(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			fillNonZero(t, v.Field(i), path+"."+v.Type().Field(i).Name)
		}
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillNonZero(t, v.Elem(), path)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(7)
	case reflect.Float64:
		v.SetFloat(0.25)
	case reflect.String:
		v.SetString("x")
	default:
		t.Fatalf("%s: kind %s not handled; extend fillNonZero", path, v.Kind())
	}
}

// checkNonZero reports every leaf of v left at its zero value.
func checkNonZero(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			checkNonZero(t, v.Field(i), path+"."+v.Type().Field(i).Name)
		}
	case reflect.Pointer:
		if v.IsNil() {
			t.Errorf("%s is not carried", path)
			return
		}
		checkNonZero(t, v.Elem(), path)
	default:
		if v.IsZero() {
			t.Errorf("%s is not carried", path)
		}
	}
}
