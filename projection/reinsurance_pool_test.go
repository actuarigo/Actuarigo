package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// Layered structures (SPEC_45a): a treaty cedes a share of a layer. The
// benchmarks are closed form, on the testdata treaty files, for a level
// term policy whose net amount at risk is its face (nar_basis
// death_benefit), in month 1.

// layeredEngine is a term engine on a testdata treaty file.
func layeredEngine(t *testing.T, file string) (*Engine, *reinsurance.Treaties) {
	t.Helper()
	ts, err := reinsurance.Load("../testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(wlBasis(t), Config{Product: ProductTerm, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(ts); err != nil {
		t.Fatal(err)
	}
	return e, ts
}

// termLayerPoint is a level term policy of a face.
func termLayerPoint(face float64) ModelPoint {
	mp := layerPoint(face)
	mp.Traditional.CoverageYears = 20
	return mp
}

// checkCededNAR projects a policy of a face and checks each named treaty's
// ceded NAR per policy in month 1, and its YRT premium: the ceded NAR × the
// rate ÷ 1,000 ÷ 12 per policy, within 1e-9. It returns the flows.
func checkCededNAR(t *testing.T, file string, face float64, want map[string]float64) *CashFlows {
	t.Helper()
	e, ts := layeredEngine(t, file)
	mp := termLayerPoint(face)
	r := project(t, e, mp)
	cf := &r.Flows
	n := cf.InForce[0]
	for k, tr := range ts.Treaties {
		w, ok := want[tr.Name]
		if !ok {
			continue
		}
		c := &cf.Ceded[k]
		if got := c.NAR[0] / n; !near(got, w, 1e-9*max(1, w)) {
			t.Errorf("%s face %v: %s cedes NAR %v, want %v", file, face, tr.Name, got, w)
		}
		if tr.Form != reinsurance.YRT {
			continue
		}
		pt, err := tr.For(mp.Policy(), mp.RetentionFace(), true, "")
		if err != nil {
			t.Fatal(err)
		}
		rate, err := pt.Rates.Rate(mp.IssueAge, cf.PolicyYear[0])
		if err != nil {
			t.Fatal(err)
		}
		if got, w := c.YRTPremiums[0]/n, w*rate/1000/12; !near(got, w, 1e-9*max(1, w)) {
			t.Errorf("%s face %v: %s YRT premium %v, want %v", file, face, tr.Name, got, w)
		}
	}
	return cf
}

// retainedNAR is the NAR per policy no treaty cedes in month 1, for a
// policy whose NAR is its face.
func retainedNAR(cf *CashFlows, face float64) float64 {
	ceded := 0.0
	for k := range cf.Ceded {
		if c := &cf.Ceded[k]; c.Form == reinsurance.YRT {
			ceded += c.NAR[0] / cf.InForce[0]
		} else {
			ceded += c.Share[0] * face
		}
	}
	return face - ceded
}

// Retention cap: 10% kept up to 1,000,000. On 15,000,000: A 0.40 ×
// 10,000,000 + 0.45 × 5,000,000, B 0.30 × 10,000,000 + 0.35 × 5,000,000,
// C 0.20 × 15,000,000; on 2,000,000 the lower band's shares alone.
func TestLayersRetentionCap(t *testing.T) {
	cf := checkCededNAR(t, "reinsurance_layers_cap.yaml", 15e6, map[string]float64{
		"cap_a_low": 4e6, "cap_b_low": 3e6, "cap_c_low": 2e6, "cap_a_high": 2.25e6, "cap_b_high": 1.75e6, "cap_c_high": 1e6})
	if got := retainedNAR(cf, 15e6); !near(got, 1e6, 1e-6) {
		t.Errorf("face 15,000,000: retained %v, want 1,000,000", got)
	}
	cf = checkCededNAR(t, "reinsurance_layers_cap.yaml", 2e6, map[string]float64{
		"cap_a_low": 8e5, "cap_b_low": 6e5, "cap_c_low": 4e5, "cap_a_high": 0, "cap_b_high": 0, "cap_c_high": 0})
	if got := retainedNAR(cf, 2e6); !near(got, 2e5, 1e-6) {
		t.Errorf("face 2,000,000: retained %v, want 200,000", got)
	}
}

// Excess pool: the NAR above 1,000,000 split 50/30/20.
func TestLayersExcessPool(t *testing.T) {
	cf := checkCededNAR(t, "reinsurance_layers_pool.yaml", 2e6, map[string]float64{"pool_a": 5e5, "pool_b": 3e5, "pool_c": 2e5})
	if got := retainedNAR(cf, 2e6); !near(got, 1e6, 1e-6) {
		t.Errorf("retained %v, want 1,000,000", got)
	}
}

// Base plus excess pool: 50% coinsurance leaves 1,000,000 of NAR on a face
// of 2,000,000; the pool splits the 500,000 above the retention 50/30/20.
func TestLayersBasePlusPool(t *testing.T) {
	cf := checkCededNAR(t, "reinsurance_layers_base_pool.yaml", 2e6, map[string]float64{"xs_a": 2.5e5, "xs_b": 1.5e5, "xs_c": 1e5})
	if s := cf.Ceded[0].Share[0]; s != 0.5 {
		t.Errorf("coinsurance share %v, want 0.5", s)
	}
	if got := retainedNAR(cf, 2e6); !near(got, 5e5, 1e-6) {
		t.Errorf("retained %v, want 500,000", got)
	}
}

// Coinsurance band: all of the first 500,000 of a face of 800,000 is a
// share of 0.625, fixed in every month.
func TestLayersCoinsuranceBand(t *testing.T) {
	e, _ := layeredEngine(t, "reinsurance_layers_band.yaml")
	r := project(t, e, termLayerPoint(8e5))
	for m, s := range r.Flows.Ceded[0].Share {
		if s != 0.625 {
			t.Fatalf("month %d: share %v, want 0.625", m+1, s)
		}
	}
}

// Metamorphic: a YRT quota share s split into two treaties with the same s,
// one on [0, U) and one from U up, cedes the same NAR and premiums (same
// rates) as the single treaty, under either retention basis.
func TestLayersSplitQuotaShare(t *testing.T) {
	const s, u = 0.6, 1e6
	for _, basis := range []reinsurance.RetentionBasis{reinsurance.RetentionProportional, reinsurance.RetentionConstant} {
		for _, face := range []float64{4e5, 1.5e6} {
			whole := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 36, namedQuotaYRT(t, "whole", s)), layerPoint(face))
			low, high := namedQuotaYRT(t, "low", s), namedQuotaYRT(t, "high", s)
			lim, ret := u, u
			low.LayerLimit, high.ExcessOfRetention = &lim, &ret
			low.QuotaShareSet, high.QuotaShareSet = true, true
			low.RetentionBasis, low.RetentionBasisSet = basis, true
			high.RetentionBasis, high.RetentionBasisSet = basis, true
			split := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 36, low, high), layerPoint(face))
			w, a, b := &whole.Flows.Ceded[0], &split.Flows.Ceded[0], &split.Flows.Ceded[1]
			for m := range w.NAR {
				if got := a.NAR[m] + b.NAR[m]; !near(got, w.NAR[m], 1e-9*max(1, w.NAR[m])) {
					t.Fatalf("%s face %v month %d: split NAR %v, single %v", basis, face, m+1, got, w.NAR[m])
				}
				if got := a.YRTPremiums[m] + b.YRTPremiums[m]; !near(got, w.YRTPremiums[m], 1e-9*max(1, w.YRTPremiums[m])) {
					t.Fatalf("%s face %v month %d: split YRT premiums %v, single %v", basis, face, m+1, got, w.YRTPremiums[m])
				}
			}
		}
	}
}

// layer_limit needs a face, as excess_of_retention does: refused on FDA
// and FIA (productTakesExcessOfRetention), naming the treaty and the
// product.
func TestLayerLimitNeedsFace(t *testing.T) {
	c := coinsurance("band", 0)
	lim := 5e5
	c.QuotaShare, c.LayerLimit = assumptions.Varying[float64]{}, &lim
	for _, p := range []string{ProductFDA, ProductFIA} {
		err := CheckTreaties(p, &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{c}})
		if err == nil || !strings.Contains(err.Error(), "treaty band: product "+p) || !strings.Contains(err.Error(), "layer_limit") {
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := CheckTreaties(ProductTerm, &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{c}}); err != nil {
		t.Errorf("term: %v", err)
	}
}

// A YRT treaty with only an upper edge is held constant on a death benefit
// that is not level, as one with a retention is (Treaty.For).
func TestLayerLimitConstantDefault(t *testing.T) {
	y := namedQuotaYRT(t, "y", 0.5)
	lim := 1e6
	y.LayerLimit, y.QuotaShareSet, y.RetentionBasis = &lim, true, reinsurance.RetentionProportional
	pt, err := y.For(assumptions.Policy{}, 2e6, false, "")
	if err != nil || pt.RetentionBasis != reinsurance.RetentionConstant || pt.Share != 0.5 {
		t.Errorf("not level: %+v (%v), want constant, share 0.5 of the layer", pt, err)
	}
	if pt, _ := y.For(assumptions.Policy{}, 2e6, true, ""); pt.RetentionBasis != reinsurance.RetentionProportional || pt.Share != 0.25 {
		t.Errorf("level: basis %s share %v, want proportional, 0.5 × 1,000,000 / 2,000,000", pt.RetentionBasis, pt.Share)
	}
}
