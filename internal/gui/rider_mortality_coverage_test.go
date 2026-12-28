package gui

import "testing"

func TestRiderMortalityUsesAttainedAge(t *testing.T) {
	s := rateTableModel(t, map[string]string{"rates.csv": "attained_age,rate\n0,0.0001\n40,0.01\n"})
	for _, key := range []string{"riders[].mortality.table", "mortality.scalar"} {
		out := postRateTableCheck(t, s, rateTableCheckReq{Line: "no_file", Key: key, File: "rates.csv"})
		if len(out.Errors) > 0 || (len(out.FirstValueOnly) > 0) != (key == "mortality.scalar") {
			t.Fatalf("%s: %+v", key, out)
		}
	}
}
