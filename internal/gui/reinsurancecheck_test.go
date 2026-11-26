package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// reinsModel is a model with one line, product, naming treaties.yaml
// (text), beside the made-up YRT table.
func reinsModel(t *testing.T, product, text string) (*Server, string) {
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
