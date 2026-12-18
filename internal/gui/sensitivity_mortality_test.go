package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// UP1b §1–2: on a sensitivity's page every product taking the
// prudent-estimate mortality keys has its group on Mortality right after
// the improvement, each key placed once; the product's own page places
// none (they stay in its NotOnPage, with where they are set).
func TestSensitivityMortalityGroup(t *testing.T) {
	for _, p := range projection.ProductTypes {
		base := layoutFor(p)
		var taken []string
		for _, f := range assumptionFields {
			if f.Group == optionalToward && productTakes(f.Key, p) {
				taken = append(taken, f.Key)
			}
		}
		off := map[string]string{}
		for _, x := range base.NotOnPage {
			off[x.Key] = x.Reason
		}
		for _, k := range taken {
			if off[k] != "set in a sensitivity: prudent-estimate mortality" {
				t.Errorf("%s: %s not on the page as %q", p, k, off[k])
			}
		}
		n, _ := placements(base, p)
		for _, k := range taken {
			if n[k] != 0 {
				t.Errorf("%s: the product's page places %s", p, k)
			}
		}
		sens := withSensitivity(base, p)
		n, errs := placements(sens, p)
		for _, err := range errs {
			t.Errorf("%s (sensitivity): %v", p, err)
		}
		for _, k := range taken {
			if n[k] != 1 {
				t.Errorf("%s (sensitivity): %s placed %d times, want once", p, k, n[k])
			}
		}
		if len(taken) == 0 {
			continue
		}
		i := slices.IndexFunc(sens.Sections, func(s layoutSection) bool { return s.ID == secMortality })
		var heads []string
		for _, b := range sens.Sections[i].Blocks {
			heads = append(heads, b.Heading)
		}
		j := slices.Index(heads, "Improvement")
		if j < 0 || j+2 >= len(heads) || heads[j+1] != "Graded toward an industry table" || heads[j+2] != "Grading weights" || !sens.Sections[i].Blocks[j+2].Advanced {
			t.Errorf("%s: Mortality's groups on a sensitivity %v", p, heads)
		}
		// The every-product page of a run of this product draws it too.
		every := everyLayout([]everyLine{{"x", p}})
		if m, _ := placements(every, p); m[towardTable] != 1 || m[towardCredibility] != 1 {
			t.Errorf("%s: the every-product page draws the group %d, %d times", p, m[towardTable], m[towardCredibility])
		}
	}
}

// UP1b §1: the group's numbers are set by value: no Scale or Add, here
// or through the save.
func TestSensitivityMortalityValueOnly(t *testing.T) {
	for _, k := range []string{towardCredibility, towardClaims, towardCompanyTo, towardGradeTo} {
		f, _ := fieldByKey(k)
		if !f.ValueOnly || f.Operator {
			t.Errorf("%s: value only %v, operator %v", k, f.ValueOnly, f.Operator)
		}
		if _, listed := sensitivityNoOperator[k]; !listed {
			t.Errorf("%s: not listed in sensitivityNoOperator", k)
		}
	}
	if err := checkOps(map[string]fieldOp{towardCredibility: {Op: "times", Operand: 1.1}}); err == nil {
		t.Error("a scale on the credibility should be refused")
	}
}

// UP1b §3.2: the group's read-back names the change in words.
func TestSensitivityMortalityReadBack(t *testing.T) {
	say := func(v map[string]any) string {
		d, err := describeValue(describeRequest{Key: towardReadBack, Value: v})
		if err != nil {
			t.Fatal(err)
		}
		return d.Text
	}
	if got := say(map[string]any{towardTable: "../tables/USA_Mortality/2015_vbt_anb.csv", towardCredibility: 0.96}); got != "Mortality graded toward 2015 VBT, age nearest birthday, credibility 0.96. "+towardUnvetted {
		t.Errorf("graded: %q", got)
	}
	if got := say(map[string]any{towardTable: "industry.csv"}); got != "Mortality graded toward industry, credibility 0. "+towardUnvetted {
		t.Errorf("another table, credibility blank: %q", got)
	}
	if got := say(map[string]any{}); got != "No grading: the company rates as given." {
		t.Errorf("blank: %q", got)
	}
}

// UP1b §3.1 and §3.4: a sensitivity of one product setting the industry
// table and the credibility saves those two keys and nothing else; the
// changes name them on Mortality; and the file loads to the mortality the
// engine's own test of the keys writes by hand (TestTowardBlendsByHand's
// toward block over the same base), which is not the base's.
func TestSensitivityMortalitySaveAndRun(t *testing.T) {
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	os.WriteFile(filepath.Join(dir, "liability_assumptions.yaml"), bytes.ReplaceAll(raw, []byte("../tables/"), []byte(filepath.Join(td, "../tables")+"/")), 0o644)
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "pe", Lines: []string{"preneed"}}); out["ok"] != true {
		t.Fatalf("create: %v", out)
	}
	over := filepath.Join(dir, "sens", "preneed_pe.yaml")
	vbt := filepath.Join(td, "..", "tables", "USA_Mortality", "2015_vbt_anb.csv")
	d := getOverrides(t, over, projection.ProductPreneed)
	d.Values[towardTable] = vbt
	d.Values[towardCredibility] = 0.96
	req := docReq{Kind: docLiability, Path: over, Product: projection.ProductPreneed, Values: viaJSON(t, d.Values), Extends: d.ExtendsPath,
		Overrides: append(slices.Clone(d.Overrides), towardTable, towardCredibility)}
	if out := apiSaveDoc(t, s, req); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	text, _ := os.ReadFile(over)
	rel, _ := filepath.Rel(filepath.Dir(over), vbt)
	if !strings.HasSuffix(string(text), "basis_name: preneed pe\nmortality:\n  toward:\n    table: "+rel+"\n    credibility: 0.96\n") {
		t.Fatalf("saved:\n%s", text)
	}
	// Read back: the two keys the sensitivity's own.
	d = getOverrides(t, over, projection.ProductPreneed)
	if !slices.Contains(d.Overrides, towardTable) || !slices.Contains(d.Overrides, towardCredibility) || len(d.Overrides) != 3 {
		t.Errorf("read back: %v", d.Overrides)
	}
	// The changes: on Mortality, each linking to its field there.
	rec := httptest.NewRecorder()
	handle(s.sensitivityChanges)(rec, httptest.NewRequest("GET", "/api/sensitivities/changes?name=pe", nil))
	var ch struct {
		Rows []changeRow `json:"rows"`
	}
	json.Unmarshal(rec.Body.Bytes(), &ch)
	if len(ch.Rows) != 2 {
		t.Fatalf("changes: %s", rec.Body.String())
	}
	for _, r := range ch.Rows {
		if r.Section != "Mortality" || r.Href != "#/sensitivity/pe/product/preneed/mortality?field="+r.Key || strings.Contains(r.Label, "toward") {
			t.Errorf("change row %+v", r)
		}
	}
	// The engine reads it as its own test's toward block.
	hand := filepath.Join(dir, "sens", "hand.yaml")
	os.WriteFile(hand, []byte("extends: ../liability_assumptions.yaml\nmortality:\n  toward:\n    table: "+vbt+"\n    credibility: 0.96\n"), 0o644)
	got, err := assumptions.LoadBasis(over)
	if err != nil {
		t.Fatal(err)
	}
	want, err := assumptions.LoadBasis(hand)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := assumptions.LoadBasis(filepath.Join(dir, "liability_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	q := func(b *assumptions.Basis) float64 {
		t.Helper()
		tbl, err := b.MortalityTable.For(assumptions.Policy{Sex: assumptions.Male})
		if err != nil {
			t.Fatal(err)
		}
		blk, err := tbl.For("mortality.table", assumptions.TableKey{Sex: assumptions.Male})
		if err != nil {
			t.Fatal(err)
		}
		return blk.Qx(60, 10)
	}
	if !got.PrudentMortality || q(got) != q(want) || q(got) == q(plain) {
		t.Errorf("the sensitivity's mortality: prudent %v, q %v; the engine's by hand %v; the base's %v", got.PrudentMortality, q(got), q(want), q(plain))
	}
}

// UP1b §1, CL4a item 10, CL4b: the Industry table row is a table field
// like every other table input (no pick of its own: Table… opens the table
// browser, whose Library lists the mortality tables first, CL4b), drawn
// once; a library table used there is copied into the model's tables/
// folder (POST /api/library/use) and saved as the copy's path, which the
// loader reads.
func TestSensitivityMortalityShippedPick(t *testing.T) {
	s, dir := newModel(t)
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "pe", Lines: []string{"preneed"}}); out["ok"] != true {
		t.Fatalf("create: %v", out)
	}
	rec := httptest.NewRecorder()
	handle(s.everyProductLayout)(rec, httptest.NewRequest("GET", "/api/layout/every?line=preneed", nil))
	var resp struct {
		Layout struct {
			Sections []struct {
				Blocks []struct {
					Items []map[string]any `json:"items"`
				} `json:"blocks"`
			} `json:"sections"`
		} `json:"layout"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err, rec.Body.String())
	}
	n := 0
	for _, sec := range resp.Layout.Sections {
		for _, b := range sec.Blocks {
			for _, it := range b.Items {
				if it["key"] == towardTable {
					n++
					if it["table_file"] != true || it["shipped"] != nil {
						t.Errorf("the industry table's row: %v", it)
					}
				}
			}
		}
	}
	if n != 1 {
		t.Fatalf("the industry table drawn %d times", n)
	}
	if f, _ := fieldByKey(towardTable); f.TableKind != yamlx.TableKindMortality {
		t.Errorf("the industry table declares kind %q", f.TableKind)
	}
	vbt := filepath.Join(dir, "tables", "USA_Mortality", "2015_vbt_anb.csv")
	// The pick saves the path of the model's copy, which the loader reads.
	use := libraryUseCall(t, s, libraryUseReq{Path: "USA_Mortality/2015_vbt_anb.csv", From: filepath.Join(dir, "liability_assumptions.yaml")})
	if use.File != vbt || use.Link != "tables/USA_Mortality/2015_vbt_anb.csv" || use.State != libraryCopied {
		t.Fatalf("use: %+v", use)
	}
	if _, err := assumptions.LoadSelectUltimateCSV(filepath.Join(dir, filepath.FromSlash(use.Link))); err != nil {
		t.Fatal(err)
	}
}
