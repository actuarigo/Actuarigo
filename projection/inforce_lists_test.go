package projection

import (
	"strings"
	"testing"
)

// Every in-force list field rejects a bad entry with the one wording
// (numList): an entry that is not a number, or a blank entry where blanks
// are not allowed, says the field must be a list of numbers; NaN or Inf
// names the entry. Blank entries read as nil where they are allowed.
// buildModelPoint checks parsed in-force data without product defaults.
func buildModelPoint(col *record) (ModelPoint, error) {
	mp, err := parseModelPoint(col, false)
	if err != nil {
		return ModelPoint{}, err
	}
	if err := mp.Validate(); err != nil {
		return ModelPoint{}, err
	}
	return mp, nil
}

func TestInforceListWording(t *testing.T) {
	read := func(name, v string) (ModelPoint, error) {
		var col record
		for i, d := range inforceFields {
			col[i] = d.dflt
		}
		for k, x := range map[string]string{"id": "P1", "sex": "M", "issue_age": "50", "issue_date": "2020-01-01", "face": "1000",
			"policy_count": "1", "premium_mode": "single", "pay_years": "1", "modal_premium": "700"} {
			col[fieldNum(t, k)] = x
		}
		col[fieldNum(t, name)] = v
		return buildModelPoint(&col)
	}
	lists := map[string]bool{ // field: blank entries allowed
		"graded_pcts": false, "strategy_values": false, "strategy_premium_allocation": false, "modal_premium_by_policy_year": false,
		"strategy_current_rates": true, "strategy_term_returns_to_date": true,
		"shadow_account_value": true, "sg_premiums_paid": true, "sg_minimum_due": true,
	}
	for name, blanks := range lists {
		cases := map[string]string{
			"0.1|x":   name + " must be a list of numbers separated by |",
			"0.1|NaN": name + " entry 2 is not a finite number",
			"Inf":     name + " entry 1 is not a finite number",
		}
		if !blanks {
			cases["0.1||0.2"] = name + " must be a list of numbers separated by |"
		}
		for v, want := range cases {
			if _, err := read(name, v); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s = %q: error %v, want %q", name, v, err, want)
			}
		}
	}
	mp, err := read("strategy_current_rates", "0.03||0.04")
	if err != nil {
		t.Fatal(err)
	}
	if r := mp.FIA.CurrentRates; len(r) != 3 || *r[0] != 0.03 || r[1] != nil || *r[2] != 0.04 {
		t.Errorf("current rates %v, want 0.03, blank, 0.04", r)
	}
}
