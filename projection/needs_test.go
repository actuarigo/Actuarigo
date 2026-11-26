package projection

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/goccy/go-yaml"
)

// parseLayout parses an in-force layout's YAML.
func parseLayout(t *testing.T, raw string) *InforceLayout {
	t.Helper()
	l, err := ParseInforceLayout([]byte(raw), "test layout")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// withConstants is layout l, read from its file, with the given fields
// (name, value pairs) added as constants at the end of its fields block (the
// file's last): a layout written for one product read for another that
// needs them.
func withConstants(t *testing.T, l *InforceLayout, kv ...string) *InforceLayout {
	t.Helper()
	raw, err := os.ReadFile(l.SourceFile)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		raw = append(raw, "  "+kv[i]+": {value: \""+kv[i+1]+"\"}\n"...)
	}
	return parseLayout(t, string(raw))
}

// Which in-force fields a layout must map is declared per product (needs);
// the three fields every product needs are the catalogue's required fields.
func TestProductNeeds(t *testing.T) {
	every := []string{"sex", "issue_age", "issue_date"}
	life := append(slices.Clone(every), "face", "policy_count", "premium_mode", "pay_years", "modal_premium")
	want := map[string][]string{
		ProductPreneed:   life,
		ProductWholeLife: life,
		ProductTerm:      life,
		ProductEndowment: life,
		ProductISWL:      life,
		ProductUL:        append(slices.Clone(life), "db_option"),
		ProductIUL:       append(slices.Clone(life), "db_option"),
		ProductSPIA:      append(slices.Clone(every), "policy_count", "premium_mode", "pay_years", "modal_premium", "annuity_form", "annuity_payment"),
		ProductFDA:       append(slices.Clone(every), "account_value"),
		ProductFIA:       append(slices.Clone(every), "account_value", "strategies"),
	}
	for _, p := range ProductTypes {
		if got := NeededFields(p); !slices.Equal(got, want[p]) {
			t.Errorf("%s needs %v, want %v", p, got, want[p])
		}
	}
	// No in-force field is required: the three every product needs run at
	// their blank meaning (decided 2026-11-05).
	var required []string
	for _, f := range Catalogue() {
		if f.Required {
			required = append(required, f.Name)
		}
	}
	if len(required) != 0 || !slices.Equal(everyProductNeeds, every) {
		t.Errorf("catalogue requires %v, every product needs %v", required, everyProductNeeds)
	}
	for _, f := range every {
		if !HasBlankMeaning(ProductTerm, f) {
			t.Errorf("%s has no blank meaning", f)
		}
	}
	names := FieldNames()
	for p, f := range products {
		for _, k := range slices.Concat(f.needs, slices.Collect(maps.Keys(f.defaults)), f.notOffered) {
			if !slices.Contains(names, k) {
				t.Errorf("%s: %s is not an in-force field", p, k)
			}
		}
		for k := range f.defaults {
			if slices.Contains(f.needs, k) {
				t.Errorf("%s both needs and defaults %s", p, k)
			}
		}
	}
}

// The drift guard: every field the catalogue required before needs were
// declared per product is still needed by every product, but FDA's and
// FIA's premium fields (defaulted, or blank = 0) and the face of a product
// that takes none. id is optional since SPEC_I1b (unmapped, each policy is
// named R and its data row number), needed by none.
func TestProductNeedsDrift(t *testing.T) {
	for _, p := range ProductTypes {
		if NeedsField(p, "id") {
			t.Errorf("%s needs id", p)
		}
	}
	before := []string{"sex", "issue_age", "issue_date", "face", "policy_count", "premium_mode", "pay_years", "modal_premium"}
	for _, p := range ProductTypes {
		for _, f := range before {
			switch {
			case NeedsField(p, f):
			case (p == ProductFDA || p == ProductFIA) && slices.Contains([]string{"policy_count", "premium_mode", "pay_years", "modal_premium"}, f):
			case f == "face" && !ProductTakes(p, f):
			default:
				t.Errorf("%s no longer needs %s", p, f)
			}
		}
	}
}

// A product's defaults are named in the field's help, in words ("Blank on
// a deferred annuity: 1."), and the wizard does not offer pay_years for the
// single premium deferred annuities.
func TestProductDefaultsInHelp(t *testing.T) {
	help := map[string]string{}
	for _, f := range Catalogue() {
		help[f.Name] = f.Help
	}
	// The words the help uses for a product that declares defaults.
	words := map[string]string{ProductFDA: "deferred annuity", ProductFIA: "deferred annuity"}
	for p, f := range products {
		for k := range f.defaults {
			if w := words[p]; w == "" || !strings.Contains(help[k], w) {
				t.Errorf("%s defaults %s, but its help does not name it: %q", p, k, help[k])
			}
		}
	}
	for _, p := range []string{ProductFDA, ProductFIA} {
		if OffersField(p, "pay_years") || !TakesLayoutField(p, "pay_years") || !OffersField(p, "policy_count") {
			t.Errorf("%s: pay_years offered %v, taken %v", p, OffersField(p, "pay_years"), TakesLayoutField(p, "pay_years"))
		}
		if v, ok := FieldDefault(p, "policy_count"); !ok || v != "1" {
			t.Errorf("%s: policy_count default %q %v", p, v, ok)
		}
	}
	// A field a product needs takes its blank meaning (needBlanks).
	if v, ok := FieldDefault(ProductPreneed, "policy_count"); !ok || v != "1" || !OffersField(ProductPreneed, "pay_years") {
		t.Errorf("preneed: policy_count blank %q %v, or is not offered pay_years", v, ok)
	}
}

// A layout without the five fields every product needed loads; the check
// against a product names the ones it needs (in catalogue order).
func TestLayoutNeeds(t *testing.T) {
	const base = "name: annuity extract\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n" +
		"  issue_age: {column: age}\n  issue_date: {column: date, date_format: YYYY-MM-DD}\n"
	// A field the product needs and the layout does not map is blank in
	// every record (its blank meaning): never a refusal (UI02_2a).
	l := parseLayout(t, base)
	if err := l.CheckProduct(ProductFDA); err != nil {
		t.Errorf("fda without account_value: %v", err)
	}
	if got := l.MissingNeeds(ProductFDA, nil); len(got) != 0 { // a blank account value is 0
		t.Errorf("fda's missing needs %v", got)
	}
	l = parseLayout(t, base+"  account_value: {column: av}\n")
	if err := l.CheckProduct(ProductFDA); err != nil {
		t.Errorf("fda: %v", err)
	}
	if err := l.CheckProduct(ProductPreneed); err == nil ||
		err.Error() != `layout "annuity extract": product preneed does not take account_value` {
		t.Errorf("preneed: %v", err)
	}
	// The reader reads a preneed record with none of them mapped at their
	// blank meanings: face 0 (no death benefit), 1 policy, annual premiums
	// of 0 for the whole cover (to age 121).
	ir, err := NewInforceReader(strings.NewReader("id,sex,age,date\nA,M,60,2020-01-01\n"), parseLayout(t, base))
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(ProductPreneed); err != nil {
		t.Fatalf("SetProduct: %v", err)
	}
	mp, err := ir.Next()
	if err != nil || mp.Face != 0 || mp.PolicyCount != 1 || mp.PremiumMode != Annual || mp.PayYears != 61 || mp.ModalPremium != 0 {
		t.Errorf("blank preneed record %+v, %v", mp, err)
	}
	if got := ir.BlankFields(); len(got) != 5 || got[0].Label != "Face amount" || got[0].N != 1 || got[1].Blank != "1 policy" {
		t.Errorf("blank fields %+v", got)
	}
}

// Every shipped layout passes the check against the product of every line
// that reads it, in every projection file under testdata and the starter
// examples.
func TestShippedLayoutsCheckProduct(t *testing.T) {
	var files []string
	for _, root := range []string{"../testdata", "../examples/starter"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".yaml") {
				files = append(files, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	checked := 0
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var proj struct {
			Lines []struct {
				Name          string `yaml:"name"`
				Product       string `yaml:"product"`
				InforceLayout string `yaml:"inforce_layout"`
			} `yaml:"lines_of_business"`
		}
		if yaml.Unmarshal(raw, &proj) != nil {
			continue
		}
		for _, line := range proj.Lines {
			if line.Product == "" || line.InforceLayout == "" {
				continue
			}
			lp := line.InforceLayout
			if !filepath.IsAbs(lp) {
				lp = filepath.Join(filepath.Dir(p), lp)
			}
			if _, err := os.Stat(lp); err != nil {
				continue // a fixture naming a file it does not ship (a path checked elsewhere)
			}
			l, err := LoadInforceLayout(lp)
			if err != nil {
				t.Errorf("%s line %s: %v", p, line.Name, err)
				continue
			}
			if err := l.CheckProduct(line.Product); err != nil {
				t.Errorf("%s line %s: %v", p, line.Name, err)
			}
			checked++
		}
	}
	if checked < 20 {
		t.Errorf("only %d lines checked", checked)
	}
}

// fdaExtract is an FDA layout on a file holding only what an annuity
// extract holds: no count, mode, paying period or face.
const fdaExtract = "name: fda extract\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n" +
	"  issue_age: {column: age}\n  issue_date: {column: date, date_format: YYYY-MM-DD}\n  modal_premium: {column: prem}\n" +
	"  account_value: {column: av}\n  minimum_cash_value: {column: mcv}\n"

// readRejecting reads data through l for product (with a basis when given,
// at the fixtures' valuation date), returning the accepted records and the
// rejections.
func readRejecting(t *testing.T, l *InforceLayout, product, data string, b *assumptions.Basis) ([]ModelPoint, []Rejection) {
	t.Helper()
	ir, err := NewInforceReader(strings.NewReader(data), l)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(product); err != nil {
		t.Fatal(err)
	}
	if b != nil {
		ir.SetBasis(b)
	}
	ir.SetValuationDate(fixtureValuation)
	var rej []Rejection
	ir.Reject = func(r Rejection) { rej = append(rej, r) }
	var mps []ModelPoint
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			return mps, rej
		}
		if err != nil {
			t.Fatal(err)
		}
		mps = append(mps, mp)
	}
}

// An FDA record leaving the count, mode and paying period out is 1 policy,
// single premium, paid in 1 year; its account value is needed, blank only
// at duration 0, and 0 is not blank.
func TestFDARecordDefaultsAndAccountValue(t *testing.T) {
	l := parseLayout(t, fdaExtract)
	mps, rej := readRejecting(t, l, ProductFDA, "id,sex,age,date,prem,av,mcv\n"+
		"A,M,60,2023-03-15,100000,111450,\n"+ // duration > 0
		"NEW,M,60,2026-01-02,100000,,\n"+ // issued after the valuation date: blank is 0
		"OUT,F,70,2020-05-01,50000,0,\n"+ // fully withdrawn: 0 is given
		"BAD,F,70,2020-05-01,50000,,\n"+
		"VAL,M,60,2026-01-01,100000,,\n", nil) // issued on the valuation date: in force (SPEC_42), needs it
	// BAD and VAL leave it blank: 0, never refused (UI02_2a).
	if len(rej) != 0 {
		t.Fatalf("rejections %+v", rej)
	}
	if len(mps) != 5 || mps[3].AccountValue.Value != 0 {
		t.Fatalf("%d records", len(mps))
	}
	for _, m := range mps {
		if m.PolicyCount != 1 || m.PremiumMode != Single || m.PayYears != 1 || m.Face != 0 {
			t.Errorf("%s: count %v, mode %q, pay years %d, face %v", m.ID, m.PolicyCount, m.PremiumMode, m.PayYears, m.Face)
		}
	}
	// A layout's own blank wins over the product's default.
	lb := parseLayout(t, fdaExtract+"  policy_count: {column: n, blank: 3}\n")
	if mps, rej := readRejecting(t, lb, ProductFDA, "id,sex,age,date,prem,av,mcv,n\nA,M,60,2023-03-15,100000,111450,,\nB,M,60,2023-03-15,100000,111450,,2\n", nil); len(rej) != 0 ||
		mps[0].PolicyCount != 3 || mps[1].PolicyCount != 2 {
		t.Errorf("layout blank: %+v %+v", mps, rej)
	}
	// A reader with no product applies no product defaults (as before).
	ir, err := NewInforceReader(strings.NewReader("id,sex,age,date,prem,av,mcv\nA,M,60,2023-03-15,100000,111450,\n"), l)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ir.Next(); err == nil || !strings.Contains(err.Error(), `policy_count: "" is not a number`) {
		t.Errorf("no product: %v", err)
	}
}

// A blank modal_premium is 0 on an FDA, but a row error where the engine
// would rebuild from it: every in-force row of a real extract, on a
// basis with a minimum cash value, names it and minimum_cash_value; given
// the minimum, each is read.
func TestFDABlankPremium(t *testing.T) {
	raw, err := os.ReadFile("../testdata/inforce/fda_e2e.csv")
	if err != nil {
		t.Fatal(err)
	}
	var blank, given strings.Builder
	blank.WriteString("id,sex,age,date,prem,av,mcv\n")
	given.WriteString("id,sex,age,date,prem,av,mcv\n")
	rows := 0
	for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		c := strings.Split(line, ",")
		if i == 0 || c[6] != "single" {
			continue
		}
		rows++
		fmt.Fprintf(&blank, "%s,%s,%s,%s,,%s,\n", c[0], c[2], c[3], c[4], c[9])
		fmt.Fprintf(&given, "%s,%s,%s,%s,,%s,%s\n", c[0], c[2], c[3], c[4], c[9], c[8])
	}
	basis := loadBasisFile(t, "../testdata/liability_assumptions_fda.yaml")
	l := parseLayout(t, fdaExtract)
	// Each is read, its premium 0 (the minimum rebuilt from it), and
	// counted for the run log's one warning (UI02_2a).
	mps, rej := readRejecting(t, l, ProductFDA, blank.String(), basis)
	if len(mps) != rows || len(rej) != 0 || rows == 0 {
		t.Fatalf("%d of %d rows rejected, %d read", len(rej), rows, len(mps))
	}
	if mps, rej := readRejecting(t, l, ProductFDA, given.String(), basis); len(rej) != 0 || len(mps) != rows {
		t.Errorf("with the minimum: %d read, %+v", len(mps), rej)
	}
}

// A new business cells file for an FDA line gives no account value (a
// cell is a policy at issue) and is read as before; a cell with no premium
// is an error.
func TestFDACellsNeeds(t *testing.T) {
	l := parseLayout(t, fdaExtract+"  plan_code: {column: plan_code}\n")
	basis := loadBasisFile(t, "../testdata/liability_assumptions_fda.yaml")
	cells, err := ReadCells(strings.NewReader("plan_code,sex,age,prem,weight\nSPDA7,M,60,100000,0.5\nSPDA7,F,55,50000,0.5\n"), l, ProductFDA, basis)
	if err != nil || len(cells) != 2 || cells[0].ModelPoint.ModalPremium != 100000 || cells[0].ModelPoint.PremiumMode != Single {
		t.Fatalf("cells %+v, %v", cells, err)
	}
	// A cell with no premium sells 0 (UI02_2a).
	if cells, err := ReadCells(strings.NewReader("plan_code,sex,age,prem,weight\nSPDA7,M,60,,0.5\n"), l, ProductFDA, basis); err != nil ||
		len(cells) != 1 || cells[0].ModelPoint.ModalPremium != 0 {
		t.Errorf("a cell with no premium: %+v %v", cells, err)
	}
}

// A flexible premium FDA record leaving its mode blank is single premium,
// which the flexible product refuses with its message, naming the field.
func TestCheckPremiumTypeFields(t *testing.T) {
	mp := ModelPoint{ID: "X", PremiumMode: Single, PayYears: 1}
	var fe *FieldError
	if err := checkPremiumType(mp, assumptions.FlexiblePremium, "account_value"); !errors.As(err, &fe) || !slices.Equal(fe.Fields, []string{"premium_mode"}) ||
		!strings.Contains(err.Error(), "the product is flexible premium") {
		t.Errorf("flexible: %v", err)
	}
	mp.PremiumMode = Annual
	if err := checkPremiumType(mp, assumptions.SinglePremium, "account_value"); !errors.As(err, &fe) || !slices.Equal(fe.Fields, []string{"premium_mode", "pay_years"}) {
		t.Errorf("single: %v", err)
	}
}
