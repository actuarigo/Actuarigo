package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ACT-159 (K30): a save that maps an in-force attribute's codes to a
// rider's table rate (the codes form the loader refuses for a table block)
// is refused before the file is written, on a product's file and on a
// sensitivity's over it; the rule list the page writes in its place is
// saved and loads; a scalar code mapping (a commission override) and a
// file that already held the codes form are not the refusal's.

const k30Base = `format_version: 2
riders:
  - name: ADB
    kind: accidental_death
    claim_rate: {table: riders/adb_q.csv}
    premium_per_1000: {table: riders/adb_prem_per_1000.csv}
    premium_mode: annual
    to_age: 70
`

// k30Model is a folder with the rider's tables, the base file and a
// sensitivity's file over it (sens/, nothing set).
func k30Model(t *testing.T) (base, sens string) {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"adb_q.csv", "adb_prem_per_1000.csv"} {
		b, err := os.ReadFile(filepath.Join("../../testdata/riders", f))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Join(dir, "riders"), 0o755)
		if err := os.WriteFile(filepath.Join(dir, "riders", f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base, sens = filepath.Join(dir, "preneed.yaml"), filepath.Join(dir, "sens", "k30.yaml")
	os.MkdirAll(filepath.Dir(sens), 0o755)
	if err := os.WriteFile(base, []byte(k30Base), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sens, []byte("format_version: 2\n\nextends: ../preneed.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return base, sens
}

// k30Save saves file with the page's values (loaded as the page loads
// them) and the rider's key set to v, as the page sends it.
func k30Save(t *testing.T, s *Server, file, key string, v any) map[string]any {
	t.Helper()
	d, err := s.loadDoc(docLiability, file, "preneed")
	if err != nil {
		t.Fatal(err)
	}
	req := docReq{Kind: docLiability, Path: file, Product: "preneed", Values: d.Values}
	if d.Extends != "" {
		req.Extends, req.Overrides = d.ExtendsPath, append(d.Overrides, "riders")
		if req.Extends == "" {
			req.Extends = d.Extends
		}
	}
	items, _ := d.Values["riders"].([]any)
	if len(items) != 1 {
		t.Fatalf("%s: the riders as loaded: %v", file, d.Values["riders"])
	}
	items[0].(map[string]any)[key] = v
	return s.save(req)
}

func k30Rule(when map[string]any, value any) map[string]any {
	return map[string]any{"when": when, "value": value}
}

func codesRaw(codes map[string]any, dflt any) []any {
	return []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_inforce": "rop_flag", "codes": codes, "default": dflt}}}
}

func TestK30CodesOnRiderRateRefused(t *testing.T) {
	tbl := func(x any) map[string]any { return map[string]any{"table": x} }
	for _, sens := range []bool{false, true} {
		where := map[bool]string{false: "product", true: "sensitivity"}[sens]
		for _, tc := range []struct {
			name, key string
			v         any
			// how: "before" refused before the file is written, "after"
			// put back once the loader refuses it, "" saved.
			how  string
			want string // in the saved file
		}{
			{"premium codes to values", "premium_per_1000", codesRaw(map[string]any{"N": tbl(1.5), "Y": tbl(2)}, tbl(1)), "before", ""},
			{"premium codes to tables", "premium_per_1000", codesRaw(map[string]any{"N": tbl("riders/adb_prem_per_1000.csv")}, nil), "before", ""},
			{"claim codes to values", "claim_rate", codesRaw(map[string]any{"N": tbl(0.0004), "Y": tbl(0.0006)}, tbl(0.0005)), "before", ""},
			// One number per code on a table block: the text alone does not
			// show it; the loader's refusal puts the file back.
			{"premium codes to numbers", "premium_per_1000", codesRaw(map[string]any{"N": 1.5}, 1.0), "after", ""},
			{"premium rules", "premium_per_1000", []any{k30Rule(map[string]any{"rop_flag": "N"}, tbl(1.5)), k30Rule(map[string]any{"rop_flag": "Y"}, tbl(2)), k30Rule(map[string]any{}, tbl(1))}, "",
				`{rop_flag: "N", value: {table: 1.5}}`},
			{"claim rules, no other", "claim_rate", []any{k30Rule(map[string]any{"rop_flag": "N"}, tbl(0.0004)), k30Rule(map[string]any{"rop_flag": "Y"}, tbl(0.0006))}, "",
				`{rop_flag: "Y", value: {table: 0.0006}}`},
			// A scalar mapping the loader takes: saved as given.
			{"commission codes", "commission_pct_of_premium", codesRaw(map[string]any{"N": 0.05, "Y": 0.08}, 0.06), "",
				`commission_pct_of_premium: {`},
		} {
			t.Run(where+"/"+tc.name, func(t *testing.T) {
				base, file := k30Model(t)
				if !sens {
					file = base
				}
				was := map[string]string{base: read(t, base), file: read(t, file)}
				rec := &writesSeen{Files: disk}
				s := &Server{fs: rec}
				out := k30Save(t, s, file, tc.key, tc.v)
				// Refused before the file is touched: no write at all; put
				// back: written, then written back.
				if tc.how == "before" && len(rec.paths) > 0 {
					t.Errorf("refused after writing %v", rec.paths)
				}
				if tc.how != "" {
					if out["saved"] != false || out["ok"] != false {
						t.Fatalf("saved: %v", out)
					}
					errs, _ := out["errors"].([]string)
					if len(errs) == 0 || !strings.Contains(errs[0], "takes codes only for a value that is one number or text") || strings.Contains(errs[0], tc.key) {
						t.Errorf("the refusal's words (the field's label, never its key): %v", errs)
					}
					for p, b := range was {
						if now := read(t, p); now != b {
							t.Errorf("%s changed:\n%s", filepath.Base(p), now)
						}
					}
					return
				}
				if out["saved"] != true || out["ok"] != true {
					t.Fatalf("not saved: %v", out)
				}
				got := read(t, file)
				if !strings.Contains(got, tc.want) {
					t.Errorf("the saved file has no %s:\n%s", tc.want, got)
				}
				if read(t, base) != was[base] && sens {
					t.Errorf("the sensitivity's save changed the base:\n%s", read(t, base))
				}
				if _, err := assumptions.LoadBasis(file); err != nil {
					t.Errorf("the saved file does not load: %v", err)
				}
			})
		}
	}
}

// The pre-write refusal names each code mapping a save adds, and only
// those: one the file already held is not the save's (the page shows it,
// and choosing the field's source again writes the rule list).
func TestK30AddedCodesForms(t *testing.T) {
	codes := "premium_per_1000: {from_inforce: rop_flag, codes: {N: {table: 1.5}}, default: {table: 1}}"
	broken := []byte(strings.Replace(k30Base, "premium_per_1000: {table: riders/adb_prem_per_1000.csv}", codes, 1))
	var cf *assumptions.CodesFormError
	if err := addedCodesForms([]byte(k30Base), broken); !errors.As(err, &cf) || cf.Key != "riders[0].premium_per_1000" {
		t.Errorf("added: %v", err)
	}
	if err := addedCodesForms(broken, broken); err != nil {
		t.Errorf("held already: %v", err)
	}
	if err := addedCodesForms(nil, broken); err == nil {
		t.Error("a new file's codes form: not refused")
	}
	edited := []byte(strings.Replace(string(broken), "to_age: 70", "to_age: 65", 1))
	if err := addedCodesForms(broken, edited); err != nil {
		t.Errorf("an unrelated edit to a file holding the form: %v", err)
	}
	// And a saved file that held it is saved as the product's file always
	// is (what keeps it from loading listed), not put back.
	base, _ := k30Model(t)
	if err := os.WriteFile(base, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	out := k30Save(t, &Server{}, base, "to_age", []any{k30Rule(map[string]any{}, 65)})
	if out["saved"] != true {
		t.Errorf("an unrelated edit to a file already holding the codes form: %v", out)
	}
	if got := read(t, base); !strings.Contains(got, "to_age: 65") || !strings.Contains(got, "codes:") {
		t.Errorf("the edit:\n%s", got)
	}
}

// writesSeen is the disk, recording the paths written.
type writesSeen struct {
	Files
	paths []string
}

func (w *writesSeen) Write(path string, data []byte) error {
	w.paths = append(w.paths, path)
	return w.Files.Write(path, data)
}

// The refusal on an item a sensitivity changes by name is in the page's
// words: its field's label and the item, not the file's form.
func TestCodesFormOnChangedItem(t *testing.T) {
	err := addedCodesForms(nil, []byte("extends: a.yaml\nriders:\n  change_by_name:\n    - name: ADB\n      premium_per_1000: {from_inforce: rop, codes: {N: {table: 1.5}}}\n"))
	if err == nil {
		t.Fatal("not refused")
	}
	if got := uiErr(err); !strings.Contains(got, "Rate per 1,000") || !strings.Contains(got, "ADB") || strings.Contains(got, "by_name") || strings.Contains(got, "premium_per_1000") {
		t.Errorf("said as %q", got)
	}
}
