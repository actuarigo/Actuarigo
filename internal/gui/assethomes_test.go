package gui

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// assetHomeRecords are the catalogues whose fields need a home: the
// holdings records and their companions (not the purchase universe, a
// strategy's).
var assetHomeRecords = []string{assets.RecordBondHoldings, assets.RecordMortgageHoldings, assets.RecordStructuredHoldings, assets.RecordExternalHoldings,
	assets.RecordPrincipalSchedule, assets.RecordBondCallSchedule, assets.RecordMortgagePenalties, assets.RecordExternalCashflows}

// TestAssetHomes checks every field of every asset catalogue and every
// class file key has exactly one home in assetHomes, or is on
// assetHomeless with its reason, and that every home names a field or key
// that exists and a section of the class page.
func TestAssetHomes(t *testing.T) {
	sections := map[string]bool{}
	for _, s := range assetSectionInfo {
		sections[s.ID] = true
	}
	homes := map[string]int{}
	typesOf := map[string][][]string{}
	for _, h := range assetHomes {
		if !sections[h.Section] {
			t.Errorf("%s: section %q is not one of the class page's", h.Key, h.Section)
		}
		if h.Group == "" {
			t.Errorf("%s: no group", h.Key)
		}
		for _, typ := range h.Types {
			if !slices.Contains(assets.ClassTypes, typ) {
				t.Errorf("%s: type %q is not a class type", h.Key, typ)
			}
		}
		if len(h.Records) == 0 {
			homes["class."+h.Key]++
			typesOf["class."+h.Key] = append(typesOf["class."+h.Key], h.Types)
			continue
		}
		for _, r := range h.Records {
			if _, ok := assetFieldOf(r, h.Key); !ok {
				t.Errorf("%s: %s has no field %s", h.Key, r, h.Key)
			}
			homes[r+"."+h.Key]++
			typesOf[r+"."+h.Key] = append(typesOf[r+"."+h.Key], h.Types)
		}
	}
	// A key may have a home per class type where their types are disjoint
	// (a CMBS's Rate type with WAC, a CLO's and ABS's without): one home.
	for k, list := range typesOf {
		if len(list) < 2 {
			continue
		}
		seen := map[string]bool{}
		ok := true
		for _, ts := range list {
			if len(ts) == 0 {
				ok = false
			}
			for _, t := range ts {
				if seen[t] {
					ok = false
				}
				seen[t] = true
			}
		}
		if ok {
			homes[k] = 1
		}
	}
	for _, r := range assetHomeRecords {
		c := assetCatalogue(r)
		if c == nil {
			t.Fatalf("no catalogue %s", r)
		}
		for _, f := range c.Fields {
			k := r + "." + f.Name
			_, homeless := assetHomeless[k]
			switch n := homes[k]; {
			case homeless && n > 0:
				t.Errorf("%s is homeless and has a home", k)
			case !homeless && n == 0:
				t.Errorf("%s has no home: place it in assetHomes, or list it in assetHomeless with the reason", k)
			case n > 1:
				t.Errorf("%s has %d homes", k, n)
			}
		}
	}
	sch, err := schemaFor(docAssetClass)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, f := range sch.Fields {
		keys[f.Key] = true
		if n := homes["class."+f.Key]; n != 1 {
			t.Errorf("class file key %s has %d homes", f.Key, n)
		}
	}
	for _, h := range assetHomes {
		if len(h.Records) == 0 && !keys[h.Key] {
			t.Errorf("home %s is no class file key", h.Key)
		}
	}
	for k := range assetHomeless {
		if homes[k] > 0 {
			t.Errorf("homeless %s has a home", k)
		}
	}
}

// TestAssetSectionOrder checks each class type's sections are in D6's
// order, Holdings first, each with at least one row but Holdings, and the
// overview's two indexes: a CML class's eight sections, and a bond class's
// Calls without Prepayments.
func TestAssetSectionOrder(t *testing.T) {
	rank := map[string]int{}
	for i, s := range assetSectionInfo {
		rank[s.ID] = i
	}
	for _, ct := range classTypes {
		l := classLayout(ct.ID)
		last := -1
		for i, sec := range l.Sections {
			r, ok := rank[sec.ID]
			switch {
			case !ok:
				t.Errorf("%s: section %q is not one of the fixed list", ct.ID, sec.ID)
			case r <= last:
				t.Errorf("%s: section %q is out of D6's order", ct.ID, sec.ID)
			case i == 0 && sec.ID != asecHoldings:
				t.Errorf("%s: first section %q, not Holdings", ct.ID, sec.ID)
			}
			last = r
			n := 0
			for _, b := range sec.Blocks {
				n += len(b.Items)
			}
			if n == 0 && sec.ID != asecHoldings {
				t.Errorf("%s: section %s has no row but is listed", ct.ID, sec.ID)
			}
		}
	}
	titles := func(typ string) []string {
		var out []string
		for _, s := range classLayout(typ).Sections {
			out = append(out, s.Title)
		}
		return out
	}
	if got, want := titles(assets.ClassCML), []string{"Holdings", "Current balances", "Classification", "Principal", "Coupon", "Prepayments", "Credit", "Investment expenses"}; !slices.Equal(got, want) {
		t.Errorf("CML index %v, want %v", got, want)
	}
	// D12: Credit lists the class's default rate, then a record's own; a
	// CML class has no own default rate row.
	credit := func(typ string) []string {
		var out []string
		for _, sec := range classLayout(typ).Sections {
			if sec.ID == asecCredit {
				for _, b := range sec.Blocks {
					for _, it := range b.Items {
						out = append(out, it.Key)
					}
				}
			}
		}
		return out
	}
	if got := credit(assets.ClassCML); slices.Contains(got, "default_rate") || !slices.Contains(got, "default_survival") {
		t.Errorf("CML Credit %v: no own default rate (D12), default survival read only", got)
	}
	for _, typ := range []string{assets.ClassBonds, assets.ClassCLO, assets.ClassExternal} {
		got := credit(typ)
		if i, j := slices.Index(got, "defaults.rate"), slices.Index(got, "default_rate"); i < 0 || j < 0 || i > j {
			t.Errorf("%s Credit %v: the class's default rate, then the own default rate", typ, got)
		}
	}
	for _, typ := range []string{assets.ClassBonds, assets.ClassScheduleBA} {
		got := titles(typ)
		if !slices.Contains(got, "Calls") || slices.Contains(got, "Prepayments") {
			t.Errorf("%s index %v: want Calls and no Prepayments", typ, got)
		}
	}
}
