package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// linkFamily are four values of a varying field, each its own.
func linkFamily(f assumptionField) []any {
	first := roundTripSample(f).([]any)[0].(map[string]any)["value"]
	out := []any{first}
	switch first.(type) {
	case string:
		out = nil
		for _, x := range f.Options {
			if x != "" && len(out) < 4 {
				out = append(out, x)
			}
		}
		if len(f.Options) == 0 {
			out = []any{"a.csv", "b.csv", "c.csv", "d.csv"}
		}
	default:
		for len(out) < 4 {
			out = append(out, nudge(jsonRound(out[len(out)-1])))
		}
	}
	for len(out) < 4 { // a choice of two or three
		out = append(out, out[len(out)-2])
	}
	return out
}

func bySex(female, male, rest any) any {
	return []any{
		map[string]any{"when": map[string]any{"sex": "female"}, "value": female},
		map[string]any{"when": map[string]any{"sex": "male"}, "value": male},
		map[string]any{"when": map[string]any{}, "value": rest},
	}
}

// valuesBySex reads a value's rules by the first that takes each sex, so a
// list is compared by what it gives, not by how it is written.
func valuesBySex(t *testing.T, v any) map[string]any {
	t.Helper()
	list, ok := jsonRound(v).([]any)
	if !ok {
		return map[string]any{"female": v, "male": v, "other": v}
	}
	out := map[string]any{}
	for _, sex := range []string{"female", "male", "other"} {
		for _, r := range list {
			m := r.(map[string]any)
			when, _ := m["when"].(map[string]any)
			if s, ok := when["sex"]; ok && s != sex {
				continue
			}
			out[sex] = m["value"]
			break
		}
	}
	return out
}

// Every varying field of a product (K01, ACT-164): one row changed in a
// product sensitivity, the others left on Base. The product's rows then
// change: the rows left on Base follow, the typed one stays.
func TestRuleLinksEveryField(t *testing.T) {
	n := 0
	for _, f := range liabilitySchema().Fields {
		if !isVarying(f.Kind) {
			continue
		}
		product := ""
		for _, p := range productTypeList() {
			if f.appliesTo(p.ID) {
				product = p.ID
				break
			}
		}
		n++
		t.Run(f.Key, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			base, child := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "child.yaml")
			s := sensServer(t, dir, child)
			vals := linkFamily(f)
			if len(vals) < 4 || sameValue(vals[0], vals[1]) {
				t.Fatalf("no values to tell apart: %v", vals)
			}
			writeBase := func(v any) {
				t.Helper()
				writeTestFile(t, base, "# A product.\n")
				d, err := s.loadDoc(docLiability, base, product)
				if err != nil {
					t.Fatal(err)
				}
				if f.Method != "" {
					d.Values["dividends.method"] = f.Method
				}
				d.Values[f.Key] = v
				text, _, err := s.emitDoc(docReq{Kind: docLiability, Path: base, Product: product, Values: d.Values})
				if err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, base, string(text))
			}
			writeBase(bySex(vals[0], vals[1], vals[2]))
			writeTestFile(t, child, "extends: base.yaml\n")
			d, err := s.loadDoc(docLiability, child, product)
			if err != nil {
				t.Fatal(err)
			}
			d.Values[f.Key] = bySex(vals[3], vals[1], vals[2])
			req, _ := s.leaveOut(docReq{Kind: docLiability, Path: child, Product: product, Values: d.Values, Extends: d.ExtendsPath, Overrides: []string{f.Key}})
			text, _, err := s.emitDoc(req)
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, child, string(text))
			check := func(when string, male, rest any) {
				t.Helper()
				d, err := s.loadDoc(docLiability, child, product)
				if err != nil {
					t.Fatalf("%s: %v\n%s", when, err, text)
				}
				got := valuesBySex(t, d.Values[f.Key])
				for sex, want := range map[string]any{"female": vals[3], "male": male, "other": rest} {
					if !sameValue(jsonRound(want), got[sex]) {
						t.Errorf("%s: %s gets %v, want %v\n%s", when, sex, got[sex], want, text)
					}
				}
			}
			check("saved", vals[1], vals[2])
			writeBase(bySex(vals[1], vals[2], vals[0]))
			check("after the product changed", vals[2], vals[0])
			// The product no longer varies: its one value.
			writeBase(roundTripRule(vals[1]))
			check("over one value", vals[1], vals[1])
			// Cleared: the rows left on Base are blank, and the typed row
			// changed again keeps them linked.
			writeTestFile(t, base, "# A product.\n")
			if f.Method != "" {
				writeTestFile(t, base, "dividends:\n  method: "+f.Method+"\n")
			}
			d, err = s.loadDoc(docLiability, child, product)
			if err != nil {
				t.Fatal(err)
			}
			check("over a blank", nil, nil)
			// Saved with no edit, the file is the same bytes.
			req, _ = s.leaveOut(docReq{Kind: docLiability, Path: child, Product: product, Values: maps.Clone(d.Values), Extends: d.ExtendsPath, Overrides: d.Overrides, Operators: d.Operators})
			if same, _, err := s.emitDoc(req); err != nil || !bytes.Equal(same, readFile(t, child)) {
				t.Errorf("over a blank, an unedited save writes (%v)\n%s\nwas\n%s", err, same, readFile(t, child))
			}
			d.Values[f.Key] = bySex(vals[2], nil, nil)
			req, _ = s.leaveOut(docReq{Kind: docLiability, Path: child, Product: product, Values: d.Values, Extends: d.ExtendsPath, Overrides: []string{f.Key}})
			raw := readFile(t, child)
			if text, _, err = s.emitDoc(req); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(text), "from_base: true}") || strings.Contains(string(text), "sex: male, value") {
				t.Errorf("over a blank, changed again, the rows are not left on Base:\n%s\nwas\n%s", text, raw)
			}
		})
	}
	if t.Logf("%d fields", n); n < 100 {
		t.Errorf("only %d fields checked", n)
	}
}

// Every varying field of a named list's item, one row changed by a
// sensitivity: the file holds that row and a link, and the other rows, the
// item's other fields and the other item are the product's as it changes.
func TestRuleLinksInItems(t *testing.T) {
	n := 0
	eachFieldFixture(liabilitySchema().Fields, nil, func(field fieldFixture) {
		if len(field.path) != 2 || !isVarying(field.path[1].Kind) || !isNamedList(field.path[0].Key) {
			return
		}
		top, leaf := field.path[0], field.path[1]
		product := ""
		for _, p := range productTypeList() {
			if top.appliesTo(p.ID) {
				product = p.ID
				break
			}
		}
		n++
		t.Run(fixtureID(docLiability, field), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			base, child := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "child.yaml")
			s := sensServer(t, dir, child)
			vals := linkFamily(leaf)
			page := func(one, two any) any {
				return []any{map[string]any{"name": "one", leaf.Key: one}, map[string]any{"name": "two", leaf.Key: two}}
			}
			emit := func(path, extends string, v any) string {
				t.Helper()
				d, err := s.loadDoc(docLiability, path, product)
				if err != nil {
					t.Fatal(err)
				}
				d.Values[top.Key] = v
				req := docReq{Kind: docLiability, Path: path, Product: product, Values: d.Values}
				if extends != "" {
					req.Extends, req.Overrides = extends, []string{top.Key}
				}
				text, _, err := s.emitDoc(req)
				if err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, path, string(text))
				return string(text)
			}
			writeTestFile(t, base, "# A product.\n")
			emit(base, "", page(bySex(vals[0], vals[1], vals[2]), roundTripRule(vals[0])))
			writeTestFile(t, child, "extends: base.yaml\n")
			text := emit(child, base, page(bySex(vals[3], vals[1], vals[2]), roundTripRule(vals[0])))
			if !strings.Contains(text, yamlx.FromBaseKey) || strings.Contains(text, "two") {
				t.Errorf("the rows left on Base are not links, or the other item is copied:\n%s", text)
			}
			// The product's other rows, its items' order and the other item.
			emit(base, "", []any{map[string]any{"name": "two", leaf.Key: roundTripRule(vals[1])}, map[string]any{"name": "one", leaf.Key: bySex(vals[0], vals[2], vals[1])}})
			d, err := s.loadDoc(docLiability, child, product)
			if err != nil {
				t.Fatal(err)
			}
			items := d.Values[top.Key].([]any)
			got := valuesBySex(t, items[1].(map[string]any)[leaf.Key])
			if want := map[string]any{"female": vals[3], "male": vals[2], "other": vals[1]}; !sameValue(jsonRound(want), got) {
				t.Errorf("got %v, want %v\n%s", got, want, text)
			}
			if got := valuesBySex(t, items[0].(map[string]any)[leaf.Key]); !sameValue(got["other"], jsonRound(vals[1])) {
				t.Errorf("the other item gives %v, not the product's %v", got["other"], vals[1])
			}
		})
	})
	if t.Logf("%d fields of items", n); n < 60 {
		t.Errorf("only %d fields of items checked", n)
	}
}

// linkedLapse is a sensitivity over the endowment fixture whose lapse
// multiple the product varies by sex (female 0.7, male 0.5, other 1), its
// female row changed to 0.8.
func linkedLapse(t *testing.T) (s *Server, base, child string) {
	t.Helper()
	td := copyTree(t)
	base = filepath.Join(td, "liability_assumptions_endowment.yaml")
	child = filepath.Join(td, "sens", "rows.yaml")
	writeTestFile(t, child, "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\n# Kept\n")
	s = sensServer(t, td, child)
	setLapse(t, s, base, bySex(0.7, 0.5, 1.0))
	saveRows(t, s, child, bySex(0.8, 0.5, 1.0), nil)
	return s, base, child
}

const lapseKey = "lapse.scalar"

func setLapse(t *testing.T, s *Server, base string, v any) {
	t.Helper()
	r := reqFrom(apiGetDoc(t, s, docLiability, base, "endowment"), "endowment")
	r.Values[lapseKey] = v
	if out := apiSaveDoc(t, s, r); out["ok"] != true {
		t.Fatal(out)
	}
}

func saveRows(t *testing.T, s *Server, child string, v any, more func(*docReq)) string {
	t.Helper()
	r := reqFrom(apiGetDoc(t, s, docLiability, child, "endowment"), "endowment")
	if v != nil {
		r.Values[lapseKey] = v
		if !slices.Contains(r.Overrides, lapseKey) {
			r.Overrides = append(r.Overrides, lapseKey)
		}
	}
	if more != nil {
		more(&r)
	}
	if out := apiSaveDoc(t, s, r); out["ok"] != true {
		t.Fatal(out)
	}
	return string(readFile(t, child))
}

func childRows(t *testing.T, s *Server, child string, want ...float64) docResp {
	t.Helper()
	d := apiGetDoc(t, s, docLiability, child, "endowment")
	got := valuesBySex(t, d.Values[lapseKey])
	for i, sex := range []string{"female", "male", "other"} {
		if got[sex] != want[i] {
			t.Errorf("%s gets %v, want %v\n%s", sex, got[sex], want[i], readFile(t, child))
		}
	}
	return d
}

func TestRuleLinksSaves(t *testing.T) {
	s, base, child := linkedLapse(t)
	text := string(readFile(t, child))
	if !strings.Contains(text, "- {sex: female, value: 0.8}") || !strings.Contains(text, "- {from_base: true}") || strings.Contains(text, "0.5") || !strings.Contains(text, "# Kept") {
		t.Fatal(text)
	}
	setLapse(t, s, base, bySex(0.7, 0.55, 1.1))
	childRows(t, s, child, 0.8, 0.55, 1.1)

	// An untouched save writes the same bytes; a rewrite and an edit
	// elsewhere keep the links.
	if got := saveRows(t, s, child, nil, nil); got != text {
		t.Errorf("an untouched save wrote\n%s", got)
	}
	got := saveRows(t, s, child, nil, func(r *docReq) {
		r.Rewrite = true
		r.Values["discount_rate"] = 0.03
		r.Overrides = append(r.Overrides, "discount_rate")
	})
	if !strings.Contains(got, "from_base: true") || strings.Contains(got, "0.55") {
		t.Errorf("a rewrite lost the link:\n%s", got)
	}

	// The product cleared: an untouched save writes the same bytes too.
	setLapse(t, s, base, nil)
	if again := saveRows(t, s, child, nil, nil); again != got {
		t.Errorf("over a cleared product an untouched save wrote\n%s\nwas\n%s", again, got)
	}
	setLapse(t, s, base, bySex(0.7, 0.55, 1.1))

	// Any other typed too, male still on Base; then every row back.
	got = saveRows(t, s, child, bySex(0.8, 0.55, 2.0), nil)
	if !strings.Contains(got, "- {sex: male, from_base: true}") {
		t.Errorf("male is not left on Base:\n%s", got)
	}
	setLapse(t, s, base, bySex(0.7, 0.6, 1.1))
	childRows(t, s, child, 0.8, 0.6, 2)
	if got = saveRows(t, s, child, bySex(0.7, 0.6, 1.1), nil); strings.Contains(got, "scalar") {
		t.Errorf("every row back on Base left the field set:\n%s", got)
	}
}

// A typed row the product happens to match stays the sensitivity's own,
// through an edit of another row, until Base is picked for it.
func TestRuleLinksHeldRow(t *testing.T) {
	s, base, child := linkedLapse(t)
	setLapse(t, s, base, bySex(0.8, 0.5, 1.0))
	held := func(d docResp) string {
		var ids []string
		for _, r := range d.HeldRules[lapseKey] {
			ids = append(ids, r.ID)
		}
		return strings.Join(ids, " ")
	}
	d := childRows(t, s, child, 0.8, 0.5, 1)
	if held(d) != "{sex: female}" || !sameValue(d.HeldRules[lapseKey][0].When, map[string]any{"sex": "female"}) {
		t.Fatalf("held %+v", d.HeldRules)
	}
	// Saved with an edit elsewhere, and with another row changed.
	saveRows(t, s, child, nil, func(r *docReq) {
		r.Values["discount_rate"] = 0.03
		r.Overrides = append(r.Overrides, "discount_rate")
	})
	saveRows(t, s, child, bySex(0.8, 0.4, 1.0), nil)
	setLapse(t, s, base, bySex(0.7, 0.5, 1.2))
	childRows(t, s, child, 0.8, 0.4, 1.2)
	// Released while it matches: it follows the product again.
	setLapse(t, s, base, bySex(0.8, 0.5, 1.2))
	got := saveRows(t, s, child, nil, func(r *docReq) { r.ReleasedRules = map[string][]string{lapseKey: {"{sex: female}"}} })
	if strings.Contains(got, "female") {
		t.Errorf("released, the row is still the file's own:\n%s", got)
	}
	setLapse(t, s, base, bySex(0.9, 0.5, 1.2))
	childRows(t, s, child, 0.9, 0.4, 1.2)
}

// A held rule's conditions are read as the page reads the row they are of,
// whatever form the value is written in: the page finds the row by them. (It
// reads a plan written 010 as 8, rows and held rules alike.)
func TestRuleLinksHeldRowReadAsShown(t *testing.T) {
	s, base, child := linkedLapse(t)
	for _, v := range []string{"010", "'010'", "08", "00", "-010", "0o10", "0x10", "0b11", "yes", "no", "on", "off", "True", "false", "1_000", "1e3", "1.0", "+5", "-5", ".5", "5.", "0.10",
		"2026-01-31", "2026-01-31T10:00:00Z", "1:30", "T10", "a b", "null_1"} {
		// The product lists the plan and another; the file holds the plan of its own.
		rule := "{plan: " + v + ", value: 0.7}"
		writeTestFile(t, base, regexp.MustCompile(`(?s)\n  scalar:.*?\n( {0,2}[a-z])`).ReplaceAllString(string(readFile(t, base)), "\n  scalar: ["+rule+", {value: 0.7}]\n$1"))
		writeTestFile(t, child, "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\nlapse:\n  scalar: ["+rule+", {value: 0.9}]\n")
		d := apiGetDoc(t, s, docLiability, child, "endowment")
		held, rows := d.HeldRules[lapseKey], d.Values[lapseKey].([]any)
		if len(held) != 1 || len(rows) != 2 {
			t.Errorf("%s: held %+v, rows %+v", v, held, rows)
			continue
		}
		text := func(when any) string { // as rowRules in form.js compares them
			var m map[string]any
			b, _ := json.Marshal(when)
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			if l, ok := m["plan"].([]any); ok && len(l) == 1 {
				return fmt.Sprint(l[0])
			}
			return fmt.Sprint(m["plan"])
		}
		if got, want := text(held[0].When), text(rows[0].(map[string]any)["when"]); got != want {
			t.Errorf("%s: held as %q, the row is %q", v, got, want)
		}
	}
}

// A list an earlier version copied whole is never guessed to be linked:
// its rows are the file's own until Base is picked for them.
func TestRuleLinksEarlierCopy(t *testing.T) {
	s, base, child := linkedLapse(t)
	writeTestFile(t, child, "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\nlapse:\n  scalar:\n    - {sex: female, value: 0.8}\n    - {sex: male, value: 0.5}\n    - {value: 1}\n")
	d := childRows(t, s, child, 0.8, 0.5, 1)
	if n := len(d.HeldRules[lapseKey]); n != 2 {
		t.Errorf("held %+v", d.HeldRules)
	}
	saveRows(t, s, child, bySex(0.9, 0.5, 1.0), nil)
	setLapse(t, s, base, bySex(0.7, 0.6, 1.1))
	childRows(t, s, child, 0.9, 0.5, 1)
	// Base picked for male, whose copy is the product's again.
	setLapse(t, s, base, bySex(0.7, 0.5, 1.1))
	saveRows(t, s, child, nil, func(r *docReq) { r.ReleasedRules = map[string][]string{lapseKey: {"{sex: male}"}} })
	setLapse(t, s, base, bySex(0.7, 0.6, 1.1))
	childRows(t, s, child, 0.9, 0.6, 1)
}

// The product changes on disk while the sensitivity's page is open: the
// rows left on Base are saved as the product's now.
func TestRuleLinksOpenPage(t *testing.T) {
	s, base, child := linkedLapse(t)
	d := apiGetDoc(t, s, docLiability, child, "endowment")
	setLapse(t, s, base, bySex(0.7, 0.6, 1.3))
	r := reqFrom(d, "endowment")
	r.OpenedBase = map[string]any{lapseKey: d.BaseValues[lapseKey]}
	r.Values[lapseKey] = bySex(0.85, 0.5, 1.0)
	out := apiSaveDoc(t, s, r)
	if out["ok"] != true || out["base_updates"] == nil {
		t.Fatal(out)
	}
	childRows(t, s, child, 0.85, 0.6, 1.3)
}

// The same for a field the page sends only for its rules (opened_rules).
func TestRuleLinksOpenRules(t *testing.T) {
	s, base, child := linkedLapse(t)
	d := apiGetDoc(t, s, docLiability, child, "endowment")
	setLapse(t, s, base, bySex(0.7, 0.6, 1.3))
	r := reqFrom(d, "endowment")
	r.OpenedRules = map[string]any{lapseKey: d.BaseValues[lapseKey]}
	r.Values[lapseKey] = bySex(0.85, 0.5, 1.0)
	if out := apiSaveDoc(t, s, r); out["ok"] != true {
		t.Fatal(out)
	}
	childRows(t, s, child, 0.85, 0.6, 1.3)

	// The product's form changes under a typed list: saved as typed.
	s, base, child = linkedLapse(t)
	d = apiGetDoc(t, s, docLiability, child, "endowment")
	setLapse(t, s, base, nil)
	r = reqFrom(d, "endowment")
	r.OpenedRules = map[string]any{lapseKey: d.BaseValues[lapseKey]}
	r.Values[lapseKey] = bySex(0.85, 0.75, 1.5)
	if out := apiSaveDoc(t, s, r); out["ok"] != true {
		t.Fatal(out)
	}
	childRows(t, s, child, 0.85, 0.75, 1.5)

	// The product cleared: the rows left on Base are blank as it is.
	s, base, child = linkedLapse(t)
	d = apiGetDoc(t, s, docLiability, child, "endowment")
	setLapse(t, s, base, nil)
	r = reqFrom(d, "endowment")
	r.OpenedRules = map[string]any{lapseKey: d.BaseValues[lapseKey]}
	r.Values[lapseKey] = bySex(0.85, 0.5, 1.0)
	if out := apiSaveDoc(t, s, r); out["ok"] != true {
		t.Fatal(out)
	}
	text := string(readFile(t, child))
	if !strings.Contains(text, "- {sex: female, value: 0.85}") || !strings.Contains(text, "- {from_base: true}") || strings.Contains(text, "0.5}") {
		t.Errorf("over a cleared product:\n%s", text)
	}
	setLapse(t, s, base, bySex(0.7, 0.6, 1.3))
	childRows(t, s, child, 0.85, 0.6, 1.3)
}

// Any other put on Default is the sensitivity's own blank rule, over a
// product that leaves the field blank, gives it, or gives the default: shown
// as its own when reopened, kept by a later save and by a change of the
// product, until Base is picked for it. The same row never touched is a link.
func TestRuleLinksDefaultKept(t *testing.T) {
	for _, product := range []any{nil, 0.7, 1.0} {
		s, base, child := linkedLapse(t)
		set := func(v any) {
			t.Helper()
			if v == nil {
				writeTestFile(t, base, regexp.MustCompile(`(?s)\n  scalar:.*?\n( {0,2}[a-z])`).ReplaceAllString(string(readFile(t, base)), "\n$1"))
				return
			}
			setLapse(t, s, base, roundTripRule(v))
		}
		set(product)
		writeTestFile(t, child, "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\n")
		rows := func(rest any) any {
			return []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": 0.5}, map[string]any{"when": map[string]any{}, "value": rest}}
		}
		held := func() bool {
			return slices.ContainsFunc(apiGetDoc(t, s, docLiability, child, "endowment").HeldRules[lapseKey], func(r heldRule) bool { return r.ID == "{}" })
		}
		keep := func(r *docReq) { r.KeptRules = map[string][]string{lapseKey: {"{}"}} }
		if got := saveRows(t, s, child, rows(nil), keep); !strings.Contains(got, "- {value: ~}") || strings.Contains(got, "from_base") || product == nil && !held() {
			t.Fatalf("product %v: Default is not the file's own (held %v):\n%s", product, held(), got) // held: only where the page could not tell it from Base
		}
		// The same input edited again: the page sends its picks since the last
		// save, so Any other comes blank with nothing said of it. Then with the
		// product changed since the page opened.
		for i, male := range []float64{0.6, 0.5} {
			again := rows(nil).([]any)
			again[0] = map[string]any{"when": map[string]any{"sex": "male"}, "value": male}
			got := saveRows(t, s, child, again, func(r *docReq) {
				if i == 0 {
					return
				}
				r.OpenedRules = map[string]any{lapseKey: apiGetDoc(t, s, docLiability, child, "endowment").BaseValues[lapseKey]}
				set(1.3)
			})
			if !strings.Contains(got, fmt.Sprintf("- {sex: male, value: %v}", male)) || !strings.Contains(got, "- {value: ~}") || strings.Contains(got, "from_base") {
				t.Errorf("product %v: male set to %v, and Default is lost:\n%s", product, male, got)
			}
			set(product)
		}
		// Another edit, and the product changed.
		saveRows(t, s, child, nil, func(r *docReq) {
			r.Values["discount_rate"] = 0.03
			r.Overrides = append(r.Overrides, "discount_rate")
		})
		set(1.5)
		if got := string(readFile(t, child)); !strings.Contains(got, "- {value: ~}") {
			t.Errorf("product %v: Default is lost by a later save:\n%s", product, got)
		}
		// Base picked for it: the product's again.
		if got := saveRows(t, s, child, rows(1.5), func(r *docReq) { r.ReleasedRules = map[string][]string{lapseKey: {"{}"}} }); !strings.Contains(got, "- {from_base: true}") || held() {
			t.Errorf("product %v: Base picked, and the row is still its own:\n%s", product, got)
		}
		// On Base and equal now: Default picked makes it its own all the same.
		set(product)
		if got := saveRows(t, s, child, rows(nil), keep); !strings.Contains(got, "- {value: ~}") {
			t.Errorf("product %v: Default picked on a linked row is not written:\n%s", product, got)
		}
	}
	// A blank rule typed in the file for some records only is its own too: it
	// does not follow the product, so the page does not show it on Base, and
	// an edit of another row keeps it.
	{
		s, base, child := linkedLapse(t)
		blank := regexp.MustCompile(`(?s)\n  scalar:.*?\n( {0,2}[a-z])`).ReplaceAllString(string(readFile(t, base)), "\n$1")
		writeTestFile(t, base, blank)
		writeTestFile(t, child, "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\nlapse:\n  scalar:\n    - {sex: male, value: ~}\n    - {value: 0.5}\n")
		if held := apiGetDoc(t, s, docLiability, child, "endowment").HeldRules[lapseKey]; len(held) != 1 || held[0].ID != "{sex: male}" {
			t.Errorf("a blank rule for men is held as %+v", held)
		}
		got := saveRows(t, s, child, []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": nil}, map[string]any{"when": map[string]any{}, "value": 0.6}}, nil)
		if !strings.Contains(got, "- {value: 0.6}") || strings.Contains(got, "from_base") {
			t.Errorf("a blank rule for men, another row edited:\n%s", got)
		}
	}
	// Never touched, over a blank product: a link.
	s, base, child := linkedLapse(t)
	writeTestFile(t, base, regexp.MustCompile(`(?s)\n  scalar:.*?\n( {0,2}[a-z])`).ReplaceAllString(string(readFile(t, base)), "\n$1"))
	writeTestFile(t, child, "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\n")
	got := saveRows(t, s, child, []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": 0.5}, map[string]any{"when": map[string]any{}, "value": nil}}, nil)
	if !strings.Contains(got, "- {from_base: true}") {
		t.Errorf("a row never touched is not a link:\n%s", got)
	}
}

// The same on every number and list by year that varies: Default is written
// blank over a product that leaves the field out and one that gives it, and
// again when the other row is edited; in an every-product file too. What a
// blank rule runs as is TestBlankRuleRunsAsLeftOut's (internal/drift): it runs
// every declared number and list, which each field here must be.
func TestRuleLinksDefaultKeptEveryField(t *testing.T) {
	declared := map[string]bool{}
	for _, v := range assumptions.VariedNumbers() {
		declared[v.Key] = true
	}
	numbers, lists := 0, 0
	var written atomic.Int32
	for _, f := range liabilitySchema().Fields {
		if !keepsDefault(f) || f.NoDefault {
			continue
		}
		if !declared[f.Key] {
			t.Errorf("%s: no test runs its blank rule", f.Key)
		}
		if f.Kind == kindVNumber {
			numbers++
		} else {
			lists++
		}
		i := slices.IndexFunc(productTypeList(), func(p productTypeInfo) bool { return f.appliesTo(p.ID) })
		product := productTypeList()[i].ID
		t.Run(f.Key, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			base, child := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "child.yaml")
			s := sensServer(t, dir, child)
			vals := linkFamily(f)
			for _, given := range []bool{false, true} {
				writeTestFile(t, base, "# A product.\n")
				if given {
					d, err := s.loadDoc(docLiability, base, product)
					if err != nil {
						t.Fatal(err)
					}
					if f.Method != "" {
						d.Values["dividends.method"] = f.Method
					}
					d.Values[f.Key] = roundTripRule(vals[1])
					text, _, err := s.emitDoc(docReq{Kind: docLiability, Path: base, Product: product, Values: d.Values})
					if err != nil {
						t.Fatal(err)
					}
					writeTestFile(t, base, string(text))
				}
				writeTestFile(t, child, "extends: base.yaml\n")
				d, err := s.loadDoc(docLiability, child, product)
				if err != nil {
					t.Fatal(err)
				}
				// Default picked; then the other row edited, on the page as
				// saved and over a file 0.3.0 wrote an empty list in.
				for step, male := range []any{vals[3], vals[2], vals[3]} {
					if step == 2 {
						if f.Kind == kindVNumber {
							break
						}
						writeTestFile(t, child, strings.Replace(string(readFile(t, child)), "- {value: ~}", "- {value: []}", 1))
					}
					d.Values[f.Key] = []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": male}, map[string]any{"when": map[string]any{}, "value": nil}}
					req, _ := s.leaveOut(docReq{Kind: docLiability, Path: child, Product: product, Values: d.Values, Extends: d.ExtendsPath, Overrides: []string{f.Key}})
					if step == 0 {
						req.KeptRules = map[string][]string{f.Key: {restRule}}
					}
					text, _, err := s.emitDoc(req)
					if err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(string(text), "- {value: ~}") || strings.Contains(string(text), yamlx.FromBaseKey) {
						t.Errorf("product gives it %v, save %d: Default is written as\n%s", given, step+1, text)
					}
					writeTestFile(t, child, string(text))
				}
			}
			// Every product: no row there has a Base, so one with no value is
			// Default, picked or not. (An input that needs another choice set is
			// left out of a file that does not set it.)
			all := filepath.Join(dir, "all.yaml")
			writeTestFile(t, all, "format_version: 2\n")
			values := map[string]any{f.Key: []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": vals[3]}, map[string]any{"when": map[string]any{}, "value": nil}}}
			if text, _, err := s.emitDoc(docReq{Kind: docLiability, Path: all, AllLines: true, Values: values, Overrides: []string{f.Key}}); err != nil || strings.Contains(string(text), "- {") && !strings.Contains(string(text), "- {value: ~}") {
				t.Errorf("every product: Default is written as\n%s%v", text, err)
			} else if strings.Contains(string(text), "- {value: ~}") {
				written.Add(1)
			}
		})
	}
	t.Cleanup(func() { // once the parallel fields are done
		if n := written.Load(); n < 80 {
			t.Errorf("every product: %d fields written", n)
		}
	})
	if numbers < 60 || lists < 40 {
		t.Errorf("%d numbers, %d lists", numbers, lists)
	}
}
