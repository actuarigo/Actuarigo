package gui

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// IV1c: an attribute's values: list survives the wizard's round trip: saved
// unchanged the file is the same bytes, an edit elsewhere in the attribute
// leaves the list, and a layout written from the state carries it.
func TestLayoutWizardKeepsAttributeValues(t *testing.T) {
	raw := []byte(`name: "Life model points"

file:
  type: delimited
  delimiter: ","
  header: true

attributes:
  rop_flag:        {column: rop, values: [Y, N]}
  graded_schedule: {column: graded_pcts, values: ["0.30|0.70", "0.50"]}

fields:
  id:            {column: id}
  plan_code:     {column: plan_code}
  sex:           {column: sex}
  issue_age:     {column: issue_age}
  issue_date:    {column: issue_date}
  face:          {column: face}
  policy_count:  {column: policy_count}
  premium_mode:  {column: premium_mode}
  pay_years:     {column: pay_years}
`)
	const p = "life_layout.yaml"
	st, err := fromYAML(raw, p)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(st.Attributes["graded_schedule"].AllowedValues, ","); got != "0.30|0.70,0.50" {
		t.Errorf("read allowed values %q", got)
	}
	out, err := patchLayout(raw, p, jsonState(t, st))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(raw) {
		t.Errorf("saved unchanged differs:\n%q", lineDiff(raw, out))
	}

	st.Attributes["rop_flag"].Column = ptr("ROP")
	out, err = patchLayout(raw, p, jsonState(t, st))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `rop_flag:        {column: ROP, values: ["Y", "N"]}`) {
		t.Errorf("an edit to the column dropped the list:\n%s", out)
	}
	if _, err := projection.ParseInforceLayout(out, p); err != nil {
		t.Error(err)
	}

	back := string(renderLayout(st, "", nil, time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)))
	if !strings.Contains(back, `graded_schedule: {column: graded_pcts, values: [0.30|0.70, "0.50"]}`) || !strings.Contains(back, `values: ["Y", "N"]`) {
		t.Errorf("a layout written from the state lost the lists:\n%s", back)
	}
	if _, err := projection.ParseInforceLayout([]byte(back), p); err != nil {
		t.Errorf("the layout written from the state does not load: %v", err)
	}
}
