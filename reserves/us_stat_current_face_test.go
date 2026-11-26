package reserves

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func currentFacePreneedProjector(t *testing.T, options string) func(projection.ModelPoint) projection.Result {
	t.Helper()
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	b := &assumptions.Basis{MortalityTable: assumptions.Flat(tbl), MortalityScalar: assumptions.Flat(1.0), LapseByPolicyYear: assumptions.Flat([]float64{0}), DiscountRate: 0.035}
	rbfile := filepath.Join(t.TempDir(), "reserve.yaml")
	if err := os.WriteFile(rbfile, []byte("method: us_stat\nvaluation_basis: "+lifeBasisFile(t, projection.ProductPreneed, cso80, "0.035", "crvm", options)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(rbfile)
	if err != nil {
		t.Fatal(err)
	}
	return func(mp projection.ModelPoint) projection.Result {
		e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductPreneed, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(rb.ForProduct(projection.ProductPreneed).ReserveBasis)
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
}

func TestPreneedVestedGrowth(t *testing.T) {
	project := currentFacePreneedProjector(t, "timing: terminal_interpolated")
	mp := projection.ModelPoint{ID: "vested", IssueAge: 60, IssueDate: date(t, "2024-02-01"), Face: 1100, FaceGrowth: .10, PolicyCount: 1, PremiumMode: projection.Single, PayYears: 1, ModalPremium: 700, Traditional: projection.TraditionalTerms{FacePattern: &projection.FacePattern{ToPolicyYear: 1}}}
	grown := project(mp)
	mp.ID = "flat"
	mp.FaceGrowth = 0
	mp.Traditional.FacePattern = nil
	flat := project(mp)
	t.Logf("grown duration=%d face=%.9f deathBenefit=%.9f openingReserve=%.9f month1Reserve=%.9f; flat same-current-face deathBenefit=%.9f openingReserve=%.9f month1Reserve=%.9f", grown.ModelPoint.DurationMonths, grown.Flows.Face[0], grown.Flows.DeathBenefit[0], grown.Summary.OpeningReserve, grown.Flows.Reserves[0], flat.Flows.DeathBenefit[0], flat.Summary.OpeningReserve, flat.Flows.Reserves[0])
	check(t, "current face first month", grown.Flows.Reserves[0], 654.952992121, 1e-8)
	if math.Abs(grown.Summary.OpeningReserve-flat.Summary.OpeningReserve) > 1e-8 {
		t.Errorf("identical paid-up future cover receives different reserve because vested growth was discarded")
	}
	for _, mode := range []projection.PremiumMode{projection.Annual, projection.Monthly} {
		mp.ID = "premium-paying"
		mp.PremiumMode, mp.PayYears, mp.ModalPremium = mode, 10, 70
		mp.FaceGrowth = .10
		mp.Traditional.FacePattern = &projection.FacePattern{ToPolicyYear: 1}
		grown = project(mp)
		mp.FaceGrowth, mp.Traditional.FacePattern = 0, nil
		flat = project(mp)
		t.Logf("premium mode=%s grown opening=%.12f control opening=%.12f", mode, grown.Summary.OpeningReserve, flat.Summary.OpeningReserve)
		check(t, "premium-paying opening", grown.Summary.OpeningReserve, flat.Summary.OpeningReserve, 0)
		for k := range grown.Flows.Reserves {
			check(t, "premium-paying month-end", grown.Flows.Reserves[k], flat.Flows.Reserves[k], 0)
		}
	}

}

// Compare the grown policy to level-face controls at the original and current
// face, keeping the annual contract premium at 75 in all cases. The issue-face
// control reproduces the historical statutory benefit stream.
func TestPreneedVestedGrowthDeficiency(t *testing.T) {
	const rate, gross, payYears = 0.035, 75.0, 10
	raw, err := loadValuationTable(cso80)
	if err != nil {
		t.Fatal(err)
	}
	table := maleBlock(t, raw)
	forward := func(age, payYears int) (benefits, annuity float64) {
		weight := 1.0
		for year := 0; age+year <= table.LastAge(); year++ {
			q := table.Qx(age+year, 1)
			benefits += weight * q / (1 + rate)
			if year < payYears {
				annuity += weight
			}
			weight *= (1 - q) / (1 + rate)
		}
		return benefits, annuity
	}

	issueBenefit, issueAnnuity := forward(60, payYears)
	capBenefit, capAnnuity := forward(61, 19)
	firstYear := table.Qx(60, 1) / (1 + rate)
	allowance := math.Max(0, math.Min((issueBenefit-firstYear)/(issueAnnuity-1), capBenefit/capAnnuity)-firstYear)
	renewalPerDollar := (issueBenefit + allowance) / issueAnnuity
	benefits2, annuity2 := forward(62, payYears-2)
	benefits3, annuity3 := forward(63, payYears-3)

	mp := projection.ModelPoint{ID: "growth-svl", IssueAge: 60, IssueDate: date(t, "2024-02-01"), PolicyCount: 1,
		PremiumMode: projection.Annual, PayYears: payYears, ModalPremium: gross}
	for _, convention := range []string{"terminal_interpolated", "terminal_interpolated_plus_unearned", "mean"} {
		t.Run(convention, func(t *testing.T) {
			basic := currentFacePreneedProjector(t, "timing: "+convention)
			withSVL := currentFacePreneedProjector(t, "timing: "+convention+", deficiency: svl")
			for _, face := range []float64{1000, 1100} {
				mp.Face = face
				noDeficiency, svl := basic(mp), withSVL(mp)
				net := renewalPerDollar * face
				v2, v3 := face*benefits2-net*annuity2, face*benefits3-net*annuity3
				d2, d3 := math.Max(0, net-gross)*annuity2, math.Max(0, net-gross)*annuity3
				wantOpening, wantOpeningD := v2, d2
				firstMonth, firstMonthD := (11*v2+v3)/12, (11*d2+d3)/12
				switch convention {
				case "terminal_interpolated_plus_unearned":
					firstMonth += 11 * net / 12
				case "mean":
					// At opening the year-2 mean uses the year-1 terminal value.
					benefits1, annuity1 := forward(61, payYears-1)
					v1 := face*benefits1 - net*annuity1
					d1 := math.Max(0, net-gross) * annuity1
					wantOpening, wantOpeningD = (v1+net+v2)/2, (d1+d2)/2
					firstMonth, firstMonthD = (v2+net+v3)/2, (d2+d3)/2
				}
				check(t, "basic opening", noDeficiency.Summary.OpeningReserve, wantOpening, 1e-8)
				check(t, "SVL opening", svl.Summary.OpeningReserve, wantOpening+wantOpeningD, 1e-8)
				inForce := inForceAtEnd(&svl.Flows, 0)
				if !(inForce > 0) {
					t.Fatalf("expected surviving policies at first month-end, got %g", inForce)
				}
				check(t, "basic first month per policy", noDeficiency.Flows.Reserves[0]/inForce, firstMonth, 1e-8)
				check(t, "SVL first month per policy", svl.Flows.Reserves[0]/inForce, firstMonth+firstMonthD, 1e-8)
				check(t, "deficiency first month per policy", svl.Flows.DeficiencyReserves[0]/inForce, firstMonthD, 1e-8)
				t.Logf("face %.0f gross %.2f renewal net %.9f opening basic %.9f deficiency %.9f SVL %.9f; first month per policy basic %.9f deficiency %.9f SVL %.9f",
					face, gross, net, noDeficiency.Summary.OpeningReserve, svl.Summary.OpeningReserve-noDeficiency.Summary.OpeningReserve,
					svl.Summary.OpeningReserve, noDeficiency.Flows.Reserves[0]/inForce, svl.Flows.DeficiencyReserves[0]/inForce, svl.Flows.Reserves[0]/inForce)
				if face == 1100 {
					grown := mp
					grown.FaceGrowth = .10
					grown.Traditional.FacePattern = &projection.FacePattern{ToPolicyYear: 1}
					gotBasic, gotSVL := basic(grown), withSVL(grown)
					check(t, "grown basic opening", gotBasic.Summary.OpeningReserve, wantOpening, 1e-8)
					check(t, "grown SVL opening", gotSVL.Summary.OpeningReserve, wantOpening+wantOpeningD, 1e-8)
					grownInForce := inForceAtEnd(&gotSVL.Flows, 0)
					if !(grownInForce > 0) {
						t.Fatalf("expected surviving grown-face policies at first month-end, got %g", grownInForce)
					}
					check(t, "grown basic first month", gotBasic.Flows.Reserves[0]/grownInForce, firstMonth, 1e-8)
					check(t, "grown SVL first month", gotSVL.Flows.Reserves[0]/grownInForce, firstMonth+firstMonthD, 1e-8)
					check(t, "grown first month deficiency", gotSVL.Flows.DeficiencyReserves[0]/grownInForce, firstMonthD, 1e-8)
				}
			}
		})
	}
}

// The level-face option is inert for un-grown and scheduled records. SNFL
// retains the issue-face stream, independently of statutory caller behavior.
func TestCurrentFaceStreamCompatibility(t *testing.T) {
	r := loadNF(t)
	r.includeFaceGrowth = false
	for _, mp := range []projection.ModelPoint{
		{IssueAge: 60, IssueDate: date(t, "2024-02-01"), Face: 1100, DurationMonths: 24, PaidMonths: 24, PremiumMode: projection.Annual, PayYears: 10},
		{IssueAge: 60, IssueDate: date(t, "2024-02-01"), Face: 1100, FaceGrowth: .1, DurationMonths: 24, PaidMonths: 24, PremiumMode: projection.Annual, PayYears: 10, Traditional: projection.TraditionalTerms{FacePattern: &projection.FacePattern{ByPolicyYear: []float64{1, 1.05, 1.1, 1.2}}}},
	} {
		b, err := findBand(r.bands, mp.IssueDate)
		if err != nil {
			t.Fatal(err)
		}
		old, err := buildStream(&mp, b, 0, false, r.deathTiming)
		if err != nil {
			t.Fatal(err)
		}
		current, err := buildStreamWithFace(&mp, b, 0, false, r.deathTiming, true)
		if err != nil {
			t.Fatal(err)
		}
		for k := range old.db {
			check(t, "unchanged face", current.face[k], old.face[k], 0)
			check(t, "unchanged death benefit", current.db[k], old.db[k], 0)
		}
	}
}

// Report the approved decision to retain SNFL's existing interpretation.
// Turning growth off on a copy supplies a level face without changing the
// nonforfeiture implementation. This is a sensitivity, not a second method.
func TestPreneedSNFLCurrentFaceSensitivity(t *testing.T) {
	f, err := os.Open("../testdata/modelpoints.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	layout, err := projection.LoadInforceLayout("../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := projection.ReadInforce(f, layout, projection.ProductPreneed)
	if err != nil {
		t.Fatal(err)
	}
	nf := loadNF(t)
	nf.includeFaceGrowth = false
	valuation := date(t, "2026-01-31")
	for _, mp := range rows {
		mp.DurationMonths = projection.ValuationDuration(mp.IssueDate, valuation)
		mp.PaidMonths = projection.ValuationPaidMonths(mp.IssueDate, valuation)
		if mp.FaceGrowth == 0 || mp.FaceAt(0) == mp.Face {
			continue
		}
		issue := nfSchedule(t, nf, mp, 12)
		level := mp
		level.FaceGrowth, level.Traditional.FacePattern = 0, nil
		current := nfSchedule(t, nf, level, 12)
		t.Logf("%s duration=%d issue-stream cash value=%.12f level-stream cash value=%.12f difference=%.12f", mp.ID, mp.DurationMonths, issue.CashValue[0], current.CashValue[0], current.CashValue[0]-issue.CashValue[0])

	}
}

func TestPreneedCurrentFacePaidUpClosedForm(t *testing.T) {
	project := currentFacePreneedProjector(t, "timing: terminal_interpolated")
	mp := projection.ModelPoint{ID: "closed-form", IssueAge: 60, IssueDate: date(t, "2024-02-01"), Face: 1100, FaceGrowth: .10, PolicyCount: 1, PremiumMode: projection.Single, PayYears: 1, ModalPremium: 700, Traditional: projection.TraditionalTerms{FacePattern: &projection.FacePattern{ToPolicyYear: 1}}}
	grown := project(mp)
	tblRaw, er := loadValuationTable(cso80)
	if er != nil {
		t.Fatal(er)
	}
	tab := maleBlock(t, tblRaw)
	surv, pv := 1.0, 0.0
	for y := 0; y <= tab.LastAge()-62; y++ {
		q := tab.Qx(62+y, 1)
		pv += surv * q * 1100 * math.Pow(1.035, -float64(y+1))
		surv *= 1 - q
	}
	check(t, "current face opening reserve", grown.Summary.OpeningReserve, pv, 1e-8)
	t.Logf("independent forward annual NSP on current level paid-up benefit=%.9f shortfall=%.9f", pv, pv-grown.Summary.OpeningReserve)
}

func preneedTableEndRecord(t *testing.T) (string, projection.ModelPoint) {
	t.Helper()
	table := filepath.Join(t.TempDir(), "mortality_alb.csv")
	mortality := "sex,attained_age,rate\n"
	for age := 60; age < 100; age++ {
		mortality += fmt.Sprintf("M,%d,0.01\nF,%d,0.01\n", age, age)
	}
	mortality += "M,100,1\nF,100,1\n"
	if err := os.WriteFile(table, []byte(mortality), 0600); err != nil {
		t.Fatal(err)
	}
	return table, projection.ModelPoint{
		ID: "vested", IssueAge: 60, IssueDate: date(t, "1985-02-01"),
		DurationMonths: 492, PaidMonths: 492, Face: 1100, FaceGrowth: .1,
		PremiumMode: projection.Single, PayYears: 1, ModalPremium: 700,
		Traditional: projection.TraditionalTerms{FacePattern: &projection.FacePattern{ToPolicyYear: 1}},
	}
}

func TestPreneedFaceAtTableEnd(t *testing.T) {
	const tableEnd = 492
	table, grown := preneedTableEndRecord(t)
	flat := grown
	flat.ID, flat.FaceGrowth, flat.Traditional.FacePattern = "flat", 0, nil
	value := func(mp projection.ModelPoint) []float64 {
		return valueLife(t, projection.ProductPreneed, table, "0.035", "crvm", "timing: terminal_interpolated", mp).v
	}
	grownValues, flatValues := value(grown), value(flat)
	for _, month := range []int{tableEnd - 1, tableEnd, tableEnd + 1} {
		t.Logf("month %d: grown %.12f, flat %.12f", month, grownValues[month], flatValues[month])
	}
	check(t, "opening reserve for flat face", flatValues[tableEnd], 1100, 0)
	check(t, "opening reserve for vested growth", grownValues[tableEnd], 1100, 0)
	check(t, "reserve one month after table end for vested growth", grownValues[tableEnd+1], 1100, 0)
}

// The synthetic table has 1% annual mortality before age 100 and certain death
// at age 100. Sum the year-end benefits forward from each anniversary.
func TestPreneedTerminalReserveClosedForm(t *testing.T) {
	table, grown := preneedTableEndRecord(t)
	flat := grown
	flat.ID, flat.FaceGrowth, flat.Traditional.FacePattern = "flat", 0, nil
	const face, issueAge, lastAge = 1100.0, 60, 100
	const years = lastAge + 1 - issueAge
	for _, rate := range []float64{0, .035, .1} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			var terminal [years + 1]float64
			for y := 0; y < years; y++ {
				survival := 1.0
				for deathYear := y; deathYear < years; deathYear++ {
					q := .01
					if deathYear == years-1 {
						q = 1
					}
					terminal[y] += survival * q * face * math.Pow(1+rate, -float64(deathYear-y+1))
					survival *= 1 - q
				}
			}
			// At table exhaustion a certain claim is paid immediately.
			terminal[years] = 1 * face * math.Pow(1+rate, 0)
			for _, timing := range []string{"terminal_interpolated", "terminal_interpolated_plus_unearned", "mean"} {
				t.Run(timing, func(t *testing.T) {
					value := func(mp projection.ModelPoint) lifeCase {
						return valueLife(t, projection.ProductPreneed, table, fmt.Sprint(rate), "crvm", "timing: "+timing, mp)
					}
					grownCase, flatCase := value(grown), value(flat)
					check(t, "annual terminal reserve", grownCase.lv.V[years], terminal[years], 0)
					for month, got := range grownCase.v {
						want := terminal[years]
						if month <= years*12 {
							year := max(1, (month+11)/12)
							elapsed := float64(month-12*(year-1)) / 12
							if timing == "mean" {
								want = (terminal[year-1] + terminal[year]) / 2
							} else {
								want = (1-elapsed)*terminal[year-1] + elapsed*terminal[year]
							}
						}
						name := fmt.Sprintf("month %d", month)
						check(t, name+" grown", got, want, 1e-8)
						check(t, name+" exact flat comparison", got, flatCase.v[month], 0)
					}
				})
			}
		})
	}
}

func TestScheduledFaceContinuesPastTableEnd(t *testing.T) {
	table, mp := preneedTableEndRecord(t)
	// The record's face is in force in year 41. The contractual schedule
	// doubles it in year 42 and triples it in year 43.
	schedule := make([]float64, 43)
	for i := range schedule[:41] {
		schedule[i] = 1
	}
	schedule[41], schedule[42] = 2, 3
	mp.FaceGrowth = 0
	mp.Traditional.FacePattern = &projection.FacePattern{ByPolicyYear: schedule}
	got := valueLife(t, projection.ProductPreneed, table, "0.035", "crvm", "timing: terminal_interpolated", mp)
	check(t, "terminal reserve at table end", got.v[492], 2200, 0)
	check(t, "reserve at next scheduled increase", got.v[504], 3300, 0)
}

func TestTableEndVM20TermReserve(t *testing.T) {
	table, grown := preneedTableEndRecord(t)
	flat := grown
	flat.ID, flat.FaceGrowth, flat.Traditional.FacePattern = "flat", 0, nil
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, table, "0.035", methodVM20NPR, "timing: terminal_interpolated"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mp := range []projection.ModelPoint{grown, flat} {
		t.Run(mp.ID, func(t *testing.T) {
			pb, err := b.resolve(projection.ProductTerm, &mp)
			if err != nil {
				t.Fatal(err)
			}
			values, err := (usStatVM20NPR{}).policyValues(&mp, pb, 493, nil)
			if err != nil {
				t.Fatal(err)
			}
			const rate = .035
			// End-of-year death PV times the VM-20 immediate-claims factor.
			previous := (1100 / (1 + rate)) * rate / math.Log1p(rate)
			check(t, "reserve at start of final year", values[480], previous, 1e-8)
			check(t, "reserve in final year", values[491], (previous+11*1100)/12, 1e-8)
			check(t, "reserve at table end", values[492], 1100, 0)
			check(t, "reserve after table end", values[493], 1100, 0)
		})
	}
}

func TestPreneedTableEndNonforfeitureCashValue(t *testing.T) {
	table, mp := preneedTableEndRecord(t)
	raw, err := loadValuationTable(table)
	if err != nil {
		t.Fatal(err)
	}
	nf := loadNF(t)
	for i := range nf.bands {
		nf.bands[i].table = raw
	}
	for _, tc := range []struct {
		name          string
		includeGrowth bool
		want          float64
	}{
		{"issue face", false, 1000},
		{"growth pattern", true, 1100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nf.includeFaceGrowth = tc.includeGrowth
			got := nfSchedule(t, nf, mp, 1)
			check(t, "cash value at table end", got.CashValue[0], tc.want, 1e-12)
			check(t, "cash value after table end", got.CashValue[1], tc.want, 1e-12)
			for i, cv := range got.CashValue {
				month := 0
				if tc.includeGrowth {
					month = mp.DurationMonths + i
				}
				check(t, "cash value on the previous fallback", cv, mp.FaceAt(month), 0)
			}
		})
	}
}
