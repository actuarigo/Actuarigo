package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// dropIn deletes key from the map value v holds (a map, or a one-rule list's value).
func dropIn(t *testing.T, v any, edit func(m map[string]any)) any {
	switch x := v.(type) {
	case map[string]any:
		edit(x)
		return x
	case []any:
		if len(x) == 1 {
			if r, ok := x[0].(map[string]any); ok {
				if m, ok := r["value"].(map[string]any); ok {
					edit(m)
					return x
				}
			}
		}
	}
	t.Fatalf("unexpected shape %T %v", v, v)
	return nil
}

func overrideEdit(t *testing.T, td, base, key string, edit func(m map[string]any)) (*assumptions.Basis, string, error) {
	child := filepath.Join(td, "audit_child.yaml")
	os.WriteFile(child, []byte("format_version: 2\nextends: "+base+"\nbasis_name: audit_child\n"), 0o644)
	raw, _ := os.ReadFile(child)
	ov, err := readOverrides(child, raw, "")
	if err != nil {
		t.Fatal(err)
	}
	vals := jsonRoundMap(ov.values)
	t.Logf("opened %s: %v", key, vals[key])
	vals[key] = dropIn(t, vals[key], edit)
	set := map[string]bool{key: true}
	for _, k := range ov.overrides {
		set[k] = true
	}
	out, err := emitOverrides(vals, set, nil, filepath.Join(td, base), td)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(child, out, 0o644)
	rates, e := scenarios.LoadInterestRates("../../testdata/interest_scenarios_3.yaml")
	if e != nil {
		t.Fatal(e)
	}
	levels, e := scenarios.LoadIndexLevels("../../testdata/index_scenarios.yaml")
	if e != nil {
		t.Fatal(e)
	}
	b, lerr := assumptions.LoadBasisWith(child, assumptions.LoadOptions{InterestRates: &rates, IndexLevels: &levels})
	return b, string(out), lerr
}

func TestAuditFIAAllocationEntryRemoved(t *testing.T) {
	td := copyTree(t)
	key := "fixed_indexed_annuity.default_premium_allocation"
	b, out, err := overrideEdit(t, td, "starter_fia.yaml", key, func(m map[string]any) {
		for k := range m {
			delete(m, k)
		}
		m["FIXED"] = 1.0
	})
	t.Logf("saved:\n%s", out)
	if err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
	allocation := b.FixedIndexedAnnuity.DefaultPremiumAllocation
	if len(allocation) != 1 || allocation[0].Name != "FIXED" || allocation[0].Share != 1 {
		t.Errorf("loader allocation = %+v, want 100%% FIXED", allocation)
	}
}

func TestAuditGLWBKeyRemoved(t *testing.T) {
	td := copyTree(t)
	key := "fixed_indexed_annuity.contract.glwb"
	b, out, err := overrideEdit(t, td, "fia_glwb.yaml", key, func(m map[string]any) {
		if _, ok := m["lapse_factor_by_moneyness"]; !ok {
			t.Fatalf("no lapse_factor_by_moneyness in %v", m)
		}
		delete(m, "lapse_factor_by_moneyness")
	})
	t.Logf("saved:\n%s", out)
	if err != nil {
		t.Fatal(err)
	}
	g := fmt.Sprintf("lapse factor %+v", b.FixedIndexedAnnuity.GLWB.LapseFactor)
	t.Logf("loader GLWB: %s", g)
	if len(b.FixedIndexedAnnuity.GLWB.LapseFactor) > 0 {
		t.Errorf("removed GLWB lapse factor still in force: %s", g)
	}
}
