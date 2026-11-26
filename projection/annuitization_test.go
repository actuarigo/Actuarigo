package projection

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// goldenAVLine is one of the golden subset's FDA and FIA lines, on its
// engine (the projection's settings and scenario; no reserves or treaties,
// which the gross flows do not read), with its records.
type goldenAVLine struct {
	name  string
	e     *Engine
	basis *assumptions.Basis
	mps   []ModelPoint
}

// goldenAnnuitizingLines loads every FDA and FIA line of the golden runs
// (testdata/golden/inputs).
func goldenAnnuitizingLines(t *testing.T) []goldenAVLine {
	t.Helper()
	var out []goldenAVLine
	for _, f := range goldenProjections {
		s, err := LoadSettings(filepath.Join("../testdata/golden/inputs", f))
		if err != nil {
			t.Fatal(err)
		}
		opts := assumptions.LoadOptions{InterestRates: s.InterestRates, IndexLevels: s.IndexLevels, ScenarioFromProjection: s.HasScenarios()}
		for _, l := range s.Lines {
			if l.Product != ProductFDA && l.Product != ProductFIA {
				continue
			}
			b, err := assumptions.LoadBasisWith(l.Assumptions, opts)
			if err != nil {
				t.Fatalf("%s line %s: %v", f, l.Name, err)
			}
			e, err := NewEngine(b, s.Config(l))
			if err != nil {
				t.Fatal(err)
			}
			if len(s.ScenarioNums) > 0 {
				if err := e.SetScenario(s.ScenarioNums[0]); err != nil {
					t.Fatal(err)
				}
			}
			layout, err := LoadInforceLayout(l.InforceLayout)
			if err != nil {
				t.Fatal(err)
			}
			in, err := os.Open(l.Inforce)
			if err != nil {
				t.Fatal(err)
			}
			mps, err := ReadInforce(in, layout, l.Product)
			in.Close()
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, goldenAVLine{name: f + " " + l.Name, e: e, basis: b, mps: mps})
		}
	}
	return out
}

// netBefore is CashFlows.Net as it was before the annuitization benefits
// were a cash flow (SPEC_8 A5): a test-only copy.
func netBefore(c *CashFlows, t int) float64 {
	net := c.Premiums[t] - c.DeathBenefits[t] - c.Expenses[t] - c.NetCommissions(t) - c.Surrenders[t] - c.AnnuityPayments[t]
	if c.Par != nil {
		net -= c.Par.DividendsCash[t]
	}
	if c.Riders != nil {
		net -= c.Riders.Claims[t]
	}
	if c.Loans != nil {
		net += c.loanCash(t)
	}
	return net
}

// aggregateNetBefore is Aggregate.Net as it was before (SPEC_8 A5): a
// test-only copy.
func aggregateNetBefore(a *Aggregate, t int) float64 {
	net := a.Premiums[t] - a.DeathBenefits[t] - a.Expenses[t] - a.NetCommissions(t) - a.Surrenders[t] - a.AnnuityPayments[t]
	if a.Riders != nil {
		net -= a.Riders.Claims[t]
	}
	if a.Loans != nil {
		net += a.LoanCash(t)
	}
	return net
}

// SPEC_8 A5: the annuitizing contracts' account value is paid out as an
// annuitization benefit. On every golden FDA and FIA line, bit for bit,
// policy by policy and for the line: PV.Annuitizations is Σ AnnuitizationAV
// × the discount at Timing.Annuitizations, in presentValues' order; the
// net cash flow is the one before less AnnuitizationAV, month by month; and
// the PV of the net outgo holds the benefits (ValueNetOutgo, at a uniform
// timing −Net × v^τ). A GLWB contract's annuitizations (livingAnnuitization)
// are paid the same way, at its account value at τ, and none once the rider
// pays.
func TestAnnuitizationIsACashFlow(t *testing.T) {
	annuitized, glwb := 0.0, 0.0
	for _, l := range goldenAnnuitizingLines(t) {
		agg := NewAggregate(l.e.Months())
		cf := l.e.NewCashFlows()
		for _, mp := range l.mps {
			s, err := l.e.ProjectInto(mp, cf)
			if err != nil {
				t.Fatalf("%s %s: %v", l.name, mp.ID, err)
			}
			agg.AddPolicy(cf, s)
			disc := cf.discountAt(cf.Timing.Annuitizations)
			pv := 0.0
			for t0 := range cf.InForce {
				pv += cf.AnnuitizationAV[t0] * disc[t0]
				if got, want := cf.Net(t0), netBefore(cf, t0)-cf.AnnuitizationAV[t0]; got != want {
					t.Fatalf("%s %s month %d: Net %v, want the old net less the annuitization benefits %v", l.name, mp.ID, t0+1, got, want)
				}
				annuitized += cf.AnnuitizationAV[t0]
				if cf.GLWB == nil {
					continue
				}
				if u := cf.GLWB.Utilisation[t0]; u > 0 && u < 1 {
					continue // two pools in force (glwbpools.go): each annuitizes at its own value (TestGLWBPoolsSplitCells)
				}
				// Through the rider: at the account value per contract at τ
				// (the death benefit), and none once it pays.
				if want := cf.Annuitizations[t0] * cf.DeathBenefit[t0]; math.Abs(cf.AnnuitizationAV[t0]-want) > 1e-12*math.Max(1, want) {
					t.Fatalf("%s %s month %d: GLWB annuitization benefits %v, want %v", l.name, mp.ID, t0+1, cf.AnnuitizationAV[t0], want)
				}
				// The rider pays the contracts from the month after their
				// exhaustion (whose payment is the part of that month's
				// guaranteed withdrawal the account value could not pay).
				if t0 > 0 && cf.AnnuityPayments[t0-1] > 0 && cf.Annuitizations[t0] != 0 {
					t.Fatalf("%s %s month %d: annuitizing while the rider pays", l.name, mp.ID, t0+1)
				}
				glwb += cf.AnnuitizationAV[t0]
			}
			if s.PV.Annuitizations != pv {
				t.Fatalf("%s %s: PV.Annuitizations %v, want %v", l.name, mp.ID, s.PV.Annuitizations, pv)
			}
			if tau, ok := cf.Timing.uniform(); ok {
				v := 1.0 / 1.05
				for t0 := range cf.InForce {
					if got, want := cf.ValueNetOutgo(t0, v), -cf.Net(t0)*math.Pow(v, tau); got != want {
						t.Fatalf("%s %s month %d: ValueNetOutgo %v, want %v", l.name, mp.ID, t0+1, got, want)
					}
				}
			}
		}
		for t0 := 0; t0 < agg.Len(); t0++ {
			if got, want := agg.Net(t0), aggregateNetBefore(agg, t0)-agg.AnnuitizationAV[t0]; got != want {
				t.Fatalf("%s month %d: aggregate Net %v, want %v", l.name, t0+1, got, want)
			}
		}
	}
	if annuitized == 0 || glwb == 0 {
		t.Fatalf("annuitization benefits %v, through a GLWB %v: the golden lines test nothing", annuitized, glwb)
	}
}

// Coinsurance and modco cede the treaty's share of the annuitization
// benefits, as they cede surrenders, in the ceded flows and PVs; the net
// PVs are gross less ceded. A 40% modco on the golden FIA lines.
func TestAnnuitizationCeded(t *testing.T) {
	ceded := 0.0
	for _, l := range goldenAnnuitizingLines(t) {
		if l.e.cfg.Product != ProductFIA {
			continue
		}
		tr := &reinsurance.Treaty{Name: "m", Form: reinsurance.Modco, QuotaShare: assumptions.Flat(0.4), Allowance: assumptions.Flat([]float64{}),
			ModcoRate: scenarios.RateSource{Rate: 0.04}}
		l.e.SetReserveBasis(testReserves{})
		if err := l.e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{tr}}); err != nil {
			t.Fatal(err)
		}
		for _, mp := range l.mps {
			r, err := l.e.Project(mp)
			if err != nil {
				t.Fatalf("%s %s: %v", l.name, mp.ID, err)
			}
			cf, c := &r.Flows, &r.Flows.Ceded[0]
			disc := cf.discountAt(cf.Timing.Annuitizations)
			pv := 0.0
			for t0 := range cf.InForce {
				if want := c.Share[t0] * cf.AnnuitizationAV[t0]; c.Annuitizations[t0] != want {
					t.Fatalf("%s %s month %d: ceded annuitization benefits %v, want %v", l.name, mp.ID, t0+1, c.Annuitizations[t0], want)
				}
				pv += c.Annuitizations[t0] * disc[t0]
				ceded += c.Annuitizations[t0]
			}
			if r.PV.Ceded.Annuitizations != pv || r.PV.Net().Annuitizations != r.PV.Annuitizations-pv {
				t.Fatalf("%s %s: ceded PV %v, net %v; want %v, %v", l.name, mp.ID, r.PV.Ceded.Annuitizations, r.PV.Net().Annuitizations, pv, r.PV.Annuitizations-pv)
			}
		}
	}
	if ceded == 0 {
		t.Fatal("no annuitization benefits ceded: the test tests nothing")
	}
}
