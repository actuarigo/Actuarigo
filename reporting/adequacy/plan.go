package adequacy

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

//go:embed aat/plan.yaml
var Resource string

type Plan struct {
	Version  int                 `yaml:"-"`
	After    string              `yaml:"after"`
	Tax      string              `yaml:"tax"`
	Discount string              `yaml:"discount"`
	Release  string              `yaml:"release"`
	Variants []string            `yaml:"variants"`
	Common   []string            `yaml:"common"`
	Files    map[string][]string `yaml:"files"`
}

func Load(path string) (Plan, error) {
	var p Plan
	f, err := yamlx.Load(path, &p)
	if err != nil {
		return p, err
	}
	p.Version, err = yamlx.Version(f.Raw)
	if err != nil || p.Version != 1 || p.After != "close" || len(p.Files) == 0 || len(p.Variants) == 0 {
		return p, fmt.Errorf("%s: unsupported asset adequacy plan", path)
	}
	return p, nil
}

type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Unit     string `json:"unit"`
	Blank    string `json:"blank"`
	Nullable bool   `json:"nullable"`
}

// Fields is the ordered schema for both CSV and index consumers.
func (p Plan) Fields(file string) []Field {
	columns, ok := p.Files[file]
	if !ok {
		return nil
	}
	var fields []Field
	for _, name := range slices.Concat(p.Common, columns) {
		f := Field{Name: name, Label: strings.ReplaceAll(name, "_", " "), Unit: "currency", Nullable: true, Blank: "unavailable"}
		switch name {
		case "schema_version", "records", "probes", "event_sequence", "trial_id":
			f.Unit = "integer"
		case "valuation_date", "date":
			f.Unit = "ISO date"
		case "month", "horizon", "first_breach", "first_negative", "monthly_month", "annual_month", "minimum_month":
			f.Unit = "months"
		case "share", "scale", "weight", "discount":
			f.Unit = "factor"
		case "treasury":
			f.Unit = "annual effective rate"
		case "december", "terminal", "settled", "breach":
			f.Unit = "boolean"
		case "value":
			f.Unit = "row unit"
		case "notice", "close_id", "entity", "scope_kind", "scope_id", "set", "scenario", "variant", "availability", "reason", "block", "line", "cell", "chapter", "coverage_reason", "source", "segment", "holding", "authority", "coverage", "evidence", "member", "component", "unit":
			f.Unit = "text"
			f.Blank = "not applicable"
		}
		switch name {
		case "schema_version", "notice", "close_id", "valuation_date", "entity", "scope_kind", "scope_id", "availability":
			f.Nullable = false
			f.Blank = ""
		}
		switch name {
		case "nii":
			f.Label = "net investment income"
		case "npr":
			f.Label = "net premium reserve"
		case "pv":
			f.Label = "present value of surplus"
		case "pimr":
			f.Label = "pre-tax interest maintenance reserve"
		case "avr_excluded":
			f.Label = "excluded asset valuation reserve"
		}
		f.Label = strings.ReplaceAll(f.Label, "imr", "interest maintenance reserve")
		fields = append(fields, f)
	}
	return fields
}
