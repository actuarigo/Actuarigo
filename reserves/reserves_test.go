package reserves

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "reserves.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadShippedConfig(t *testing.T) {
	b, err := Load("../testdata/reserves/reserves.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if b.Method != "pv_cash_flows" || b.Name() != "PV of future net cash flows at the line's discount rate" || len(b.SourceSHA256) != 64 {
		t.Fatalf("method %q, name %q, sha %q", b.Method, b.Name(), b.SourceSHA256)
	}
	if _, err := b.PolicyReserves(&projection.Summary{}, &projection.CashFlows{}); err == nil {
		t.Fatal("pv_cash_flows reserved with no line's rate bound")
	}
}

// pv_cash_flows takes each line's discount_rate (ForLine): lines sharing one
// file each get their own copy at their own rate; the other methods are
// returned as they are.
func TestForLine(t *testing.T) {
	b, err := Load("../testdata/reserves/reserves.yaml")
	if err != nil {
		t.Fatal(err)
	}
	at4, at5 := b.ForLine(0.04), b.ForLine(0.05)
	if at4.Name() != "PV of future net cash flows at 4%" || at5.Name() != "PV of future net cash flows at 5%" {
		t.Fatalf("names %q, %q", at4.Name(), at5.Name())
	}
	if at4.ReserveBasis.(PVCashFlows).Rate != 0.04 || at5.ReserveBasis.(PVCashFlows).Rate != 0.05 || b.Name() != "PV of future net cash flows at the line's discount rate" {
		t.Fatal("binding one line's rate changed another's, or the file's basis")
	}
	if at4.SourceFile != b.SourceFile || at4.SourceSHA256 != b.SourceSHA256 || at4.Method != b.Method {
		t.Fatalf("bound copy %+v lost the file's fields", at4)
	}
	cv, err := Load(writeConfig(t, "method: cash_value\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cv.ForLine(0.04) != cv {
		t.Fatal("cash_value is not returned as it is")
	}
	if (*Basis)(nil).ForLine(0.04) != nil {
		t.Fatal("nil basis bound to a basis")
	}
}

func TestConfigValidation(t *testing.T) {
	for body, want := range map[string]string{
		"discount_rate: 0.04\n":                                                 `missing required key "method"`,
		"method: crvm\n":                                                        `method "crvm" must be account_value, cash_value, pv_cash_flows or us_stat`,
		"method: pv_cash_flows\ndiscount_rate: 0.04\n":                          "discount_rate is no longer a reserve setting: pv_cash_flows uses each line's discount_rate (the product's assumptions). Remove it from this file",
		"method: account_value\ndiscount_rate: 0.04\n":                          `takes no "discount_rate"`,
		"method: cash_value\ndiscount_rate: 0.04\n":                             `takes no "discount_rate"`,
		"method: cash_value\nfloor_at_cash_value: 1\n":                          "floor_at_cash_value",
		"method: account_value\nanchor: ledger\n":                               `method account_value takes no "anchor"`,
		"method: cash_value\nanchor: ledger\nanchor_missing_groups: unscaled\n": `method cash_value takes no "anchor"`,
		"method: pv_cash_flows\nanchor: book\n":                                 `anchor "book" must be ledger`,
		"method: pv_cash_flows\nanchor_missing_groups: unscaled\n":              `"anchor_missing_groups" is for anchor: ledger`,
		"method: pv_cash_flows\nanchor: ledger\nanchor_missing_groups: skip\n":  "must be error or unscaled",
	} {
		if _, err := Load(writeConfig(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
	for _, m := range Methods() {
		if m == "us_stat" { // needs its valuation_basis: TestUSStatConfig
			continue
		}
		if _, err := Load(writeConfig(t, "method: "+m+"\n")); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
}

// anchor: ledger is for pv_cash_flows; anchor_missing_groups chooses what a
// group the ledger lacks does.
func TestAnchorKeys(t *testing.T) {
	b, err := Load("../testdata/reserves/pv_anchored.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !b.Anchor || b.AnchorMissingUnscaled || b.Method != "pv_cash_flows" {
		t.Fatalf("anchor %v, unscaled %v, method %s", b.Anchor, b.AnchorMissingUnscaled, b.Method)
	}
	b, err = Load(writeConfig(t, "method: pv_cash_flows\nanchor: ledger\nanchor_missing_groups: unscaled\n"))
	if err != nil || !b.Anchor || !b.AnchorMissingUnscaled {
		t.Fatalf("unscaled: %+v, %v", b, err)
	}
	if b, _ := Load("../testdata/reserves/reserves.yaml"); b.Anchor {
		t.Fatal("a config without anchor anchors")
	}
}

// A PV reserve on hand-made flows: premiums at the start of the month, death
// benefits and maintenance mid-month, surrenders at the end.
func TestPVCashFlows(t *testing.T) {
	n := 3
	cf := handFlows(n)
	p := PVCashFlows{Rate: 0.06}
	opening, err := p.PolicyReserves(&projection.Summary{}, &cf)
	if err != nil {
		t.Fatal(err)
	}
	v := math.Pow(1.06, -1.0/12)
	month := func(t int) float64 {
		return -cf.Premiums[t] + cf.DeathBenefits[t]*math.Sqrt(v) + cf.Surrenders[t]*v
	}
	want := []float64{month(1) + v*month(2), month(2), 0}
	for k := range want {
		if !near(cf.Reserves[k], want[k], 1e-12) {
			t.Fatalf("month %d: reserve %v, want %v", k, cf.Reserves[k], want[k])
		}
	}
	if w := month(0) + v*want[0]; !near(opening, w, 1e-12) {
		t.Fatalf("opening %v, want %v", opening, w)
	}
	if want[0] >= 0 {
		t.Fatal("future premiums above outgo should give a negative (unfloored) reserve here")
	}
}

func handFlows(n int) projection.CashFlows {
	f := func(x ...float64) []float64 { return x[:n] }
	cf := projection.CashFlows{
		Premiums: f(100, 100, 0), DeathBenefits: f(10, 20, 30), Surrenders: f(5, 5, 5), AnnuityPayments: f(0, 0, 0), AnnuitizationAV: f(0, 0, 0),
		InForce: f(1, 1, 1), Reserves: make([]float64, n), AccountValue: f(500, 510, 520), CashValueInForce: f(400, 420, 440),
		Timing: projection.Timing{Maintenance: 0.5, DeathBenefits: 0.5, Surrenders: 1, AnnuityPayments: 1, Annuitizations: 1},
	}
	cf.ExpenseFlows = projection.ExpenseFlows{Expenses: make([]float64, n), Commissions: make([]float64, n),
		MaintenanceExpenses: make([]float64, n), PremiumExpenses: make([]float64, n), PremiumTax: make([]float64, n),
		AcquisitionExpenses: make([]float64, n)}
	return cf
}

func TestAccountValueAndCashValue(t *testing.T) {
	cf := handFlows(3)
	s := &projection.Summary{ModelPoint: projection.ModelPoint{PolicyCount: 2, AccountValue: projection.AccountValueTerms{Value: 490}}, OpeningCashValue: 780}
	opening, _ := AccountValue{}.PolicyReserves(s, &cf)
	if opening != 980 || cf.Reserves[1] != 510 {
		t.Fatalf("account value: opening %v, month 1 %v", opening, cf.Reserves[1])
	}
	opening, _ = CashValue{}.PolicyReserves(s, &cf)
	if opening != 780 || cf.Reserves[2] != 440 {
		t.Fatalf("cash value: opening %v, month 2 %v", opening, cf.Reserves[2])
	}
	// An account value contract's opening reserve is its opening cash value
	// too, not the cash value at τ of month 1.
	cf.Product, cf.CashValue = projection.ProductFDA, []float64{460, 470, 480}
	if opening, _ = (CashValue{}).PolicyReserves(s, &cf); opening != 780 {
		t.Fatalf("cash value, FDA: opening %v, want the opening cash value 780", opening)
	}
}

// pv_cash_flows values the policy loan flows; the other methods are gross
// of the loan.
func TestValuesLoans(t *testing.T) {
	for method, want := range map[string]bool{"pv_cash_flows": true, "cash_value": false, "account_value": false} {
		p := filepath.Join(t.TempDir(), "r.yaml")
		if err := os.WriteFile(p, []byte("method: "+method+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := Load(p)
		if err != nil {
			t.Fatal(err)
		}
		if b.ValuesLoans() != want {
			t.Errorf("%s: ValuesLoans %v", method, b.ValuesLoans())
		}
	}
}
