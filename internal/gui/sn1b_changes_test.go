package gui

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SN1b §4: what each asset stress changes, in rows of words: by where it
// applies, the class page's section and label, the change, and the
// field's place; no engine key.
func TestAssetChangesWords(t *testing.T) {
	s, sp, _ := sn1bChangesModel(t)
	get := func(name string) []changeRow { return sn1bChanges(t, s, sp, name) }
	h := func(name, rest, key string) string { return sensHref(name, rest, key) }
	want := map[string][]changeRow{
		"every": {{Where: "Every portfolio", Section: "Credit", Key: "defaults.rate", Label: "Net default rate", Text: "× 1.5", Href: h("every", "portfolios/class/bonds/credit", "defaults.rate")}},
		"up": {
			{Where: "starter", Section: "Investment expenses", Key: "investment_expense", Label: "Investment expense", Text: "0.3%", Href: h("up", "portfolio/starter/class/bonds/expenses", "investment_expense")},
			{Where: "starter", Section: "Ratings and defaults", Key: "defaults.method", Label: "Default method", Text: "Par write-off → Haircut", Href: h("up", "portfolio/starter", "defaults.method")},
			{Where: "starter", Section: "Prepayments", Key: "prepayment.cpr", Label: "Prepayment rate (CPR)", Text: "× 2", Href: h("up", "portfolio/starter/class/cml/prepayments", "prepayment.cpr")},
		},
		"variant": {
			{Where: "Strategy", Section: "Strategy", Label: "Strategy", Text: "starter_fixed → a variant: buys 60% 5-year BBB, 40% 10-year A instead of 60% 10-year A, 40% 5-year BBB", Href: h("variant", "strategy", "")},
			{Where: "Strategy", Key: "weights", Label: "Share", Text: "60% 10-year A, 40% 5-year BBB → 60% 5-year BBB, 40% 10-year A", Href: h("variant", "strategy", "weights")},
			{Where: "Strategy", Key: "min_trade", Label: "Smallest trade", Text: "1000 → 2000", Href: h("variant", "strategy", "min_trade")},
		},
		"fin":  {{Where: "Financials", Key: "initial_surplus", Label: "Initial surplus", Text: "500000 → 300000", Href: h("fin", "financials", "initial_surplus")}},
		"hold": {{Where: "Strategy", Section: "Strategy", Label: "Strategy", Text: "starter_fixed → none: every bond held to maturity, nothing bought", Href: h("hold", "strategy", "")}},
	}
	for name, rows := range want {
		got := get(name)
		if len(got) != len(rows) {
			t.Errorf("%s: %+v", name, got)
			continue
		}
		for i, r := range rows {
			g := got[i]
			if r.Section == "" {
				r.Section = g.Section // a strategy's or the statements' own section
			}
			if g != r {
				t.Errorf("%s row %d: %+v, want %+v", name, i, g, r)
			}
		}
	}
}

// sn1bChangesModel is sn1bTwoClasses with something in each stress, and a
// strategy of none: the server, the sensitivities file and the files.
func sn1bChangesModel(t *testing.T) (*Server, string, map[string]string) {
	t.Helper()
	s, dir, files := sn1bTwoClasses(t)
	add := func(path, body string) {
		os.WriteFile(path, []byte(strings.TrimRight(sn1bText(t, path), "\n")+"\n"+body), 0o644)
	}
	add(files["all"], "defaults: {rate: {times: 1.5}}\n")
	add(files["portfolio"], "investment_expense: 0.003\nprepayment: {cpr: {times: 2}}\ndefaults: {method: haircut}\n")
	add(files["strategy"], "min_trade: 2000\nweights: {corp_a_10y: 0.4, corp_bbb_5y: 0.6}\n")
	add(files["financials"], "initial_surplus: 300000\n")
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "hold", Strategy: "none"}); out["ok"] != true {
		t.Fatal(out)
	}
	return s, filepath.Join(dir, "sensitivities.yaml"), files
}

// sn1bChanges is GET /api/sensitivities/changes for one sensitivity.
func sn1bChanges(t *testing.T, s *Server, sp, name string) []changeRow {
	t.Helper()
	rec := httptest.NewRecorder()
	q := url.Values{"path": {sp}, "name": {name}}
	handle(s.sensitivityChanges)(rec, httptest.NewRequest("GET", "/api/sensitivities/changes?"+q.Encode(), nil))
	var out struct {
		Rows     []changeRow `json:"rows"`
		Messages []message   `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 || len(out.Messages) > 0 {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out.Rows
}
