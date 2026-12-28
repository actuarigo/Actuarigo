package main

import (
	"encoding/csv"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// ACT-175 (K70): the command line runs a standalone projection dated after
// a treaty's start or its full recapture. The model is disposable: the
// IFRS 17 fixture's coinsured term line valued 2026-04-30, with its 50%
// coinsurance starting, or recaptured, 2026-03-01. A past start projects
// as the undated treaty (every number the same, no inception settlement);
// a past recapture as no cover at all. The test runs this test binary
// again as the command (ACT175_CLI set).
func TestStandaloneTreatyDatesCLI(t *testing.T) {
	if args := os.Getenv("ACT175_CLI"); args != "" {
		os.Args = append([]string{"actuarigo"}, strings.Split(args, "\n")...)
		main()
		return
	}
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(repo, "testdata", "reporting", "ifrs17")
	treaty, err := os.ReadFile(filepath.Join(fixture, "reinsurance", "coins_50.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	inforce := filepath.Join(fixture, "inforce", "term_coins.csv")
	// runAt runs the line valued val over years, on the in-force file in,
	// with the treaty file's extra lines ("-": no treaty) and flags.
	runAt := func(name, extra, val, years, in string, flags ...string) (string, error) {
		t.Helper()
		treatyLine := ""
		if extra != "-" {
			f := filepath.Join(dir, name+".yaml")
			if err := os.WriteFile(f, append(append([]byte{}, treaty...), extra...), 0o644); err != nil {
				t.Fatal(err)
			}
			treatyLine = "    reinsurance: " + f + "\n"
		}
		proj := filepath.Join(dir, "projection_"+name+".yaml")
		body := "valuation_date: " + val + "\nhorizon_years: " + years + "\ntime_step: monthly\n" +
			"scenarios: {interest: " + filepath.Join(repo, "testdata", "interest_scenarios.yaml") + ", run: 1}\n" +
			"lines_of_business:\n  - name: term_coins\n    product: term\n" +
			"    inforce: " + in + "\n" +
			"    inforce_layout: " + filepath.Join(fixture, "inforce", "life_layout.yaml") + "\n" +
			"    assumptions: " + filepath.Join(fixture, "assumptions", "term.yaml") + "\n" +
			treatyLine + "    reserve_method: pv_cash_flows\n"
		if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "out_"+name)
		cmd := exec.Command(os.Args[0], "-test.run=^TestStandaloneTreatyDatesCLI$", "-test.count=1")
		args := append([]string{"-projection", proj, "-financials", "none", "-nonforfeiture", "none", "-out", out}, flags...)
		cmd.Env = append(os.Environ(), "ACT175_CLI="+strings.Join(args, "\n"))
		log, err := cmd.CombinedOutput()
		if err != nil {
			return "", &cliError{err, string(log)}
		}
		return out, nil
	}
	run := func(name, extra string) (string, error) {
		t.Helper()
		return runAt(name, extra, "2026-04-30", "3", inforce)
	}
	read := func(out, file string) []map[string]string {
		t.Helper()
		f, err := os.Open(filepath.Join(out, "term_coins", file))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		var maps []map[string]string
		for _, r := range rows[1:] {
			m := map[string]string{}
			for i, h := range rows[0] {
				m[h] = r[i]
			}
			maps = append(maps, m)
		}
		return maps
	}
	undated, err := run("undated", "")
	if err != nil {
		t.Fatal(err)
	}
	none, err := run("none", "-")
	if err != nil {
		t.Fatal(err)
	}
	started, err := run("started", "    effective: 2026-03-01\n    initial_ceding_commission_pct_of_ceded_reserve: 0.05\n")
	if err != nil {
		t.Fatalf("a projection after the treaty's start: %v", err)
	}
	recaptured, err := run("recaptured", "    recapture_date: 2026-03-01\n    recapture_fee: 10\n")
	if err != nil {
		t.Fatalf("a projection after the treaty's recapture: %v", err)
	}
	// The past start: every column the undated treaty writes is the same,
	// and the inception columns it adds are 0. In-force only covers the
	// same records (every one was issued before the start).
	inforceOnly, err := run("inforce_only", "    effective: 2026-03-01\n    applies_to: inforce_only\n")
	if err != nil {
		t.Fatalf("an in-force-only treaty after its start: %v", err)
	}
	for _, out := range []string{started, inforceOnly} {
		for _, file := range []string{"reinsurance_cashflows.csv", "aggregate_cashflows.csv"} {
			got, want := read(out, file), read(undated, file)
			if len(got) != len(want) || len(got) == 0 {
				t.Fatalf("%s: %d rows, undated %d", file, len(got), len(want))
			}
			for i := range got {
				for k, v := range got[i] {
					w, ok := want[i][k]
					switch {
					case ok && v != w:
						t.Fatalf("%s row %d %s: %s, undated %s", file, i, k, v, w)
					case !ok && (k == "initial_premium" || k == "ceding_commission") && mustFloat(t, v) != 0:
						t.Fatalf("%s row %d: %s %s paid again", file, i, k, v)
					}
				}
			}
		}
	}
	// The past recapture: nothing ceded, nothing settled; the line's gross
	// and net flows are the run's with no treaty.
	for _, r := range read(recaptured, "reinsurance_cashflows.csv") {
		for k, v := range r {
			if f, err := strconv.ParseFloat(v, 64); err == nil && k != "month" && f != 0 {
				t.Fatalf("recaptured: group %s month %s %s = %s", r["group"], r["month"], k, v)
			}
		}
	}
	got, want := read(recaptured, "aggregate_cashflows.csv"), read(none, "aggregate_cashflows.csv")
	for i := range want {
		for k, w := range want[i] {
			if got[i][k] != w {
				t.Fatalf("recaptured row %d %s: %s, no treaty %s", i, k, got[i][k], w)
			}
		}
	}
	// Successive valuation dates (applies_to goes by issue date against the
	// effective date, no backdating, nothing rounded to a month): a treaty taking effect 2026-03-15 covers, in force only,
	// record A (issued 2022-01) and record B (issued 2026-03-08, before it)
	// and not record C (issued 2026-03-25, after it), and new business only
	// the reverse, valued 2026-04-30 and 2027-04-30 alike. B and C share an
	// issue month, so grouped they would share a model point; the grouped
	// run's ceded totals equal the seriatim run's. Each record's ceded flows in
	// the later run are the earlier run's in the same months, scaled by its
	// policies in force, and the recapture of 2027-06-15 settles once in
	// each run, in May 2027.
	head, row := inforceRow(t, inforce)
	two := filepath.Join(dir, "two.csv")
	issued := func(id, d string) string {
		return strings.Replace(strings.Replace(row, "C01,", id+",", 1), ",2022-01-01,", ","+d+",", 1) + "\n"
	}
	if err := os.WriteFile(two, []byte(head+"\n"+issued("A", "2022-01-01")+issued("B", "2026-03-08")+issued("C", "2026-03-25")), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"inforce_only", "new_business_only"} {
		extra := "    effective: 2026-03-15\n    recapture_date: 2027-06-15\n    recapture_fee: 10\n    applies_to: " + scope + "\n"
		first, err := runAt(scope+"_2026", extra, "2026-04-30", "3", two, "-seriatim", "-detail", "all")
		if err != nil {
			t.Fatal(err)
		}
		later, err := runAt(scope+"_2027", extra, "2027-04-30", "2", two, "-seriatim", "-detail", "all")
		if err != nil {
			t.Fatal(err)
		}
		grouped, err := runAt(scope+"_grouped", extra, "2026-04-30", "3", two)
		if err != nil {
			t.Fatal(err)
		}
		g, sr := read(grouped, "reinsurance_cashflows.csv"), read(first, "reinsurance_cashflows.csv")
		for _, c := range []string{"ceded_premiums", "ceded_death_benefits", "ceded_reserve_bom", "recapture_payment"} {
			total := func(rows []map[string]string) (v float64) {
				for _, r := range rows {
					if r["group"] != "ALL" {
						v += mustFloat(t, r[c])
					}
				}
				return v
			}
			if a, b := total(g), total(sr); math.Abs(a-b) > 1e-6*math.Max(1, math.Abs(b)) || b == 0 {
				t.Errorf("%s: grouped %s total %v, seriatim %v", scope, c, a, b)
			}
		}
		for _, id := range []string{"A", "B", "C"} {
			covered := (id != "C") == (scope == "inforce_only")
			f, l := read(first, id+"_cashflows.csv"), read(later, id+"_cashflows.csv")
			for name, rows := range map[string][]map[string]string{"2026-04-30": f, "2027-04-30": l} {
				settled := 0
				for _, r := range rows {
					if (mustFloat(t, r["coins_term_50_share"]) != 0) && !covered {
						t.Fatalf("%s %s valued %s month %s: ceded, want not covered", scope, id, name, r["month"])
					}
					if mustFloat(t, r["coins_term_50_initial_premium"]) != 0 || mustFloat(t, r["coins_term_50_ceding_commission"]) != 0 {
						t.Fatalf("%s %s valued %s: the inception is paid again", scope, id, name)
					}
					if v := mustFloat(t, r["coins_term_50_recapture_payment"]); v != 0 {
						settled++
						if r["period_start"] != "2027-05-01" {
							t.Errorf("%s %s valued %s: recapture paid in %s", scope, id, name, r["period_start"])
						}
					}
				}
				if want := map[bool]int{true: 1, false: 0}[covered]; settled != want {
					t.Errorf("%s %s valued %s: %d recapture payments, want %d", scope, id, name, settled, want)
				}
			}
			scale := mustFloat(t, l[0]["inforce_bom"]) / mustFloat(t, f[12]["inforce_bom"])
			for m := range l {
				for _, c := range []string{"share", "ceded_premiums", "allowances", "ceded_death_benefits", "ceded_reserve_bom", "ceded_reserve_eom", "recapture_payment"} {
					k := "coins_term_50_" + c
					w := mustFloat(t, f[m+12][k])
					if c != "share" {
						w *= scale
					}
					if g := mustFloat(t, l[m][k]); math.Abs(g-w) > 1e-8*math.Max(1, math.Abs(w)) {
						t.Fatalf("%s %s: valued 2027-04-30 month %d %s %v, valued 2026-04-30 month %d scaled %v", scope, id, m+1, c, g, m+13, w)
					}
				}
			}
		}
	}
	// What still stops, naming the cause.
	if _, err := run("never_cedes", "    effective: 2026-03-01\n    recapture_date: 2026-02-01\n"); err == nil ||
		!strings.Contains(err.Error(), "the recapture date 2026-02-01 is not after the date it takes effect, 2026-03-01") {
		t.Errorf("a recapture before the start: %v", err)
	}
}

// inforceRow is an in-force file's header and first record.
func inforceRow(t *testing.T, path string) (string, string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	return lines[0], lines[1]
}

type cliError struct {
	err error
	log string
}

func (e *cliError) Error() string { return e.err.Error() + "\n" + e.log }

func mustFloat(t *testing.T, s string) float64 {
	t.Helper()
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
