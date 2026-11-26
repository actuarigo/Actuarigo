package reserves

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func checkAF2RecordRefusal(t *testing.T, rb *Basis, e *projection.Engine, b *assumptions.Basis, mp *projection.ModelPoint, want string) {
	t.Helper()
	refusal := rb.RecordRefusalWithEngine(mp, func() (*assumptions.PolicyBasis, bool) {
		pb, err := b.For(mp.Policy())
		if err != nil {
			t.Fatal(err)
		}
		return &pb, true
	}, nil, e)
	if want == "" {
		if refusal != nil {
			t.Fatalf("eligible record refused before projection: %v", refusal)
		}
		return
	}
	if refusal == nil || refusal.Error() != want {
		t.Fatalf("record refusal before projection: got %v, want %q", refusal, want)
	}
}

func TestUSStatExtendedTermRefusal(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// An election is unsafe even if the projection's current lapse basis
	// produces no conversions.
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	vb, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", methodCRVM, "cash_value_floor: true"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(loadNF(t))
	rb := &Basis{ReserveBasis: &USStat{basis: vb, product: projection.ProductWholeLife}}
	e.SetReserveBasis(rb)
	mp := projection.ModelPoint{ID: "etistat", IssueAge: 45, Sex: assumptions.Male, IssueDate: date(t, "2016-02-01"), Face: 1000, PolicyCount: 1, PayYears: 55, PremiumMode: projection.Annual}
	checkAF2RecordRefusal(t, rb, e, b, &mp, "")
	if _, err := e.Project(mp); err != nil {
		t.Fatalf("cash surrender only: %v", err)
	}

	want := "The US statutory reserve does not value policies on extended term insurance yet. Their reserve would be zero."
	for _, tc := range []struct {
		name                     string
		mode                     projection.PremiumMode
		payYears                 int
		issueDate, valuationDate string
		beforePremium, refused   bool
	}{
		{"single premium", projection.Single, 1, "2016-02-01", "2026-01-31", false, false},
		{"paid up at anniversary", projection.Annual, 10, "2016-02-01", "2026-01-31", false, false},
		{"last month after premium", projection.Monthly, 10, "2016-03-01", "2026-01-31", false, false},
		{"last month before premium", projection.Monthly, 10, "2016-03-01", "2026-01-31", true, true},
		{"last month premium already paid", projection.Monthly, 10, "2016-03-01", "2026-02-15", true, false},
		{"last month no quarterly premium due", projection.Quarterly, 10, "2016-03-01", "2026-01-31", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 12, ValuationDate: date(t, tc.valuationDate)})
			if err != nil {
				t.Fatal(err)
			}
			e.SetNonforfeitureBasis(loadNF(t))
			e.SetReserveBasis(rb)
			policy := mp
			policy.PremiumMode, policy.PayYears, policy.ModalPremium = tc.mode, tc.payYears, 500
			policy.IssueDate = date(t, tc.issueDate)
			b.LapseBeforePremium = tc.beforePremium
			b.ETIElection = assumptions.Flat(0.0)
			plain, err := e.Project(policy)
			if err != nil {
				t.Fatal(err)
			}
			if plain.Summary.OpeningReserve <= 0 {
				t.Fatalf("control opening reserve = %g, want positive", plain.Summary.OpeningReserve)
			}

			b.ETIElection = assumptions.Flat(1.0)
			if tc.refused {
				checkAF2RecordRefusal(t, rb, e, b, &policy, want)
				var typed *Refusal
				if _, err := e.Project(policy); !errors.As(err, &typed) || typed.Error() != want {
					t.Fatalf("eligible last premium still due: got %v, want %q", err, want)
				}
				return
			}

			checkAF2RecordRefusal(t, rb, e, b, &policy, "")
			got, err := e.Project(policy)
			if err != nil {
				t.Fatal(err)
			}
			if got.Summary.OpeningReserve != plain.Summary.OpeningReserve || !slices.Equal(got.Flows.Reserves, plain.Flows.Reserves) {
				t.Fatal("ineligible ETI election changed the statutory reserve")
			}
		})
	}
	b.LapseBeforePremium = false

	// Annual-end death NSP of the remaining five-year term, using the
	// mortality CSV directly. The rejected opening reserve used to be zero.
	check(t, "independent remaining term NSP", 1000*handPUANSP(t, 55, 5, 0, .045), 55.728548216, 1e-8)
	b.ETIElection = assumptions.Flat(1.0)
	checkAF2RecordRefusal(t, rb, e, b, &mp, want)
	var typed *Refusal
	if _, err := e.Project(mp); !errors.As(err, &typed) || typed.Error() != want {
		t.Fatalf("positive election: got %v, want %q", err, want)
	}
	mp.PremiumMode, mp.PayYears = projection.Single, 1
	mp.Traditional.ETI = &projection.ETIStatus{Amount: 1000, ExpiryMonth: 180}
	checkAF2RecordRefusal(t, rb, e, b, &mp, want)
	if _, err := e.Project(mp); !errors.As(err, &typed) || typed.Error() != want {
		t.Fatalf("opening extended term: got %v, want %q", err, want)
	}
}

func TestUSStatAttachedRiders(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	other, err := assumptions.LoadBasis("../testdata/riders_preneed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b.Riders = append(b.Riders, other.Riders...)
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	for _, life := range []assumptions.RiderLife{assumptions.LifeInsured, assumptions.LifeSecondary} {
		rider := &assumptions.Rider{
			Name: string(life), Kind: assumptions.RiderTerm, Life: life, TermYears: 20, PremiumYears: 1,
			PremiumPctOfBase: assumptions.Flat(.1),
		}
		if life == assumptions.LifeSecondary {
			rider.ToAge = 65
		}
		b.Riders = append(b.Riders, rider)
	}
	mp := projection.ModelPoint{ID: "paid-rider", IssueAge: 45, Sex: assumptions.Male, IssueDate: date(t, "2016-02-01"), Face: 100000, PolicyCount: 1, PremiumMode: projection.Single, PayYears: 1, ModalPremium: 30000}
	check(t, "independent remaining rider NSP", 10000*handPUANSP(t, 55, 10, 0, .045), 1196.953107955, 1e-8)
	for _, method := range []string{methodCRVM, methodVM20NPR} {
		t.Run(method, func(t *testing.T) {
			base := &Basis{ReserveBasis: parStat(t, projection.ProductWholeLife, method, "timing: terminal_interpolated")}
			rb := base.ForLineAssumptions(b)
			e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
			if err != nil {
				t.Fatal(err)
			}
			e.SetReserveBasis(rb)
			plain, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			if method == methodCRVM {
				check(t, "independent base opening reserve", plain.Summary.OpeningReserve, 100000*handPUANSP(t, 55, 0, 0, .045), 1e-7)
			}
			if notes := rb.RecordNotes(); len(notes) != 0 {
				t.Fatalf("record without riders gave notes: %v", notes)
			}

			want := "The US statutory reserve values the base policy only. A term rider attached to this policy would hold no reserve."
			amount := 10000.0
			for _, life := range []assumptions.RiderLife{assumptions.LifeInsured, assumptions.LifeSecondary} {
				with := mp
				with.Riders.Attached = []projection.RiderAttachment{{Name: string(life), Amount: &amount}}
				if life == assumptions.LifeSecondary {
					with.Riders.Life = &projection.SecondaryLife{IssueAge: 45, Sex: assumptions.Female}
				}
				checkAF2RecordRefusal(t, rb, e, b, &with, want)
				var typed *Refusal
				if _, err := e.Project(with); !errors.As(err, &typed) || typed.Error() != want {
					t.Fatalf("%s term rider: got %v, want %q", life, err, want)
				}
			}
			for _, life := range []assumptions.RiderLife{assumptions.LifeInsured, assumptions.LifeSecondary} {
				expired := mp
				if life == assumptions.LifeInsured {
					expired.IssueDate = date(t, "2006-02-01") // exactly 20 policy years completed
				}
				expiredPlain, err := e.Project(expired)
				if err != nil {
					t.Fatal(err)
				}
				expired.Riders.Attached = []projection.RiderAttachment{{Name: string(life), Amount: &amount}}
				if life == assumptions.LifeSecondary {
					expired.Riders.Life = &projection.SecondaryLife{IssueAge: 55, Sex: assumptions.Female} // exactly age 65
				}
				checkAF2RecordRefusal(t, rb, e, b, &expired, "")
				value, err := e.Project(expired)
				if err != nil {
					t.Fatal(err)
				}
				if value.Summary.OpeningReserve != expiredPlain.Summary.OpeningReserve || !slices.Equal(value.Flows.Reserves, expiredPlain.Flows.Reserves) {
					t.Fatalf("an expired %s term rider changed the statutory reserve", life)
				}
			}

			with := mp
			with.Records = 2 // grouped in-force records
			with.Riders.Attached = []projection.RiderAttachment{{Name: "ADB", Amount: &amount}, {Name: "WP"}}
			checkAF2RecordRefusal(t, rb, e, b, &with, "")
			value, err := e.Project(with)
			if err != nil {
				t.Fatal(err)
			}
			if value.Summary.OpeningReserve != plain.Summary.OpeningReserve || !slices.Equal(value.Flows.Reserves, plain.Flows.Reserves) {
				t.Fatalf("accepted attached riders changed the base reserve")
			}
			with.Records = 0
			if _, err := e.Project(with); err != nil {
				t.Fatal(err)
			}
			const note = "The US statutory reserve is the base policy's. These riders' reserves are not included. (3 records)"
			if notes := rb.RecordNotes(); len(notes) != 1 || notes[0] != note {
				t.Fatalf("wanted one counted note, got %v", notes)
			}
			if notes := base.ForLineAssumptions(b).RecordNotes(); len(notes) != 0 {
				t.Fatalf("another line inherits rider note: %v", notes)
			}
			rb.ResetRecordNotes()
			if notes := rb.RecordNotes(); len(notes) != 0 {
				t.Fatalf("rider note survived reset: %v", notes)
			}
		})
	}
}

func TestVM20TermIssueCashValueSizeRefusal(t *testing.T) {
	mp := vm20Point(t, 35, 500000, []float64{0, 700, 700})
	pb := vm20Basis(t, "0.045", "timing: terminal_interpolated", &mp)
	for _, years := range []int{155, 1_000_000_000, math.MaxInt} {
		mp.Traditional.CoverageYears = years
		for _, values := range [][]float64{nil, {0}} {
			cv := func(months int) ([]float64, error) {
				if months != 0 {
					t.Fatalf("%d years requested %d months before the size check", years, months)
				}
				return values, nil
			}
			_, err := (usStatVM20NPR{}).monthEndValues(&mp, pb, 12, nil, cv)
			if values == nil {
				if err != nil {
					t.Fatalf("%d years with no cash value schedule: %v", years, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "over the limit of 150") {
				t.Fatalf("%d years with a cash value schedule: %v", years, err)
			}
		}
	}

	// Coverage ends at the earlier of the two contract terms. An oversized
	// later term must not hide a valid earlier term.
	mp.Traditional.CoverageToAge = 55
	_, err := termIssueCashValues(&mp, 120, func(months int) ([]float64, error) {
		if months != 240 {
			t.Fatalf("requested %d months, want the earlier end at age 55", months)
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// The size check governs the additional cash-value scan and preserves
	// months already required by an unusually long statutory stream.
	mp.Traditional.CoverageYears, mp.Traditional.CoverageToAge = 155, 0
	_, err = termIssueCashValues(&mp, 1872, func(months int) ([]float64, error) {
		if months != 1872 {
			t.Fatalf("requested %d months, want the existing statutory stream", months)
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestVM20TermFutureSurrenderRefusal(t *testing.T) {
	const n, face, interest = 20, 500000.0, .045
	const surrenderYear, surrenderValue = 15, 50000.0
	gross := make([]float64, n+1)
	for year := 1; year <= n; year++ {
		gross[year] = 700
	}
	mp := vm20Point(t, 35, face, gross)
	const opts = "timing: terminal_interpolated, deferred_premium_asset: false"

	// VM-20 3.B.7. Compute the annual benefit and premium PVs without
	// calling the reserve method. Death is uniform, and surrender is paid
	// at year-end to the prescribed lapses after deaths.
	table := cso17Rates(t)
	netReserve := func(cashValue float64) float64 {
		d := 1 / (1 + interest)
		deathFactor := interest / math.Log1p(interest)
		var benefit, premium [n + 1]float64
		for year := n; year >= 1; year-- {
			lapse := .06
			if year == n {
				lapse = 0
			}
			q := table.Qx(35, year)
			continuation := (1 - q) * (1 - lapse) * d
			benefit[year-1] = q*face*d*deathFactor + continuation*benefit[year]
			if year == surrenderYear {
				benefit[year-1] += (1 - q) * lapse * cashValue * d
			}
			weight := gross[year]
			switch {
			case year == 1:
				weight = 0
			case year <= 5:
				weight *= .9
			}
			premium[year-1] = weight + continuation*premium[year]
		}
		netPercentage := (benefit[0] + 2.5*face/1000) / premium[0]
		return math.Max(0, benefit[10]-netPercentage*premium[10])
	}
	check(t, "independent NPR without surrenders", netReserve(0), 971.362654110, 1e-8)
	check(t, "independent NPR with surrenders", netReserve(surrenderValue), 2277.230206416, 1e-8)

	mortality, err := assumptions.LoadSelectUltimateCSV(cso17)
	if err != nil {
		t.Fatal(err)
	}
	b := &assumptions.Basis{MortalityTable: assumptions.Flat(mortality), MortalityScalar: assumptions.Flat(1.0), LapseByPolicyYear: assumptions.Flat([]float64{.06}), DiscountRate: interest}
	// Only project a year from duration 120. The nonzero surrender value
	// lies outside that horizon and must still refuse the record.
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductTerm, HorizonMonths: 12, ValuationDate: date(t, "2030-12-31")})
	if err != nil {
		t.Fatal(err)
	}
	termBasis := func(method string) *USStat {
		t.Helper()
		basis, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", method, opts))
		if err != nil {
			t.Fatal(err)
		}
		return &USStat{basis: basis, product: projection.ProductTerm}
	}
	rb := &Basis{ReserveBasis: termBasis(methodVM20NPR)}
	e.SetReserveBasis(rb)
	checkAF2RecordRefusal(t, rb, e, b, &mp, "") // no source
	for _, cashValue := range []float64{0, surrenderValue} {
		values := make(assumptions.RepeatingVector, n)
		values[surrenderYear-1] = cashValue / face
		if err := e.SetCashValueBasis(projection.CashValueBasis{Paid: projection.PctOfFace{ByPolicyYear: values}}); err != nil {
			t.Fatal(err)
		}
		r, err := e.Project(mp)
		if cashValue == 0 {
			checkAF2RecordRefusal(t, rb, e, b, &mp, "")
			if err != nil {
				t.Fatal(err)
			}
			check(t, "opening NPR with zero surrender values", r.Summary.OpeningReserve, netReserve(0), 1e-7)
		} else {
			const want = "The VM-20 net premium reserve for term does not include cash surrender values yet."
			checkAF2RecordRefusal(t, rb, e, b, &mp, want)
			var typed *Refusal
			if !errors.As(err, &typed) || typed.Error() != want {
				t.Fatalf("future surrender value: got %v, want %q", err, want)
			}
		}
	}
	legacy := &Basis{ReserveBasis: termBasis(methodCRVM)}
	e.SetReserveBasis(legacy)
	checkAF2RecordRefusal(t, legacy, e, b, &mp, "")
	if _, err := e.Project(mp); err != nil {
		t.Fatalf("legacy term with cash values: %v", err)
	}
}

func TestVM20TermSurrenderAfterValuationTableEnd(t *testing.T) {
	// A 20-year contract issued at age 90 is still on cover in year 15,
	// past the 1980 CSO table's last age of 99.
	gross := make([]float64, 21)
	for year := 1; year < len(gross); year++ {
		gross[year] = 700
	}
	mp := vm20Point(t, 90, 500000, gross)
	basis, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso80, "0.045", methodVM20NPR, "timing: terminal_interpolated"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := basis.resolve(projection.ProductTerm, &mp)
	if err != nil {
		t.Fatal(err)
	}
	const surrenderMonth = 180
	cv := func(months int) ([]float64, error) {
		values := make([]float64, months+1)
		if months >= surrenderMonth {
			values[surrenderMonth] = 50000
		}
		return values, nil
	}
	_, err = usStatVM20NPR{}.monthEndValues(&mp, pb, 12, nil, cv)
	const want = "The VM-20 net premium reserve for term does not include cash surrender values yet."
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("surrender value beyond the valuation table: got %v, want %q", err, want)
	}
}

func TestUSStatMidTerminalBasisRefusal(t *testing.T) {
	const want = "The mid-terminal reserve is not offered until its unearned premium reserve is built. Use the interpolated terminal reserve with unearned premium, or the mean reserve."
	for _, timing := range []string{"mid_terminal", "' MID_TERMINAL '"} {
		_, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", methodCRVM, "timing: "+timing))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("mid-terminal timing: got %v, want %q", err, want)
		}
	}

	// SSAP 51 paragraph 28. Rebuild the audit's annual-pay FPT control
	// from the mortality sum. For whole life, A + d ä = 1.
	const interest = .045
	annuity := func(insurance float64) float64 { return (1 - insurance) * (1 + interest) / interest }
	issueRenewal := handPUANSP(t, 46, 0, 0, interest)
	beta := 1000 * issueRenewal / annuity(issueRenewal)
	terminal := func(age int) float64 {
		insurance := handPUANSP(t, age, 0, 0, interest)
		return 1000*insurance - beta*annuity(insurance)
	}
	mid := (terminal(55) + terminal(56)) / 2
	check(t, "independent mid-terminal reserve, month 126", mid, 167.946808528, 1e-8)
	check(t, "independent half-year unearned premium", beta/2, 10.089724148, 1e-8)
	check(t, "independent combined amount", mid+beta/2, 178.036532675, 1e-8)
}
