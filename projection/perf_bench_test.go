package projection

// The performance benchmarks and the allocation guard of SPEC_7: a preneed
// block generated in the test with the distributions of tools/gen_block.py
// (seed 42; no CSV is checked in), projected on the two bases in
// testdata/perf/: the comparison basis (what the initial commit can also
// express) and the profile basis (the testdata basis plus lapses, expenses,
// commissions and improvement). 600 months, τ = 0.5, no reserves.

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// genPreneedBlock is n preneed records as tools/gen_block.py writes them:
// the same columns and distributions, from a PCG source seeded 42.
func genPreneedBlock(n int) []byte {
	r := rand.New(rand.NewPCG(42, 0))
	pick := func(xs ...string) string { return xs[r.IntN(len(xs))] }
	type mode struct {
		name string
		k    int
	}
	modes := []mode{{"monthly", 12}, {"quarterly", 4}, {"annual", 1}, {"semiannual", 2}}
	var b bytes.Buffer
	b.WriteString("id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,plt_to_age\n")
	for i := 0; i < n; i++ {
		age := 45 + r.IntN(41)
		issue := time.Date(2006+r.IntN(20), time.Month(1+r.IntN(12)), 1, 0, 0, 0, 0, time.UTC)
		face := []int{3000, 5000, 7500, 10000, 12000, 15000}[r.IntN(6)]
		growth := pick("0.0", "0.0", "0.02", "0.03")
		plan, md, pay, nPay := "SP", "single", 1, 1
		if r.Float64() >= 0.35 {
			pay = []int{3, 5, 10}[r.IntN(3)]
			m := modes[r.IntN(len(modes))]
			md, plan, nPay = m.name, fmt.Sprintf("MP%d", pay), pay*m.k
		}
		load := 1.0
		if nPay > 1 {
			load = 1.15
		}
		prem := math.Round(float64(face)*(0.55+float64(age-45)*0.012)/float64(nPay)*load*100) / 100
		rop := r.Float64() < 0.3
		graded := age >= 70 && r.Float64() < 0.6
		yn := func(v bool) string {
			if v {
				return "Y"
			}
			return "N"
		}
		ropYears, ropInt, pcts := "", "", ""
		if rop {
			ropYears, ropInt = "2", pick("0.00", "0.03")
		}
		if graded {
			pcts = "0.30|0.70"
		}
		fmt.Fprintf(&b, "P%07d,%s,%s,%d,%s,%d,%s,1,%s,%d,%.2f,%s,%s,%s,%s,%s,,,standard,nonsmoker,test,\n",
			i, plan, pick("M", "F"), age, issue.Format(yamlx.DateLayout), face, growth, md, pay, prem, yn(rop), ropYears, ropInt, yn(graded), pcts)
	}
	return b.Bytes()
}

// perfBlock reads a generated block of n records through the standard
// layout, and builds the preneed engine on testdata/perf/<basis>.yaml.
func perfBlock(tb testing.TB, basis string, n int) ([]ModelPoint, *Engine) {
	tb.Helper()
	path := "../testdata/perf/" + basis + ".yaml"
	if basis == "read_basis" {
		path = readBasis(tb)
	}
	b, err := loadFixture(tb, path)
	if err != nil {
		tb.Fatal(err)
	}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		tb.Fatal(err)
	}
	mps, err := ReadInforce(bytes.NewReader(genPreneedBlock(n)), standardLayout(tb), ProductPreneed)
	if err != nil {
		tb.Fatal(err)
	}
	e, err := NewEngine(b, s.Config(&Line{Product: ProductPreneed}))
	if err != nil {
		tb.Fatal(err)
	}
	return mps, e
}

// readBasis writes testdata/perf/typed_basis.yaml with a number of each
// block read per policy, at the same values: the last growth year by a rule
// list, the percent of face from a table. It is no file of testdata/, whose
// every basis the assumptions page opens and saves
// (TestTB4EveryFileUntouchedSave): the page doesn't save these two forms.
func readBasis(tb testing.TB) string {
	tb.Helper()
	dir, err := filepath.Abs("../testdata/perf")
	if err != nil {
		tb.Fatal(err)
	}
	path := filepath.Join(tb.TempDir(), "read_basis.yaml")
	text := fmt.Sprintf(`extends: %q
basis_name: perf_read
death_benefit:
  face_growth: {to_policy_year: [{sex: female, value: 10}, {value: 10}]}
cash_values:
  pct_of_face: {by_policy_year: {from_table: %q}}
`, filepath.Join(dir, "typed_basis.yaml"), filepath.Join(dir, "pct_of_face.csv"))
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		tb.Fatal(err)
	}
	return path
}

// BenchmarkPreneedBlock projects 20,000 generated preneed records on each
// basis with 1 and 2 workers, and reports ns per policy-month and
// allocations per policy. tools/perf_check.sh reads its ns/policy-month.
func BenchmarkPreneedBlock(b *testing.B) {
	const n = 20000
	defer SetVerifyWrittenSets(verifyWritten.Load())
	SetVerifyWrittenSets(false) // the run as the CLI runs it
	for _, basis := range []string{"compare_basis", "profile_basis"} {
		mps, e := perfBlock(b, basis, n)
		for _, workers := range []int{1, 2} {
			b.Run(fmt.Sprintf("%s/workers=%d", strings.TrimSuffix(basis, "_basis"), workers), func(b *testing.B) {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{Workers: workers}); err != nil {
						b.Fatal(err)
					}
				}
				b.StopTimer()
				runtime.ReadMemStats(&after)
				policies := float64(b.N) * n
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/(policies*float64(e.Months())), "ns/policy-month")
				b.ReportMetric(float64(after.Mallocs-before.Mallocs)/policies, "allocs/policy")
			})
		}
	}
}

// BenchmarkPreneedReads is BenchmarkPreneedBlock's block with a death
// benefit and a cash value block, their numbers typed and then read per
// policy at the same values: what a read costs a policy.
func BenchmarkPreneedReads(b *testing.B) {
	const n = 5000
	defer SetVerifyWrittenSets(verifyWritten.Load())
	SetVerifyWrittenSets(false)
	for _, basis := range []string{"typed", "read"} {
		b.Run(basis, func(b *testing.B) {
			mps, e := perfBlock(b, basis+"_basis", n)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{Workers: 1}); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/(float64(b.N)*n*float64(e.Months())), "ns/policy-month")
		})
	}
}

// allocsCeilings are the most allocations per policy TestAllocsPerPolicy
// allows on each line: the measured counts, averaged over 10 runs (stable
// to 0.01 from run to run), so one more allocation on more than 2% of a
// line's policies fails. A change that lowers a count lowers its ceiling;
// one that raises it fails. A line may read one allocation per run below
// its ceiling (the runtime now and then skips one) without failing. At 9739325: preneed 29.18, UL 249.8, IUL 830.9;
// SPEC_L2 builds the rop_years check only with rop on: preneed 28.17 to 23.16, UL 241.75 to 234.75, IUL 730.75 to 723.75;
// and, with the fixtures' rop and grading moved to limited_death_benefit, preneed 23.00
// (the last two from the PR review's runs);
// fix/pr229-T1 resolves rate tenors through the rates' lookup and builds the FIA strategy
// check messages only on failure: UL 234.75 to 232.75, IUL 723.75 to 711.50.
// SPEC_G1 recorded them on go1.27.2 (go.mod's toolchain), where the counts had
// fallen since: preneed 23.00 to 22.00, UL 232.75 to 228.58, IUL 711.50 to 558.33
// (the same on amd64 and arm64). The UI02_2a follow-up resolves each FIA strategy
// in place in the policy's list (FIAStrategy.forPolicy): IUL 558.33 to 550.33.
// UI03 items (a policy's default allocation in PolicyIUL, read once): IUL
// 549.33 to 548.33 or 548.42 (one allocation the runtime skips, run to run).
// The in-force first read's change builds Validate's check keys only on
// failure (keyed): preneed 22.00 to 3.00, UL 228.58 to 209.50, IUL 548.17 to
// 529.17.
// Counted with the collector paused (allocsGCOff), the count no longer moves
// from run to run: IUL 529.17 (529.08 to 529.25 under load) to 529.00; UL and
// preneed unchanged. The expense and commission items, resolved once per basis
// when flat (the target commissions no longer resolved per policy): UL 209.50
// to 191.50, IUL 529.00 to 512.00. Lazy validation labels, value-based
// term overrides and reserved guarantee history bring UL to 40.00 and
// IUL to 148.17.
// preneed_reads (ACT-420) is the preneed line with a death benefit and a cash
// value number read per policy: 18.00 with both typed; the basis lookup makes
// the two blocks anew (12 more) and the engine the pattern and the cash value
// basis from them (12 more).
var allocsCeilings = []struct {
	line    string
	ceiling float64
}{
	{"preneed", 3.00},
	{"preneed_reads", 42.00},
	{"ul", 40.00},
	{"iul", 148.17},
	{"ul, items by rules", 65.00},
	{"iul, items by rules", 257.17},
}

// allocsItemRules are the lines whose list items give a number by rules, so
// that each policy builds its own item (assumptions.ItemPolicy.For): the
// testdata line's text with each first string replaced by the second. The
// other lines' items are flat, resolved once per basis. Riders, treaties,
// secondary guarantees and the GLWB build theirs the same way, not
// measured here.
var allocsItemRules = map[string]struct {
	line  reuseLine
	edits [][2]string
}{
	"ul, items by rules": {reuseLine{ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""}, [][2]string{
		{"from_policy_year: 2\n", "from_policy_year: [{sex: F, value: 3}, {value: 2}]\n"},
		{"rate: 60.00\n", "rate: [{sex: F, value: 55.00}, {value: 60.00}]\n"},
	}},
	"iul, items by rules": {reuseLine{ProductIUL, "liability_assumptions_iul.yaml", "actuarigo_iul.yaml", "modelpoints_iul.csv", ""}, [][2]string{
		{"floor: 0.0025\n", "floor: [{sex: F, value: 0.005}, {value: 0.0025}]\n"},
	}},
}

// tableFile is a fixture's table, named from its folder.
var tableFile = regexp.MustCompile(`table: ([^\s}]+\.csv)`)

// itemRulesEngine is reuseEngine on an edited copy of the line's basis.
func itemRulesEngine(t testing.TB, name string) (*Engine, []ModelPoint) {
	t.Helper()
	c := allocsItemRules[name]
	raw, err := os.ReadFile("../testdata/" + c.line.basis)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	text := tableFile.ReplaceAllString(string(raw), "table: "+filepath.ToSlash(dir)+"/$1")
	for _, e := range c.edits {
		if n := strings.Count(text, e[0]); n != 1 {
			t.Fatalf("%s: %q is in the fixture %d times, want once", name, e[0], n)
		}
		text = strings.Replace(text, e[0], e[1], 1)
	}
	path := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return reuseEngineOn(t, c.line, path)
}

// TestAllocsPerPolicy counts the allocations of projecting and adding up
// one policy, on one reused buffer, and fails above its line's ceiling
// (allocsCeilings): 200 generated preneed policies on the profile basis,
// and the testdata UL and IUL lines, where most of the account value steps
// run, as they are and with list items' numbers by rules
// (allocsItemRules). Allocation counts are the same on every machine, but not under the
// race detector or with optimizations off.
func TestAllocsPerPolicy(t *testing.T) {
	if raceEnabled || optimizationsOff() {
		t.Skip("allocation counts differ under -race and -gcflags=-N -l")
	}
	defer SetVerifyWrittenSets(verifyWritten.Load())
	SetVerifyWrittenSets(false) // the run as the CLI runs it
	for _, c := range allocsCeilings {
		var mps []ModelPoint
		var e *Engine
		switch c.line {
		case "preneed":
			mps, e = perfBlock(t, "profile_basis", 200)
		case "preneed_reads":
			mps, e = perfBlock(t, "read_basis", 200)
		case "ul":
			e, mps = reuseEngine(t, reuseLine{ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""})
		case "iul":
			e, mps = reuseEngine(t, reuseLine{ProductIUL, "liability_assumptions_iul.yaml", "actuarigo_iul.yaml", "modelpoints_iul.csv", ""})
		default:
			e, mps = itemRulesEngine(t, c.line)
		}
		cf := e.NewCashFlows()
		agg := NewAggregate(e.Months())
		project := func() {
			for _, mp := range mps {
				s, err := e.ProjectInto(mp, cf)
				if err != nil {
					t.Fatal(err)
				}
				agg.AddPolicy(cf, s)
			}
		}
		project() // warm-up: the buffer's sub-structs, the aggregate's
		per := allocsGCOff(project) / float64(len(mps))
		t.Logf("%s: %.2f allocations per policy (ceiling %.2f)", c.line, per, c.ceiling)
		// AllocsPerRun rounds the run's count down, so one allocation the
		// runtime skips in any of the 10 runs reads as one fewer per run:
		// 1/len(mps) per policy, 0.08 on the 12-policy UL and IUL lines.
		// Below the ceiling, that one is allowed.
		below := max(0.02, 1/float64(len(mps)))
		switch {
		case per > c.ceiling+0.02:
			t.Errorf("%s: %.2f allocations per policy, above the ceiling of %.2f: find the new allocation in the per-policy path", c.line, per, c.ceiling)
		case per < c.ceiling-below-1e-9:
			t.Errorf("%s: %.2f allocations per policy, below the ceiling of %.2f: lower its ceiling in allocsCeilings", c.line, per, c.ceiling)
		}
	}
}

// allocsGCOff is testing.AllocsPerRun(10, f) with the garbage collector
// paused: a collection during the runs adds runtime allocations of its own
// (on the IUL line two a run), and how many collections fall in the 10 runs
// depends on the heap and the machine's load, so the count moved by one
// allocation a run from one run of the test to the next.
func allocsGCOff(f func()) float64 {
	runtime.GC()
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	return testing.AllocsPerRun(10, f)
}

// optimizationsOff reports whether the test binary was built with
// -gcflags containing -N or -l.
func optimizationsOff() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-gcflags" && (strings.Contains(s.Value, "-N") || strings.Contains(s.Value, "-l")) {
			return true
		}
	}
	return false
}

// BenchmarkULBlock follows TestAllocsPerPolicy, including aggregation on
// reused buffers. One iteration projects the full fixture line.
func BenchmarkULBlock(b *testing.B) {
	defer SetVerifyWrittenSets(verifyWritten.Load())
	SetVerifyWrittenSets(false)
	for _, l := range []reuseLine{
		{ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""},
		{ProductIUL, "liability_assumptions_iul.yaml", "actuarigo_iul.yaml", "modelpoints_iul.csv", ""},
	} {
		b.Run(l.product, func(b *testing.B) {
			e, mps := reuseEngine(b, l)
			cf, agg := e.NewCashFlows(), NewAggregate(e.Months())
			project := func() {
				for _, mp := range mps {
					s, err := e.ProjectInto(mp, cf)
					if err != nil {
						b.Fatal(err)
					}
					agg.AddPolicy(cf, s)
				}
			}
			project()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				project()
			}
		})
	}
}
