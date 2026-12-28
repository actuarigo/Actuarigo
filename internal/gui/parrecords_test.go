package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// act158Server is a model whose endowment line is participating
// (endowment_par.yaml, its records holding dividend options, paid-up
// additions and accumulations) and a sensitivity over it at p.
func act158Server(t *testing.T, td, p string) *Server {
	t.Helper()
	return act158ServerOn(t, td, p, "endowment_par.yaml")
}

// act158ServerOn is act158Server with the line on base.
func act158ServerOn(t *testing.T, td, p, base string) *Server {
	t.Helper()
	proj := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nscenarios: {interest: interest_scenarios_3.yaml, run: 1}\n" +
		"lines_of_business:\n  - name: endowment\n    product: endowment\n    reserve_method: pv_cash_flows\n    inforce: modelpoints_endowment_par.csv\n    inforce_layout: inforce/actuarigo_par.yaml\n    assumptions: " + base + "\n"
	os.WriteFile(filepath.Join(td, "act158_projection.yaml"), []byte(proj), 0o644)
	os.WriteFile(filepath.Join(td, "act158_sensitivities.yaml"), []byte("format_version: 2\n\nsensitivities:\n  - name: act158\n    lines:\n      endowment: "+p+"\n"), 0o644)
	run := filepath.Join(td, "act158_run.yaml")
	os.WriteFile(run, []byte("projection: act158_projection.yaml\nsensitivities: act158_sensitivities.yaml\n"), 0o644)
	return &Server{prefs: prefs{RunFile: run}}
}

// A sensitivity file over a participating line that loads and runs is
// kept that way (ACT-158): dividends switched off, or a reversionary bonus
// the records' dividend options cannot take, are refused with the records'
// reason and the file is put back byte for byte; a save the records take
// is kept.
func TestSensitivityParRecordsRefused(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "sens", "act158.yaml")
	const runnable = "format_version: 2\n\nextends: ../endowment_par.yaml\ndividends:\n  first_dividend_year: 3\n"
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(runnable), 0o644)
	s := act158Server(t, td, p)
	d := apiGetDoc(t, s, docLiability, p, "endowment")

	for _, c := range []struct {
		name string
		edit func(req *docReq)
		want string
	}{
		{"off", func(req *docReq) {
			for k := range req.Values {
				if strings.HasPrefix(k, "dividends.") {
					req.Values[k] = nil
					req.Overrides = append(req.Overrides, k)
				}
			}
		}, "need a line with a dividends block"},
		// The other method's keys left in force (K55's file): refused as
		// the loader refuses mixed methods.
		{"mixed", func(req *docReq) { bonusOver(req, false) }, "applies to method: scale only"},
		// The scale's keys removed, as the page removes them: the records'
		// dividend options are what refuse it.
		{"bonus", func(req *docReq) { bonusOver(req, true) }, "is for scale dividends"},
	} {
		t.Run(c.name, func(t *testing.T) {
			req := reqFrom(d, "endowment")
			req.Line = "endowment"
			c.edit(&req)
			fi0, _ := os.Stat(p)
			out := apiSaveDoc(t, s, req)
			if out["saved"] != false || !strings.Contains(strings.Join(anyStrings(out["errors"]), " "), c.want) {
				t.Fatalf("saved %v, errors %v; want refused with %q", out["saved"], out["errors"], c.want)
			}
			if raw, _ := os.ReadFile(p); string(raw) != runnable {
				t.Fatalf("a refused save changed the file:\n%s", raw)
			}
			// Refused before the write: the file never replaced, not even
			// for a moment (an atomic write and restore is a new file).
			if fi1, _ := os.Stat(p); !os.SameFile(fi0, fi1) || !fi1.ModTime().Equal(fi0.ModTime()) {
				t.Fatal("a refused save wrote the file and put it back")
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".*.check")); len(left) > 0 {
				t.Fatalf("the check left %v", left)
			}
		})
	}

	// The records take a scale with a later first year: kept.
	req := reqFrom(d, "endowment")
	req.Line = "endowment"
	req.Values["dividends.first_dividend_year"] = []any{map[string]any{"when": map[string]any{}, "value": 5}}
	if out := apiSaveDoc(t, s, req); out["saved"] != true || out["ok"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "first_dividend_year: 5") {
		t.Fatalf("saved:\n%s", raw)
	}
}

// A file that did not load before the save is not held to loading after
// it: the refusal keeps a runnable file runnable, it does not trap one
// that already was not.
func TestSensitivityParRecordsBrokenBefore(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "sens", "act158.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../endowment_par.yaml\ndividends: ~\n"), 0o644)
	s := act158Server(t, td, p)
	d := apiGetDoc(t, s, docLiability, p, "endowment")
	req := reqFrom(d, "endowment")
	req.Line = "endowment"
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("an untouched save of a file the records already refused was refused: %v", out["errors"])
	}
}

// bonusOver switches a request to reversionary bonus with one rate typed;
// masked, every other dividends key is removed from the base.
func bonusOver(req *docReq, masked bool) {
	if masked {
		for k := range req.Values {
			if strings.HasPrefix(k, "dividends.") && !strings.HasPrefix(k, "dividends.bonus.") {
				req.Values[k] = nil
				req.Overrides = append(req.Overrides, k)
			}
		}
	}
	req.Values["dividends.method"] = "reversionary_bonus"
	req.Values["dividends.bonus.rate_by_policy_year"] = []any{map[string]any{"when": map[string]any{}, "value": []any{0.025}}}
	req.Overrides = append(req.Overrides, "dividends.method", "dividends.bonus.rate_by_policy_year")
}

// The refusal is the dividends' (ACT-158): an edit that leaves the
// dividends as they are and the file not loading is still written and
// listed, as any product file's.
func TestSensitivityOtherEditStillListed(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "sens", "act158.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../endowment_par.yaml\ndividends:\n  first_dividend_year: 3\n"), 0o644)
	s := act158Server(t, td, p)
	d := apiGetDoc(t, s, docLiability, p, "endowment")
	req := reqFrom(d, "endowment")
	req.Line = "endowment"
	req.Values["mortality.table"] = []any{map[string]any{"when": map[string]any{}, "value": "missing.csv"}}
	req.Overrides = append(req.Overrides, "mortality.table")
	out := apiSaveDoc(t, s, req)
	if out["saved"] != true || out["ok"] != false {
		t.Fatalf("saved %v, ok %v: want written and listed", out["saved"], out["ok"])
	}
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "missing.csv") || !strings.Contains(string(raw), "first_dividend_year: 3") {
		t.Fatalf("wrote:\n%s", raw)
	}
}

// A base its own records cannot run (dividends off over participating
// records): the sensitivity that turned them on goes back to Base, as the
// base is (the sweep's case ii); it is not refused for the base's state.
func TestSensitivityBaseNotRefused(t *testing.T) {
	td := copyTree(t)
	os.WriteFile(filepath.Join(td, "endowment_off.yaml"), []byte("format_version: 2\n\nextends: endowment_par.yaml\ndividends: ~\n"), 0o644)
	p := filepath.Join(td, "sens", "act158.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../endowment_off.yaml\ndividends:\n  method: scale\n  scale: {table: ../par/div_scale_wl.csv}\n"), 0o644)
	s := act158ServerOn(t, td, p, "endowment_off.yaml")
	d := apiGetDoc(t, s, docLiability, p, "endowment")
	req := reqFrom(d, "endowment")
	req.Line = "endowment"
	req.Overrides = slices.DeleteFunc(slices.Clone(req.Overrides), func(k string) bool { return strings.HasPrefix(k, "dividends.") })
	for k := range req.Values {
		if strings.HasPrefix(k, "dividends.") {
			req.Values[k] = d.BaseValues[k]
		}
	}
	out := apiSaveDoc(t, s, req)
	if out["saved"] != true {
		t.Fatalf("Base refused: %v", out["errors"])
	}
	if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "dividends") {
		t.Fatalf("Base wrote:\n%s", raw)
	}
}
