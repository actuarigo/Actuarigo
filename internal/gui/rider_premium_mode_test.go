package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// riderModeCopy is the riders preneed fixture copied with its rider
// tables, its ADB rider given mode (none: no premium_mode).
func riderModeCopy(t *testing.T, mode string) string {
	t.Helper()
	path := fieldCopy(t, "riders_preneed.yaml")
	td := filepath.Dir(path)
	if err := os.MkdirAll(filepath.Join(td, "riders"), 0o755); err != nil {
		t.Fatal(err)
	}
	des, err := os.ReadDir("../../testdata/riders")
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range des {
		raw, err := os.ReadFile(filepath.Join("../../testdata/riders", de.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(td, "riders", de.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if mode != "" {
		const rate = "    premium_per_1000: {table: riders/adb_prem_per_1000.csv}\n"
		raw, _ := os.ReadFile(path)
		s := strings.Replace(string(raw), rate, rate+"    premium_mode: "+mode+"\n", 1)
		if s == string(raw) {
			t.Fatal("the riders fixture changed")
		}
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{}); err != nil {
		t.Fatalf("the seeded file does not load: %v", err)
	}
	return path
}

// riderSave opens the file as the page does, changes the ADB rider (the
// list's first) with edit and saves it: the answer, the file before and
// after.
func riderSave(t *testing.T, path string, edit func(adb map[string]any)) (map[string]any, []byte, []byte) {
	t.Helper()
	s := fixtureRun(t, path)
	d := apiGetDoc(t, s, docLiability, path, "preneed")
	req := reqFrom(d, "preneed")
	riders, _ := req.Values["riders"].([]any)
	if len(riders) != 2 {
		t.Fatalf("riders %v", req.Values["riders"])
	}
	adb := riders[0].(map[string]any)
	if adb["name"] != "ADB" {
		t.Fatalf("first rider %v", adb)
	}
	edit(adb)
	if req.Overrides != nil && !containsString(req.Overrides, "riders") {
		req.Overrides = append(req.Overrides, "riders")
	}
	before, _ := os.ReadFile(path)
	r := apiSaveDoc(t, s, req)
	after, _ := os.ReadFile(path)
	return r, before, after
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// K29 (ACT-157): a save that leaves a rider's premium mode with no rate
// per 1,000 (the loader refuses it) is refused, whatever the mode: the
// file is left byte for byte as it was, the answer says why in the page's
// words, and the page keeps its draft (refused). The same save without
// the mode, the rider the page's Default now makes, saves and loads.
func TestRiderModeWithoutRateRefused(t *testing.T) {
	for _, mode := range []string{"annual", "semiannual", "quarterly", "monthly"} {
		t.Run(mode, func(t *testing.T) {
			path := riderModeCopy(t, mode)
			r, before, after := riderSave(t, path, func(adb map[string]any) { delete(adb, "premium_per_1000") })
			if r["saved"] != false || r["ok"] != false || r["refused"] != true {
				t.Errorf("answer %v", r)
			}
			if !bytes.Equal(before, after) {
				t.Errorf("the file changed:\n%s", after)
			}
			if got, want := joinedErrors(r), "Premium mode of rider ADB is set with no rate per 1,000: a premium mode goes only with a rate per 1,000 (a premium charged as a share of the base premium is paid with the base's)"; got != want {
				t.Errorf("errors %q, want %q", got, want)
			}
			if !messageAt(r, "riders[].premium_mode") {
				t.Errorf("the message does not name the rider's Premium mode: %v", r["messages"])
			}
			if _, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{}); err != nil {
				t.Errorf("the file left does not load: %v", err)
			}

			r, _, after = riderSave(t, path, func(adb map[string]any) { delete(adb, "premium_per_1000"); delete(adb, "premium_mode") })
			if r["saved"] != true || r["ok"] != true {
				t.Fatalf("Default without the mode: %v", r)
			}
			if s := string(after); strings.Contains(s, "adb_prem_per_1000") || strings.Contains(s, "premium_mode") {
				t.Errorf("the rate or mode is still written:\n%s", s)
			}
			for _, kept := range []string{"claim_rate: {table: riders/adb_q.csv}", "to_age: 70", "name: WP", "premium_pct_of_base_premium: 0.06", "benefit_basis: annual_premium"} {
				if !strings.Contains(string(after), kept) {
					t.Errorf("%q lost:\n%s", kept, after)
				}
			}
			if _, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{}); err != nil {
				t.Errorf("the saved file does not load: %v", err)
			}
		})
	}
}

// A valid mode beside a rate per 1,000 saves as it was, each mode (the
// fix refuses only a mode with no rate).
func TestRiderModeWithRateSaves(t *testing.T) {
	for _, mode := range []string{"annual", "semiannual", "quarterly", "monthly"} {
		t.Run(mode, func(t *testing.T) {
			path := riderModeCopy(t, "annual")
			r, _, after := riderSave(t, path, func(adb map[string]any) { adb["premium_mode"] = mode })
			if r["saved"] != true || r["ok"] != true {
				t.Fatalf("answer %v", r)
			}
			if s := string(after); !strings.Contains(s, "premium_per_1000: {table: riders/adb_prem_per_1000.csv}") || !strings.Contains(s, "premium_mode: "+mode) {
				t.Errorf("the rate and mode:\n%s", s)
			}
			if _, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{}); err != nil {
				t.Errorf("the saved file does not load: %v", err)
			}
		})
	}
}

// The loader's refusal of a premium mode with no rate per 1,000, as a page
// shows it (the guard's rules, TestGUIMessagesHaveNoKeys): one line, no
// engine key, the rider by its name, linked to the rider's
// Premium mode.
func TestRiderModeWithoutRateWords(t *testing.T) {
	const want = "Premium mode of rider %s is set with no rate per 1,000: a premium mode goes only with a rate per 1,000 (a premium charged as a share of the base premium is paid with the base's)"
	for _, c := range []struct{ yaml, name string }{
		{"{name: ADB, kind: accidental_death, premium_mode: annual, to_age: 70}", "ADB"},
		{"{name: TERM2, kind: term, premium_mode: monthly}", "TERM2"},
	} {
		_, err := assumptions.ReadRider([]byte(c.yaml), 0)
		if err == nil {
			t.Fatalf("%s loaded", c.yaml)
		}
		ms := uiMessages(err)
		if len(ms) != 1 {
			t.Fatalf("%s: messages %+v", c.yaml, ms)
		}
		m := ms[0]
		if m.Text != strings.ReplaceAll(want, "%s", c.name) {
			t.Errorf("%s: %q", c.yaml, m.Text)
		}
		if k := engineKey.FindString(userWords.ReplaceAllString(m.Text, "")); k != "" {
			t.Errorf("%s: names the engine key %s", c.yaml, k)
		}
		if len(m.Refs) != 1 || m.Refs[0].Key != "riders[].premium_mode" {
			t.Errorf("%s: refs %+v", c.yaml, m.Refs)
		}
	}
}
