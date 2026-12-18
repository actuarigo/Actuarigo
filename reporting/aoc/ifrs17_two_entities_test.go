package aoc

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The IF5 §2 acceptance model (testdata/reporting/ifrs17_two_entities, laid
// over the IF fixture's assumptions, layouts and treaty): two entities, one
// with a December year end closing quarterly, one with a March year end
// closing at its half-years, each in its own IFRS 17 valuation. Term, whole
// life and payout annuity lines between them, a term block coinsured with
// an outside reinsurer (measured gross), a line under the OCI option and a
// line out of scope. The valuations give the current curve and the line
// choices that differ from their blanks; nothing the program supplies.
// Every chain runs on several workers, and a strict re-check holds.

// The closes: the December entity's quarters, the March entity's
// half-years.
var (
	ifrsTwoDec = []string{"2026-03-31", "2026-06-30", "2026-09-30", "2026-12-31"}
	ifrsTwoMar = []string{"2026-09-30", "2027-03-31"}
)

const (
	ifrsTwoFixture = "testdata/reporting/ifrs17_two_entities"
	ifrsTwoDecName = "dec_ifrs17"
	ifrsTwoMarName = "mar_ifrs17"
)

// ifrsTwoProjection is the model's file: the fixture holds none of its own
// (every projection under testdata/ is read by TestGroupingPairsUnchanged).
const ifrsTwoProjection = `# TEST FIXTURE (IF5): the two-entity IFRS 17 model, written by the test over
# a copy of testdata/reporting/ifrs17_two_entities. Made up.
valuation_date: 2026-03-31
horizon_years: 15
time_step: monthly
scenarios: {interest: ../../interest_scenarios.yaml, run: 1}
cash_flow_timing: 0.5
valuations:
  - {name: dec_ifrs17, file: valuations/dec.yaml}
  - {name: mar_ifrs17, file: valuations/mar.yaml}
structure: {entities: entities.yaml, blocks: blocks.yaml}
lines_of_business:
  - {name: term, product: term, inforce: inforce/term.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml}
  - {name: wl, product: whole_life, inforce: inforce/wl.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
  - {name: term_coins, product: term, inforce: inforce/term_coins.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml,
     reinsurance: reinsurance/coins_50.yaml, reserve_method: pv_cash_flows}
  - {name: term_m, product: term, inforce: inforce/term_m.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml}
  - {name: spia_m, product: spia, inforce: inforce/spia_m.csv, inforce_layout: inforce/spia_layout.yaml, assumptions: assumptions/spia.yaml}
  - {name: wl_out, product: whole_life, inforce: inforce/wl_out.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
`

// ifrsTwoModel lays the fixture over the IF fixture's assumptions, in-force
// layouts and treaty in root, writes the model's file, and returns the
// model folder and the model. withValuations false leaves the valuations
// key out (test 5).
func ifrsTwoModel(t *testing.T, root string, withValuations bool) (string, period.Model) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata", "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	dir := filepath.Join(root, ifrsTwoFixture)
	base := filepath.Join(repo, "testdata/reporting/ifrs17")
	for _, rel := range []string{"assumptions/term.yaml", "assumptions/wl.yaml", "assumptions/spia.yaml", "inforce/life_layout.yaml", "inforce/spia_layout.yaml",
		"reinsurance/coins_50.yaml"} {
		copyFile(t, filepath.Join(base, rel), filepath.Join(dir, rel))
	}
	own := filepath.Join(repo, ifrsTwoFixture)
	err = filepath.WalkDir(own, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(own, path)
		if rel != "README.md" && !strings.HasPrefix(filepath.ToSlash(rel), "expected/") {
			copyFile(t, path, filepath.Join(dir, rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	body := ifrsTwoProjection
	if !withValuations {
		i, j := strings.Index(body, "valuations:\n"), strings.Index(body, "structure:")
		body = body[:i] + body[j:]
	}
	write(t, filepath.Join(dir, "projection.yaml"), body)
	return dir, period.Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}
}

// ifrsTwoChain is one valuation's chain on the shared model folder: the
// csmChain's helpers read it.
func ifrsTwoChain(t *testing.T, dir string, model period.Model, name, fyStart string) *csmChain {
	t.Helper()
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	vs, err := period.LoadValuation(set, name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(vs, model.Projection, period.Options{Version: "test", Workers: 4, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(reporting.DefaultStore(model.Projection))
	if err != nil {
		t.Fatal(err)
	}
	return &csmChain{dir: dir, model: model, f: f, st: st, fyStart: fyStart}
}

// ifrsTwo is the acceptance run: both chains, and what test 1 checks of
// the re-opening, captured as it ran.
type ifrsTwo struct {
	dir      string
	dec, mar *csmChain
	// supplied are the files under the test's root before the first close
	// (the user's); written, those after the last close outside them.
	supplied, written map[string]bool
	// Before the December entity's second close is re-opened: the March
	// entity's signed hashes and its closes' files (by path, their bytes),
	// the December entity's third and fourth closes' CSM per group.
	marHashes        map[string]string
	marFiles         map[string]string
	decLaterCSM      map[string]float64
	decLaterCSMAfter map[string]float64
	// marKept are the entries the March entity's last close names,
	// marStored the run store's before the re-opening; unstored those of
	// both gone after the December entity re-signed.
	marKept, marStored, unstored map[string]bool
	verifyErrs                   []string
}

var ifrsTwoRun struct {
	sync.Mutex
	r    *ifrsTwo
	done bool
}

// ifrsTwoAcceptance is the acceptance run, once per test binary: the
// December entity's March and June closes, the March entity's September,
// the December entity's September and December, the March entity's March;
// then the December entity's June re-opened (its actuals restated), its
// September and December re-run after it.
func ifrsTwoAcceptance(t *testing.T) *ifrsTwo {
	t.Helper()
	if testing.Short() {
		t.Skip("-short")
	}
	ifrsTwoRun.Lock()
	defer ifrsTwoRun.Unlock()
	if ifrsTwoRun.done {
		if ifrsTwoRun.r == nil {
			t.Fatal("the two-entity run failed in an earlier test")
		}
		return ifrsTwoRun.r
	}
	ifrsTwoRun.done = true
	root, err := os.MkdirTemp("", "if5-two-")
	if err != nil {
		t.Fatal(err)
	}
	sharedChains.Lock()
	sharedChains.dirs = append(sharedChains.dirs, root)
	sharedChains.Unlock()
	dir, model := ifrsTwoModel(t, root, true)
	r := &ifrsTwo{dir: dir, supplied: filesUnder(t, root)}
	r.dec = ifrsTwoChain(t, dir, model, ifrsTwoDecName, "2026-01-01")
	r.mar = ifrsTwoChain(t, dir, model, ifrsTwoMarName, "2026-04-01")
	june := func(t *testing.T, dir string) {
		for _, f := range []string{"term", "wl"} {
			copyFile(t, filepath.Join(dir, "inforce", "2026-06-30", f+".csv"), filepath.Join(dir, "inforce", f+".csv"))
		}
	}
	r.dec.close(t, csmClose{date: ifrsTwoDec[0]})
	r.dec.close(t, csmClose{date: ifrsTwoDec[1], edit: june})
	r.mar.close(t, csmClose{date: ifrsTwoMar[0]})
	r.dec.close(t, csmClose{date: ifrsTwoDec[2]})
	r.dec.close(t, csmClose{date: ifrsTwoDec[3]})
	r.mar.close(t, csmClose{date: ifrsTwoMar[1]})
	r.verifyErrs = append(r.verifyErrs, verifyChain(r.dec)...)
	r.verifyErrs = append(r.verifyErrs, verifyChain(r.mar)...)

	// What the re-opening must not touch.
	r.marHashes = closeHashes(t, r.mar.f)
	r.marFiles = map[string]string{}
	for file := range filesUnder(t, r.mar.f.Dir) {
		r.marFiles[file] = ebsRead(t, filepath.Join(r.mar.f.Dir, file))
	}
	r.marKept = closeKeys(t, r.mar.ps[1].Dir)
	r.marStored = storedKeys(t, r.mar.f.StoreDir)
	r.decLaterCSM = decCSM(t, r.dec)

	// The December entity's June re-opened, its actuals restated, run and
	// signed; its September and December re-opened (their prior restated)
	// and re-run on their own inputs.
	p, err := r.dec.f.Reopen(ifrsTwoDec[1], "IF5: the June actuals restated")
	if err != nil {
		t.Fatal(err)
	}
	setValuationDate(t, dir, ifrsTwoDec[1])
	replaceIn(t, filepath.Join(dir, "actuals", "2026-06-30.csv"), "wl,,premiums,6400.00", "wl,,premiums,7400.00")
	if err := p.Refresh(model.Files); err != nil {
		t.Fatal(err)
	}
	r.dec.run(t, p)
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	for _, d := range ifrsTwoDec[2:] {
		p, err := r.dec.f.Reopen(d, "IF5: the prior close restated")
		if err != nil {
			t.Fatal(err)
		}
		setValuationDate(t, dir, d)
		if err := p.Refresh(model.Files); err != nil {
			t.Fatal(err)
		}
		r.dec.run(t, p)
		if err := p.Sign("A. Actuary"); err != nil {
			t.Fatal(err)
		}
	}
	for i, d := range ifrsTwoDec {
		if r.dec.ps[i], err = r.dec.f.Get(d); err != nil {
			t.Fatal(err)
		}
	}
	r.decLaterCSMAfter = decCSM(t, r.dec)
	r.verifyErrs = append(r.verifyErrs, verifyChain(r.dec)...)
	r.verifyErrs = append(r.verifyErrs, verifyChain(r.mar)...)
	r.unstored = map[string]bool{}
	stored := storedKeys(t, r.mar.f.StoreDir)
	for k := range r.marKept {
		if r.marStored[k] && !stored[k] {
			r.unstored[k] = true
		}
	}
	r.written = map[string]bool{}
	for file := range filesUnder(t, root) {
		if !r.supplied[file] {
			r.written[file] = true
		}
	}
	ifrsTwoRun.r = r
	return r
}

// verifyChain re-checks every close of the chain: what differs, in words.
func verifyChain(c *csmChain) []string {
	var out []string
	for _, p := range c.ps {
		v, err := c.f.Verify(context.Background(), p.Date)
		if err != nil || len(v.Differ) > 0 {
			out = append(out, fmt.Sprintf("%s %s: %+v %v", filepath.Base(c.f.Dir), p.Date, v, err))
		}
	}
	return out
}

// decCSM are the December entity's third and fourth closes' CSM and loss
// component per group.
func decCSM(t *testing.T, c *csmChain) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, p := range c.ps[2:] {
		for _, u := range sortedUnits(units(t, p)) {
			it := csmItems(t, p, u)
			out[p.Date+"|"+u+"|csm"] = it["csm"]
			out[p.Date+"|"+u+"|loss_component"] = it["loss_component"]
		}
	}
	return out
}

// TestIFRS17TwoEntities (IF5 §2 test 1): every close of both entities runs,
// signs and verifies; nothing is written into the model's folder but the
// closes and the run store, and no program file; re-opening the December
// entity's second close re-runs its third and fourth and never touches
// the March entity's closes, results or retention. The groups' balances
// are frozen in expected/values.yaml (IF5_RECORD=1 rewrites them) and each
// close's information in expected/information_<valuation>_<date>.txt.
func TestIFRS17TwoEntities(t *testing.T) {
	r := ifrsTwoAcceptance(t)
	for _, e := range r.verifyErrs {
		t.Errorf("verify: %s", e)
	}
	model := ifrsTwoFixture + "/"
	for file := range r.written {
		switch {
		case strings.HasPrefix(file, model+"store/"):
		case strings.HasPrefix(file, model+"valuations/dec_closes/"), strings.HasPrefix(file, model+"valuations/mar_closes/"):
			for _, part := range strings.Split(file, "/") {
				if part == "regimes" || part == "groups.yaml" || part == "held_groups.yaml" || part == "plan.yaml" {
					t.Errorf("%s: the program's files in a close folder outside the run store", file)
				}
			}
		default:
			t.Errorf("%s: written into the model's folder", file)
		}
	}
	// The re-opening: the March entity's closes, results and retention as
	// they were.
	if got := closeHashes(t, r.mar.f); !maps.Equal(got, r.marHashes) || len(got) != 2 {
		t.Errorf("the March entity's signed hashes moved: %v, were %v", got, r.marHashes)
	}
	now := filesUnder(t, r.mar.f.Dir)
	for file, body := range r.marFiles {
		if !now[file] {
			t.Errorf("the March entity's %s is gone", file)
		} else if ebsRead(t, filepath.Join(r.mar.f.Dir, file)) != body {
			t.Errorf("the March entity's %s changed", file)
		}
	}
	for file := range now {
		if _, was := r.marFiles[file]; !was {
			t.Errorf("the March entity's folder gained %s", file)
		}
	}
	held := 0
	for k := range r.marKept {
		if r.marStored[k] {
			held++
		}
	}
	if held == 0 {
		t.Errorf("the March entity's last close names none of the %d stored entries: nothing to check its retention by", len(r.marStored))
	}
	for k := range r.unstored {
		t.Errorf("%s: the March entity's last close names it, and the December entity's re-signing swept it", k)
	}
	// The restated June moved the later closes: they were re-run.
	moved := 0
	for k, was := range r.decLaterCSM {
		if !csmNear(r.decLaterCSMAfter[k], was) {
			moved++
		}
	}
	if moved == 0 {
		t.Error("the restated June moved no CSM at the December entity's September or December: they were not re-run")
	}
	if len(r.decLaterCSMAfter) != len(r.decLaterCSM) {
		t.Errorf("the re-run closes have %d group values, had %d", len(r.decLaterCSMAfter), len(r.decLaterCSM))
	}

	// No cohort spans two blocks or two entities (IP1 §4.1). The March
	// entity's block is by whole block: a cohort holds its term and payout
	// annuity contracts, so the line sums leave it out and say so; the
	// December entity's blocks are by product type: no cohort holds two
	// lines, and no sum says so.
	blockOf := map[string]string{"term": "dec_life", "wl": "dec_life", "term_coins": "dec_deal", "term_m": "mar_life", "spia_m": "mar_life"}
	for _, c := range []struct {
		ps     []*period.Period
		entity string
		spans  bool
	}{{r.dec.ps, "dec_co", false}, {r.mar.ps, "mar_co", true}} {
		for _, p := range c.ps {
			said := false
			for file := range filesUnder(t, rungraph.ResultsFolder(p.Dir)) {
				said = said || strings.Contains(ebsRead(t, filepath.Join(rungraph.ResultsFolder(p.Dir), file)), compile.SpanningNote)
			}
			spans := false
			for u, ls := range units(t, p) {
				blocks := map[string]bool{}
				for l := range ls {
					blocks[blockOf[l]] = true
				}
				spans = spans || len(ls) > 1
				if !strings.HasSuffix(u, "/"+c.entity) || len(blocks) != 1 {
					t.Errorf("%s: the %s close values %s, over blocks %v", p.Date, c.entity, u, slices.Sorted(maps.Keys(blocks)))
				}
				for b := range blocks {
					if !strings.HasPrefix(u, b+"/") {
						t.Errorf("%s: %s is not labeled by its block %s", p.Date, u, b)
					}
				}
			}
			if spans != c.spans || said != c.spans {
				t.Errorf("%s %s: a cohort over two lines %v, a sum saying so %v; want %v", p.Date, c.entity, spans, said, c.spans)
			}
		}
	}

	// The frozen values: every group's CSM, loss component and liability
	// for remaining coverage at every close, the held groups' and the
	// statement's held rows, and each close's information.
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, c := range []*csmChain{r.dec, r.mar} {
		name := strings.TrimSuffix(filepath.Base(c.f.Dir), "_closes")
		for _, p := range c.ps {
			for _, u := range sortedUnits(units(t, p)) {
				it := csmItems(t, p, u)
				key := name + "." + p.Date + "." + u
				values[key+".csm"] = it["csm"]
				values[key+".loss_component"] = it["loss_component"]
				values[key+".lrc"] = scalar(t, p, "ifrs17/lrc/unit="+u)
			}
			// The groups of reinsurance contracts held (IF6a): CSM,
			// loss-recovery component and asset for remaining coverage;
			// and the statement's held rows.
			for _, u := range sortedUnits(heldUnits(t, p)) {
				it := heldItems(t, p, u)
				key := name + "." + p.Date + "." + u
				values[key+".csm"] = it["csm"]
				values[key+"."+compile.IFRS17LossRecovery] = it[compile.IFRS17LossRecovery]
				values[key+".lrc"] = scalar(t, p, "ifrs17/held_lrc/unit="+u)
			}
			for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17StatementFile)) {
				if r["coverage"] != compile.IFRS17CoverageHeld {
					continue
				}
				key := name + "." + p.Date + ".statement." + r["row"] + "." + r["entity"] + "." + r["block"] + "." + r["coverage"]
				for _, col := range compile.IFRS17StatementHeader[5:] {
					if r[col] != "" {
						values[key+"."+col] = num(t, r[col])
					}
				}
			}
			info := closeInformation(t, p)
			seen := map[string]bool{}
			for _, l := range info {
				if seen[l] {
					t.Errorf("%s %s: said twice: %q", name, p.Date, l)
				}
				seen[l] = true
			}
			frozen := filepath.Join(repo, ifrsTwoFixture, "expected", "information_"+name+"_"+p.Date+".txt")
			if os.Getenv("IF5_RECORD") != "" {
				write(t, frozen, strings.Join(info, "\n")+"\n")
			}
			if want := strings.Split(strings.TrimSuffix(ebsRead(t, frozen), "\n"), "\n"); !slices.Equal(info, want) {
				t.Errorf("%s %s: information\n%s\nwant\n%s", name, p.Date, strings.Join(info, "\n"), strings.Join(want, "\n"))
			}
		}
	}
	checkFrozen(t, filepath.Join(repo, ifrsTwoFixture, "expected", "values.yaml"), values,
		"# IF5 §2: the two entities' groups at each close (CSM, loss component, liability for remaining coverage),\n# the groups of reinsurance contracts held (CSM, loss-recovery component, asset for remaining coverage) and\n# the statement's held rows (IF6a), frozen by TestIFRS17TwoEntities. Synthetic, unvetted, not IFRS 17 financial statements.\n")
}

// checkFrozen compares values with the frozen file (IF5_RECORD=1 writes
// it with head first), to 1e-9 relative.
func checkFrozen(t *testing.T, frozen string, values map[string]float64, head string) {
	t.Helper()
	if os.Getenv("IF5_RECORD") != "" {
		var b strings.Builder
		b.WriteString(head)
		for _, k := range slices.Sorted(maps.Keys(values)) {
			fmt.Fprintf(&b, "%s: %s\n", k, strconv.FormatFloat(values[k], 'g', -1, 64))
		}
		write(t, frozen, b.String())
	}
	want := map[string]float64{}
	for _, ln := range strings.Split(ebsRead(t, frozen), "\n") {
		k, v, ok := strings.Cut(ln, ": ")
		if !ok || strings.HasPrefix(ln, "#") {
			continue
		}
		x, err := strconv.ParseFloat(v, 64)
		if err != nil {
			t.Fatal(err)
		}
		want[k] = x
	}
	for _, k := range slices.Sorted(maps.Keys(want)) {
		if got, ok := values[k]; !ok || math.Abs(got-want[k]) > 1e-9*math.Max(1, math.Abs(want[k])) {
			t.Errorf("%s: %.17g, frozen %.17g", k, got, want[k])
		}
	}
	if len(values) != len(want) {
		t.Errorf("%d values, %d frozen", len(values), len(want))
	}
}

// TestIFRS17TwoEntitiesTimetables (IF5 §2 test 2): each entity's cohorts
// follow its own fiscal year. Every record's group names the fiscal year
// its issue date falls in, worked out here from the entity's year end; a
// record issued in May 2026 is in the December entity's 2026 cohort and in
// the March entity's fiscal 2027 cohort (the year ending March 2027). Each
// entity's first close's period is its fiscal year to date: the fresh
// start names its own fiscal year's first day.
func TestIFRS17TwoEntitiesTimetables(t *testing.T) {
	r := ifrsTwoAcceptance(t)
	yearEnd := map[string]time.Month{"dec_co": time.December, "mar_co": time.March}
	issued := map[string]string{}
	for _, f := range []string{"term", "wl", "term_coins", "term_m", "spia_m"} {
		for _, row := range csvRows(t, filepath.Join(r.dir, "inforce", f+".csv")) {
			issued[row["id"]] = row["issue_date"]
		}
	}
	may := map[string]string{}
	for _, c := range []*csmChain{r.dec, r.mar} {
		for _, p := range c.ps {
			for _, row := range csvRows(t, filepath.Join(p.Dir, "groups.csv")) {
				if row["rules"] != "ifrs17_groups" {
					continue // a group of reinsurance contracts held: its cohort is its treaty's
				}
				pieces := strings.Split(row["unit"], "/")
				if len(pieces) != 5 {
					t.Fatalf("%s: cohort %q is not block/product/issue year/profitability/entity", p.Date, row["unit"])
				}
				d, err := time.Parse(time.DateOnly, issued[row["id"]])
				if err != nil {
					t.Fatalf("%s: record %s: %v", p.Date, row["id"], err)
				}
				fy := d.Year()
				if d.Month() > yearEnd[pieces[4]] {
					fy++
				}
				if pieces[2] != strconv.Itoa(fy) {
					t.Errorf("%s: record %s issued %s is in the issue year %s, its entity %s's fiscal year is %d", p.Date, row["id"], issued[row["id"]], pieces[2], pieces[4], fy)
				}
				if strings.HasPrefix(issued[row["id"]], "2026-05") {
					may[row["id"]] = row["unit"]
				}
			}
		}
	}
	for id, want := range map[string]string{"T40": "dec_life/term/2026/", "W40": "dec_life/whole_life/2026/", "M40": "mar_life/whole_block/2027/", "A40": "mar_life/whole_block/2027/"} {
		if !strings.HasPrefix(may[id], want) {
			t.Errorf("the May 2026 record %s is in %q, want the cohort %s…", id, may[id], want)
		}
	}
	for c, start := range map[*csmChain]string{r.dec: "2026-01-01", r.mar: "2026-04-01"} {
		info := closeInformation(t, c.ps[0])
		if line := compile.IFRS17FreshStartText(mustDate(t, start)); !slices.Contains(info, line) {
			t.Errorf("%s's first close does not say %q:\n%s", filepath.Base(c.f.Dir), line, strings.Join(info, "\n"))
		}
	}
}

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestIFRS17TwoEntitiesMovements (IF5 §2 test 3): at each close of both
// entities the movements' residual is zero (opening plus the rows is the
// closing for every component of every member), every reconciliation of
// IF4 §3 closes, and every group's CSM and loss component roll-forward is
// the hand calculation's (handCSM).
func TestIFRS17TwoEntitiesMovements(t *testing.T) {
	r := ifrsTwoAcceptance(t)
	for _, c := range []*csmChain{r.dec, r.mar} {
		for k, p := range c.ps {
			if k > 0 {
				checkMovementsResidual(t, p)
			}
			c.handCSM(t, k)
		}
		checkReconciliations(t, c)
	}
}

// checkMovementsResidual: each component of each member in movements.csv
// opens, moves and closes: opening plus the rows is the closing, to the
// rows' own rounding.
func checkMovementsResidual(t *testing.T, p *period.Period) {
	t.Helper()
	type key struct{ entity, block, unit, component string }
	open, closing, sum, rows := map[key]float64{}, map[key]float64{}, map[key]float64{}, map[key]int{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, period.MovementsFile)) {
		k := key{r["entity"], r["block"], r["unit"], r["component"]}
		v := num(t, r["value"])
		switch r["row"] {
		case "opening":
			open[k] = v
		case "closing":
			closing[k] = v
		default:
			sum[k] += v
			rows[k]++
		}
	}
	if len(closing) == 0 {
		t.Fatalf("%s: movements.csv has no closing row", p.Date)
	}
	for k, cl := range closing {
		if d := open[k] + sum[k] - cl; math.Abs(d) > 0.005*float64(rows[k]+1)+1e-9*math.Abs(cl) {
			t.Errorf("%s %+v: opening %.2f plus the rows %.2f is not the closing %.2f (by %.4f)", p.Date, k, open[k], sum[k], cl, d)
		}
	}
}

// TestIFRS17TwoEntitiesOffEqualsAbsent (IF5 §2 test 5): the same model with
// no valuations gives the projection's outputs byte for byte (provenance
// aside: the run log's and manifest's paths and times, and the projection
// file's own folder, size and hash).
func TestIFRS17TwoEntitiesOffEqualsAbsent(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	outs, roots, hashes := map[bool]string{}, map[bool]string{}, map[bool]string{}
	for _, on := range []bool{true, false} {
		root := t.TempDir()
		roots[on] = root
		dir, model := ifrsTwoModel(t, root, on)
		setValuationDate(t, dir, ifrsTwoMar[0]) // every record issued by then
		out := filepath.Join(root, "out")
		o := runner.Options{Projection: model.Projection, Nonforfeiture: "none", Financials: "none", Out: out, Workers: 1}
		if err := runner.Check(o); err != nil {
			t.Fatal(err)
		}
		if err := runner.Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		outs[on] = out
		hashes[on] = fmt.Sprintf("%x", sha256.Sum256([]byte(ebsRead(t, model.Projection))))
	}
	// The projection file's own provenance (its folder, size and hash: the
	// file with the valuations listed is longer) and the run's and the
	// copies' times are the differences allowed; every result is compared
	// byte for byte.
	plain := func(on bool, body string) string {
		body = strings.ReplaceAll(strings.ReplaceAll(body, roots[on], "ROOT"), hashes[on], "PROJECTION")
		body = runTime.ReplaceAllString(body, "TIME")
		var keep []string
		for _, l := range strings.Split(body, "\n") {
			if !strings.HasPrefix(l, "projection,ROOT/") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	on, off := filesUnder(t, outs[true]), filesUnder(t, outs[false])
	if len(off) == 0 || !maps.Equal(on, off) {
		t.Fatalf("the output files differ: with valuations %v, without %v", slices.Sorted(maps.Keys(on)), slices.Sorted(maps.Keys(off)))
	}
	compared := 0
	for file := range off {
		if provenanceFile(file) {
			continue
		}
		if on, off := plain(true, ebsRead(t, filepath.Join(outs[true], file))), plain(false, ebsRead(t, filepath.Join(outs[false], file))); on != off {
			a, b := strings.Split(on, "\n"), strings.Split(off, "\n")
			for i := range min(len(a), len(b)) {
				if a[i] != b[i] {
					t.Errorf("%s differs with the valuations listed, line %d:\n%s\n%s", file, i+1, a[i], b[i])
					break
				}
			}
		}
		compared++
	}
	if compared == 0 {
		t.Error("no output compared")
	}
}

// provenanceFile reports whether an output file records how and where the
// run was made (the folder's paths and the run's times), not its results.
func provenanceFile(file string) bool {
	base := filepath.Base(file)
	return base == "run_manifest.yaml" || base == "run_log.txt" || base == "RUN_INCOMPLETE.txt"
}

// runTime is a time a run records (its start, an input file's
// modification).
var runTime = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ`)

// TestIFRS17TwoEntitiesFreshStart (IP1 §1, D1): the March entity's
// cohorts issued before its fiscal year (its block by whole block: term
// and payout annuity contracts together) start fresh at its first close
// with no loss component and no margin (each is a liability), so their
// liability for remaining coverage is F + R alone; at its next close each
// is rolled forward with no loss component to allocate, its insurance
// revenue the expected claims and expenses and the risk adjustment
// released (with the margin's release and the acquisition cash flows
// recovered, both by hand from the items). The December entity's whole
// life cohorts (an asset before the margin) keep a margin of −(F + R).
func TestIFRS17TwoEntitiesFreshStart(t *testing.T) {
	r := ifrsTwoAcceptance(t)
	first, next := r.mar.ps[0], r.mar.ps[1]
	fresh := 0
	for _, u := range sortedUnits(units(t, first)) {
		if !strings.HasPrefix(u, "mar_life/") || strings.Contains(u, "/2027/") {
			continue
		}
		fresh++
		it := csmItems(t, first, u)
		fr := scalar(t, first, "ifrs17/fcf_locked/unit="+u) + scalar(t, first, "ifrs17/ra/unit="+u)
		if fr <= 0 {
			t.Errorf("%s: F + R %.2f is not a liability", u, fr)
		}
		if it["csm"] != 0 || it["loss_component"] != 0 || it["loss_on_onerous"] != 0 {
			t.Errorf("%s at the fresh start: CSM %.2f, loss component %.2f, loss %.2f; want 0", u, it["csm"], it["loss_component"], it["loss_on_onerous"])
		}
		lrc := scalar(t, first, "ifrs17/fcf_current/unit="+u) + scalar(t, first, "ifrs17/ra/unit="+u)
		if got := scalar(t, first, "ifrs17/lrc/unit="+u); !csmNear(got, lrc) {
			t.Errorf("%s: liability for remaining coverage %.2f, F + R at current rates %.2f", u, got, lrc)
		}
		// The next close: nothing to allocate, the revenue by hand.
		at := csmItems(t, next, u)
		if at["lc_allocation"] != 0 || at["lc_allocation_ra"] != 0 {
			t.Errorf("%s at %s: loss component allocated %.2f", u, next.Date, at["lc_allocation"])
		}
		n := monthsBetween(t, first.Date, next.Date)
		E := func(part string) float64 { return sumPath(path(t, first, "ifrs17/fcf_locked/unit="+u+"/"+part), n) }
		mv := moves(t, next)
		raReleased := -mv[u+"|ra|expected"] - mv[u+"|ra|experience_asset"] - mv[u+"|ra|economic"]
		want := E("claims") + E("expenses") + raReleased + at["release"] + at["acquisition_recovery"]
		got := math.NaN()
		for _, row := range csvRows(t, filepath.Join(next.Dir, compile.IFRS17GroupsFile)) {
			if why := cohortColumnWrong(row); why != "" {
				t.Errorf("%s: %s", compile.IFRS17GroupsFile, why)
			}
			if row["entity"] == "mar_co" && row["held"] == "no" && groupsRowUnit(row) == u {
				got = num(t, row["insurance_revenue"])
			}
		}
		if !csmNear(got, want) {
			t.Errorf("%s at %s: insurance revenue %.2f, by hand %.2f (claims and expenses expected %.2f, risk adjustment released %.2f, margin released %.2f)",
				u, next.Date, got, want, E("claims")+E("expenses"), raReleased, at["release"])
		}
	}
	if fresh == 0 {
		t.Fatal("no cohort of the March entity starts fresh")
	}
	for _, u := range sortedUnits(units(t, r.dec.ps[0])) {
		if !strings.HasPrefix(u, "dec_life/whole_life/") || strings.Contains(u, "/2026/") {
			continue
		}
		it := csmItems(t, r.dec.ps[0], u)
		fr := scalar(t, r.dec.ps[0], "ifrs17/fcf_locked/unit="+u) + scalar(t, r.dec.ps[0], "ifrs17/ra/unit="+u)
		if fr >= 0 || !csmNear(it["csm"], -fr) || it["loss_component"] != 0 {
			t.Errorf("%s at the fresh start: F + R %.2f, CSM %.2f, loss component %.2f", u, fr, it["csm"], it["loss_component"])
		}
	}
}

// groupsRowUnit is an ifrs17_cohorts.csv row's cohort (its node's label)
// rebuilt from its place columns, the product and profitability given in
// words: block, product (whole_block when blank), issue year,
// profitability and entity; a cohort of reinsurance held
// held/<treaty>/<issue year>/<entity>.
func groupsRowUnit(row map[string]string) string {
	if row["held"] == "yes" {
		return compile.IFRS17HeldPrefix + "/" + row["block"] + "/" + row["issue_year"] + "/" + row["entity"]
	}
	product := reporting.IFRS17WholeBlock
	for _, p := range projection.ProductTypes {
		if row["product"] != "" && compile.IFRS17ProductWords(p) == row["product"] {
			product = p
		}
	}
	prof := nameProfitability(row)
	for _, x := range compile.IFRS17Profitabilities {
		if compile.IFRS17ProfitabilityWords(x) == prof {
			prof = x
		}
	}
	return row["block"] + "/" + product + "/" + row["issue_year"] + "/" + prof + "/" + row["entity"]
}

// nameProfitability is the profitability in a row's cohort's identity:
// its profitability column's, Onerous for a cohort shown Not onerous
// (sorted onerous, carrying no loss component, IF4 I).
func nameProfitability(row map[string]string) string {
	if row["profitability"] == compile.IFRS17NotOnerous {
		return compile.IFRS17ProfitabilityWords("onerous")
	}
	return row["profitability"]
}

// shownWords are the words the cohorts file shows for the cohort its
// place columns name: its label in words, as shown not onerous where its
// profitability column says so (IF4 I).
func shownWords(row map[string]string) string {
	unit := groupsRowUnit(row)
	if row["profitability"] == compile.IFRS17NotOnerous {
		if w, ok := compile.IFRS17NotOnerousWords(unit); ok {
			return w
		}
	}
	return compile.IFRS17CohortWords(unit)
}

// cohortColumnWrong says how an ifrs17_cohorts.csv row's cohort column is
// not its label in words ("" when it is): by hand from the place columns,
// "<Product> <issue year> · <Profitability>", "<issue year> ·
// <Profitability>" in a block by whole block, the issue year for a cohort
// of reinsurance held; and the words of the cohort the place columns name.
func cohortColumnWrong(row map[string]string) string {
	want := row["issue_year"]
	if row["held"] != "yes" {
		if row["product"] != "" {
			want = row["product"] + " " + want
		}
		want += " · " + row["profitability"]
	}
	if row["cohort"] != want || row["cohort"] != shownWords(row) {
		return fmt.Sprintf("the cohort column %q, by hand from the place columns %q, the words of %s %q", row["cohort"], want, groupsRowUnit(row), shownWords(row))
	}
	return ""
}
