package gui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// UI03 balances: a field given one value, rules or a table in place of a
// column goes through the wizard's state (as the product page's writeFormat
// edits it, JSON) and back to the file unchanged in meaning.
func TestLayoutDerivedRoundTrip(t *testing.T) {
	raw := []byte(`name: derived
file: {type: delimited, header: true}
fields:
  id: {column: ID}
  face: [{plan: A, value: 1000}, {issue_age: [60, 120], value: 2500}, {value: 500}]
  loan_balance: {from_table: loans.csv, columns: {SEG: region}}
  db_option: {value: B}
attributes:
  region: {column: REGION}
`)
	st, err := fromYAML(raw, "f.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Through JSON, as the page holds and sends it.
	js, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var back layoutState
	if err := json.Unmarshal(js, &back); err != nil {
		t.Fatal(err)
	}
	out := renderLayout(&back, "", nil, time.Now())
	flat := strings.Join(strings.Fields(string(out)), " ") // the keys are padded to line up
	for _, want := range []string{
		"face: [{plan: A, value: 1000}, {issue_age: [60, 120], value: 2500}, {value: 500}]",
		"loan_balance: {from_table: loans.csv, columns: {SEG: region}}",
		"db_option: {value: B}",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	l, err := projection.ParseInforceLayout(out, "f.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]projection.FieldMapping{}
	for _, m := range l.Mappings() {
		got[m.Field] = m
	}
	if len(got["face"].Rules) != 3 || got["loan_balance"].FromTable != "loans.csv" || got["db_option"].Constant == nil || *got["db_option"].Constant != "B" {
		t.Errorf("mappings read back: %+v", got)
	}
	src := sourceOf(got["loan_balance"])
	if src.Table != "loans.csv" || src.TableColumns["SEG"] != "region" || src.Value != nil {
		t.Errorf("the summary's source: %+v", src)
	}
}
