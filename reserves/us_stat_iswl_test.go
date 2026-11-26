package reserves

// UC2a: interest-sensitive whole life under Model 585 as fixed premium
// universal life (us_stat_iswl.go): §5A with r = 1 and the scheduled
// premium as the guaranteed maturity premium, §5B year by year, limited
// pay, paid up, the increased sum assured, and the VM-20 All Other route.
// The expected values are §5A and §5B typed a second time (handISWL), the
// life engine's CRVM and net level reserves, and Appendix A L1 and L2.

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// iswlContractFile writes ISWL contract terms over the ISWL fixture's: the
// guaranteed cost of insurance the table (per 1,000: scalar 1,000), the
// guaranteed rate i, the premium load, policy fee and share of the fund;
// the excess interest left in the fund.
func iswlContractFile(t *testing.T, table string, i, load, fee, pct float64) string {
	t.Helper()
	body := fmt.Sprintf(`format_version: 2
extends: %s
basis_name: iswl_reserve_test
interest_sensitive_whole_life:
  guaranteed_rate: %v
  coi: {table: %s, scalar: 1000}
  premium_load_by_policy_year: [%v]
  policy_fee_monthly: %v
  pct_of_fund_annual: %v
  increase: credited_to_fund
`, mustAbs(t, "../testdata/liability_assumptions_iswl.yaml"), i, mustAbs(t, table), load, fee, pct)
	p := filepath.Join(t.TempDir(), "iswl.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// iswlPoint is an ISWL record: male, issue age x, face, annual premium prem
// for pay years (single: a single premium), its fund and increased sum
// assured at the valuation date.
func iswlPoint(t *testing.T, x int, face float64, mode projection.PremiumMode, pay int, prem, fund, inc float64) projection.ModelPoint {
	mp := projection.ModelPoint{ID: "iswl", PlanCode: "ISWL1", Sex: assumptions.Male, IssueAge: x, IssueDate: date(t, "2016-04-01"),
		Face: face, PolicyCount: 1, PremiumMode: mode, PayYears: pay, ModalPremium: prem}
	mp.AccountValue.Value = fund
	mp.ISWL.IncreasedFace = inc
	mp.Participating.PUAFace = inc
	return mp
}

// iswlCase sets mp up on a one-band basis (product iswl, the table at rate
// on method, with the band's options opts) over the contract file.
func iswlCase(t *testing.T, contract, table, rate, method, opts string, mp projection.ModelPoint, claims float64, crvm bool) (*iswlValuation, *usStatPolicyBasis) {
	t.Helper()
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductISWL, table, rate, method, opts))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductISWL, &mp)
	if err != nil {
		t.Fatal(err)
	}
	if pb.pricing, err = assumptions.LoadBasis(contract); err != nil {
		t.Fatal(err)
	}
	v, err := newISWLValuation(&projection.Summary{ModelPoint: mp}, pb, pb.valuationRate, claims, crvm)
	if err != nil {
		t.Fatal(err)
	}
	return v, pb
}

// handISWL is §5A and §5B for a fixed premium policy typed a second time,
// annually: the valuation table's q from issue to its end, rate i, every
// death benefit × c; the scheduled premiums prem (index k from 0) over the
// premium-paying period, its length; the guaranteed fund rolled on the
// guaranteed q gq, rate gi, load, annual fee and share of the fund pct
// (the premium and charges at the start of the year, the cost of insurance
// on the face less the fund at the year end discounted a year, none once
// the fund covers the face).
type handISWL struct {
	n, m             int
	face, i, c       float64
	q, gq, prem      []float64
	gi, load, fee    float64
	pct              float64
	f                []float64
	pvfb0, a0, E, VN float64
}

func newHandISWL(face float64, q []float64, i, c float64, prem []float64, gq []float64, gi, load, fee, pct float64, tbl *assumptions.SelectUltimateTable, x int, crvm bool) *handISWL {
	h := &handISWL{n: len(q), m: len(prem), face: face, i: i, c: c, q: q, gq: gq, prem: prem, gi: gi, load: load, fee: fee, pct: pct}
	h.f = make([]float64, h.n+1)
	for k := range h.n {
		h.f[k+1] = h.roll(h.f[k], k)
	}
	h.pvfb0, h.a0 = h.benefits(0, 0), h.ann(0)
	if crvm && h.m >= 2 {
		v := 1 / (1 + i)
		alpha := math.Max(face, h.f[1]) * v * q[0] * c
		beta := (h.pvfb0 - alpha) / (h.a0 - 1)
		A19, a19, p, d := 0.0, 0.0, 1.0, 1.0
		for k := 0; x+1+k <= tbl.LastAge(); k++ {
			qk := tbl.Qx(x+1, k+1)
			if k < 19 {
				a19 += p * d
			}
			A19 += p * qk * d * v * c
			p *= 1 - qk
			d *= v
		}
		h.E = math.Max(math.Min(beta, face*A19/a19)-alpha, 0)
	}
	h.VN = (h.pvfb0 + h.E) / h.a0
	return h
}

func (h *handISWL) premium(k int) float64 {
	if k < h.m {
		return h.prem[k]
	}
	return 0
}

func (h *handISWL) roll(a0 float64, k int) float64 {
	a := a0 + h.premium(k)*(1-h.load) - h.fee
	a -= h.pct * math.Max(a, 0)
	if h.gq[k] >= 1 || a*(1+h.gi) >= h.face {
		return a * (1 + h.gi)
	}
	return (a - h.gq[k]*(h.face/(1+h.gi)-a)/(1-h.gq[k])) * (1 + h.gi)
}

// benefits is the PV at t of max(face, the fund at the year end) at each
// death, from fund s at t with the scheduled premiums paid, and the fund to
// the survivors at the table's end.
func (h *handISWL) benefits(t int, s float64) float64 {
	v := 1 / (1 + h.i)
	pv, p, d := 0.0, 1.0, 1.0
	for k := t; k < h.n; k++ {
		s = h.roll(s, k)
		d *= v
		pv += p * h.q[k] * d * math.Max(h.face, s) * h.c
		p *= 1 - h.q[k]
	}
	return pv + p*d*s
}

// weighted is the PV at t of w(k) paid at the start of each premium year k.
func (h *handISWL) weighted(t int, w func(k int) float64) float64 {
	v, s, p := 1/(1+h.i), 0.0, 1.0
	for k := t; k < h.m; k++ {
		s += p * w(k)
		p *= (1 - h.q[k]) * v
	}
	return s
}

func (h *handISWL) ann(t int) float64 { return h.weighted(t, func(int) float64 { return 1 }) }

// paidUp is the PV at t of 1 paid at death (× c) or at the table's end.
func (h *handISWL) paidUp(t int) float64 {
	v := 1 / (1 + h.i)
	pv, p, d := 0.0, 1.0, 1.0
	for k := t; k < h.n; k++ {
		d *= v
		pv += p * h.q[k] * d * h.c
		p *= 1 - h.q[k]
	}
	return pv + p*d
}

// reserve is §5A with r = 1 at anniversary t on fund s and increased sum
// assured inc: A − VNP ä_t, A from max(s, f_t) plus inc's paid-up value;
// not below §5B's A − the PV of min(VNP, each remaining premium) where a
// remaining premium is below VNP; not below 0.
func (h *handISWL) reserve(t int, s, inc float64) (regular, held float64) {
	if t >= h.n {
		return 0, 0
	}
	A := h.benefits(t, math.Max(s, h.f[t])) + inc*h.paidUp(t)
	regular = A - h.VN*h.ann(t)
	held = regular
	for k := t; k < h.m; k++ {
		if h.prem[k] < h.VN {
			held = math.Max(held, A-h.weighted(t, func(k int) float64 { return math.Min(h.VN, h.prem[k]) }))
			break
		}
	}
	return regular, math.Max(held, 0)
}

// cso80Q is the 1980 CSO's q by policy year from issue age x to its end.
func cso80Q(t *testing.T, x int) ([]float64, *assumptions.SelectUltimateTable) {
	t.Helper()
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := tbl.For("", assumptions.TableKey{Sex: assumptions.Male})
	if err != nil {
		t.Fatal(err)
	}
	q := make([]float64, blk.LastAge()+1-x)
	for y := range q {
		q[y] = blk.Qx(x, y+1)
	}
	return q, blk
}

// §4.1: on its guaranteed scale, with guarantees equal to the valuation
// basis and no loads, the policy whose scheduled premium is the net level
// premium has the CRVM whole life reserve of the life method (Appendix A
// L2) as §5A's reserve, and §5B then holds the net level reserve (L1): the
// scheduled premium is below the CRVM valuation net premium.
func TestISWLClosedFormCRVM(t *testing.T) {
	const x, face, i = 45, 1000.0, 0.045
	q, tbl := cso80Q(t, x)
	n := len(q)
	// The net level premium typed: P = A_x / ä_x on the table at i.
	v, A, a, p, d := 1/(1+i), 0.0, 0.0, 1.0, 1.0
	for _, qk := range q {
		a += p * d
		d *= v
		A += p * qk * d * face
		p *= 1 - qk
	}
	P := A / a
	check(t, "net level premium (L1)", P, 19.204775, tol6)
	contract := iswlContractFile(t, iswlCOITable(t, tbl, 1), i, 0, 0, 0)
	mp := iswlPoint(t, x, face, projection.Annual, n, P, 0, 0)
	iv, _ := iswlCase(t, contract, cso80, "0.045", "crvm", "", mp, 1, true)
	h := newHandISWL(face, q, i, 1, repeatP(P, n), q, i, 0, 0, 0, tbl, x, true)
	crvm := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated", wl45(55, 0))
	nl := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "net_level", "timing: terminal_interpolated", wl45(55, 0))
	l2 := map[int]float64{2: 16.049698, 3: 32.509234, 5: 66.664980, 10: 158.347279, 20: 360.815548}
	l1 := map[int]float64{1: 15.411888, 5: 81.049435, 10: 171.318737, 20: 370.666588}
	u := iv.u
	if !u.fixed || u.gmp != P {
		t.Fatalf("guaranteed maturity premium %v (fixed %v), want the scheduled %v", u.gmp, u.fixed, P)
	}
	check(t, "valuation net premium", u.vnp, h.VN, 1e-9)
	check(t, "allowance (L2)", u.ea, 15.653133, tol6)
	for tt := 0; tt < n; tt++ {
		reg, held := h.reserve(tt, h.f[tt], 0)
		got := u.reserve(tt, u.gmf[tt])
		check(t, fmt.Sprintf("t=%d guaranteed maturity fund (the net level reserve)", tt), u.gmf[tt], nl.lv.formulaV[tt], 1e-9*math.Max(1, nl.lv.formulaV[tt]))
		check(t, fmt.Sprintf("t=%d §5A reserve, typed", tt), got.regular, reg, 1e-9)
		check(t, fmt.Sprintf("t=%d §5A reserve, the life method's CRVM (held at 0)", tt), math.Max(got.regular, 0), crvm.v[12*tt], 1e-8)
		check(t, fmt.Sprintf("t=%d held, typed", tt), iv.at(tt, u.gmf[tt], 0), held, 1e-9)
		check(t, fmt.Sprintf("t=%d held, the life method's net level", tt), iv.at(tt, u.gmf[tt], 0), nl.v[12*tt], 1e-8)
		if w, ok := l2[tt]; ok {
			check(t, fmt.Sprintf("L2 V(%d)", tt), got.regular, w, tol6)
		}
		if w, ok := l1[tt]; ok {
			check(t, fmt.Sprintf("L1 V(%d)", tt), iv.at(tt, u.gmf[tt], 0), w, tol6)
		}
	}
}

// repeatP is p repeated n times.
func repeatP(p float64, n int) []float64 {
	out := make([]float64, n)
	for k := range out {
		out[k] = p
	}
	return out
}

// iswlCOITable writes test COI rates for the contract's 1,000 scalar.
func iswlCOITable(t *testing.T, tbl *assumptions.SelectUltimateTable, scale float64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "coi.csv")
	var body strings.Builder
	body.WriteString("# actuarigo table: 1\n# units: per 1,000\nsex,attained_age,rate\n")
	for age := 0; age <= tbl.LastAge(); age++ {
		rate := scale * tbl.Qx(age, 1)
		fmt.Fprintf(&body, "M,%d,%.17g\nF,%d,%.17g\n", age, rate, age, rate)
	}
	if err := os.WriteFile(path, []byte(body.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// iswlLoaded is the tests' contract: guaranteed cost of insurance at 90% of
// the 1980 CSO, 3% guaranteed, a 5% load, a 36 annual fee and 0.1% of the
// fund, valued on the 1980 CSO at 4.5%.
func iswlLoaded(t *testing.T, x int) (string, []float64, []float64, *assumptions.SelectUltimateTable) {
	t.Helper()
	q, tbl := cso80Q(t, x)
	gq := make([]float64, len(q))
	for k := range gq { // the table as written
		gq[k] = math.Min(0.9*tbl.Qx(x+k, 1), 1)
	}
	return iswlContractFile(t, iswlCOITable(t, tbl, 0.9), 0.03, 0.05, 3, 0.001), q, gq, tbl
}

// §4.2: the funding ratio stays 1: a fund above the guaranteed maturity
// fund raises the reserve by the PV of the excess's benefits, one below it
// leaves the reserve where the guaranteed maturity fund puts it.
func TestISWLFundingRatioOne(t *testing.T) {
	const x, face = 40, 100000.0
	contract, q, gq, tbl := iswlLoaded(t, x)
	mp := iswlPoint(t, x, face, projection.Annual, 81, 3000, 0, 0)
	iv, _ := iswlCase(t, contract, cso80, "0.045", "crvm", "", mp, 1, true)
	h := newHandISWL(face, q, 0.045, 1, repeatP(3000, len(q)), gq, 0.03, 0.05, 36, 0.001, tbl, x, true)
	for _, tt := range []int{1, 5, 10, 25, 40} {
		g := iv.u.gmf[tt]
		if !(g > 0) {
			t.Fatalf("t=%d: guaranteed maturity fund %v", tt, g)
		}
		check(t, fmt.Sprintf("t=%d guaranteed maturity fund", tt), g, h.f[tt], 1e-7*math.Max(1, g))
		at := iv.at(tt, g, 0)
		_, want := h.reserve(tt, g, 0)
		check(t, fmt.Sprintf("t=%d reserve", tt), at, want, 1e-7)
		if r := iv.u.reserve(tt, 0.5*g); r.r != 1 {
			t.Errorf("t=%d: funding ratio %v below the guaranteed fund, want 1", tt, r.r)
		}
		if lower := iv.at(tt, 0.5*g, 0); lower != at {
			t.Errorf("t=%d: fund at half the guaranteed fund gives %v, want the guaranteed fund's %v", tt, lower, at)
		}
		higher := iv.at(tt, 1.2*g, 0)
		_, want = h.reserve(tt, 1.2*g, 0)
		check(t, fmt.Sprintf("t=%d reserve above the guaranteed fund", tt), higher, want, 1e-7)
		if !(higher > at) {
			t.Errorf("t=%d: fund above the guaranteed fund gives %v, not above %v", tt, higher, at)
		}
	}
}

// §4.3: §5B year by year: a scheduled premium below the valuation net
// premium in the first ten years (and above it after) raises the reserve
// at the anniversaries before those years end, and leaves it at §5A's
// from the tenth anniversary.
func TestISWLAlternativeMinimumByYear(t *testing.T) {
	const x, face = 40, 100000.0
	contract, q, gq, tbl := iswlLoaded(t, x)
	mp := iswlPoint(t, x, face, projection.Annual, 81, 0, 0, 0)
	level, _ := iswlCase(t, contract, cso80, "0.045", "crvm", "", iswlPoint(t, x, face, projection.Annual, 81, 1800, 0, 0), 1, true)
	vnp := level.u.vnp
	prem := make([]float64, len(q))
	for k := range prem {
		prem[k] = 1.3 * vnp
		if k < 10 {
			prem[k] = 0.6 * vnp
		}
	}
	mp.ModalPremium = prem[0]
	mp.PremiumByPolicyYear = assumptions.RepeatingVector{prem[0], prem[0], prem[0], prem[0], prem[0], prem[0], prem[0], prem[0], prem[0], prem[0], prem[10]}
	iv, _ := iswlCase(t, contract, cso80, "0.045", "crvm", "", mp, 1, true)
	h := newHandISWL(face, q, 0.045, 1, prem, gq, 0.03, 0.05, 36, 0.001, tbl, x, true)
	check(t, "valuation net premium", iv.u.vnp, h.VN, 1e-7)
	for tt := 0; tt < 30; tt++ {
		g := iv.u.gmf[tt]
		r := iv.u.reserve(tt, g)
		reg, held := h.reserve(tt, g, 0)
		check(t, fmt.Sprintf("t=%d §5A", tt), r.regular, reg, 1e-6)
		check(t, fmt.Sprintf("t=%d held", tt), iv.at(tt, g, 0), held, 1e-6)
		switch {
		case tt < 10 && !(r.alt > r.regular):
			t.Errorf("t=%d: §5B's minimum %v not above §5A's %v in the years the premium is short", tt, r.alt, r.regular)
		case tt >= 10 && !math.IsNaN(r.alt):
			t.Errorf("t=%d: §5B's minimum %v applies after the short years", tt, r.alt)
		}
	}
}

// §4.4: a limited-pay record (20 premiums), a paid-up one (10 premiums,
// valued past them) and a single premium: the annuities run over the
// premium-paying period, and once it is over the reserve is the PV of the
// benefits; the increased sum assured is in it at its paid-up value.
func TestISWLLimitedPayAndPaidUp(t *testing.T) {
	const x, face = 45, 100000.0
	contract, q, gq, tbl := iswlLoaded(t, x)
	for _, c := range []struct {
		name string
		mode projection.PremiumMode
		pay  int
		prem float64
		inc  float64
		at   []int
	}{
		{"20 pay", projection.Annual, 20, 3200, 0, []int{1, 5, 19, 20, 30}},
		{"10 pay, paid up", projection.Annual, 10, 5500, 2500, []int{10, 11, 20, 40}},
		{"single premium", projection.Single, 1, 42000, 1000, []int{0, 1, 10, 30}},
	} {
		t.Run(c.name, func(t *testing.T) {
			mp := iswlPoint(t, x, face, c.mode, c.pay, c.prem, 0, c.inc)
			iv, _ := iswlCase(t, contract, cso80, "0.045", "crvm", "", mp, 1, true)
			h := newHandISWL(face, q, 0.045, 1, repeatP(c.prem, c.pay), gq, 0.03, 0.05, 36, 0.001, tbl, x, true)
			if got := iv.u.payEnd(); got != c.pay {
				t.Fatalf("premium-paying period %d, want %d", got, c.pay)
			}
			check(t, "allowance", iv.u.ea, h.E, 1e-7)
			if c.pay == 1 && iv.u.ea != 0 {
				t.Errorf("single premium allowance %v, want none", iv.u.ea)
			}
			for _, tt := range c.at {
				g := iv.u.gmf[tt]
				for _, s := range []float64{g, 1.1 * g} {
					_, want := h.reserve(tt, s, c.inc)
					check(t, fmt.Sprintf("t=%d fund %.2f", tt, s), iv.at(tt, s, c.inc), want, 1e-6)
				}
				if tt >= c.pay {
					r := iv.u.reserve(tt, g)
					check(t, fmt.Sprintf("t=%d paid up: the PV of benefits", tt), r.regular, r.a, 1e-9)
				}
				if c.inc > 0 {
					check(t, fmt.Sprintf("t=%d increased sum assured", tt), iv.at(tt, 3*g, c.inc)-iv.at(tt, 3*g, 0), c.inc*h.paidUp(tt), 1e-6)
				}
			}
		})
	}
}

// The VM-20 All Other route (§2): the legacy reserve on the band's table
// at its rate with every death benefit × i/δ, the policy value split into
// the fund and the increased sum assured's cash value at the valuation
// date's increased sum assured; the DET premiums the valuation net premium
// over the premium-paying period and the scheduled premium.
func TestISWLVM20Route(t *testing.T) {
	const x, face, i = 45, 100000.0, 0.045
	contract, q, gq, tbl := iswlLoaded(t, x)
	mp := iswlPoint(t, x, face, projection.Annual, 20, 3200, 0, 2000)
	c := i / math.Log(1+i)
	iv, pb := iswlCase(t, contract, cso80, "0.045", "vm20_npr", "", mp, c, true)
	h := newHandISWL(face, q, i, c, repeatP(3200, 20), gq, 0.03, 0.05, 36, 0.001, tbl, x, true)
	if m := recordBandMethod(projection.ProductISWL, pb.band, &projection.Summary{ModelPoint: mp}); m == nil || !strings.Contains(m.label(pb), "VM-20 NPR, All Other (Model 585 fixed premium") || !strings.Contains(m.label(pb), "unvetted") {
		t.Fatalf("VM-20 band's method %T", m)
	}
	pb.pricing, _ = assumptions.LoadBasis(contract)
	f, err := usStatISWL{}.vm20Fund(&projection.Summary{ModelPoint: mp}, pb, i, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []int{0, 3, 19, 25} {
		g := iv.u.gmf[tt]
		_, want := h.reserve(tt, g, 2000)
		check(t, fmt.Sprintf("t=%d legacy reserve × i/δ", tt), iv.at(tt, g, 2000), want, 1e-6)
		pv := g + 2000*iv.cvAt[tt]
		check(t, fmt.Sprintf("t=%d on the route's policy value", tt), f.reserve(tt, pv), want, 1e-6)
	}
	for y := 1; y <= 25; y++ {
		wantNet, wantGross := 0.0, 0.0
		if y <= 20 {
			wantNet, wantGross = h.VN, 3200
		}
		if y == 1 {
			wantNet -= h.E
		}
		check(t, fmt.Sprintf("DET net premium %d", y), f.net[y], wantNet, 1e-7)
		check(t, fmt.Sprintf("DET gross premium %d", y), f.gross[y], wantGross, 0)
	}
}

// §3: the records the method does not value are refused, each a Refusal
// (a record not valued), on the legacy method and on the VM-20 route.
func TestISWLRefusals(t *testing.T) {
	w := &assumptions.PolicyISWL{COITable: &assumptions.SelectUltimateTable{}}
	mp := &projection.ModelPoint{ID: "r"}
	if err := iswlRefusal(mp, w); err != nil {
		t.Errorf("level death benefit refused: %v", err)
	}
	mp.UniversalLife.DBOption = projection.DBIncreasing
	if err := iswlRefusal(mp, w); err != nil {
		t.Errorf("specified amount plus fund refused: %v", err)
	}
	mp.UniversalLife.DBOption = projection.DBReturnOfPremium
	for name, err := range map[string]error{
		"option C":      iswlRefusal(mp, w),
		"no COI table":  iswlRefusal(&projection.ModelPoint{ID: "r"}, &assumptions.PolicyISWL{}),
		"legacy method": usStatISWL{}.recordRefusal(mp, &assumptions.PolicyBasis{ISWL: w}, nil),
		"VM-20 route":   usStatVM20Fund{legacy: usStatISWL{}}.recordRefusal(mp, &assumptions.PolicyBasis{ISWL: w}, nil),
		"route's method": func() error {
			f, _ := vm20FundOf(projection.ProductISWL)
			return f.recordRefusal(mp, &assumptions.PolicyBasis{ISWL: w}, nil)
		}(),
	} {
		var r *Refusal
		if !errors.As(err, &r) || r.Method != iswlMethod {
			t.Errorf("%s: %v, want a refusal of the method", name, err)
			continue
		}
		for _, word := range []string{"_", "UC2a", ".go", ".yaml"} {
			if strings.Contains(r.Feature+r.Error(), word) {
				t.Errorf("%s: the refusal names %q: %q / %q", name, word, r.Feature, r.Error())
			}
		}
	}
	// Universal life's route keeps no refusal of its own there.
	if err := (usStatVM20Fund{legacy: usStatUL{}}).recordRefusal(mp, &assumptions.PolicyBasis{}, nil); err != nil {
		t.Errorf("universal life on the route: %v", err)
	}
}

// Through the engine: the method holds, at each month-end, the
// anniversaries' reserves on the projection's fund and increased sum
// assured, interpolated, for the policies in force; the label and the run
// log carry the unvetted note.
func TestISWLThroughTheEngine(t *testing.T) {
	const x, face = 45, 100000.0
	contract, q, gq, tbl := iswlLoaded(t, x)
	exp, err := assumptions.LoadBasis(contract)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: "+lifeBasisFile(t, projection.ProductISWL, cso80, "0.045", "crvm", "")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.CheckLine(projection.ProductISWL, true); err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(rb.ForProduct(projection.ProductISWL).Notes(projection.ProductISWL), "\n")
	if !strings.Contains(notes, yamlx.UnvettedNote) || !strings.Contains(notes, "Structural changes are not reflected") {
		t.Errorf("run log notes %q", notes)
	}
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductISWL, HorizonMonths: 12 * 30, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductISWL).ForLineAssumptions(exp))
	mp := iswlPoint(t, x, face, projection.Annual, 20, 3200, 25000, 1500)
	mp.Participating.PUAFace = 0
	mp.PolicyCount = 10
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Summary.ReserveMethod, "Model 585 fixed premium") || !strings.Contains(r.Summary.ReserveMethod, "unvetted") {
		t.Errorf("reserve_method %q", r.Summary.ReserveMethod)
	}
	h := newHandISWL(face, q, 0.045, 1, repeatP(3200, 20), gq, 0.03, 0.05, 36, 0.001, tbl, x, true)
	cf := &r.Flows
	at := func(k int, fund, inc float64) float64 {
		t0, s := k/12, float64(k%12)/12
		_, r0 := h.reserve(t0, fund, inc)
		if s == 0 {
			return r0
		}
		_, r1 := h.reserve(t0+1, fund, inc)
		return (1-s)*r0 + s*r1
	}
	start := r.ModelPoint.DurationMonths
	for tt := 0; tt < len(cf.Reserves); tt++ {
		stay := inForceAtEnd(cf, tt)
		if !(stay > 0) {
			continue
		}
		fund := cf.ISWL.Fund[tt] / stay
		inc := cf.Par.PUAFace[tt]/cf.InForce[tt] + cf.Par.PUAPurchased[tt]/stay
		check(t, fmt.Sprintf("month %d reserve", tt+1), cf.Reserves[tt]/stay, at(start+tt+1, fund, inc), 1e-6)
	}
	// At the valuation date: the fund the record's, its increased sum
	// assured valued paid up.
	check(t, "opening reserve", r.Summary.OpeningReserve/mp.PolicyCount, at(start, 25000, 1500), 1e-6)
}
