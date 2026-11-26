package period

import (
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// StressReadbackReader supplies the model file access used by stress inspection.
type StressReadbackReader struct {
	ReadFile         func(string) ([]byte, error)
	LiabilityOptions assumptions.LoadOptions
}

type StressGroupsReadback struct {
	Bases     []StressBasisReadback `json:"bases"`
	QuietNote string                `json:"quiet_note,omitempty"`
}
type StressBasisReadback struct {
	Regime   string           `json:"regime"`
	Label    string           `json:"label"`
	Stresses []StressReadback `json:"stresses"`
}
type StressPairReadback struct {
	Member      string   `json:"member"`
	Setting     string   `json:"setting"`
	Value       any      `json:"value"`
	Multiplier  *float64 `json:"multiplier"`
	Text        string   `json:"text"`
	Consequence string   `json:"consequence,omitempty"`
}
type StressEditReadback struct {
	Line string `json:"line"`
	Path string `json:"path"`
	Href string `json:"href"`
}
type StressReadback struct {
	Name        string               `json:"name"`
	File        string               `json:"file"`
	Href        string               `json:"href"`
	Lines       []string             `json:"lines"`
	LinesText   string               `json:"lines_text"`
	Filled      bool                 `json:"filled"`
	Status      string               `json:"status"`
	Requirement string               `json:"requirement,omitempty"`
	Notes       []string             `json:"notes"`
	Edits       []StressEditReadback `json:"edits"`
	Pairs       []StressPairReadback `json:"pairs"`
}

func (s StressReadbackReader) Read(setup reporting.Setup, plans []*plan.Plan, st projection.Settings) (*StressGroupsReadback, error) {
	groups := []StressBasisReadback{}
	quiet := ""
	unavailable := false
	for _, p := range plans {
		scope, err := compile.EffectiveScope(setup, p, st.Structure, st.Lines)
		if err != nil {
			return nil, err
		}
		if scope.Empty {
			continue
		}
		settings, err := compile.EffectiveStructureSettings(setup, p, st.Structure)
		if err != nil {
			return nil, err
		}
		// The stress files a plan declares (P10's plan folders); no folder
		// of stress files is read (EB3: nothing is filled in a copy).
		files := []string{}
		for _, decl := range p.Stresses {
			if file := filepath.Clean(decl.File); decl.Change == nil && !slices.Contains(files, file) {
				files = append(files, file)
			}
		}
		sort.Strings(files)
		rows := []StressReadback{}
		for _, file := range files {
			rows = append(rows, s.File(p, file, scope, &st)...)
		}
		for _, decl := range p.Stresses {
			if decl.Change != nil {
				rows = append(rows, ChangeReadback(decl, settings, scope, &st))
			}
		}
		if len(rows) > 0 {
			groups = append(groups, StressBasisReadback{Regime: p.Regime, Label: p.Label, Stresses: rows})
			for _, row := range rows {
				if row.Requirement != "" {
					unavailable = true
				}
				for _, pair := range row.Pairs {
					if pair.Consequence != "" {
						unavailable = true
					}
				}
			}
		}
	}
	if unavailable {
		quiet = "Some reporting stresses are unavailable with the current inputs."
	}
	return &StressGroupsReadback{Bases: groups, QuietNote: quiet}, nil
}

// File is a declared stress file's read-back: the products each of its
// sensitivities changes and the override files to edit.
func (s StressReadbackReader) File(p *plan.Plan, file string, scope compile.ScopeMembers, st *projection.Settings) []StressReadback {
	row := StressReadback{Name: strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)), File: file, Href: "#/doc/sensitivities/" + url.PathEscape(file), Lines: []string{}, Notes: []string{}, Edits: []StressEditReadback{}, Pairs: []StressPairReadback{}, Status: "not filled in"}
	if missing := compile.StressTemplateRequirement(file); missing != nil {
		row.Requirement = missing.What
	} else if missing := compile.DeclaredStressRequirement(file, p.Stresses); missing != nil {
		row.Requirement = missing.What
	}
	raw, err := s.ReadFile(file)
	if err != nil {
		if row.Requirement == "" {
			row.Requirement = err.Error()
		}
		return []StressReadback{row}
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			if strings.TrimSpace(line) != "" {
				break
			}
			continue
		}
		row.Notes = append(row.Notes, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#")))
	}
	sensitivities, err := runner.LoadSensitivities(file)
	if err != nil {
		row.Requirement = err.Error()
		return []StressReadback{row}
	}
	out := []StressReadback{}
	for _, sensitivity := range sensitivities {
		current := row
		current.Name = sensitivity.Name
		current.Edits = []StressEditReadback{}
		current.Pairs = []StressPairReadback{}
		current.Lines = []string{}
		selected := []projection.Line{}
		for _, line := range st.Lines {
			block := st.Structure.BlockOf(line.Name)
			if block == nil || block.InNoEntity() || !slices.Contains(scope.Blocks, block.Name) {
				continue // a line in no entity is in no basis's scope (ST1a)
			}
			if sensitivity.AllLines != "" || sensitivity.Lines[line.Name] != "" {
				selected = append(selected, line)
				current.Lines = append(current.Lines, line.Name)
			}
		}
		current.LinesText = strings.Join(current.Lines, ", ")
		if len(current.Lines) == 0 {
			current.LinesText = "No products in this basis's scope"
		}
		products := []string{}
		for _, line := range selected {
			if !slices.Contains(products, line.Product) {
				products = append(products, line.Product)
			}
		}
		if sensitivity.AllLines != "" {
			href := stressHref(sensitivity.Name, "", file)
			current.Edits = append(current.Edits, StressEditReadback{Line: "Every product", Path: sensitivity.AllLines, Href: href})
			current.Href = href
		}
		for _, name := range sensitivity.LineOrder {
			for _, line := range selected {
				if line.Name == name {
					path := sensitivity.Lines[name]
					current.Edits = append(current.Edits, StressEditReadback{Line: name, Path: path, Href: stressHref(sensitivity.Name, name, file)})
				}
			}
		}
		if current.Requirement == "" {
			for _, edit := range current.Edits {
				if edit.Line == "Every product" {
					err = runner.CheckAllLinesFile(edit.Path)
				} else {
					_, err = assumptions.LoadBasisWith(edit.Path, s.LiabilityOptions)
				}
				if err != nil {
					current.Requirement = err.Error()
					break
				}
			}
		}
		current.Filled = current.Requirement == ""
		if current.Filled {
			current.Status = "filled"
		}
		out = append(out, current)
	}
	return out
}

// ChangeReadback is a stress declared by its change (EB1a): the program
// writes its file, so there is no file to fill or pair to compare; it says
// the multiplier each block in scope runs under ("lapse rates × 1.40"), or
// why a block has none. A pair's Member names its block, which the row
// shows beside the text, so the text does not name it again (OT2c).
func ChangeReadback(decl plan.StressDecl, settings []compile.SettingValue, scope compile.ScopeMembers, st *projection.Settings) StressReadback {
	row := StressReadback{Name: decl.Name, Lines: []string{}, Notes: []string{"The program applies this stress from each block's shock."}, Edits: []StressEditReadback{}, Pairs: []StressPairReadback{}, Filled: true, Status: "filled"}
	for _, line := range st.Lines {
		block := st.Structure.BlockOf(line.Name)
		if block == nil || block.InNoEntity() || !slices.Contains(scope.Blocks, block.Name) || !projection.TakesKey(line.Product, decl.Change.Target) {
			continue
		}
		row.Lines = append(row.Lines, line.Name)
	}
	row.LinesText = strings.Join(row.Lines, ", ")
	if len(row.Lines) == 0 {
		row.LinesText = "No products in this basis's scope"
	}
	for _, value := range settings {
		if value.Declaration.Name != decl.ShockSetting {
			continue
		}
		member := strings.TrimPrefix(strings.TrimPrefix(value.Member, "block="), "entity=")
		if strings.HasPrefix(value.Member, "block=") && !slices.Contains(scope.Blocks, member) {
			continue
		}
		if strings.HasPrefix(value.Member, "entity=") && !slices.Contains(scope.Entities, member) {
			continue
		}
		pair := StressPairReadback{Member: member, Setting: decl.ShockSetting}
		shock, ok := 0.0, false
		if value.Set {
			pair.Value = value.Value
			shock, ok = toNumber(value.Value)
		}
		if !ok {
			pair.Text = "no shock is set"
			pair.Consequence = value.Requirement
			row.Pairs = append(row.Pairs, pair)
			continue
		}
		if x, err := compile.StressMultiplier(decl.Change, shock); err == nil {
			pair.Multiplier = &x
		}
		pair.Text = compile.StressChangeText(decl.Change, shock)
		row.Pairs = append(row.Pairs, pair)
	}
	return row
}

func toNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	}
	return 0, false
}

// stressHref is a stress's page (SN2b): its every-product file's
// (line "") or one product's, the product page in sensitivity mode; in,
// the sensitivities file that names it (a declared stress's own).
func stressHref(name, line, in string) string {
	h := "#/sensitivity/" + url.PathEscape(name) + "/products"
	if line != "" {
		h = "#/sensitivity/" + url.PathEscape(name) + "/product/" + url.PathEscape(line)
	}
	return h + "?in=" + url.QueryEscape(in)
}
