package period

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The payout case's cohort recognized at the first close, and its label in
// words (IP1 §4.8, the Terms): the product page's name, the issue year and
// the profitability; its block (payout) and entity settle whose it is.
const (
	payoutCohort      = "payout/spia/2026/other/payout_co"
	payoutCohortWords = "Payout annuity (SPIA / DIA) 2026 · Other"
)

// An actuals row names a cohort by its label in words, within its line's
// block: at the second close, the amount is the carried cohort's (the CSM
// step's outstanding claims). A label the line's block has no cohort of is
// kept against the line, said once (IP1 §4.8).
func TestIFRS17ActualsCohortWords(t *testing.T) {
	if got := compile.IFRS17CohortWords(payoutCohort); got != payoutCohortWords {
		t.Fatalf("the cohort's label %q, want %q", got, payoutCohortWords)
	}
	for _, tc := range []struct {
		name, label string
		mine        bool
	}{{"its label", payoutCohortWords, true}, {"no cohort of the block", "Whole life 2026 · Other", false}} {
		t.Run(tc.name, func(t *testing.T) {
			model, _, dir := ifrs17Fixture(t, "payout")
			f, _, _ := ifrs17Close(t, model)
			sign(t, f, "2026-01-31")
			path := filepath.Join(dir, "actuals", "2026-04-30.csv")
			write(t, path, readText(t, path)+"spia,"+tc.label+",outstanding_claims,123\n")
			p := newPeriod(t, f, model, "2026-04-30", "2026-01-31")
			if res := run(t, p); len(res.Failed) > 0 {
				t.Fatalf("failed %v", res.Failed)
			}
			got := scalar(t, p.Dir, "ifrs17/csm/unit="+payoutCohort+"/outstanding_claims")
			said := slices.ContainsFunc(ifrs17Requirements(t, p).Information, func(s string) bool {
				return strings.HasPrefix(s, "Actuals: cohort "+tc.label+" of product spia")
			})
			if tc.mine && (got != 123 || said) {
				t.Errorf("%s: the cohort's outstanding claims %v, want 123; said not a cohort %v", tc.label, got, said)
			}
			if !tc.mine && !said {
				t.Errorf("%s: not said to be no cohort of the close", tc.label)
			}
		})
	}
}

// An opening balances file names a cohort by its label in words on a row
// of its block and entity: the cohort opens with the row's locked-in curve
// (IP1 §4.8).
func TestIFRS17OpeningCohortWords(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "payout")
	path := filepath.Join(dir, "valuations", "ifrs17.yaml")
	write(t, path, readText(t, path)+"ifrs17:\n  opening: given\n")
	var groups strings.Builder
	groups.WriteString("rules,line,id,unit,formed,basis\n")
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&groups, "ifrs17_groups,spia,P%02d,%s,initial,result:recognition\n", i, payoutCohort)
	}
	model.Files = map[string][]string{"groups": {write(t, filepath.Join(dir, "opening_groups.csv"), groups.String())}}
	flat := make([]float64, 45*12+1)
	for m := range flat {
		flat[m] = 0.02
	}
	text, err := scenarios.SpotCurveFile("imported", "", time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), flat)
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, ifrs17Setup(t, model), model)
	h, _, err := f.st.Put(strings.NewReader(string(text)))
	if err != nil {
		t.Fatal(err)
	}
	model.Opening = write(t, filepath.Join(dir, "opening_balances.csv"), "basis,entity,block,unit,name,kind,value,ref,node\n"+
		"ifrs17,payout_co,payout,"+payoutCohortWords+",locked_in_curve,curve,0,"+string(h)+",\n")
	p := newPeriod(t, f, model, "2026-01-31", "")
	res := run(t, p)
	if from := reportResult(t, res.Report, "ifrs17/locked/unit="+payoutCohort).Refs["locked_in_curve@opening"]; from != string(h) {
		t.Errorf("%s: curve rolled from %q, the opening balances file's %s", payoutCohort, from, h)
	}
}
