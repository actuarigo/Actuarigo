package assumptions

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The paid-up addition rate tables, shared by a participating whole life's
// dividends and an interest-sensitive whole life: the purchase rate a
// paid-up addition is bought at, and the cash value rate it is surrendered
// at (the purchase table when the block gives none, or a blank one), each
// by attained age, a CSV file read once however many rules use it.

// puaTableFile is pua_purchase_rate or pua_cash_value_rate.
type puaTableFile struct {
	Table *Varying[tableRef] `yaml:"table" indexes:"attained_age" index_scope:"policy" outside:"attained_age:stop"`
}

// puaRateSpec is how a PUA purchase or cash value rate table is read
// (its what and bounds set by each, LoadAgeRatesCSV).
var puaRateSpec = stdSpecOf(reflect.TypeFor[puaTableFile](), "table", stdSpec{what: "PUA rate table", units: yamlx.TableUnitRate, lo: 0, hi: 1, flat: flatByAge})

// puaPaths are the tables' paths: the purchase table's and the cash value
// table's; the zero Varying for a table not given (the purchase table's
// blank is blankPUAPurchase).
func puaPaths(b *block, purchase, cashValue *puaTableFile) (Varying[string], Varying[string]) {
	var p, cv Varying[string]
	if purchase != nil && purchase.Table != nil {
		p = tablePaths(purchase.Table).Named(b.at("pua_purchase_rate.table"))
	}
	if cashValue != nil && cashValue.Table != nil {
		cv = tablePaths(cashValue.Table).Named(b.at("pua_cash_value_rate.table"))
	}
	return p, cv
}

// blankPUAPurchase is the purchase rate table left blank: 1 per 1 of
// paid-up addition at every attained age (an addition bought at its face),
// so that a blank table never divides by 0.
func blankPUAPurchase() *AgeRates {
	rates := make([]float64, 121)
	for i := range rates {
		rates[i] = 1
	}
	return &AgeRates{Name: "PUA purchase rate table (blank: 1 per 1 of face)", StartAge: 0, Rates: rates}
}

// loadPUARates reads the tables at the paths (relative to base) of the
// block at key: a blank cash value path is no table (the purchase table's
// rates); a blank purchase path, or none, is blankPUAPurchase.
func loadPUARates(key, base string, purchasePaths, cvPaths Varying[string]) (purchase, cashValue Varying[*AgeRates], err error) {
	load := func(what string, positive bool) func(string) (*AgeRates, error) {
		spec := *puaRateSpec
		spec.what, spec.positive = what, positive
		var blank *AgeRates // a policy no row of a cash value table matches: the purchase table's rates
		if positive {
			blank = blankPUAPurchase() // of a purchase table: 1 per 1 of face
		}
		return blankNone(cached(base, func(p string) (*AgeRates, error) { return loadAgeRates(p, &spec, blank) }))
	}
	purchase = Flat(blankPUAPurchase()).Named(key + ".pua_purchase_rate.table")
	if purchasePaths.IsSet() {
		blankOne := func(p string) (*AgeRates, error) {
			if strings.TrimSpace(p) == "" {
				return blankPUAPurchase(), nil
			}
			return load("PUA purchase rate table", true)(p)
		}
		if purchase, err = mapVarying(purchasePaths, blankOne); err != nil {
			return purchase, cashValue, fmt.Errorf("%s.pua_purchase_rate.table: %w", key, err)
		}
	}
	if cvPaths.IsSet() {
		if cashValue, err = mapVarying(cvPaths, load("PUA cash value rate table", false)); err != nil {
			return purchase, cashValue, fmt.Errorf("%s.pua_cash_value_rate.table: %w", key, err)
		}
	}
	return purchase, cashValue, nil
}

// checkPUAPurchase is an error when a rule of the block at key gives no
// purchase table (a blank path); why ends the message: what the table is
// for.
func checkPUAPurchase(key string, purchase Varying[*AgeRates], why string) error {
	for _, t := range purchase.Values() {
		if t == nil {
			return fmt.Errorf("%s.pua_purchase_rate.table: give the table, which %s", key, why)
		}
	}
	return nil
}

// puaCashValue is a policy's PUA cash value rate table: its own, else the
// purchase table.
func puaCashValue(purchase, cashValue *AgeRates) *AgeRates {
	if cashValue == nil {
		return purchase
	}
	return cashValue
}
