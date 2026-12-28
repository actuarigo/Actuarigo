package projection

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// columnSetCases are every column set and pairs list, each with the fields
// of its struct it leaves out and why. A new []float64 field (or a column
// of another element type) fails TestColumnSets until it is in its struct's
// set, or listed here with a reason; a new pairs list or set needs a row.
var columnSetCases = []struct {
	name     string
	problems func() []string
}{
	{"CashFlows", func() []string {
		return setProblems(cashFlowCols, map[string]string{"nf": "working space for the nonforfeiture basis",
			"deathCash":         "the cash value at death, made only when the engine totals it (setDeathCash, addDeathCash)",
			"surrenderMVAGains": "the positive MVA paid on full surrender, made and totaled with deathCash"})
	}},
	{"ExpenseFlows", func() []string { return setProblems(expenseCols, nil) }},
	{"CededFlows", func() []string { return setProblems(cededCols, nil) }},
	{"RiderFlows", func() []string {
		return setProblems(riderFlowCols, map[string]string{"before": "working space: the lapses before a due premium, for the payers"})
	}},
	{"RiderColumns", func() []string { return setProblems(riderColumnCols, nil) }},
	{"ParFlows", func() []string { return setProblems(parFlowCols, nil) }},
	{"EndowmentFlows", func() []string { return setProblems(endowmentFlowCols, nil) }},
	{"CARVMFlows", func() []string { return setProblems(carvmFlowCols, nil) }},
	{"ISWLFlows", func() []string { return setProblems(iswlFlowCols, nil) }},
	{"LoanFlows", func() []string { return setProblems(loanFlowCols, nil) }},
	{"AnnuityFlows", func() []string { return setProblems(annuityFlowCols, nil) }},
	{"ETIFlows", func() []string { return setProblems(etiFlowCols, nil) }},
	{"PUAReserveFlows", func() []string { return setProblems(puaReserveCols, nil) }},
	{"DeferredPremiumFlows", func() []string { return setProblems(deferredPremiumCols, nil) }},
	{"ULStatFlows", func() []string { return setProblems(ulStatCols, nil) }},
	{"NPRFlows", func() []string { return setProblems(nprCols, nil) }},
	{"GLWBFlows", func() []string { return setProblems(glwbFlowCols, nil) }},
	{"FIAFlows", func() []string { return setProblems(fiaFlowCols, nil) }},
	{"FIAStrategyFlows", func() []string { return setProblems(fiaStrategyCols, nil) }},
	{"FIARenewalFlows", func() []string { return setProblems(fiaRenewalCols, nil) }},
	{"HedgeFlows", func() []string { return setProblems(hedgeFlowCols, nil) }},
	{"SGFlows", func() []string { return setProblems(sgFlowCols, nil) }},
	{"SGGuaranteeFlows", func() []string { return setProblems(sgGuaranteeCols, nil) }},
	{"GraceFlows", func() []string { return setProblems(graceCols, nil) }},
	{"BonusFlows", func() []string { return setProblems(bonusCols, nil) }},
	{"ChargeCapFlows", func() []string { return setProblems(chargeCapCols, nil) }},
	{"AccountFlows", func() []string {
		return setProblems(accountCols, map[string]string{"declared": "the crediting's rates, n+1 values, the projection's own array (an MVA's I)"})
	}},
	{"AccountFlows total", func() []string {
		return setProblems(accountTotalCols, map[string]string{"CreditedRate": "a rate, not an amount: the policy total leaves it 0 (addTo)",
			"declared": "the crediting's rates, n+1 values, the projection's own array (an MVA's I)"})
	}},
	{"AccountValueFlows", func() []string {
		return setProblems(avFlowCols, map[string]string{
			"faces": "working space: the face pattern, n+1 values",
			"Total": "the policy total, accountCols; with one account it shares Accounts[0]'s arrays (accountValueFlows)",
		})
	}},
	{"AnnuityAggregate", func() []string { return setProblems(annuityAggCols, nil) }},
	{"ETIAggregate", func() []string { return setProblems(etiAggCols, nil) }},
	{"ETI pairs", func() []string { return pairsProblems(etiPairs, nil) }},
	{"DeferredPremiumAggregate", func() []string { return setProblems(deferredPremiumAggCols, nil) }},
	{"deferred premium pairs", func() []string { return pairsProblems(deferredPremiumPairs, nil) }},
	{"ULStatAggregate", func() []string { return setProblems(ulStatAggCols, nil) }},
	{"NPRAggregate", func() []string { return setProblems(nprAggCols, nil) }},
	{"UL statutory pairs", func() []string { return pairsProblems(ulStatPairs, nil) }},
	{"LoanAggregate", func() []string { return setProblems(loanAggCols, nil) }},
	{"Year1Aggregate", func() []string { return setProblems(year1AggCols, nil) }},
	{"DeathCashAggregate", func() []string { return setProblems(deathCashAggCols, nil) }},
	{"DeathBenefitInForceAggregate", func() []string { return setProblems(dbInForceAggCols, nil) }},
	{"loan pairs", func() []string {
		return pairsProblems(loanPairs, map[string]string{"BalanceInReserve": "by hand in addLoans: only a line whose reserve values the loans",
			"WriteOffInReserve": "by hand in addLoans: only a line whose reserve values the loans"})
	}},
	{"Aggregate", func() []string { return setProblems(aggregateCols, nil) }},
	{"policy pairs", func() []string {
		return pairsProblems(policyPairs, with(filledBy(cededTotalPairs, "the ceded totals, cededTotalPairs"), "ReserveCredit", reserveCreditByHand))
	}},
	{"ceded total pairs", func() []string {
		return pairsProblems(cededTotalPairs, with(filledBy(policyPairs, "the gross totals, policyPairs"), "ReserveCredit", reserveCreditByHand))
	}},
	{"TreatyCoverage", func() []string { return setProblems(treatyCoverageCols, nil) }},
	{"TreatyAggregate", func() []string { return setProblems(treatyAggCols, nil) }},
	{"treaty pairs", func() []string { return pairsProblems(treatyPairs, nil) }},
	{"ParAggregate", func() []string { return setProblems(parAggCols, nil) }},
	{"par pairs", func() []string {
		return pairsProblems(parPairs, map[string]string{"ReservedAccumulations": "by hand in addPolicy: only a policy with a reserve method"})
	}},
	{"EndowmentAggregate", func() []string { return setProblems(endowmentAggCols, nil) }},
	{"endowment pairs", func() []string { return pairsProblems(endowmentPairs, nil) }},
	{"USStatAggregate", func() []string { return setProblems(usStatAggCols, nil) }},
	{"US statutory pairs", func() []string { return pairsProblems(usStatPairs, nil) }},
	{"ISWLAggregate", func() []string { return setProblems(iswlAggCols, nil) }},
	{"ISWL pairs", func() []string { return pairsProblems(iswlPairs, nil) }},
	{"AVAggregate", func() []string { return setProblems(avAggCols, nil) }},
	{"AV pairs", func() []string { return pairsProblems(avPairs, nil) }},
	{"RiderAggregate", func() []string { return setProblems(riderAggCols, nil) }},
	{"rider pairs", func() []string { return pairsProblems(riderPairs, nil) }},
	{"GLWBAggregate", func() []string { return setProblems(glwbAggCols, nil) }},
	{"GLWB pairs", func() []string { return pairsProblems(glwbPairs, nil) }},
	{"FIAAggregate", func() []string { return setProblems(fiaAggCols, nil) }},
	{"FIA pairs", func() []string { return pairsProblems(fiaPairs, nil) }},
	{"FIAStrategyTotals", func() []string { return setProblems(fiaTotalCols, nil) }},
	{"FIA strategy pairs", func() []string { return pairsProblems(fiaStrategyPairs, nil) }},
	{"FIARenewalTotals", func() []string { return setProblems(fiaRenewalTotalCols, nil) }},
	{"FIA renewal pairs", func() []string { return pairsProblems(fiaRenewalPairs, nil) }},
	{"SGAggregate", func() []string { return setProblems(append(slices.Clone(sgAggCols), sgDeficitCols...), nil) }},
	{"SG pairs", func() []string {
		return pairsProblems(sgPairs, filledBy(sgDeficitPairs, "only with a deficit, sgDeficitPairs"))
	}},
	{"SG deficit pairs", func() []string { return pairsProblems(sgDeficitPairs, filledBy(sgPairs, "for every policy, sgPairs")) }},
	{"NewBusinessAggregate", func() []string { return setProblems(nbAggCols, nil) }},
	{"toy", func() []string { return setProblems(toyCols, map[string]string{"scratch": "working space"}) }},
	{"toy pairs", func() []string { return pairsProblems(toyPairs, map[string]string{"Z": "set by hand"}) }},
}

const reserveCreditByHand = "by hand in AddPolicy: coinsurance only"

// filledBy lists the columns of D ps fills, each with the reason.
func filledBy[D, S any](ps pairs[D, S], reason string) map[string]string {
	var d D
	fields := fieldsOf(reflect.ValueOf(&d).Elem())
	out := map[string]string{}
	for _, p := range ps {
		out[fields[fieldKey{reflect.ValueOf(p.dst(&d)).Pointer(), reflect.TypeFor[[]float64]()}]] = reason
	}
	return out
}

// with adds a column and its reason to m.
func with(m map[string]string, name, reason string) map[string]string {
	m[name] = reason
	return m
}

func TestColumnSets(t *testing.T) {
	for _, c := range columnSetCases {
		for _, p := range c.problems() {
			t.Errorf("%s: %s", c.name, p)
		}
	}
}

// A set or pairs list that misses a field, lists one twice or lists one
// that is not a field is reported.
func TestColumnSetsCatchMissing(t *testing.T) {
	missing := colSet[toyFlows]{toyCols[0], toyCols[2], toyCols[3]}
	if got := setProblems(missing, map[string]string{"scratch": "working space"}); !someContain(got, "toyFlows.Y is not in the set") {
		t.Errorf("a missing column: %q", got)
	}
	twice := append(slices.Clone(toyCols), toyCols[0])
	if got := setProblems(twice, map[string]string{"scratch": "working space"}); !someContain(got, "listed twice") {
		t.Errorf("a column listed twice: %q", got)
	}
	if got := setProblems(toyCols, map[string]string{"scratch": "working space", "Gone": "x"}); !someContain(got, "Gone is not a field") {
		t.Errorf("a stale notColumns entry: %q", got)
	}
	if got := setProblems(toyCols, map[string]string{"scratch": "working space", "X": "x"}); !someContain(got, "X is in the set and in notColumns") {
		t.Errorf("a column in both: %q", got)
	}
	notAField := append(slices.Clone(toyCols), col[toyFlows]{"inner", func(f *toyFlows) *[]float64 { return &f.A }, nil})
	if got := setProblems(notAField, map[string]string{"scratch": "working space"}); !someContain(got, "inner is not a field") {
		t.Errorf("an entry inside an embedded struct: %q", got)
	}
	if got := pairsProblems(toyPairs, nil); !someContain(got, "toyTotals.Z is not filled") {
		t.Errorf("a pairs list missing a column: %q", got)
	}
}

// pairsByName pairs dst's float columns with src's by name, skipping
// except, and panics on a dst column with no match or a stale except.
func TestPairsByName(t *testing.T) {
	sameNames := colSet[toyFlows]{toyCols[0], toyCols[2], toyCols[3]} // X, the embedded set, Due
	ps := pairsByName(sameNames, toyCols)
	var a, b toyFlows
	toyCols.alloc(&a, 1)
	toyCols.alloc(&b, 1)
	b.X[0], b.Y[0], b.A[0] = 1, 2, 3
	ps.add(&a, &b)
	if len(ps) != 1 || a.X[0] != 1 || a.Y[0] != 0 || a.A[0] != 0 {
		t.Errorf("pairs %d, X %v Y %v A %v: want X alone added", len(ps), a.X, a.Y, a.A)
	}
	if got := pairsByName(toyCols, toyCols, "Y"); len(got) != 1 {
		t.Errorf("except Y: %d pairs, want 1", len(got))
	}
	panics := func(name string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: no panic", name)
			}
		}()
		f()
	}
	totals := colSet[toyTotals]{{"Z", func(a *toyTotals) *[]float64 { return &a.Z }, nil}}
	panics("no source column", func() { pairsByName(totals, toyCols) })
	panics("stale except", func() { pairsByName(toyCols, toyCols, "Gone") })
}

// cloneFlows copies scalars and columns (nil stays nil); orNew makes once;
// reuse remakes only for nil or another length.
func TestCloneOrNewReuse(t *testing.T) {
	if cloneFlows((*toyFlows)(nil), toyCols) != nil {
		t.Error("clone of nil is not nil")
	}
	var f toyFlows
	toyCols.alloc(&f, 2)
	f.X[1], f.A[0], f.Count = 5, 7, 3
	c := cloneFlows(&f, toyCols)
	c.X[1] = 0
	if c.Count != 3 || c.A[0] != 7 || f.X[1] != 5 {
		t.Errorf("clone: Count %d A %v, original X %v", c.Count, c.A, f.X)
	}

	var p *toyFlows
	made := orNew(&p, 3, toyCols)
	if p != made || len(p.Y) != 3 || orNew(&p, 9, toyCols) != made {
		t.Error("orNew: want one make, with 3 months")
	}

	var r *toyFlows
	first := reuse(&r, 2, toyCols)
	first.X[0] = 1
	if again := reuse(&r, 2, toyCols); again != first || again.X[0] != 1 {
		t.Error("reuse: same length remade or cleared")
	}
	if other := reuse(&r, 4, toyCols); other == first || len(other.B) != 4 || r != other {
		t.Error("reuse: another length not remade")
	}
}

func someContain(xs []string, sub string) bool {
	return slices.ContainsFunc(xs, func(x string) bool { return strings.Contains(x, sub) })
}

// toyFlows is a struct of columns for testing the sets themselves.
type toyFlows struct {
	X, Y []float64
	toyEmbedded
	Due     []bool
	scratch []float64
	Count   int
}

type toyEmbedded struct{ A, B []float64 }

var toyEmbeddedCols = colSet[toyEmbedded]{
	{"A", func(f *toyEmbedded) *[]float64 { return &f.A }, nil},
	{"B", func(f *toyEmbedded) *[]float64 { return &f.B }, nil},
}

var toyCols = colSet[toyFlows]{
	{"X", func(f *toyFlows) *[]float64 { return &f.X }, nil},
	{"Y", func(f *toyFlows) *[]float64 { return &f.Y }, nil},
	embed("toyEmbedded", func(f *toyFlows) *toyEmbedded { return &f.toyEmbedded }, toyEmbeddedCols),
	sliceCol("Due", func(f *toyFlows) *[]bool { return &f.Due }),
}

type toyTotals struct{ X, Z, Y2 []float64 }

var toyPairs = pairs[toyTotals, toyFlows]{
	{func(a *toyTotals) *[]float64 { return &a.X }, func(f *toyFlows) *[]float64 { return &f.X }},
	{func(a *toyTotals) *[]float64 { return &a.Y2 }, func(f *toyFlows) *[]float64 { return &f.Y }},
}

// The set operations on the toy struct, the embedded set and the bool
// column included; pairs add with a rename.
func TestColumnSetOperations(t *testing.T) {
	var a toyFlows
	toyCols.alloc(&a, 3)
	if len(a.X) != 3 || len(a.A) != 3 || len(a.B) != 3 || len(a.Due) != 3 || a.scratch != nil {
		t.Fatalf("alloc: %+v", a)
	}
	for i := range 3 {
		a.X[i], a.Y[i], a.A[i], a.B[i], a.Due[i] = float64(i+1), float64(10*i), -float64(i), 0.5, i == 1
	}
	a.Y[0] = negZero
	var b toyFlows
	toyCols.clone(&b, &a)
	if !reflect.DeepEqual(a, b) || !isNegZero(b.Y[0]) {
		t.Fatalf("clone %+v, want %+v", b, a)
	}
	b.X[0], b.A[0], b.Due[0] = 99, 99, true
	if a.X[0] != 1 || a.A[0] != 0 || a.Due[0] {
		t.Fatal("clone shares arrays")
	}
	var z toyFlows
	toyCols.clone(&z, &toyFlows{})
	if z.X != nil || z.A != nil || z.Due != nil {
		t.Fatalf("clone of nil columns: %+v", z)
	}
	var e toyFlows
	toyEmbeddedCols.alloc(&e.toyEmbedded, 3)
	e.X, e.Y = make([]float64, 3), make([]float64, 3)
	set := colSet[toyFlows]{toyCols[0], toyCols[1], toyCols[2]} // a bool column cannot be added
	set.add(&e, &a)
	set.add(&e, &a)
	if e.X[2] != 6 || e.A[2] != -4 || e.B[1] != 1 || e.Y[0] != 0 || isNegZero(e.Y[0]) {
		t.Fatalf("add: %+v", e)
	}
	set.addAt(&e, &a, 1)
	set.copyAt(&b, &a, 0)
	if e.X[1] != 6 || e.X[0] != 2 || b.X[0] != 1 || b.A[0] != 0 {
		t.Fatalf("addAt, copyAt: %+v %+v", e, b)
	}
	toyCols.clear(&a)
	if !reflect.DeepEqual(a, toyFlows{X: make([]float64, 3), Y: make([]float64, 3), toyEmbedded: toyEmbedded{A: make([]float64, 3), B: make([]float64, 3)},
		Due: make([]bool, 3)}) {
		t.Fatalf("clear: %+v", a)
	}
	tot := toyTotals{X: []float64{1, 1, 1}, Z: []float64{5, 5, 5}, Y2: []float64{0, 0, 0}}
	toyPairs.add(&tot, &b)
	if !slices.Equal(tot.X, []float64{2, 3, 4}) || !slices.Equal(tot.Z, []float64{5, 5, 5}) || !slices.Equal(tot.Y2, []float64{0, 10, 20}) {
		t.Fatalf("pairs add: %+v", tot)
	}
	if got := toyCols.names(); !slices.Equal(got, []string{"X", "Y", "toyEmbedded", "Due"}) {
		t.Fatalf("names %q", got)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("adding a bool column did not panic")
			}
		}()
		toyCols.add(&e, &a)
	}()
}

var negZero = func() float64 { z := 0.0; return -z }()

func isNegZero(x float64) bool { return x == 0 && 1/x < 0 }

// fieldKey is a field by address and type: an embedded struct's first
// field has its address.
type fieldKey struct {
	addr uintptr
	typ  reflect.Type
}

// fields maps each field of the struct v points to, by address and type,
// to its name.
func fieldsOf(v reflect.Value) map[fieldKey]string {
	out := map[fieldKey]string{}
	for i := range v.NumField() {
		f := v.Field(i)
		out[fieldKey{f.UnsafeAddr(), f.Type()}] = v.Type().Field(i).Name
	}
	return out
}

var timeColumnType = reflect.TypeFor[time.Time]()

// isColumnType reports whether a field of type typ must be in its struct's
// set or listed in notColumns: a slice of float64, int, bool, string or
// time.Time, or a struct holding []float64 fields (an embedded set, or one
// handled by hand). Pointers to sub-structs, slices of structs (nested
// lists) and maps are each handled by the wrapper that owns them.
func isColumnType(typ reflect.Type) bool {
	switch typ.Kind() {
	case reflect.Slice:
		switch e := typ.Elem(); e.Kind() {
		case reflect.Float64, reflect.Int, reflect.Bool, reflect.String:
			return true
		default:
			return e == timeColumnType
		}
	case reflect.Struct:
		for i := range typ.NumField() {
			if typ.Field(i).Type == reflect.TypeFor[[]float64]() {
				return true
			}
		}
	}
	return false
}

// setProblems lists what is wrong with set: an entry that is not a field
// of S, a field listed twice, a column field neither in the set nor in
// notColumns (or in both), a notColumns entry that is not a field, a name
// used twice.
func setProblems[S any](set colSet[S], notColumns map[string]string) []string {
	var out []string
	var s S
	v := reflect.ValueOf(&s).Elem()
	sName := v.Type().Name()
	fields := fieldsOf(v)
	covered, names := map[string]bool{}, map[string]bool{}
	for _, c := range set {
		if names[c.name] {
			out = append(out, fmt.Sprintf("name %q used twice", c.name))
		}
		names[c.name] = true
		var p any
		if c.ops != nil {
			p = c.ops.field(&s)
		} else {
			p = c.get(&s)
		}
		pv := reflect.ValueOf(p)
		f, ok := fields[fieldKey{pv.Pointer(), pv.Type().Elem()}]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("entry %s is not a field of %s", c.name, sName))
		case covered[f]:
			out = append(out, fmt.Sprintf("%s.%s is listed twice", sName, f))
		}
		covered[f] = true
	}
	for i := range v.NumField() {
		sf := v.Type().Field(i)
		_, skip := notColumns[sf.Name]
		switch {
		case covered[sf.Name] && skip:
			out = append(out, fmt.Sprintf("%s.%s is in the set and in notColumns", sName, sf.Name))
		case !covered[sf.Name] && !skip && isColumnType(sf.Type):
			out = append(out, fmt.Sprintf("%s.%s is not in the set: add it, or list it in notColumns with the reason", sName, sf.Name))
		}
	}
	for name := range notColumns {
		if _, ok := v.Type().FieldByName(name); !ok {
			out = append(out, fmt.Sprintf("notColumns: %s.%s is not a field", sName, name))
		}
	}
	slices.Sort(out)
	return append(out, allocProblems(set)...)
}

// allocProblems checks the set's alloc sizes every float column it reaches
// (an embedded set's too), and every column of another type.
func allocProblems[S any](set colSet[S]) []string {
	var out []string
	var s S
	set.alloc(&s, 3)
	for _, c := range set {
		var p reflect.Value
		if c.ops != nil {
			p = reflect.ValueOf(c.ops.field(&s)).Elem()
		} else {
			p = reflect.ValueOf(c.get(&s)).Elem()
		}
		for _, n := range lengths(p) {
			if n != 3 {
				out = append(out, fmt.Sprintf("alloc leaves %s with %d months, want 3", c.name, n))
				break
			}
		}
	}
	return out
}

// lengths are the lengths of v's slice, or of every float column of v's
// struct (and of the structs in it).
func lengths(v reflect.Value) []int {
	switch v.Kind() {
	case reflect.Slice:
		return []int{v.Len()}
	case reflect.Struct:
		var out []int
		for i := range v.NumField() {
			if f := v.Field(i); f.Type() == reflect.TypeFor[[]float64]() || f.Kind() == reflect.Struct {
				out = append(out, lengths(f)...)
			}
		}
		return out
	}
	return nil
}

// pairsProblems lists what is wrong with ps: a dst that is not a float
// field of D, a field filled twice, a float field of D neither filled nor
// listed in elsewhere (or both), an elsewhere entry that is not a field.
func pairsProblems[D, S any](ps pairs[D, S], elsewhere map[string]string) []string {
	var out []string
	var d D
	v := reflect.ValueOf(&d).Elem()
	dName := v.Type().Name()
	fields := fieldsOf(v)
	filled := map[string]bool{}
	for i, p := range ps {
		f, ok := fields[fieldKey{reflect.ValueOf(p.dst(&d)).Pointer(), reflect.TypeFor[[]float64]()}]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("pair %d: dst is not a float field of %s", i, dName))
		case filled[f]:
			out = append(out, fmt.Sprintf("%s.%s is filled twice", dName, f))
		}
		filled[f] = true
	}
	for i := range v.NumField() {
		sf := v.Type().Field(i)
		_, skip := elsewhere[sf.Name]
		switch {
		case filled[sf.Name] && skip:
			out = append(out, fmt.Sprintf("%s.%s is filled and listed as filled elsewhere", dName, sf.Name))
		case !filled[sf.Name] && !skip && sf.Type == reflect.TypeFor[[]float64]():
			out = append(out, fmt.Sprintf("%s.%s is not filled: add a pair, or list it as filled elsewhere with the reason", dName, sf.Name))
		}
	}
	for name := range elsewhere {
		if _, ok := v.Type().FieldByName(name); !ok {
			out = append(out, fmt.Sprintf("elsewhere: %s.%s is not a field", dName, name))
		}
	}
	slices.Sort(out)
	return out
}

// columnsOf lists s's float columns, in the set's order (not those of an
// embedded set).
func columnsOf[S any](set colSet[S], s *S) [][]float64 {
	var out [][]float64
	for _, c := range set {
		if c.ops == nil {
			out = append(out, *c.get(s))
		}
	}
	return out
}

// Every CashFlows column is in exactly one column group, every group is a
// distinct bit, and every policy pair adds from a column of the group it
// is listed under: AddPolicy adds a group's pairs only when the policy
// wrote that group.
func TestCashFlowGroups(t *testing.T) {
	var c CashFlows
	seen := map[any]colGroup{}
	var all colGroup
	for _, g := range cashFlowGroups {
		if g.group == 0 || g.group&(g.group-1) != 0 || all&g.group != 0 {
			t.Errorf("group %b is not one new bit", g.group)
		}
		all |= g.group
		for _, col := range g.cols {
			var field any
			if col.ops != nil {
				field = col.ops.field(&c)
				if x, ok := field.(*ExpenseFlows); ok { // its columns are the group's too
					for _, ec := range expenseCols {
						seen[any(ec.get(x))] = g.group
					}
				}
			} else {
				field = col.get(&c)
			}
			if other, ok := seen[field]; ok {
				t.Errorf("column %s is in groups %b and %b", col.name, other, g.group)
			}
			seen[field] = g.group
		}
	}
	if all != grpAll {
		t.Errorf("the groups are %b, grpAll is %b", all, grpAll)
	}
	for _, g := range policyPairsByGroup {
		for _, p := range g.pairs {
			if got := seen[any(p.src(&c))]; got != g.group {
				t.Errorf("a policy pair under group %b adds a column of group %b", g.group, got)
			}
		}
	}
}

// Every feature group's column of AccountValueFlows (and of each account)
// is one of the struct's columns, in one group only.
func TestAVGroups(t *testing.T) {
	var f AccountValueFlows
	cols := map[any]bool{}
	for _, c := range avFlowCols {
		if c.ops == nil {
			cols[any(c.get(&f))] = true
		}
	}
	seen := map[any]bool{}
	for _, g := range avGroupCols {
		for _, c := range g.cols {
			p := any(c.get(&f))
			if !cols[p] || seen[p] {
				t.Errorf("group %b: column %s is not an AccountValueFlows column, or is in two groups", g.group, c.name)
			}
			seen[p] = true
		}
	}
	var a AccountFlows
	acols := map[any]bool{}
	for _, c := range accountCols {
		acols[any(c.get(&a))] = true
	}
	for _, g := range accountGroupCols {
		for _, c := range g.cols {
			if !acols[any(c.get(&a))] {
				t.Errorf("group %b: column %s is not an AccountFlows column", g.group, c.name)
			}
		}
	}
}
