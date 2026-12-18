package assets

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// An external asset whose cash flows split principal into scheduled and
// prepaid rolls: its rolled cash flow file keeps the split, and the rolled
// files reload and project on as the base run, prepayment included.
func TestRolledExternalPrincipalSplit(t *testing.T) {
	bond := b1(t).Bonds[0]
	ext := fmt.Sprintf("asset_id,par,book_value,market_value,accrued_interest\nX1,1000000,980000,990000,%v\n", bond.AccruedInterest())
	c, err := (filesFixture{external: ext, flows: splitFlows(&bond), flowFields: splitFields}).load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	const months, m = 70, 12
	opts := Options{ValuationDate: c.ValuationDate, Months: months, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{m}}
	base, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	files, err := RolledHoldings(base, m)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.Name), f.Body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ef, el, cf, cl := RolledExternalFiles(m)
	class := filepath.Join(dir, "class.yaml")
	port := filepath.Join(dir, "portfolio.yaml")
	if err := os.WriteFile(class, []byte("investment_expense: 0.001\ndefaults: {rate: 0}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(port, []byte("defaults: {method: haircut}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sn := base.Snapshots[0]
	val := monthEnd(sn.val, m)
	spec := PortfolioSpec{Name: "files", Assumptions: port, Classes: []ClassSpec{{Name: "external", Assumptions: class,
		Holdings:  FileRef{File: filepath.Join(dir, ef), Layout: filepath.Join(dir, el)},
		Cashflows: []FileRef{{File: filepath.Join(dir, cf), Layout: filepath.Join(dir, cl)}}}}}
	rc, err := LoadPool(PoolSpec{Source: filepath.Join(dir, "projection.yaml"), ValuationDate: val, Portfolios: []PortfolioSpec{spec}},
		LoadOptions{InterestRates: tradingRates(t).Shift(m)})
	if err != nil {
		t.Fatalf("the rolled files do not load: %v", err)
	}
	if !rc.Bonds[0].ext.HasPrepayment {
		t.Fatal("the rolled cash flows lost the principal split")
	}
	o := opts
	o.ValuationDate, o.Months, o.OpeningCash, o.SnapshotMonths = val, months-m, sn.Cash, nil
	got, err := Project(rc, o)
	if err != nil {
		t.Fatal(err)
	}
	if d := resultsFrom(base, got, m, 1e-9); d != "" {
		t.Error(d)
	}
}
