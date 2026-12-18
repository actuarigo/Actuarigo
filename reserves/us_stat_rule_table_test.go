package reserves

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// TestRuleTableHasAMethod (UC3 §5): every row of the US statutory rule
// table (regimes/us_stat/methods.csv) names a reserve method that values
// its product: a legacy row's product has a statutory method in
// usStatMethods; a VM-20 row's product has a band in the VM-20 chapter's
// net premium reserve template (regimes/us_stat/vm20/reserves/
// vm20_npr.template.yaml, loaded as the chapter writes it) whose method is a
// registered band method; any other chapter is one the basis's plan
// declares not built (regimes/us_stat/plan.yaml, methods: not_built), so its
// records are said not valued. A product added to the rule table with
// nothing to value it fails here.
func TestRuleTableHasAMethod(t *testing.T) {
	regime := "../regimes/us_stat"
	raw, err := os.ReadFile(filepath.Join(regime, "methods.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var body []string
	for _, ln := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(ln, "#") && strings.TrimSpace(ln) != "" {
			body = append(body, ln)
		}
	}
	rows, err := yamlx.NewCSVReader(strings.NewReader(strings.Join(body, "\n"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 2 || strings.Join(rows[0], ",") != "product,issued_from,issued_before,chapter,election" {
		t.Fatalf("methods.csv's header %v", rows[0])
	}

	// The plan's chapters declared not built.
	var plan struct {
		Methods struct {
			NotBuilt map[string]string `yaml:"not_built"`
		} `yaml:"methods"`
	}
	planRaw, err := os.ReadFile(filepath.Join(regime, "plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(planRaw, &plan); err != nil {
		t.Fatal(err)
	}

	// The VM-20 template written as the chapter writes it (the compile's
	// nprBasis, reporting/compile/npr_basis.go): a seed, the Moody's
	// averages beside it as moodys.csv, the shipped 2017 CSO.
	dir := t.TempDir()
	tmpl, err := os.ReadFile(filepath.Join(regime, "vm20/reserves/vm20_npr.template.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	basisText := strings.NewReplacer("{{seed}}", "{year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}", "{{series_sha256}}", "test", "{{indexed_guarantee}}", "", "{{option_pricing}}", "").Replace(string(tmpl))
	for name, from := range map[string]string{
		"moodys.csv":              "../testdata/us_stat/moodys_june30.csv",
		"2017_cso_loaded_anb.csv": "../tables/USA_Mortality/2017_cso_loaded_anb.csv",
	} {
		b, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "basis.yaml"), []byte(basisText), 0o644); err != nil {
		t.Fatal(err)
	}
	vm20, err := loadUSStatBasis(filepath.Join(dir, "basis.yaml"))
	if err != nil {
		t.Fatalf("the VM-20 template does not load as the chapter writes it: %v", err)
	}

	chapters := map[string]int{}
	for _, r := range rows[1:] {
		product, chapter := r[0], r[3]
		chapters[chapter]++
		switch chapter {
		case "legacy":
			if usStatMethods[product] == nil {
				t.Errorf("rule table row %v: product %s has no legacy statutory method (usStatMethods)", r, product)
			}
		case "vm20":
			bands, err := vm20.bands(product)
			if err != nil {
				t.Errorf("rule table row %v: %v", r, err)
				continue
			}
			for _, b := range bands {
				if b.life == nil || b.life.method != methodVM20NPR || bandMethod(&b) == nil {
					t.Errorf("rule table row %v: the VM-20 template's band %s of %s has no registered net premium reserve method", r, b.name, product)
				}
			}
		default:
			if plan.Methods.NotBuilt[chapter] == "" {
				t.Errorf("rule table row %v: chapter %s is neither valued nor declared not built", r, chapter)
			}
		}
	}
	if chapters["legacy"] == 0 || chapters["vm20"] == 0 {
		t.Errorf("the rule table's chapters %v: no legacy or no VM-20 row", chapters)
	}
}
