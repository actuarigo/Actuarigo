package gui

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

func TestPatchStarterHoldings(t *testing.T) {
	const path = "../../examples/starter/model/config/formats/assets/bond_holdings.yaml"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lf := strings.ReplaceAll(string(raw), "\r\n", "\n")
	rate := "0.004"
	var rules []any
	for i, rating := range []string{"AAA", "AA", "A", "BBB"} {
		rules = append(rules, map[string]any{"rating": rating, "value": float64(i+1) / 1000})
	}
	rules = append(rules, map[string]any{"value": 0.005})
	const sample = "../../examples/starter/model/config/assets/holdings_us_preneed.csv"
	previews := map[string]*previewResp{}
	for _, name := range []string{"LF", "CRLF"} {
		sep := "\n"
		if name == "CRLF" {
			sep = "\r\n"
		}
		t.Run(name, func(t *testing.T) {
			input := []byte(strings.ReplaceAll(lf, "\n", sep))
			for _, edit := range []string{"scalar", "rules", "rename"} {
				t.Run(edit, func(t *testing.T) {
					st, err := fromYAML(input, path)
					if err != nil {
						t.Fatal(err)
					}
					prefix := "  default_rate:"
					switch edit {
					case "scalar":
						st.Fields["default_rate"] = &specState{Value: &rate}
					case "rules":
						st.Fields["default_rate"] = &specState{Rules: rules}
					case "rename":
						st.Name = "Renamed bonds"
						prefix = "name:"
					}
					out, err := patchLayout(input, path, st)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := assets.ParseLayout(out, path); err != nil {
						t.Fatal(err)
					}
					reopened, err := fromYAML(out, path)
					if err != nil {
						t.Fatal(err)
					}
					if reopened.Name != st.Name || !reflect.DeepEqual(reopened.Fields, st.Fields) {
						t.Fatalf("reopened %q, default rate %#v", reopened.Name, reopened.Fields["default_rate"])
					}
					preview := (&Server{}).previewAssets(wizardCatalogOf(st.Record), out, &previewReq{Path: sample}, reopened)
					if len(preview.Errors) != 0 || preview.Accepted == 0 || preview.Rejected != 0 {
						t.Fatalf("preview accepted %d, rejected %d: %v", preview.Accepted, preview.Rejected, preview.Errors)
					}
					if name == "LF" {
						previews[edit] = preview
					} else if ref := previews[edit]; ref != nil {
						if diff := sameRead(ref, preview); diff != "" {
							t.Error(diff)
						}
					}
					before, after := bytes.Split(input, []byte(sep)), bytes.Split(out, []byte(sep))
					if len(before) != len(after) {
						t.Fatal("line count or endings changed")
					}
					for i, line := range before {
						if !bytes.HasPrefix(line, []byte(prefix)) && !bytes.Equal(line, after[i]) {
							t.Errorf("line %d changed: %q to %q", i+1, line, after[i])
						}
					}
				})
			}
		})
	}
}

func TestHoldingsUnusedEndings(t *testing.T) {
	for _, sep := range []string{"\r\n", "\n", ""} {
		in := "fields:\r\n  # not used: old" + sep
		if got := string(setNotUsed([]byte(in), []string{"new"})); got != strings.Replace(in, "old", "new", 1) {
			t.Errorf("unexpected closing comment %q", got)
		}
	}
}
