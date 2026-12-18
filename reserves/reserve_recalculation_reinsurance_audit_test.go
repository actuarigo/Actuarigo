package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditReserveRecalculationLegacyTermYRTMean(t *testing.T) {
	// NAIC SSAP No. 61 paragraph 37: use the one-year term mean reserve,
	// unless a pro rata alternative is not materially different. On the
	// 2017 CSO female nonsmoker table, issue age 56, policy year 7, q = .00301.
	// $208,000 face less $25,000 retained cedes $183,000. The opening
	// post-premium reserve is $183,000 × .00301 / 1.0375 = $530.9204819,
	// and the terminal reserve is zero, so their mean is $265.4602410.
	// The 11-month elapsed-duration pro rata credit is only $44.2433735,
	// a difference of 83.33% of the mean credit.
	point := projection.ModelPoint{ID: "legacy-yrt-term", Sex: assumptions.Female, Smoker: assumptions.Nonsmoker,
		IssueAge: 56, IssueDate: date(t, "2014-03-01"), Face: 208_000, PolicyCount: 1,
		PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 1057.78}
	point.Traditional.CoverageYears = 20
	treaty := "format_version: 2\ntreaties:\n  - name: yrt\n    form: yrt\n    excess_of_retention: 25000\n    nar_basis: death_benefit\n    rates: {table: " + mustAbs(t, "../testdata/yrt_rates_made_up.csv") + ", scalar: 1.0}\n"
	result := statEngine(t, projection.ProductTerm, "0.0375", methodCRVM, "", treaty, point)
	got := result.Flows.Ceded[0].OpeningYRTCredit
	const want = 183_000 * .00301 / 1.0375 / 2
	if math.Abs(got-want) > .01 {
		t.Fatalf("legacy Model 830 opening YRT credit %.8f, one-year-term mean %.8f", got, want)
	}
	// The first projected month ends at the policy anniversary. The
	// ensuing policy year (8) has q=.00338. Use that year's independent
	// one-year mean against each surviving policy's $183,000 ceded amount.
	const monthEndMean = 183_000 * .00338 / 1.0375 / 2
	cf := &result.Flows
	for m := 0; m < 2; m++ {
		alive := cf.InForce[m+1]
		check(t, "monthly credit per survivor", cf.Ceded[0].YRTReserveCreditEOM[m]/alive, monthEndMean, 1e-9)
	}
	a := projection.NewAggregate(len(cf.InForce))
	a.AddPolicy(cf, result.Summary)
	check(t, "treaty aggregate credit", a.ByTreaty[0].YRTReserveCreditEOM[0], cf.Ceded[0].YRTReserveCreditEOM[0], 1e-12)

}
