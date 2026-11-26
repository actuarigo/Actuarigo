package projection

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestRepairTraditionalPremiumHistory(t *testing.T) {
	for _, tc := range []struct {
		name, product                string
		mode                         PremiumMode
		premium, prior, lapse, rider float64
		roll, again                  int
		omit, paidUp                 bool
	}{
		{"term-rider", ProductTerm, Annual, 500, 500, 0, 100, 12, 12, false, false},
		{"term-interest", ProductTerm, Annual, 500, 500, 0, 100, 12, 12, false, false},
		{"wl-before-premium", ProductWholeLife, Annual, 100, 100, .12, 0, 1, 12, false, false},
		{"wl-high-lapse", ProductWholeLife, Annual, 100, 100, .8, 0, 1, 12, false, false},
		{"combined-rider-lapse", ProductTerm, Annual, 500, 500, .12, 100, 12, 12, false, false},
		{"monthly", ProductWholeLife, Monthly, 100, 1200, .12, 20, 2, 12, false, false},
		{"omitted-history", ProductWholeLife, Monthly, 100, 1200, .12, 20, 2, 12, true, false},
		{"paid-up", ProductWholeLife, "", 0, 1200, .12, 0, 2, 12, false, true},
		{"non-due", ProductWholeLife, Annual, 100, 100, .12, 0, 2, 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := basisWith(flatTable(t, .02))
			b.LapseByPolicyYear = assumptions.Flat([]float64{tc.lapse})
			b.LapseBeforePremium = true
			mp := ModelPoint{ID: tc.name, IssueAge: 40, IssueDate: time.Date(2005, 1, 1, 0, 0, 0, 0, time.UTC), Face: 1000,
				PolicyCount: 100, PremiumMode: tc.mode, PayYears: 20, ModalPremium: tc.premium, PremiumsPaid: ptr(tc.prior),
				Traditional: TraditionalTerms{ROP: true, ROPYears: 20, ROPPaidOn: ROPOnDeath}}
			if tc.product == ProductTerm {
				mp.Traditional.CoverageYears = 20
				mp.Traditional.ROPPaidOn = ROPAtExpiry
			}
			if tc.name == "term-interest" {
				mp.Traditional.ROPInterest = .12
			}
			if tc.omit {
				mp.PremiumsPaid = nil
			}
			if tc.paidUp {
				mp.PremiumMode, mp.PayYears = Annual, 2
				mp.IssueDate = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
			}
			if tc.rider > 0 {
				b.Riders = []*assumptions.Rider{{Name: "TERM", Kind: assumptions.RiderTerm, PremiumPctOfBase: assumptions.Flat(tc.rider / tc.premium)}}
				mp = attach(mp, "TERM", ptr(1000.0), nil)
			}
			e, err := NewEngine(b, Config{Product: tc.product, HorizonMonths: 229, ValuationDate: time.Date(2005, 12, 31, 0, 0, 0, 0, time.UTC)})
			if err != nil {
				t.Fatal(err)
			}
			baseEngine, err := e.ForRoll(tc.roll)
			if err != nil {
				t.Fatal(err)
			}
			base, err := baseEngine.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			records, err := e.RollRecord(&base.ModelPoint, &base, tc.roll)
			if err != nil || len(records) != 1 {
				t.Fatalf("roll: records %v error %v", records, err)
			}
			paid := tc.prior
			for m := 0; m < tc.roll; m++ {
				if (12+m)%tc.mode.MonthsBetweenPayments() == 0 && !tc.paidUp {
					paid += tc.premium
				}
			}
			if tc.omit {
				if records[0].PremiumsPaid != nil {
					t.Fatal("ordinary reconstructed history should retain a blank field")
				}
			} else {
				if records[0].PremiumsPaid == nil {
					t.Fatal("missing carried premium history")
				}
				if !near(*records[0].PremiumsPaid, paid, 1e-9) {
					t.Errorf("rolled history %g want %g base premiums per survivor", *records[0].PremiumsPaid, paid)
				}
			}
			resumed, err := e.Rolled(tc.roll)
			if err != nil {
				t.Fatal(err)
			}
			capture, err := resumed.ForRoll(tc.again)
			if err != nil {
				t.Fatal(err)
			}
			once, err := capture.Project(records[0])
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "term-rider" {
				last := 239 - 12 - tc.roll
				if !near(once.Flows.Maturities[last]/once.Flows.Expiries[last], 10000, 1e-8) {
					t.Errorf("resumed expiry ROP %g want 10000", once.Flows.Maturities[last]/once.Flows.Expiries[last])
				}
			}
			if tc.name == "wl-before-premium" && !near(once.Flows.DeathBenefit[11], 300, 1e-8) {
				t.Errorf("resumed anniversary ROP %g want 300", once.Flows.DeathBenefit[11])
			}
			records2, err := resumed.RollRecord(&once.ModelPoint, &once, tc.again)
			if err != nil || len(records2) != 1 {
				t.Fatalf("second roll: records %v error %v", records2, err)
			}
			twiceEngine, err := resumed.Rolled(tc.again)
			if err != nil {
				t.Fatal(err)
			}
			twice, err := twiceEngine.Project(records2[0])
			if err != nil {
				t.Fatal(err)
			}
			for i, candidate := range []Result{once, twice} {
				offset := tc.roll
				if i == 1 {
					offset += tc.again
				}
				for m := range candidate.Flows.DeathBenefit {
					for label, values := range map[string][2]float64{
						"ROP benefit": {candidate.Flows.DeathBenefit[m], base.Flows.DeathBenefit[offset+m]},
						"premium":     {candidate.Flows.Premiums[m], base.Flows.Premiums[offset+m]},
						"maturity":    {candidate.Flows.Maturities[m], base.Flows.Maturities[offset+m]},
					} {
						if !near(values[0], values[1], 1e-7) {
							t.Fatalf("roll%d month%d %s: %g want %g", i+1, m, label, values[0], values[1])
						}
					}
				}
			}
			if tc.name == "term-rider" {
				last := 239 - 12
				if !near(base.Flows.Maturities[last]/base.Flows.Expiries[last], 10000, 1e-8) {
					t.Fatalf("base expiry ROP %g", base.Flows.Maturities[last]/base.Flows.Expiries[last])
				}
			}
		})
	}
}

func TestRepairTraditionalPremiumHistoryAlreadyPaid(t *testing.T) {
	for _, mode := range []PremiumMode{Single, Monthly} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			b := basisWith(flatTable(t, 0))
			mp := ModelPoint{ID: "already-paid", IssueAge: 40, IssueDate: time.Date(2005, 1, 1, 0, 0, 0, 0, time.UTC), Face: 1000,
				PolicyCount: 100, PremiumMode: mode, PayYears: 20, ModalPremium: 100, PremiumsPaid: ptr(100.0)}
			if mode == Single {
				mp.PayYears = 1
			}
			e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 3, ValuationDate: time.Date(2005, 1, 15, 0, 0, 0, 0, time.UTC)})
			if err != nil {
				t.Fatal(err)
			}
			e, err = e.ForRoll(1)
			if err != nil {
				t.Fatal(err)
			}
			r, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			records, err := e.RollRecord(&r.ModelPoint, &r, 1)
			if err != nil || len(records) != 1 {
				t.Fatalf("roll %v: %v", records, err)
			}
			if r.Flows.PremiumDue[0] || r.Flows.Premiums[0] != 0 || *records[0].PremiumsPaid != 100 {
				t.Fatalf("already-paid premium counted twice: %v, %g", r.Flows.PremiumDue[0], *records[0].PremiumsPaid)
			}
			mp.PolicyCount = 0
			empty, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			out, err := e.RollRecord(&empty.ModelPoint, &empty, 1)
			if err != nil || len(out) != 0 {
				t.Fatalf("zero survivors: %v %v", out, err)
			}
		})
	}
}

func TestRepairTraditionalPremiumHistoryBufferReset(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 3})
	if err != nil {
		t.Fatal(err)
	}
	roll, err := e.ForRoll(1)
	if err != nil {
		t.Fatal(err)
	}
	mp := ModelPoint{ID: "history", IssueAge: 40, Face: 1000, PolicyCount: 100, DurationMonths: 12,
		PremiumMode: Annual, PayYears: 20, ModalPremium: 100, PremiumsPaid: ptr(100.0)}
	cf := e.NewCashFlows()
	for _, prior := range []float64{100, 250} {
		mp.PremiumsPaid = ptr(prior)
		if _, err := roll.ProjectInto(mp, cf); err != nil {
			t.Fatal(err)
		}
		if cf.RolledPremiumsMonth != 1 || cf.RolledPremiumsPaid != prior+100 {
			t.Fatalf("capture leaked prior policy state: month %d paid %g", cf.RolledPremiumsMonth, cf.RolledPremiumsPaid)
		}
	}
	summary, err := e.ProjectInto(mp, cf)
	if err != nil {
		t.Fatal(err)
	}
	if cf.RolledPremiumsMonth != 0 || cf.RolledPremiumsPaid != 0 {
		t.Fatal("ordinary projection retained a roll's capture")
	}
	r := Result{Summary: summary, Flows: *cf}
	_, err = e.RollRecord(&summary.ModelPoint, &r, 1)
	if err == nil || !strings.Contains(err.Error(), "Engine.ForRoll") {
		t.Fatalf("stale capture accepted: %v", err)
	}
}

func TestRepairTraditionalPremiumHistoryExcludesCIResidual(t *testing.T) {
	b := basisWith(flatTable(t, .02))
	b.Riders = []*assumptions.Rider{ciRider(t, ".2", true, true)}
	mp := ModelPoint{ID: "residual-history", IssueAge: 40, Face: 1000, PolicyCount: 100, DurationMonths: 12,
		PremiumMode: Monthly, PayYears: 20, ModalPremium: 100, PremiumsPaid: ptr(1200.0)}
	mp = attach(mp, "CI", ptr(.5), nil)
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 4})
	if err != nil {
		t.Fatal(err)
	}
	e, err = e.ForRoll(2)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.Riders.ResidualInForce[1] <= 0 || r.Flows.Premiums[1]/r.Flows.InForce[1] <= 100 {
		t.Fatal("fixture lacks separately paying CI residual lives")
	}
	if r.Flows.RolledPremiumsMonth != 2 || r.Flows.RolledPremiumsPaid != 1400 {
		t.Fatalf("residual premiums entered base history: %g", r.Flows.RolledPremiumsPaid)
	}
	if _, err := e.RollRecord(&r.ModelPoint, &r, 2); err == nil || !strings.Contains(err.Error(), "residual group") {
		t.Fatalf("existing residual snapshot limitation lost: %v", err)
	}
}
