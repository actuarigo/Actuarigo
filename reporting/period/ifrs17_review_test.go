package period

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// payoutTwoProducts rewrites the payout case's model in dir: its block
// renamed block (in the entity payout_co), and a second product, loose,
// with the same records, in no block. The valuation file is unchanged.
func payoutTwoProducts(t *testing.T, dir, block string) {
	t.Helper()
	write(t, filepath.Join(dir, "blocks.yaml"), "format_version: 1\nblocks:\n  - {name: "+block+", entity: payout_co, fungibility: pooled, lines: [spia]}\n")
	// The same records under their own IDs (an ID is per line).
	rows := strings.Split(strings.TrimSuffix(readText(t, filepath.Join(dir, "inforce", "spia.csv")), "\n"), "\n")
	for i := 1; i < len(rows); i++ {
		rows[i] = "L" + rows[i]
	}
	write(t, filepath.Join(dir, "inforce", "loose.csv"), strings.Join(rows, "\n")+"\n")
	path := filepath.Join(dir, "projection.yaml")
	write(t, path, readText(t, path)+"  - name: loose\n    product: spia\n    inforce: inforce/loose.csv\n    inforce_layout: ../inforce/spia_layout.yaml\n    assumptions: ../assumptions/spia.yaml\n")
}

// A block named like its entity beside a product in no block: the two
// share no cohort, and the statement's block rows keep their totals apart
// (each block's liability for remaining coverage its own cohorts').
func TestIFRS17BlockNamedLikeEntity(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "payout")
	payoutTwoProducts(t, dir, "payout_co")
	_, p, run := ifrs17Close(t, model)
	if len(run.Failed) > 0 {
		t.Fatalf("failed %v", run.Failed)
	}
	g, err := readGroups(filepath.Join(p.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	linesOf := map[string]map[string]bool{}
	for _, r := range g.Rows() {
		if r.Rules != "ifrs17_groups" {
			continue
		}
		if linesOf[r.Unit] == nil {
			linesOf[r.Unit] = map[string]bool{}
		}
		linesOf[r.Unit][r.Line] = true
	}
	want := map[string]string{"spia": "payout_co/", "loose": compile.IFRS17NoBlock + "/"}
	lrc := map[string]float64{}
	for u, ls := range linesOf {
		if len(ls) != 1 {
			t.Errorf("cohort %s holds the products %v", u, ls)
			continue
		}
		for l := range ls {
			if !strings.HasPrefix(u, want[l]) || !strings.HasSuffix(u, "/payout_co") {
				t.Errorf("%s's cohort %s, want %s…/payout_co", l, u, want[l])
			}
			lrc[strings.TrimSuffix(want[l], "/")] += scalar(t, p.Dir, "ifrs17/lrc/unit="+u)
		}
	}
	if len(lrc) != 2 {
		t.Fatalf("cohorts %v: want the block's and the products' in no block", linesOf)
	}
	// The block rows of the statement: one each, each its own cohorts'.
	seen := map[string]bool{}
	for _, r := range csvFileRows(t, filepath.Join(p.Dir, compile.IFRS17StatementFile)) {
		if r["row"] != compile.IFRS17LevelBlock {
			continue
		}
		if seen[r["block"]] {
			t.Errorf("two block rows for %q", r["block"])
		}
		seen[r["block"]] = true
		got, err := yamlx.ParseFinite(r["liability_for_remaining_coverage"])
		if err != nil {
			t.Fatal(err)
		}
		w, ok := lrc[r["block"]]
		if !ok || math.Abs(got-w) > 1e-6*math.Max(1, math.Abs(w)) {
			t.Errorf("block row %q: liability for remaining coverage %.6f, its own cohorts' %.6f", r["block"], got, w)
		}
	}
	if !seen["payout_co"] || !seen[compile.IFRS17NoBlock] {
		t.Errorf("block rows %v: want payout_co and %s", seen, compile.IFRS17NoBlock)
	}
	// The cohorts file's block column, and the words a message uses.
	for _, r := range csvFileRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile)) {
		if r["block"] != "payout_co" && r["block"] != compile.IFRS17NoBlock {
			t.Errorf("cohort %s: block %q", r["cohort"], r["block"])
		}
	}
	if got := compile.GroupLabelWords(compile.IFRS17NoBlock + "/spia/2026/other/payout_co"); got != "cohort "+payoutCohortWords+", Payout co" {
		t.Errorf("the words of a cohort in no block: %q", got)
	}
}

// A first close with imported balances whose file leaves out a cohort of
// contracts issued before the period (IP2c §3.2): those contracts start
// fresh (IP1 §1, D1): not tested for a loss, profitability Other, no loss
// component, no contractual service margin where the cohort is a
// liability; said once. A cohort of an issue year the file gives opens
// from it.
func TestIFRS17PartialImportFirstClose(t *testing.T) {
	p, cohorts := partialImportClose(t, compile.IFRS17Profitabilities)
	const fresh = "payout/spia/2024/other/payout_co"
	if !cohorts[fresh] {
		t.Fatalf("cohorts %v: no %s", cohorts, fresh)
	}
	if lc := scalar(t, p.Dir, "ifrs17/csm/unit="+fresh+"/loss_component"); lc != 0 {
		t.Errorf("%s: loss component %v, want 0 (a fresh start)", fresh, lc)
	}
	if csm := scalar(t, p.Dir, "ifrs17/csm/unit="+fresh); csm != 0 {
		t.Errorf("%s: CSM %v, want 0 (a liability starting fresh)", fresh, csm)
	}
	// The 2025 cohorts open from the file: their CSM rolls on from 1000.
	n2025 := 0
	for u := range cohorts {
		if strings.Contains(u, "/2025/") {
			n2025++
			if v := scalar(t, p.Dir, "ifrs17/csm/unit="+u+"/new"); v != 0 {
				t.Errorf("%s: recognized at this close (%v), want opened from the file", u, v)
			}
		}
	}
	if n2025 == 0 {
		t.Errorf("cohorts %v: none of 2025", cohorts)
	}
	said := 0
	want := compile.IFRS17OpeningOmittedText(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	for _, s := range ifrs17Requirements(t, p).Information {
		if s == want {
			said++
		}
	}
	if said != 1 {
		t.Errorf("the fresh start of the cohorts left out said %d times, want once: %q", said, ifrs17Requirements(t, p).Information)
	}
}

// A first close with imported balances whose file gives an issue year's
// cohort of one profitability only: the year's contracts are not a fresh
// start, so a cohort of the year the file leaves out (here the onerous
// one) is recognized at this close as without the file, its loss
// component its loss at recognition; the cohort the file gives opens from
// it.
func TestIFRS17PartialImportOneProfitability(t *testing.T) {
	p, cohorts := partialImportClose(t, []string{"other"})
	const onerous = "payout/spia/2025/onerous/payout_co"
	if !cohorts[onerous] {
		t.Fatalf("cohorts %v: no %s", cohorts, onerous)
	}
	lc := scalar(t, p.Dir, "ifrs17/csm/unit="+onerous+"/loss_component")
	loss := scalar(t, p.Dir, "ifrs17/csm/unit="+onerous+"/loss_on_onerous")
	if lc <= 0 || math.Abs(lc-loss) > 1e-6*lc {
		t.Errorf("%s: loss component %v, loss at recognition %v: want the loss recognized", onerous, lc, loss)
	}
	const other = "payout/spia/2025/other/payout_co"
	if cohorts[other] {
		if v := scalar(t, p.Dir, "ifrs17/csm/unit="+other+"/new"); v != 0 {
			t.Errorf("%s: recognized at this close (%v), want opened from the file", other, v)
		}
	}
}

// partialImportClose runs the payout case's first close with imported
// balances, three of its contracts issued in 2024 and three in 2025, the
// file giving the 2025 cohorts of the profitabilities given (a CSM of
// 1000, no loss component) and none of 2024: the close and its cohorts.
// Every contract issued in 2024 is in the cohort of profitability Other.
func partialImportClose(t *testing.T, given []string) (*Period, map[string]bool) {
	t.Helper()
	model, _, dir := ifrs17Fixture(t, "payout")
	// Three contracts issued in 2024 and three in 2025, before the fiscal
	// year of the first close (2026-01-01).
	path := filepath.Join(dir, "inforce", "spia.csv")
	text := readText(t, path)
	for id, date := range map[string]string{"P01": "2024-03-02", "P02": "2024-03-07", "P03": "2024-03-12", "P04": "2025-05-17", "P05": "2025-05-22", "P06": "2025-05-27"} {
		i := strings.Index(text, "\n"+id+",")
		if i < 0 {
			t.Fatalf("no record %s", id)
		}
		j := i + 1 + strings.Index(text[i+1:], "2026-01-")
		text = text[:j] + date + text[j+10:]
	}
	write(t, path, text)
	vpath := filepath.Join(dir, "valuations", "ifrs17.yaml")
	write(t, vpath, readText(t, vpath)+"ifrs17:\n  opening: given\n")
	// The file gives the 2025 cohorts of the profitabilities given and
	// leaves out 2024's.
	balances := "basis,entity,block,unit,name,kind,value,ref,node\n"
	for _, p := range given {
		label := "Payout annuity (SPIA / DIA) 2025 · " + compile.IFRS17ProfitabilityWords(p)
		balances += "ifrs17,payout_co,payout," + label + ",csm,amount,1000,,\n" + "ifrs17,payout_co,payout," + label + ",loss_component,amount,0,,\n"
	}
	model.Opening = write(t, filepath.Join(dir, "opening_balances.csv"), balances)
	f := open(t, ifrs17Setup(t, model), model)
	p := newPeriod(t, f, model, "2026-01-31", "")
	if res := run(t, p); len(res.Failed) > 0 {
		t.Fatalf("failed %v", res.Failed)
	}
	g, err := readGroups(filepath.Join(p.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	cohorts := map[string]bool{}
	for _, r := range g.Rows() {
		if r.Rules == "ifrs17_groups" {
			cohorts[r.Unit] = true
			if strings.Contains(r.Unit, "/2024/") && r.Unit != "payout/spia/2024/other/payout_co" {
				t.Errorf("%s (issued 2024, left out of the file) is in %s, want the cohort of profitability Other", r.ID, r.Unit)
			}
		}
	}
	return p, cohorts
}

// Two actuals rows for one cohort of a product and one item, one naming
// the cohort by the program's name for it and one by its label in words,
// are a repeat: the close stops, naming the file, the product and the
// cohort in words, before anything is summed. Each alone is taken.
func TestIFRS17ActualsRepeatedCohort(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "payout")
	f, _, _ := ifrs17Close(t, model)
	sign(t, f, "2026-01-31")
	path := filepath.Join(dir, "actuals", "2026-04-30.csv")
	base := readText(t, path)
	write(t, path, base+"spia,"+payoutCohort+",outstanding_claims,123\nspia,"+payoutCohortWords+",outstanding_claims,123\n")
	setDate(t, model, "2026-04-30")
	_, err := f.New(model, "2026-04-30", "2026-01-31")
	want := compile.ActualsRepeatedCohortText("actuals file "+path, 0, 0, "outstanding_claims", "spia", payoutCohortWords)
	if err == nil || !strings.Contains(err.Error(), "both give outstanding claims for product spia, cohort "+payoutCohortWords+": give each amount once") || !strings.Contains(err.Error(), path) {
		t.Fatalf("New with the cohort given twice: %v, want like %q", err, want)
	}
	if strings.Contains(err.Error(), payoutCohort) {
		t.Errorf("the refusal names the program's name for the cohort: %v", err)
	}
	// By its name alone, the amount is the cohort's.
	write(t, path, base+"spia,"+payoutCohort+",outstanding_claims,123\n")
	p := newPeriod(t, f, model, "2026-04-30", "2026-01-31")
	if res := run(t, p); len(res.Failed) > 0 {
		t.Fatalf("failed %v", res.Failed)
	}
	if got := scalar(t, p.Dir, "ifrs17/csm/unit="+payoutCohort+"/outstanding_claims"); got != 123 {
		t.Errorf("the cohort's outstanding claims %v, want 123", got)
	}
}
