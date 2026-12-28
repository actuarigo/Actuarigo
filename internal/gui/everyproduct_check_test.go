package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The loader's refusal of an ISWL guaranteed minimum other than the
// guaranteed fund rate reads in the page's words, no key among them.
func TestISWLFloorWords(t *testing.T) {
	_, err := assumptions.LoadBasisWith(filepath.Join(guardDir, "iswl_floor.yaml"), assumptions.LoadOptions{Blocks: projection.ProductBlocks(projection.ProductISWL)})
	if err == nil {
		t.Fatal("the fixture loads")
	}
	const want = "Guaranteed minimum rate (0) must equal the guaranteed fund rate (0.015) while excess interest buys paid-up additions: set them equal, or credit excess interest to the fund"
	if got := uiErr(err); got != want {
		t.Errorf("said %q\nwant %q", got, want)
	}
}

// everyProductServer is a server on a model of a UL, an FDA and an ISWL
// product, one sensitivity on every product; lines are those its projection
// runs (none: every one).
func everyProductServer(t *testing.T, lines string) (s *Server, file string) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	model := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nscenarios: {interest: " + td + "/interest_scenarios_3.yaml, run: 1}\nlines_of_business:\n"
	for _, p := range []string{"ul", "fda", "iswl"} {
		model += "  - {name: " + p + ", product: " + p + ", inforce: " + td + "/modelpoints_" + p + ".csv, inforce_layout: " + td + "/inforce/actuarigo_standard.yaml, assumptions: " + td + "/liability_assumptions_" + p + ".yaml}\n"
	}
	for name, text := range map[string]string{
		"projection.yaml":    model,
		"run.yaml":           "projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\nsensitivities: sensitivities.yaml\nlines: [" + lines + "]\n",
		"sensitivities.yaml": "format_version: 2\nsensitivities:\n  - {name: a, all_lines: all.yaml}\n",
		"all.yaml":           "format_version: 2\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, filepath.Join(dir, "all.yaml")
}

// A save of an every-product file: a crediting change the run would stop on
// is refused, any other is kept and said once in the page's words, a setting
// no product run takes among them (ACT-346: the run stops on it), and a
// product the projection does not run is no reason for either.
func TestEveryProductSave(t *testing.T) {
	commission := map[string]any{"commissions.items": []any{map[string]any{"name": "Sales", "charged_on": "premium", "rate": []any{map[string]any{"value": 0.05}}}}}
	blankBase := map[string]any{"commissions.items": []any{map[string]any{"name": "Sales", "charged_on": nil, "rate": []any{map[string]any{"value": 0.05}}}}}
	crediting := map[string]any{"interest_sensitive_whole_life.accumulation_rate": []any{map[string]any{"value": map[string]any{"stub": map[string]any{"rate": 0.045}, "renewal": map[string]any{"rate": 0.04}}}}}
	byPlan := map[string]any{"interest_sensitive_whole_life.accumulation_rate": []any{
		map[string]any{"when": map[string]any{"plan": "ISWL5"}, "value": map[string]any{"stub": map[string]any{"rate": 0.045}, "renewal": map[string]any{"rate": 0.04}}},
		map[string]any{"value": map[string]any{"stub": map[string]any{"rate": 0.045}, "renewal": map[string]any{"rate": 0.04}}}}}
	const ulWords = "Product ul: this product type splits its commissions on premium at the target premium: charge the commission item Sales on premium up to target or in excess of target"
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	texts := func(v any) (out []string) {
		ms, _ := v.([]any)
		for _, m := range ms {
			out = append(out, m.(map[string]any)["text"].(string))
		}
		return out
	}
	for _, c := range []struct {
		name, lines   string
		values        map[string]any
		saved         bool
		refused, said string
	}{
		{"a commission on premium", "", commission, true, "", ulWords},
		{"its base left blank", "", blankBase, true, "", ulWords},
		{"the same, the FDA run alone", "fda", commission, true, "", ""},
		{"part of crediting, which the product gives by rules", "", crediting, false, "Product iswl: Current credited rate, Renewal rate cannot be changed alone here: the product gives Accumulation rate by rules. Change it on the product's own page of the sensitivity, or give every setting here to replace the rules (not given: Declared every, Guaranteed minimum rate)", ""},
		{"crediting by rules with no minimum", "", byPlan, false, "Product iswl: guaranteed minimum rate (0) must equal the guaranteed fund rate (0.015)", ""},
		{"the same, the FDA run alone, which does not take it", "fda", crediting, true, "", "No product in this projection's run takes the setting \"Accumulation rate\" on Crediting rates"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, file := everyProductServer(t, c.lines)
			before := read(file)
			req := docReq{Kind: docLiability, Path: file, AllLines: true, Values: c.values}
			for k := range c.values {
				req.Overrides = append(req.Overrides, k)
			}
			out := apiSaveDoc(t, s, req)
			if out["saved"] != c.saved || c.saved && out["ok"] != true {
				t.Fatalf("saved %v", out)
			}
			if !c.saved && read(file) != before {
				t.Error("the refused save changed the file")
			}
			if got := strings.Join(texts(out["messages"]), "|"); !strings.HasPrefix(got, c.refused) || c.refused == "" && got != "" {
				t.Errorf("refused with %q, want %q", got, c.refused)
			}
			if got := strings.Join(texts(out["wont_run"]), "|"); got != c.said {
				t.Errorf("said %q, want %q", got, c.said)
			}
			for _, m := range slices.Concat(texts(out["messages"]), texts(out["wont_run"])) {
				if strings.Contains(m, "_") || strings.Contains(m, "line ") {
					t.Errorf("not in the page's words: %q", m)
				}
			}
			if m, _ := filepath.Glob(filepath.Join(filepath.Dir(file), ".*")); len(m) > 0 {
				t.Errorf("left behind %v", m)
			}
		})
	}
}

// What the run refuses of a line on its statements and bases reads in the
// page's words, no key among them.
func TestLineBasisWords(t *testing.T) {
	for _, c := range [][2]string{
		{"crediting earned_rate income gross: the financials' investment_income is nier, one given rate with no net and gross to choose between; remove income, or use asset_portfolio", "The crediting rate is a gross earned rate"},
		{"earned_rate: portfolio reads the asset pool's earned rate, so give financials with investment_income: asset_portfolio", "The crediting reads the portfolio's earned rate"},
		{"earned_rate: portfolio reads the asset pool's earned rate, but the financials' investment_income is nier: use asset_portfolio, on the projection's asset pool", "The crediting reads the portfolio's earned rate"},
		{"line fda: financials.yaml: policy loans are not yet supported with investment_income: asset_portfolio (the loan's cash flows); use investment_income: nier", "Policy loans are not yet supported"},
		{"eti_election is 1 but the line has no nonforfeiture basis, so no policy can take extended term. Choose a nonforfeiture basis, or set eti_election to 0 (a lapse takes the cash value)", "A policy that stops paying takes extended term"},
	} {
		got := uiText("Product fda: " + c[0]).Text
		if !strings.EqualFold(got[:min(len(got), len("Product fda: "+c[1]))], "Product fda: "+c[1]) || strings.ContainsAny(got, "_") {
			t.Errorf("%s\nsaid %q", c[0], got)
		}
	}
}

// A crediting change is checked on the projection's financial statements, as
// the run checks it: a gross earned rate on a fixed rate, and any earned rate
// with no statements, are refused, not saved for the run to stop on. On
// statements that do not load it cannot be checked, and the save says so.
func TestEveryProductSaveOnStatements(t *testing.T) {
	for _, c := range []struct {
		name, financials, income string
		refused                  string // "" for a save
		unchecked                string // said of a save, "" for nothing
	}{
		{"a gross earned rate on a fixed rate", "nier.yaml", "gross", "Product fda: the crediting rate is a gross earned rate, and the financial statements earn a fixed rate", ""},
		{"a net one", "nier.yaml", "net", "", ""},
		{"a net one with no statements", "none", "net", "Product fda: a product's crediting follows the portfolio's earned rate: choose financial statements", ""},
		{"statements that are not there", "gone.yaml", "gross", "", "gone.yaml cannot be found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, file := everyProductServer(t, "fda")
			dir := filepath.Dir(file)
			run, err := os.ReadFile(filepath.Join(dir, "run.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			for name, text := range map[string]string{
				"run.yaml":  strings.Replace(string(run), "financials: none", "financials: "+c.financials, 1),
				"nier.yaml": "format_version: 3\ninvestment_income: nier\nnier: 0.05\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			rule := map[string]any{"stub": map[string]any{"rate": 0.04}, "renewal": map[string]any{"earned_rate": map[string]any{"income": c.income}}}
			before, _ := os.ReadFile(file)
			out := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: file, AllLines: true, Overrides: []string{"account_value.crediting"},
				Values: map[string]any{"account_value.crediting": []any{map[string]any{"value": rule}}}})
			after, _ := os.ReadFile(file)
			if c.refused == "" {
				if out["ok"] != true || out["saved"] != true || out["wont_run"] != nil {
					t.Errorf("not saved, or with something said: %v", out)
				}
				ms, _ := out["unchecked"].([]any)
				if c.unchecked == "" && ms != nil || c.unchecked != "" && (len(ms) != 1 || !strings.Contains(ms[0].(map[string]any)["text"].(string), c.unchecked)) {
					t.Errorf("not checked: %v, want %q", ms, c.unchecked)
				}
				return
			}
			if out["saved"] != false || string(after) != string(before) {
				t.Errorf("saved: %v", out)
			}
			if got, _ := json.Marshal(out["errors"]); !strings.Contains(string(got), c.refused) || strings.Contains(string(got), "_") {
				t.Errorf("refused with %s, want %q", got, c.refused)
			}
		})
	}
}

// A part of a block an every-product file sets is said by its block's
// field, so a setting no product run takes is said once.
func TestFieldOf(t *testing.T) {
	for key, want := range map[string]string{
		"account_value.crediting.stub.rate": "account_value.crediting",
		"lapse.scalar":                      "lapse.scalar",
		"not_a_block.part":                  "not_a_block.part",
	} {
		if got := fieldOf(key); got != want {
			t.Errorf("fieldOf(%q) = %q, want %q", key, got, want)
		}
	}
}

// Every setting some product does not take is named in the note as its page
// has it, quoted, and where it is, with the link to it: never a key
// ("death_benefit") or a label run into the sentence ("takes covers").
func TestSettingNotTakenWords(t *testing.T) {
	const lead = "No product in this projection's run takes the setting "
	n := 0
	for _, f := range assumptionFields {
		if !slices.ContainsFunc(projection.ProductTypes, func(p string) bool { return !projection.TakesKey(p, f.Key) }) {
			continue
		}
		n++
		p, ok := placeOf(f.Key)
		if !ok || p.label == "" {
			t.Errorf("%s has no label", f.Key)
			continue
		}
		want := lead + `"` + p.label + `"`
		if p.where != "" {
			want += " " + p.where
		}
		m := uiText(lead + f.Key)
		if m.Text != want || strings.Contains(m.Text, "_") {
			t.Errorf("%s: said %q, want %q", f.Key, m.Text, want)
		}
		if len(m.Refs) != 1 || m.Refs[0].Key != f.Key {
			t.Errorf("%s: links %v", f.Key, m.Refs)
		}
	}
	if n < 200 {
		t.Errorf("%d settings read, want every one some product does not take", n)
	}
	if got, want := uiText(lead+"eti_amount").Text, lead+`"Covers" on Product features`; got != want {
		t.Errorf("said %q, want %q", got, want)
	}
}

// Where a setting the products are set up on stops the run, a save of an
// every-product file says it was not checked, and why, in the page's words.
func TestEveryProductSaveNotChecked(t *testing.T) {
	for _, c := range []struct{ name, line, run, want string }{
		{"a treaty file that is not there", ", reinsurance: gone.yaml", "", "Product fda: the file * cannot be found"},
		{"a treaty with a setting it does not know", ", reinsurance: bad.yaml", "", `Product fda: bad.yaml: line 2, column 15: unknown field "nope"`},
		{"a reserve method's file that is not there", ", reserve_method: us_stat, statutory_basis: gone.yaml", "", "Product fda: Legacy US statutory settings file: the file * cannot be found"},
		{"statements on no portfolios", "", "financials: pool.yaml", "pool.yaml: the investment income is from the asset portfolios, and this projection selects none"},
		{"statements naming a product not in the model", "", "financials: by_line.yaml", "Earned rate by product names other, not a product of this projection (ul, fda, iswl)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, file := everyProductServer(t, "fda")
			dir := filepath.Dir(file)
			put := func(name, old, new string) {
				b, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				text := strings.Replace(string(b), old, new, 1)
				if text == string(b) {
					t.Fatalf("%s has no %q", name, old)
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if c.line != "" {
				put("projection.yaml", "assumptions_fda.yaml}", "assumptions_fda.yaml"+c.line+"}")
			}
			if c.run != "" {
				put("run.yaml", "financials: none", c.run)
			}
			for name, text := range map[string]string{
				"bad.yaml":     "treaties:\n  - {name: q, nope: 2}\n",
				"pool.yaml":    "format_version: 3\ninvestment_income: asset_portfolio\n",
				"by_line.yaml": "format_version: 3\ninvestment_income: nier\nnier: 0.05\nnier_by_line: {other: 0.04}\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: file, AllLines: true, Overrides: []string{"lapse.scalar"},
				Values: map[string]any{"lapse.scalar": []any{map[string]any{"value": 1.1}}}})
			if out["saved"] != true || out["ok"] != true || out["wont_run"] != nil {
				t.Fatalf("not saved, or with more said: %v", out)
			}
			ms, _ := out["unchecked"].([]any)
			if len(ms) != 1 {
				t.Fatalf("not checked: %v, want one reason", ms)
			}
			got := ms[0].(map[string]any)["text"].(string)
			from, to, _ := strings.Cut(c.want, "*")
			if !strings.HasPrefix(got, from) || !strings.HasSuffix(got, to) {
				t.Errorf("said %q, want %q", got, c.want)
			}
		})
	}
}
