package runner

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// itemSourceRun is one named item's number given from a table, an in-force
// column or rules (source), and how a policy's value of it is typed.
type itemSourceRun struct {
	name   string
	line   string // the projection's line, its files named relative to testdata
	file   string // the file the number is in
	old    string // the text the source or a typed value replaces
	source string // the number from a table, a column or rules
	// typed is the text giving the number value v for every policy.
	typed func(v string) string
	// valueOf is a policy's value of the number, from its in-force row.
	valueOf func(row map[string]string) string
	extra   map[string]string // further files (a table)
}

// The run uses the source chosen on a named item's page (walk findings 46,
// 48, 50, 57, 105, 109, 117): for one number of each kind of named item
// (commission, expense, rider, lifetime income rider, treaty, index
// strategy, fixed strategy), the projection with the number from a table,
// an in-force column or rules equals, policy by policy, the projection
// with each policy's value typed in. The treaty is finding 48's: the share
// of a band, from a column, and its ceded amounts are logged.
func TestItemSourcesRunAsTyped(t *testing.T) {
	root := copyTree(t)
	td := filepath.Join(root, "testdata")
	// The in-force copies with the source columns: src_rate (0.01 to 0.04
	// by row) and src_year (2 to 4 by row), declared as attributes.
	addColumns(t, td, "modelpoints_endowment.csv", "is_endowment.csv", "inforce/actuarigo_standard.yaml", "inforce/is_endowment.yaml")
	addColumns(t, td, "modelpoints.csv", "is_preneed.csv", "inforce/actuarigo_standard.yaml", "inforce/is_preneed.yaml")
	addColumns(t, td, "modelpoints_fia.csv", "is_fia.csv", "inforce/actuarigo_fia.yaml", "inforce/is_fia.yaml")
	addColumns(t, td, "modelpoints_riders_preneed.csv", "is_riders_preneed.csv", "inforce/actuarigo_riders.yaml", "inforce/is_riders.yaml")
	bySex := func(f, m string) func(map[string]string) string {
		return func(r map[string]string) string {
			if r["sex"] == "F" {
				return f
			}
			return m
		}
	}
	column := func(c string) func(map[string]string) string { return func(r map[string]string) string { return r[c] } }
	endowment := "{name: endowment, product: endowment, inforce: is_endowment.csv, inforce_layout: inforce/is_endowment.yaml, assumptions: %s, reserve_method: pv_cash_flows}"
	preneed := "{name: rpre, product: preneed, inforce: is_riders_preneed.csv, inforce_layout: inforce/is_riders.yaml, assumptions: %s, reserve_method: pv_cash_flows}"
	treaty := "{name: pre, product: preneed, inforce: is_preneed.csv, inforce_layout: inforce/is_preneed.yaml, assumptions: liability_assumptions.yaml, reinsurance: %s, reserve_method: pv_cash_flows}"
	fia := "{name: fia, product: fia, inforce: is_fia.csv, inforce_layout: inforce/is_fia.yaml, assumptions: %s, reserve_method: pv_cash_flows}"
	const firstYear = "      rate:\n        - {plan: ESP10, value: 0.04}\n        - {value: 0.40}\n      to_policy_year: 1\n"
	const fixedFloor = "      declared_rate_by_policy_year: [0.030, 0.0275, 0.025]\n      floor: 0.01\n"
	const capPart = "      cap_by_policy_year: [0.08, 0.07, 0.06]\n      participation: 1.0\n"
	// The band from 100 to 500, below the YRT treaty's retention, in place
	// of the coinsurance of plan MP5.
	const band = "  - name: coins_mp5_50\n    form: coinsurance\n    quota_share:\n      - {plan: MP5, value: 0.50}\n      - {value: 0.00}\n    allowance_pct_of_premium_by_policy_year: [0.60, 0.10]\n"
	cases := []itemSourceRun{
		{name: "commission start year by rules", line: endowment, file: "liability_assumptions_endowment.yaml", old: firstYear,
			source: "      rate: 0.15\n      from_policy_year: [{sex: female, value: 7}, {value: 9}]\n      to_policy_year: 12\n",
			typed: func(v string) string {
				return "      rate: 0.15\n      from_policy_year: " + v + "\n      to_policy_year: 12\n"
			}, valueOf: bySex("7", "9")},
		{name: "commission end year from a column", line: endowment, file: "liability_assumptions_endowment.yaml", old: firstYear,
			source: "      rate: 0.15\n      to_policy_year: {from_inforce: src_year}\n",
			typed:  func(v string) string { return "      rate: 0.15\n      to_policy_year: " + v + "\n" }, valueOf: column("src_year")},
		{name: "expense rate from a table", line: endowment, file: "liability_assumptions_endowment.yaml", old: "      rate: 60.00\n",
			source: "      rate: {from_table: is_expense_by_sex.csv}\n", extra: map[string]string{"is_expense_by_sex.csv": "sex,value\nM,50\nF,70\n"},
			typed: func(v string) string { return "      rate: " + v + "\n" }, valueOf: bySex("70", "50")},
		{name: "rider commission from a column", line: preneed, file: "riders_preneed.yaml", old: "    commission_pct_of_premium: 0.10\n",
			source: "    commission_pct_of_premium: {from_inforce: src_rate}\n",
			typed:  func(v string) string { return "    commission_pct_of_premium: " + v + "\n" }, valueOf: column("src_rate")},
		{name: "income rider fee by rules", line: fia, file: "fia_glwb.yaml", old: "      fee_pct: 0.0095\n",
			source: "      fee_pct: [{sex: female, value: 0.012}, {value: 0.008}]\n",
			typed:  func(v string) string { return "      fee_pct: " + v + "\n" }, valueOf: bySex("0.012", "0.008")},
		{name: "treaty band share from a column", line: treaty, file: "reinsurance_preneed.yaml", old: band,
			source: "  - name: band_share\n    form: coinsurance\n    quota_share: {from_inforce: src_rate}\n    excess_of_retention: 100\n    layer_limit: 500\n    allowance_pct_of_premium_by_policy_year: []\n",
			typed: func(v string) string {
				return "  - name: band_share\n    form: coinsurance\n    quota_share: " + v + "\n    excess_of_retention: 100\n    layer_limit: 500\n    allowance_pct_of_premium_by_policy_year: []\n"
			}, valueOf: column("src_rate")},
		{name: "treaty recapture year by rules", line: treaty, file: "reinsurance_preneed.yaml", old: band,
			source: band + "    recapture_after_policy_year: [{sex: female, value: 3}, {value: 5}]\n",
			typed:  func(v string) string { return band + "    recapture_after_policy_year: " + v + "\n" }, valueOf: bySex("3", "5")},
		{name: "treaty recapture year from a column", line: treaty, file: "reinsurance_preneed.yaml", old: band,
			source: band + "    recapture_after_policy_year: {from_inforce: src_year}\n",
			typed:  func(v string) string { return band + "    recapture_after_policy_year: " + v + "\n" }, valueOf: column("src_year")},
		{name: "index strategy participation from a table", line: fia, file: "liability_assumptions_fia.yaml", old: capPart,
			source: "      cap_by_policy_year: [0.08, 0.07, 0.06]\n      participation: {from_table: is_participation_by_sex.csv}\n", extra: map[string]string{"is_participation_by_sex.csv": "sex,value\nM,0.8\nF,0.9\n"},
			typed: func(v string) string {
				return "      cap_by_policy_year: [0.08, 0.07, 0.06]\n      participation: " + v + "\n"
			}, valueOf: bySex("0.9", "0.8")},
		{name: "fixed strategy floor from a column", line: fia, file: "liability_assumptions_fia.yaml", old: fixedFloor,
			source: "      declared_rate_by_policy_year: [0.030, 0.0275, 0.025]\n      floor: {from_inforce: src_rate}\n",
			typed: func(v string) string {
				return "      declared_rate_by_policy_year: [0.030, 0.0275, 0.025]\n      floor: " + v + "\n"
			}, valueOf: column("src_rate")},
	}
	csvOf := map[string]string{endowment: "is_endowment.csv", preneed: "is_riders_preneed.csv", treaty: "is_preneed.csv", fia: "is_fia.csv"}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(td, c.file))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), c.old) {
				t.Fatalf("%s has no %q", c.file, c.old)
			}
			for name, body := range c.extra {
				writeTo(t, filepath.Join(td, name), body)
			}
			// write is the case's file with the number's text, its run.
			run := func(tag, text string) string {
				own := fmt.Sprintf("is_%d_%s_%s", i, tag, c.file)
				body := strings.Replace(string(raw), c.old, text, 1)
				// A file extending another names it relative to itself.
				writeTo(t, filepath.Join(td, own), body)
				proj := filepath.Join(td, fmt.Sprintf("is_%d_%s.yaml", i, tag))
				writeTo(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nscenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\nlines_of_business:\n  - "+fmt.Sprintf(c.line, own)+"\n")
				out := filepath.Join(root, "out", fmt.Sprintf("%d_%s", i, tag))
				if err := Run(context.Background(), Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", PolicySummary: true, Workers: 2, Batch: 100}); err != nil {
					t.Fatalf("%s: %v", tag, err)
				}
				return out
			}
			rows := readRows(t, filepath.Join(td, csvOf[c.line]))
			src := run("source", c.source)
			lineDir := func(out string) string {
				ds, _ := os.ReadDir(out)
				for _, d := range ds {
					if d.IsDir() {
						return filepath.Join(out, d.Name())
					}
				}
				t.Fatalf("no line folder in %s", out)
				return ""
			}
			byValue := map[string][]string{}
			for _, r := range rows {
				byValue[c.valueOf(r)] = append(byValue[c.valueOf(r)], r["id"])
			}
			if len(byValue) < 2 {
				t.Fatalf("every policy has one value %v: not a number by policy", byValue)
			}
			values := make([]string, 0, len(byValue))
			for v := range byValue {
				values = append(values, v)
			}
			slices.Sort(values)
			moved := false
			for _, v := range values {
				typed := run("typed_"+v, c.typed(v))
				for _, id := range byValue[v] {
					a, err1 := os.ReadFile(filepath.Join(lineDir(src), id+"_cashflows.csv"))
					b, err2 := os.ReadFile(filepath.Join(lineDir(typed), id+"_cashflows.csv"))
					if err1 != nil || err2 != nil {
						t.Fatalf("%s: %v %v", id, err1, err2)
					}
					if !bytes.Equal(a, b) {
						t.Errorf("%s (value %s): the projection from the source differs from the value typed", id, v)
					}
					if ra, rb := policySummaryRow(t, lineDir(src), id), policySummaryRow(t, lineDir(typed), id); ra != rb {
						t.Errorf("%s (value %s): its policy summary from the source differs from the value typed:\n%s\n%s", id, v, ra, rb)
					}
				}
				// The number matters: another value's policies project
				// otherwise with this one typed.
				for _, w := range values {
					if w == v {
						continue
					}
					for _, id := range byValue[w] {
						a, _ := os.ReadFile(filepath.Join(lineDir(src), id+"_cashflows.csv"))
						b, _ := os.ReadFile(filepath.Join(lineDir(typed), id+"_cashflows.csv"))
						if !bytes.Equal(a, b) {
							moved = true
						}
					}
				}
			}
			if !moved {
				t.Errorf("no policy's projection depends on the number: the case shows nothing")
			}
			if strings.Contains(c.name, "band share") {
				logCeded(t, lineDir(src), "band_share", rows)
			}
			t.Logf("%d policies, values %v: each policy's projection equal to its value typed", len(rows), values)
		})
	}
}

// logCeded logs each policy's amounts ceded under treaty (its ceded
// premiums and death benefits over the projection, and its ceded net
// amount at risk in month 1), and fails when nothing is ceded.
func logCeded(t *testing.T, dir, treaty string, rows []map[string]string) {
	t.Helper()
	var total float64
	for _, r := range rows {
		recs := readRows(t, filepath.Join(dir, r["id"]+"_cashflows.csv"))
		var prem, death float64
		for _, m := range recs {
			p, _ := strconv.ParseFloat(m[treaty+"_ceded_premiums"], 64)
			d, _ := strconv.ParseFloat(m[treaty+"_ceded_death_benefits"], 64)
			prem, death = prem+p, death+d
		}
		nar := recs[0][treaty+"_ceded_nar_bom"]
		t.Logf("%s (share %s): ceded premiums %.4f, ceded death benefits %.4f, ceded NAR month 1 %s", r["id"], r["src_rate"], prem, death, nar)
		total += prem + death
	}
	if total == 0 {
		t.Error("the band share cedes nothing")
	}
}

// addColumns writes the in-force copy dst of src with src_rate (0.01 to
// 0.04) and src_year (2 to 4) by row, and the layout copy dstLayout of
// layout declaring them as attributes.
func addColumns(t *testing.T, td, src, dst, layout, dstLayout string) {
	t.Helper()
	f, err := os.Open(filepath.Join(td, src))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		if i == 0 {
			rows[i] = append(rows[i], "src_rate", "src_year")
			continue
		}
		rows[i] = append(rows[i], fmt.Sprintf("0.0%d", 1+i%4), strconv.Itoa(2+i%3))
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.WriteAll(rows)
	writeTo(t, filepath.Join(td, dst), b.String())
	raw, err := os.ReadFile(filepath.Join(td, layout))
	if err != nil {
		t.Fatal(err)
	}
	decl := "  src_rate: {column: src_rate}\n  src_year: {column: src_year}\n"
	text := string(raw)
	if strings.Contains(text, "\nattributes:\n") {
		text = strings.Replace(text, "\nattributes:\n", "\nattributes:\n"+decl, 1)
	} else {
		text = strings.Replace(text, "\nfields:\n", "\nattributes:\n"+decl+"\nfields:\n", 1)
	}
	writeTo(t, filepath.Join(td, dstLayout), text)
}

// readRows reads a CSV file as maps by header.
func readRows(t *testing.T, path string) []map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	out := make([]map[string]string, 0, len(recs))
	for _, r := range recs[1:] {
		m := map[string]string{}
		for j, h := range recs[0] {
			if j < len(r) {
				m[h] = r[j]
			}
		}
		out = append(out, m)
	}
	return out
}

func writeTo(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// policySummaryRow is a policy's row of a line's policy_summary.csv, as text.
func policySummaryRow(t *testing.T, dir, id string) string {
	t.Helper()
	for _, r := range readRows(t, filepath.Join(dir, "policy_summary.csv")) {
		if r["id"] == id {
			keys := make([]string, 0, len(r))
			for k := range r {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			var b strings.Builder
			for _, k := range keys {
				b.WriteString(k + "=" + r[k] + ";")
			}
			return b.String()
		}
	}
	t.Fatalf("no policy %s in %s's policy summary", id, dir)
	return ""
}
