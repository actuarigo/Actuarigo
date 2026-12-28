package projection

import (
	"context"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// reuseLine is a test line: a product, its assumptions, layout and records,
// and a treaty file (none when empty).
type reuseLine struct {
	product, basis, layout, data, treaties string
}

// reuseLines cover every product in the feature table, and the optional
// columns: ceded flows, riders, par, endowment, ISWL, loans, secondary
// guarantees, GLWB, FIA strategies, grace, bonus and guaranteed maximums
// (on some plans only: TestULGuaranteedByPlan).
var reuseLines = []reuseLine{
	{ProductPreneed, "liability_assumptions.yaml", "actuarigo_standard.yaml", "modelpoints.csv", "reinsurance_preneed.yaml"},
	{ProductPreneed, "riders_preneed.yaml", "actuarigo_riders.yaml", "modelpoints_riders_preneed.csv", ""},
	{ProductWholeLife, "liability_assumptions_wl.yaml", "actuarigo_standard.yaml", "modelpoints_wl.csv", ""},
	{ProductWholeLife, "liability_assumptions_wl_par.yaml", "actuarigo_par.yaml", "modelpoints_wl_par.csv", ""},
	{ProductWholeLife, "bonus_wl.yaml", "actuarigo_par.yaml", "modelpoints_bonus_wl.csv", "reinsurance_bonus.yaml"},
	{ProductWholeLife, "wl_loans.yaml", "actuarigo_loans.yaml", "modelpoints_wl_loans.csv", "reinsurance_loans.yaml"},
	{ProductWholeLife, "riders_wl.yaml", "actuarigo_riders.yaml", "modelpoints_riders_wl.csv", ""},
	{ProductWholeLife, "wl_modprem.yaml", "actuarigo_modprem.yaml", "modelpoints_wl_modprem.csv", ""},
	{ProductTerm, "liability_assumptions_term.yaml", "actuarigo_standard.yaml", "modelpoints_term.csv", ""},
	{ProductTerm, "liability_assumptions_term_plt.yaml", "actuarigo_term_plt.yaml", "modelpoints_term_plt.csv", "reinsurance_term_plt.yaml"},
	{ProductTerm, "riders_term.yaml", "actuarigo_riders.yaml", "modelpoints_riders_term.csv", "reinsurance_riders_term.yaml"},
	{ProductTerm, "chargebacks_term.yaml", "actuarigo_standard.yaml", "modelpoints_term.csv", ""},
	{ProductEndowment, "liability_assumptions_endowment.yaml", "actuarigo_standard.yaml", "modelpoints_endowment.csv", ""},
	{ProductEndowment, "endowment_par.yaml", "actuarigo_par.yaml", "modelpoints_endowment_par.csv", ""},
	{ProductEndowment, "bonus_money_back.yaml", "actuarigo_par.yaml", "modelpoints_bonus_money_back.csv", "reinsurance_bonus.yaml"},
	{ProductSPIA, "liability_assumptions_spia.yaml", "actuarigo_spia.yaml", "modelpoints_spia.csv", ""},
	{ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ""},
	{ProductFDA, "liability_assumptions_fda_flex.yaml", "actuarigo_fda.yaml", "modelpoints_fda_flex.csv", ""},
	{ProductFDA, "fda_glwb.yaml", "actuarigo_fda_glwb.yaml", "modelpoints_fda_glwb.csv", "reinsurance_fda_glwb.yaml"},
	{ProductFDA, "chargebacks_fda.yaml", "actuarigo_fda_chargebacks.yaml", "modelpoints_fda_chargebacks.csv", ""},
	{ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""},
	{ProductUL, "liability_assumptions_ulsg.yaml", "actuarigo_ulsg.yaml", "modelpoints_ulsg.csv", ""},
	{ProductUL, "ulsg_deficit.yaml", "actuarigo_ulsg_ext.yaml", "modelpoints_ulsg_deficit.csv", ""},
	{ProductUL, "ul_loans.yaml", "actuarigo_ul_loans.yaml", "modelpoints_ul_loans.csv", "reinsurance_loans.yaml"},
	{ProductUL, "riders_ul.yaml", "actuarigo_ul_riders.yaml", "modelpoints_riders_ul.csv", ""},
	{ProductUL, "ul_bonus.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""},
	{ProductUL, "liability_assumptions_ul_guaranteed.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""},
	{ProductFIA, "liability_assumptions_fia.yaml", "actuarigo_fia.yaml", "modelpoints_fia.csv", ""},
	{ProductFIA, "fia_glwb.yaml", "actuarigo_fia_glwb.yaml", "modelpoints_fia_glwb.csv", ""},
	{ProductISWL, "liability_assumptions_iswl.yaml", "actuarigo_iswl.yaml", "modelpoints_iswl.csv", ""},
	{ProductISWL, "iswl_per_1000.yaml", "actuarigo_iswl.yaml", "modelpoints_iswl.csv", ""},
	{ProductIUL, "liability_assumptions_iul.yaml", "actuarigo_iul.yaml", "modelpoints_iul.csv", ""},
	{ProductIUL, "iul_review.yaml", "actuarigo_iul.yaml", "modelpoints_iul.csv", ""},
}

// maxReuseRecords bounds the records projected per line.
const maxReuseRecords = 12

// reuseEngine builds a line's engine on the test projection settings, and
// reads its records.
func reuseEngine(t testing.TB, l reuseLine) (*Engine, []ModelPoint) {
	t.Helper()
	return reuseEngineOn(t, l, "../testdata/"+l.basis)
}

// reuseEngineOn is reuseEngine on the basis file at path, not the line's.
func reuseEngineOn(t testing.TB, l reuseLine, path string) (*Engine, []ModelPoint) {
	t.Helper()
	b, err := loadFixture(t, path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, s.Config(&Line{Product: l.product}))
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(cashValueReserve{}) // a reserve column, and the coinsurance treaties' reserve
	if l.product == ProductWholeLife || l.product == ProductTerm || l.product == ProductPreneed {
		e.SetNonforfeitureBasis(risingNF{}) // cash values and the loans on them
	}
	if l.treaties != "" {
		ts, err := reinsurance.Load("../testdata/" + l.treaties)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.SetTreaties(ts); err != nil {
			t.Fatal(err)
		}
	}
	mps := readFile(t, l.product, "../testdata/inforce/"+l.layout, "../testdata/"+l.data)
	if len(mps) > maxReuseRecords {
		mps = mps[:maxReuseRecords]
	}
	return e, mps
}

// Every product's projection into a buffer last used by another record of
// the line (each record after the one before it, the first after the last)
// matches its projection into a new buffer, every column bit for bit.
func TestBufferReuse(t *testing.T) {
	products := map[string]bool{}
	for _, l := range reuseLines {
		products[l.product] = true
		t.Run(l.product+"/"+l.basis, func(t *testing.T) {
			e, mps := reuseEngine(t, l)
			shared := e.NewCashFlows()
			projected := 0
			for i := range len(mps) + 1 {
				mp := mps[i%len(mps)]
				want, err := e.Project(mp)
				got, gotErr := e.ProjectInto(mp, shared)
				if (err == nil) != (gotErr == nil) {
					t.Fatalf("%s: error %v, into a new buffer %v", mp.ID, gotErr, err)
				}
				if err != nil {
					t.Logf("%s: %v", mp.ID, err)
					continue
				}
				projected++
				if d := bitDiff(reflect.ValueOf(got), reflect.ValueOf(want.Summary), "Summary"); d != "" {
					t.Fatalf("%s after %s: %s", mp.ID, mps[(i+len(mps)-1)%len(mps)].ID, d)
				}
				if d := bitDiff(reflect.ValueOf(*shared), reflect.ValueOf(want.Flows), "CashFlows"); d != "" {
					t.Fatalf("%s after %s: %s", mp.ID, mps[(i+len(mps)-1)%len(mps)].ID, d)
				}
			}
			if projected < 2 {
				t.Fatalf("%d records projected", projected)
			}
		})
	}
	for _, p := range ProductTypes {
		if !products[p] {
			t.Errorf("product %s has no line in reuseLines", p)
		}
	}
}

// A traditional record projected into a buffer last used by a UL record,
// or by a payout annuity, matches its projection into a new buffer, the
// columns traditional never writes (COICharges, the annuity columns)
// included.
func TestBufferReuseAcrossProducts(t *testing.T) {
	wl, wlRecords := reuseEngine(t, reuseLine{ProductWholeLife, "liability_assumptions_wl.yaml", "actuarigo_standard.yaml", "modelpoints_wl.csv", ""})
	for _, before := range []reuseLine{
		{ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""},
		{ProductSPIA, "liability_assumptions_spia.yaml", "actuarigo_spia.yaml", "modelpoints_spia.csv", ""},
	} {
		e, mps := reuseEngine(t, before)
		cf := e.NewCashFlows()
		for _, mp := range mps { // the first record with COI charges to clear (UL)
			if _, err := e.ProjectInto(mp, cf); err != nil {
				t.Fatal(err)
			}
			if before.product != ProductUL || hasNonZero(cf.COICharges) {
				break
			}
		}
		if before.product == ProductUL && !hasNonZero(cf.COICharges) {
			t.Fatal("no UL record with COI charges to clear")
		}
		want, err := wl.Project(wlRecords[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := wl.ProjectInto(wlRecords[0], cf); err != nil {
			t.Fatal(err)
		}
		if d := bitDiff(reflect.ValueOf(*cf), reflect.ValueOf(want.Flows), "CashFlows"); d != "" {
			t.Errorf("whole life after %s: %s", before.product, d)
		}
	}
}

func hasNonZero(xs []float64) bool {
	for _, x := range xs {
		if x != 0 {
			return true
		}
	}
	return false
}

// bitDiff describes the first difference between a and b, floats compared
// bit for bit (a -0 is not a 0), or "" when they are the same. It skips the
// buffer's working space and a rider policy's terms.
func bitDiff(a, b reflect.Value, path string) string {
	if a.Type() != b.Type() {
		return fmt.Sprintf("%s: type %s, want %s", path, a.Type(), b.Type())
	}
	switch a.Kind() {
	case reflect.Float64:
		if math.Float64bits(a.Float()) != math.Float64bits(b.Float()) {
			return fmt.Sprintf("%s: %v, want %v", path, a.Float(), b.Float())
		}
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: %d values, want %d", path, a.Len(), b.Len())
		}
		for i := range a.Len() {
			if d := bitDiff(a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i)); d != "" {
				return d
			}
		}
	case reflect.Pointer:
		if a.IsNil() != b.IsNil() {
			return fmt.Sprintf("%s: nil %v, want nil %v", path, a.IsNil(), b.IsNil())
		}
		if !a.IsNil() {
			return bitDiff(a.Elem(), b.Elem(), path)
		}
	case reflect.Map:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: %d keys, want %d", path, a.Len(), b.Len())
		}
		for _, k := range a.MapKeys() {
			if !b.MapIndex(k).IsValid() {
				return fmt.Sprintf("%s: key %v not wanted", path, k)
			}
			if d := bitDiff(a.MapIndex(k), b.MapIndex(k), fmt.Sprintf("%s[%v]", path, k)); d != "" {
				return d
			}
		}
	case reflect.Struct:
		if a.Type() == reflect.TypeFor[time.Time]() {
			if !a.Interface().(time.Time).Equal(b.Interface().(time.Time)) {
				return fmt.Sprintf("%s: %v, want %v", path, a.Interface(), b.Interface())
			}
			return ""
		}
		for i := range a.NumField() {
			name := a.Type().Field(i).Name
			if workingSpace[name] || a.Type() == reflect.TypeFor[RiderFlows]() && name == "policy" ||
				a.Type() == reflect.TypeFor[AccountValueFlows]() && name == "steps" { // working space: the last policy's steps
				continue
			}
			if d := bitDiff(a.Field(i), b.Field(i), path+"."+name); d != "" {
				return d
			}
		}
	case reflect.Func: // an input: set or not
		if a.IsNil() != b.IsNil() {
			return fmt.Sprintf("%s: nil %v, want nil %v", path, a.IsNil(), b.IsNil())
		}
	case reflect.Bool:
		if a.Bool() != b.Bool() {
			return fmt.Sprintf("%s: %v, want %v", path, a.Bool(), b.Bool())
		}
	case reflect.Int, reflect.Int64, reflect.Int32:
		if a.Int() != b.Int() {
			return fmt.Sprintf("%s: %v, want %v", path, a.Int(), b.Int())
		}
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64: // the written-set flags
		if a.Uint() != b.Uint() {
			return fmt.Sprintf("%s: %b, want %b", path, a.Uint(), b.Uint())
		}
	case reflect.String:
		if a.String() != b.String() {
			return fmt.Sprintf("%s: %q, want %q", path, a.String(), b.String())
		}
	default:
		return fmt.Sprintf("%s: cannot compare a %s", path, a.Kind())
	}
	return ""
}

// reset re-sizes a buffer of another length, keeping its ceded flows and
// the sub-structs projectCashFlows sets before the product's projection,
// and clears one of the same length, keeping them too.
func TestCashFlowsReset(t *testing.T) {
	defer SetVerifyWrittenSets(verifyWritten.Load())
	SetVerifyWrittenSets(false) // verify mode fills the groups written in full with NaN
	cf := newCashFlows(5)
	cf.Ceded = []CededFlows{{Name: "treaty", Inception: true}}
	cededCols.alloc(&cf.Ceded[0], 5)
	cf.Riders = &RiderFlows{ByRider: []RiderColumns{{Name: "adb"}}}
	riderFlowCols.alloc(cf.Riders, 5)
	riderColumnCols.alloc(&cf.Riders.ByRider[0], 5)
	cf.Par, cf.Endowment, cf.ISWL, cf.Loans = &ParFlows{Bonus: true}, &EndowmentFlows{}, &ISWLFlows{}, &LoanFlows{InReserve: true}
	cf.SG, cf.Annuity, cf.Product = &SGFlows{}, &AnnuityFlows{}, ProductUL
	cf.reset(7, 0)
	switch {
	case cf.Len() != 7 || len(cf.PeriodStart) != 7 || len(cf.Expenses) != 7 || len(cf.fullSurrenders) != 7 || len(cf.nf.CashValue) != 8:
		t.Fatalf("columns not re-sized: %d months", cf.Len())
	case len(cf.Ceded) != 1 || cf.Ceded[0].Name != "treaty" || !cf.Ceded[0].Inception || len(cf.Ceded[0].Premiums) != 7:
		t.Fatalf("ceded flows %+v", cf.Ceded)
	case cf.Riders == nil || len(cf.Riders.Claims) != 7 || len(cf.Riders.ByRider) != 1 || len(cf.Riders.ByRider[0].InForce) != 7:
		t.Fatalf("riders %+v", cf.Riders)
	case cf.Par == nil || !cf.Par.Bonus || len(cf.Par.Dividends) != 7 || len(cf.Endowment.Matured) != 7 || len(cf.ISWL.Fund) != 7 ||
		!cf.Loans.InReserve || len(cf.Loans.NewLoans) != 7:
		t.Fatal("par, endowment, ISWL or loan columns not kept and re-sized")
	case cf.SG != nil || cf.Annuity != nil || cf.Product != "":
		t.Fatal("a buffer of another length keeps more than it should")
	}
	cf.InForce[3], cf.Ceded[0].Premiums[3], cf.Annuity, cf.Product = 1, 1, &AnnuityFlows{}, ProductUL
	cf.Reserves[3] = 1
	cf.mark(grpCore | grpReserves)
	riders := cf.Riders
	cf.reset(7, grpReserves) // the next projection writes the reserves in full
	if cf.InForce[3] != 0 || cf.Ceded[0].Premiums[3] != 0 || cf.Annuity != nil || cf.Product != "" || cf.Riders != riders {
		t.Fatal("reset to the same length does not clear, or drops riders")
	}
	if cf.Reserves[3] != 1 || cf.written != grpReserves {
		t.Fatalf("reset cleared a group the next projection writes in full, or marks %b", cf.written)
	}
}

// In one batch with one group, a run's totals are the policies' added up
// in input order, into zeros: every column of Aggregate and of each
// sub-aggregate (ceded, par, riders, loans, SG, GLWB, FIA, ISWL,
// endowment, annuity, grace, bonus) and each expense and commission
// item's column bit for bit. The expected columns are
// summed here, field by field by name (policySum), not through the sets.
func TestAggregatesEqualSumOfPoliciesBitForBit(t *testing.T) {
	for _, l := range reuseLines {
		t.Run(l.product+"/"+l.basis, func(t *testing.T) {
			e, mps := reuseEngine(t, l)
			var ok []ModelPoint
			var results []Result
			sum := NewAggregate(e.Months())
			for _, mp := range mps {
				r, err := e.Project(mp)
				if err != nil {
					continue // the run would stop on it
				}
				ok = append(ok, mp)
				results = append(results, r)
				sum.AddPolicy(&r.Flows, r.Summary)
			}
			res, err := e.Run(context.Background(), NewSliceSource(ok), RunOptions{BatchSize: len(ok), Workers: 2})
			if err != nil {
				t.Fatal(err)
			}
			want := sum.Clone() // its scalars and sub-aggregates; every column summed again below
			if err := policySum(want, results); err != nil {
				t.Fatal(err)
			}
			if d := bitDiff(reflect.ValueOf(*res.Groups[TotalGroup]), reflect.ValueOf(*want), "Aggregate"); d != "" {
				t.Fatal(d)
			}
		})
	}
}

// policySum zeroes every column of a and its sub-aggregates and adds the
// policies' columns into them, matching each column to the policy's
// column of the same name, but for the renames and the hand-coded rules
// below. A column with no rule is an error.
func policySum(a *Aggregate, rs []Result) error {
	zeroColumns(reflect.ValueOf(a).Elem())
	done := map[string]bool{}
	add := func(name string, dst, src []float64) {
		done[name] = true
		for t := range dst {
			dst[t] += src[t]
		}
	}
	byName := func(prefix string, dst, src reflect.Value, skip ...string) {
		for i := range dst.NumField() {
			f := dst.Type().Field(i)
			if f.Type != reflect.TypeFor[[]float64]() || slices.Contains(skip, f.Name) {
				continue
			}
			if sf := src.FieldByName(f.Name); sf.IsValid() && sf.Type() == f.Type {
				add(prefix+f.Name, dst.Field(i).Interface().([]float64), sf.Interface().([]float64))
			}
		}
	}
	cededTotal := map[string]string{"CededPremiums": "Premiums", "Allowances": "Allowances", "CededDeathBenefits": "DeathBenefits",
		"CededSurrenders": "Surrenders", "CededAnnuityPayments": "AnnuityPayments", "CededAnnuitizations": "Annuitizations", "CededRiderClaims": "RiderClaims", "YRTPremiums": "YRTPremiums", "ModcoAdjustment": "ModcoAdjustment",
		"CededReserves": "ReserveEOM", "RecapturePayments": "RecapturePayment", "InitialPremiums": "InitialPremium", "CedingCommissions": "CedingCommission"}
	for dst := range cededTotal { // summed over the treaties: zero without any
		done[dst] = true
	}
	done["ReserveCredit"] = true
	for _, r := range rs {
		cf, av := &r.Flows, reflect.ValueOf(a).Elem()
		byName("", av, reflect.ValueOf(cf).Elem(), slices.Collect(maps.Keys(cededTotal))...)
		add("AcqExpenses", a.AcqExpenses, cf.AcquisitionExpenses)
		for k := range cf.Ceded {
			c := &cf.Ceded[k]
			for dst, src := range cededTotal {
				add(dst, av.FieldByName(dst).Interface().([]float64), reflect.ValueOf(c).Elem().FieldByName(src).Interface().([]float64))
			}
			if c.Form == reinsurance.Coinsurance {
				add("ReserveCredit", a.ReserveCredit, c.ReserveEOM)
			}
			for _, ta := range a.ByTreaty {
				if ta.Name == c.Name {
					byName("ByTreaty.", reflect.ValueOf(ta).Elem(), reflect.ValueOf(c).Elem())
				}
			}
		}
		if f := cf.Annuity; f != nil {
			x := a.Annuity
			byName("Annuity.", reflect.ValueOf(x).Elem(), reflect.ValueOf(f).Elem(), "BothAlive")
			for t := range x.BothAlive {
				if f.Joint {
					x.BothAlive[t] += f.BothAlive[t]
					x.SurvivorInForce[t] += f.PrimaryOnly[t] + f.SecondaryOnly[t]
				}
				x.DeathBenefits[t] += f.DeferralDeathBenefits[t] + f.RefundLumpSums[t]
			}
			done["Annuity.BothAlive"], done["Annuity.SurvivorInForce"], done["Annuity.DeathBenefits"] = true, true, true
		}
		if f := cf.Par; f != nil {
			byName("Par.", reflect.ValueOf(a.Par).Elem(), reflect.ValueOf(f).Elem())
			done["Par.ReservedAccumulations"] = true
			if r.Summary.ReserveIncludesAccumulations {
				add("Par.ReservedAccumulations", a.Par.ReservedAccumulations, f.Accumulations)
			}
		}
		if f := cf.Loans; f != nil {
			byName("Loans.", reflect.ValueOf(a.Loans).Elem(), reflect.ValueOf(f).Elem())
			done["Loans.BalanceInReserve"], done["Loans.WriteOffInReserve"] = true, true
			if f.InReserve {
				add("Loans.BalanceInReserve", a.Loans.BalanceInReserve, f.BalanceEOM)
				add("Loans.WriteOffInReserve", a.Loans.WriteOffInReserve, f.WriteOff)
			}
		}
		if f := cf.SG; f != nil {
			skip := []string{}
			if !f.HasDeficit {
				skip = []string{"GuaranteeDeficit", "DeficitRepaid"}
				done["SG.GuaranteeDeficit"], done["SG.DeficitRepaid"] = true, true
			}
			byName("SG.", reflect.ValueOf(a.SG).Elem(), reflect.ValueOf(f).Elem(), skip...)
			for _, g := range f.Guarantees {
				add("SG.Passing", a.SG.Passing[g.Name], g.Passing)
				if g.Kind == assumptions.SGShadowAccount {
					add("SG.Shadow", a.SG.Shadow[g.Name], g.Shadow)
				}
			}
		}
		if f := cf.FIA; f != nil {
			byName("FIA.", reflect.ValueOf(a.FIA).Elem(), reflect.ValueOf(f).Elem())
			for i := range f.Strategies {
				byName("FIA.Strategies.", reflect.ValueOf(a.FIA.Strategies[f.Strategies[i].Name]).Elem(), reflect.ValueOf(&f.Strategies[i]).Elem())
			}
		}
		if f := cf.Endowment; f != nil {
			byName("Endowment.", reflect.ValueOf(a.Endowment).Elem(), reflect.ValueOf(f).Elem())
			add("Endowment.Maturities", a.Endowment.Maturities, cf.Maturities)
		}
		if cf.AccountValueContract() { // the account value roll-forward: CashFlows' columns of the same names
			byName("AV.", reflect.ValueOf(a.AV).Elem(), reflect.ValueOf(cf).Elem())
		}
		for _, c := range cf.Items { // each item's column, by its name
			for k := range a.Items {
				if a.Items[k].Name == c.Name {
					add("Items."+c.Name, a.Items[k].Amount, c.Amount)
				}
			}
		}
		for name, src := range map[string]any{"GLWB": cf.GLWB, "ETI": cf.ETI, "ISWL": cf.ISWL, "Riders": cf.Riders, "Grace": cf.Grace, "Bonus": cf.Bonus, "Caps": cf.Caps} {
			if sv := reflect.ValueOf(src); !sv.IsNil() {
				byName(name+".", av.FieldByName(name).Elem(), sv.Elem())
			}
		}
	}
	// Every column of a met must have had a rule.
	var missing []string
	walkColumns(reflect.ValueOf(a).Elem(), "", func(name string) {
		if !done[name] {
			missing = append(missing, name)
		}
	})
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("no rule in policySum for %v", slices.Compact(missing))
	}
	return nil
}

// zeroColumns sets every []float64 in v (a struct, and the sub-aggregates,
// treaties and strategies in it) to zeros.
func zeroColumns(v reflect.Value) {
	switch v.Kind() {
	case reflect.Slice:
		if v.Type() == reflect.TypeFor[[]float64]() {
			clear(v.Interface().([]float64))
			return
		}
		for i := range v.Len() {
			zeroColumns(v.Index(i))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			zeroColumns(v.Elem())
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			zeroColumns(v.MapIndex(k))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				zeroColumns(v.Field(i))
			}
		}
	}
}

// walkColumns calls f with the name of each []float64 met in a non-nil
// part of v, as policySum names it.
func walkColumns(v reflect.Value, prefix string, f func(string)) {
	for i := range v.NumField() {
		fv, name := v.Field(i), v.Type().Field(i).Name
		switch {
		case fv.Type() == reflect.TypeFor[[]float64]():
			f(prefix + name)
		case fv.Kind() == reflect.Pointer && fv.Elem().Kind() == reflect.Struct && !fv.IsNil() && prefix == "":
			walkColumns(fv.Elem(), name+".", f)
		case fv.Kind() == reflect.Slice && name == "ByTreaty":
			for k := range fv.Len() {
				walkColumns(fv.Index(k).Elem(), "ByTreaty.", f)
			}
		case fv.Kind() == reflect.Map && fv.Type().Elem() == reflect.TypeFor[[]float64]():
			if fv.Len() > 0 {
				f(prefix + name)
			}
		case fv.Kind() == reflect.Map && fv.Type().Elem().Kind() == reflect.Pointer:
			for _, k := range fv.MapKeys() {
				walkColumns(fv.MapIndex(k).Elem(), prefix+name+".", f)
			}
		}
	}
}
