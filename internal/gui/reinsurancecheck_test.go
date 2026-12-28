package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// reinsModel is a model with one line, product, naming treaties.yaml
// (text), beside the made-up YRT table.
func reinsModel(t testing.TB, product, text string) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	raw, err := os.ReadFile("../../testdata/yrt_rates_made_up.csv")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"yrt_rates_made_up.csv": string(raw), "treaties.yaml": text,
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
			"  - name: ul_pool\n    product: " + product + "\n    inforce: x.csv\n    inforce_layout: x.yaml\n    assumptions: a.yaml\n    reinsurance: treaties.yaml\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, filepath.Join(dir, "treaties.yaml")
}

func postReinsCheck(t *testing.T, s *Server, req reinsCheckReq) reinsCheckResp {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.reinsuranceCheck)(rec, httptest.NewRequest("POST", "/api/reinsurance/check", bytes.NewReader(body)))
	var out reinsCheckResp
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("%d: %s", rec.Code, rec.Body)
	}
	return out
}

// engineErrors are the run's own messages for a line's one treaty file:
// the file loaded, joined and checked as the run checks the line.
func engineErrors(t *testing.T, path, product string) ([]string, []reinsurance.TreatyLadder) {
	t.Helper()
	ts, err := reinsurance.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	joined, err := runner.JoinLineTreaties("ul_pool", product, []reinsurance.Link{{Treaties: ts}})
	return splitErr(err), joined.Ladders()
}

func yrtEntry(name, keys string) string {
	return "  - {name: " + name + ", form: yrt, nar_basis: death_benefit_less_account_value, " + keys + ", rates: {table: yrt_rates_made_up.csv, scalar: 1}}\n"
}

// The audit's A3, A5b and A7 treaty sets on a UL line: the messages are the
// engine's, word for word, each placed at its band or treaty; the ladders
// are the engine's, band for band.
func TestReinsuranceCheckMatchesEngine(t *testing.T) {
	coins := "  - {name: coins, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: [0.1]}\n"
	for _, c := range []struct{ name, text string }{
		{"A3", "treaties:\n" + coins + yrtEntry("pool_a", "excess_of_retention: 2000000, quota_share: 0.6") + yrtEntry("pool_b", "excess_of_retention: 2000000, quota_share: 0.4")},
		{"A5b", "treaties:\n" + yrtEntry("pool_a", "excess_of_retention: 1000000, quota_share: 0.5") + yrtEntry("pool_b", "excess_of_retention: 1000000, quota_share: 0.3") +
			yrtEntry("pool_c", "excess_of_retention: 1000000, quota_share: 0.25")},
		{"A7", "treaties:\n" + yrtEntry("low", "excess_of_retention: 5000000, quota_share: 0.6") + yrtEntry("high", "excess_of_retention: 6000000, quota_share: 0.5")},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, path := reinsModel(t, "ul", c.text)
			want, ladders := engineErrors(t, path, "ul")
			got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool"})
			if got.OK || len(got.Errors) != len(want) {
				t.Fatalf("errors %+v, want %q", got.Errors, want)
			}
			bands := 0
			for i, m := range got.Errors {
				if m.Text != want[i] {
					t.Errorf("message %d:\n got %s\nwant %s", i, m.Text, want[i])
				}
				switch {
				case strings.Contains(m.Text, "cede more than all of"):
					bands++
					if m.Ladder == nil || m.Band == nil {
						t.Errorf("a band error not placed at its band: %+v", m)
						continue
					}
					l := got.Ladders[*m.Ladder]
					found := false
					for _, b := range l.Bands {
						found = found || b.Lower == *m.Band && b.Over
					}
					if !found {
						t.Errorf("no over-full band at %v on ladder %d: %+v", *m.Band, *m.Ladder, l)
					}
				case strings.Contains(m.Text, "applies_to_retained"):
					if m.Treaty == "" || !strings.HasPrefix(m.Text, `Line "ul_pool": `+m.Treaty+" cedes") {
						t.Errorf("an F2 error not placed at its treaty: %+v", m)
					}
				}
			}
			if bands == 0 {
				t.Error("no band error")
			}
			if len(got.Ladders) != len(ladders) {
				t.Fatalf("%d ladders, the engine's %d", len(got.Ladders), len(ladders))
			}
			for i, l := range ladders {
				g := got.Ladders[i].Bands
				if len(g) > 0 && g[0].Lower == 0 && len(l.Bands) > 0 && l.Bands[0].Lower > 0 {
					g = g[1:] // the band below the lowest edge, kept whole
				}
				if len(g) != len(l.Bands) {
					t.Fatalf("ladder %d: %d bands, the engine's %d", i, len(g), len(l.Bands))
				}
				for j, b := range l.Bands {
					if g[j].Lower != b.Lower || g[j].Total != b.Total || g[j].Over != b.OverFull() || len(g[j].Treaties) != len(b.Treaties) {
						t.Errorf("ladder %d band %d: %+v, the engine's %+v", i, j, g[j], b)
					}
				}
			}
		})
	}
}

// Unsaved edits are checked as the file would load: a pool fixed on the
// page passes, and a share made over-full on the page is refused, before
// either is saved; the file on disk is not read for them.
func TestReinsuranceCheckUnsaved(t *testing.T) {
	text := "treaties:\n" + yrtEntry("a", "excess_of_retention: 1000000, quota_share: 0.5") + yrtEntry("b", "excess_of_retention: 1000000, quota_share: 0.6")
	s, path := reinsModel(t, "ul", text)
	if got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool"}); got.OK {
		t.Fatal("110% accepted")
	}
	d := apiGetDoc(t, s, docReinsurance, path, "")
	ts := d.Values["treaties"].([]any)
	ts[1].(map[string]any)["quota_share"] = []any{map[string]any{"when": map[string]any{}, "value": 0.5}}
	got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool", Files: []reinsCheckFile{{Path: path, Values: d.Values}}})
	if !got.OK || len(got.Errors) != 0 {
		t.Errorf("0.5 + 0.5 as edited: %+v", got.Errors)
	}
	if b := got.Ladders[0].Bands; len(b) != 2 || b[1].Total != 1 || b[1].Kept != 0 || b[0].Kept != 1 || b[1].Over {
		t.Errorf("the ladder %+v", b)
	}
	// A treaty name used twice: the loader's message, under the file.
	ts[1].(map[string]any)["name"] = "a"
	got = postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool", Files: []reinsCheckFile{{Path: path, Values: d.Values}}})
	if got.OK || len(got.Errors) != 1 || got.Errors[0].File != path || !strings.Contains(got.Errors[0].Text, `name "a" is used twice`) {
		t.Errorf("a name used twice: %+v", got.Errors)
	}
}

// heldIsEngine checks each reinsurer's amount and the kept amount are the
// engine's (projection.CededAt, itself tied to a projection's month 1 by
// TestCededAtIsTheProjection) for the line's treaty file.
func heldIsEngine(t *testing.T, path, product string, h *reinsHeld) {
	t.Helper()
	ts, err := reinsurance.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	ceded, kept := projection.CededAt(ts, product, h.Face)
	byLabel := map[string]float64{}
	for k, tr := range ts.Treaties {
		l := tr.Name
		if tr.Reinsurer != "" {
			l = tr.Reinsurer
		}
		byLabel[l] += ceded[k]
	}
	for _, r := range h.Rows {
		if r.Amount != byLabel[r.Label] {
			t.Errorf("at %v: %s holds %v, the engine cedes %v", h.Face, r.Label, r.Amount, byLabel[r.Label])
		}
	}
	if h.Kept.Amount != kept {
		t.Errorf("at %v: kept %v, the engine's %v", h.Face, h.Kept.Amount, kept)
	}
}

// Check a policy is the engine's ceding (heldIsEngine), at every face it
// offers: the retention cap of SPEC_45a at a face of 15,000,000
// (6,250,000 / 4,750,000 / 3,000,000 held, 1,000,000 kept), and the most
// kept; coinsurance with YRT on what is kept; a share by plan draws no
// illustration.
func TestReinsuranceCheckPolicy(t *testing.T) {
	cap := "treaties:\n"
	for _, r := range []struct{ n, lo, hi string }{{"A", "0.4", "0.45"}, {"B", "0.3", "0.35"}, {"C", "0.2", "0.2"}} {
		cap += "  - {name: cap_" + strings.ToLower(r.n) + "_low, form: yrt, reinsurer: " + r.n + ", layer_limit: 10000000, quota_share: " + r.lo + ", rates: {table: yrt_rates_made_up.csv, scalar: 1}}\n"
		cap += "  - {name: cap_" + strings.ToLower(r.n) + "_high, form: yrt, reinsurer: " + r.n + ", excess_of_retention: 10000000, quota_share: " + r.hi + ", rates: {table: yrt_rates_made_up.csv, scalar: 1}}\n"
	}
	s, path := reinsModel(t, "term", cap)
	got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool", Face: 15000000})
	for _, f := range append(got.Samples, 15000000) {
		heldIsEngine(t, path, "term", postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool", Face: f}).Held)
	}
	if !got.OK || got.Held == nil || got.Most != "The most you keep on any one life: 1,000,000" {
		t.Fatalf("%+v", got)
	}
	var amounts []string
	for _, r := range got.Held.Rows {
		amounts = append(amounts, amountText(r.Amount))
	}
	amounts = append(amounts, amountText(got.Held.Kept.Amount))
	if strings.Join(amounts, " / ") != "6,250,000 / 4,750,000 / 3,000,000 / 1,000,000" || got.Held.Rows[0].Label != "A" || len(got.Held.Rows[0].Treaties) != 2 {
		t.Errorf("at 15,000,000: %v %+v", amounts, got.Held.Rows)
	}

	raw, _ := os.ReadFile("../../testdata/reinsurance_layers_base_pool.yaml")
	s, path = reinsModel(t, "whole_life", string(raw))
	got = postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool", Face: 2000000})
	for _, f := range append(got.Samples, 2000000) {
		heldIsEngine(t, path, "whole_life", postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool", Face: f}).Held)
	}
	if strings.Join(strings.Fields(fmt.Sprint(got.Samples)), " ") != "[500000 1.5e+06 2e+06]" {
		t.Errorf("the faces offered %v", got.Samples)
	}
	if !got.OK || got.Most != "The most you keep on any one life: 500,000" {
		t.Fatalf("base pool: %+v", got)
	}
	var held []string
	for _, r := range got.Held.Rows {
		held = append(held, r.Label+" "+amountText(r.Amount))
	}
	if strings.Join(held, ", ") != "base_coins_50 1,000,000, xs_a 250,000, xs_b 150,000, xs_c 100,000" || got.Held.Kept.Amount != 500000 {
		t.Errorf("base pool at 2,000,000: %v, kept %v", held, got.Held.Kept.Amount)
	}
	var amounts2 []string
	for _, l := range got.Ladders {
		amounts2 = append(amounts2, l.Amount)
		if l.Amount == "retained" && (l.Kept == nil || *l.Kept != 0.5) {
			t.Errorf("the retained ladder keeps %v", l.Kept)
		}
	}
	if strings.Join(amounts2, ",") != "face,retained" {
		t.Errorf("ladders %v", amounts2)
	}

	raw, _ = os.ReadFile("../../testdata/reinsurance_preneed.yaml")
	s, _ = reinsModel(t, "preneed", string(raw))
	got = postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool", Face: 100000})
	if len(got.Varies) == 0 || got.Held != nil || got.Samples != nil {
		t.Errorf("a share by plan: %+v", got)
	}
}

// The NAR bases as the engine takes them: death_benefit_less_reserve on
// whole life is accepted; death_benefit_less_account_value there is the
// engine's own message, at the treaty; a UL YRT with no basis too.
func TestReinsuranceCheckNARBasis(t *testing.T) {
	yrt := func(keys string) string {
		return "treaties:\n  - {name: y, form: yrt, quota_share: 0.5, " + keys + "rates: {table: yrt_rates_made_up.csv, scalar: 1}}\n"
	}
	s, _ := reinsModel(t, "whole_life", yrt("nar_basis: death_benefit_less_reserve, "))
	if got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool"}); !got.OK {
		t.Errorf("less reserve on whole life: %+v", got.Errors)
	}
	for _, c := range []struct{ product, keys string }{{"whole_life", "nar_basis: death_benefit_less_account_value, "}, {"ul", ""}} {
		s, path := reinsModel(t, c.product, yrt(c.keys))
		want, _ := engineErrors(t, path, c.product)
		got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool"})
		if got.OK || len(got.Errors) != 1 || len(want) != 1 || got.Errors[0].Text != want[0] || got.Errors[0].Treaty != "y" {
			t.Errorf("%s %q: %+v, want %q", c.product, c.keys, got.Errors, want)
		}
	}
}

// The FDA's share stack: each treaty's share and the company's.
func TestReinsuranceCheckStack(t *testing.T) {
	s, _ := reinsModel(t, "fda", "treaties:\n  - {name: fw, form: modco, quota_share: 0.8, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: [0.02]}\n")
	got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool"})
	if !got.OK || got.Stack == nil || len(got.Stack.Treaties) != 1 || got.Stack.Treaties[0].Share != 0.8 || got.Stack.Kept < 0.199999 || got.Stack.Kept > 0.200001 {
		t.Errorf("%+v", got)
	}
	if got.Samples != nil || got.Most != "" {
		t.Error("the annuity view has no faces")
	}
}

// treaties.js draws what the engine decides and does no band, share-sum or
// over-full arithmetic of its own (SPEC_R3): none of the retired
// functions, no tolerance, no adding up.
func TestTreatiesJSNoBandArithmetic(t *testing.T) {
	raw, err := fs.ReadFile(webFS, "web/treaties.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range []string{`\bladderOf\b`, `\bbandsOf\b`, `\boverfull\b`, `\bheld\(`, `\bmostKept`, `\bedgesOnFace\b`, `\bsamples\(`, `\binLayer\b`,
		`TOLERANCE`, `\.reduce\(`, `\bsumCheck\b`, `\b1 - `} {
		if loc := regexp.MustCompile(re).FindIndex(raw); loc != nil {
			t.Errorf("treaties.js has %s: %q", re, raw[max(0, loc[0]-40):min(len(raw), loc[1]+40)])
		}
	}
	for _, page := range []string{"web/pages/reinsurance.js", "web/model.js"} {
		raw, _ := fs.ReadFile(webFS, page)
		if regexp.MustCompile(`\.reduce\(|TOLERANCE|\boverfull\(`).Match(raw) {
			t.Errorf("%s adds up shares or checks bands", page)
		}
	}
}

func TestReinsuranceMappedEditorReads(t *testing.T) {
	stampsSettleAtOnce(t)
	s, path := reinsModel(t, "term", `treaties:
  - {name: mapped, form: yrt, excess_of_retention: 200000, quota_share: {from_inforce: share}, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
  - {name: other, form: yrt, excess_of_retention: 200000, quota_share: 0.5, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
`)
	dir := filepath.Dir(path)
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	layout := strings.Replace(read("../../testdata/inforce/actuarigo_standard.yaml"), "attributes:\n", "attributes:\n  share: {column: share}\n", 1)
	write("x.yaml", layout)
	rows := strings.Split(read("../../testdata/modelpoints_term.csv"), "\n")
	data := rows[0] + ",share,other\n" + rows[1] + ",0.40,0.51\n"
	write("x.csv", data)
	opens := 0
	defer yamlx.SetOpenHook(func(name string) {
		if name == filepath.Join(dir, "x.csv") {
			opens++
		}
	})()
	req := reinsCheckReq{Line: "ul_pool"}
	check := func(want float64, ok bool) {
		t.Helper()
		got := postReinsCheck(t, s, req)
		if got.OK != ok || len(got.Ladders) == 0 || got.Ladders[0].Bands[1].Total != want {
			t.Fatalf("want band %v: %+v", want, got)
		}
	}
	check(0.9, true)
	doc := apiGetDoc(t, s, docReinsurance, path, "")
	doc.Values["treaties"].([]any)[1].(map[string]any)["quota_share"] = []any{map[string]any{"when": map[string]any{}, "value": 0.6}}
	req.Files = []reinsCheckFile{{Path: path, Values: doc.Values}}
	check(1, true)
	if opens != 1 {
		t.Errorf("editor opened the same in-force file %d times", opens)
	}
	req.Files = nil
	write("projection.yaml", read(filepath.Join(dir, "projection.yaml"))+"    new_business: plan.yaml\n")
	check(0.9, true)
	write("x.yaml", strings.Replace(layout, "column: share", "column: other", 1))
	check(1.01, false)
	write("x.csv", strings.Replace(data, "0.51", "0.50", 1))
	check(1, true)

	// A failed metadata check must bypass the cached bounds even when
	// the runner can still read the underlying file.
	for _, name := range []string{"x.csv", "x.yaml"} {
		s.fs = deniedTreatyStat{Files: Disk(), path: filepath.Join(dir, name)}
		before := opens
		check(1, true)
		if opens != before+1 {
			t.Errorf("expected a fresh in-force read when Stat failed for %s", name)
		}
	}
}

// Largest shares on different policies are drawn and checked on one policy
// at a time, an edit to a layer included, without a second read; a share no
// policy gives is said and does not stop the page.
func TestReinsuranceCheckOnPolicies(t *testing.T) {
	stampsSettleAtOnce(t)
	s, path := reinsModel(t, "term", `treaties:
  - {name: a, form: yrt, excess_of_retention: 200000, quota_share: {from_inforce: s1}, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
  - {name: b, form: yrt, excess_of_retention: 200000, quota_share: {from_inforce: s2}, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
`)
	dir := filepath.Dir(path)
	layout, err := os.ReadFile("../../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../testdata/modelpoints_term.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(string(data), "\n")
	inforce := filepath.Join(dir, "x.csv")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "x.yaml"), strings.Replace(string(layout), "attributes:\n", "attributes:\n  s1: {column: s1}\n  s2: {column: s2}\n", 1))
	records := func(first, last string) {
		write(inforce, rows[0]+",s1,s2\n"+rows[1]+","+first+"\n"+rows[2]+","+last+"\n")
	}
	opens := 0
	defer yamlx.SetOpenHook(func(name string) {
		if name == inforce {
			opens++
		}
	})()
	records("0.60,0.30", "0.30,0.55")
	req := reinsCheckReq{Line: "ul_pool"}
	got := postReinsCheck(t, s, req)
	if b := got.Ladders[0].Bands[1]; !got.OK || !got.OnPolicies || len(got.Unread) != 0 || math.Abs(b.Total-0.9) > 1e-12 || len(b.Treaties) != 2 {
		t.Fatalf("disjoint: %+v", got)
	}
	doc := apiGetDoc(t, s, docReinsurance, path, "")
	doc.Values["treaties"].([]any)[1].(map[string]any)["excess_of_retention"] = 500000
	req.Files = []reinsCheckFile{{Path: path, Values: doc.Values}}
	got = postReinsCheck(t, s, req)
	if !got.OK || got.Ladders[0].Bands[1].Total != 0.6 || math.Abs(got.Ladders[0].Bands[2].Total-0.9) > 1e-12 || opens != 1 {
		t.Fatalf("edited, %d opens: %+v", opens, got)
	}
	req.Files = nil
	records("0.60,0.300", "0.30,0.80")
	if got = postReinsCheck(t, s, req); got.OK || !strings.Contains(got.Errors[0].Text, "110%") {
		t.Fatalf("one policy over: %+v", got)
	}
	records(",0.70", "bad,0.300")
	if got = postReinsCheck(t, s, req); !got.OK || !slices.Equal(got.Unread, []string{"a"}) || got.Ladders[0].Bands[1].Total != 0.7 {
		t.Fatalf("not read: %+v", got)
	}
}

// Flat shares of treaties limited by issue date are checked on the policies
// too, as the run checks them, and the page's words give the dates. The file
// is read once until it, the treaties' kind or the valuation date changes.
func TestReinsuranceCheckIssueDates(t *testing.T) {
	stampsSettleAtOnce(t)
	const treaties = `treaties:
  - {name: a, form: yrt, excess_of_retention: 200000, quota_share: 0.6, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
  - {name: b, form: yrt, excess_of_retention: 200000, quota_share: 0.5, applies_to: inforce_only, effective: DATE, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
`
	s, path := reinsModel(t, "term", strings.Replace(treaties, "DATE", "2010-01-15", 1))
	dir := filepath.Dir(path)
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rows := strings.Split(read("../../testdata/modelpoints_term.csv"), "\n")
	write("x.csv", rows[0]+"\n"+rows[1]+"\n") // issued 2018-03-01
	write("x.yaml", read("../../testdata/inforce/actuarigo_standard.yaml"))
	opens := 0
	defer yamlx.SetOpenHook(func(name string) {
		if name == filepath.Join(dir, "x.csv") {
			opens++
		}
	})()
	check := func(what string, over bool, wantOpens int) {
		t.Helper()
		got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool"})
		if got.OK == over || !got.OnPolicies || opens != wantOpens {
			t.Fatalf("%s, %d reads: %+v", what, opens, got)
		}
		if over && (got.Errors[0].Ladder == nil || !strings.Contains(got.Errors[0].Text, "issued before 2020-01-15") || got.Ladders[*got.Errors[0].Ladder].When != "on policies issued before 2020-01-15") {
			t.Errorf("%s: %+v", what, got)
		}
	}
	check("before every policy", false, 1)
	check("again", false, 1)
	write(filepath.Base(path), strings.Replace(treaties, "DATE", "2020-01-15", 1))
	check("another date", true, 1)
	write("x.csv", strings.ReplaceAll(read(filepath.Join(dir, "x.csv")), "2018-03-01", "2020-03-01"))
	check("another file", false, 2)
	check("again", false, 2)
}

// BenchmarkReinsuranceCheckDated is the page's check of a line whose flat
// shares pass 100% for some issue date, on 200,000 records issued over 30
// years: a page opened again, or an edit.
func BenchmarkReinsuranceCheckDated(b *testing.B) {
	stampsSettleAtOnce(b)
	s, path := reinsModel(b, "term", `treaties:
  - {name: a, form: yrt, excess_of_retention: 200000, quota_share: 0.6, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
  - {name: b, form: yrt, excess_of_retention: 200000, quota_share: 0.5, applies_to: inforce_only, effective: 1990-01-15, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
`)
	dir := filepath.Dir(path)
	layout, err := os.ReadFile("../../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile("../../testdata/modelpoints_term.csv")
	if err != nil {
		b.Fatal(err)
	}
	rows := strings.Split(string(data), "\n")
	_, fields, _ := strings.Cut(rows[1], ",")
	before, after, ok := strings.Cut(fields, "2018-03-01")
	if !ok {
		b.Fatal("no issue date")
	}
	var csv strings.Builder
	csv.WriteString(rows[0] + "\n")
	first := time.Date(1995, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 200000 {
		fmt.Fprintf(&csv, "p%d,%s%s%s\n", i, before, first.AddDate(0, 0, i%(30*365)).Format(time.DateOnly), after)
	}
	for name, body := range map[string]string{"x.yaml": string(layout), "x.csv": csv.String()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := s.checkLineTreaties(reinsCheckReq{Line: "ul_pool"}); err != nil { // the first read
		b.Fatal(err)
	}
	for b.Loop() {
		got, err := s.checkLineTreaties(reinsCheckReq{Line: "ul_pool"})
		if err != nil || !got.OK || !got.OnPolicies {
			b.Fatal(got, err)
		}
	}
}

type deniedTreatyStat struct {
	Files
	path string
}

func (f deniedTreatyStat) Stat(path string) (fs.FileInfo, error) {
	if path == f.path {
		return nil, fs.ErrPermission
	}
	return f.Files.Stat(path)
}
