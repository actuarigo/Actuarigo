package assumptions

import (
	"strings"
	"testing"
)

func TestRepair07SpreadOrderControls(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	for _, c := range []struct {
		name, solve, parts, guaranteed, limit string
		fail                                  bool
	}{
		{"participation moves from unit", "participation", "participation: 1\n      spread: 0.02", "0", "", true},
		{"spread moves from zero", "spread", "participation: 0.7\n      spread: 0", "0.5", "", true},
		{"participation branches", "participation", "participation: 1\n      spread_by_policy_year: [{sex: female, value: [0, 0.02]}, {value: [0]}]", "0", "", true},
		{"spread branches", "spread", "participation_by_policy_year: [{sex: female, value: [1, 0.7]}, {value: [1]}]\n      spread: 0", "[{sex: female, value: 0.5}, {value: 0}]", "", true},
		{"zero spread", "participation", "participation: 1\n      spread: 0", "0", "", false},
		{"fixed unit participation", "spread", "participation: 1\n      spread: 0", "0.5", "", false},
		{"solver fixed unit", "participation", "participation: 1\n      spread: 0.02", "1", "1", false},
		{"solver fixed zero spread", "spread", "participation: 0.7\n      spread: 0", "0", "0", false},
	} {
		for _, order := range []string{"", "before_participation", "after_participation"} {
			t.Run(c.name+"/"+order, func(t *testing.T) {
				s := strings.Replace(renewalCap, "solve: cap", "solve: "+c.solve, 1)
				s = strings.Replace(s, "guaranteed: 0.01", "guaranteed: "+c.guaranteed, 1)
				s = strings.Replace(s, "      renewal:", "      "+c.parts+"\n      renewal:", 1)
				if c.limit != "" {
					s = strings.Replace(s, "        budget:", "        limit: "+c.limit+"\n        budget:", 1)
				}
				if order != "" {
					s = strings.Replace(s, "      renewal:", "      spread_applies: "+order+"\n      renewal:", 1)
				}
				_, err := loadWithStrategy(t, text, s)
				if c.fail && order == "" {
					if err == nil || !strings.Contains(err.Error(), "spread_applies") || !strings.Contains(err.Error(), "renewal") {
						t.Fatalf("want renewal spread order error, got %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
