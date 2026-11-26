package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The reporting checks (spec D1) run on the stress-test bases
// (testdata/stress/projection.yaml): every line, with the monthly detail of
// every policy and the statements, reserves by pv_cash_flows at 5% (the
// discount rate of most of the bases).

var stressOnce struct {
	sync.Once
	out string
	log bytes.Buffer // the run log
	err error
}

// stressOutputs runs the stress projection once for the package's tests and
// returns its output folder.
func stressOutputs(t *testing.T) string {
	t.Helper()
	stressOnce.Do(func() {
		dir, err := os.MkdirTemp("", "actuarigo_stress")
		if err != nil {
			stressOnce.err = err
			return
		}
		res := filepath.Join(dir, "reserves_pv.yaml")
		if err := os.WriteFile(res, []byte("method: pv_cash_flows\n"), 0o644); err != nil {
			stressOnce.err = err
			return
		}
		out := filepath.Join(dir, "out")
		stressOnce.out = out
		stressOnce.err = Run(context.Background(), Options{Projection: "../../testdata/stress/projection.yaml", Out: out, Reserves: res,
			Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "../../testdata/financials.yaml",
			Detail: "all", PolicySummary: true, Log: &stressOnce.log})
	})
	if stressOnce.err != nil {
		t.Fatal(stressOnce.err)
	}
	return stressOnce.out
}

// stressLines are the stress run's line folders.
func stressLines(t *testing.T, out string) []string {
	t.Helper()
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, e := range entries {
		if e.IsDir() {
			lines = append(lines, e.Name())
		}
	}
	if len(lines) < 40 {
		t.Fatalf("%d lines in the stress run", len(lines))
	}
	return lines
}

// namedTable is an output file read by column name.
type namedTable struct {
	head map[string]int
	rows [][]string
}

func readOut(t *testing.T, path string) namedTable {
	t.Helper()
	rows := readCSV(t, path)
	tb := namedTable{head: map[string]int{}, rows: rows[1:]}
	for i, h := range rows[0] {
		tb.head[h] = i
	}
	return tb
}

// has reports whether the file has column c.
func (tb namedTable) has(c string) bool { _, ok := tb.head[c]; return ok }

// num is row r's value of column c; 0 when the file has no such column.
func (tb namedTable) num(r int, c string) float64 {
	i, ok := tb.head[c]
	if !ok || tb.rows[r][i] == "" {
		return 0
	}
	x, _ := strconv.ParseFloat(tb.rows[r][i], 64)
	return x
}

func (tb namedTable) str(r int, c string) string { return tb.rows[r][tb.head[c]] }

// On a line with policy loans, the headline PVs hold the new loans and the
// netting, so the opening pv_cash_flows reserve, at the line's discount
// rate, is pv_outgo_less_premiums: per policy and per group.
func TestHeadlinePVsHoldLoans(t *testing.T) {
	out := stressOutputs(t)
	loanLines := 0
	for _, line := range stressLines(t, out) {
		for _, file := range []string{"policy_summary.csv", "aggregate_summary.csv"} {
			tb := readOut(t, filepath.Join(out, line, file))
			for r := range tb.rows {
				if tb.num(r, "pv_new_loans") == 0 && tb.num(r, "pv_loan_netting") == 0 {
					continue
				}
				if file == "aggregate_summary.csv" {
					loanLines++
				}
				pv, res := tb.num(r, "pv_outgo_less_premiums"), tb.num(r, "opening_reserve")
				if d := pv - res; mathAbs(d) > 1e-5*max(1, mathAbs(res)) {
					t.Errorf("%s %s row %d: pv_outgo_less_premiums %.6f, opening pv_cash_flows reserve %.6f", line, file, r+1, pv, res)
				}
			}
		}
	}
	if loanLines == 0 {
		t.Fatal("no stress line has loans")
	}
}

// consoleStatement is the console income statement's rows in a run log, by
// name: each a value per year printed.
func consoleStatement(t *testing.T, log string) (names []string, rows map[string][]float64) {
	t.Helper()
	_, after, ok := strings.Cut(log, "\nIncome statement and balance sheet")
	if !ok {
		t.Fatal("no income statement in the log")
	}
	rows = map[string][]float64{}
	lines := strings.Split(after, "\n")[2:]
	for _, l := range lines {
		if strings.HasPrefix(l, "Balance sheet at") {
			break
		}
		name := strings.TrimSpace(l[:24])
		for _, f := range strings.Fields(l[24:]) {
			x, err := strconv.ParseFloat(f, 64)
			if err != nil {
				t.Fatalf("row %q: %v", l, err)
			}
			rows[name] = append(rows[name], x)
		}
		names = append(names, name)
	}
	return names, rows
}

// The console income statement adds up: its income lines to the total
// income, its benefits and expenses to their total, and the one less the
// other to the pre-tax income, with a line for every component (no Other
// income), under both loan treatments. The stress run's company total has
// every kind of line: reinsurance, participating business, riders,
// chargebacks, loans.
func TestConsoleStatementAddsUp(t *testing.T) {
	stressOutputs(t)
	var asset bytes.Buffer
	err := Run(context.Background(), Options{Projection: "../../testdata/stress/projection.yaml", Reserves: "../../testdata/reserves/reserves.yaml",
		Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "../../testdata/financials_loans_asset.yaml", Log: &asset})
	if err != nil {
		t.Fatal(err)
	}
	reinsured := reinsuredLog(t)
	for name, log := range map[string]string{"liability_offset": stressOnce.log.String(), "asset": asset.String(), "reinsured": reinsured} {
		names, rows := consoleStatement(t, log)
		wants := []string{"Rider claims", "Commission chargebacks", "Policyholder dividends", "Annuitization benefits", "Loan write-offs", "Increase in reserves"}
		if name == "reinsured" {
			wants = []string{"Ceded and YRT premiums", "Allowances", "Modco adjustment", "Ceded benefits"}
		}
		if _, ok := rows["Other income"]; ok {
			t.Errorf("%s: the statement needs an Other income line: %v", name, names)
		}
		for _, want := range wants {
			if _, ok := rows[want]; !ok {
				t.Errorf("%s: no %s line in %v", name, want, names)
			}
		}
		income, expense := true, false
		for y := range rows["Pre-tax income"] {
			var in, out float64
			for _, n := range names {
				switch n {
				case "Total income":
					income, expense = false, true
					if d := rows[n][y] - in; mathAbs(d) > 0.011*float64(len(names)) {
						t.Errorf("%s year %d: total income %.2f, its lines %.2f", name, y+1, rows[n][y], in)
					}
					continue
				case "Total benefits, expenses":
					expense = false
					if d := rows[n][y] - out; mathAbs(d) > 0.011*float64(len(names)) {
						t.Errorf("%s year %d: total benefits and expenses %.2f, their lines %.2f", name, y+1, rows[n][y], out)
					}
					continue
				case "Pre-tax income":
					if d := rows[n][y] - (in - out); mathAbs(d) > 0.011*float64(len(names)) {
						t.Errorf("%s year %d: pre-tax income %.2f, income less benefits and expenses %.2f", name, y+1, rows[n][y], in-out)
					}
					continue
				}
				if income {
					in += rows[n][y]
				} else if expense {
					out += rows[n][y]
				}
			}
			income = true
		}
		if name != "reinsured" && rows["Rider claims"][0] == 0 {
			t.Errorf("%s: no rider claims in the first year", name)
		}
	}
}

// reinsuredLog is the run log of the reinsurance fixtures' lines (treaties
// of every form, settlements, loans and riders ceded), 10 years.
func reinsuredLog(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	line := func(name, product, inforce, layout, basis, treaty string) string {
		return "  - {name: " + name + ", product: " + product + ", inforce: " + filepath.Join(td, inforce) + ", inforce_layout: " +
			filepath.Join(td, "inforce", layout) + ", assumptions: " + filepath.Join(td, basis) + ", reinsurance: " + filepath.Join(td, treaty) + "}\n"
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n" +
		line("preneed_re", "preneed", "modelpoints.csv", "actuarigo_standard.yaml", "liability_assumptions.yaml", "reinsurance_preneed.yaml") +
		line("fda_glwb_re", "fda", "modelpoints_fda_glwb.csv", "actuarigo_fda_glwb.yaml", "fda_glwb.yaml", "reinsurance_fda_glwb.yaml") +
		line("wl_loans_re", "whole_life", "modelpoints_wl_loans.csv", "actuarigo_loans.yaml", "wl_loans.yaml", "reinsurance_loans.yaml") +
		line("riders_term", "term", "modelpoints_riders_term.csv", "actuarigo_riders.yaml", "riders_term.yaml", "reinsurance_riders_term.yaml") +
		line("term_cb", "term", "modelpoints_term.csv", "actuarigo_standard.yaml", "chargebacks_term.yaml", "reinsurance_riders_term.yaml")
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	err = Run(context.Background(), Options{Projection: p, Reserves: filepath.Join(td, "reserves", "cash_value.yaml"),
		Nonforfeiture: filepath.Join(td, "nonforfeiture", "preneed_us_snfl.yaml"), Financials: filepath.Join(td, "financials.yaml"), Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	return log.String()
}

// The console summary's PV columns add up: the outgo columns (every one
// after PV prem, up to outgo-prem) less PV prem are outgo-prem, on every
// table of the log.
func TestConsoleSummaryAddsUp(t *testing.T) {
	stressOutputs(t)
	tables := 0
	for _, log := range []string{stressOnce.log.String(), reinsuredLog(t)} {
		var head []string
		for _, l := range strings.Split(log, "\n") {
			if strings.HasPrefix(l, "group ") || strings.HasPrefix(l, "scenario ") {
				head = strings.Split(strings.Join(strings.Fields(l), " "), " PV ")
				tables++
				continue
			}
			if head == nil {
				continue
			}
			f := strings.Fields(l)
			if len(f) < 6 || strings.HasPrefix(l, "(") {
				head = nil
				continue
			}
			// The columns from PV prem on: the PVs, then outgo-prem, reserve and cash value.
			nPV := len(head) - 1
			vals := f[len(f)-nPV-3:]
			num := func(s string) float64 { x, _ := strconv.ParseFloat(s, 64); return x }
			want, sum := num(vals[nPV]), -num(vals[0])
			for _, v := range vals[1:nPV] {
				sum += num(v)
			}
			if d := sum - want; mathAbs(d) > 0.005*float64(nPV+1) {
				t.Errorf("%q: the PV columns add to %.2f, outgo-prem %.2f", l, sum, want)
			}
		}
	}
	if tables < 40 {
		t.Fatalf("%d console summary tables", tables)
	}
}

// The account value rolls forward from the output files, per policy (the
// detail) and per group (aggregate_cashflows.csv), on every account value
// line of the stress run (UL, IUL, ULSG, ISWL, FDA, FIA; riders, loans,
// GLWBs, MVAs, deficits, grace, bonuses):
//
//	account_value_eom = account_value_bom + av_premiums − front_end_loads + premium_bonuses
//	    − av_deficit_repaid + interest_credited − coi_charges − policy_fees − per_1000_charges
//	    − me_fees − rider_fees − asset_fees − living_benefit_fees − arrears_fees
//	    − partial withdrawals − av_released_deaths − av_released_surrenders
//	    − av_released_maturities − annuitization_av − av_released_lapses + av_transfers
//	    + increased_face_cv_change (ISWL) + mcv_top_up (FDA, FIA)
//
// and the surrenders' account value is the cash value paid on full
// surrender plus surrender_charges less mva.
func TestAVRollForward(t *testing.T) {
	out := stressOutputs(t)
	files, months := checkAVRollForward(t, out, stressLines(t, out))
	if files < 50 || months < 5000 {
		t.Fatalf("checked %d files, %d months", files, months)
	}
	// With lapse_at_horizon the account value left at the horizon is
	// released on the surrender.
	lines := []string{"ul_ks1", "iul_ks", "iswl_ks1", "fia_b", "fda_a", "ulsg_d2"}
	if files, _ := checkAVRollForward(t, horizonOutputs(t, lines...), lines); files < len(lines) {
		t.Fatalf("checked %d files with lapse_at_horizon", files)
	}
}

// checkAVRollForward checks the account value roll-forward on the lines'
// cash flow files in out, returning the files and months it checked.
func checkAVRollForward(t *testing.T, out string, lines []string) (files, months int) {
	t.Helper()
	for _, line := range lines {
		paths, err := filepath.Glob(filepath.Join(out, line, "*_cashflows.csv"))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range paths {
			tb := readOut(t, p)
			if !tb.has("av_released_deaths") {
				continue
			}
			files++
			agg := strings.HasSuffix(p, "aggregate_cashflows.csv")
			withdrawals := "partial_withdrawals"
			if agg {
				withdrawals = "av_partial_withdrawals"
			}
			for r := range tb.rows {
				months++
				in := []string{"account_value_bom", "av_premiums", "premium_bonuses", "interest_credited", "av_transfers", "increased_face_cv_change", "mcv_top_up"}
				out := []string{"front_end_loads", "av_deficit_repaid", "coi_charges", "policy_fees", "per_1000_charges", "me_fees", "rider_fees",
					"asset_fees", "living_benefit_fees", "arrears_fees", withdrawals, "av_released_deaths", "av_released_surrenders",
					"av_released_maturities", "annuitization_av", "av_released_lapses"}
				want := 0.0
				for _, c := range in {
					want += tb.num(r, c)
				}
				for _, c := range out {
					want -= tb.num(r, c)
				}
				got := tb.num(r, "account_value_eom")
				if d := got - want; mathAbs(d) > 1e-5+1e-10*mathAbs(got) {
					t.Fatalf("%s %s row %d: account_value_eom %.6f, rolled forward %.6f (difference %.6g)", line, filepath.Base(p), r+1, got, want, d)
				}
			}
		}
	}
	return files, months
}

// horizonOutputs runs some stress bases with lapse_at_horizon (extending
// them), every policy's detail written, and returns the output folder.
func horizonOutputs(t *testing.T, lines ...string) string {
	t.Helper()
	stress, err := filepath.Abs("../../testdata/stress")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	proj, err := os.ReadFile(filepath.Join(stress, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	for _, l := range strings.Split(string(proj), "\n") {
		if strings.HasPrefix(l, "  - {name: ") {
			continue
		}
		l = strings.ReplaceAll(l, "../", filepath.Dir(stress)+"/")
		body.WriteString(l + "\n")
	}
	for _, l := range strings.Split(string(proj), "\n") {
		for _, name := range lines {
			if strings.HasPrefix(l, "  - {name: "+name+",") {
				basis := filepath.Join(dir, name+".yaml")
				if err := os.WriteFile(basis, []byte("extends: "+filepath.Join(stress, name+".yaml")+"\nlapse_at_horizon: true\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				l = strings.ReplaceAll(l, "../", filepath.Dir(stress)+"/")
				l = strings.Replace(l, "assumptions: "+name+".yaml", "assumptions: "+basis, 1)
				body.WriteString(l + "\n")
			}
		}
	}
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(body.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	err = Run(context.Background(), Options{Projection: p, Out: out, Reserves: "../../testdata/reserves/reserves.yaml",
		Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "none", Detail: "all", PolicySummary: true, Log: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The policies in force roll forward from the output files, per policy and
// per group, on every line of the stress run (with and without
// lapse_at_horizon) and of the new business fixture:
//
//	inforce_bom(t+1) = inforce_bom − deaths − lapses − expiries − maturity_count
//	    − ci_claimants − annuitizations + new_issues(t+1)
//	rpu_inforce_bom(t+1) = rpu_inforce_bom + rpu_elections − rpu_deaths − rpu_lapses − rpu_expiries
//
// A payout annuity's contracts (inforce_bom + certain_inforce_bom +
// refund_inforce_bom) roll forward on contracts_ended_on_death and expiries:
// its deaths are per life.
func TestInForceRollForward(t *testing.T) {
	out := stressOutputs(t)
	files, months := checkInForceRollForward(t, out, stressLines(t, out))
	if files < 300 || months < 30000 {
		t.Fatalf("checked %d files, %d months", files, months)
	}
	lines := []string{"term_a", "wl_a", "fx_wl_riders", "endowment_e2", "spia_a", "ul_ks1", "fia_b"}
	checkInForceRollForward(t, horizonOutputs(t, lines...), lines)

	nb := filepath.Join(t.TempDir(), "nb")
	td, _ := filepath.Abs("../../testdata")
	if err := Run(context.Background(), Options{Projection: filepath.Join(td, "projection_nb.yaml"), Out: nb, Reserves: filepath.Join(td, "reserves", "reserves.yaml"), Nonforfeiture: "none",
		Financials: "none", Log: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	nbLines := []string{"preneed", "preneed_nb", "term_re", "term_re_nb", "fda_3", "fda_3_nb"}
	if files, _ := checkInForceRollForward(t, nb, nbLines); files < len(nbLines) {
		t.Fatalf("checked %d new business files", files)
	}
}

// checkInForceRollForward checks the in-force roll-forward on the lines'
// cash flow files in out, returning the files and months it checked.
func checkInForceRollForward(t *testing.T, out string, lines []string) (files, months int) {
	t.Helper()
	for _, line := range lines {
		paths, err := filepath.Glob(filepath.Join(out, line, "*_cashflows.csv"))
		if err != nil {
			t.Fatal(err)
		}
		annuity := strings.HasPrefix(line, "spia")
		for _, p := range paths {
			tb := readOut(t, p)
			files++
			group := func(r int) string {
				if tb.has("group") {
					return tb.str(r, "group")
				}
				return ""
			}
			prev := map[string]int{}
			for r := range tb.rows {
				k := group(r)
				q, ok := prev[k]
				prev[k] = r
				if !ok {
					continue
				}
				months++
				inForce := func(r int) float64 {
					return tb.num(r, "inforce_bom") + tb.num(r, "certain_inforce_bom") + tb.num(r, "refund_inforce_bom")
				}
				deaths := tb.num(q, "deaths")
				if annuity {
					deaths = tb.num(q, "contracts_ended_on_death")
				}
				want := inForce(q) - deaths - tb.num(q, "lapses") - tb.num(q, "expiries") - tb.num(q, "maturity_count") - tb.num(q, "ci_claimants") -
					tb.num(q, "annuitizations") + tb.num(r, "new_issues")
				if d := inForce(r) - want; mathAbs(d) > 1e-5+1e-10*inForce(q) {
					t.Fatalf("%s %s %s month %s: in force %.8f, rolled forward %.8f (difference %.6g)", line, filepath.Base(p), k, tb.str(r, "month"), inForce(r), want, d)
				}
				rpu := tb.num(q, "rpu_inforce_bom") + tb.num(q, "rpu_elections") - tb.num(q, "rpu_deaths") - tb.num(q, "rpu_lapses") - tb.num(q, "rpu_expiries")
				if d := tb.num(r, "rpu_inforce_bom") - rpu; mathAbs(d) > 1e-5+1e-10*rpu {
					t.Fatalf("%s %s %s month %s: RPU in force %.8f, rolled forward %.8f (difference %.6g)", line, filepath.Base(p), k, tb.str(r, "month"), tb.num(r, "rpu_inforce_bom"), rpu, d)
				}
			}
		}
	}
	return files, months
}

// Once a policy has gone (no policy in force on any status at the start of
// a month, below 1e-9, after some were), its per-policy columns are 0 and
// stay 0, and no guarantee cost or deficit is recorded; first_zero_av_month
// is a month with a policy in force (UL KS1's old, rich policies run their
// account value out within their life). On every stress line.
func TestAfterPolicyGone(t *testing.T) {
	out := stressOutputs(t)
	perPolicy := []string{"face", "rop_amount", "death_benefit_per_policy", "cash_value_per_policy_eom", "cash_value_per_policy_at_timing", "net_amount_at_risk", "corridor_binding",
		"wx_monthly", "commission_base_per_policy", "pua_cash_value_per_policy_eom", "av_exhausted", "guarantee_cost", "guarantee_deficit"}
	gone := 0
	for _, line := range stressLines(t, out) {
		paths, _ := filepath.Glob(filepath.Join(out, line, "*_cashflows.csv"))
		sum := readOut(t, filepath.Join(out, line, "policy_summary.csv"))
		firstZero := map[string]int{}
		if sum.has("first_zero_av_month") {
			for r := range sum.rows {
				if m, _ := strconv.Atoi(sum.str(r, "first_zero_av_month")); m > 0 {
					firstZero[sum.str(r, "id")] = m
				}
			}
		}
		for _, p := range paths {
			if strings.HasSuffix(p, "aggregate_cashflows.csv") {
				continue
			}
			tb := readOut(t, p)
			var cols []string
			for c := range tb.head {
				if slices.Contains(perPolicy, c) || strings.HasPrefix(c, "sg_") && strings.HasSuffix(c, "_pass") || strings.HasPrefix(c, "shadow_") && strings.HasSuffix(c, "_value_at_timing") {
					cols = append(cols, c)
				}
			}
			inForce := func(r int) float64 {
				n := 0.0
				for _, c := range []string{"inforce_bom", "rpu_inforce_bom", "certain_inforce_bom", "refund_inforce_bom", "residual_inforce_bom", "eti_in_force"} {
					n += tb.num(r, c)
				}
				return n
			}
			id := strings.TrimSuffix(filepath.Base(p), "_cashflows.csv")
			if m := firstZero[id]; m > 0 && inForce(m-1) < 1e-9 {
				t.Errorf("%s %s: first_zero_av_month %d, with no policy in force", line, id, m)
			}
			seen, from := false, -1
			for r := range tb.rows {
				if n := inForce(r); n >= 1e-9 {
					seen = true
				} else if seen {
					from = r
					break
				}
			}
			if from < 0 {
				continue
			}
			gone++
			for r := from; r < len(tb.rows); r++ {
				for _, c := range cols {
					if v := tb.str(r, c); tb.num(r, c) != 0 || strings.HasPrefix(v, "-") {
						t.Fatalf("%s %s month %d: %s = %s after the policy has gone (month %d)", line, id, r+1, c, v, from+1)
					}
				}
				if h := tb.head["holding_guarantee"]; tb.has("holding_guarantee") && tb.rows[r][h] != "" {
					t.Fatalf("%s %s month %d: holding_guarantee %q after the policy has gone", line, id, r+1, tb.rows[r][h])
				}
			}
		}
	}
	if gone < 20 {
		t.Fatalf("only %d stress policies go within the projection", gone)
	}
}
