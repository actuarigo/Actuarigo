//go:build bd1

package projection

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// bd1Edit follows the loader's dotted paths, editing every member of a
// list for a [] path. It never creates an absent optional parent block.
func bd1Edit(root map[string]any, key string, value any) bool {
	part, rest, more := strings.Cut(key, ".")
	if open := strings.IndexByte(part, '['); open >= 0 && strings.HasSuffix(part, "]") && !strings.HasSuffix(part, "[]") {
		index, err := strconv.Atoi(part[open+1 : len(part)-1])
		items, ok := root[part[:open]].([]any)
		if err != nil || !ok || index < 0 || index >= len(items) {
			return false
		}
		m, ok := items[index].(map[string]any)
		return ok && bd1Edit(m, rest, value)
	}
	name, list := strings.CutSuffix(part, "[]")
	if !more {
		root[name] = value
		return true
	}
	if list {
		items, ok := root[name].([]any)
		if !ok || len(items) == 0 {
			return false
		}
		changed := false
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				changed = bd1Edit(m, rest, value) || changed
			}
		}
		return changed
	}
	m, ok := root[name].(map[string]any)
	return ok && bd1Edit(m, rest, value)
}

func bd1Basis(t *testing.T, l reuseLine, key string, value any) *assumptions.Basis {
	t.Helper()
	path, err := filepath.Abs("../testdata/" + l.basis)
	if err != nil {
		t.Fatal(err)
	}
	node, _, _, err := yamlx.LoadMergedWith(path, assumptions.Options(nil))
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "basis.yaml")
	yamlx.RewritePaths(node, assumptions.PathKeys, filepath.Dir(path), filepath.Dir(target))
	var doc map[string]any
	if err := node.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if !bd1Edit(doc, key, value) {
		t.Fatalf("%s: fixture has no parent for %s", l.basis, key)
	}
	raw, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(target)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func bd1SameCells(t *testing.T, l reuseLine, key string, blank, explicit any) {
	t.Helper()
	e, mps := reuseEngine(t, l)
	a, b := bd1Basis(t, l, key, blank), bd1Basis(t, l, key, explicit)
	for _, mp := range mps[:min(2, len(mps))] {
		cfg := e.cfg
		cfg.HorizonMonths = min(cfg.HorizonMonths, 25)
		left, err := Project(mp, a, cfg)
		if err != nil {
			t.Fatalf("blank %s: %v", mp.ID, err)
		}
		right, err := Project(mp, b, cfg)
		if err != nil {
			t.Fatalf("explicit %s: %v", mp.ID, err)
		}
		if d := bitDiff(reflect.ValueOf(left.Flows), reflect.ValueOf(right.Flows), "CashFlows"); d != "" {
			t.Fatal(d)
		}
		if d := bd1NumericDiff(reflect.ValueOf(left.Summary), reflect.ValueOf(right.Summary), "Summary"); d != "" {
			t.Fatal(d)
		}
	}
}

// A summary includes internal assumption provenance as well as results.
// Compare numeric result cells, leaving source names out of the equality.
func bd1NumericDiff(a, b reflect.Value, path string) string {
	if a.Type() != b.Type() {
		return path + ": type differs"
	}
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() != b.IsNil() {
			return path + ": presence differs"
		}
		if !a.IsNil() {
			return bd1NumericDiff(a.Elem(), b.Elem(), path)
		}
	case reflect.Struct:
		for i := range a.NumField() {
			if a.Type().Field(i).IsExported() {
				if d := bd1NumericDiff(a.Field(i), b.Field(i), path+"."+a.Type().Field(i).Name); d != "" {
					return d
				}
			}
		}
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			return path + ": length differs"
		}
		for i := range a.Len() {
			if d := bd1NumericDiff(a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i)); d != "" {
				return d
			}
		}
	case reflect.Float64:
		if math.Float64bits(a.Float()) != math.Float64bits(b.Float()) {
			return fmt.Sprintf("%s: %v, want %v", path, a.Float(), b.Float())
		}
	case reflect.Int, reflect.Int32, reflect.Int64:
		if a.Int() != b.Int() {
			return path + ": integer differs"
		}
	}
	return ""
}

// Every member of the defect class uses the shared declarations and load
// helper. These fast regressions compare every cash-flow and summary cell,
// using existing product fixtures and preserving explicit zeroes.
func TestBD1MultiplicativeFixtureCells(t *testing.T) {
	for _, l := range reuseLines {
		if l.basis != "liability_assumptions_wl.yaml" && l.basis != "liability_assumptions_ul.yaml" &&
			l.basis != "liability_assumptions_iul.yaml" && l.basis != "liability_assumptions_endowment.yaml" &&
			l.basis != "liability_assumptions_iswl.yaml" && l.basis != "liability_assumptions_fia.yaml" &&
			l.basis != "wl_modprem.yaml" && l.basis != "liability_assumptions_wl_par.yaml" {
			continue
		}
		keys := []string{"mortality.scalar", "lapse.scalar", "paid_up_lapse.scalar"}
		// Absent blocks are supplied by the normal fixture chain only.
		if l.product == ProductUL {
			keys = append(keys, "universal_life.coi.scalar", "universal_life.coi.rating", "universal_life.premium_persistency_by_policy_year")
		}
		if l.product == ProductIUL {
			keys = append(keys, "indexed_universal_life.coi.scalar", "indexed_universal_life.coi.rating", "indexed_universal_life.premium_persistency_by_policy_year")
		}
		if l.product == ProductFIA {
			keys = append(keys, "fixed_indexed_annuity.strategies[0].participation", "fixed_indexed_annuity.strategies[1].participation_by_policy_year", "fixed_indexed_annuity.strategies[0].credit_multiplier_by_policy_year")
		}
		if l.product == ProductIUL {
			keys = append(keys, "indexed_universal_life.strategies[0].participation", "indexed_universal_life.strategies[1].participation_by_policy_year", "indexed_universal_life.strategies[0].credit_multiplier_by_policy_year", "indexed_universal_life.secondary_guarantees[0].coi.scalar")
		}
		if l.basis == "wl_modprem.yaml" {
			keys = append(keys, "premium.scale_by_policy_year")
		}
		if l.basis == "liability_assumptions_wl_par.yaml" {
			keys = append(keys, "dividends.dividend_scale_scalar")
		}
		if l.product == ProductISWL {
			keys = append(keys, "interest_sensitive_whole_life.death_benefit_fund_factor", "interest_sensitive_whole_life.surrender_value_factor_while_paying")
		}
		if l.product == ProductEndowment {
			keys = append(keys, "endowment.maturity_pct_of_face")
		}
		for _, key := range keys {
			t.Run(l.product+"/"+key, func(t *testing.T) {
				var doc map[string]any
				if _, err := yamlx.LoadWith("../testdata/"+l.basis, assumptions.Options(nil), &doc); err != nil {
					t.Fatal(err)
				}
				if !bd1Edit(doc, key, nil) {
					t.Fatalf("fixture %s has no parent for inventoried input %s", l.basis, key)
				}
				vector := strings.HasSuffix(key, "by_policy_year")
				explicit := any(1.0)
				if vector {
					explicit = []any{1.0}
				}
				for _, c := range []struct {
					name  string
					value any
				}{
					{"null", nil},
					{"blank rule", []any{map[string]any{"value": nil}}},
					{"missing rule value", []any{map[string]any{}}},
				} {
					t.Run(c.name, func(t *testing.T) { bd1SameCells(t, l, key, c.value, explicit) })
				}
				if vector {
					t.Run("empty schedule", func(t *testing.T) { bd1SameCells(t, l, key, []any{}, explicit) })
				}
			})
		}
	}
}

// The formerly zeroing blank mortality rule has an independent one-month
// answer: a flat annual death probability q gives one minus the twelfth
// root of one minus q deaths. This would be zero with the old blank rule.
func TestBD1BlankMortalityClosedForm(t *testing.T) {
	l := reuseLine{ProductWholeLife, "liability_assumptions_wl.yaml", "actuarigo_standard.yaml", "modelpoints_wl.csv", ""}
	b := bd1Basis(t, l, "mortality.scalar", []any{map[string]any{"value": nil}})
	b.MortalityTable = assumptions.Flat(flatTable(t, 0.12))
	b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{Type: assumptions.Generational, BaseYear: 2000})
	b.MortalityAdditive = assumptions.Flat(0.0)
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	mp := ModelPoint{ID: "BD1", IssueAge: 40, Face: 1000, PolicyCount: 1}
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 1, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	want := 1 - math.Pow(0.88, 1.0/12)
	if math.Abs(r.Flows.Deaths[0]-want) > 1e-14 || math.Abs(r.Flows.DeathBenefits[0]-1000*want) > 1e-10 {
		t.Fatal(fmt.Sprintf("deaths %.16g, benefit %.16g; want %.16g, %.16g", r.Flows.Deaths[0], r.Flows.DeathBenefits[0], want, 1000*want))
	}
}

// With a ten percent index return, unit participation and no spread, a
// participation strategy below its fifteen percent cap credits ten
// percent. A blank participation rule previously credited zero.
func TestBD1BlankParticipationClosedForm(t *testing.T) {
	l := reuseLine{ProductFIA, "liability_assumptions_fia.yaml", "actuarigo_fia.yaml", "modelpoints_fia.csv", ""}
	for _, key := range []string{"fixed_indexed_annuity.strategies[0].participation", "fixed_indexed_annuity.strategies[1].participation_by_policy_year"} {
		t.Run(key, func(t *testing.T) {
			b := bd1Basis(t, l, key, []any{map[string]any{"value": nil}})
			p, err := b.FixedIndexedAnnuity.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 50})
			if err != nil {
				t.Fatal(err)
			}
			i := 0
			if strings.Contains(key, "[1]") {
				i = 1
			}
			s := p.Strategies[i]
			credit := ParticipationCredit{IndexFormula: IndexFormula{Terms: IndexTerms{Months: 12}, Index: returns{0.10}, Participation: s.Participation, Cap: []float64{0.15}}}
			rates, err := credit.Rates(CreditingContext{Months: 12})
			if err != nil || len(rates) != 12 || math.Abs(rates[11]-0.10) > 1e-15 {
				t.Fatalf("credit %v %v, want ten percent at month twelve", rates, err)
			}
		})
	}
}
