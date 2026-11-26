package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The class note names the mortality table by its label, linked to its
// input, with each combination it has no rates for and its policies, and
// links "Policies › In-force file" to the class row (EM_2b).
func TestClassNote(t *testing.T) {
	tb, err := assumptions.ReadSelectUltimateCSV("/m/mort.csv", strings.NewReader("sex,smoker,uw_class,attained_age,rate\nM,NS,preferred,30,0.001\nF,NS,preferred,30,0.001\n"))
	if err != nil {
		t.Fatal(err)
	}
	inputs := assumptions.ClassInputsOf(&assumptions.Basis{MortalityTable: assumptions.Flat(tb),
		InputFiles: []yamlx.PathValue{{Key: "mortality.table", Path: "/m/mort.csv"}}})
	counts := map[assumptions.TableKey]int{
		{Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, UWClass: assumptions.Preferred}:      3,
		{Sex: assumptions.Male, Smoker: assumptions.Smoker, UWClass: assumptions.SuperPreferred}:    12,
		{Sex: assumptions.Female, Smoker: assumptions.Nonsmoker, UWClass: assumptions.StandardPlus}: 25,
	}
	n := classNoteOf("ul 1", inputs, counts)
	if n == nil {
		t.Fatal("no note")
	}
	want := "37 policies have classes the Mortality table has no rates for: male smoker super preferred (12), female nonsmoker standard plus (25). Map the class on Policies › In-force file, or choose another table."
	if n.Text() != want {
		t.Errorf("note:\n%s\nwant\n%s", n.Text(), want)
	}
	if n.Policies != 37 || n.Field != "uw_class" || n.Short != "37 policies have classes the mortality table has no rates for" {
		t.Errorf("note: %+v", n)
	}
	var links []string
	for _, p := range n.Parts {
		if p.Href != "" {
			links = append(links, p.Text+" "+p.Href)
		}
	}
	if len(links) != 2 || !strings.HasPrefix(links[0], "Mortality table #/product/ul%201/mortality") || links[1] != "Policies › In-force file #/product/ul%201/policies/inforce?src=uw_class" {
		t.Errorf("links: %q", links)
	}
	// The run's refusal, as Check shows it on a page: the input's label,
	// not its key.
	m := uiMessage(assumptions.ClassGapsErr(assumptions.ClassGaps(inputs, counts)))
	if strings.Contains(m.Text, "mortality.table") || !strings.Contains(m.Text, "ortality table") || !strings.Contains(m.Text, "male smoker super preferred (12)") {
		t.Errorf("the refusal on a page: %q", m.Text)
	}
	delete(counts, assumptions.TableKey{Sex: assumptions.Male, Smoker: assumptions.Smoker, UWClass: assumptions.SuperPreferred})
	delete(counts, assumptions.TableKey{Sex: assumptions.Female, Smoker: assumptions.Nonsmoker, UWClass: assumptions.StandardPlus})
	if n := classNoteOf("ul 1", inputs, counts); n != nil {
		t.Errorf("every class matched: %+v", n)
	}
}
