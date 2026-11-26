package projection

import (
	"strings"
	"testing"
)

// Every value a catalogue field's Choices lists is read by the reader, and
// a value outside them is not: the GUI's code tables offer what the reader
// takes.
func TestCatalogueChoices(t *testing.T) {
	base := func() record {
		var col record
		for i, d := range inforceFields {
			col[i] = d.dflt
		}
		for name, v := range map[string]string{"id": "P1", "sex": "M", "issue_age": "50", "issue_date": "2020-01-01", "face": "1000",
			"policy_count": "1", "premium_mode": "single", "pay_years": "1", "modal_premium": "700"} {
			col[fieldNum(t, name)] = v
		}
		return col
	}
	// companions are the other fields a value needs to be read at all.
	companions := map[string]map[string]string{
		"joint_sex":      {"joint_issue_age": "60"},
		"rider_life_sex": {"rider_life_issue_age": "40"},
		"reduce_on":      {"joint_issue_age": "60", "joint_sex": "F"},
	}
	// mentions reports whether a read's error is about the field.
	mentions := func(err error, name string) bool {
		return err != nil && (strings.Contains(err.Error(), " "+name+":") || strings.Contains(err.Error(), "\""+name+"\""))
	}
	n := 0
	for _, c := range Catalogue() {
		if c.Choices == nil {
			if c.Kind == "switch" {
				t.Errorf("%s: a switch with no choices", c.Name)
			}
			continue
		}
		if c.Kind != "text" && c.Kind != "switch" {
			t.Errorf("%s: choices on a %s field", c.Name, c.Kind)
		}
		n++
		for _, v := range append(append([]string(nil), c.Choices...), "not_a_choice") {
			col := base()
			for k, x := range companions[c.Name] {
				col[fieldNum(t, k)] = x
			}
			if c.Name == "annuitant_status" && v != "alive" {
				col[fJointAge], col[fJointSex] = "60", "F"
			}
			col[fieldNum(t, c.Name)] = v
			_, err := buildModelPoint(&col)
			if bad := mentions(err, c.Name); bad != (v == "not_a_choice") {
				t.Errorf("%s = %q: read error %v", c.Name, v, err)
			}
		}
	}
	if n < 15 {
		t.Errorf("only %d fields with choices", n)
	}
}

func fieldNum(t *testing.T, name string) int {
	t.Helper()
	for _, d := range inforceFields {
		if d.name == name {
			return d.num
		}
	}
	t.Fatalf("no field %s", name)
	return -1
}
