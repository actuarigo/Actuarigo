package gui

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// The three kinds of line (in-force, linked new-sales, new-sales-only)
// open and save through the document API with no edit as the same bytes,
// and read as written (readProjection) or with a linked line's inherited
// keys filled in (projectionLines).
func TestNewSalesLinesRoundTrip(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "projection_three_kinds.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n\nlines_of_business:\n" +
		"  - name: fda\n    product: fda\n    inforce: modelpoints_fda.csv\n    inforce_layout: inforce/actuarigo_fda.yaml\n    assumptions: liability_assumptions_fda.yaml\n" +
		"  - name: fda_new_sales\n    new_sales_of: fda\n    new_business: nb_fda.yaml\n" +
		"  - name: spda_2028\n    product: fda\n    new_business: nb_fda.yaml\n    assumptions: liability_assumptions_fda.yaml\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	d := apiGetDoc(t, s, docProjection, p, "")
	if out := apiSaveDoc(t, s, reqFrom(d, "")); out["saved"] != true || out["ok"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if after, _ := os.ReadFile(p); !bytes.Equal(after, []byte(body)) {
		t.Errorf("open and save changed the file:\n%s", firstDiff([]byte(body), after))
	}
	pf, err := readProjection(p)
	if err != nil || len(pf.Lines) != 3 || pf.Lines[1].NewSalesOf != "fda" || pf.Lines[1].Product != "" || pf.Lines[2].Inforce != "" {
		t.Fatalf("as written: %+v %v", pf.Lines, err)
	}
	lines, err := projectionLines(p)
	if err != nil || lines[1].Product != "fda" || lines[1].Assumptions != "liability_assumptions_fda.yaml" || lines[1].InforceLayout != "inforce/actuarigo_fda.yaml" ||
		!lines[1].salesOnly() || !lines[2].salesOnly() || lines[0].salesOnly() {
		t.Fatalf("resolved: %+v %v", lines, err)
	}
	if text, err := planSummary(disk, filepath.Join(td, "nb_fda.yaml")); err != nil || text != "$5m a month from Feb 2026, then more" {
		t.Errorf("plan summary %q %v", text, err)
	}
	if !strings.HasPrefix(planCount(1.5e9), "1.5bn") || planCount(2400) != "2400" {
		t.Errorf("planCount %s %s", planCount(1.5e9), planCount(2400))
	}
}

// recentServer is a server on a copy of testdata/ whose projection's term
// line reads modelpoints_term_recent.csv (36 records, one a month from Nov
// 2023 to Oct 2026), valued 2026-10-31.
func recentServer(t *testing.T) (*Server, string) {
	t.Helper()
	td := copyTree(t)
	// The scenario file the FDA plans checked on it read (the FDA fixture's).
	proj := "valuation_date: 2026-10-31\nhorizon_years: 10\ntime_step: monthly\nscenarios: {interest: interest_scenarios.yaml}\nlines_of_business:\n" +
		"  - {name: term, product: term, inforce: modelpoints_term_recent.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml}\n"
	os.WriteFile(filepath.Join(td, "recent_projection.yaml"), []byte(proj), 0o644)
	run := filepath.Join(td, "recent_run.yaml")
	os.WriteFile(run, []byte("projection: recent_projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644)
	s := &Server{}
	s.prefs.RunFile = run
	return s, td
}

// recentRows are the fixture's records as the test reads them.
type recentRow struct {
	plan, sex, smoker string
	age               int
	issue             time.Time
	face, count, prem float64
	cover             string
}

func recentRows(t *testing.T, td string) []recentRow {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(td, "modelpoints_term_recent.csv"))
	var out []recentRow
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		c := strings.Split(l, ",")
		age, _ := strconv.Atoi(c[3])
		d, _ := time.Parse("2006-01-02", c[4])
		face, _ := strconv.ParseFloat(c[5], 64)
		n, _ := strconv.ParseFloat(c[7], 64)
		p, _ := strconv.ParseFloat(c[10], 64)
		out = append(out, recentRow{plan: c[1], sex: c[2], smoker: c[19], age: age, issue: d, face: face, count: n, prem: p, cover: c[16]})
	}
	return out
}

// GET /api/newsales/recent: the 24-month window's count; the groups'
// shares in premium, face and policies; the policy-weighted average age and
// the most common values; the cells written load as a plan's and their
// weights are the shares.
func TestRecentIssues(t *testing.T) {
	s, td := recentServer(t)
	rows := recentRows(t, td)
	get := func(q string) map[string]any {
		rec := httptest.NewRecorder()
		handle(s.recentIssues)(rec, httptest.NewRequest("GET", "/api/newsales/recent?"+q, nil))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		return out
	}
	// The 24 months before the valuation date: Nov 2024 – Oct 2026.
	cut := time.Date(2024, 11, 1, 0, 0, 0, 0, time.UTC)
	var in []recentRow
	for _, r := range rows {
		if !r.issue.Before(cut) {
			in = append(in, r)
		}
	}
	for _, size := range []string{"policies", "annual_premium", "face"} {
		r := get("line=term&months=24&group=plan_code&size=" + size)
		if r["has_recent"] != true || int(r["records"].(float64)) != len(in) || len(in) != 24 || r["first"] != "2024-11" || r["last"] != "2026-10" {
			t.Fatalf("%s: %v records from %v to %v (want %d)", size, r["records"], r["first"], r["last"], len(in))
		}
		want := map[string]float64{}
		total := 0.0
		for _, x := range in {
			v := x.count
			switch size {
			case "annual_premium":
				v = x.prem * x.count
			case "face":
				v = x.face * x.count
			}
			want[x.plan] += v
			total += v
		}
		for _, g := range r["groups"].([]any) {
			g := g.(map[string]any)
			plan := g["values"].(map[string]any)["plan_code"].(string)
			if got := g["share"].(float64); math.Abs(got-want[plan]/total) > 1e-12 {
				t.Errorf("%s %s: share %v, want %v", size, plan, got, want[plan]/total)
			}
		}
	}
	// Any time: every record; 12 months: the last 12.
	if r := get("line=term&months=0"); int(r["records"].(float64)) != 36 {
		t.Errorf("any time: %v records", r["records"])
	}
	if r := get("line=term&months=12"); int(r["records"].(float64)) != 12 {
		t.Errorf("12 months: %v records", r["records"])
	}
	if r := get("line=term&from=2025-01&to=2025-03"); int(r["records"].(float64)) != 3 {
		t.Errorf("between: %v records", r["records"])
	}
	// Grouped by plan, sex and issue age in 10s, in premium: each row's
	// age is the group's policy-weighted average, its smoker status the
	// most common by policies.
	r := get("line=term&months=24&group=plan_code,sex,issue_age:10&size=annual_premium")
	cols := r["columns"].([]any)
	col := func(name string) int {
		for i, c := range cols {
			if c == name {
				return i
			}
		}
		t.Fatalf("no column %s in %v", name, cols)
		return -1
	}
	groups := r["groups"].([]any)
	for i, row := range r["rows"].([]any) {
		row := row.([]any)
		band := groups[i].(map[string]any)["values"].(map[string]any)["issue_age"].(string)
		low, _ := strconv.Atoi(strings.Split(band, "-")[0])
		ages, n := 0.0, 0.0
		covers := map[string]float64{}
		for _, x := range in {
			if x.plan == row[col("plan_code")] && x.sex == row[col("sex")] && x.age/10*10 == low {
				ages += float64(x.age) * x.count
				n += x.count
				covers[x.cover] += x.count
			}
		}
		if want := strconv.Itoa(int(math.Round(ages / n))); row[col("issue_age")] != want {
			t.Errorf("row %d (%s): issue age %v, want %s", i+1, band, row[col("issue_age")], want)
		}
		// coverage_years (one of the fields term needs): the most common.
		if len(covers) != 1 || covers[row[col("coverage_years")].(string)] == 0 {
			t.Errorf("row %d: coverage_years %v, policies by coverage %v", i+1, row[col("coverage_years")], covers)
		}
	}
	// The cells file Use this mix writes loads as a plan's cells, and its
	// weights are the groups' shares.
	var b strings.Builder
	for i, c := range cols {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(c.(string))
	}
	b.WriteString("\n")
	for _, row := range r["rows"].([]any) {
		for i, v := range row.([]any) {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(v.(string))
		}
		b.WriteString("\n")
	}
	os.WriteFile(filepath.Join(td, "sales_term_cells.csv"), []byte(b.String()), 0o644)
	plan := filepath.Join(td, "sales_term.yaml")
	os.WriteFile(plan, []byte("cells: sales_term_cells.csv\ncells_layout: builtin:standard\nissues: [{from: 2026-11, to: 2027-10, policies_per_year: 1000000}]\nsize: annual_premium\n"), 0o644)
	basis, err := assumptions.LoadBasis(filepath.Join(td, "liability_assumptions_term.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := runner.LoadPlan(plan, nil, projection.ProductTerm, basis)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Cells) != len(groups) {
		t.Fatalf("%d cells, %d groups", len(p.Cells), len(groups))
	}
	for i, c := range p.Cells {
		if share := groups[i].(map[string]any)["share"].(float64); c.Weight != share {
			t.Errorf("cell %d: weight %v, share %v", i+1, c.Weight, share)
		}
	}
}

// planValues are a plan as the steps send it: the mix as YAML text, so its
// maps keep their order.
func planValues() map[string]any {
	return map[string]any{
		"size":             "annual_premium",
		"issues":           []any{map[string]any{"from": "2026-11", "to": "2031-12", "policies_per_year": 50000000.0, "growth_per_year": 0.05}},
		"mix.every_policy": map[string]any{"$text": "premium_mode: single\npay_years: 1"},
		"mix.splits": map[string]any{"$text": "plan_code: {\"SPDA7\": 0.7, \"SPDA5\": 0.3}\nsex: {\"M\": 0.55, \"F\": 0.45}\n" +
			"issue_age: {\"60-64\": 0.5, \"65-69\": 0.3, \"55-59\": 0.2}\nmodal_premium: {\"50000\": 0.6, \"100000\": 0.4}"},
		"mix.only": map[string]any{"$text": "- {when: {\"plan_code\": \"SPDA5\"}, \"issue_age\": [\"60-64\", \"65-69\"]}"},
	}
}

// A plan saved from the steps (/api/doc, kind plan) reads back with its
// splits and values in the order sent; /api/newsales/plan gives them so.
func TestPlanSavedFromSteps(t *testing.T) {
	s, td := recentServer(t)
	path := filepath.Join(td, "sales_fda_new_sales.yaml")
	out := apiSaveDoc(t, s, docReq{Kind: docPlan, Path: path, Values: planValues()})
	if out["saved"] != true || out["ok"] != true {
		raw, _ := os.ReadFile(path)
		t.Fatalf("not saved: %v\n%s", out["errors"], raw)
	}
	parts, err := runner.ReadPlanParts(path)
	if err != nil {
		t.Fatal(err)
	}
	m := parts.Mix
	if m == nil || len(m.Splits) != 4 || m.Splits[0].Field != "plan_code" || m.Splits[2].Values[2] != "55-59" || m.Splits[3].Values[0] != "50000" ||
		m.EveryPolicy[0][0] != "premium_mode" || len(m.Only) != 1 || m.Only[0].Field != "issue_age" || parts.Issues[0].From != "2026-11" {
		raw, _ := os.ReadFile(path)
		t.Fatalf("read back %+v\n%s", m, raw)
	}
	b, _ := assumptions.LoadBasis(filepath.Join(td, "liability_assumptions_fda.yaml"))
	p, err := runner.LoadPlan(path, nil, projection.ProductFDA, b)
	if err != nil || len(p.Cells) != 20 {
		t.Fatalf("%v", err)
	}
	// Saved again with no change, the file is the same bytes.
	before, _ := os.ReadFile(path)
	d := apiGetDoc(t, s, docPlan, path, "")
	apiSaveDoc(t, s, reqFrom(d, ""))
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Errorf("open and save changed the plan:\n%s", firstDiff(before, after))
	}
}

// POST /api/newsales/check: a plan not yet written through the engine's
// checks, with what each of its own years issues; nothing is written in
// the model.
func TestSalesCheck(t *testing.T) {
	s, td := recentServer(t)
	before, _ := os.ReadDir(td)
	check := func(req salesCheckReq) salesCheckResp {
		body, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		handle(s.salesCheck)(rec, httptest.NewRequest("POST", "/api/newsales/check", bytes.NewReader(body)))
		var out salesCheckResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		return out
	}
	v := planValues()
	v["issues"] = []any{map[string]any{"from": "2026-09", "to": "2027-12", "policies_per_year": 1200000.0}}
	r := check(salesCheckReq{Line: "fda_new_sales", Product: projection.ProductFDA, Assumptions: "liability_assumptions_fda.yaml", Values: v})
	// Laid on the plan's own 16 months (no projection's date or horizon is
	// read, PJ1a §5): year 1, then months 13 to 16; nothing left out.
	if !r.OK || r.Cells != 20 || len(r.Years) != 2 || r.Years[0].Label != "Year 1" || math.Abs(r.Years[0].Amount-1200000) > 1e-6 ||
		r.Years[1].Label != "Months 13–16" || math.Abs(r.Years[1].Amount-400000) > 1e-6 || r.Years[1].Months != 4 {
		t.Fatalf("%+v", r)
	}
	if len(r.Warnings) != 0 {
		t.Errorf("warnings %q", r.Warnings)
	}
	if r.Years[1].Policies <= 0 {
		t.Errorf("%+v", r)
	}
	// A cells table, and an error in it.
	v = map[string]any{"cells": "sales_x_cells.csv", "cells_layout": "builtin:standard", "issues": []any{map[string]any{"from": "2026-11", "to": "2027-10", "policies_per_month": 10.0}}}
	cells := "plan_code,sex,issue_age,premium_mode,pay_years,modal_premium,weight\nSPDA7,M,60,single,1,100000,0.5\nSPDA7,Q,60,single,1,100000,0.5\n"
	r = check(salesCheckReq{Product: projection.ProductFDA, Assumptions: "liability_assumptions_fda.yaml", Values: v, Cells: cells})
	if r.OK || len(r.Errors) == 0 || !strings.Contains(strings.Join(r.Errors, " "), "cells line 3") {
		t.Errorf("bad cell: %+v", r)
	}
	if after, _ := os.ReadDir(td); len(after) != len(before) {
		t.Errorf("the check wrote in the model: %d entries, was %d", len(after), len(before))
	}
}

// A canceled provisional sale can remove only the new files it made.
// A lost response is retryable. A changed file or persisted link prevents
// removal of the entire set, including its cells.
func TestProvisionalSalesCancellation(t *testing.T) {
	for _, mode := range []string{"cancel", "changed", "replaced", "linked", "shared cells", "confirmed", "occupied", "early cancel"} {
		t.Run(mode, func(t *testing.T) {
			s, td := recentServer(t)
			plan := filepath.Join(td, "sales_term_nb.yaml")
			cells := filepath.Join(td, "sales_term_nb_cells.csv")
			asm := filepath.Join(td, "liability_assumptions_term_nb.yaml")
			req := salesSaveReq{Line: "term_nb", Path: plan, Provisional: true, Create: &productsReq{Parent: "term"}, Cells: auditCells, Values: map[string]any{"cells_layout": "builtin:standard", "issues": []any{map[string]any{"from": "2027-01", "to": "2027-12", "policies_per_month": 10}}}}
			if mode != "confirmed" {
				req.RequestID = "sale-0123456789abcdef0123456789abcdef"
			}
			if mode == "occupied" || mode == "early cancel" {
				if mode == "occupied" {
					salesAuditFile(t, plan, "unrelated")
				} else if got := auditSaveSales(t, s, salesSaveReq{Cancel: req.RequestID}); got["ok"] != true {
					t.Fatal(got)
				}
				if got := auditSaveSales(t, s, req); got["ok"] != false {
					t.Fatalf("unexpected creation: %v", got)
				}
				if got := auditSaveSales(t, s, salesSaveReq{Cancel: req.RequestID}); got["ok"] != true {
					t.Fatal(got)
				}
				if mode == "occupied" && read(t, plan) != "unrelated" || mode == "early cancel" && s.files().Exists(plan) || s.files().Exists(cells) || s.files().Exists(asm) {
					t.Fatal("failed creation changed files")
				}
				return
			}
			out := auditSaveSales(t, s, req)
			receipt, _ := out["receipt"].(string)
			if receipt == "" || req.RequestID != "" && receipt != req.RequestID {
				t.Fatalf("no receipt: %v", out)
			}
			before := map[string]string{plan: read(t, plan), cells: read(t, cells), asm: read(t, asm)}
			switch mode {
			case "replaced":
				if err := os.Rename(plan, plan+".original"); err != nil {
					t.Fatal(err)
				}
				salesAuditFile(t, plan, before[plan])
			case "changed":
				before[cells] += "outside edit\n"
				salesAuditFile(t, cells, before[cells])
			case "shared cells":
				salesAuditFile(t, filepath.Join(td, "another.yaml"), before[plan])
				p := s.modelPath()
				salesAuditFile(t, p, read(t, p)+"  - {name: another, new_sales_of: term, new_business: another.yaml}\n")
			case "linked":
				p := s.modelPath()
				salesAuditFile(t, p, read(t, p)+"  - {name: term_nb, new_sales_of: term, new_business: sales_term_nb.yaml, assumptions: liability_assumptions_term_nb.yaml}\n")
			case "confirmed":
				if got := auditSaveSales(t, s, salesSaveReq{Confirm: receipt}); got["ok"] != true {
					t.Fatal(got)
				}
			}
			for range 2 {
				got := auditSaveSales(t, s, salesSaveReq{Cancel: receipt})
				if got["ok"] != (mode == "cancel" || mode == "confirmed") {
					t.Fatalf("cancel: %v", got)
				}
			}
			for path, original := range before {
				if mode == "cancel" {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Errorf("after cancellation %s: %v", path, err)
					}
				} else if read(t, path) != original {
					t.Errorf("changed %s", path)
				}
			}
		})
	}
}
