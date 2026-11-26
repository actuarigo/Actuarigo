package assumptions

import (
	"reflect"
	"strings"
	"testing"
)

// KeyedTablesOf finds the keyed tables a basis loads, through Varying
// values, pointers and values held by value, and says which key columns a
// policy left blank still finds rates for.
func TestKeyedTablesOf(t *testing.T) {
	read := func(name, csv string) *SelectUltimateTable {
		t.Helper()
		tb, err := ReadSelectUltimateCSV(name, strings.NewReader(csv))
		if err != nil {
			t.Fatal(err)
		}
		return tb
	}
	// The 2015 VBT's layout: smoker blocks and a composite for each sex.
	vbt := read("vbt.csv", "sex,smoker,attained_age,rate\nM,,30,0.001\nM,NS,30,0.001\nM,SM,30,0.002\nF,,30,0.001\nF,NS,30,0.001\nF,SM,30,0.002\n")
	// No composite for F: a female policy with no smoker status has none.
	coi := read("coi.csv", "sex,smoker,uw_class,attained_age,rate\nM,,,30,0.001\nM,NS,preferred,30,0.001\nF,NS,preferred,30,0.001\n")
	plain := read("plain.csv", "attained_age,rate\n30,0.001\n")
	type holder struct {
		Mortality Varying[*SelectUltimateTable]
		COI       *SelectUltimateTable
		Again     []*SelectUltimateTable
		Plain     *SelectUltimateTable
		ByAge     Varying[AgeRates]
		unread    *SelectUltimateTable
	}
	got := KeyedTablesOf(&holder{Mortality: Flat(vbt), COI: coi, Again: []*SelectUltimateTable{vbt, nil}, Plain: plain, ByAge: Flat(AgeRates{}), unread: coi})
	want := []KeyedTable{
		{Name: "vbt.csv", Keys: []string{"sex", "smoker"}, Composite: []string{"smoker"}},
		{Name: "coi.csv", Keys: []string{"sex", "smoker", "uw_class"}},
	}
	var shown []KeyedTable // the exported fields, as the page reads them
	for _, k := range got {
		shown = append(shown, KeyedTable{Name: k.Name, Keys: k.Keys, Composite: k.Composite})
	}
	if !reflect.DeepEqual(shown, want) {
		t.Fatalf("KeyedTablesOf = %+v, want %+v", shown, want)
	}
	if !got[0].HasComposite("smoker") || !got[0].HasComposite("uw_class") || got[1].HasComposite("smoker") || got[1].HasComposite("uw_class") {
		t.Errorf("HasComposite: %+v", got)
	}
	// Composite for class (every block has a blank-class twin), not smoker.
	cls := read("cls.csv", "sex,smoker,uw_class,attained_age,rate\nM,NS,,30,0.001\nM,NS,preferred,30,0.001\n")
	if k := KeyedTablesOf(cls); len(k) != 1 || !reflect.DeepEqual(k[0].Composite, []string{"uw_class"}) {
		t.Errorf("class composite: %+v", k)
	}
}
