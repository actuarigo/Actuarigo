package assumptions

import (
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func classTable(t *testing.T, name, csv string) *SelectUltimateTable {
	t.Helper()
	tb, err := ReadSelectUltimateCSV(name, strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

// A table missing one combination the file holds twice: the gap names the
// combination, the input and its two records; the others, held once, find
// their blocks. A table not keyed by smoker ignores smoker.
func TestClassGaps(t *testing.T) {
	mort := classTable(t, "mort.csv", "sex,smoker,uw_class,attained_age,rate\nM,NS,preferred,30,0.001\nM,SM,preferred,30,0.002\nF,NS,preferred,30,0.001\n")
	coi := classTable(t, "coi.csv", "sex,uw_class,attained_age,rate\nM,preferred,30,1\nF,preferred,30,1\n") // no smoker column
	b := &Basis{MortalityTable: Flat(mort), UniversalLife: &UniversalLife{COITable: Flat(coi)},
		InputFiles: []yamlx.PathValue{{Key: "mortality.table", Path: "mort.csv"}, {Key: "universal_life.coi.table", Path: "coi.csv"}}}
	inputs := ClassInputsOf(b)
	if len(inputs) != 2 || inputs[0].Key != "mortality.table" || inputs[1].Key != "universal_life.coi.table" {
		t.Fatalf("inputs = %+v", inputs)
	}
	counts := map[TableKey]int{
		{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}:   1,
		{Sex: Male, Smoker: Smoker, UWClass: Preferred}:      1,
		{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}: 1,
		{Sex: Female, Smoker: Smoker, UWClass: Preferred}:    2, // mort.csv has no F SM block; coi.csv ignores smoker
	}
	gaps := ClassGaps(inputs, counts)
	want := []ClassGap{{Key: "mortality.table", Tables: []string{"mort.csv"}, Columns: []string{"sex", "smoker", "uw_class"}, Records: 2,
		Combos: []ClassCount{{Key: TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, Records: 2}}}}
	if !reflect.DeepEqual(gaps, want) {
		t.Fatalf("ClassGaps = %+v, want %+v", gaps, want)
	}
	err := ClassGapsErr(gaps)
	if err == nil || !strings.Contains(err.Error(), "mortality.table mort.csv has no rates for 2 records: female smoker preferred (2)") {
		t.Errorf("ClassGapsErr = %v", err)
	}
	// coi.csv has no standard block: told by sex and class alone, both
	// smoker statuses counted together.
	counts[TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}] = 3
	counts[TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}] = 4
	gaps = ClassGaps(inputs, counts)
	if len(gaps) != 2 || gaps[1].Key != "universal_life.coi.table" || !reflect.DeepEqual(gaps[1].Combos, []ClassCount{{Key: TableKey{Sex: Male, UWClass: Standard}, Records: 7}}) {
		t.Fatalf("ClassGaps = %+v", gaps)
	}
	if w := ClassWords(gaps[1].Combos[0].Key, gaps[1].Columns); w != "male standard" {
		t.Errorf("ClassWords = %q", w)
	}
	if gaps := ClassGaps(inputs, map[TableKey]int{{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}: 5}); gaps != nil {
		t.Errorf("every combination matched: %+v", gaps)
	}
}

// A blank smoker or class reads the composite block: a table without one
// is a gap for the records left blank (what noComposite flagged).
func TestClassGapsComposite(t *testing.T) {
	vbt := classTable(t, "vbt.csv", "sex,smoker,attained_age,rate\nM,,30,0.001\nM,NS,30,0.001\nF,NS,30,0.001\n")
	inputs := ClassInputsOf(&Basis{MortalityTable: Flat(vbt)})
	if len(inputs) != 1 || inputs[0].Key != "" {
		t.Fatalf("inputs = %+v", inputs)
	}
	gaps := ClassGaps(inputs, map[TableKey]int{{Sex: Male}: 4, {Sex: Female}: 6, {Sex: Female, Smoker: Nonsmoker}: 1})
	if len(gaps) != 1 || gaps[0].Records != 6 || ClassWords(gaps[0].Combos[0].Key, gaps[0].Columns) != "female, no smoker status" {
		t.Fatalf("ClassGaps = %+v", gaps)
	}
	if err := ClassGapsErr(gaps); !strings.HasPrefix(err.Error(), "vbt.csv has no rates for 6 records") {
		t.Errorf("ClassGapsErr = %v", err)
	}
}

// An input varying by policy: a combination one of its tables serves is
// not a gap; one between a keyed table and a flat rate is left out (some
// policies read no block).
func TestClassInputsVarying(t *testing.T) {
	a := classTable(t, "a.csv", "sex,uw_class,attained_age,rate\nM,preferred,30,0.001\n")
	bt := classTable(t, "b.csv", "sex,uw_class,attained_age,rate\nM,standard,30,0.001\n")
	flat := classTable(t, "flat.csv", "attained_age,rate\n30,0.001\n")
	files := []yamlx.PathValue{{Key: "mortality.table", Path: "a.csv"}, {Key: "mortality.table", Path: "b.csv"}}
	both := Varying[*SelectUltimateTable]{rules: []rule[*SelectUltimateTable]{{value: a}, {value: bt}}}
	inputs := ClassInputsOf(&Basis{MortalityTable: both, InputFiles: files})
	if len(inputs) != 1 || len(inputs[0].Tables) != 2 {
		t.Fatalf("inputs = %+v", inputs)
	}
	gaps := ClassGaps(inputs, map[TableKey]int{{Sex: Male, UWClass: Preferred}: 1, {Sex: Male, UWClass: Standard}: 1, {Sex: Male, UWClass: SuperPreferred}: 2})
	if len(gaps) != 1 || gaps[0].Records != 2 {
		t.Fatalf("ClassGaps = %+v", gaps)
	}
	withFlat := Varying[*SelectUltimateTable]{rules: []rule[*SelectUltimateTable]{{value: a}, {value: flat}}}
	if inputs := ClassInputsOf(&Basis{MortalityTable: withFlat, InputFiles: files}); len(inputs) != 0 {
		t.Fatalf("a keyed table or a flat rate: %+v", inputs)
	}
}

// A table with a block for every combination a policy can hold (sex alone,
// both sexes) covers every file: the check need not read it. One missing
// a class does not.
func TestClassesCovered(t *testing.T) {
	bySex := classTable(t, "sex.csv", "sex,attained_age,rate\nM,30,0.001\nF,30,0.002\n")
	if !ClassesCovered(ClassInputsOf(&Basis{MortalityTable: Flat(bySex)})) || !ClassesCovered(nil) {
		t.Error("a table by sex covers every file")
	}
	mort := classTable(t, "mort.csv", "sex,uw_class,attained_age,rate\nM,,30,0.001\nM,preferred,30,0.001\nF,,30,0.001\n")
	if ClassesCovered(ClassInputsOf(&Basis{MortalityTable: Flat(mort)})) {
		t.Error("a table without every class covers every file")
	}
}
