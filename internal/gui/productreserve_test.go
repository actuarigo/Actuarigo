package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
)

// offered is the values of a dropdown's entries.
func offered(cs []reserveChoice) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Value
	}
	return out
}

// The methods the product page offers agree with each method's CheckLine
// for every product type, with and without cash values: built with no keys
// (reserves.New) for every method but us_stat; us_stat without a settings
// file by whether it has a method for the product, and with the fixture's
// file by that basis's CheckLine (its bands). None is always offered, and
// every method not offered is refused, with words that name no key.
func TestReserveOffersAgreeWithCheckLine(t *testing.T) {
	stat, err := reserves.NewStatutory(filepath.Join("..", "..", "testdata", "us_stat", "fixture_basis.yaml"), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(reserveChoices) != len(reserves.Methods())+1 {
		t.Fatalf("the dropdown's entries %v are not None and every method %v", reserveChoices, reserves.Methods())
	}
	for _, p := range products {
		for _, cv := range []bool{false, true} {
			for _, withFile := range []bool{false, true} {
				var b *reserves.Basis
				if withFile {
					b = stat
				}
				got, refused := reserveOffers(p.ID, cv, b)
				vals := offered(got)
				if len(vals) == 0 || vals[0] != "" {
					t.Errorf("%s: None is not first: %v", p.ID, vals)
				}
				for _, m := range reserves.Methods() {
					var want error
					switch {
					case m == "us_stat" && withFile:
						want = stat.CheckLine(p.ID, cv)
					case m == "us_stat":
						if projection.ProductLabel(p.ID) == "" {
							t.Fatalf("product %s", p.ID)
						}
						want = reserves.CheckProduct(m, p.ID, cv)
					default:
						nb, err := reserves.New(projection.ReserveSetting{Method: m}, false)
						if err != nil {
							t.Fatal(err)
						}
						want = nb.CheckLine(p.ID, cv)
					}
					if slices.Contains(vals, m) != (want == nil) {
						t.Errorf("%s (cash values %v, settings file %v): %s offered %v, CheckLine %v", p.ID, cv, withFile, m, slices.Contains(vals, m), want)
					}
					i := slices.IndexFunc(refused, func(c reserveChoice) bool { return c.Value == m })
					if (i >= 0) == (want == nil) {
						t.Errorf("%s: %s refused %v, CheckLine %v", p.ID, m, i >= 0, want)
					}
					if i >= 0 && (refused[i].Small == "" || strings.Contains(refused[i].Small, "reserve_method") || strings.Contains(refused[i].Small, m)) {
						t.Errorf("%s: %s refused as %q", p.ID, m, refused[i].Small)
					}
				}
			}
		}
	}
}

// GET /api/product/reserve: a deferred annuity is offered every method; a
// term product with no nonforfeiture basis neither account value nor cash
// value; a settings file named on the line is read, a missing one is the
// red line and one picked on the page (picked=1) is read in its place.
func TestProductReserveEndpoint(t *testing.T) {
	s, model := projectionsModel(t)
	stat, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "us_stat", "fixture_basis.yaml"))
	proj := filepath.Join(model, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	text := strings.Replace(string(raw), "assumptions: t.yaml}", "assumptions: t.yaml, statutory_basis: no_such_basis.yaml}", 1)
	if err := os.WriteFile(proj, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	ask := func(query string) productReserveResp {
		t.Helper()
		w := httptest.NewRecorder()
		handle(s.productReserve)(w, httptest.NewRequest("GET", "/api/product/reserve?"+query, nil))
		var r productReserveResp
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body)
		}
		return r
	}
	fda := ask("line=fda")
	if got := offered(fda.Methods); !slices.Equal(got, []string{"", "pv_cash_flows", "account_value", "cash_value", "us_stat"}) || !fda.Legacy || fda.Statutory != nil {
		t.Errorf("fda: %v legacy %v statutory %+v", got, fda.Legacy, fda.Statutory)
	}
	// The run file names no nonforfeiture basis.
	term := ask("line=term")
	if got := offered(term.Methods); !slices.Equal(got, []string{"", "pv_cash_flows", "us_stat"}) {
		t.Errorf("term: %v", got)
	}
	if term.Statutory == nil || !strings.Contains(term.Statutory.Error, "no_such_basis.yaml cannot be found") {
		t.Errorf("term's missing settings file: %+v", term.Statutory)
	}
	picked := ask("line=term&picked=1&statutory_basis=" + stat)
	if picked.Statutory == nil || picked.Statutory.Error != "" || picked.Statutory.Note != "" || picked.Statutory.Name != "fixture_basis.yaml" {
		t.Errorf("term's picked settings file: %+v", picked.Statutory)
	}
	if none := ask("line=term&picked=1&statutory_basis="); none.Statutory != nil {
		t.Errorf("term with its settings file taken away: %+v", none.Statutory)
	}
	spia := ask("line=spia")
	if slices.Contains(offered(spia.Methods), "cash_value") {
		t.Errorf("spia is offered cash value: %v", offered(spia.Methods))
	}
	w := httptest.NewRecorder()
	handle(s.productReserve)(w, httptest.NewRequest("GET", "/api/product/reserve?line=nope", nil))
	if w.Code != 404 {
		t.Errorf("an unknown product: %d", w.Code)
	}
}
