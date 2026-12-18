package assumptions

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// blockVarying is a block-valued assumption the liability file can hold:
// its key and its Varying's type.
type blockVarying struct {
	key string
	typ reflect.Type
}

// blockVaryings walks a file type for its block-valued assumptions.
func blockVaryings(t reflect.Type) []blockVarying {
	var out []blockVarying
	var walk func(t reflect.Type, prefix string, depth int)
	walk = func(t reflect.Type, prefix string, depth int) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
			if t.Kind() == reflect.Slice {
				prefix += "[]"
			}
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || depth > 8 {
			return
		}
		if isVaryingType(t) {
			rules, _ := t.FieldByName("rules")
			val, _ := rules.Type.Elem().FieldByName("value")
			if blockType(val.Type) != nil {
				out = append(out, blockVarying{prefix, t})
			}
			return
		}
		for i := range t.NumField() {
			f := t.Field(i)
			name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if strings.Contains(opts, "inline") {
				walk(f.Type, prefix, depth+1)
				continue
			}
			if name == "" || name == "-" || !f.IsExported() || f.Tag.Get("deprecated") != "" {
				continue
			}
			k := name
			if prefix != "" {
				k = prefix + "." + name
			}
			walk(f.Type, k, depth+1)
		}
	}
	walk(t, "", 0)
	return out
}

// blockLeafInventory is every block-valued assumption of the liability
// file and the number leaves it can read from the in-force file
// (BlockLeaves). A new block fails TestBlockLeafInventory until listed
// here, so that its numbers take from_inforce too.
var blockLeafInventory = map[string][]string{
	"lapse.dynamic":                                   {"market_rate.rate", "market_rate.scalar", "market_rate.spread", "sensitivity", "floor", "cap"},
	"mortality.improvement":                           {"rate", "base_year", "last_year", "years"},
	"post_level_term.art_premium_per_1000":            {"start_age", "rates"},
	"post_level_term.guaranteed_art_premium_per_1000": {"start_age", "rates"},
	"post_level_term.art_modal_factors":               {"annual", "semiannual", "quarterly", "monthly"},
	"premium.modal_factors":                           {"annual", "semiannual", "quarterly", "monthly"},
	"cash_values":                                     {"pct_of_face.by_policy_year"}, // a list by policy year (UI03); labels and lists of cash values: no leaf
	"death_benefit":                                   {"face_growth.to_policy_year", "face_growth.max_multiple", "face_by_policy_year"},
	"limited_death_benefit":                           nil, // choices and a list of periods: no number leaf
	"account_value.crediting":                         creditingLeaves,
	"account_value.contract.market_value_adjustment":  mvaLeaves,
	"universal_life.crediting":                        creditingLeaves,
	"universal_life.secondary_guarantees[].credited_rate_by_policy_year":         rateSourceLeaves,
	"universal_life.secondary_guarantees[].coi_by_attained_age":                  {"start_age", "rates"},
	"universal_life.secondary_guarantees[].minimum_premium_annual":               nil, // one number or a table: the whole value, not a leaf
	"fixed_indexed_annuity.contract.market_value_adjustment":                     append(slices.Clone(mvaLeaves), "reference_rate"),
	"fixed_indexed_annuity.strategies[].declared_rate_by_policy_year":            rateSourceLeaves,
	"fixed_indexed_annuity.strategies[].renewal.budget":                          nil,
	"fixed_indexed_annuity.strategies[].renewal.pricing.risk_free":               nil,
	"interest_sensitive_whole_life.accumulation_rate":                            creditingLeaves,
	"interest_sensitive_whole_life.market_value_adjustment":                      mvaLeaves,
	"indexed_universal_life.crediting":                                           creditingLeaves,
	"indexed_universal_life.secondary_guarantees[].credited_rate_by_policy_year": rateSourceLeaves,
	"indexed_universal_life.secondary_guarantees[].coi_by_attained_age":          {"start_age", "rates"},
	"indexed_universal_life.secondary_guarantees[].minimum_premium_annual":       nil,
	"indexed_universal_life.strategies[].declared_rate_by_policy_year":           rateSourceLeaves,
	"indexed_universal_life.strategies[].renewal.budget":                         nil, // a word or a rate source: no number leaf
	"indexed_universal_life.strategies[].renewal.pricing.risk_free":              nil,
	"dividends.accumulation_rate":                                                flooredLeaves,
	"dividends.interest_adjustment.dividend_rate":                                flooredLeaves,
	"policy_loans.charged_rate":                                                  flooredLeaves, // the loader refuses its floor
	"riders[].claim_rate":                                                        {"scalar"},
	"riders[].claim_cost_per_1000":                                               {"scalar"},
	"riders[].incidence":                                                         {"scalar"},
	"riders[].mortality":                                                         {"scalar"},
	"riders[].premium_per_1000":                                                  {"scalar"},
}

var (
	rateSourceLeaves = []string{"rate", "scalar", "spread"}
	flooredLeaves    = []string{"rate", "scalar", "spread", "floor"}
	creditingLeaves  = []string{"guarantee_months",
		"stub.rate", "stub.scalar", "stub.spread", "issue.rate", "issue.scalar", "issue.spread",
		"renewal.rate", "renewal.scalar", "renewal.spread", "floor", "ceiling"}
	mvaLeaves = []string{"period_months", "market_rate.rate", "market_rate.scalar", "market_rate.spread", "floor", "cap"}
)

// Every block-valued assumption is in the inventory with its number
// leaves, and each leaf decodes from {from_inforce, default} and resolves
// per record to the record's number.
func TestBlockLeafInventory(t *testing.T) {
	found := map[string]bool{}
	for _, b := range blockVaryings(reflect.TypeFor[liabilityFile]()) {
		found[b.key] = true
		want, listed := blockLeafInventory[b.key]
		if !listed {
			t.Errorf("%s is a block-valued assumption missing from blockLeafInventory: list it with its number leaves (BlockLeaves)", b.key)
			continue
		}
		rules, _ := b.typ.FieldByName("rules")
		val, _ := rules.Type.Elem().FieldByName("value")
		var got []string
		for _, l := range BlockLeaves(blockType(val.Type), "") {
			got = append(got, l.Key)
			checkLeafReads(t, b, l)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: leaves %v, inventory %v", b.key, got, want)
		}
	}
	for k := range blockLeafInventory {
		if !found[k] {
			t.Errorf("blockLeafInventory lists %s, which the liability file no longer has", k)
		}
	}
}

// checkLeafReads decodes the block's Varying with only the leaf, read from
// attribute x, and resolves it for a record.
func checkLeafReads(t *testing.T, b blockVarying, l BlockLeaf) {
	t.Helper()
	parts := strings.Split(l.Key, ".")
	body := "{from_inforce: x, default: 3}"
	for i := len(parts) - 1; i >= 0; i-- {
		body = "{" + parts[i] + ": " + body + "}"
	}
	pv := reflect.New(b.typ)
	if err := yaml.UnmarshalWithOptions([]byte(body), pv.Interface(), yaml.Strict()); err != nil {
		t.Errorf("%s.%s: %v", b.key, l.Key, err)
		return
	}
	for attr, want := range map[string]float64{"7": 7, "": 3} {
		out := pv.MethodByName("For").Call([]reflect.Value{reflect.ValueOf(Policy{Attrs: map[string]string{"x": attr}})})
		if err, _ := out[1].Interface().(error); err != nil {
			t.Errorf("%s.%s, x = %q: %v", b.key, l.Key, attr, err)
			continue
		}
		if got := leafAt(out[0], parts); got != want {
			t.Errorf("%s.%s, x = %q: leaf %v, want %v", b.key, l.Key, attr, got, want)
		}
	}
}

// leafAt is the number at the key path in a decoded block.
func leafAt(v reflect.Value, parts []string) float64 {
	c := reflect.New(v.Type()).Elem()
	c.Set(v)
	v = c
	for _, k := range parts {
		for v.Kind() == reflect.Pointer {
			v = v.Elem()
		}
		if m, ok := v.Addr().Interface().(mappingForm); ok {
			v = v.FieldByName(m.mappingField()).Elem()
		}
		v = v.FieldByIndex(yamlFieldIndex(v.Type(), k))
	}
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if v.Kind() == reflect.Int {
		return float64(v.Int())
	}
	if v.Kind() == reflect.Slice { // a list by policy year read as [x] (UI03)
		if v.Len() == 0 {
			return math.NaN()
		}
		return v.Index(0).Float()
	}
	return v.Float()
}

// fdaWithLeaves is the FDA fixture with numbers of its crediting rules
// read from the in-force file.
func fdaWithLeaves(t *testing.T, replace ...string) string {
	t.Helper()
	b, err := os.ReadFile("../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for i := 0; i+1 < len(replace); i += 2 {
		if !strings.Contains(s, replace[i]) {
			t.Fatalf("fixture has no %q", replace[i])
		}
		s = strings.Replace(s, replace[i], replace[i+1], 1)
	}
	testdata, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	s = strings.ReplaceAll(s, "interest_scenarios.yaml", filepath.Join(testdata, "interest_scenarios.yaml"))
	s = strings.ReplaceAll(s, "../tables", tables)
	p := filepath.Join(t.TempDir(), "fda.yaml")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const fixtureFloor = "floor: 0.01                                  # guaranteed minimum rate"

// A reported case: each policy's guaranteed minimum rate, an in-force
// attribute, is its crediting floor; a blank cell takes the default, a
// blank without one is the record's error, and the loader's checks run on
// each record's rules.
func TestCreditingFloorFromInforce(t *testing.T) {
	b, err := loadFixture(t, fdaWithLeaves(t, fixtureFloor, "floor: {from_inforce: guaranteed_min_rate, default: 0.01}"))
	if err != nil {
		t.Fatal(err)
	}
	uses := AttributeUsesOf(b).FromInforce()
	if len(uses) != 1 || uses[0] != (AttributeUse{Key: "account_value.crediting.floor", Attribute: "guaranteed_min_rate", FromInforce: true}) {
		t.Errorf("uses = %+v", uses)
	}
	if b.AccountValue.Crediting.IsFlat() {
		t.Error("crediting reads the in-force file, so it is not one value for every policy")
	}
	for cell, want := range map[string]float64{"0.02": 0.02, "": 0.01, " 0.015 ": 0.015} {
		c, err := b.AccountValue.Crediting.For(Policy{Attrs: map[string]string{"guaranteed_min_rate": cell}})
		if err != nil {
			t.Fatalf("%q: %v", cell, err)
		}
		if c.Floor != want || c.Ceiling == nil || *c.Ceiling != 0.20 || c.Stub.Rate != 0.0425 || c.GuaranteeMonths != 12 {
			t.Errorf("%q: %+v, want floor %v and the rest as the file gives", cell, c, want)
		}
	}
	// The block the rule holds is not changed by a record's read.
	if c, _ := b.AccountValue.Crediting.For(Policy{Attrs: map[string]string{}}); c.Floor != 0.01 {
		t.Errorf("after reads, a blank record's floor is %v", c.Floor)
	}
	for cell, msg := range map[string]string{
		"0.25": "floor read from in-force attribute guaranteed_min_rate = 0.25: account_value.crediting.ceiling = 0.2 must not be below the floor 0.25",
		"abc":  `floor: in-force attribute guaranteed_min_rate = "abc" is not a number`,
		"NaN":  "is not a finite number",
	} {
		_, err := b.AccountValue.Crediting.For(Policy{Attrs: map[string]string{"guaranteed_min_rate": cell}})
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: err = %v, want %q", cell, err, msg)
		}
		if err := AttributeUsesOf(b).Check(Policy{Attrs: map[string]string{"guaranteed_min_rate": cell}}); err == nil {
			t.Errorf("%q: the in-force reader's check passes", cell)
		}
	}

	nodef, err := loadFixture(t, fdaWithLeaves(t, fixtureFloor, "floor: {from_inforce: guaranteed_min_rate}"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = nodef.AccountValue.Crediting.For(Policy{Attrs: map[string]string{"guaranteed_min_rate": ""}})
	if err == nil || !strings.Contains(err.Error(), "account_value.crediting: floor: in-force attribute guaranteed_min_rate is blank, and from_inforce has no default") {
		t.Errorf("blank without a default: err = %v", err)
	}
	if c, err := nodef.AccountValue.Crediting.For(Policy{Attrs: map[string]string{"guaranteed_min_rate": "0.02"}}); err != nil || c.Floor != 0.02 {
		t.Errorf("no default, 0.02: %+v %v", c, err)
	}
}

// A number in a rate source and a whole number (the guarantee period)
// read the in-force file too; in a rule list, each rule reads its own.
func TestBlockLeavesInRules(t *testing.T) {
	b, err := loadFixture(t, fdaWithLeaves(t,
		"guarantee_months: 12 ", "guarantee_months: {from_inforce: term, default: 12} ",
		"renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}", "renewal: {tenor: 5y, scalar: 1.0, spread: {from_inforce: renewal_spread, default: -0.01}}"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.AccountValue.Crediting.For(Policy{Attrs: map[string]string{"term": "36", "renewal_spread": "-0.02"}})
	if err != nil || c.GuaranteeMonths != 36 || c.Renewal.Spread != -0.02 || c.Renewal.Tenor != "5y" {
		t.Errorf("%+v %v", c, err)
	}
	if _, err := b.AccountValue.Crediting.For(Policy{Attrs: map[string]string{"term": "1.5"}}); err == nil || !strings.Contains(err.Error(), "is not a whole number") {
		t.Errorf("a fractional guarantee period: err = %v", err)
	}
	if _, err := b.AccountValue.Crediting.For(Policy{Attrs: map[string]string{"term": "0"}}); err == nil || !strings.Contains(err.Error(), "guarantee_months") {
		t.Errorf("a guarantee period of 0: err = %v", err)
	}

	rules := `  crediting:
    - plan: SPDA5
      value:
        guarantee_months: 12
        stub:    {rate: 0.0425}
        issue:   {rate: 0.0450}
        renewal: {rate: 0.04}
        floor: {from_inforce: guaranteed_min_rate, default: 0.01}
    - value:
        guarantee_months: 12
        stub:    {rate: 0.0425}
        issue:   {rate: 0.0450}
        renewal: {rate: 0.04}
        floor: 0.015
  contract:`
	src, _ := os.ReadFile("../testdata/liability_assumptions_fda.yaml")
	s := string(src)
	start, end := strings.Index(s, "  crediting:"), strings.Index(s, "  contract:")
	b, err = loadFixture(t, fdaWithLeaves(t, s[start:end+len("  contract:")], rules))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		plan, cell string
		want       float64
	}{{"SPDA5", "0.02", 0.02}, {"SPDA5", "", 0.01}, {"SPDA7", "0.02", 0.015}} {
		got, err := b.AccountValue.Crediting.For(Policy{PlanCode: c.plan, Attrs: map[string]string{"guaranteed_min_rate": c.cell}})
		if err != nil || got.Floor != c.want {
			t.Errorf("%s %q: floor %v (%v), want %v", c.plan, c.cell, got.Floor, err, c.want)
		}
	}
}

// Strict YAML: the map form only where the leaf is a number. Elsewhere,
// and with a key other than from_inforce and default, it is an error.
func TestBlockLeafStrict(t *testing.T) {
	for _, c := range []struct{ from, to, msg string }{
		{"stub:    {rate: 0.0425}", "stub: {from_inforce: stub_rate}", "from_inforce"},
		{"renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}", "renewal: {tenor: {from_inforce: t}, scalar: 1.0, spread: -0.0100}", "not a block of keys"},
		{fixtureFloor, "floor: {from_inforce: gmr, scale: 2}", `unknown key "scale" with from_inforce`},
		{fixtureFloor, "floor: {from_inforce: gmr, default: abc}", "default"},
		{fixtureFloor, "floor: {from_inforce: Bad-Name}", "lower snake case"},
		{fixtureFloor, "floor: {from_inforce: plan}", "reserved rule key"},
	} {
		_, err := LoadBasis(fdaWithLeaves(t, c.from, c.to))
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s: err = %v, want %q", c.to, err, c.msg)
		}
	}
}

// Metamorphic: a leaf read from an attribute that is the same for every
// record resolves to the block with that number written in.
func TestBlockLeafConstantEqualsValue(t *testing.T) {
	read, err := loadFixture(t, fdaWithLeaves(t, fixtureFloor, "floor: {from_inforce: gmr}"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := loadFixture(t, fdaWithLeaves(t, fixtureFloor, "floor: 0.0175"))
	if err != nil {
		t.Fatal(err)
	}
	for _, plan := range []string{"SPDA5", "SPDA7"} {
		p := Policy{PlanCode: plan, Attrs: map[string]string{"gmr": "0.0175"}}
		a, err1 := read.AccountValue.For(p)
		b, err2 := plain.AccountValue.For(p)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if !reflect.DeepEqual(a.Crediting, b.Crediting) {
			t.Errorf("%s: read %+v, written %+v", plan, a.Crediting, b.Crediting)
		}
	}
}

// hold_stub: renewal may be left out; crediting.method is refused.
func TestCreditingHoldStub(t *testing.T) {
	b, err := LoadBasis(fdaWithLeaves(t, "renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}", "hold_stub: true"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.AccountValue.Crediting.For(Policy{})
	if err != nil || !c.HoldStub || c.Renewal != (scenarios.RateSource{}) {
		t.Errorf("%+v %v", c, err)
	}
	_, err = LoadBasis(fdaWithLeaves(t,
		"    stub:    {rate: 0.0425}                      # the rest of the current year\n    issue:   {rate: 0.0450}                      # new contracts' first year\n    renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}\n",
		"    method: earned\n    hold_stub: true\n"))
	if err == nil || !strings.Contains(err.Error(), "account_value.crediting.method is gone: give each rate its own source (rate, tenor, or earned_rate: portfolio); for example renewal: {earned_rate: portfolio, spread: -0.01}") {
		t.Errorf("method earned: %v", err)
	}
}

// A maturity age with a GLWB rider is refused: the rider's lifetime
// withdrawals would end at maturity.
func TestMaturityAgeWithGLWB(t *testing.T) {
	glwb, _ := filepath.Abs("../testdata/fda_glwb.yaml")
	p := filepath.Join(t.TempDir(), "b.yaml")
	if err := os.WriteFile(p, []byte("extends: "+glwb+"\nmaturity_age: 100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadFixture(t, p); err == nil || !strings.Contains(err.Error(), "maturity_age with a glwb rider is not supported") {
		t.Errorf("err = %v", err)
	}
	if _, err := loadFixture(t, fdaWithLeaves(t, "discount_rate: 0.045", "discount_rate: 0.045\nmaturity_age: 100")); err != nil {
		t.Errorf("an FDA without a GLWB: %v", err)
	}
}
