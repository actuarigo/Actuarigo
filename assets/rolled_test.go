package assets

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// TestWriteHoldings: month t's holdings written by WriteHoldings read back
// through their layout as the holdings were at t (par, values, coupon,
// frequency, maturity, rating), and the cash row holds the cash.
func TestWriteHoldings(t *testing.T) {
	c, err := loadTrading("")
	if err != nil {
		t.Fatal(err)
	}
	const m = 12
	opts := Options{ValuationDate: c.ValuationDate, Months: 120, LiabilityCashFlow: make([]float64, 120), OpeningCash: 1e6, SnapshotMonths: []int{m}, MarketValues: true}
	// The fixture holds a floater: written as a floater, its coupon the
	// period's in progress (VB01_4d).
	r, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	fdir := t.TempDir()
	if err := WriteHoldings(r, m, fdir); err != nil {
		t.Fatalf("floater: %v", err)
	}
	if hf, _, _ := RolledHoldingsFiles(m); !strings.Contains(string(must(os.ReadFile(filepath.Join(fdir, hf)))), ",float,") {
		t.Error("the floater is not written as a floater")
	}
	fixed := *c
	fixed.Bonds = nil
	for _, b := range c.Bonds {
		if !b.Floating {
			fixed.Bonds = append(fixed.Bonds, b)
		}
	}
	if r, err = Project(&fixed, opts); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := WriteHoldings(r, m, dir); err != nil {
		t.Fatal(err)
	}
	hf, lf, cf := RolledHoldingsFiles(m)
	l, err := LoadLayout(filepath.Join(dir, lf))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, hf))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	bonds, _, err := ReadBondHoldings(f, l, nil)
	if err != nil {
		t.Fatal(err)
	}
	sn := r.Snapshots[0]
	if len(bonds) != len(sn.Holdings) || len(bonds) == 0 {
		t.Fatalf("%d bonds read, %d held", len(bonds), len(sn.Holdings))
	}
	for i, b := range bonds {
		h := sn.Holdings[i]
		if b.ID != h.ID || b.Par != h.Par || b.BookValue != h.BookValue || b.MarketValue != h.MarketValue || b.CouponRate != h.CouponRate ||
			(h.CouponRate != 0 && b.Frequency != h.Frequency) || !b.Maturity.Equal(h.Maturity) || b.Rating != h.Rating {
			t.Errorf("%s: read %+v, held %+v", h.ID, b, h)
		}
	}
	cash, err := os.ReadFile(filepath.Join(dir, cf))
	if err != nil {
		t.Fatal(err)
	}
	if want := "cash\n" + strings.TrimSpace(formatNum(sn.Cash)) + "\n"; string(cash) != want {
		t.Errorf("cash file %q, want %q", cash, want)
	}

	// An external asset rolls (VB01_13c; the identity is the runner's
	// TestRollSnapshotHoldings), but one with no cash flows in the snapshot
	// is refused.
	r.Snapshots[0].Holdings = append(r.Snapshots[0].Holdings, HoldingRow{ID: "EXT1", Source: SourceExternal, MarketValue: 1})
	if err := WriteHoldings(r, m, t.TempDir()); err == nil || !strings.Contains(err.Error(), "external asset EXT1 has no cash flows in the snapshot") {
		t.Errorf("external: %v", err)
	}
}

// must is v, failing on err (a test's file read).
func must(v []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return v
}

// rollTrip is the rolled snapshot's round trip (AM4a): base's holdings at
// month m (its snapshot m, projected with opts) written by WriteHoldings,
// read back as a one-portfolio pool named name on the assumptions file, at
// the valuation date + m on rates seen from m, and projected over the
// months left on scenario sc with the same liability cash flows and
// strategy: every
// monthly series of the result from month m on as base's, to tol
// relative (an absolute floor of tol). It returns the rolled projection.
func rollTrip(t *testing.T, base *Result, opts Options, m int, name, assumptions string, rates *scenarios.InterestRates, sc int, tol float64) *Result {
	t.Helper()
	dir := t.TempDir()
	if err := WriteHoldings(base, m, dir); err != nil {
		t.Fatalf("t=%d: %v", m, err)
	}
	var sn *Snapshot
	for i := range base.Snapshots {
		if base.Snapshots[i].Month == m {
			sn = &base.Snapshots[i]
		}
	}
	val := monthEnd(sn.val, m)
	hf, lf, _ := RolledHoldingsFiles(m)
	var refs []FileRef
	if body := must(os.ReadFile(filepath.Join(dir, hf))); strings.Count(string(body), "\n") > 1 {
		refs = append(refs, FileRef{File: filepath.Join(dir, hf), Layout: filepath.Join(dir, lf)})
	}
	for _, f := range RolledRecordFiles(m) {
		if _, err := os.Stat(filepath.Join(dir, f.File)); err == nil {
			refs = append(refs, FileRef{File: filepath.Join(dir, f.File), Layout: filepath.Join(dir, f.Layout)})
		}
	}
	if len(refs) == 0 {
		t.Fatalf("t=%d: nothing rolled", m)
	}
	if rates != nil {
		rates = rates.Shift(m)
	}
	c, err := LoadPool(PoolSpec{Source: filepath.Join(dir, "projection.yaml"), ValuationDate: val,
		Portfolios: []PortfolioSpec{oldSpec(oldPortfolio{Name: name, Holdings: refs, Assumptions: assumptions})}}, LoadOptions{InterestRates: rates})
	if err != nil {
		t.Fatalf("t=%d: the rolled holdings do not load: %v", m, err)
	}
	if c, err = c.ForScenario(sc); err != nil {
		t.Fatal(err)
	}
	o := opts
	o.ValuationDate, o.Months, o.OpeningCash, o.SnapshotMonths = val, opts.Months-m, sn.Cash, nil
	for _, u := range opts.SnapshotMonths {
		if u > m {
			o.SnapshotMonths = append(o.SnapshotMonths, u-m)
		}
	}
	if opts.LiabilityCashFlow != nil {
		o.LiabilityCashFlow = opts.LiabilityCashFlow[m:]
	}
	got, err := Project(c, o)
	if err != nil {
		t.Fatalf("t=%d: %v", m, err)
	}
	if d := resultsFrom(base, got, m, tol); d != "" {
		t.Errorf("t=%d: %s", m, d)
	}
	// Holding by holding at the later snapshots: par, book value, accrued
	// interest and market value.
	near := func(x, y float64) bool { return math.Abs(x-y) <= tol*math.Max(math.Max(math.Abs(x), math.Abs(y)), 1) }
	for _, gs := range got.Snapshots {
		var bs *Snapshot
		for i := range base.Snapshots {
			if base.Snapshots[i].Month == gs.Month+m {
				bs = &base.Snapshots[i]
			}
		}
		if len(bs.Holdings) != len(gs.Holdings) {
			t.Errorf("t=%d: month %d holds %d holdings, rolled %d", m, bs.Month, len(bs.Holdings), len(gs.Holdings))
			continue
		}
		for i, b := range bs.Holdings {
			g := gs.Holdings[i]
			if b.ID != g.ID || !near(b.Par, g.Par) || !near(b.BookValue, g.BookValue) || !near(b.AccruedInterest, g.AccruedInterest) || !near(b.MarketValue, g.MarketValue) {
				t.Errorf("t=%d: month %d %s: base par %v book %v accrued %v market %v, rolled %s par %v book %v accrued %v market %v", m, bs.Month,
					b.ID, b.Par, b.BookValue, b.AccruedInterest, b.MarketValue, g.ID, g.Par, g.BookValue, g.AccruedInterest, g.MarketValue)
			}
		}
	}
	return got
}

// resultsFrom compares every monthly series of base from month m on with
// got's, to tol relative with an absolute floor of tol: "" when they
// agree, else the first few differences. A series one has and the other
// not must be 0 in the one that has it.
func resultsFrom(base, got *Result, m int, tol float64) string {
	var diffs []string
	bv, gv := reflect.ValueOf(base).Elem(), reflect.ValueOf(got).Elem()
	for i := 0; i < bv.NumField(); i++ {
		name := bv.Type().Field(i).Name
		b, g := bv.Field(i), gv.Field(i)
		if b.Kind() != reflect.Slice || b.Type().Elem().Kind() != reflect.Float64 {
			continue
		}
		at := func(v reflect.Value, k int) float64 {
			if v.Len() == 0 {
				return 0
			}
			return v.Index(k).Float()
		}
		n := max(b.Len()-m, g.Len())
		if b.Len() > 0 && g.Len() > 0 && b.Len()-m != g.Len() {
			diffs = append(diffs, name+": months differ")
			continue
		}
		for k := 0; k < n; k++ {
			x, y := 0.0, at(g, k)
			if b.Len() > 0 {
				x = b.Index(m + k).Float()
			}
			if math.Abs(x-y) > tol*math.Max(math.Max(math.Abs(x), math.Abs(y)), 1) {
				diffs = append(diffs, name+"["+itoa(m+k)+"]: base "+formatNum(x)+", rolled "+formatNum(y))
				break
			}
		}
		if len(diffs) >= 6 {
			break
		}
	}
	return strings.Join(diffs, "; ")
}

func itoa(n int) string { return formatNum(float64(n)) }
