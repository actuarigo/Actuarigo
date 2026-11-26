package reserves

// UC1b: the VM-20 net premium reserve of universal life with no secondary
// guarantee (All Other, 3.B.6): Model 585 on the VM-20 table and the
// standard valuation rate, deaths × i/δ, no deficiency reserve, 3.D.2's
// floors (us_stat_vm20_fund.go), through the engine on the US1c fixture
// basis (testdata/us_stat/fixture_vm20_other_basis.yaml), with Model 585's
// §5A and §5B typed a second time.

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// ulNoSG is the UL fixture's assumptions with its guaranteed COI table and
// maximum charges, and no secondary guarantee.
const ulNoSG = "../testdata/liability_assumptions_ul_guaranteed.yaml"

// hand585 is Model 585's §5A and §5B typed a second time, annually: the
// guaranteed fund roll, the valuation table's q by policy year from issue
// (index 0 the first) to maturity, rate i, every death benefit × c, the
// CRVM allowance (the full preliminary term renewal net premium, capped at
// the 19-pay whole life premium at age x + 1 × the face, less year 1's
// death cost; a negative allowance taken as 0).
type hand585 struct {
	n          int
	face, i, c float64
	q          []float64
	roll       ul585Roll
	corridor   func(int) float64
	G          float64
	f          []float64
	pvfb0, a0  float64
	ea, vnp    float64
}

func newHand585(face float64, q []float64, i, c float64, roll ul585Roll, tbl *assumptions.SelectUltimateTable, x int, crvm bool, corridor ...func(int) float64) *hand585 {
	h := &hand585{n: len(q), face: face, i: i, c: c, q: q, roll: roll}
	if len(corridor) > 0 {
		h.corridor = corridor[0]
	}
	fund := func(G float64) []float64 {
		f := make([]float64, h.n+1)
		for t := range h.n {
			f[t+1] = roll(f[t], G, t)
		}
		return f
	}
	lo, hi := 0.0, face
	for range 200 { // the guaranteed maturity premium
		mid := (lo + hi) / 2
		if fund(mid)[h.n] < face {
			lo = mid
		} else {
			hi = mid
		}
	}
	h.G = (lo + hi) / 2
	h.f = fund(h.G)
	h.pvfb0, h.a0 = h.benefits(0, 0), h.ann(0)
	if crvm {
		v := 1 / (1 + i)
		B := h.deathBenefit(h.f[1], 0) * v * q[0] * c
		fpt := (h.pvfb0 - B) / (h.a0 - 1)
		// The 19-pay whole life net premium per unit at age x + 1, to the
		// table's end, deaths at the end of the year × c.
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
		h.ea = math.Max(math.Min(fpt, face*A19/a19)-B, 0)
	}
	h.vnp = (h.pvfb0 + h.ea) / h.a0
	return h
}

// deathBenefit applies the year-start factor to the year-end benefit fund.
func (h *hand585) deathBenefit(fund float64, year int) float64 {
	db := math.Max(h.face, fund)
	if h.corridor != nil {
		db = math.Max(db, h.corridor(year)*fund)
	}
	return db
}

// benefits is the PV of corridor-adjusted deaths and the maturity fund.
func (h *hand585) benefits(t int, s float64) float64 {
	v := 1 / (1 + h.i)
	pv, p, d := 0.0, 1.0, 1.0
	for k := t; k < h.n; k++ {
		s = h.roll(s, h.G, k)
		d *= v
		pv += p * h.q[k] * d * h.deathBenefit(s, k) * h.c
		p *= 1 - h.q[k]
	}
	return pv + p*d*s
}

func (h *hand585) ann(t int) float64 {
	v, s, p := 1/(1+h.i), 0.0, 1.0
	for k := t; k < h.n; k++ {
		s += p
		p *= (1 - h.q[k]) * v
	}
	return s
}

// reserve is §5A's reserve at anniversary t on policy value pv: r (A_t −
// PVFB_0 ä_t / ä_0) − r ea ä_t / ä_0, r = pv / f_t capped at 1, A_t from
// max(pv, f_t); not below §5B's r (A_t − G ä_t) where G is below the
// valuation net premium; not below 0; 0 from maturity.
func (h *hand585) reserve(t int, pv float64) float64 {
	if t >= h.n {
		return 0
	}
	r := 1.0
	if h.f[t] > 0 {
		r = math.Min(1, math.Max(pv, 0)/h.f[t])
	}
	A, at := h.benefits(t, math.Max(pv, h.f[t])), h.ann(t)
	res := r*(A-h.pvfb0*at/h.a0) - r*h.ea*at/h.a0
	if h.G < h.vnp {
		res = math.Max(res, r*(A-h.G*at))
	}
	return math.Max(res, 0)
}

// vm20ULSetUp runs mp (no secondary guarantee) through the engine on the
// fixture's VM-20 basis and gives the result, its policy basis, the band's
// q to maturity and table, the guaranteed roll, and the route's rate.
func vm20ULSetUp(t *testing.T, mp projection.ModelPoint) (projection.Result, *usStatPolicyBasis, []float64, *assumptions.SelectUltimateTable, ul585Roll, float64) {
	t.Helper()
	b, err := loadUSStatBasis(vm20OtherBasis)
	if err != nil {
		t.Fatal(err)
	}
	r, err := vm20ULRun(t, ulNoSG, vm20OtherBasis, mp)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductUL, &r.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	_, tbl, q, gb, err := ulContract(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	i, err := vm20AllOtherRate(&r.ModelPoint, pb)
	if err != nil {
		t.Fatal(err)
	}
	return r, pb, q, tbl, gb.roll, i
}

// 3.1: a level death benefit policy whose guarantees are the valuation
// basis itself (cost of insurance at the 2017 CSO rates, credited at the
// band's valuation rate, no loads or fees), funded exactly to its
// guaranteed maturity fund: before the immediate payment of claims and the
// expense allowance, Model 585's net level reserve at every anniversary is
// the guaranteed maturity fund, the fund typed here retrospectively.
func TestVM20AllOtherULClosedForm(t *testing.T) {
	_, _, q, _, _, i := vm20ULSetUp(t, vm20ULPoint(t, "cf", assumptions.Male, 45, "2021-03-01", 250000, 10, 50, 3000, 5000))
	face := 250000.0
	g := &ul585Guaranteed{q: q, i: i, f: face}
	u, err := newUL585IssueClaims(len(q), face, g.roll, q, i, 0, lifeAllowance(len(q), face, q, i, 0, false, false, 1), 1)
	if err != nil {
		t.Fatal(err)
	}
	// The fund in closed form: the net level reserve of an endowment at the
	// maturity age on the valuation basis, backward from F_n = face,
	// (F_t + P)(1 + i) = q face + (1 − q) F_{t+1}, P = A_{x:n} / ä_{x:n}
	// (in the table's last year, q = 1, the face is paid at death).
	n, v := len(q), 1/(1+i)
	A, a, p, d := 0.0, 0.0, 1.0, 1.0
	for _, qt := range q {
		a += p * d
		d *= v
		A += p * qt * d * face
		p *= 1 - qt
	}
	A += p * d * face
	P := A / a
	F := make([]float64, n+1)
	F[n] = face
	for tt := n - 1; tt >= 0; tt-- {
		F[tt] = (q[tt]*face+(1-q[tt])*F[tt+1])*v - P
	}
	if math.Abs(F[0]) > 1e-6 {
		t.Fatalf("typed fund at issue %v", F[0])
	}
	if math.Abs(u.gmp-P) > 1e-6 {
		t.Errorf("guaranteed maturity premium %.9f, the endowment premium %.9f", u.gmp, P)
	}
	// The engine's fund is rolled forward from its solved premium, which
	// amplifies the solve's tolerance by (1 + i) / (1 − q) a year: it is
	// compared with the closed form to age 110 (UC1b report: from about
	// age 114 it drifts, 3% at age 120). The reserve identity holds at
	// every anniversary, on the closed form's fund and on the engine's.
	tol := func(x float64) float64 { return math.Max(1e-6*face/1000, 1e-9*math.Abs(x)) }
	for tt := 0; tt < n; tt++ {
		if d := math.Abs(u.gmf[tt] - F[tt]); 45+tt <= 110 && d > math.Max(1e-6*face/1000, 1e-8*F[tt]) {
			t.Errorf("anniversary %d (age %d): guaranteed maturity fund %.6f, closed form %.6f", tt, 45+tt, u.gmf[tt], F[tt])
		}
		if got := u.reserve(tt, F[tt]); math.Abs(got.regular-F[tt]) > tol(F[tt]) || got.r != 1 && F[tt] >= u.gmf[tt] {
			t.Errorf("anniversary %d: net level reserve %.6f on the closed form's fund %.6f", tt, got.regular, F[tt])
		}
		if got := u.reserve(tt, u.gmf[tt]); math.Abs(got.regular-u.gmf[tt]) > tol(u.gmf[tt]) {
			t.Errorf("anniversary %d: net level reserve %.6f, the guaranteed maturity fund %.6f", tt, got.regular, u.gmf[tt])
		}
	}
}

// 3.2: three records (underfunded, exactly funded, overfunded) by policy
// year: the route's anniversary reserve is §5A and §5B typed a second time
// on the VM-20 table at the standard valuation rate with deaths × i/δ; on
// a legacy CRVM band with the same table and rate it is the legacy Model
// 585 reserve exactly, and the two differ only by the death timing (no
// deficiency reserve on either for a policy with no guarantee).
func TestVM20AllOtherULHandBuilt(t *testing.T) {
	r, pb, q, tbl, roll, i := vm20ULSetUp(t, vm20ULPoint(t, "hb", assumptions.Female, 50, "2022-06-01", 200000, 15, 50, 2400, 3800))
	mp := &r.ModelPoint
	if !strings.Contains(r.Summary.ReserveMethod, "VM-20 NPR, All Other (Model 585") || !strings.Contains(r.Summary.ReserveMethod, "unvetted") {
		t.Errorf("reserve_method %q", r.Summary.ReserveMethod)
	}
	ia, ib, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
	if err != nil {
		t.Fatal(err)
	}
	if i != ia || i == ib {
		t.Errorf("rate %v: want the standard valuation law's %v (3.C.2.b's %v not used)", i, ia, ib)
	}
	c := i / math.Log(1+i)
	h := newHand585(mp.Face, q, i, c, roll, tbl, mp.IssueAge, true, handGPTCorridor(mp.IssueAge))
	fund, err := usStatUL{}.vm20Fund(&r.Summary, pb, i, c)
	if err != nil {
		t.Fatal(err)
	}
	// The legacy band: Model 585 on the same table at the same fixed rate.
	legacy := filepath.Join(t.TempDir(), "legacy.yaml")
	body := `label: {valuation_basis: t, regulatory_regime: t}
products:
  ul:
    bands:
      - {name: L, issued_from: 2020-01-01, issued_to: 2099-12-31, mortality: ` + mustAbs(t, "../tables/USA_Mortality/2017_cso_loaded_anb.csv") + `,
         valuation_rate: {fixed: ` + strconv.FormatFloat(i, 'g', -1, 64) + `},
         options: {method: crvm, table_age_basis: anb, policy_age_basis: anb}}
`
	if err := os.WriteFile(legacy, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	lb, err := loadUSStatBasis(legacy)
	if err != nil {
		t.Fatal(err)
	}
	lpb, err := lb.resolve(projection.ProductUL, mp)
	if err != nil {
		t.Fatal(err)
	}
	lv, err := newULValuation(&r.Summary, lpb, 0)
	if err != nil {
		t.Fatal(err)
	}
	endOfYear, err := usStatUL{}.vm20Fund(&r.Summary, pb, i, 1)
	if err != nil {
		t.Fatal(err)
	}
	hEnd := newHand585(mp.Face, q, i, 1, roll, tbl, mp.IssueAge, true, handGPTCorridor(mp.IssueAge))
	// The two premium solves' tolerances, amplified towards the table's
	// end: relative there.
	tolOf := func(x float64) float64 { return math.Max(1e-6*mp.Face/1000, 1e-7*math.Abs(x)) }
	moved := 0
	for T := 1; T < len(q); T++ {
		for _, x := range []struct {
			name string
			pv   float64
		}{{"underfunded", 0.6 * h.f[T]}, {"exactly funded", h.f[T]}, {"overfunded", 1.5 * h.f[T]}} {
			if got, want := fund.reserve(T, x.pv), h.reserve(T, x.pv); math.Abs(got-want) > tolOf(want) {
				t.Errorf("year %d %s: reserve %.6f, typed %.6f", T, x.name, got, want)
			}
			l := lv.u.reserve(T, x.pv).reserve
			if got := endOfYear.reserve(T, x.pv); got != l {
				t.Errorf("year %d %s: deaths at the year end %.10f, the legacy band's %.10f", T, x.name, got, l)
			}
			if want := hEnd.reserve(T, x.pv); math.Abs(l-want) > tolOf(want) {
				t.Errorf("year %d %s: legacy %.6f, typed %.6f", T, x.name, l, want)
			}
			if fund.reserve(T, x.pv) > l {
				moved++
			}
		}
	}
	if moved == 0 {
		t.Error("deaths paid immediately raise no reserve")
	}
	// Through the engine: at each anniversary month-end, reserve_eom per
	// policy is the typed reserve on the month-end's account value, floored
	// at 3.D.2.
	f, checked := &r.Flows, 0
	for tt := range f.Reserves {
		k := mp.DurationMonths + tt + 1
		staying := inForceAtEnd(f, tt)
		if k%12 != 0 || !(staying > 0) {
			continue
		}
		T := k / 12
		av := f.AccountValue[tt] / staying
		want := h.reserve(T, av)
		if T < len(q) {
			want = math.Max(want, q[T]/12*math.Max(mp.Face-av, 0))
		}
		want = math.Max(want, f.CashValueEOM[tt])
		if got := f.Reserves[tt] / staying; math.Abs(got-want) > tolOf(want) {
			t.Errorf("anniversary %d: reserve per policy %.6f, typed %.6f", T, got, want)
		}
		checked++
	}
	if checked < 10 {
		t.Errorf("%d anniversaries checked", checked)
	}
}

// 3.3: the floors bind where they should: an overfunded record whose
// formula reserve is below its cash surrender value holds the cash value,
// and every month-end is at least the cash value and a month's cost of
// insurance on the net amount at risk (3.D.2).
func TestVM20AllOtherULFloors(t *testing.T) {
	r, pb, q, _, _, i := vm20ULSetUp(t, vm20ULPoint(t, "fl", assumptions.Male, 45, "2021-03-01", 250000, 10, 50, 0, 150000))
	fund, err := usStatUL{}.vm20Fund(&r.Summary, pb, i, i/math.Log(1+i))
	if err != nil {
		t.Fatal(err)
	}
	mp, f := &r.ModelPoint, &r.Flows
	binds := 0
	for tt := range f.Reserves {
		staying := inForceAtEnd(f, tt)
		if !(staying > 0) {
			continue
		}
		k := mp.DurationMonths + tt + 1
		av, csv := f.AccountValue[tt]/staying, f.CashValueEOM[tt]
		got := f.Reserves[tt] / staying
		formula := interpolatedAnniversaries(k, av, fund.reserve)
		coi := 0.0
		if k/12 < len(q) {
			coi = q[k/12] / 12 * math.Max(mp.Face-av, 0)
		}
		if got < csv-1e-9 || got < coi-1e-9 || got < formula-1e-9 {
			t.Fatalf("month %d: reserve %.6f below the cash value %.6f, the cost of insurance %.6f or the formula %.6f", tt+1, got, csv, coi, formula)
		}
		if csv > formula && csv > coi {
			if math.Abs(got-csv) > 1e-9*math.Max(1, csv) {
				t.Errorf("month %d: reserve %.6f, the binding cash value %.6f", tt+1, got, csv)
			}
			binds++
		}
	}
	if binds == 0 {
		t.Error("the cash value floor never binds on the overfunded record")
	}
}

// 3.4: a universal life product with records with and without a secondary
// guarantee on one band: the record decides. Those with one are valued by
// today's ULSG method, to the last digit, whatever else the basis values;
// those without by the All Other route.
func TestVM20NPRULMixedProduct(t *testing.T) {
	sg := vm20ULPoint(t, "min", assumptions.Female, 50, "2022-06-01", 200000, 15, 50, 2400, 3800)
	first, err := vm20ULRun(t, "../testdata/us_stat/fixture_ulsg.yaml", vm20OtherBasis, sg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vm20ULRun(t, ulNoSG, vm20OtherBasis, sg); err != nil {
		t.Fatal(err)
	}
	again, err := vm20ULRun(t, "../testdata/us_stat/fixture_ulsg.yaml", vm20OtherBasis, sg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(again.Summary.ReserveMethod, "VM-20 NPR, ULSG") {
		t.Errorf("with a guarantee: reserve_method %q", again.Summary.ReserveMethod)
	}
	// Today's method, called directly on the record's own projection.
	b, err := loadUSStatBasis(vm20OtherBasis)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductUL, &again.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	direct := again.Flows
	direct.Reserves = make([]float64, len(again.Flows.Reserves))
	opening, err := usStatVM20ULSG{}.fillReserves(&again.Summary, pb, &direct)
	if err != nil {
		t.Fatal(err)
	}
	if opening != again.Summary.OpeningReserve || opening != first.Summary.OpeningReserve {
		t.Errorf("opening reserve %v, %v; ULSG directly %v", first.Summary.OpeningReserve, again.Summary.OpeningReserve, opening)
	}
	for tt := range direct.Reserves {
		if direct.Reserves[tt] != again.Flows.Reserves[tt] || first.Flows.Reserves[tt] != again.Flows.Reserves[tt] {
			t.Fatalf("month %d: reserve %v, %v; ULSG directly %v", tt+1, first.Flows.Reserves[tt], again.Flows.Reserves[tt], direct.Reserves[tt])
		}
	}
	if m := recordBandMethod(projection.ProductUL, pb.band, &again.Summary); m != (usStatVM20ULSG{}) {
		t.Errorf("with a guarantee: band method %T", m)
	}
	none, err := vm20ULRun(t, ulNoSG, vm20OtherBasis, sg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := recordBandMethod(projection.ProductUL, pb.band, &none.Summary).(usStatVM20Fund); !ok {
		t.Errorf("without a guarantee: band method %T", recordBandMethod(projection.ProductUL, pb.band, &none.Summary))
	}
	// The route refuses a YRT credit, as ULSG does.
	if _, _, err := (usStatVM20Fund{legacy: usStatUL{}}).creditValuation(&none.ModelPoint, pb, nil); err == nil || !strings.Contains(err.Error(), "YRT") {
		t.Errorf("YRT credit: %v", err)
	}
}

// The All Other DET premiums of a universal life record (6.B.5.a, 6.B.6.a):
// Model 585's valuation net premium (the first year's less the allowance)
// and the contract's specified premium over its premium paying years.
func TestVM20DETPremiumsULAllOther(t *testing.T) {
	r, pb, q, tbl, roll, i := vm20ULSetUp(t, vm20ULPoint(t, "det", assumptions.Female, 50, "2022-06-01", 200000, 15, 10, 2400, 3800))
	mp := &r.ModelPoint
	h := newHand585(mp.Face, q, i, i/math.Log(1+i), roll, tbl, mp.IssueAge, true, handGPTCorridor(mp.IssueAge))
	net, gross, err := usStatVM20Fund{legacy: usStatUL{}}.detPremiums(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	if len(net) != len(q)+1 || len(gross) != len(q)+1 {
		t.Fatalf("%d and %d policy years, want %d", len(net)-1, len(gross)-1, len(q))
	}
	for y := 1; y <= len(q); y++ {
		want := h.vnp
		if y == 1 {
			want -= h.ea
		}
		if math.Abs(net[y]-want) > 1e-6 {
			t.Errorf("year %d: net %.6f, typed %.6f", y, net[y], want)
		}
		wantG := 0.0
		if y <= 10 {
			wantG = 2400
		}
		if gross[y] != wantG {
			t.Errorf("year %d: gross %v, want %v", y, gross[y], wantG)
		}
	}
	if !(h.ea > 0) {
		t.Errorf("allowance %v: the first year's net premium is not tested", h.ea)
	}
}

// fakeFund is a stand-in for a later universal-life-type product (UC2a,
// UC2b) registering for the All Other route: its legacy method implements
// vm20FundLegacy.
type fakeFund struct{ usStatLife }

func (fakeFund) vm20FundLabel() string { return "a legacy formula reserve" }
func (fakeFund) vm20Fund(*projection.Summary, *usStatPolicyBasis, float64, float64) (*vm20Fund, error) {
	return &vm20Fund{reserve: func(int, float64) float64 { return 0 }}, nil
}

// The route a later product registers for: an All Other band of a product
// whose legacy method is a vm20FundLegacy sends its records to the route
// and takes the universal life band's options (the timing keys refused).
func TestVM20AllOtherFundRegistration(t *testing.T) {
	saved := usStatMethods[projection.ProductWholeLife]
	usStatMethods[projection.ProductWholeLife] = fakeFund{}
	t.Cleanup(func() { usStatMethods[projection.ProductWholeLife] = saved })
	band := func(opts string) string {
		return `label: {valuation_basis: t, regulatory_regime: t}
products:
  whole_life:
    bands:
      - {name: W, issued_from: 2020-01-01, issued_to: 2099-12-31, mortality: ` + mustAbs(t, "../tables/USA_Mortality/2017_cso_loaded_anb.csv") + `,
         valuation_rate: {fixed: 0.035},
         options: {method: vm20_npr, table_age_basis: anb, policy_age_basis: anb` + opts + `}}
`
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := loadUSStatBasis(write("timing.yaml", band(", timing: mean"))); err == nil || !strings.Contains(err.Error(), "timing") {
		t.Errorf("a timing key on the route's band: %v", err)
	}
	b, err := loadUSStatBasis(write("ok.yaml", band("")))
	if err != nil {
		t.Fatal(err)
	}
	mp := projection.ModelPoint{ID: "w", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 40, IssueDate: date(t, "2021-01-01"), Face: 1000, PolicyCount: 1}
	pb, err := b.resolve(projection.ProductWholeLife, &mp)
	if err != nil {
		t.Fatal(err)
	}
	m := recordBandMethod(projection.ProductWholeLife, pb.band, &projection.Summary{ModelPoint: mp})
	f, ok := m.(usStatVM20Fund)
	if !ok {
		t.Fatalf("band method %T, want the All Other route", m)
	}
	if l := f.label(pb); !strings.Contains(l, "All Other (a legacy formula reserve") || !strings.Contains(l, "unvetted") {
		t.Errorf("label %q", l)
	}
	if pb.band.life.tm.convention != timingInterpolated || pb.band.life.tm.deferredAsset {
		t.Errorf("timing %+v: want the interpolated terminal reserve, no deferred premium asset", pb.band.life.tm)
	}
}
