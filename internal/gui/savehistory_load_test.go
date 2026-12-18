package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The save's memory never writes back a text the loader reads otherwise.
// Over every product's file as its page writes it, each field is set
// through the save (to a sample value, and to its default) twice: on a
// server with the memory, after an untouched save (so the file as it was
// is remembered), and on one without. Where the two files differ (the
// memory wrote an earlier text back), both must load the same.
func TestSaveMemoryNeverChangesWhatLoads(t *testing.T) {
	dir := t.TempDir()
	written, checked := 0, 0
	for _, p := range productIDs() {
		base := filepath.Join(dir, p+".yaml")
		os.WriteFile(base, []byte("# Memory check.\n"), 0o644)
		req := reqFrom(apiGetDoc(t, &Server{}, docLiability, base, p), p)
		if out := apiSaveDoc(t, &Server{}, req); out["saved"] != true {
			t.Fatalf("%s: the page's file: %v", p, out["errors"])
		}
		orig, _ := os.ReadFile(base)
		load := func(path string) string {
			opts := assumptions.LoadOptions{Blocks: projection.ProductBlocks(p)}
			b, err := assumptions.LoadBasisWith(path, opts)
			if err != nil {
				return "error: " + err.Error()
			}
			out, _ := json.Marshal(b)
			return string(out)
		}
		for _, f := range assumptionFields {
			if !f.appliesTo(p) || len(f.Item) > 0 {
				continue
			}
			for _, v := range []any{roundTripSample(f), jsonRound(defaultValue(f))} {
				set := func(s *Server, path string) []byte {
					os.WriteFile(path, orig, 0o644)
					r := reqFrom(apiGetDoc(t, s, docLiability, path, p), p)
					apiSaveDoc(t, s, r) // untouched: the file as it was, remembered
					r = reqFrom(apiGetDoc(t, s, docLiability, path, p), p)
					r.Values[f.Key] = v
					apiSaveDoc(t, s, r)
					raw, _ := os.ReadFile(path)
					return raw
				}
				with := set(&Server{}, filepath.Join(dir, p+"_with.yaml"))
				without := set(&Server{noEarlier: true}, filepath.Join(dir, p+"_without.yaml"))
				checked++
				if string(with) == string(without) {
					continue
				}
				written++
				// (Each loaded from the same path: an error names its file.)
				at := filepath.Join(dir, p+"_load.yaml")
				os.WriteFile(at, with, 0o644)
				la := load(at)
				os.WriteFile(at, without, 0o644)
				if lb := load(at); la != lb {
					t.Errorf("%s · %s = %v: the memory wrote a text the loader reads otherwise:\n%s\nfor\n%s", p, f.Key, v, with, without)
				}
			}
		}
	}
	t.Logf("%d saves checked; the memory wrote an earlier text back on %d, each loading the same", checked, written)
}
