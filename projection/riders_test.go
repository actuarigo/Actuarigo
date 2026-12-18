package projection

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// riderCells reads one of the rider fixtures' in-force files.
func riderCells(t *testing.T, product, csv string) []ModelPoint {
	t.Helper()
	layout := "actuarigo_riders.yaml"
	if product == ProductUL {
		layout = "actuarigo_ul_riders.yaml"
	}
	return readFile(t, product, "../testdata/inforce/"+layout, "../testdata/"+csv)
}

func TestReadRiders(t *testing.T) {
	mps := riderCells(t, ProductTerm, "modelpoints_riders_term.csv")
	m := mps[0]
	if len(m.Riders.Attached) != 1 || m.Riders.Attached[0].Name != "TERM_SPOUSE" || *m.Riders.Attached[0].Amount != 100000 {
		t.Fatalf("%s riders %+v", m.ID, m.Riders.Attached)
	}
	if l := m.Riders.Life; l == nil || l.Sex != assumptions.Female || l.IssueAge != 33 {
		t.Fatalf("%s secondary life %+v", m.ID, m.Riders.Life)
	}
	if a := mps[1].Riders.Attached; len(a) != 2 || a[1].Name != "ADB" || mps[1].Riders.Life != nil {
		t.Fatalf("%s riders %+v", mps[1].ID, a)
	}
	if len(mps[3].Riders.Attached) != 0 {
		t.Fatalf("%s riders %+v", mps[3].ID, mps[3].Riders)
	}
	pre := riderCells(t, ProductPreneed, "modelpoints_riders_preneed.csv")
	if a := pre[0].Riders.Attached; len(a) != 2 || a[1].Name != "WP" || a[1].Amount != nil {
		t.Fatalf("%s riders %+v", pre[0].ID, a)
	}
	// The rider fields group like any other: the two identical records
	// merge, and records attaching other riders do not.
	e := engineFor(t, endowBasis(t, "riders_preneed.yaml"), ProductPreneed)
	k0, _ := e.keyOf(&pre[0])
	k1, _ := e.keyOf(&pre[1])
	k3, _ := e.keyOf(&pre[3])
	if k0 != k1 || k0.Riders == "" {
		t.Errorf("identical records' keys differ: %+v, %+v", k0.Riders, k1.Riders)
	}
	if k0.Riders == k3.Riders {
		t.Errorf("records attaching different riders share the key %q", k0.Riders)
	}
}

func TestReadRidersRejected(t *testing.T) {
	l := writeTemp(t, "layout.yaml", `
name: riders
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {value: "2020-01-01"}
  face: {value: 1000}
  policy_count: {value: 1}
  premium_mode: {value: annual}
  pay_years: {value: 10}
  modal_premium: {value: 50}
  riders: {column: riders}
  rider_life_sex: {column: rider_life_sex}
  rider_life_issue_age: {column: rider_life_issue_age}
`)
	for _, c := range []struct{ row, want string }{
		{"X,M,40,ADB=abc,,", `amount "abc" is not a number`},
		{"X,M,40,ADB=1|ADB=2,,", "attached twice"},
		{"X,M,40,|WP,,", "blank rider name"},
		{"X,M,40,TERM=1,F,", "needs rider_life_issue_age"},
		{"X,M,40,TERM=1,,40", "needs rider_life_sex"},
		{"X,M,40,TERM=1,F,-3", "rider_life_issue_age = -3 must not be negative"},
	} {
		layout, err := LoadInforceLayout(l)
		if err != nil {
			t.Fatal(err)
		}
		_, err = ReadInforce(strings.NewReader("id,sex,issue_age,riders,rider_life_sex,rider_life_issue_age\n"+c.row+"\n"), layout, ProductWholeLife)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.row, err, c.want)
		}
	}
	// An annuity takes no riders.
	layout, _ := LoadInforceLayout(l)
	if err := layout.CheckProduct(ProductSPIA); err == nil || !strings.Contains(err.Error(), "riders") {
		t.Errorf("spia layout with riders: %v", err)
	}
}

// A record's riders are checked against the line's riders list when it is
// projected.
func TestRiderRecordRejected(t *testing.T) {
	cell := func(product, csv string, i int) ModelPoint { return riderCells(t, product, csv)[i] }
	term := cell(ProductTerm, "modelpoints_riders_term.csv", 0)
	ci := cell(ProductWholeLife, "modelpoints_riders_wl.csv", 0)
	wp := cell(ProductPreneed, "modelpoints_riders_preneed.csv", 3)
	with := func(m ModelPoint, riders string, life *SecondaryLife) ModelPoint {
		m.Riders = RiderTerms{Life: life}
		for _, item := range strings.Split(riders, "|") {
			name, amount, has := strings.Cut(item, "=")
			a := RiderAttachment{Name: name}
			if has {
				x, err := strconv.ParseFloat(amount, 64)
				if err != nil {
					t.Fatal(err)
				}
				a.Amount = &x
			}
			m.Riders.Attached = append(m.Riders.Attached, a)
		}
		return m
	}
	spouse := &SecondaryLife{Sex: assumptions.Female, IssueAge: 30}
	for _, c := range []struct {
		basis, product string
		mp             ModelPoint
		want           string
	}{
		{"riders_term.yaml", ProductTerm, with(term, "NOPE=1", nil), "NOPE is not in the line's riders (TERM_SPOUSE, TERM_INS, ADB)"},
		{"liability_assumptions_term.yaml", ProductTerm, with(term, "ADB=1", nil), "no riders list"},
		{"riders_term.yaml", ProductTerm, with(term, "ADB", nil), "ADB (accidental_death) needs an amount above 0"},
		{"riders_term.yaml", ProductTerm, with(term, "TERM_SPOUSE=1", nil), "on a secondary life: give rider_life_sex"},
		{"riders_term.yaml", ProductTerm, with(term, "TERM_INS=1", spouse), "the record attaches none"},
		{"riders_preneed.yaml", ProductPreneed, with(wp, "WP=1", nil), "attach it with no amount"},
		{"riders_wl.yaml", ProductWholeLife, with(ci, "CI_ACC=1.5", nil), "above 0 and at most 1"},
		{"riders_wl.yaml", ProductWholeLife, with(ci, "CI_ACC=1|CI_FULL=1", nil), "one accelerated CI rider"},
	} {
		e := engineFor(t, endowBasis(t, c.basis), c.product)
		_, err := e.Project(c.mp)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %+v: got %v, want %q", c.basis, c.mp.Riders.Attached, err, c.want)
		}
	}
}

// plainMortality is a copy of b whose mortality is the table as published:
// scalar 1, no improvement, no additive.
func plainMortality(b *assumptions.Basis) *assumptions.Basis {
	c := *b
	c.MortalityScalar = assumptions.Flat(1.0)
	c.MortalityAdditive = assumptions.Flat(0.0)
	c.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
	return &c
}

// withRiders is a copy of b with riders as its riders list.
func basisWithRiders(b *assumptions.Basis, riders ...*assumptions.Rider) *assumptions.Basis {
	c := *b
	c.Riders = riders
	return &c
}

func attach(mp ModelPoint, name string, amount *float64, life *SecondaryLife) ModelPoint {
	mp.Riders = RiderTerms{Attached: []RiderAttachment{{Name: name, Amount: amount}}, Life: life}
	return mp
}

func flatRate(t *testing.T, rate string, perThousand bool) *assumptions.RiderRate {
	t.Helper()
	var b strings.Builder
	b.WriteString("attained_age,rate\n")
	for a := 0; a <= 120; a++ {
		b.WriteString(strconv.Itoa(a) + "," + rate + "\n")
	}
	read := assumptions.ReadSelectUltimateCSV
	if perThousand {
		read = assumptions.ReadCOITableCSV
	}
	tab, err := read("flat_"+rate, strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return &assumptions.RiderRate{Table: tab, Scalar: 1}
}

func projectOn(t *testing.T, b *assumptions.Basis, product string, mp ModelPoint) Result {
	t.Helper()
	r, err := engineFor(t, b, product).Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Identity (1) in the engine: a record with no riders is projected as it
// was, column by column (the output comparison covers every shipped line).
func TestNoRidersUnchanged(t *testing.T) {
	b := endowBasis(t, "riders_term.yaml")
	mp := riderCells(t, ProductTerm, "modelpoints_riders_term.csv")[3]
	plain := projectOn(t, endowBasis(t, "liability_assumptions_term.yaml"), ProductTerm, mp)
	with := projectOn(t, b, ProductTerm, mp)
	if with.Flows.Riders != nil {
		t.Fatal("riders' columns on a record with none")
	}
	if !reflect.DeepEqual(floatColumns(&plain.Flows), floatColumns(&with.Flows)) || plain.PV != with.PV {
		t.Error("a record without riders moves on a basis with riders")
	}
}

// Identity (2): an ADB whose claim rate is the base's own mortality table,
// for the face, doubles the death benefits exactly (the base's mortality
// made plain, so its monthly q is the table's).
func TestADBOnBaseMortalityDoublesDeathBenefits(t *testing.T) {
	base := plainMortality(endowBasis(t, "liability_assumptions_term.yaml"))
	for _, mp := range riderCells(t, ProductTerm, "modelpoints_riders_term.csv") {
		mp.Riders = RiderTerms{}
		table, err := base.MortalityTable.For(mp.Policy())
		if err == nil {
			table, err = table.For("", mp.TableKey()) // the policy's block of a keyed table
		}
		if err != nil {
			t.Fatal(err)
		}
		adb := &assumptions.Rider{Name: "ADB", Kind: assumptions.RiderAccidentalDeath,
			ClaimRate: assumptions.Flat(&assumptions.RiderRate{Table: table, Scalar: 1})}
		plain := projectOn(t, base, ProductTerm, mp)
		with := projectOn(t, basisWithRiders(base, adb), ProductTerm, attach(mp, "ADB", ptr(mp.Face), nil))
		for m, db := range plain.Flows.DeathBenefits {
			if with.Flows.DeathBenefits[m] != 2*db {
				t.Fatalf("%s month %d: death benefits %v, want 2 × %v", mp.ID, m+1, with.Flows.DeathBenefits[m], db)
			}
		}
		if with.Flows.Riders.DeathClaims[0] == 0 {
			t.Fatalf("%s: no ADB claims", mp.ID)
		}
	}
}

// Identity (3): an insured life term rider of amount A pays what a face
// increase of A would in death benefits (premiums aside).
func TestInsuredTermRiderIsAFaceIncrease(t *testing.T) {
	base := endowBasis(t, "liability_assumptions_term.yaml")
	term := &assumptions.Rider{Name: "T", Kind: assumptions.RiderTerm, Life: assumptions.LifeInsured}
	for _, mp := range riderCells(t, ProductTerm, "modelpoints_riders_term.csv") {
		mp.Riders = RiderTerms{}
		const a = 40000.0
		with := projectOn(t, basisWithRiders(base, term), ProductTerm, attach(mp, "T", ptr(a), nil))
		up := mp
		up.Face += a
		bigger := projectOn(t, base, ProductTerm, up)
		for m, db := range bigger.Flows.DeathBenefits {
			if got := with.Flows.DeathBenefits[m]; math.Abs(got-db) > 1e-9*math.Max(1, db) {
				t.Fatalf("%s month %d: death benefits %v, a face increase pays %v", mp.ID, m+1, got, db)
			}
		}
	}
}

// Identity (4): a term rider on an immortal secondary life pays nothing.
func TestImmortalSecondaryLifePaysNothing(t *testing.T) {
	base := endowBasis(t, "liability_assumptions_term.yaml")
	term := &assumptions.Rider{Name: "S", Kind: assumptions.RiderTerm, Life: assumptions.LifeSecondary,
		Mortality: assumptions.Flat(flatRate(t, "0", false))}
	mp := riderCells(t, ProductTerm, "modelpoints_riders_term.csv")[0]
	mp.Riders = RiderTerms{}
	plain := projectOn(t, base, ProductTerm, mp)
	with := projectOn(t, basisWithRiders(base, term), ProductTerm, attach(mp, "S", ptr(1e6), &SecondaryLife{Sex: assumptions.Female, IssueAge: 30}))
	if !reflect.DeepEqual(plain.Flows.DeathBenefits, with.Flows.DeathBenefits) {
		t.Error("an immortal secondary life's term rider moves the death benefits")
	}
	sec := with.Flows.Riders.ByRider[0]
	for m := range sec.Claims {
		if sec.Claims[m] != 0 || sec.SecondaryLives[m] != sec.InForce[m] || sec.InForce[m] > with.Flows.InForce[m] {
			t.Fatalf("month %d: claims %v, secondary lives %v, in force %v", m+1, sec.Claims[m], sec.SecondaryLives[m], sec.InForce[m])
		}
	}
	if sec.InForce[0] != with.Flows.InForce[0] {
		t.Errorf("secondary lives %v at the start, want the base's %v", sec.InForce[0], with.Flows.InForce[0])
	}
}

// Identity (6): a claim cost rider on the annual premium with a flat cost of
// 1,000 per 1,000 pays the premium stream on the in-force (monthly
// premiums: the annual premium over 12 each month).
func TestClaimCostOnAnnualPremiumIsThePremiums(t *testing.T) {
	base := endowBasis(t, "liability_assumptions_term.yaml")
	wp := &assumptions.Rider{Name: "WP", Kind: assumptions.RiderClaimCost, BenefitBasis: assumptions.BenefitAnnualPremium,
		ClaimCost: assumptions.Flat(flatRate(t, "1000", true))}
	for _, mp := range riderCells(t, ProductTerm, "modelpoints_riders_term.csv") {
		if mp.PremiumMode != Monthly {
			continue
		}
		mp.Riders = RiderTerms{}
		with := projectOn(t, basisWithRiders(base, wp), ProductTerm, attach(mp, "WP", nil, nil))
		c := with.Flows
		for m := range c.Premiums {
			if got := c.Riders.Claims[m]; math.Abs(got-c.Premiums[m]) > 1e-9*math.Max(1, c.Premiums[m]) {
				t.Fatalf("%s month %d: claims %v, premiums %v", mp.ID, m+1, got, c.Premiums[m])
			}
		}
		if c.Premiums[0] == 0 {
			t.Fatalf("%s: no premiums", mp.ID)
		}
		// The claims are outgo: the net cash flow is the base's less them.
		plain := projectOn(t, base, ProductTerm, mp)
		if got, want := c.Net(0), plain.Flows.Net(0)-c.Riders.Claims[0]; math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: net %v, want %v", mp.ID, got, want)
		}
		if got, want := with.PV.Total(), plain.PV.Total()+with.PV.RiderClaims; math.Abs(got-want) > 1e-6 {
			t.Errorf("%s: PV outgo %v, want %v", mp.ID, got, want)
		}
	}
}

// The overlay's formulas by hand, on the preneed fixture's ADB and WP
// (annual premiums, 5-pay): premiums on the due dates, commissions and
// expenses on them, and the claims.
func TestRiderOverlayByHand(t *testing.T) {
	b := endowBasis(t, "riders_preneed.yaml")
	mp := riderCells(t, ProductPreneed, "modelpoints_riders_preneed.csv")[0] // ADB=10000|WP, issued 2024-03-01, annual, 5 pay
	r := projectOn(t, b, ProductPreneed, mp)
	plain := mp
	plain.Riders = RiderTerms{}
	base := projectOn(t, endowBasis(t, "liability_assumptions.yaml"), ProductPreneed, plain)
	c, rf := r.Flows, r.Flows.Riders
	pb, _ := b.For(mp.Policy())
	adb, _ := b.Rider("ADB").For(mp.Policy())
	wp, _ := b.Rider("WP").For(mp.Policy())
	due := 0
	for m := range c.InForce {
		if c.PremiumDue[m] {
			due++
		}
		y, n := c.PolicyYear[m], c.InForce[m]
		age := mp.IssueAge + y - 1
		adbPrem, wpPrem := 0.0, 0.0
		if c.PremiumDue[m] && age < 70 {
			adbPrem = n * adb.Premium.Rate(mp.IssueAge, y) / 1000 * 10000
		}
		if age < 65 {
			wpPrem = n * 0.06 * mp.ModalPremium * b2f(c.PremiumDue[m])
		}
		close := func(what string, got, want float64) {
			t.Helper()
			if math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
				t.Fatalf("month %d %s: %v, want %v", m+1, what, got, want)
			}
		}
		close("ADB premium", rf.ByRider[0].Premiums[m], adbPrem)
		close("WP premium", rf.ByRider[1].Premiums[m], wpPrem)
		close("premiums", c.Premiums[m], base.Flows.Premiums[m]+adbPrem+wpPrem)
		close("commissions", c.Commissions[m], base.Flows.Commissions[m]+adbPrem*pb.CommissionRate(y)+wpPrem*0.10)
		close("premium expenses", c.PremiumExpenses[m], base.Flows.PremiumExpenses[m]+(adbPrem+wpPrem)*maintenanceAt(pb.ExpenseItems, assumptions.OnPremium, y))
		adbClaims := 0.0
		if age < 70 {
			adbClaims = n * assumptions.Monthly(adb.ClaimRate.Rate(mp.IssueAge, y)) * 10000
		}
		close("ADB claims", rf.ByRider[0].Claims[m], adbClaims)
		close("death benefits", c.DeathBenefits[m], base.Flows.DeathBenefits[m]+adbClaims)
		annual := 0.0
		if y <= 5 {
			annual = mp.ModalPremium
		}
		wpClaims := 0.0
		if age < 65 {
			wpClaims = n * annual * wp.ClaimCost.Rate(mp.IssueAge, y) / 1000 / 12
		}
		close("WP claims", c.Riders.Claims[m], wpClaims)
	}
	if due != 3 { // policy years 3, 4 and 5 are left at the valuation date
		t.Errorf("%d premiums due, want 3", due)
	}
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func ciRider(t *testing.T, incidence string, residual, continuing bool) *assumptions.Rider {
	return &assumptions.Rider{Name: "CI", Kind: assumptions.RiderAcceleratedCI, Incidence: assumptions.Flat(flatRate(t, incidence, false)),
		ResidualDeathBenefit: residual, PremiumsContinue: continuing}
}

// Identity (5): accelerated CI with no incidence is the base, to the last
// bit; with the whole face accelerated and no residual death benefit, the
// claims are the decrement's lives × the face.
func TestAcceleratedCIIdentities(t *testing.T) {
	base := endowBasis(t, "liability_assumptions_wl.yaml")
	for _, mp := range riderCells(t, ProductWholeLife, "modelpoints_riders_wl.csv") {
		mp.Riders = RiderTerms{}
		plain := projectOn(t, base, ProductWholeLife, mp)
		zero := projectOn(t, basisWithRiders(base, ciRider(t, "0", true, false)), ProductWholeLife, attach(mp, "CI", ptr(0.5), nil))
		if !reflect.DeepEqual(floatColumns(&plain.Flows), floatColumns(&zero.Flows)) || plain.PV != zero.PV || plain.EndInForce != zero.EndInForce {
			t.Errorf("%s: accelerated CI with no incidence moves the base", mp.ID)
		}
		full := projectOn(t, basisWithRiders(base, ciRider(t, "0.01", false, false)), ProductWholeLife, attach(mp, "CI", ptr(1), nil))
		c, rf := full.Flows, full.Flows.Riders
		im := assumptions.Monthly(0.01)
		for m := range c.InForce {
			if c.QxMonthly[m] >= 1 { // the end of the mortality table: every life dies, no claims
				im = 0
			}
			if rf.CIIncidence[m] != (c.InForce[m]-c.Deaths[m])*im || rf.CIClaims[m] != rf.CIIncidence[m]*1*c.Face[m] || rf.ResidualInForce[m] != 0 {
				t.Fatalf("%s month %d: claimants %v, claims %v (in force %v, face %v)", mp.ID, m+1, rf.CIIncidence[m], rf.CIClaims[m], c.InForce[m], c.Face[m])
			}
			if m+1 < len(c.InForce) && c.Expiries[m] == 0 {
				if got, want := c.InForce[m+1], c.InForce[m]-c.Deaths[m]-c.Lapses[m]-rf.CIIncidence[m]; math.Abs(got-want) > 1e-9 {
					t.Fatalf("%s month %d: in force %v, want %v", mp.ID, m+2, got, want)
				}
			}
		}
		if rf.CIClaims[0] == 0 || full.PV.RiderClaims == 0 {
			t.Fatalf("%s: no CI claims", mp.ID)
		}
		// Summed over the months: the end of the mortality table leaves
		// none in force at the horizon either way.
		var fullIF, plainIF float64
		for m := range c.InForce {
			fullIF, plainIF = fullIF+c.InForce[m], plainIF+plain.Flows.InForce[m]
		}
		if fullIF >= plainIF {
			t.Errorf("%s: CI claimants did not leave (%v, base %v)", mp.ID, fullIF, plainIF)
		}
	}
}

// The residual group: claimants join it, die at the base's mortality and
// are paid (1 − share) × the base's death benefit; their premiums are waived
// or continue on the residual face.
func TestAcceleratedCIResidualGroup(t *testing.T) {
	base := endowBasis(t, "liability_assumptions_wl.yaml")
	mp := riderCells(t, ProductWholeLife, "modelpoints_riders_wl.csv")[1] // annual, 55 pay
	mp.Riders = RiderTerms{}
	const share = 0.25
	waived := projectOn(t, basisWithRiders(base, ciRider(t, "0.02", true, false)), ProductWholeLife, attach(mp, "CI", ptr(share), nil))
	cont := projectOn(t, basisWithRiders(base, ciRider(t, "0.02", true, true)), ProductWholeLife, attach(mp, "CI", ptr(share), nil))
	c, rf := waived.Flows, waived.Flows.Riders
	for m := 0; m+1 < len(c.InForce); m++ {
		r := rf.ResidualInForce[m]
		deaths := r * c.QxMonthly[m]
		if got, want := rf.ResidualInForce[m+1], r-deaths+rf.CIIncidence[m]; math.Abs(got-want) > 1e-9 {
			t.Fatalf("month %d: residual group %v, want %v", m+2, got, want)
		}
		if got, want := rf.ResidualDeathBenefits[m], deaths*(1-share)*c.DeathBenefit[m]; math.Abs(got-want) > 1e-9 {
			t.Fatalf("month %d: residual death benefits %v, want %v", m+1, got, want)
		}
		if c.PremiumDue[m] {
			if got, want := cont.Flows.Premiums[m]-c.Premiums[m], cont.Flows.Riders.ResidualInForce[m]*(1-share)*mp.ModalPremium; math.Abs(got-want) > 1e-6 {
				t.Fatalf("month %d: continuing premiums %v, want %v", m+1, got, want)
			}
		}
	}
	if rf.ResidualInForce[24] == 0 {
		t.Fatal("no residual group")
	}
	if waived.EndInForce <= 0 || cont.PV.Premiums <= waived.PV.Premiums {
		t.Errorf("end in force %v, PV premiums continue %v, waived %v", waived.EndInForce, cont.PV.Premiums, waived.PV.Premiums)
	}
}

// An endowment's residual group is paid (1 − share) × its maturity benefit.
func TestAcceleratedCIEndowmentMaturity(t *testing.T) {
	base := basisWithRiders(endowBasis(t, "liability_assumptions_endowment.yaml"), ciRider(t, "0.02", true, false))
	for _, mp := range endowCells(t, "modelpoints_endowment.csv", "actuarigo_standard.yaml") {
		const share = 0.5
		r := projectOn(t, base, ProductEndowment, attach(mp, "CI", ptr(share), nil))
		c, rf := r.Flows, r.Flows.Riders
		for m := range c.InForce {
			if c.Endowment.Matured[m] == 0 {
				continue
			}
			pb, _ := base.For(mp.Policy())
			lives := c.InForce[m] - c.Deaths[m] - c.Lapses[m] - rf.CIIncidence[m]
			res := rf.ResidualInForce[m]*(1-c.QxMonthly[m]) + rf.CIIncidence[m]
			if got, want := c.Endowment.Matured[m], lives+res; math.Abs(got-want) > 1e-9 {
				t.Fatalf("%s: matured %v, want %v", mp.ID, got, want)
			}
			want := (lives + (1-share)*res) * pb.Endowment.MaturityPct * c.Face[m]
			if got := c.Maturities[m] - c.Endowment.SurvivalBenefits[m]; math.Abs(got-want) > 1e-6 {
				t.Fatalf("%s: maturity %v, want %v", mp.ID, got, want)
			}
		}
	}
}

// Under lapse.on_due_date: before_premium a premium month's lapses leave
// before it, so the riders' premiums (and their commissions and premium
// expenses) and claim costs are on the payers; the ADB's claims stay on
// every policy in force.
func TestRiderPremiumsOnPayers(t *testing.T) {
	after := endowBasis(t, "riders_term.yaml")
	before := *after
	before.LapseBeforePremium = true
	for _, mp := range riderCells(t, ProductTerm, "modelpoints_riders_term.csv") {
		if len(mp.Riders.Attached) == 0 {
			continue
		}
		a, b := projectOn(t, after, ProductTerm, mp).Flows, projectOn(t, &before, ProductTerm, mp).Flows
		checked := 0
		for m := range a.InForce {
			if a.InForce[m] == 0 {
				break
			}
			share := 1.0
			if a.PremiumDue[m] {
				share = (a.InForce[m] - a.Lapses[m]) / a.InForce[m]
			}
			if a.Lapses[m] != b.Lapses[m] || a.Deaths[m] != b.Deaths[m] {
				t.Fatalf("%s month %d: the decrements moved", mp.ID, m+1)
			}
			for i := range a.Riders.ByRider {
				ra, rb := &a.Riders.ByRider[i], &b.Riders.ByRider[i]
				if !relNear(rb.Premiums[m], ra.Premiums[m]*share, 1e-12) || rb.Claims[m] != ra.Claims[m] {
					t.Fatalf("%s month %d %s: premiums %v, want %v × %v; claims %v, want %v", mp.ID, m+1, ra.Name,
						rb.Premiums[m], ra.Premiums[m], share, rb.Claims[m], ra.Claims[m])
				}
				if share < 1 && ra.Premiums[m] > 0 {
					checked++
				}
			}
		}
		if checked == 0 {
			t.Fatalf("%s: no premium month with lapses", mp.ID)
		}
	}
}
