package period

import (
	"path/filepath"
	"strings"
	"testing"
)

// addIULStrategies adds a cap strategy on each named index to the named
// indexed universal life basis (nameIULIndex), each index a column of the
// ordinary index file and none of them given a scenario column for VM-20.
func addIULStrategies(t *testing.T, dir string, indices ...string) {
	t.Helper()
	basis := filepath.Join(dir, "named_iul.yaml")
	var add strings.Builder
	for _, index := range indices {
		add.WriteString("    - name: " + index + "1Y\n      method: cap\n      term_months: 12\n      index: " + index + "\n      cap_by_policy_year: [0.09]\n")
	}
	raw := readText(t, basis)
	if !strings.Contains(raw, "  charge_source: pro_rata\n") {
		t.Fatal("the IUL basis has no charge_source line to add strategies before")
	}
	write(t, basis, strings.Replace(raw, "  charge_source: pro_rata\n", add.String()+"  charge_source: pro_rata\n", 1))
	head := "indices: [{index: SP500, column: SP500}"
	for _, index := range indices {
		head += ", {index: " + index + ", column: " + index + "}"
	}
	write(t, filepath.Join(dir, "index.yaml"), "file: {path: index.csv}\nscenario: {column: scenario}\ntime: {column: time}\n"+head+"]\n")
	var levels strings.Builder
	levels.WriteString("scenario,time,SP500")
	for _, index := range indices {
		levels.WriteString("," + index)
	}
	levels.WriteString("\n")
	for _, row := range [][2]string{{"0", "1"}, {"12", "1.06"}, {"24", "1.1236"}, {"36", "1.191016"}} {
		levels.WriteString("1," + row[0] + "," + row[1] + strings.Repeat(","+row[1], len(indices)) + "\n")
	}
	write(t, filepath.Join(dir, "index.csv"), levels.String())
}

// setIULRecord gives the VM-20 record IUL_V_F45 the strategies, values and
// premium allocation given, on a copy of the fixture's in-force file.
func setIULRecord(t *testing.T, dir, strategies, values, alloc string) {
	t.Helper()
	proj := filepath.Join(dir, "projection.yaml")
	raw := readText(t, proj)
	const from = "inforce: ../../us_stat/fixture_iul_reserve.csv"
	if !strings.Contains(raw, from) {
		t.Fatal("the projection does not read the fixture's IUL in-force file")
	}
	write(t, proj, strings.Replace(raw, from, "inforce: iul_inforce.csv", 1))
	const record = ",PAR2Y|FIXED,6000|3000,,0,0.6|0.4,"
	inforce := readText(t, filepath.Join(dir, "../../us_stat/fixture_iul_reserve.csv"))
	if strings.Count(inforce, record) != 1 {
		t.Fatal("IUL_V_F45's strategies are not as the test expects")
	}
	write(t, filepath.Join(dir, "iul_inforce.csv"), strings.Replace(inforce, record, ","+strategies+","+values+",,0,"+alloc+",", 1))
}

// TestVM20UnusedIndex (UA1e): under VM-20 a line needs a scenario column
// only for the indices of the strategies its records in the chapter hold
// funds in or allocate premium to. A strategy no such record uses, on an
// index with no column, leaves the line valued exactly as without it; one a
// record uses leaves the line out, said once in the sentence of UF1g.
func TestVM20UnusedIndex(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	base := func(t *testing.T, dir string) {
		nameIULIndex(t, dir, true)
		turnOffSET(t, dir)
	}
	control, _, _ := allProductsRun(t, base)
	iulRecords := []string{"IUL_V_M40", "IUL_V_F45"}
	for _, id := range iulRecords {
		if control.vm20[id] == "" {
			t.Fatalf("control: %s has no VM-20 reserve", id)
		}
	}
	for _, tc := range []struct {
		name    string
		indices []string
		record  []string // IUL_V_F45's strategies, values, allocation; nil: as the fixture's
		valued  bool
	}{
		{name: "one unused strategy", indices: []string{"NDX"}, valued: true},
		{name: "two unused strategies", indices: []string{"NDX", "R2K"}, valued: true},
		{name: "held", indices: []string{"NDX"}, record: []string{"PAR2Y|FIXED|NDX1Y", "6000|2000|1000", "0.6|0.3|0.1"}},
		{name: "premium allocation only", indices: []string{"NDX"}, record: []string{"PAR2Y|FIXED|NDX1Y", "6000|3000|0", "0.5|0.4|0.1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, _, _ := allProductsRun(t, func(t *testing.T, dir string) {
				base(t, dir)
				addIULStrategies(t, dir, tc.indices...)
				if tc.record != nil {
					setIULRecord(t, dir, tc.record[0], tc.record[1], tc.record[2])
				}
			})
			info := strings.Join(out.info, "\n")
			for _, row := range control.rows {
				if row["line"] == "iul" {
					continue
				}
				if got := out.vm20[row["policy"]]; got != control.vm20[row["policy"]] {
					t.Errorf("%s reserve = %s, control %s", row["policy"], got, control.vm20[row["policy"]])
				}
			}
			for _, id := range iulRecords {
				got := out.vm20[id]
				switch {
				case tc.valued && got != control.vm20[id]:
					t.Errorf("%s reserve = %q, without the unused strategies %q", id, got, control.vm20[id])
				case !tc.valued && got != "":
					t.Errorf("%s reserve = %q, want the line left out", id, got)
				}
			}
			for _, index := range tc.indices {
				said := strings.Count(info, "no scenario column is given for the index "+index)
				if tc.valued && said != 0 || !tc.valued && index == "NDX" && said != 1 {
					t.Errorf("index %s said %d times (line valued = %v). Information: %v", index, said, tc.valued, out.info)
				}
			}
			// The sentence UF1g says, unchanged.
			const sentence = "2 indexed universal life records issued 2021-02-01 to 2022-02-01 are not valued under VM-20: no scenario column is given for the index NDX."
			if n := strings.Count(info, sentence); !tc.valued && n != 1 {
				t.Errorf("the left-out line is said %d times, want once: %v", n, out.info)
			}
		})
	}
}
