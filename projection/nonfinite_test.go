package projection

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// The no NaN or Inf rule (IV1d, nonfinite.go): a record whose results
// overflow stops the run, naming the record, the scenario, the first month
// and the column, and its in-force values large enough to explain it.

// runOne projects mps on e, as the runner does, and returns the run's error.
func runOne(t *testing.T, e *Engine, mps []ModelPoint, opt RunOptions) error {
	t.Helper()
	defer SetVerifyWrittenSets(verifyWritten.Load())
	SetVerifyWrittenSets(false) // verify mode reads a NaN the projection wrote as a month it did not write
	_, err := e.Run(context.Background(), NewSliceSource(mps), opt)
	return err
}

// nonFiniteOf is err's NonFiniteError, failing the test when it has none.
func nonFiniteOf(t *testing.T, err error) *NonFiniteError {
	t.Helper()
	var ne *NonFiniteError
	if !errors.As(err, &ne) {
		t.Fatalf("error %v, want a NonFiniteError", err)
	}
	if !errors.Is(err, yamlx.ErrNotFinite) {
		t.Errorf("%v is not yamlx.ErrNotFinite", err)
	}
	return ne
}

// yrtTreaties is the term line's YRT treaty file with its rates' scalar set
// to scalar, in dir.
func yrtTreaties(t *testing.T, scalar string) *reinsurance.Treaties {
	t.Helper()
	raw, err := os.ReadFile("../testdata/reinsurance_term_plt.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	text := strings.Replace(string(raw), "scalar: 1.00", "scalar: "+scalar, 1)
	text = strings.Replace(text, "table: yrt_rates_made_up.csv", "table: "+filepath.Join(td, "yrt_rates_made_up.csv"), 1)
	path := filepath.Join(t.TempDir(), "treaties.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	ts, err := reinsurance.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// Source A8, B5 and B6: each overflow fails the run with the record's
// NonFiniteError, in place of published NaN or Inf (A8) or an unrelated
// check's message (B5, the treaties' ceded net amount at risk; B6, a COI
// rate read at a NaN net amount at risk).
func TestNonFiniteRecord(t *testing.T) {
	fda := reuseLine{ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ""}
	ul := reuseLine{ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""}
	spia := reuseLine{ProductSPIA, "liability_assumptions_spia.yaml", "actuarigo_spia.yaml", "modelpoints_spia.csv", ""}
	term := reuseLine{ProductTerm, "liability_assumptions_term_plt.yaml", "actuarigo_term_plt.yaml", "modelpoints_term_plt.csv", ""}
	termYRT := term
	termYRT.treaties = "reinsurance_term_plt.yaml"
	fia := reuseLine{ProductFIA, "liability_assumptions_fia.yaml", "actuarigo_fia.yaml", "modelpoints_fia.csv", ""}
	cases := []struct {
		name     string
		line     reuseLine
		record   string
		edit     func(*ModelPoint)
		treaties string // the YRT scalar, "" for the line's own treaties
		want     string
		check    bool // a check in the projection meets the overflow first: ProjectInto stops on it
	}{
		{"A8 FDA policy_count", fda, "", func(mp *ModelPoint) { mp.PolicyCount = 1e308 }, "", "record SP7_M60_A, scenario 1, month 1 (2026-02): cash_value_in_force = +Inf is not a finite number; the record's in-force values include policy_count = 1e+308", false},
		{"A8 UL account_value", ul, "", func(mp *ModelPoint) { mp.AccountValue.Value = 1e308 }, "", "record UL_A_M35_NEW, scenario 1, month 1 (2026-02): death_benefit_bom = +Inf is not a finite number; the record's in-force values include account_value = 1e+308", false},
		{"A8 SPIA annuity_payment", spia, "", func(mp *ModelPoint) { mp.Annuity.Payment = 1e308 }, "", "record SPC10_M65_M, month 1 (2026-02): annuity_payments = +Inf is not a finite number; the record's in-force values include annuity_payment = 1e+308", false},
		{"A8 term YRT scalar", term, "PLT10_M55_A", func(*ModelPoint) {}, "1e308", "record PLT10_M55_A, month 1 (2026-02): ceded.yrt_plt_xs_150k.yrt_premiums = +Inf is not a finite number", false}, // every record ceded: the first
		{"B5 term policy_count, treaty linked", termYRT, "PLT10_M55_A", func(mp *ModelPoint) { mp.PolicyCount = 1e308 }, "", "record PLT10_M55_A, month 1 (2026-02): cash_value_in_force = +Inf is not a finite number; the record's in-force values include policy_count = 1e+308", true},
		{"B6 FIA strategy_current_rates", fia, "OVERRIDES_F67", func(mp *ModelPoint) {
			x := 1e308
			for i := range mp.FIA.CurrentRates {
				mp.FIA.CurrentRates[i] = &x
			}
		}, "", "record OVERRIDES_F67, scenario 1, month 9 (2026-10): net_amount_at_risk = NaN is not a finite number; the record's in-force values include strategy_current_rates = 1e+308", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, mps := reuseEngine(t, c.line)
			if c.treaties != "" {
				if err := e.SetTreaties(yrtTreaties(t, c.treaties)); err != nil {
					t.Fatal(err)
				}
			}
			k := 0
			for i := range mps {
				if mps[i].ID == c.record {
					k = i
				}
			}
			c.edit(&mps[k])
			if c.record != "" && mps[k].ID != c.record {
				t.Fatalf("no record %s", c.record)
			}
			if c.check {
				defer SetVerifyWrittenSets(verifyWritten.Load())
				SetVerifyWrittenSets(false)
				_, err := e.ProjectInto(mps[k], e.NewCashFlows())
				if got := nonFiniteOf(t, err).Error(); got != c.want {
					t.Errorf("the check's message\n got %s\nwant %s", got, c.want)
				}
			}
			for _, opt := range []RunOptions{
				{Workers: 1},               // the batch's aggregates, then the record found again
				{Workers: 2, BatchSize: 2}, // in another batch, among others
				{Workers: 1, Detail: func(ModelPoint) bool { return true }}, // its monthly detail kept
			} {
				err := runOne(t, e, mps, opt)
				ne := nonFiniteOf(t, err)
				if ne.Record != mps[k].ID {
					t.Errorf("record %q, want %q", ne.Record, mps[k].ID)
				}
				if got := err.Error(); got != c.want {
					t.Errorf("message\n got %s\nwant %s", got, c.want)
				}
			}
		})
	}
}

// The value one step inside: a large but finite policy count projects.
func TestNonFiniteControl(t *testing.T) {
	defer SetVerifyWrittenSets(verifyWritten.Load())
	SetVerifyWrittenSets(false)
	e, mps := reuseEngine(t, reuseLine{ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ""})
	mps[0].PolicyCount = 1e290
	if err := runOne(t, e, mps, RunOptions{Workers: 1}); err != nil {
		t.Fatal(err)
	}
}

// Records each finite whose total overflows: the group's total is named,
// not a record.
func TestNonFiniteGroupTotal(t *testing.T) {
	e, mps := reuseEngine(t, reuseLine{ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ""})
	agg := NewAggregate(e.Months())
	agg.Premiums[2] = math.Inf(1) // the records' premiums added up past the largest float64
	bt := &batch{mps: mps[:3], groups: map[string]*Aggregate{"SP7": agg}}
	err := e.checkBatchFinite(bt, e.NewCashFlows(), RunOptions{GroupByName: "plan_code"})
	ne := nonFiniteOf(t, err)
	if ne.Record != "" || ne.Group != "plan_code SP7" {
		t.Errorf("record %q, group %q; want the group plan_code SP7", ne.Record, ne.Group)
	}
	if want := "plan_code SP7, scenario 1, month 3 (2026-04): the total over its records of premiums = +Inf is not a finite number, though no one record's is"; err.Error() != want {
		t.Errorf("message\n got %s\nwant %s", err, want)
	}
}

// A check that stops on an error of its own is not renamed: only a check
// meeting a value that is not finite (notFiniteOperand) is, and only by
// the months it had written.
func TestOverflowErrorOnlyOperands(t *testing.T) {
	e, mps := reuseEngine(t, reuseLine{ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ""})
	cf := e.NewCashFlows()
	if _, err := e.ProjectInto(mps[0], cf); err != nil {
		t.Fatal(err)
	}
	cf.Premiums[5] = math.Inf(1) // a month after the check's: the last record's, or NaN in verify mode
	plain := errors.New("a check of its own")
	if got := e.overflowError(&mps[0], cf, plain); got != plain {
		t.Errorf("a plain error became %v", got)
	}
	got := e.overflowError(&mps[0], cf, notFiniteOperand("net_amount_at_risk", math.NaN(), 3, 3))
	if ne := nonFiniteOf(t, got); ne.Column != "net_amount_at_risk" || ne.Month != 4 {
		t.Errorf("got %v: want the check's value at month 4, not a month it had not written", got)
	}
	cf.Premiums[2] = math.Inf(1)
	got = e.overflowError(&mps[0], cf, notFiniteOperand("net_amount_at_risk", math.NaN(), 3, 3))
	if ne := nonFiniteOf(t, got); ne.Column != "premiums" || ne.Month != 3 {
		t.Errorf("got %v: want premiums at month 3, where the overflow began", got)
	}
}

// summaryNonFinite reads every number of a record's summary its outputs
// publish: each set to NaN in turn is found. The ones it leaves out are
// inputs (the model point, the basis' terms and scalars) or counts.
func TestSummaryNonFiniteCoversSummary(t *testing.T) {
	skip := map[string]bool{"ModelPoint": true, "Endowment": true, "Deferred": true, "UniversalLife": true,
		"MortalityScalar": true, "MortalityAdditive": true, "LapseScalar": true, "LapseAdditive": true,
		"PaidUpLapseScalar": true, "PaidUpLapseAdditive": true}
	var s Summary
	s.SG = &SGSummary{OpeningFundingByGuarantee: []SGOpeningFunding{{}}, OpeningShadow: []float64{0}}
	s.Capped = &CapTally{}
	n := 0
	var visit func(v reflect.Value, path string)
	visit = func(v reflect.Value, path string) {
		switch v.Kind() {
		case reflect.Float64:
			n++
			v.SetFloat(math.NaN())
			if name, _ := summaryNonFinite(&s); name == "" {
				t.Errorf("summaryNonFinite misses %s", path)
			}
			v.SetFloat(0)
		case reflect.Pointer:
			if !v.IsNil() {
				visit(v.Elem(), path)
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				visit(v.Index(i), path+"[]")
			}
		case reflect.Struct:
			for i := range v.NumField() {
				f := v.Type().Field(i)
				if !f.IsExported() || path == "" && skip[f.Name] {
					continue
				}
				visit(v.Field(i), path+"."+f.Name)
			}
		}
	}
	visit(reflect.ValueOf(&s).Elem(), "")
	if n < 50 {
		t.Errorf("only %d numbers visited", n)
	}
}

// The walk names a column as the output files do.
func TestSnakeCase(t *testing.T) {
	for in, want := range map[string]string{"DeathBenefits": "death_benefits", "AccountValueBOM": "account_value_bom", "NAR": "nar",
		"QxAnnual": "qx_annual", "COICharges": "coi_charges", "PVHedgeCost": "pv_hedge_cost", "InForce": "in_force"} {
		if got := snakeCase(in); got != want {
			t.Errorf("snakeCase(%s) = %s, want %s", in, got, want)
		}
	}
}

// The batch's check allocates nothing on a batch whose results are all
// finite: BenchmarkPreneedBlock's allocations per policy stay as they were.
func TestBatchCheckAllocs(t *testing.T) {
	e, mps := reuseEngine(t, reuseLine{ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", "reinsurance_fda.yaml"})
	cf := e.NewCashFlows()
	agg := NewAggregate(e.Months())
	for _, mp := range mps {
		s, err := e.ProjectInto(mp, cf)
		if err != nil {
			t.Fatal(err)
		}
		agg.AddPolicy(cf, s)
	}
	bt := &batch{mps: mps, groups: map[string]*Aggregate{"A": agg, "B": agg}}
	if err := e.checkBatchFinite(bt, cf, RunOptions{}); err != nil { // warm-up: the types' fields, cached
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(10, func() { e.checkBatchFinite(bt, cf, RunOptions{}) }); n > 1 {
		t.Errorf("%v allocations a batch, want at most 1 (the sorted group keys)", n)
	}
}
