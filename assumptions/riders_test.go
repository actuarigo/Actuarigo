package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeRiderBasis writes validYAML plus a riders block, with RIDERS in it
// replaced by the absolute path of testdata/riders.
func writeRiderBasis(t *testing.T, block string) string {
	t.Helper()
	dir, err := filepath.Abs("../testdata/riders")
	if err != nil {
		t.Fatal(err)
	}
	return writeEndowmentBasis(t, strings.ReplaceAll(block, "RIDERS", dir))
}

func TestLoadRiders(t *testing.T) {
	b, err := LoadBasis(writeRiderBasis(t, `riders:
  - name: ADB
    kind: accidental_death
    claim_rate: {table: RIDERS/adb_q.csv}
    premium_per_1000: {table: RIDERS/adb_prem_per_1000.csv, scalar: 1.1}
    to_age: 70
  - name: WP
    kind: claim_cost
    claim_cost_per_1000: {table: RIDERS/wp_cost_per_1000.csv}
    benefit_basis: annual_premium
    premium_pct_of_base_premium:
      - {sex: female, value: 0.05}
      - {value: 0.06}
    commission_pct_of_premium: 0.1
    to_age: 60
  - name: TERM_SPOUSE
    kind: term
    life: secondary
    premium_per_1000: {table: RIDERS/term_prem_per_1000.csv, by_issue_age: level}
    term_years: 20
  - name: CI
    kind: accelerated_ci
    incidence: {table: RIDERS/ci_incidence.csv, scalar: 0.8}
    premiums_after_claim: continue
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Riders) != 4 || b.Rider("WP") == nil || b.Rider("NONE") != nil {
		t.Fatalf("riders %+v", b.Riders)
	}
	adb, err := b.Rider("ADB").For(Policy{IssueAge: 40})
	if err != nil {
		t.Fatal(err)
	}
	if adb.Kind != RiderAccidentalDeath || adb.ToAge != 70 || adb.Commission != nil || adb.Premium == nil || adb.Premium.Level {
		t.Errorf("ADB %+v", adb)
	}
	// Attained age 45 (issue 40, policy year 6), by attained age.
	if got, want := adb.ClaimRate.Rate(40, 6), 0.0003+0.000005*45; abs(got-want) > 1e-12 {
		t.Errorf("ADB claim rate %v, want %v", got, want)
	}
	if got, want := adb.Premium.Rate(40, 6), 1.1*(0.5+0.005*45); abs(got-want) > 1e-12 {
		t.Errorf("ADB premium %v, want %v", got, want)
	}
	wp, err := b.Rider("WP").For(Policy{Sex: Female, IssueAge: 40})
	if err != nil {
		t.Fatal(err)
	}
	if wp.BenefitBasis != BenefitAnnualPremium || wp.PremiumPctOfBase != 0.05 || wp.Commission == nil || *wp.Commission != 0.1 {
		t.Errorf("WP %+v", wp)
	}
	term := b.Rider("TERM_SPOUSE")
	if term.Life != LifeSecondary || term.TermYears != 20 {
		t.Errorf("term %+v", term)
	}
	tp, _ := term.For(Policy{IssueAge: 40})
	if tp.Premium.Rate(40, 1) != tp.Premium.Rate(40, 15) {
		t.Errorf("a level premium rate moves: %v, %v", tp.Premium.Rate(40, 1), tp.Premium.Rate(40, 15))
	}
	ci := b.Rider("CI")
	if !ci.Kind.Decrement() || !ci.ResidualDeathBenefit || !ci.PremiumsContinue {
		t.Errorf("CI %+v", ci)
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func TestLoadRidersRejected(t *testing.T) {
	for _, c := range []struct{ block, want string }{
		{"riders:\n  - {name: A B, kind: term}\n", `riders[0]: name "A B" must not contain`},
		{"riders:\n  - {name: A=B, kind: term}\n", `riders[0]: name "A=B" must not contain`},
		{"riders:\n  - {name: X, kind: waiver}\n", `kind "waiver" must be accidental_death, term, claim_cost or accelerated_ci`},
		{"riders:\n  - {name: X, kind: term, claim_rate: {table: RIDERS/adb_q.csv}}\n", "riders X.claim_rate applies to kind: accidental_death only; this one is kind: term"},
		{"riders:\n  - {name: X, kind: term, mortality: {table: RIDERS/adb_q.csv}}\n", "needs life: secondary"},
		{"riders:\n  - {name: X, kind: claim_cost, claim_cost_per_1000: {table: RIDERS/wp_cost_per_1000.csv}, benefit_basis: salary}\n", `benefit_basis "salary" must be`},
		{"riders:\n  - {name: X, kind: accelerated_ci, incidence: {table: RIDERS/ci_incidence.csv}, residual_death_benefit: false, premiums_after_claim: continue}\n", "continue needs residual_death_benefit"},
		{"riders:\n  - {name: X, kind: accidental_death, claim_rate: {table: RIDERS/adb_q.csv, by_issue_age: level}}\n", "by_issue_age is for a premium rate only"},
		{"riders:\n  - {name: X, kind: accidental_death, claim_rate: {table: RIDERS/wp_cost_per_1000.csv}}\n", `the table declares units "per 1,000", but this input expects "rate"`},
		{"riders:\n  - {name: X, kind: accidental_death, claim_rate: {table: '1.25'}}\n", "bad rate"},
		{"riders:\n  - {name: X, kind: accidental_death, claim_rate: {table: RIDERS/adb_q.csv}, premium_per_1000: {table: RIDERS/adb_prem_per_1000.csv}, premium_pct_of_base_premium: 0.05}\n", "not both"},
		{"riders:\n  - {name: X, kind: accidental_death, claim_rate: {table: RIDERS/adb_q.csv}, to_age: 0}\n", "to_age = 0"},
		{"riders:\n  - {name: X, kind: accidental_death, claim_rate: {table: RIDERS/adb_q.csv}, color: red}\n", "color"},
		{"riders:\n  - {name: X, kind: accidental_death, claim_rate: {table: RIDERS/adb_q.csv}}\n  - {name: X, kind: accidental_death, claim_rate: {table: RIDERS/adb_q.csv}}\n", "riders[1]: name X is used twice"},
	} {
		_, err := LoadBasis(writeRiderBasis(t, c.block))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.block, err, c.want)
		}
	}
}

// The riders' fixture files load, and extends rewrites their table paths.
func TestLoadRiderFixtures(t *testing.T) {
	files, _ := filepath.Glob("../testdata/riders_*.yaml")
	if len(files) == 0 {
		t.Skip("no rider fixtures")
	}
	for _, f := range files {
		b, err := loadFixture(t, f)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if len(b.Riders) == 0 {
			t.Errorf("%s: no riders", f)
		}
	}
	if _, err := os.Stat("../testdata/riders/adb_q.csv"); err != nil {
		t.Fatal(err)
	}
}

// A rider's name keeps its own rule (it lands in the in-force riders
// field): a hyphen, which a strategy or guarantee name refuses, is allowed.
func TestRiderNameRule(t *testing.T) {
	b, err := LoadBasis(writeRiderBasis(t, "riders:\n  - {name: ADB-1, kind: accidental_death, claim_rate: {table: RIDERS/adb_q.csv}}\n"))
	if err != nil || len(b.Riders) != 1 || b.Riders[0].Name != "ADB-1" {
		t.Fatalf("rider ADB-1: %v", err)
	}
}
