package reserves

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAG35ValuationPointMonthlyControl(t *testing.T) {
	basis := carvmBasisFile(t, "{fixed: 0}", "{fixed: 0}", "issue_year", "")
	raw := strings.Replace(readText(t, basis), "  fda:", "  fia:", 1)
	raw = strings.Replace(raw, "options:", "ag35_method: carvm_umv, ag35_pricing: {risk_free: 0, volatility: 0}, options:", 1)
	if err := os.WriteFile(basis, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	raw = readText(t, d1Assumptions)
	raw = strings.ReplaceAll(raw, "../../tables/", mustAbs(t, "../tables")+"/")
	raw = raw[:strings.Index(raw, "account_value:")] + `fixed_indexed_annuity:
  premium_type: single
  strategies:
    - name: FIXED
      method: fixed
      floor: 0
  contract:
    free_withdrawal: 0
    surrender_charge_by_policy_year: [0.05, 0.04, 0.03, 0.02, 0.01]
    annuitization_purchase: {mortality: ` + mustAbs(t, iam2012) + `, rate: 0.10}
`
	path := filepath.Join(t.TempDir(), "fia.yaml")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := Load(filepath.Join(filepath.Dir(basis), "reserves.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	mp := d1MP()
	mp.FIA = projection.FIATerms{Strategies: []string{"FIXED"}, Values: []float64{100000}}
	tau := 0.0
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductFIA, HorizonMonths: 12, ValuationDate: mp.IssueDate, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductFIA))
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	// Frozen pre-change stress controls preserve every intervening month exactly.
	want := []float64{241287.03752575011, 240791.58642262488, 240296.13531949962, 239800.68421637436, 239305.23311324909, 238809.78201012383, 238314.3309069986, 237818.87980387331, 237323.42870074807, 236827.97759762284, 236332.52649449755}
	for m, x := range want {
		got := r.Flows.Reserves[m] / inForceAtEnd(&r.Flows, m)
		if got != x {
			t.Errorf("month %d reserve %.17g changed from %.17g", m+1, got, x)
		}
	}
	rel(t, "FIA issue election", r.Summary.OpeningReserve, 248970.191203491384, 1e-12)
	got, binding, duration := atAnniversary(&r, 1)
	rel(t, "FIA anniversary election", got, 242941.169750875968, 1e-12)
	checkBinding(t, "FIA anniversary", binding, duration, projection.CARVMAnnuitization, 1)
}
