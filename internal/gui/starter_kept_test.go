package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The starter portfolio is set up on files already there only when an
// earlier starter left them: never on a file a portfolio of the model reads
// (its assets would count twice), nor on the user's own files of the same
// names. Refused, nothing changes; another name still works, and each
// holdings file is then read by one portfolio.
func TestStartPortfolioOnKeptFiles(t *testing.T) {
	post := func(s *Server, body string) (bool, *keptFiles) {
		t.Helper()
		rec := httptest.NewRecorder()
		handle(s.starterAssets)(rec, httptest.NewRequest("POST", "/api/assets/starter", strings.NewReader(body)))
		var resp struct {
			OK     bool       `json:"ok"`
			Kept   *keptFiles `json:"kept"`
			Errors []string   `json:"errors"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		if !resp.OK && resp.Kept == nil {
			t.Logf("refused: %q", resp.Errors)
		}
		return resp.OK, resp.Kept
	}
	cutPortfolios := func(proj string) string { // the starter removed, its files kept
		i := strings.Index(proj, "asset_portfolios:")
		j := strings.Index(proj[i:], "asset_strategies:")
		if i < 0 || j < 0 {
			t.Fatalf("the model:\n%s", proj)
		}
		return proj[:i] + proj[i+j:]
	}
	const own = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\n" +
		"MINE,fixed,700000,700000,700000,0.0300,2,2031-01-31,,,AA,\n"
	mine := func(proj string) string {
		return strings.NewReplacer("name: starter\n", "name: mine\n", "name: Bonds", "name: Own bonds").Replace(proj)
	}
	for _, tc := range []struct {
		name     string
		proj     func(string) string
		holdings string            // "" as the starter left them
		names    map[string]string // files moved
		usable   bool
	}{
		{name: "left by an earlier starter", proj: cutPortfolios, usable: true},
		{name: "read by the user's portfolio", proj: mine},
		{name: "only the holdings read by it", proj: func(p string) string {
			return strings.NewReplacer("layout: formats/assets/starter_bonds.yaml", "layout: mine.yaml",
				"assets/bonds_assumptions.yaml", "mine_bonds.yaml", "assets/portfolio_assumptions.yaml", "mine_portfolio.yaml",
				"file: assets/holdings.csv", "file: ./formats/../assets/holdings.csv").Replace(mine(p))
		}},
		{name: "the user's holdings, read by none", proj: cutPortfolios, holdings: own},
		{name: "holdings in other columns", proj: cutPortfolios, holdings: "id,par\nT1,100\n"},
		{name: "none of the starter's own names", proj: cutPortfolios, names: map[string]string{
			"formats/assets/starter_bonds.yaml": "formats/assets/x.yaml", "strategies/starter_fixed.yaml": "strategies/x.yaml"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, model := starterModel(t, "2026-01-31", "", nil)
			if ok, _ := post(s, "{}"); !ok {
				t.Fatal("not started")
			}
			at := func(n string) string { return filepath.Join(model, filepath.FromSlash(n)) }
			before := read(t, at("projection.yaml"))
			proj := tc.proj(before)
			if proj == before {
				t.Fatal("the model did not change: the test shows nothing")
			}
			os.WriteFile(at("projection.yaml"), []byte(proj), 0o644)
			if tc.holdings != "" {
				os.WriteFile(at(starterHoldings), []byte(tc.holdings), 0o644)
			}
			for from, to := range tc.names {
				if err := os.Rename(at(from), at(to)); err != nil {
					t.Fatal(err)
				}
			}
			holdings := read(t, at(starterHoldings))
			ok, kept := post(s, "{}")
			if ok || kept == nil || kept.Usable != tc.usable {
				t.Fatalf("Start answers %v, %+v", ok, kept)
			}
			if tc.usable {
				if ok, _ := post(s, `{"use_kept": true}`); !ok {
					t.Error("the starter's own files are refused")
				}
				return
			}
			if ok, kept := post(s, `{"use_kept": true}`); ok || kept == nil || kept.Usable {
				t.Errorf("use_kept answers %v, %+v", ok, kept)
			}
			if read(t, at("projection.yaml")) != proj || read(t, at(starterHoldings)) != holdings {
				t.Error("a refused start changed the model or the holdings")
			}
			if tc.names != nil { // its strategy's file is gone: nothing more to load
				return
			}
			if ok, _ := post(s, `{"name": "starter_2"}`); !ok {
				t.Fatal("not started under another name")
			}
			if read(t, at(starterHoldings)) != holdings {
				t.Error("the holdings changed")
			}
			ps, _, err := modelAssets(s.files(), at("projection.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]string{}
			for _, p := range ps {
				for _, f := range p.holdings() {
					full := resolve(model, f.File)
					if other := seen[full]; other != "" {
						t.Errorf("%s is read by %s and %s", f.File, other, p.Name)
					}
					seen[full] = p.Name
				}
			}
			if tc.name == "read by the user's portfolio" {
				if set, err := projection.LoadSettings(at("projection.yaml")); err != nil || len(set.Portfolios) != 2 {
					t.Errorf("the model does not load with both: %v", err)
				}
			}
		})
	}
}

// The name suggested: numbered on from a copy's, a longer number the name's own.
func TestFreeName(t *testing.T) {
	for name, want := range map[string]string{"fda_nb": "fda_nb_2", "term_nb_2": "term_nb_3", "term_10": "term_10_2"} {
		if got := freeName(name, func(n string) bool { return n != "term_nb_2" }); got != want {
			t.Errorf("%s gives %s, not %s", name, got, want)
		}
	}
}
