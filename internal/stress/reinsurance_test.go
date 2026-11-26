package stress

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// R44: a policy with 20 treaties (ten YRT excess of retention treaties held
// constant and recaptured in turn, and ten YRT quota shares) projects 50
// years, overlay and layer check included, in a few milliseconds. Taking
// all of the band above their retention, the excess treaties over-cede it:
// that set is refused when it loads, before any policy, whether or not a
// policy reaches the band (it used to be refused only on a policy that
// did); each taking 5% of it, the set loads and is timed. The layer check
// alone is timed in projection (TestLayersCheckTime).
func TestR44TwentyTreaties(t *testing.T) {
	td := testdata(t)
	var b strings.Builder
	b.WriteString("treaties:\n")
	for i := range 10 {
		fmt.Fprintf(&b, "  - {name: x%d, form: yrt, excess_of_retention: 5000000, quota_share: SHARE, retention_basis: constant, recapture_after_policy_year: %d, rates: {table: %s, scalar: 1.0}}\n",
			i, i+1, filepath.Join(td, "yrt_rates_made_up.csv"))
		fmt.Fprintf(&b, "  - {name: q%d, form: yrt, quota_share: 0.05, rates: {table: %s, scalar: 1.0}}\n", i, filepath.Join(td, "yrt_rates_made_up.csv"))
	}
	load := func(share string) (*reinsurance.Treaties, error) {
		path := filepath.Join(t.TempDir(), "reinsurance.yaml")
		write(t, path, strings.ReplaceAll(b.String(), "SHARE", share))
		return reinsurance.Load(path)
	}
	basis, err := assumptions.LoadBasis(filepath.Join(td, "liability_assumptions_wl.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(basis, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 600,
		ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	over, err := load("1")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetTreaties(over); err == nil || !strings.Contains(err.Error(), "more than all of the net amount at risk from 5,000,000 up — 1050% in total") {
		t.Errorf("over-ceded band at load: %v", err)
	}
	ts, err := load("0.05")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetTreaties(ts); err != nil {
		t.Fatal(err)
	}
	mp := projection.ModelPoint{ID: "p", PlanCode: "WL", Sex: assumptions.Male, IssueAge: 50, Face: 1.5e6, PolicyCount: 1,
		PremiumMode: projection.Monthly, PayYears: 20, ModalPremium: 1500}
	within(t, 5*time.Second, func() {
		const runs = 20
		start := time.Now()
		for range runs {
			if _, err := e.Project(mp); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("20 treaties, 600 months: %v a policy, projection and overlay included", time.Since(start)/runs)
	})
	mp.Face = 6e6 // above the retentions: the excess treaties cede, 100% in all
	if _, err := e.Project(mp); err != nil {
		t.Errorf("NAR above the retentions: %v", err)
	}
}
