package reserves

import "testing"

// Every valuation table USL01_1d ships loads as a valuation table: each
// block ends with q = 1 (loadValuationTable). The rates themselves are
// checked against the SOA's in assumptions' TestShippedUSL01Tables. The
// 1980 CSO selection factors are factors, not a valuation table, and are
// not read here.
func TestUSStatShippedValuationTables(t *testing.T) {
	for _, f := range []string{
		"2001_cso_anb.csv", "2001_cso_alb.csv", "2017_cso_loaded_alb.csv",
		"1980_cso_alb.csv", "1980_cso_anb.csv", "1980_cet_alb.csv", "1980_cet_anb.csv",
		"annuity_2000.csv", "1983_table_a.csv",
	} {
		if _, err := loadValuationTable("../tables/USA_Mortality/" + f); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
