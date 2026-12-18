package reserves

// US1c: the VM-20 net premium reserve of the ULSG category (3.B.5) and the
// All Other category (3.B.6), through the engine on the fixture basis
// (testdata/us_stat/fixture_vm20_other_basis.yaml), with 3.B.5's formulas
// typed a second time.

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

const vm20OtherBasis = "../testdata/us_stat/fixture_vm20_other_basis.yaml"

// vm20ULRun projects mp on the assumptions file with the US1c fixture's
// vm20_npr reserves (the basis at basisPath).
func vm20ULRun(t *testing.T, assumptionsFile, basisPath string, mp projection.ModelPoint, treaty ...string) (projection.Result, error) {
	t.Helper()
	exp, err := loadFixture(t, assumptionsFile)
	if err != nil {
		t.Fatal(err)
	}
	cfg := mustAbs(t, basisPath)
	rb, err := NewStatutory(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.CheckLine(projection.ProductUL, true); err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductUL, HorizonMonths: 12 * 40, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductUL))
	if len(treaty) != 0 {
		ts, err := reinsurance.Load(treaty[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := e.SetTreaties(ts); err != nil {
			t.Fatal(err)
		}
	}
	return e.Project(mp)
}

// vm20ULPoint is a fixture-style UL record with the specified premium
// guarantee of fixture_ulsg.yaml (2,400 a year to age 90).
func vm20ULPoint(t *testing.T, id string, sex assumptions.Sex, x int, issue string, face, count float64, pay int, prem, av float64) projection.ModelPoint {
	mp := projection.ModelPoint{ID: id, PlanCode: "UL1", Sex: sex, Smoker: assumptions.Nonsmoker, IssueAge: x, IssueDate: date(t, issue),
		Face: face, PolicyCount: count, PremiumMode: projection.Annual, PayYears: pay, ModalPremium: prem,
		UniversalLife: projection.UniversalLifeTerms{DBOption: projection.DBLevel, TargetPremium: 2400}}
	mp.AccountValue.Value = av
	return mp
}

// handGPTCorridor independently interpolates the IRC 7702(d) factors for
// the GPT fixture, at the attained age at the start of each policy year.
func handGPTCorridor(issueAge int) func(int) float64 {
	knots := [][2]float64{{40, 2.5}, {45, 2.15}, {50, 1.85}, {55, 1.5}, {60, 1.3}, {65, 1.2}, {70, 1.15}, {75, 1.05}, {90, 1.05}, {95, 1}}
	return func(year int) float64 {
		age := float64(issueAge + year)
		if age <= 40 {
			return 2.5
		}
		for j := 1; j < len(knots); j++ {
			lo, hi := knots[j-1], knots[j]
			if age <= hi[0] {
				return ((hi[0]-age)*lo[1] + (age-lo[0])*hi[1]) / (hi[0] - lo[0])
			}
		}
		return 1
	}
}

// handULSG is 3.B.5 typed a second time, annually, for a policy with a
// specified premium guarantee of spec a year for n years (no interest:
// FFSG = n spec, LSG = t spec at the anniversary t, ASG the premiums
// paid), on its guaranteed fund roll, the table's q by policy year from
// issue, 3.C.2.a's rate ia and 3.C.2.b's ib.
type handULSG struct {
	nMat, n      int
	face, spec   float64
	q            []float64
	ia, ib       float64
	roll         ul585Roll
	corridor     func(int) float64
	G, vnpD, vnc float64
	f            []float64
}

func newHandULSG(face, spec float64, n int, q []float64, ia, ib float64, roll ul585Roll, corridor func(int) float64) *handULSG {
	h := &handULSG{nMat: len(q), n: n, face: face, spec: spec, q: q, ia: ia, ib: ib, roll: roll, corridor: corridor}
	fund := func(G float64) []float64 {
		f := make([]float64, h.nMat+1)
		for t := range h.nMat {
			f[t+1] = roll(f[t], G, t)
		}
		return f
	}
	lo, hi := 0.0, face
	for range 200 { // 3.B.5.d.i: the level premium that matures the policy on its guarantees
		mid := (lo + hi) / 2
		if fund(mid)[h.nMat] < face {
			lo = mid
		} else {
			hi = mid
		}
	}
	h.G = (lo + hi) / 2
	h.f = fund(h.G)
	h.vnpD = h.benefitsD(0, 0) / h.annD(0) // 3.B.5.d.ii
	h.vnc = h.nspC(0, 0.01) / (spec * h.annC(0, 0.01))
	return h
}

// benefitsD is the APV at t of the benefits from fund s at t with G paid
// (3.B.5.d.v): max(face, fund, corridor × fund) at each death (end of the year × i/δ), the
// fund at maturity; no lapse (3.C.3.a).
func (h *handULSG) benefitsD(t int, s float64) float64 {
	v, id := 1/(1+h.ia), h.ia/math.Log(1+h.ia)
	pv, p, d := 0.0, 1.0, 1.0
	for k := t; k < h.nMat; k++ {
		s = h.roll(s, h.G, k)
		d *= v
		db := h.face
		if s > db {
			db = s
		}
		if floor := h.corridor(k) * s; floor > db {
			db = floor
		}
		pv += p * h.q[k] * d * db * id
		p *= 1 - h.q[k]
	}
	return pv + p*d*s
}

func (h *handULSG) annD(t int) float64 {
	v, s, p := 1/(1+h.ia), 0.0, 1.0
	for k := t; k < h.nMat; k++ {
		s += p
		p *= (1 - h.q[k]) * v
	}
	return s
}

func (h *handULSG) annC(t int, L float64) float64 {
	v, s, p := 1/(1+h.ib), 0.0, 1.0
	for k := t; k < h.n; k++ {
		s += p
		p *= (1 - h.q[k]) * (1 - L) * v
	}
	return s
}

func (h *handULSG) nspC(t int, L float64) float64 {
	v, s, p := 1/(1+h.ib), 0.0, 1.0
	for k := t; k < h.n; k++ {
		s += p * h.q[k] * v * h.face
		p *= (1 - h.q[k]) * (1 - L) * v
	}
	return s * h.ib / math.Log(1+h.ib)
}

// e is E_{x+t} over a premium period of v years on the annuities a.
func handE(t, v int, vnpr, x1z1, y float64, a func(int) float64) float64 {
	if t >= v {
		return 0
	}
	c := 0.0
	if t >= 2 {
		for w := 1; w <= min(t-1, 4); w++ {
			c += 1 / a(w)
		}
	}
	return vnpr * a(t) * (x1z1/a(0) + y*c)
}

// d is the 3.B.5.d reserve at anniversary t on account value av, and r.
func (h *handULSG) d(t int, av float64) (reserve, r float64) {
	r = 1
	if h.f[t] > 0 {
		r = math.Min(1, math.Max(av, 0)/h.f[t])
	}
	e := handE(t, h.nMat, h.vnpD/h.G, h.G+2.5*h.face/1000, 0.1*h.G, h.annD)
	m := h.benefitsD(t, math.Max(av, h.f[t])) - h.vnpD*h.annD(t) - e
	return math.Max(0, r*m), r
}

// c is the 3.B.5.c reserve at anniversary t with premiums paid asg.
func (h *handULSG) c(t int, asg, r float64) float64 {
	ffsg, lsg := h.spec*float64(h.n), h.spec*float64(t)
	R := math.Min(1, math.Max(0, (ffsg-asg)/(ffsg-lsg)))
	L := R*0.01 + (1-R)*0.005*r
	return math.Min(asg/ffsg, 1)*h.nspC(t, L) - h.eC(t)
}

// eC is the 3.B.5.c allowance balance at anniversary t: every annuity at
// the 1% issue lapse rate, whatever the funding.
func (h *handULSG) eC(t int) float64 {
	a := func(t int) float64 { return h.annC(t, 0.01) }
	return handE(t, h.n, h.vnc, h.spec+2.5*h.face/1000, 0.1*h.spec, a)
}

// 4.1: three ULSG policies (fully funded, funded at the minimum, past the
// guarantee's end) through the engine: at each anniversary in the
// projection, reserve_eom per policy is the greater of 3.B.5.c and 3.B.5.d
// (3.B.5.d alone after the guarantee), not below 3.D.2's floors, each
// reserve typed a second time.
func TestVM20NPRULSGHandBuilt(t *testing.T) {
	b, err := loadUSStatBasis(vm20OtherBasis)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		mp     projection.ModelPoint
		paid   func(years int) float64 // premiums paid in the first years policy years
		funded string
	}{
		{vm20ULPoint(t, "full", assumptions.Male, 45, "2021-03-01", 250000, 10, 2, 60000, 118000), func(y int) float64 { return 60000 * float64(min(y, 2)) }, "fully funded"},
		{vm20ULPoint(t, "min", assumptions.Female, 50, "2022-06-01", 200000, 15, 50, 2400, 3800), func(y int) float64 { return 2400 * float64(y) }, "underfunded"},
		{vm20ULPoint(t, "past", assumptions.Male, 85, "2020-01-01", 100000, 5, 35, 6000, 15000), nil, "expired"},
		// Funded well ahead of the minimum with a small account value: 3.B.5.c binds.
		{vm20ULPoint(t, "paid", assumptions.Male, 45, "2021-03-01", 250000, 10, 50, 9000, 2000), func(y int) float64 { return 9000 * float64(y) }, "c binds"},
	}
	for _, c := range cases {
		r, err := vm20ULRun(t, "../testdata/us_stat/fixture_ulsg.yaml", vm20OtherBasis, c.mp)
		if err != nil {
			t.Fatalf("%s: %v", c.funded, err)
		}
		if !strings.Contains(r.Summary.ReserveMethod, "VM-20 NPR, ULSG") || !strings.Contains(r.Summary.ReserveMethod, "unvetted") {
			t.Errorf("%s: reserve_method %q", c.funded, r.Summary.ReserveMethod)
		}
		mp := &r.ModelPoint
		pb, err := b.resolve(projection.ProductUL, mp)
		if err != nil {
			t.Fatal(err)
		}
		tbl, err := pb.band.life.tableFor(pb.band.table, pb.band.tableKey, mp.TableKey())
		if err != nil {
			t.Fatal(err)
		}
		nMat, _, _, gb, err := ulContract(&r.Summary, pb)
		if err != nil {
			t.Fatal(err)
		}
		q := make([]float64, nMat)
		for y := range q {
			q[y] = tbl.Qx(mp.IssueAge, y+1)
		}
		ia, ib, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(bpRate(VM20NPRRate(BP(math.Round(ia*10000))))-ib) > 1e-12 {
			t.Errorf("%s: 3.C.2.b rate %v is not VM20NPRRate of 3.C.2.a's %v", c.funded, ib, ia)
		}
		n := 90 - mp.IssueAge
		h := newHandULSG(mp.Face, 2400, n, q, ia, ib, gb.roll, handGPTCorridor(mp.IssueAge))
		v, err := newVM20ULSG(&r.Summary, pb)
		if err != nil {
			t.Fatal(err)
		}
		f := &r.Flows
		checked, cChecked, cBinds := 0, 0, 0
		for tt := range f.Reserves {
			k := mp.DurationMonths + tt + 1
			staying := inForceAtEnd(f, tt)
			if k%12 != 0 || !(staying > 0) {
				continue
			}
			T := k / 12
			av := f.AccountValue[tt] / staying
			wantD, ratio := h.d(T, av)
			want := wantD
			funding := 0.0
			if T < n {
				if funding, err = ag38Funding(&r.Summary, f, 0, tt, staying); err != nil {
					t.Fatal(err)
				}
			}
			gotC, gotD, ok := v.parts(k, av, funding, T < n)
			if math.Abs(gotD-wantD) > 1e-6*mp.Face/1000 {
				t.Errorf("%s: anniversary %d: 3.B.5.d %.6f, hand-built %.6f", c.funded, T, gotD, wantD)
			}
			if T < n && c.paid != nil {
				wantC := h.c(T, c.paid(T), ratio)
				if !ok || math.Abs(gotC-wantC) > 1e-6*mp.Face/1000 {
					t.Errorf("%s: anniversary %d: 3.B.5.c %.6f (in effect %v), hand-built %.6f", c.funded, T, gotC, ok, wantC)
				}
				cChecked++
				want = math.Max(want, wantC)
				if wantC > wantD && wantC > f.CashValueEOM[tt] && wantC > q[T]/12*math.Max(mp.Face-av, 0) {
					cBinds++
				}
			} else if ok {
				t.Errorf("%s: anniversary %d: 3.B.5.c in effect after the guarantee", c.funded, T)
			}
			if T < nMat {
				want = math.Max(want, q[T]/12*math.Max(mp.Face-av, 0))
			}
			want = math.Max(want, f.CashValueEOM[tt])
			got := f.Reserves[tt] / staying
			if math.Abs(got-want) > 1e-6*mp.Face/1000 {
				t.Errorf("%s: anniversary %d: reserve per policy %.6f, hand-built %.6f", c.funded, T, got, want)
			}
			checked++
		}
		if checked < 3 || c.paid != nil && cChecked < 3 {
			t.Errorf("%s: %d anniversaries checked, %d of 3.B.5.c", c.funded, checked, cChecked)
		}
		if c.funded == "c binds" && cBinds < 3 {
			t.Errorf("%s: 3.B.5.c binds at %d anniversaries", c.funded, cBinds)
		}
	}
}

// The 3.B.5.c set-up: the level premium is the specified premium
// (3.B.5.c.i.1), the guarantee runs to age 90, and 3.C.3.c's lapse at its
// two ends.
func TestVM20NPRULSGIssueParts(t *testing.T) {
	b, err := loadUSStatBasis(vm20OtherBasis)
	if err != nil {
		t.Fatal(err)
	}
	r, err := vm20ULRun(t, "../testdata/us_stat/fixture_ulsg.yaml", vm20OtherBasis, vm20ULPoint(t, "min", assumptions.Female, 50, "2022-06-01", 200000, 15, 50, 2400, 3800))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductUL, &r.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	v, err := newVM20ULSG(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(v.level-2400) > 1e-6 {
		t.Errorf("level premium %v, want the specified premium 2400", v.level)
	}
	if v.n != 40 {
		t.Errorf("guarantee years %d, want 40 (to age 90)", v.n)
	}
	if got := lapse3C3c(0, 100, 0, 1); got != 0.01 {
		t.Errorf("unfunded lapse %v, want 1%% (3.C.3.c)", got)
	}
	if got := lapse3C3c(100, 100, 50, 0.5); math.Abs(got-0.0025) > 1e-15 {
		t.Errorf("fully funded lapse %v, want 0.5%% × r", got)
	}
}

// A UL policy with no secondary guarantee takes the All Other route.
func TestVM20NPRULSGRefusals(t *testing.T) {
	mp := vm20ULPoint(t, "min", assumptions.Female, 50, "2022-06-01", 200000, 15, 50, 2400, 3800)
	// UC1b: a policy with none is in the All Other category, valued
	// (us_stat_vm20_fund_test.go).
	if r, err := vm20ULRun(t, "../testdata/liability_assumptions_ul_guaranteed.yaml", vm20OtherBasis, mp); err != nil || !strings.Contains(r.Summary.ReserveMethod, "All Other") {
		t.Errorf("no guarantee: %v", err)
	}
	if _, err := vm20ULRun(t, "../testdata/us_stat/fixture_ulsg.yaml", vm20OtherBasis, mp); err != nil {
		t.Errorf("the line's single-guarantee policy: %v", err)
	}
}

// The universal life vm20_npr band: AG 38 and timing keys refused; a fixed
// valuation rate refused (both 3.C.2 rates are read); an IUL or ISWL
// vm20_npr band refused as not built, and nothing else in the file fails.
func TestVM20NPRBandProducts(t *testing.T) {
	band := func(product, rate, opts string) string {
		return `label: {valuation_basis: t, regulatory_regime: t}
rate_tables: {moodys: ` + mustAbs(t, "../testdata/us_stat/moodys_june30.csv") + `}
products:
  ` + product + `:
    bands:
      - {name: U, issued_from: 2020-01-01, issued_to: 2099-12-31, mortality: ` + mustAbs(t, cso17) + `,
         valuation_rate: ` + rate + `, options: {method: vm20_npr, table_age_basis: anb, policy_age_basis: anb` + opts + `}}
`
	}
	series := "{formula: vm20_npr, series: moodys, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}"
	svl := "{formula: life_svl, series: moodys, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}"
	for _, c := range []struct{ product, rate, opts, want string }{
		{"ul", series, ", ag38_method: method_i_design_1", "an AG 38 option"},
		{"ul", series, ", timing: mean", "interpolated"},
		{"ul", "{fixed: 0.04}", "", "both VM-20 rates"},
		{"whole_life", series, "", "standard valuation rate"},
		{"iul", svl, "", ""},                            // UC2b: the All Other route
		{"iswl", series, "", "standard valuation rate"}, // UC2a: All Other, valued
		{"iswl", svl, "", ""},
		{"ul", series, "", ""},
		{"whole_life", svl, "", ""},
		{"endowment", "{fixed: 0.04}", "", ""},
	} {
		p := filepath.Join(t.TempDir(), "b.yaml")
		if err := os.WriteFile(p, []byte(band(c.product, c.rate, c.opts)), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := loadUSStatBasis(p)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s %s: %v", c.product, c.opts, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s %s %s: %v, want %q", c.product, c.rate, c.opts, err, c.want)
		case c.want != "" && strings.Count(err.Error(), "products.") != 1:
			t.Errorf("%s: more than the one refusal: %v", c.product, err)
		}
	}
}

// 4.2: a whole life and an endowment policy's All Other NPR is today's
// CRVM run on 3.C's basis (deaths × i/δ, the cash value floor, the mean
// reserve with the deferred premium asset; the same engine path) exactly,
// and differs from today's legacy CRVM band (deaths at the end of the year,
// plus unearned) only in what 3.C changes.
func TestVM20NPRAllOtherIsCRVM(t *testing.T) {
	wl := projection.ModelPoint{ID: "wl", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 40, IssueDate: date(t, "2021-04-01"),
		Face: 100000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 81, ModalPremium: 1450}
	end := projection.ModelPoint{ID: "e20", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 35, IssueDate: date(t, "2021-03-01"),
		Face: 50000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 2150}
	end.Traditional.CoverageYears = 20
	endow := &assumptions.PolicyEndowment{MaturityPct: 1}
	for _, c := range []struct {
		product string
		mp      projection.ModelPoint
		end     *assumptions.PolicyEndowment
	}{{projection.ProductWholeLife, wl, nil}, {projection.ProductEndowment, end, endow}} {
		mp := c.mp
		resolve := func(method, opts string) *usStatPolicyBasis {
			b, err := loadUSStatBasis(lifeBasisFile(t, c.product, cso17, "0.04", method, opts))
			if err != nil {
				t.Fatal(err)
			}
			pb, err := b.resolve(c.product, &mp)
			if err != nil {
				t.Fatal(err)
			}
			return pb
		}
		npr := resolve(methodVM20NPR, "")
		if _, ok := bandMethod(npr.band).(usStatVM20Other); !ok {
			t.Fatalf("%s: band method %T", c.product, bandMethod(npr.band))
		}
		same := resolve(methodCRVM, "immediate_claims: i_over_delta, cash_value_floor: true, timing: mean, deferred_premium_asset: true")
		legacy := resolve(methodCRVM, "")
		const last = 12 * 30
		got, err := usStatVM20Other{}.monthEndValues(&mp, npr, last, c.end, nil)
		if err != nil {
			t.Fatal(err)
		}
		want, err := usStatLife{}.monthEndValues(&mp, same, last, c.end, nil)
		if err != nil {
			t.Fatal(err)
		}
		old, err := usStatLife{}.monthEndValues(&mp, legacy, last, c.end, nil)
		if err != nil {
			t.Fatal(err)
		}
		differs := false
		for k := range got.reserve {
			if d := math.Abs(got.reserve[k] - want.reserve[k]); d > 1e-9*mp.Face {
				t.Errorf("%s: month %d: NPR %v, CRVM on 3.C's basis %v", c.product, k, got.reserve[k], want.reserve[k])
			}
			if math.Abs(got.asset[k]-want.asset[k]) > 1e-12 {
				t.Errorf("%s: month %d: deferred premium asset %v, want %v", c.product, k, got.asset[k], want.asset[k])
			}
			if math.Abs(got.reserve[k]-old.reserve[k]) > 1e-6 {
				differs = true
			}
		}
		if !differs {
			t.Errorf("%s: the NPR equals the legacy CRVM band's: 3.C's i/δ and timing change nothing", c.product)
		}
		if l := (usStatVM20Other{}).label(npr); !strings.Contains(l, "All Other") || !strings.Contains(l, "unvetted") {
			t.Errorf("label %q", l)
		}
	}
}

// The deterministic exclusion test's premiums (VM-20 6.B.2.a, 6.B.5.b,
// 6.B.6.a; US3b), typed a second time from 3.B.5: for the policies in force
// at the valuation date, each future policy year's valuation net premium
// (the greater of 3.B.5.c's, the specified premium × its net premium ratio
// at no lapse, over the guarantee's years, and 3.B.5.d's, which has no
// lapse) and its guaranteed gross premium (6.B.6.a: the premium the
// contract specifies, the record's 2,400 a year for its 50 paying years;
// with none specified, 3.B.5.d.i's G), in the month the year starts, the
// years starting after the projection in its last month.
func TestVM20DETPremiumsULSG(t *testing.T) {
	for _, prem := range []float64{2400, 0} {
		testVM20DETPremiumsULSG(t, prem)
	}
}

func testVM20DETPremiumsULSG(t *testing.T, prem float64) {
	b, err := loadUSStatBasis(vm20OtherBasis)
	if err != nil {
		t.Fatal(err)
	}
	mp0 := vm20ULPoint(t, "min", assumptions.Female, 50, "2022-06-01", 200000, 15, 50, prem, 3800)
	r, err := vm20ULRun(t, "../testdata/us_stat/fixture_ulsg.yaml", vm20OtherBasis, mp0)
	if err != nil {
		t.Fatal(err)
	}
	mp := &r.ModelPoint
	pb, err := b.resolve(projection.ProductUL, mp)
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := pb.band.life.tableFor(pb.band.table, pb.band.tableKey, mp.TableKey())
	if err != nil {
		t.Fatal(err)
	}
	nMat, _, _, gb, err := ulContract(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	q := make([]float64, nMat)
	for y := range q {
		q[y] = tbl.Qx(mp.IssueAge, y+1)
	}
	ia, ib, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
	if err != nil {
		t.Fatal(err)
	}
	n := 90 - mp.IssueAge
	h := newHandULSG(mp.Face, 2400, n, q, ia, ib, gb.roll, handGPTCorridor(mp.IssueAge))
	vncAtNoLapse := h.nspC(0, 0) / (2400 * h.annC(0, 0))
	f := r.Flows.NPR
	if f == nil {
		t.Fatal("no NPR columns")
	}
	count := r.Flows.InForce[0]
	last := len(f.DETNetPremiums) - 1
	wantNet, wantGross := make([]float64, last+1), make([]float64, last+1)
	years := 0
	for y := 1; y <= nMat; y++ {
		tt := 12*(y-1) - mp.DurationMonths
		if tt < 0 {
			continue
		}
		net, gross := h.vnpD, h.G
		if prem > 0 { // the contract's premium, annual, for its 50 paying years
			gross = 0
			if y <= 50 {
				gross = prem
			}
		}
		if y <= n {
			net = math.Max(net, vncAtNoLapse*2400)
		}
		tt = min(tt, last) // a year starting after the projection: in its last month
		wantNet[tt] += count * net
		wantGross[tt] += count * gross
		years++
	}
	for tt := range f.DETNetPremiums {
		if math.Abs(f.DETNetPremiums[tt]-wantNet[tt]) > 1e-6*count || math.Abs(f.DETGrossPremiums[tt]-wantGross[tt]) > 1e-6*count {
			t.Errorf("premium %v, month %d: DET premiums net %.6f gross %.6f, hand-built %.6f %.6f", prem, tt, f.DETNetPremiums[tt], f.DETGrossPremiums[tt], wantNet[tt], wantGross[tt])
		}
	}
	if years < 10 {
		t.Errorf("%d future policy years checked", years)
	}
}

// The All Other DET premiums (VM-20 6.B.5.a, 6.B.6.b; US3b): the CRVM's
// valuation net premiums, whose APV at issue on the NPR's basis is the
// benefits' (deaths × i/δ at the end of the policy year, the face at the
// table's end), typed a second time; the gross premium the contract's.
func TestVM20DETPremiumsAllOther(t *testing.T) {
	mp := projection.ModelPoint{ID: "wl", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 40, IssueDate: date(t, "2021-04-01"),
		Face: 100000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 81, ModalPremium: 1450}
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso17, "0.04", methodVM20NPR, ""))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductWholeLife, &mp)
	if err != nil {
		t.Fatal(err)
	}
	net, gross, err := usStatVM20Other{}.detPremiums(&projection.Summary{ModelPoint: mp}, pb)
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := pb.band.life.tableFor(pb.band.table, pb.band.tableKey, mp.TableKey())
	if err != nil {
		t.Fatal(err)
	}
	i := 0.04
	v, claims := 1/(1+i), i/math.Log(1+i)
	apvNet, pvfb, p, d := 0.0, 0.0, 1.0, 1.0
	n := len(net) - 1
	for y := 1; y <= n; y++ {
		q := tbl.Qx(mp.IssueAge, y)
		apvNet += net[y] * p * d
		d *= v
		pvfb += p * q * d * mp.Face * claims
		p *= 1 - q
		if math.Abs(gross[y]-1450) > 1e-9 {
			t.Fatalf("year %d: gross premium %v, want the contract's 1,450", y, gross[y])
		}
	}
	pvfb += p * d * mp.Face
	if math.Abs(apvNet-pvfb) > 1e-6*mp.Face/1000 {
		t.Errorf("APV of the DET net premiums %.6f, the benefits' %.6f (%d years)", apvNet, pvfb, n)
	}
	if !(net[2] > 0 && net[2] < 1450) || net[1] >= net[2] {
		t.Errorf("net premiums year 1 %v, year 2 %v", net[1], net[2])
	}
}
