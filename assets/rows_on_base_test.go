package assets

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// under is a file of one value at a dotted key.
func under(key, v string) string {
	if top, leaf, nested := strings.Cut(key, "."); nested {
		return top + ": {" + leaf + ": " + v + "}\n"
	}
	return key + ": " + v + "\n"
}

// A stress that changes one rating and leaves the others to the class
// (from_base): over a class's key in every source form, a holding of another
// rating has the class's value, and has the class's new value once that
// changes.
func TestStressRowsOnBaseEverySource(t *testing.T) {
	for _, k := range NumericKeys(ClassFileShape()) {
		f, _ := fieldOf(reflect.TypeOf(ClassFileShape()), k.Key)
		if f.Type == reflect.TypeFor[[]float64]() {
			continue // a plain list by year: no rules
		}
		var indexes []string
		if tag := f.Tag.Get("indexes"); tag != "" {
			indexes = strings.Split(tag, ",")
		}
		x := classBase[k.Key]
		h := assumptions.Holding{ID: "A1", Kind: "bonds", Rating: "A", Attrs: map[string]string{"x": yamlx.FormatNumber(3 * x), "c": "a"}}
		own := yamlx.FormatNumber(4 * x)
		if k.Key == "extension.share" {
			h.Attrs["x"], own = "0.6", "0.9"
		}
		mine := own
		if k.List {
			mine = "[" + own + "]"
		}
		was, now := classForms(k.List, true, indexes, x), classForms(k.List, true, indexes, 1.5*x)
		for i, form := range was {
			t.Run(k.Key+" "+form.name, func(t *testing.T) {
				d := newPoolDir(t)
				layer := []yamlx.Layer{{Path: d.write("up.yaml", under(k.Key, "[{rating: BBB, value: "+mine+"}, {from_base: true}]"))}}
				for _, form := range []classForm{form, now[i]} {
					if form.table != "" {
						d.write("t.csv", form.table)
					}
					file := d.write("base.yaml", under(k.Key, form.value))
					base, err := LoadClassAssumptions(file, nil)
					if err != nil {
						t.Fatal(err)
					}
					want, err := classValues[k.Key](base, h)
					if err != nil {
						t.Fatal(err)
					}
					stressed, err := LoadClassAssumptions(file, layer)
					if err != nil {
						t.Fatal(err)
					}
					if got, err := classValues[k.Key](stressed, h); err != nil || !slices.Equal(got, want) {
						t.Errorf("a rating left on Base has %v (%v), the class %v", got, err, want)
					}
					b := h
					b.Rating = "BBB"
					if got, err := classValues[k.Key](stressed, b); err != nil || len(got) != 1 || yamlx.FormatNumber(got[0]) != own {
						t.Errorf("the rating changed has %v (%v), typed %s", got, err, own)
					}
				}
			})
		}
	}
}

// Rows left to a class that does not give the key, or whose table has none
// for the holding, run as they do in the class: at the key's own blank, not
// at 0.
func TestStressRowsOnBaseLeftOut(t *testing.T) {
	d := newPoolDir(t)
	a := assumptions.Holding{ID: "A1", Kind: KindMortgages, Rating: "A"}
	loan := &Bond{Mortgage: &MortgageTerms{}}
	bbb := a
	bbb.Rating = "BBB"
	d.write("t.csv", "rating,value\nBB,0.03\n")
	on := "extension:\n  trigger: [{rating: BBB, value: 0.1}, {from_base: true}]\n  share: [{rating: BBB, value: 0.5}, {from_base: true}]\n  months: [{rating: BBB, value: 24}, {from_base: true}]\n"
	layers := []yamlx.Layer{{Path: d.write("up.yaml", on+"calls: {threshold: [{rating: BBB, value: 0.05}, {from_base: true}]}\nprepayment: {cpr: [{rating: BBB, value: [0.1]}, {from_base: true}]}\ndefaults: {rate: [{rating: bbb, value: 0.04}, {from_base: true}]}\n")}}
	for name, base := range map[string]string{
		"no file":     "",
		"no key":      d.write("none.yaml", "investment_expense: 0.001\n"),
		"no row":      d.write("table.yaml", "calls: {threshold: {from_table: t.csv}}\ndefaults: {rate: {from_table: t.csv}}\n"),
		"other rules": d.write("rules.yaml", "defaults: {rate: [{rating: BBB, value: 0.01}, {value: 0}]}\n"),
	} {
		t.Run(name, func(t *testing.T) {
			c, err := LoadClassAssumptions(base, layers)
			if err == nil {
				err = c.checkRules(RatingsLetters)
			}
			if err != nil {
				t.Fatal(err)
			}
			if x, err := c.callThresholdFor(a, nil); err != nil || x != DefaultCallThreshold {
				t.Errorf("call threshold %v %v", x, err)
			}
			if x, err := c.callThresholdFor(bbb, nil); err != nil || x != 0.05 {
				t.Errorf("BBB call threshold %v %v", x, err)
			}
			if x, err := c.extensionFor(a, loan, nil); err != nil || x != nil {
				t.Errorf("extension %v %v", x, err)
			}
			if x, err := c.extensionFor(bbb, loan, nil); err != nil || x == nil {
				t.Errorf("BBB extension %v %v", x, err)
			}
			if x, _, err := c.cprFor(a, nil); err != nil || x != nil {
				t.Errorf("CPR %v %v", x, err)
			}
			if x, _, err := resolveRate(&c.rate, a, nil); err != nil || x != 0 {
				t.Errorf("default rate %v %v", x, err)
			}
			misses := &assumptions.HoldingMisses{}
			if _, _, err := resolveRate(&c.rate, a, misses); err != nil || (len(misses.Notes()) > 0) != (name == "no row") {
				t.Errorf("the run log is told %v %v", misses.Notes(), err)
			}
			if x, _, err := resolveRate(&c.rate, bbb, nil); err != nil || x != 0.04 {
				t.Errorf("BBB default rate %v %v", x, err)
			}
		})
	}
	// Rules with none for a holding still say so, as the class's do.
	c, err := LoadClassAssumptions(d.write("some.yaml", "defaults: {rate: [{rating: BB, value: 0.01}]}\n"), []yamlx.Layer{{Path: d.write("mid.yaml", "defaults: {rate: [{rating: A, from_base: true}, {value: 0.02}]}\n")}})
	if err != nil {
		t.Fatal(err)
	}
	if x, _, err := resolveRate(&c.rate, a, nil); err == nil {
		t.Errorf("a holding the class has no rule for runs at %v", x)
	}
}

// The same on a portfolio's sale priority, which merges over the portfolio's
// file, and on a strategy variant's costs of what it buys, where one the
// strategy leaves out is the portfolio's.
func TestRowsOnBasePortfolioAndStrategy(t *testing.T) {
	d := newPoolDir(t)
	h := assumptions.Holding{ID: "A1", Kind: "bonds", Rating: "A"}
	stress := []yamlx.Layer{{Path: d.write("up.yaml", "sale_priority: [{rating: BBB, value: 3}, {from_base: true}]\n")}}
	for sale, want := range map[string]saleTier{"": 1, "sale_priority: 2\n": 2, "sale_priority: [{rating: A, value: never}, {value: 1}]\n": saleNever} {
		p, err := LoadPortfolioAssumptions(d.write("port.yaml", "ratings: {scheme: letters}\ndefaults: {method: par_decrement}\n"+sale), stress)
		if err != nil {
			t.Fatal(err)
		}
		if x, err := p.forHolding(h, &ClassAssumptions{}, nil); err != nil || x.tier != want {
			t.Errorf("%q: tier %v %v, want %v", sale, x.tier, err, want)
		}
	}
	cls, err := LoadClassAssumptions(d.write("cls.yaml", "investment_expense: 0.002\ndefaults: {rate: [{rating: A, value: 0.003}, {value: 0.004}], scalar_by_projection_year: [2]}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		body          string
		expense, rate float64
	}{{"bought_assets: {defaults: {rate: 0.005}}\n", 0.002, 0.005}, {"shortfall: borrow\n", 0.002, 0.003}} {
		d.write("base.yaml", c.body)
		var f strategyDoc
		file := d.write("variant.yaml", "extends: base.yaml\nbought_assets:\n  investment_expense: [{rating: BBB, value: 0.01}, {from_base: true}]\n  defaults: {rate: [{rating: BBB, value: 0.02}, {from_base: true}]}\n")
		if _, err := yamlx.LoadWith(file, FileOptions(StrategyPathKeys, nil), &f); err != nil {
			t.Fatal(err)
		}
		cfg := &Config{RatingScheme: RatingsLetters, Templates: []Template{{Name: "a", Rating: "A"}, {Name: "b", Rating: "BBB"}}}
		if errs := cfg.applyBought(f.BoughtAssets, nil, &PortfolioAssumptions{}, cls); len(errs) > 0 {
			t.Fatal(errs)
		}
		got := fmt.Sprint(cfg.Templates[0].assumed.expense, cfg.Templates[0].assumed.defaultRate, cfg.Templates[1].assumed.expense, cfg.Templates[1].assumed.defaultRate)
		if want := fmt.Sprint(c.expense, c.rate, 0.01, 0.02); got != want {
			t.Errorf("%q: %s, want %s", c.body, got, want)
		}
	}
}

// A rule's own table, and a stress's operator over a list with one: the rows
// its conditions exclude are left out of the table's places, so each holding
// reads its own schedule.
func TestHoldingRuleOwnTable(t *testing.T) {
	d := newPoolDir(t)
	d.write("t.csv", "rating,projection_year,value\nAAA,1,0.001\nAAA,2,0.002\nBBB,1,0.003\nBBB,2,0.004\n")
	file := d.write("c.yaml", "defaults: {rate: [{rating: A, value: 0.01}, {rating: bbb, from_table: t.csv}, {value: 0.02}]}\n")
	at := func(c *ClassAssumptions, rating string) string {
		x, s, err := resolveRate(&c.rate, assumptions.Holding{ID: rating, Kind: "bonds", Rating: rating}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if s != nil {
			return fmt.Sprint(s.Values)
		}
		return fmt.Sprint(x)
	}
	c, err := LoadClassAssumptions(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(c.checkIndexes(ClassBonds), c.checkRules(RatingsLetters)); err != nil {
		t.Error(err)
	}
	for rating, want := range map[string]string{"A": "0.01", "BBB": "[0.003 0.004]", "AAA": "0.02"} {
		if got := at(c, rating); got != want {
			t.Errorf("%s: %s, want %s", rating, got, want)
		}
	}
	if c, err = LoadClassAssumptions(file, []yamlx.Layer{{Path: d.write("up.yaml", "defaults: {rate: {times: 2}}\n")}}); err != nil {
		t.Fatal(err)
	}
	for rating, want := range map[string]string{"A": "0.02", "BBB": "[0.006 0.008]", "AAA": "0.04"} {
		if got := at(c, rating); got != want {
			t.Errorf("doubled, %s: %s, want %s", rating, got, want)
		}
	}
	d.write("t.csv", "rating,projection_year,value\nBBB,1,0.003\nBBB,2,4\n")
	if _, err := LoadClassAssumptions(file, nil); err == nil {
		t.Error("a rate of 4 in the table's second year loads")
	}
}

// The spelling a link compares a rule's conditions in (HoldingRuleWord) is the
// one the loader keeps them in (checkHoldingRules), for every condition it
// checks: a stress's "bbb" and the class's "BBB" are one rating.
func TestHoldingRuleWordAsLoaded(t *testing.T) {
	for key, words := range map[string][]string{
		"rating": {"bbb", " BBB ", "cm2"}, "statement_schedule": {"ba", "D"}, "sector": {"CMBS", "other"}, "kind": {"bonds", "mortgages"},
	} {
		for _, w := range words {
			var f struct {
				V assumptions.HoldingRules[float64] `yaml:"v"`
			}
			if err := yamlx.Decode([]byte(fmt.Sprintf("v: [{%s: %q, value: 1}]\n", key, w)), &f); err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(checkHoldingRules(&f.V, RatingsLetters)...); err != nil {
				t.Errorf("%s %q: %v", key, w, err)
				continue
			}
			kept := ""
			f.V.MapCondition(key, func(s string) (string, error) { kept = s; return s, nil })
			if got := assumptions.HoldingRuleWord(key, w); got != kept {
				t.Errorf("%s %q: a link compares %q, the loader keeps %q", key, w, got, kept)
			}
		}
	}
}
