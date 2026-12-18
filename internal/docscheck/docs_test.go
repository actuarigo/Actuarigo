package docscheck

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// examplesDir holds each product overview's worked example inputs, by the
// product's engine id.
const examplesDir = "../../testdata/docs"

// Every link in docs/actuarial/ and the root README.md resolves: a file
// that exists, or a heading or anchor of the file it names.
func TestLinks(t *testing.T) {
	if err := CheckLinks(repoDocs, nil, repoReadme); err != nil {
		t.Error(err)
	}
}

func TestCheckLinks(t *testing.T) {
	dir := fixture(t, map[string]string{
		"a.md":       "# A\n\n## Part one\n\n<a id=\"x\"></a>\n\n[ok](b.md#part-two) [ok](#part-one) [ok](#x) [web](https://example.com/#y) `[code](nothing.md)`\n",
		"b.md":       "# B\n\n## Part two\n\n[bad](a.md#part-three) [bad](c.md)\n",
		"old/old.md": "[not checked](nothing.md)\n",
	})
	err := CheckLinks(dir, func(rel string) bool { return rel == "old/old.md" })
	if err == nil {
		t.Fatal("want link errors")
	}
	msg := err.Error()
	for _, want := range []string{"b.md line 5: a.md#part-three: no such anchor", "b.md line 5: c.md: no such file"} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in %v", want, msg)
		}
	}
	if strings.Contains(msg, "a.md line") || strings.Contains(msg, "old.md") {
		t.Errorf("unexpected errors: %v", msg)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"5.3 Lapse":                     "53-lapse",
		"1. What it covers":             "1-what-it-covers",
		"Surrender value (`cash`)":      "surrender-value-cash",
		"Fixed deferred annuity (FDA)":  "fixed-deferred-annuity-fda",
		"[Linked](x.md) text":           "linked-text",
		"Ages, sexes & tables: a note":  "ages-sexes--tables-a-note",
		"PV_net and q_x":                "pv_net-and-q_x",
		"Mortality—exponential and UDD": "mortalityexponential-and-udd",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

// overviews are the product overviews, every file in
// docs/actuarial/products/, by file name, with their text.
func overviews(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(repoDocs, "products", "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no product documents: %v", err)
	}
	out := map[string]string{}
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = string(body)
	}
	return out
}

// Every product overview has the skill's seven sections, in order, and
// ends with its "Last reviewed" line.
func TestLayout(t *testing.T) {
	for name, text := range overviews(t) {
		if err := CheckLayout(text); err != nil {
			t.Errorf("products/%s: %v", name, err)
		}
	}
}

// The layout check passes the skill's pattern overview (the fixed
// deferred annuity's, the live document) and fails a document out of
// order or without its last line.
func TestCheckLayout(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoDocs, "products", "fixed_deferred_annuity.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckLayout(string(raw)); err != nil {
		t.Errorf("the pattern: %v", err)
	}
	var b strings.Builder
	for i, s := range Sections {
		if i == 2 {
			s = Sections[3]
		} else if i == 3 {
			s = Sections[2]
		}
		b.WriteString("## " + s + "\n\nText.\n\n")
	}
	if err := CheckLayout(b.String()); err == nil || !strings.Contains(err.Error(), "## headings") || !strings.Contains(err.Error(), "last line") {
		t.Errorf("out of order, no last line: %v", err)
	}
	if err := CheckLayout("## 2. What it covers\n" + strings.Join(Sections[1:], "\n") + "\nLast reviewed: 2026-11-23, 0.1.0.\n"); err == nil || !strings.Contains(err.Error(), "is section 1") {
		t.Errorf("a wrong number: %v", err)
	}
}

// Every product overview's worked example matches the engine: each tagged
// figure is the engine's value at the decimals printed. An overview has
// its inputs in testdata/docs/<product>/, and every folder there belongs
// to an overview.
func TestWorkedExamples(t *testing.T) {
	ids := gui.ProductDocuments()
	used := map[string]bool{}
	names := []string{}
	docs := overviews(t)
	for name := range docs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		id := ids[name]
		if id == "" {
			t.Errorf("products/%s: no product (helpProducts, internal/gui/help.go)", name)
			continue
		}
		used[id] = true
		dir := filepath.Join(examplesDir, id)
		if _, err := os.Stat(filepath.Join(dir, "projection.yaml")); err != nil {
			t.Errorf("products/%s: its worked example's inputs are not in testdata/docs/%s/ (projection.yaml): %v", name, id, err)
			continue
		}
		n, err := CheckExample(docs[name], dir, t.TempDir())
		if err != nil {
			t.Errorf("products/%s, the worked example (testdata/docs/%s):\n%v", name, id, err)
		}
		t.Logf("products/%s: %d figures checked", name, n)
	}
	entries, _ := os.ReadDir(examplesDir)
	for _, e := range entries {
		if e.IsDir() && !used[e.Name()] {
			t.Errorf("testdata/docs/%s: no product overview reads it (a file in docs/actuarial/products/)", e.Name())
		}
	}
}

// The mechanism on a throwaway example of its own: one deferred annuity
// record, one month. The figures pass as printed, at their decimals; a
// figure off by more than half a unit of its last digit, a column the
// engine does not write, a month with no row and an untagged document fail.
func TestCheckExample(t *testing.T) {
	dir := fixture(t, map[string]string{
		"projection.yaml":  throwawayProjection,
		"layout.yaml":      throwawayLayout,
		"assumptions.yaml": throwawayAssumptions,
		"inforce.csv": "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value\n" +
			"EX1,SPDA,M,60,2023-02-01,1000,single,1,100000.00,100000.00\n",
	})
	doc := `| Step | Result |
|---|---:|
| Monthly lapse rate | 0.4265% <!-- check: wx_monthly month=1 --> |
| Surrenders | 4.265319 <!-- check: lapses month=1 --> |
| Surrenders paid | 411,931.54 <!-- check: surrenders month=1 --> |
| Account value in force at month-end | 99,939,381.64<!-- check: account_value_eom month=1 --> |
| Net cash flow | (418,181.54) <!-- check: net_cash_flow month=1 --> |
| Net cash flow, the other way | −418,181.54 <!-- check: net_cash_flow month=1 --> and 1,000 <!-- check: inforce_bom month=1 --> |
| Cash value at the valuation date | 96,400,000.00 <!-- check: opening_cash_value_total file=policy_summary --> |
| Month 12, in force at the start | 954.07 <!-- check: inforce_bom month=12 file=aggregate_cashflows --> |

` + "```\n| Not read | 1 <!-- check: no_such_column month=1 --> |\n```\n"
	n, err := CheckExample(doc, dir, t.TempDir())
	if err != nil || n != 9 {
		t.Fatalf("%d figures: %v", n, err)
	}
	bad := strings.NewReplacer("411,931.54", "411,931.55", "99,939,381.64<", "99,939,381.6<",
		"wx_monthly month=1", "wx_monthly month=13", "lapses month=1", "lapse month=1").Replace(doc)
	_, err = CheckExample(bad, dir, t.TempDir())
	if err == nil {
		t.Fatal("a drifted figure passes")
	}
	for _, want := range []string{
		"411,931.55 surrenders month=1: the engine gives 411931.535",
		"0 rows of EX1_cashflows.csv match",
		"has no column lapse",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in\n%v", want, err)
		}
	}
	// 99,939,381.6 is the engine's value to one decimal: it passes.
	if strings.Contains(err.Error(), "99,939,381.6 ") {
		t.Errorf("a figure printed to fewer decimals fails:\n%v", err)
	}
	if _, err := CheckExample("No figures.\n", dir, t.TempDir()); err == nil || !strings.Contains(err.Error(), "no figure is tagged") {
		t.Errorf("an untagged document: %v", err)
	}
	if _, err := parseTags("| x | <!-- check: deaths week=1 --> |"); err == nil {
		t.Errorf("a tag with an unknown key and no figure passes")
	}
}

// The documentation builder and the old machinery are gone: the generator,
// its sources, the old worked examples and the old standard.
func TestNoStrayMachinery(t *testing.T) {
	for _, p := range []string{
		"cmd/builddocs", "internal/docsgen", "tools/run_examples.sh",
		"docs/actuarial/src", "docs/actuarial/examples", "docs/actuarial/drafts",
		"docs/actuarial/notation.md", "docs/actuarial/conventions.md", "docs/actuarial/changes.md",
		"docs/actuarial/findings.md", "docs/actuarial/README_coverage.md", "docs/Actuarial_Documentation.md",
	} {
		if _, err := os.Stat(filepath.Join("../..", p)); err == nil {
			t.Errorf("%s is back: the documentation series removed it (DC1)", p)
		}
	}
}

// fixture writes files (path relative to the root → content) under a new
// directory and returns it.
func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const throwawayProjection = `format_version: 2
valuation_date: 2026-01-31
horizon_years: 1
time_step: monthly
cash_flow_timing: 0.5
lines_of_business:
  - name: fda
    product: fda
    inforce: inforce.csv
    inforce_layout: layout.yaml
    assumptions: assumptions.yaml
`

const throwawayLayout = `name: "Example in-force file"
file:
  type: delimited
  delimiter: ","
  header: true
fields:
  id:            {column: id}
  plan_code:     {column: plan_code}
  sex:           {column: sex}
  issue_age:     {column: issue_age}
  issue_date:    {column: issue_date, date_format: YYYY-MM-DD}
  policy_count:  {column: policy_count}
  premium_mode:  {column: premium_mode}
  pay_years:     {column: pay_years}
  modal_premium: {column: modal_premium}
  face:          {value: 0}
  account_value: {column: account_value}
`

const throwawayAssumptions = `format_version: 2
discount_rate: 0.045
lapse:
  rates_by_policy_year:
    - {value: [0.05]}
expenses:
  items:
    - {name: Maintenance per policy, charged_on: per_policy, rate: 75.00}
account_value:
  crediting:
    guarantee_months: 12
    renewal: {rate: 0.045}
  contract:
    free_withdrawal: 0.10
    surrender_charge_by_policy_year:
      - {value: [0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01]}
`
