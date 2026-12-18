package reserves

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestNewPVCashFlows(t *testing.T) {
	b, err := New(projection.ReserveSetting{Method: "pv_cash_flows"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if b.Method != "pv_cash_flows" || b.Name() != "PV of future net cash flows at the line's discount rate" || b.SourceFile != "" || b.SourceSHA256 != "" {
		t.Fatalf("method %q, name %q, file %q, sha %q", b.Method, b.Name(), b.SourceFile, b.SourceSHA256)
	}
	if _, err := b.PolicyReserves(&projection.Summary{}, &projection.CashFlows{}); err == nil {
		t.Fatal("pv_cash_flows reserved with no line's rate bound")
	}
}

// pv_cash_flows takes each line's discount_rate (ForLine): lines sharing one
// setting each get their own copy at their own rate; the other methods are
// returned as they are.
func TestForLine(t *testing.T) {
	b, err := New(projection.ReserveSetting{Method: "pv_cash_flows"}, false)
	if err != nil {
		t.Fatal(err)
	}
	at4, at5 := b.ForLine(0.04), b.ForLine(0.05)
	if at4.Name() != "PV of future net cash flows at 4%" || at5.Name() != "PV of future net cash flows at 5%" {
		t.Fatalf("names %q, %q", at4.Name(), at5.Name())
	}
	if at4.ReserveBasis.(PVCashFlows).Rate != 0.04 || at5.ReserveBasis.(PVCashFlows).Rate != 0.05 || b.Name() != "PV of future net cash flows at the line's discount rate" {
		t.Fatal("binding one line's rate changed another's, or the setting's basis")
	}
	if at4.SourceFile != b.SourceFile || at4.SourceSHA256 != b.SourceSHA256 || at4.Method != b.Method {
		t.Fatalf("bound copy %+v lost the basis' fields", at4)
	}
	cv, err := New(projection.ReserveSetting{Method: "cash_value"}, false)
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

// A key that does not go with the method is an error (noKeys); a blank
// method is no reserve, and us_stat with no settings file loads with none.
func TestSettingValidation(t *testing.T) {
	for _, c := range []struct {
		s    projection.ReserveSetting
		want string
	}{
		{projection.ReserveSetting{Method: "crvm"}, `reserve_method "crvm" must be account_value, cash_value, pv_cash_flows or us_stat`},
		{projection.ReserveSetting{Method: "account_value", Anchor: "ledger"}, "reserve_method account_value takes no reserve_anchor"},
		{projection.ReserveSetting{Method: "cash_value", Anchor: "ledger", AnchorMissingGroups: "unscaled"}, "reserve_method cash_value takes no reserve_anchor"},
		{projection.ReserveSetting{Method: "pv_cash_flows", Anchor: "book"}, `reserve_anchor "book" must be ledger`},
		{projection.ReserveSetting{Method: "pv_cash_flows", AnchorMissingGroups: "unscaled"}, "reserve_anchor_missing_groups is for reserve_anchor: ledger"},
		{projection.ReserveSetting{Method: "pv_cash_flows", Anchor: "ledger", AnchorMissingGroups: "skip"}, "must be error or unscaled"},
		{projection.ReserveSetting{Anchor: "ledger"}, "reserve_method blank takes no reserve_anchor"},
		{projection.ReserveSetting{Method: "us_stat", Anchor: "ledger"}, "reserve_method us_stat takes no reserve_anchor"},
	} {
		if _, err := New(c.s, false); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: got %v, want %q", c.s, err, c.want)
		}
	}
	for _, m := range Methods() {
		if m == "us_stat" { // needs its statutory_basis: TestUSStatConfig
			continue
		}
		if b, err := New(projection.ReserveSetting{Method: m}, false); err != nil || b == nil {
			t.Errorf("%s: %v, %v", m, b, err)
		}
	}
	for _, s := range []projection.ReserveSetting{{}, {Method: "us_stat"}} {
		if b, err := New(s, false); b != nil || err != nil {
			t.Errorf("%+v: %v, %v; want no reserve", s, b, err)
		}
	}
	if !NoStatutoryBasis(projection.ReserveSetting{Method: "us_stat"}) || NoStatutoryBasis(projection.ReserveSetting{Method: "us_stat", StatutoryBasis: "b.yaml"}) || NoStatutoryBasis(projection.ReserveSetting{}) {
		t.Error("NoStatutoryBasis")
	}
}

// reserve_anchor: ledger is for pv_cash_flows; reserve_anchor_missing_groups
// chooses what a group the ledger lacks does.
func TestAnchorKeys(t *testing.T) {
	b, err := New(projection.ReserveSetting{Method: "pv_cash_flows", Anchor: "ledger"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !b.Anchor || b.AnchorMissingUnscaled || b.Method != "pv_cash_flows" {
		t.Fatalf("anchor %v, unscaled %v, method %s", b.Anchor, b.AnchorMissingUnscaled, b.Method)
	}
	b, err = New(projection.ReserveSetting{Method: "pv_cash_flows", Anchor: "ledger", AnchorMissingGroups: "unscaled"}, false)
	if err != nil || !b.Anchor || !b.AnchorMissingUnscaled {
		t.Fatalf("unscaled: %+v, %v", b, err)
	}
	if b, _ := New(projection.ReserveSetting{Method: "pv_cash_flows"}, false); b.Anchor {
		t.Fatal("a setting without reserve_anchor anchors")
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
		b, err := New(projection.ReserveSetting{Method: method}, false)
		if err != nil {
			t.Fatal(err)
		}
		if b.ValuesLoans() != want {
			t.Errorf("%s: ValuesLoans %v", method, b.ValuesLoans())
		}
	}
}

// The values the model's file takes for reserve_method (checked where it is
// loaded) are the methods registered here.
func TestMethodsMatchProjection(t *testing.T) {
	if !slices.Equal(Methods(), projection.ReserveMethods) {
		t.Errorf("reserves.Methods() %v, projection.ReserveMethods %v", Methods(), projection.ReserveMethods)
	}
}
