package gui

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// withRow is a page's rules with one rating's value changed.
func withRow(t *testing.T, rules any, rating string, v any) []any {
	t.Helper()
	list, _ := jsonRound(rules).([]any)
	for _, r := range list {
		m := r.(map[string]any)
		if when := m["when"].(map[string]any); slices.Contains(asList(when["rating"]), any(rating)) || rating == "" && len(when) == 0 {
			m["value"] = v
			return list
		}
	}
	t.Fatalf("no row %q in %v", rating, rules)
	return nil
}

// assetEnd is the sensitivity's ending capital in a run of the model in dir
// with the sensitivities file sens.
func assetEnd(t *testing.T, dir, sens, name string) string {
	t.Helper()
	out := t.TempDir()
	o := runner.Options{Projection: filepath.Join(dir, "projection.yaml"), Out: out, Sensitivities: sens, SensitivitiesRun: []string{name}, Portfolios: "starter", Strategy: "starter_fixed",
		Nonforfeiture: "none", Financials: filepath.Join(dir, "fin.yaml"), Workers: 1, Log: io.Discard}
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(out, "sensitivity_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(string(text))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	end := slices.Index(rows[0], "end_capital_and_surplus")
	for _, r := range rows[1:] {
		if r[0] == name && r[2] == "ALL" {
			return r[end]
		}
	}
	t.Fatalf("no ending capital of %s:\n%s", name, text)
	return ""
}

// sameRows reports whether two of a page's rule lists by rating hold the same
// rows, in any order: a row changed is written before those left on Base.
func sameRows(a, b any) bool {
	x, y := asList(jsonRound(a)), asList(jsonRound(b))
	return len(x) == len(y) && !slices.ContainsFunc(x, func(r any) bool {
		return !slices.ContainsFunc(y, func(q any) bool { return sameValue(r, q) })
	})
}

func openRows(t *testing.T, s *Server, kind docKind, path, key string) (docResp, docReq) {
	t.Helper()
	d := apiGetDoc(t, s, kind, path, "")
	req := overridesReq(d)
	if !slices.Contains(req.Overrides, key) {
		req.Overrides = append(req.Overrides, key)
	}
	req.OpenedRules = map[string]any{key: d.BaseValues[key]}
	return d, req
}

// assetRowCases are the asset sensitivities' varied values: the page's
// document, the field, a rating changed and what the base changes later.
var assetRowCases = []struct {
	name, file string // sn1bStresses
	kind       docKind
	key        string
	sens       string
	base       string // the file that gives the base, from the model's folder
}{
	{"a portfolio's stress", "portfolio", docPortfolioStress, "defaults.rate", "up", "assets/bonds_assumptions.yaml"},
	{"a strategy variant", "strategy", docStrategy, "bought_assets.defaults.rate", "variant", "strategies/starter_fixed.yaml"},
}

// A stress that changes one rating's row leaves the others to the base, in
// the file, on the page and in the run, the same as the change made by hand;
// a file an earlier version saved with every row copied is left as it is.
func TestAssetRowsFollowBase(t *testing.T) {
	for _, c := range assetRowCases {
		t.Run(c.name, func(t *testing.T) {
			s, files := sn1bStresses(t)
			path := files[c.file]
			dir := filepath.Dir(filepath.Dir(path))
			sens, base := filepath.Join(dir, "sensitivities.yaml"), filepath.Join(dir, c.base)
			product := string(readFile(t, base))
			edit := func(old, now string) {
				t.Helper()
				if !strings.Contains(product, old) {
					t.Fatalf("no %q in\n%s", old, product)
				}
				writeTestFile(t, base, strings.Replace(product, old, now, 1))
			}
			blank := string(readFile(t, path))
			d, req := openRows(t, s, c.kind, path, c.key)
			req.Values[c.key] = withRow(t, d.BaseValues[c.key], "A", 0.03)
			text, _ := saveText(t, s, req)
			if strings.Count(text, "rating:") != 1 || !strings.Contains(text, "from_base: true}") {
				t.Fatalf("not the one row changed:\n%s", text)
			}
			// Reopened: the row typed, the others the base's; saved untouched,
			// the same bytes.
			d, req = openRows(t, s, c.kind, path, c.key)
			if want := withRow(t, d.BaseValues[c.key], "A", 0.03); !sameRows(d.Values[c.key], want) {
				t.Errorf("the page shows %v, want %v", d.Values[c.key], want)
			}
			if again, _ := saveText(t, s, req); again != text {
				t.Errorf("an untouched save rewrote it:\n%s", again)
			}
			before := assetEnd(t, dir, sens, c.sens)
			// The base's BBB row changes: the stress has it, as by hand.
			edit("BBB, value: 0.0015", "BBB, value: 0.05")
			after := assetEnd(t, dir, sens, c.sens)
			d, req = openRows(t, s, c.kind, path, c.key)
			if want := withRow(t, d.BaseValues[c.key], "A", 0.03); !sameRows(d.Values[c.key], want) {
				t.Errorf("after the base's change the page shows %v, want %v", d.Values[c.key], want)
			}
			// A second row typed later: the first stays, the rest follow.
			req.Values[c.key] = withRow(t, d.Values[c.key], "BB", 0.07)
			two, _ := saveText(t, s, req)
			if strings.Count(two, "rating:") != 2 || !strings.Contains(two, "from_base: true}") {
				t.Errorf("two rows changed:\n%s", two)
			}
			// By hand: every row, copied (what an earlier version saved).
			top, leaf, _ := strings.Cut(c.key, ".")
			copied := func(bbb string) string {
				rows := "[{rating: AAA, value: 0.0001}, {rating: AA, value: 0.0002}, {rating: A, value: 0.03}, {rating: BBB, value: " + bbb + "}, {rating: BB, value: 0.006}, {value: 0.002}]"
				if a, b, ok := strings.Cut(leaf, "."); ok {
					return blank + top + ":\n  " + a + ":\n    " + b + ": " + rows + "\n"
				}
				return blank + top + ":\n  " + leaf + ": " + rows + "\n"
			}
			writeTestFile(t, path, copied("0.05"))
			if want := assetEnd(t, dir, sens, c.sens); after != want || after == before {
				t.Errorf("runs\n%s\nby hand\n%s\nbefore\n%s", after, want, before)
			}
			t.Logf("%s, then %s", before, after)
			// The copied file is the stress's own until it is edited.
			old := copied("0.0015")
			writeTestFile(t, path, old)
			if got := assetEnd(t, dir, sens, c.sens); got != before {
				t.Errorf("an earlier version's file runs\n%s\nnot\n%s", got, before)
			}
			_, req = openRows(t, s, c.kind, path, c.key)
			if again, _ := saveText(t, s, req); again != old {
				t.Errorf("an untouched save rewrote an earlier version's file:\n%s", again)
			}
		})
	}
}

// The base changed while the page is open: the rows left on Base are saved
// as the base's now, not as the page showed them.
func TestAssetRowsBaseChangedWhileOpen(t *testing.T) {
	for _, c := range assetRowCases {
		t.Run(c.name, func(t *testing.T) {
			s, files := sn1bStresses(t)
			path := files[c.file]
			base := filepath.Join(filepath.Dir(filepath.Dir(path)), c.base)
			d, req := openRows(t, s, c.kind, path, c.key)
			writeTestFile(t, base, strings.Replace(string(readFile(t, base)), "BBB, value: 0.0015", "BBB, value: 0.05", 1))
			req.Values[c.key] = withRow(t, d.BaseValues[c.key], "A", 0.03)
			text, out := saveText(t, s, req)
			if strings.Contains(text, "BBB") || !strings.Contains(text, "from_base: true}") {
				t.Errorf("an old rate was saved:\n%s", text)
			}
			ups, _ := out["base_updates"].(map[string]any)
			if up, _ := ups[c.key].(map[string]any); up == nil || !sameRows(up["value"], withRow(t, up["base"], "A", 0.03)) {
				t.Errorf("the page is told %v", out["base_updates"])
			}
		})
	}
}

// A row typed at the base's value stays the stress's own, and the page is
// told; Base picked for it, or the last own row put back, gives it back.
func TestAssetRowsHeldAndReleased(t *testing.T) {
	for _, c := range assetRowCases {
		t.Run(c.name, func(t *testing.T) {
			s, files := sn1bStresses(t)
			path := files[c.file]
			blank := string(readFile(t, path))
			base := filepath.Join(filepath.Dir(filepath.Dir(path)), c.base)
			d, req := openRows(t, s, c.kind, path, c.key)
			rows := withRow(t, d.BaseValues[c.key], "A", 0.03)
			req.Values[c.key] = withRow(t, rows, "BB", 0.07)
			saveText(t, s, req)
			// The base comes to say what the stress says for A.
			writeTestFile(t, base, strings.Replace(string(readFile(t, base)), "{rating: A, value: 0.0005}", "{rating: A, value: 0.03}", 1))
			d, req = openRows(t, s, c.kind, path, c.key)
			held := d.HeldRules[c.key]
			if len(held) != 1 {
				t.Fatalf("held %v", d.HeldRules)
			}
			req.Values[c.key] = withRow(t, d.Values[c.key], "BB", 0.08)
			if text, _ := saveText(t, s, req); !strings.Contains(text, "A, value: 0.03") && !strings.Contains(text, "[A], value: 0.03") {
				t.Errorf("a held row was let go:\n%s", text)
			}
			_, req = openRows(t, s, c.kind, path, c.key)
			req.ReleasedRules = map[string][]string{c.key: {held[0].ID}}
			if text, _ := saveText(t, s, req); strings.Count(text, "rating:") != 1 {
				t.Errorf("Base picked for the held row:\n%s", text)
			}
			d, req = openRows(t, s, c.kind, path, c.key)
			req.Overrides = slices.DeleteFunc(req.Overrides, func(k string) bool { return k == c.key })
			req.OpenedRules = nil
			if text, _ := saveText(t, s, req); text != blank {
				t.Errorf("the field back on Base:\n%s\nwant\n%s", text, blank)
			}
		})
	}
}

// classRates are the default rates each class of the two runs a portfolio's
// stress on, as its file writes them.
func classRates(t *testing.T, dir, path string) (bonds, loans string) {
	t.Helper()
	layers, err := runner.PortfolioOverrideLayers(path, filepath.Join(dir, "assets", "portfolio_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	of := func(file string) string {
		n, _, _, err := yamlx.LoadMergedWith(filepath.Join(dir, "assets", file), assets.FileOptions(nil, assets.ClassLayers(layers)))
		if err != nil {
			t.Fatal(err)
		}
		return n.At("defaults.rate").Flow()
	}
	return of("bonds_assumptions.yaml"), of("loans_assumptions.yaml")
}

// Classes that differ: a rating's row typed alone leaves every other holding
// to its class's own rate, in the run and on the page, which shows those rows
// with no value (each class's own). Classes that agree, then one changed: the
// same. Default on Any other is the stress's own, 0.
func TestAssetRowsClassesDiffer(t *testing.T) {
	const key = "defaults.rate"
	const loans = "{value: 0.001}]"
	row := func(rating string, v any) any {
		when := map[string]any{}
		if rating != "" {
			when["rating"] = rating
		}
		return map[string]any{"when": when, "value": v}
	}
	for name, rows := range map[string][]any{
		"one row":          {row("A", 0.03)},
		"rows left blank":  {row("A", 0.03), row("BBB", nil), row("", nil)},
		"blank rows first": {row("BBB", nil), row("A", 0.03), row("", nil)},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir, files := sn1bTwoClasses(t)
			path := files["portfolio"]
			d, req := openRows(t, s, docPortfolioStress, path, key)
			if d.BaseValues[key] != nil || d.ByClass[key].Same {
				t.Fatalf("the classes agree: %v", d.BaseValues[key])
			}
			req.Values[key] = rows
			text, _ := saveText(t, s, req)
			b, l := classRates(t, dir, path)
			if !strings.Contains(b, "A, value: 0.03") && !strings.Contains(b, "[A], value: 0.03") || !strings.Contains(b, "BBB, value: 0.0015") || !strings.HasSuffix(b, "{value: 0.0020}]") || !strings.HasSuffix(l, loans) || strings.Contains(l, "0.0015") {
				t.Errorf("runs bonds %s\nloans %s\nfile\n%s", b, l, text)
			}
			d, req = openRows(t, s, docPortfolioStress, path, key)
			for _, r := range asList(d.Values[key]) {
				m := r.(map[string]any)
				if w := m["when"].(map[string]any); !slices.Contains(asList(w["rating"]), any("A")) && w["rating"] != "A" && m["value"] != nil {
					t.Errorf("a row left on Base shows %v", m)
				}
			}
			if again, _ := saveText(t, s, req); again != text {
				t.Errorf("an untouched save rewrote it:\n%s\nwas\n%s", again, text)
			}
			// Default on Any other: 0 for every holding no row takes.
			req.Values[key] = []any{row("A", 0.03), row("", nil)}
			req.KeptRules = map[string][]string{key: {restRule}}
			text, _ = saveText(t, s, req)
			if b, l := classRates(t, dir, path); strings.Contains(b+l, "0.001") || strings.Contains(b, "BBB") {
				t.Errorf("Default runs bonds %s\nloans %s\nfile\n%s", b, l, text)
			}
		})
	}
	t.Run("agree, then differ", func(t *testing.T) {
		s, dir, files := sn1bTwoClasses(t)
		path, file := files["portfolio"], filepath.Join(dir, "assets", "loans_assumptions.yaml")
		was := string(readFile(t, file))
		same := "{rating: AAA, value: 0.0001}, {rating: AA, value: 0.0002}, {rating: A, value: 0.0005}, {rating: BBB, value: 0.0015}, {rating: BB, value: 0.0060}, {value: 0.0020}"
		writeTestFile(t, file, strings.Replace(was, "{rate: 0.001}", "{rate: ["+same+"]}", 1))
		d, req := openRows(t, s, docPortfolioStress, path, key)
		req.Values[key] = withRow(t, d.BaseValues[key], "A", 0.03)
		text, _ := saveText(t, s, req)
		writeTestFile(t, file, was)
		if _, l := classRates(t, dir, path); !strings.HasSuffix(l, loans) || strings.Contains(l, "0.0015") {
			t.Errorf("the loans run %s", l)
		}
		d, req = openRows(t, s, docPortfolioStress, path, key)
		if n := len(asList(d.Values[key])); n != 2 {
			t.Errorf("the page shows %v", d.Values[key])
		}
		if again, _ := saveText(t, s, req); again != text {
			t.Errorf("an untouched save rewrote it:\n%s\nwas\n%s", again, text)
		}
		req.Values[key] = append([]any{row("BB", 0.07)}, asList(d.Values[key])...)
		text, _ = saveText(t, s, req)
		if b, l := classRates(t, dir, path); !strings.HasSuffix(l, loans) || !strings.Contains(b, "BBB, value: 0.0015") || strings.Count(text, "rating:") != 2 {
			t.Errorf("another row typed: bonds %s\nloans %s\nfile\n%s", b, l, text)
		}
	})
}

// A stress's sale priority, by rules its own editor writes, leaves the rules
// it does not change to the portfolio.
func TestAssetRowsSalePriority(t *testing.T) {
	s, files := sn1bStresses(t)
	path := files["portfolio"]
	port := filepath.Join(filepath.Dir(filepath.Dir(path)), "assets", "portfolio_assumptions.yaml")
	writeTestFile(t, port, strings.TrimRight(string(readFile(t, port)), "\n")+"\nsale_priority: [{rating: AAA, value: 1}, {rating: BBB, value: never}, {value: 2}]\n")
	const key = "sale_priority"
	d, req := openRows(t, s, docPortfolioStress, path, key)
	req.Values[key] = withRow(t, d.BaseValues[key], "AAA", 5)
	text, _ := saveText(t, s, req)
	if !strings.Contains(text, "from_base: true}") || strings.Contains(text, "never") {
		t.Errorf("not the one rule changed:\n%s", text)
	}
	d, req = openRows(t, s, docPortfolioStress, path, key)
	if want := withRow(t, d.BaseValues[key], "AAA", 5); !sameRows(d.Values[key], want) {
		t.Errorf("the page shows %v, want %v", d.Values[key], want)
	}
	if again, _ := saveText(t, s, req); again != text {
		t.Errorf("an untouched save rewrote it:\n%s", again)
	}
}

// An every-portfolio file replaces a rule list whole: rows left to a base are
// refused, as in an every-product file.
func TestAllPortfoliosTakesNoRowsOnBase(t *testing.T) {
	s, files := sn1bStresses(t)
	path := files["all"]
	writeTestFile(t, path, string(readFile(t, path))+"defaults: {rate: [{rating: A, value: 0.03}, {from_base: true}]}\n")
	if err := s.checkAllPortfolios(path); err == nil || !strings.Contains(err.Error(), "from_base is not allowed in an all-portfolios file") {
		t.Errorf("got %v", err)
	}
}

// Over a class whose rates are a table, the rows left on Base are the table's,
// its later changes too, as by hand.
func TestAssetRowsOverTable(t *testing.T) {
	s, files := sn1bStresses(t)
	path := files["portfolio"]
	dir := filepath.Dir(filepath.Dir(path))
	sens, rates, class := filepath.Join(dir, "sensitivities.yaml"), filepath.Join(dir, "assets", "rates.csv"), filepath.Join(dir, "assets", "bonds_assumptions.yaml")
	table := func(a, bbb string) {
		writeTestFile(t, rates, "rating,value\nAAA,0.0001\nAA,0.0002\nA,"+a+"\nBBB,"+bbb+"\nBB,0.006\n")
	}
	table("0.0005", "0.0015")
	writeTestFile(t, class, "format_version: 3\ninvestment_expense: 0.001\ndefaults: {rate: {from_table: rates.csv}}\n")
	const key = "defaults.rate"
	blank := string(readFile(t, path))
	d, req := openRows(t, s, docPortfolioStress, path, key)
	whole, _ := asList(d.BaseValues[key])[0].(map[string]any)["raw"].(map[string]any)
	// As the page sends rows of which some read a table.
	req.Values[key] = []any{map[string]any{"when": map[string]any{}, "raw": []any{map[string]any{"rating": "A", "value": 0.03}, map[string]any{"rating": "BBB", "from_table": whole["from_table"]}, whole}}}
	text, _ := saveText(t, s, req)
	if strings.Contains(text, "rates.csv") || !strings.Contains(text, "{from_base: true}") {
		t.Errorf("saved:\n%s", text)
	}
	_, req = openRows(t, s, docPortfolioStress, path, key)
	if again, _ := saveText(t, s, req); again != text {
		t.Errorf("an untouched save rewrote it:\n%s", again)
	}
	before := assetEnd(t, dir, sens, "up")
	table("0.0005", "0.05")
	after := assetEnd(t, dir, sens, "up")
	writeTestFile(t, path, blank)
	table("0.03", "0.05")
	if want := assetEnd(t, dir, sens, "up"); after != want || after == before {
		t.Errorf("runs %s, by hand %s, before %s", after, want, before)
	}
}

// rowValue is the text of what a merged file's rules give a rating at key.
func rowValue(t *testing.T, doc *yamlx.Node, key, rating string) string {
	t.Helper()
	list := doc.At(key)
	if list == nil {
		return "left out"
	}
	if list.Kind != yamlx.SeqNode || len(list.Items) == 0 || list.Items[0].Kind != yamlx.MapNode {
		return list.Flow()
	}
	for _, r := range list.Items {
		if w := r.Get("rating"); w == nil || strings.Contains(" "+strings.Trim(w.Flow(), "[]")+",", " "+rating+",") {
			return r.Get("value").Flow()
		}
	}
	return "no rule"
}

// Every other varied value of a stress and a strategy variant, as the default
// rate: one rating's row typed on the page is saved alone, the others are the
// class's or strategy's, its later changes too, and the page shows them.
func TestAssetRowsEveryKey(t *testing.T) {
	const bonds, loans, strategy = "assets/bonds_assumptions.yaml", "assets/loans_assumptions.yaml", "strategies/starter_fixed.yaml"
	ext := map[string]string{"trigger": "0.01", "share": "0.5", "months": "24"}
	for _, c := range []struct {
		key, base     string
		aaa, bbb, now string // the base's AAA and BBB, and its later BBB
		a             any    // typed on the page
	}{
		{"investment_expense", bonds, "0.001", "0.002", "0.003", 0.004},
		{"calls.threshold", bonds, "0.01", "0.02", "0.03", 0.04},
		{"prepayment.cpr", loans, "[0.01, 0.02]", "[0.03]", "[0.05, 0.06]", []any{0.07}},
		{"extension.trigger", loans, "0.01", "0.02", "0.03", 0.04},
		{"extension.share", loans, "0.1", "0.2", "0.3", 0.4},
		{"extension.months", loans, "12", "24", "36", 48.0},
		{"extension.refinance_term_years", loans, "5", "10", "15", 20.0},
		{"bought_assets.investment_expense", strategy, "0.001", "0.002", "0.003", 0.004},
		{"bought_assets.sale_priority", strategy, "1", "2", "never", 4.0},
	} {
		t.Run(c.key, func(t *testing.T) {
			s, dir, files := sn1bTwoClasses(t)
			kind, path := docPortfolioStress, files["portfolio"]
			if c.base == strategy {
				kind, path = docStrategy, files["strategy"]
			}
			base := filepath.Join(dir, c.base)
			head := "format_version: 3\n"
			if c.base == strategy {
				head, _, _ = strings.Cut(string(readFile(t, base)), "bought_assets:")
			}
			// Every class that takes the key agrees, so the page has its rows.
			write := func(bbb string) {
				rows := "[{rating: AAA, value: " + c.aaa + "}, {rating: A, value: " + c.aaa + "}, {rating: BBB, value: " + bbb + "}, {value: " + c.aaa + "}]"
				body := c.key + ": " + rows + "\n"
				if top, leaf, ok := strings.Cut(c.key, "."); ok {
					body = top + ":\n  " + leaf + ": " + rows + "\n"
					if top == "extension" {
						for k, v := range ext {
							if k != leaf {
								body += "  " + k + ": " + v + "\n"
							}
						}
					}
				}
				writeTestFile(t, base, head+body)
				if c.key == "investment_expense" {
					writeTestFile(t, filepath.Join(dir, loans), head+body)
				}
			}
			write(c.bbb)
			d, req := openRows(t, s, kind, path, c.key)
			req.Values[c.key] = withRow(t, d.BaseValues[c.key], "A", c.a)
			text, _ := saveText(t, s, req)
			if strings.Count(text, "rating:") != 1 || !strings.Contains(text, "{from_base: true}") {
				t.Fatalf("not the one row changed:\n%s", text)
			}
			write(c.now)
			d, req = openRows(t, s, kind, path, c.key)
			if want := withRow(t, d.BaseValues[c.key], "A", c.a); !sameRows(d.Values[c.key], want) {
				t.Errorf("the page shows %v, want %v", d.Values[c.key], want)
			}
			if again, _ := saveText(t, s, req); again != text {
				t.Errorf("an untouched save rewrote it:\n%s", again)
			}
			// As the run loads it.
			doc, err := (*yamlx.Node)(nil), error(nil)
			if kind == docStrategy {
				doc, _, _, err = yamlx.LoadMergedWith(path, assets.FileOptions(assets.StrategyPathKeys, nil))
			} else {
				layers, e := runner.PortfolioOverrideLayers(path, filepath.Join(dir, "assets", "portfolio_assumptions.yaml"))
				if e != nil {
					t.Fatal(e)
				}
				doc, _, _, err = yamlx.LoadMergedWith(base, assets.FileOptions(nil, assets.ClassLayers(layers)))
			}
			if err != nil {
				t.Fatal(err)
			}
			typed := jsonText(t, c.a)
			for rating, want := range map[string]string{"AAA": c.aaa, "A": typed, "BBB": c.now, "BB": c.aaa} {
				if got := rowValue(t, doc, c.key, rating); strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(want, " ", "") {
					t.Errorf("%s runs at %s, want %s", rating, got, want)
				}
			}
		})
	}
}

func jsonText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A stress an earlier version saved with every row copied: a row edited in it
// is saved and the others stay the stress's own, for they cannot be told from
// typed ones, until Base is picked for them: they then follow the portfolio.
func TestAssetRowsOldListEdited(t *testing.T) {
	s, dir, files := sn1bTwoClasses(t)
	path, key := files["portfolio"], "investment_expense"
	write := func(aa, bbb string) {
		body := "format_version: 3\ninvestment_expense: [{rating: AA, value: " + aa + "}, {rating: BBB, value: " + bbb + "}, {value: 0.001}]\n"
		writeTestFile(t, filepath.Join(dir, "assets", "bonds_assumptions.yaml"), body)
		writeTestFile(t, filepath.Join(dir, "assets", "loans_assumptions.yaml"), body)
	}
	write("0.002", "0.003")
	writeTestFile(t, path, string(readFile(t, path))+"investment_expense: [{rating: AA, value: 0.002}, {rating: BBB, value: 0.003}, {value: 0.01}]\n")
	write("0.002", "0.004") // the portfolio changed BBB since
	d, req := openRows(t, s, docPortfolioStress, path, key)
	req.Values[key] = withRow(t, d.Values[key], "", 0.02)
	text, _ := saveText(t, s, req)
	if strings.Count(text, "rating:") != 2 || strings.Contains(text, "from_base") || !strings.Contains(text, "{value: 0.02}") {
		t.Errorf("not the one row edited:\n%s", text)
	}
	d, req = openRows(t, s, docPortfolioStress, path, key)
	held := d.HeldRules[key]
	if len(held) != 1 { // AA: BBB's value is not the portfolio's
		t.Fatalf("held %v", d.HeldRules)
	}
	req.ReleasedRules = map[string][]string{key: {held[0].ID}}
	text, _ = saveText(t, s, req)
	write("0.005", "0.006")
	layers, err := runner.PortfolioOverrideLayers(path, filepath.Join(dir, "assets", "portfolio_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(dir, "assets", "bonds_assumptions.yaml"), assets.FileOptions(nil, assets.ClassLayers(layers)))
	if err != nil {
		t.Fatal(err)
	}
	for rating, want := range map[string]string{"AA": "0.005", "BBB": "0.003", "A": "0.02"} {
		if got := rowValue(t, doc, key, rating); got != want {
			t.Errorf("%s runs at %s, want %s:\n%s", rating, got, want, text)
		}
	}
}

// A stress over another stress: rows left on Base in both are the class's, a
// row typed in either is that one's, on a save and in the run.
func TestAssetRowsStressOverStress(t *testing.T) {
	s, files := sn1bStresses(t)
	path, key := files["portfolio"], "defaults.rate"
	dir := filepath.Dir(filepath.Dir(path))
	sens, blank := filepath.Join(dir, "sensitivities.yaml"), string(readFile(t, path))
	writeTestFile(t, filepath.Join(dir, "sens", "middle.yaml"), blank+"defaults:\n  rate: [{rating: A, value: 0.03}, {from_base: true}]\n")
	head, _, _ := strings.Cut(blank, "extends:")
	writeTestFile(t, path, head+"extends: middle.yaml\n")
	_, req := openRows(t, s, docPortfolioStress, path, key)
	req.Values[key] = append([]any{map[string]any{"when": map[string]any{"rating": "BB"}, "value": 0.07}}, asList(jsonRound(req.Values[key]))...)
	text, _ := saveText(t, s, req)
	if strings.Count(text, "rating:") != 1 || !strings.Contains(text, "{from_base: true}") {
		t.Errorf("not the one row typed:\n%s", text)
	}
	_, req = openRows(t, s, docPortfolioStress, path, key)
	if again, _ := saveText(t, s, req); again != text {
		t.Errorf("an untouched save rewrote it:\n%s", again)
	}
	class := filepath.Join(dir, "assets", "bonds_assumptions.yaml")
	writeTestFile(t, class, strings.Replace(string(readFile(t, class)), "BBB, value: 0.0015", "BBB, value: 0.05", 1))
	got := assetEnd(t, dir, sens, "up")
	writeTestFile(t, path, blank+"defaults:\n  rate: [{rating: AAA, value: 0.0001}, {rating: AA, value: 0.0002}, {rating: A, value: 0.03}, {rating: BBB, value: 0.05}, {rating: BB, value: 0.07}, {value: 0.002}]\n")
	if want := assetEnd(t, dir, sens, "up"); got != want {
		t.Errorf("runs %s, by hand %s", got, want)
	}
}

// The class's list has a rule that reads its own table, in the class's
// folder; the stress is in another. Its rows on Base read that table, found
// from the class's folder, and its later changes.
func TestAssetRowsOverRuleTable(t *testing.T) {
	s, files := sn1bStresses(t)
	path, key := files["portfolio"], "defaults.rate"
	dir := filepath.Dir(filepath.Dir(path))
	sens, class, blank := filepath.Join(dir, "sensitivities.yaml"), filepath.Join(dir, "assets", "bonds_assumptions.yaml"), string(readFile(t, path))
	if filepath.Dir(path) == filepath.Dir(class) {
		t.Fatal("one folder")
	}
	table := func(bbb string) {
		writeTestFile(t, filepath.Join(dir, "assets", "own.csv"), "rating,value\nBBB,"+bbb+"\nBB,0.006\n")
	}
	table("0.0015")
	writeTestFile(t, class, "format_version: 3\ninvestment_expense: 0.001\ndefaults: {rate: [{rating: [AAA, AA, A], value: 0.0002}, {kind: bonds, from_table: own.csv}, {value: 0.002}]}\n")
	d, req := openRows(t, s, docPortfolioStress, path, key)
	rows := asList(jsonRound(d.BaseValues[key]))
	raw := asList(rows[0].(map[string]any)["raw"])
	req.Values[key] = []any{map[string]any{"when": map[string]any{}, "raw": append([]any{map[string]any{"rating": "A", "value": 0.03}}, raw...)}}
	text, _ := saveText(t, s, req)
	if strings.Contains(text, "own.csv") || !strings.Contains(text, "{from_base: true}") {
		t.Errorf("saved:\n%s", text)
	}
	_, req = openRows(t, s, docPortfolioStress, path, key)
	if again, _ := saveText(t, s, req); again != text {
		t.Errorf("an untouched save rewrote it:\n%s", again)
	}
	before := assetEnd(t, dir, sens, "up")
	table("0.05")
	after := assetEnd(t, dir, sens, "up")
	writeTestFile(t, path, blank+"defaults: {rate: [{rating: A, value: 0.03}, {rating: [AAA, AA], value: 0.0002}, {rating: BBB, value: 0.05}, {rating: BB, value: 0.006}, {value: 0}]}\n")
	if want := assetEnd(t, dir, sens, "up"); after != want || after == before {
		t.Errorf("runs %s, by hand %s, before %s", after, want, before)
	}
}
