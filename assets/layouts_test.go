package assets

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// layoutOf is a delimited layout with a header for the catalog's
// record, mapping each named field to the column of its own name, and the
// attributes given.
func layoutOf(t *testing.T, record string, fields []string, attrs string) *layout.Layout {
	t.Helper()
	var sb strings.Builder
	fmt.Fprintf(&sb, "name: test\nrecord: %s\nfile: {type: delimited, header: true}\nfields:\n", record)
	for _, f := range fields {
		fmt.Fprintf(&sb, "  %s: {column: %s}\n", f, f)
	}
	sb.WriteString(attrs)
	l, err := ParseLayout([]byte(sb.String()), record+".yaml")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Every field of the bond holdings catalog reads; a reserved field with a
// value is the row's error, or its rejection with reject_rows.
func TestBondHoldingsCatalog(t *testing.T) {
	cat := BondHoldingsCatalog()
	l := layoutOf(t, RecordBondHoldings, cat.FieldNames(), "attributes:\n  region: {column: seg, default: core}\n")
	head := strings.Join(cat.FieldNames(), ",") + ",seg\n"
	row := func(vals map[string]string, seg string) string {
		var cells []string
		for _, f := range cat.FieldNames() {
			cells = append(cells, vals[f])
		}
		return strings.Join(append(cells, seg), ",") + "\n"
	}
	floater := map[string]string{"asset_id": "F1", "coupon_type": "float", "par": "100", "book_value": "99", "market_value": "98",
		"coupon_rate": "0.04", "frequency": "4", "maturity_date": "2031-01-31", "index": "3m", "spread": "0.01", "cap": "0.07", "floor": "0.02",
		"accrued_interest": "0.5", "rating": "A", "asset_class": "corporate", "default_rate": "0.001"}
	zero := map[string]string{"asset_id": "Z1", "coupon_type": "fixed", "par": "100", "book_value": "70", "market_value": "71",
		"coupon_rate": "0", "frequency": "2", "maturity_date": "2036-01-31"}
	bonds, warnings, err := ReadBondHoldings(strings.NewReader(head+row(floater, "")+row(zero, "growth")), l, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, z := bonds[0], bonds[1]
	if f.ID != "F1" || !f.Floating || f.Par != 100 || f.BookValue != 99 || f.MarketValue != 98 || f.CouponRate != 0.04 || f.Frequency != 4 ||
		f.Maturity.Format(yamlx.DateLayout) != "2031-01-31" || f.IndexMonths != 3 || f.Spread != 0.01 || *f.Cap != 0.07 || *f.Floor != 0.02 ||
		*f.accruedGiven != 0.5 || f.Rating != "A" || f.AssetClass != "corporate" || !f.HasDefault || f.DefaultRate != 0.001 ||
		f.Attrs["region"] != "core" || f.ext != nil || f.line != 2 {
		t.Fatalf("floater %+v", f)
	}
	if !z.zero() || z.Frequency != zeroFrequency || z.Attrs["region"] != "growth" {
		t.Fatalf("zero %+v", z)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "asset Z1: coupon_rate 0 is a zero coupon, so its frequency 2 is ignored") {
		t.Fatalf("warnings %q", warnings)
	}

	for _, r := range reservedFields {
		vals := map[string]string{}
		for k, v := range zero {
			vals[k] = v
		}
		vals["asset_id"] = "X1234"
		vals[r.name] = map[bool]string{true: "2030-01-31", false: "5"}[strings.HasSuffix(r.name, "_date")]
		in := head + row(vals, "")
		want := fmt.Sprintf("asset X1234: %s is set, but %s are not modeled yet (a Go hook exists, %s; until then leave the column unmapped or blank)", r.name, r.feature, r.hook)
		if _, _, err := ReadBondHoldings(strings.NewReader(in), l, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", r.name, err, want)
		}
		var got []layout.Rejection
		bonds, _, err := ReadBondHoldings(strings.NewReader(in+row(zero, "")), l, func(r layout.Rejection) { got = append(got, r) })
		if err != nil || len(bonds) != 1 || len(got) != 1 || got[0].Line != 2 || !strings.Contains(got[0].Reason, want) {
			t.Errorf("%s with reject: %v, %d bonds, rejections %+v", r.name, err, len(bonds), got)
		}
	}

	bad := map[string]func(map[string]string){
		"floor 0.08 is above cap 0.07":                                      func(v map[string]string) { v["floor"] = "0.08" },
		"cap and floor are for floaters; leave them blank for a fixed bond": func(v map[string]string) { v["coupon_type"], v["index"], v["spread"] = "fixed", "", "" },
		"cap = 7 looks wrong":                                               func(v map[string]string) { v["cap"] = "7" },
		`duplicate asset_id "F1"`:                                           nil,
	}
	for want, edit := range bad {
		vals := map[string]string{}
		for k, v := range floater {
			vals[k] = v
		}
		in := head + row(vals, "")
		if edit != nil {
			edit(vals)
			in = head + row(vals, "")
		} else {
			in += row(vals, "")
		}
		if _, _, err := ReadBondHoldings(strings.NewReader(in), l, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
	// A layout for another record is refused.
	if _, _, err := ReadBondHoldings(strings.NewReader(head), layoutOf(t, RecordExternalHoldings, []string{"asset_id", "par", "book_value", "market_value"}, ""), nil); err == nil {
		t.Error("an external holdings layout read bonds")
	}
}

// The layout files name their record; the catalogs are the three asset
// records'. Every field has help and a label, unique in its catalog.
func TestAssetLayoutRecords(t *testing.T) {
	for _, c := range Catalogs() {
		labels := map[string]string{}
		for _, f := range c.Fields {
			if f.Help == "" {
				t.Errorf("%s: %s has no help", c.RecordName(), f.Name)
			}
			switch {
			case f.Label == "":
				t.Errorf("%s: %s has no label", c.RecordName(), f.Name)
			case labels[f.Label] != "":
				t.Errorf("%s: %s and %s are both labeled %q", c.RecordName(), labels[f.Label], f.Name, f.Label)
			}
			labels[f.Label] = f.Name
		}
	}
	if _, err := ParseLayout([]byte("name: x\nfile: {type: delimited, header: true}\nfields: {asset_id: {column: a}}\n"), "x.yaml"); err == nil ||
		!strings.Contains(err.Error(), "record") || !strings.Contains(err.Error(), "in_force") {
		t.Errorf("a layout without record (in_force) read as an asset layout: %v", err)
	}
	l, err := ParseLayout([]byte("name: x\nrecord: external_cashflows\nfile: {type: delimited, header: true}\nfields: {asset_id: {column: a}, month: {column: m}, interest: {column: i}, principal: {column: p}}\n"), "x.yaml")
	if err != nil || l.Catalog() != ExternalCashflowsCatalog() {
		t.Fatalf("%v", err)
	}
	if _, err := layout.Parse([]byte("name: x\nrecord: external_cashflows\nfile: {type: delimited, header: true}\nfields: {asset_id: {column: a}, interest: {column: i}}\n"), "x.yaml", BondHoldingsCatalog()); err == nil ||
		!strings.Contains(err.Error(), "record is external_cashflows, but the layout is read here for bond_holdings records") {
		t.Errorf("a cash flow layout read as bond holdings: %v", err)
	}
	ls, err := builtinLayouts()
	if err != nil || ls.bonds.Catalog() != BondHoldingsCatalog() || ls.external.Catalog() != ExternalHoldingsCatalog() || ls.flows.Catalog() != ExternalCashflowsCatalog() {
		t.Fatalf("built-in layouts: %v", err)
	}
}

// The cash flow layout maps one of date and month, and principal or its
// split; an attribute it declares is unused, with a warning.
func TestCashflowLayoutChecks(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	for want, fields := range map[string][]string{
		"map one of date":                              {"asset_id", "interest", "principal"},
		"map principal (the total) or its split":       {"asset_id", "month", "interest", "principal", "prepayment"},
		"map principal, or its split":                  {"asset_id", "month", "interest"},
		"map one of date (a projection date) or month": {"asset_id", "date", "month", "interest", "principal"},
	} {
		l := layoutOf(t, RecordExternalCashflows, fields, "")
		if _, _, err := ReadExternalFlows(strings.NewReader(strings.Join(fields, ",")+"\n"), l, val, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", fields, err, want)
		}
	}
	fields := []string{"asset_id", "month", "interest", "scheduled_principal", "prepayment", "recovery", "par_balance"}
	l := layoutOf(t, RecordExternalCashflows, fields, "attributes:\n  region: {column: seg}\n")
	in := strings.Join(fields, ",") + ",seg\nX1,1,5,10,2,1,87,a\nX1,2,5,,,,,a\nX1,2,0,1,0,0,86,a\n"
	got, warnings, err := ReadExternalFlows(strings.NewReader(in), l, val, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "declares attributes (region), which are not used") {
		t.Errorf("warnings %q", warnings)
	}
	p := got["X1"].Paths[0]
	if !reflect.DeepEqual(p.Principal, []float64{12, 1}) || !reflect.DeepEqual(p.Prepayment, []float64{2, 0}) || !reflect.DeepEqual(p.Recovery, []float64{1, 0}) ||
		!reflect.DeepEqual(p.Interest, []float64{5, 5}) || p.DefaultLoss != nil || p.BookBalance != nil || !reflect.DeepEqual(p.ParBalance, []float64{87, 86}) ||
		!got["X1"].HasPrepayment || !got["X1"].HasRecovery || !got["X1"].HasBalances {
		t.Fatalf("path %+v", p)
	}
	twice := in + "X1,2,0,0,0,0,85,a\n"
	if _, _, err := ReadExternalFlows(strings.NewReader(twice), l, val, nil); err == nil || !strings.Contains(err.Error(), "X1 gives par_balance twice for month 2") {
		t.Errorf("a balance given twice: %v", err)
	}
}

// filesFixture writes a portfolio whose holdings are B1's bond file and
// X1's external file, each a class read through its layout, and loads it
// on the trading curves.
type filesFixture struct {
	bonds, external, flows string // file bodies ("" for none)
	flowFields             []string
}

func (fx filesFixture) load(t *testing.T, reject func(string, layout.Rejection)) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Each file's layout, as layoutOf writes it.
	layoutFile := func(record string, fields []string) string {
		var sb strings.Builder
		fmt.Fprintf(&sb, "name: test\nrecord: %s\nfile: {type: delimited, header: true}\nfields:\n", record)
		for _, f := range fields {
			fmt.Fprintf(&sb, "  %s: {column: %s}\n", f, f)
		}
		return write(record+".yaml", sb.String())
	}
	class := write("class.yaml", "investment_expense: 0.001\ndefaults: {rate: 0}\n")
	port := PortfolioSpec{Name: "files", Assumptions: write("portfolio.yaml", "defaults: {method: haircut}\n")}
	if fx.bonds != "" {
		port.Classes = append(port.Classes, ClassSpec{Name: "bonds", Assumptions: class,
			Holdings: FileRef{File: write("bonds.csv", fx.bonds), Layout: layoutFile(RecordBondHoldings, strings.Split(strings.SplitN(fx.bonds, "\n", 2)[0], ","))}})
	}
	if fx.external != "" {
		port.Classes = append(port.Classes, ClassSpec{Name: "external", Assumptions: class,
			Holdings:  FileRef{File: write("external.csv", fx.external), Layout: layoutFile(RecordExternalHoldings, strings.Split(strings.SplitN(fx.external, "\n", 2)[0], ","))},
			Cashflows: []FileRef{{File: write("flows.csv", strings.Join(fx.flowFields, ",")+"\n"+fx.flows), Layout: layoutFile(RecordExternalCashflows, fx.flowFields)}}})
	}
	c, err := LoadPool(PoolSpec{Source: filepath.Join(dir, "projection.yaml"), ValuationDate: date("2026-01-31"), Portfolios: []PortfolioSpec{port}, RejectRows: reject != nil},
		LoadOptions{InterestRates: tradingRates(t)})
	if err == nil && reject != nil {
		for _, r := range c.Pool.Rejected {
			reject(r.File, r.Rejection)
		}
	}
	return c, err
}

const b1Bond = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date\nB1,fixed,1000000,980000,990000,0.05,2,2031-08-31\n"

// splitFlows is B1's coupons and principal as an external asset's flows,
// the principal at maturity split into scheduled principal, a prepayment
// and a recovery; the par balance after each payment, the second's off by
// 2%.
func splitFlows(b *Bond) string {
	var sb strings.Builder
	for i, u := range b.couponMonths {
		sched, prep, rec := 0.0, 0.0, 0.0
		if i == len(b.couponMonths)-1 {
			sched, prep, rec = 600000, 300000, 100000
		}
		par := b.Par
		if i == len(b.couponMonths)-1 {
			par = 0
		}
		if i == 1 {
			par *= 1.02
		}
		fmt.Fprintf(&sb, "X1,%d,%v,%v,%v,%v,%v\n", u, b.Par*b.periodRates[i]/float64(b.Frequency), sched, prep, rec, par)
	}
	return sb.String()
}

var splitFields = []string{"asset_id", "month", "interest", "scheduled_principal", "prepayment", "recovery", "par_balance"}

// An external file holding a bond's coupons, its principal split into
// scheduled principal, prepayment and recovery, reproduces that bond, read
// through user layouts; its balances reconcile against the engine's.
func TestSplitPrincipalAndRecoveryReproduceTheBond(t *testing.T) {
	c := b1(t)
	bond := c.Bonds[0]
	ext := fmt.Sprintf("asset_id,par,book_value,market_value,accrued_interest\nX1,1000000,980000,990000,%v\n", bond.AccruedInterest())
	fc, err := filesFixture{bonds: b1Bond, external: ext, flows: splitFlows(&bond), flowFields: splitFields}.load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, x := fc.Bonds[0], fc.Bonds[1]
	if b.IsExternal() || !x.IsExternal() || !x.ext.parGiven || !near(x.BookYield(), b.BookYield(), 1e-12) || x.Par != 1e6 {
		t.Fatalf("B1 %+v, X1 book yield %v, par %v", b, x.BookYield(), x.Par)
	}
	project := func(only Bond) *Result {
		cc := *fc
		cc.Bonds = []Bond{only}
		r, err := Project(&cc, Options{ValuationDate: cc.ValuationDate, Months: 70, Strategy: NoTrades{}, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	rb, rx := project(b), project(x)
	mat := b.MaturityMonth()
	for k := range 70 {
		for name, pair := range map[string][2]float64{"par": {rb.Par[k], rx.Par[k]}, "book": {rb.BookValue[k], rx.BookValue[k]},
			"accrued": {rb.AccruedInterest[k], rx.AccruedInterest[k]}, "market": {rb.MarketValue[k], rx.MarketValue[k]}, "cash": {rb.Cash[k], rx.Cash[k]},
			"income": {rb.NetInvestmentIncome[k], rx.NetInvestmentIncome[k]}, "coupons": {rb.Coupons[k], rx.Coupons[k]},
			"losses": {rb.DefaultLosses[k], rx.DefaultLosses[k]}} {
			if !near(pair[1], pair[0], 1e-9) {
				t.Fatalf("month %d %s: external %v, bond %v", k+1, name, pair[1], pair[0])
			}
		}
		if rb.Prepayment != nil || rb.Recovery != nil {
			t.Fatal("a bond alone has prepayment or recovery columns")
		}
		if k+1 == mat {
			if rx.Principal[k] != 900000 || rx.Prepayment[k] != 300000 || rx.Recovery[k] != 100000 ||
				!near(rb.Principal[k], rx.Principal[k]+rx.Recovery[k], 1e-9) {
				t.Fatalf("maturity: principal %v, prepayment %v, recovery %v; the bond's %v", rx.Principal[k], rx.Prepayment[k], rx.Recovery[k], rb.Principal[k])
			}
		} else if rx.Principal[k] != 0 || rx.Recovery[k] != 0 {
			t.Fatalf("month %d: principal %v, recovery %v", k+1, rx.Principal[k], rx.Recovery[k])
		}
	}

	// The balances: one row per month the file gives one, to maturity; the
	// second payment's 2% off is the run log's warning, nothing else is.
	if rb.Reconciliation != nil || len(rx.Reconciliation) != len(bond.couponMonths) {
		t.Fatalf("reconciliation rows: bond %d, external %d", len(rb.Reconciliation), len(rx.Reconciliation))
	}
	for _, row := range rx.Reconciliation {
		if !row.Given[BalancePar] || row.Given[BalanceBook] || row.Given[BalanceMarket] || row.AssetID != "X1" || row.Scenario != 1 {
			t.Fatalf("row %+v", row)
		}
		want := 0.0
		if row.Month == bond.couponMonths[1] {
			want = -0.02 / 1.02
		}
		if !near(row.Relative(BalancePar), want, 1e-12) || row.Engine[BalancePar] != rx.Par[row.Month-1] {
			t.Fatalf("month %d: relative %v, want %v", row.Month, row.Relative(BalancePar), want)
		}
	}
	notes := rx.ReconciliationNotes()
	if len(notes) != 1 || !strings.Contains(notes[0], fmt.Sprintf("external asset X1: the engine's balances differ from its cash flow file's, par by up to 1.961%% (month %d) (external_reconciliation.csv)", bond.couponMonths[1])) {
		t.Fatalf("notes %q", notes)
	}
}

// An external asset read through a user's layout opens at the holdings'
// par: flows within 0.01% of it are written off with the last flow; flows
// further off are the holding's error, or its rejection.
func TestExternalOpeningPar(t *testing.T) {
	fields := []string{"asset_id", "month", "interest", "principal", "default_loss"}
	flows := "X1,6,3,0,0\nX1,12,3,99995,0\nX2,12,1,100,0\n"
	ext := "asset_id,par,book_value,market_value\nX1,100000,99000,99000\nX2,100,100,100\n"
	c, err := filesFixture{external: ext, flows: flows, flowFields: fields}.load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	x := c.Bonds[0]
	if x.Par != 100000 || x.ext.flows.DefaultLoss[11] != 5 || x.ext.par(0) != 100000 {
		t.Fatalf("par %v, last flow's write-off %v", x.Par, x.ext.flows.DefaultLoss[11])
	}
	off := strings.Replace(flows, "99995", "99980", 1)
	_, err = filesFixture{external: ext, flows: off, flowFields: fields}.load(t, nil)
	if err == nil || !strings.Contains(err.Error(), "asset X1: par 100000, but the principal, recovery and default loss in its cash flows add up to 99980") {
		t.Fatalf("%v", err)
	}
	var got []layout.Rejection
	c, err = filesFixture{external: ext, flows: off, flowFields: fields}.load(t, func(file string, r layout.Rejection) {
		if !strings.HasSuffix(file, "external.csv") {
			t.Errorf("rejected from %s", file)
		}
		got = append(got, r)
	})
	if err != nil || len(c.Bonds) != 1 || c.Bonds[0].ID != "X2" || len(got) != 1 || got[0].Line != 2 {
		t.Fatalf("%v: bonds %d, rejections %+v", err, len(c.Bonds), got)
	}
}

// risingCurve's rates are the same at every term and rise 0.1% a month
// from 1%.
type risingCurve struct{}

func (risingCurve) Rate(month, _ int) float64 { return 0.01 + 0.001*float64(month) }

// A floater's reset coupons stay within its floor and cap, and so do the
// forward coupons its market value discounts.
func TestFloaterCapAndFloor(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	floor, cp := 0.025, 0.05
	b := Bond{ID: "F", Floating: true, Par: 100, BookValue: 100, MarketValue: 100, CouponRate: 0.03, Frequency: 4, IndexMonths: 3, Spread: 0.01,
		Maturity: time.Date(2031, 1, 31, 0, 0, 0, 0, time.UTC), Floor: &floor, Cap: &cp}
	if err := b.calibrate(val, risingCurve{}); err != nil {
		t.Fatal(err)
	}
	hitFloor, hitCap := false, false
	for i, m := range b.couponMonths {
		want := 0.03
		if i > 0 {
			raw := 0.01 + 0.001*float64(m-3) + 0.01
			want = min(max(raw, floor), cp)
			hitFloor, hitCap = hitFloor || raw < floor, hitCap || raw > cp
		}
		if !near(b.periodRates[i], want, 1e-15) {
			t.Fatalf("period %d (month %d): coupon %v, want %v", i, m, b.periodRates[i], want)
		}
	}
	if !hitFloor || !hitCap {
		t.Fatal("the index does not cross both bounds")
	}
	// At the valuation date the forwards are 1%: every later coupon is
	// valued at the floor.
	for i := 1; i < len(b.couponMonths); i++ {
		if got := b.valuedRate(i, 0, risingCurve{}); !near(got, floor, 1e-12) {
			t.Fatalf("period %d valued at %v, want the floor", i, got)
		}
	}
	// Without bounds the same reset is 2%: below the floor.
	free := b
	free.Floor, free.Cap = nil, nil
	if got := free.valuedRate(1, 0, risingCurve{}); !near(got, 0.02, 1e-12) {
		t.Fatalf("unbounded %v", got)
	}
}

// A zero coupon: one payment of par at maturity; its book value accretes to
// par by the effective yield, and its income is that accretion.
func TestZeroCoupon(t *testing.T) {
	row := "Z1,,fixed,1000000,700000,710000,0,,2036-01-31,,,,,,,\n"
	c := externalFixture(t, holdingsHead+row, "", "external_cashflows: null\ninvestment_expense: 0\ndefaults: {rate: 0, method: haircut}\n")
	z := c.Bonds[0]
	mat := z.MaturityMonth()
	zeroWarnings := func(c *Config) (n int) {
		for _, w := range c.Warnings {
			if strings.Contains(w, "zero coupon") {
				n++
			}
		}
		return n
	}
	if len(z.couponMonths) != 1 || mat != 120 || z.AccruedInterest() != 0 || zeroWarnings(c) != 0 {
		t.Fatalf("coupon months %v, accrued %v, warnings %q", z.couponMonths, z.AccruedInterest(), c.Warnings)
	}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: mat, Strategy: NoTrades{}})
	if err != nil {
		t.Fatal(err)
	}
	accreted, j := 0.0, math.Pow(1+z.BookYield(), 1.0/12)-1
	for k := range mat {
		accreted += r.Amortization[k]
		if r.Coupons[k] != 0 || r.InterestIncome[k] != 0 || r.NetInvestmentIncome[k] != r.Amortization[k] {
			t.Fatalf("month %d: coupons %v, interest %v, income %v, accretion %v", k+1, r.Coupons[k], r.InterestIncome[k], r.NetInvestmentIncome[k], r.Amortization[k])
		}
		if k < mat-1 && !near(r.BookValue[k], 700000*math.Pow(1+j, float64(k+1)), 1e-9) {
			t.Fatalf("month %d: book %v", k+1, r.BookValue[k])
		}
	}
	if !near(accreted, 300000, 1e-9) || r.Principal[mat-1] != 1e6 || r.BookValue[mat-2]+r.Amortization[mat-1] != 1e6 {
		t.Fatalf("accretion %v, principal %v", accreted, r.Principal[mat-1])
	}
	given := externalFixture(t, holdingsHead+strings.Replace(row, "0,,2036", "0,2,2036", 1), "", "external_cashflows: null\n")
	if zeroWarnings(given) != 1 || !strings.Contains(strings.Join(given.Warnings, "\n"), "Z1: coupon_rate 0 is a zero coupon, so its frequency 2 is ignored") || len(given.Bonds[0].couponMonths) != 1 {
		t.Fatalf("a zero with a frequency: warnings %q", given.Warnings)
	}
}

// The sinking fund and call hooks move par and book value as their
// contracts say; hooks that never act leave the projection exactly as nil
// hooks do.
//
// Since AM1a (decision D3) a PrincipalSchedule is the bond's expected
// principal schedule: the book yield is solved on it, so book value and
// income move from month 1 (not only from the sink), a sink takes the
// repaid par off book value (no gain, no amortization jump, the effective
// yield already carrying the discount), and the accrued interest stays to
// the next coupon date. Before AM1a the hook kept the bullet's book yield
// and took s × book value off, with the difference booked as that month's
// amortization.
func TestBondHooks(t *testing.T) {
	base := b1With(t, "defaults: {rate: 0, method: haircut}\n")
	run := func(c *Config) *Result {
		r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 70, Strategy: NoTrades{}, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	hooked := *base
	hooked.Bonds = append([]Bond(nil), base.Bonds...)
	hooked.Bonds[0].PrincipalSchedule = func(m int) float64 {
		if m == 12 {
			return 0.25
		}
		return 0
	}
	hooked.Bonds[0].CallRule = func(m int, _ Curve, h *Holding) (bool, float64) { return m == 24, 1.02 }
	r := run(&hooked)
	if hooked.Bonds[0].sch != nil {
		t.Fatal("the projection changed the config's bond")
	}
	// The bond as the projection calibrates it: on the schedule.
	cal := hooked.Bonds[0]
	if err := cal.calibrateAt(0, configCurve(&hooked)); err != nil {
		t.Fatal(err)
	}
	if cal.sch == nil || cal.bookYield == base.Bonds[0].bookYield {
		t.Fatalf("the book yield is not solved on the schedule: %v", cal.bookYield)
	}
	j := cal.bookYield
	bv, par := 980000.0, 1e6
	for k := range 23 {
		// Income is book value × the book yield every month, the sink's
		// included: no amortization jump.
		if !near(r.InterestIncome[k]+r.Amortization[k], bv*j, 1e-9) {
			t.Fatalf("month %d: income %v, want %v", k+1, r.InterestIncome[k]+r.Amortization[k], bv*j)
		}
		bv += r.Amortization[k]
		if k == 11 {
			// The sink: a quarter of par repaid at par, off book value.
			if !near(r.Principal[k], 0.25e6, 1e-12) || r.RealizedGains[k] != 0 {
				t.Fatalf("sink: principal %v, gain %v", r.Principal[k], r.RealizedGains[k])
			}
			bv -= 0.25e6
			par = 0.75e6
		} else if r.Principal[k] != 0 {
			t.Fatalf("month %d: principal %v", k+1, r.Principal[k])
		}
		if !near(r.BookValue[k], bv, 1e-12) || !near(r.Par[k], par, 1e-12) {
			t.Fatalf("month %d: book %v (want %v), par %v", k+1, r.BookValue[k], bv, r.Par[k])
		}
	}
	k := 23
	bv += r.Amortization[k]
	gain := 0.75e6*1.02 - bv
	if r.Par[k] != 0 || r.BookValue[k] != 0 || r.AccruedInterest[k] != 0 || !near(r.RealizedGains[k], gain, 1e-9) || r.RecognizedGains[k] != r.RealizedGains[k] ||
		!near(r.Principal[k], 0.75e6*1.02, 1e-12) {
		t.Fatalf("call: par %v, book %v, gain %v (want %v), principal %v", r.Par[k], r.BookValue[k], r.RealizedGains[k], gain, r.Principal[k])
	}
	if r.CalledPrincipal[k] != r.Principal[k] || r.CallGains[k] != r.RealizedGains[k] {
		t.Fatalf("call series: called %v, call gains %v", r.CalledPrincipal[k], r.CallGains[k])
	}
	for k := 24; k < 70; k++ {
		if r.Par[k] != 0 || r.Coupons[k] != 0 || r.Principal[k] != 0 {
			t.Fatalf("month %d after the call: par %v, coupons %v", k+1, r.Par[k], r.Coupons[k])
		}
	}

	// Hooks that never act on the trading portfolio: the projection, trades
	// and snapshots exactly as with none.
	c, err := loadTrading("")
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{ValuationDate: c.ValuationDate, Months: 120, LiabilityCashFlow: make([]float64, 120), OpeningCash: 1e6, SnapshotMonths: []int{0, 12, 60}}
	want, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	idle := *c
	idle.Bonds = append([]Bond(nil), c.Bonds...)
	for i := range idle.Bonds {
		idle.Bonds[i].PrincipalSchedule = func(int) float64 { return 0 }
		idle.Bonds[i].CallRule = func(int, Curve, *Holding) (bool, float64) { return false, 1 }
	}
	got, err := Project(&idle, opts)
	if err != nil {
		t.Fatal(err)
	}
	// A call rule allocates the call series (AM1b); an idle one leaves
	// them 0, and the rest exactly as with none.
	for k := range got.CalledPrincipal {
		if got.CalledPrincipal[k] != 0 || got.CallGains[k] != 0 {
			t.Fatalf("month %d: an idle call rule called %v", k+1, got.CalledPrincipal[k])
		}
	}
	if got.CalledPrincipal == nil || want.CalledPrincipal != nil {
		t.Fatal("the call series are not allocated with a call rule, or are without one")
	}
	got.CalledPrincipal, got.CallGains = nil, nil
	// The snapshot rows say a call rule applies (AM4a's callable) and keep
	// the step's state for the rolled snapshot; the rest as with none.
	for i := range got.Snapshots {
		for j := range got.Snapshots[i].Holdings {
			h := &got.Snapshots[i].Holdings[j]
			if !h.Callable || h.rollOf() == nil {
				t.Fatalf("snapshot %d %s: callable %v, trace %v", got.Snapshots[i].Month, h.ID, h.Callable, h.Trace)
			}
			h.Callable, h.Trace = false, nil
		}
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatal("hooks that never act moved the projection")
	}
}
