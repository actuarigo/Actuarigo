package aoc

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/scenarios"
)

func TestAuditIFRS17ImportedOpeningFinancialPosition(t *testing.T) {
	c := newCSMChain(t, true, func(t *testing.T, dir string) {
		p := filepath.Join(dir, "valuations", "ifrs17.yaml")
		body, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		write(t, p, string(body)+"ifrs17:\n  opening: given\n")
	})
	const u = "spia/2026/imported_a"
	var groups strings.Builder
	groups.WriteString("rules,line,id,unit,formed,basis\n")
	for i := 1; i <= 36; i++ {
		fmt.Fprintf(&groups, "ifrs17_groups,spia,P%02d,%s,initial,result:recognition\n", i, u)
	}
	c.model.Files = map[string][]string{"groups": {filepath.Join(c.dir, "opening_groups.csv")}}
	write(t, c.model.Files["groups"][0], groups.String())
	flat := make([]float64, 541)
	for i := range flat {
		flat[i] = .02
	}
	curve, err := scenarios.SpotCurveFile("imported", "audit input", time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), flat)
	if err != nil {
		t.Fatal(err)
	}
	hash, _, err := c.st.Put(strings.NewReader(string(curve)))
	if err != nil {
		t.Fatal(err)
	}
	c.model.Opening = filepath.Join(c.dir, "opening_balances.csv")
	write(t, c.model.Opening, "basis,entity,block,unit,name,kind,value,ref,node\n"+
		"ifrs17,payout_co,payout,"+u+",locked_in_curve,curve,0,"+string(hash)+",\n"+
		"ifrs17,payout_co,payout,"+u+",csm,amount,100000,,\n"+
		"ifrs17,payout_co,payout,"+u+",coverage_units_total,amount,10000000,,\n")
	p := c.close(t, csmClose{date: csmD1})
	actual := csmItems(t, p, u)
	future := scalar(t, p, "ifrs17/fcf_locked/unit="+u+"/cu_future")
	expectedAcc := 100000 * (math.Pow(1.02, 1.0/12) - 1)
	expectedRelease := (100000 + expectedAcc) * math.Max(0, 10000000-future) / math.Max(10000000, future)
	t.Logf("opening CSM 100000, future units %.2f accretion %.2f vs %.2f release %.2f vs %.2f CSM %.2f", future, actual["accretion"], expectedAcc, actual["release"], expectedRelease, actual["csm"])
	if !csmNear(actual["accretion"], expectedAcc) || !csmNear(actual["release"], expectedRelease) {
		t.Fail()
	}

	// Current FCF 3,109,667.46 plus no risk adjustment and the imported
	// CSM after one month at 2% and the 61,186.30 release is 3,148,646.32.
	// There are no incurred claims. An imported opening with no movement
	// reconciliation still has a measurable closing financial position.
	for _, r := range csvRows(t, filepath.Join(p.Dir, "ifrs17_statement.csv")) {
		if r["row"] == "total" && r["coverage"] == "issued" && r["entity"] == "payout_co" {
			v := r["insurance_contract_liabilities"]
			if v == "" || !csmNear(num(t, v), 3148646.32) {
				t.Errorf("signed entity liabilities %q, want 3148646.32", v)
			}
			return
		}
	}
	t.Fatal("missing signed payout entity row")
}
