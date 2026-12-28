package compile

import (
	"fmt"
	"math"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// stressFile is the file a stress file at path names.
func stressFile(path, file string) string { return yamlx.Rel(path, file) }

// DeclaredStressRequirement checks only an explicitly paired required stress.
// Ordinary identity sensitivities have no mandatory shock operator contract.
func DeclaredStressRequirement(path string, declarations []plan.StressDecl) *MissingInput {
	setting := ""
	for _, decl := range declarations {
		if filepath.Clean(decl.File) == filepath.Clean(path) && decl.ShockSetting != "" {
			setting = decl.ShockSetting
			break
		}
	}
	if setting == "" {
		return nil
	}
	missing := func(file string, why any) *MissingInput {
		return &MissingInput{Kind: "stress", Ref: path, File: file, What: fmt.Sprintf("stress file %s is not filled: %v", filepath.Base(path), why)}
	}
	raw, err := yamlx.ReadYAML(path)
	if err != nil {
		return missing(path, err)
	}
	var doc struct {
		Sensitivities []struct {
			AllLines string         `yaml:"all_lines"`
			Lines    map[string]any `yaml:"lines"`
		} `yaml:"sensitivities"`
	}
	if err = yamlx.Unmarshal(raw, &doc); err != nil {
		return missing(path, err)
	}
	var files []string
	for _, sens := range doc.Sensitivities {
		if sens.AllLines != "" {
			files = append(files, sens.AllLines)
		}
		for _, value := range sens.Lines {
			switch value := value.(type) {
			case string:
				files = append(files, value)
			case map[string]any:
				if file, ok := value["assumptions"].(string); ok && file != "" {
					files = append(files, file)
				}
			}
		}
	}
	first := path
	provided := false
	for i, file := range files {
		if !filepath.IsAbs(file) {
			file = stressFile(path, file)
		}
		if i == 0 {
			first = file
		}
		raw, err = yamlx.ReadYAML(file)
		if err != nil {
			return missing(file, err)
		}
		var values any
		if err = yamlx.Unmarshal(raw, &values); err != nil {
			return missing(file, err)
		}
		var walk func(any) bool
		walk = func(value any) bool {
			switch value := value.(type) {
			case map[string]any:
				for key, item := range value {
					if key == "times" || key == "plus" {
						if n, ok := yamlx.YAMLNumber(item); ok && !math.IsNaN(n) && !math.IsInf(n, 0) {
							return true
						}
					}
					if walk(item) {
						return true
					}
				}
			case []any:
				for _, item := range value {
					if walk(item) {
						return true
					}
				}
			}
			return false
		}
		provided = provided || walk(values)
	}
	if !provided {
		return missing(first, fmt.Sprintf("%s: supply a numeric shock operator paired with setting.%s; the required stress has no supplied shock", first, setting))
	}
	return nil
}
