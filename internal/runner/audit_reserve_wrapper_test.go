package runner

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
)

// Exercise the same load/prepare/Run path used by the CLI and GUI, then
// compare its numbers with the unwrapped product-bound statutory basis.
func TestAuditReserveWrapperIssueCashValues(t *testing.T) {
	for _, tc := range []struct{ name, product, opts string }{
		{"Model830Section6D", "term", "model_830: true"},
		{"EndowmentTest1985", "whole_life", "endowment_test_1985: {cap_then_reduce: true}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string) string {
				t.Helper()
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte(body), 0644); err != nil {
					t.Fatal(err)
				}
				return p
			}
			table, err := filepath.Abs("../../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
			if err != nil {
				t.Fatal(err)
			}
			// A large year-10 cash value makes ignoring values from issue material.
			write("assumptions.yaml", "format_version: 2\nmortality:\n  table: "+table+"\n  scalar: 1\ncash_values:\n  pct_of_face: {by_policy_year: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0.9]}\n")
			write("basis.yaml", fmt.Sprintf("label: {valuation_basis: audit, regulatory_regime: unvetted}\nproducts:\n  %s:\n    bands:\n      - {name: A, issued_from: 1900-01-01, issued_to: 2099-12-31, mortality: %s, valuation_rate: {fixed: 0.08}, nonforfeiture_rate: {fixed: 0.045}, options: {method: crvm, table_age_basis: alb, policy_age_basis: alb, %s}}\n", tc.product, table, tc.opts))
			write("reserves.yaml", "method: us_stat\nvaluation_basis: basis.yaml\n")
			cover := 20
			if tc.product == "whole_life" {
				cover = 0
			}
			write("inforce.csv", fmt.Sprintf("id,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,coverage_years,modal_premium_by_policy_year\np,M,45,2022-01-01,1000,1,annual,20,30,%d,30|10\n", cover))
			layout := "name: audit\nfile: {type: delimited, delimiter: ',', header: true}\nfields:\n"
			for _, f := range []string{"id", "sex", "issue_age", "issue_date", "face", "policy_count", "premium_mode", "pay_years", "modal_premium", "coverage_years", "modal_premium_by_policy_year"} {
				layout += "  " + f + ": {column: " + f + "}\n"
			}
			write("layout.yaml", layout)
			proj := write("projection.yaml", fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n  - {name: audit, product: %s, assumptions: assumptions.yaml, inforce: inforce.csv, inforce_layout: layout.yaml, reserves: reserves.yaml}\n", tc.product))
			o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out"), PolicySummary: true}
			sh, lines, err := load(o, newRunInputs())
			if err != nil {
				t.Fatal(err)
			}
			p, err := prepareLine(lines[0], sh)
			if err != nil {
				t.Fatal(err)
			}
			mp := projection.ModelPoint{ID: "p", Sex: assumptions.Male, IssueAge: 45, IssueDate: time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC), Face: 1000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 30, PremiumByPolicyYear: []float64{30, 10}, Traditional: projection.TraditionalTerms{CoverageYears: cover}}
			wrapped, err := p.engine.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			rb := p.engine.ReserveBasis().(*reserves.Basis)
			p.engine.SetReserveBasis(rb.ReserveBasis)
			bare, err := p.engine.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			// A deliberately erased interface supplies the old, no-from-issue behavior.
			p.engine.SetReserveBasis(struct{ projection.ReserveBasis }{rb.ReserveBasis})
			omitted, err := p.engine.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			delta := math.Abs(bare.Summary.OpeningReserve - omitted.Summary.OpeningReserve)
			for m, want := range bare.Flows.Reserves {
				delta = math.Max(delta, math.Abs(want-omitted.Flows.Reserves[m]))
				if math.Abs(wrapped.Flows.Reserves[m]-want) > 1e-8 {
					t.Errorf("month %d wrapped reserve %.12f, bare %.12f", m, wrapped.Flows.Reserves[m], want)
					break
				}
			}
			if delta < 1 {
				t.Fatalf("case does not materially exercise from-issue cash values: max delta %g", delta)
			}
			if math.Abs(wrapped.Summary.OpeningReserve-bare.Summary.OpeningReserve) > 1e-8 {
				t.Errorf("wrapped opening %.12f, bare %.12f", wrapped.Summary.OpeningReserve, bare.Summary.OpeningReserve)
			}
			t.Logf("bare opening %.12f; no-from-issue opening %.12f; maximum reserve delta %.12f", bare.Summary.OpeningReserve, omitted.Summary.OpeningReserve, delta)
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			rows := readCSV(t, filepath.Join(o.Out, "audit", "policy_summary.csv"))
			col := slices.Index(rows[0], "opening_reserve")
			if col < 0 {
				t.Fatal("no opening_reserve column")
			}
			got, err := strconv.ParseFloat(rows[1][col], 64)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got-bare.Summary.OpeningReserve) > 1e-6 {
				t.Errorf("Run opening %.12f, bare %.12f", got, bare.Summary.OpeningReserve)
			}
			p.engine.SetReserveBasis(&reserves.Basis{ReserveBasis: auditPanicReserve{}})
			_, err = p.engine.Run(context.Background(), projection.NewSliceSource([]projection.ModelPoint{mp}), projection.RunOptions{Workers: 1, BatchSize: 1})
			if err == nil || !strings.Contains(err.Error(), "audit issue-value panic") {
				t.Fatalf("optional reserve panic not contained by worker: %v", err)
			}
		})
	}
}

// Ordinary reserve methods have no issue-value extension. Forwarding must
// retain their numerical result and the existing loan/credit capabilities.
func TestAuditReserveWrapperFallback(t *testing.T) {
	for _, method := range []string{"account_value", "cash_value", "pv_cash_flows"} {
		t.Run(method, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "reserves.yaml")
			if err := os.WriteFile(path, []byte("method: "+method+"\n"), 0644); err != nil {
				t.Fatal(err)
			}
			rb, err := reserves.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			rb = rb.ForLine(0.04)
			cf := &projection.CashFlows{}
			if method != "pv_cash_flows" {
				cf.Reserves = make([]float64, 2)
				cf.AccountValue = []float64{100, 90}
				cf.CashValueInForce = []float64{80, 70}
			}
			s := &projection.Summary{OpeningCashValue: 123}
			want, err := rb.ReserveBasis.PolicyReserves(s, cf)
			if err != nil {
				t.Fatal(err)
			}
			wantMonthly := slices.Clone(cf.Reserves)
			clear(cf.Reserves)
			r, ok := any(rb).(projection.IssueCashValueReserve)
			if !ok {
				t.Fatal("wrapper lacks issue-value forwarding")
			}
			got, err := r.PolicyReservesWith(s, cf, projection.IssueCashValues{})
			if err != nil || got != want {
				t.Fatalf("fallback %g, %v; want %g", got, err, want)
			}
			if !slices.Equal(cf.Reserves, wantMonthly) {
				t.Fatalf("fallback monthly %v, want %v", cf.Reserves, wantMonthly)
			}
			if err := rb.ReserveCredit(s, cf); err != nil {
				t.Fatal(err)
			}
			if rb.ValuesLoans() != (method == "pv_cash_flows") {
				t.Errorf("ValuesLoans changed for %s", method)
			}
		})
	}
}

// The panic belongs to the engine worker's existing recovery boundary.
type auditPanicReserve struct{}

func (auditPanicReserve) Name() string { return "audit panic" }
func (auditPanicReserve) PolicyReserves(*projection.Summary, *projection.CashFlows) (float64, error) {
	return 0, nil
}
func (auditPanicReserve) PolicyReservesWith(*projection.Summary, *projection.CashFlows, projection.IssueCashValues) (float64, error) {
	panic("audit issue-value panic")
}
