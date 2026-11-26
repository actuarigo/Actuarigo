package assumptions

import (
	"strings"
	"testing"
)

// A basis naming a shipped table at its old place (tables/ before the
// country and kind folders) fails with where it moved; any other missing
// file fails with the open error alone.
func TestMovedTableHint(t *testing.T) {
	scale := strings.Replace(validYAML, "    rate: 0.00\n", "    scale: ../tables/scale_g2_anb.csv\n", 1)
	cases := map[string]struct {
		body, want string
		hint       bool
	}{
		"moved mortality":     {strings.Replace(validYAML, "TABLE", "../tables/2012_iam_period_anb.csv", 1), "moved to tables/USA_Mortality/ in", true},
		"moved improvement":   {scale, "moved to tables/USA_Improvements/ in", true},
		"never shipped":       {strings.Replace(validYAML, "TABLE", "../tables/nope_anb.csv", 1), "nope_anb.csv cannot be found", false},
		"not a tables folder": {strings.Replace(validYAML, "TABLE", "../mine/2012_iam_period_anb.csv", 1), "2012_iam_period_anb.csv cannot be found", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadBasis(writeBasis(t, c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want %q", err, c.want)
			}
			if !c.hint && strings.Contains(err.Error(), "moved to") {
				t.Errorf("err %v has the moved hint", err)
			}
		})
	}
}
