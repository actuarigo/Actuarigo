package compile

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// An empty multiplier is an unfilled template, not an implicit unit stress.
// This check is generic to sensitivity overlays and does not name a regime.
// One sensitivity of a file of several, by its name (runner.SensitivityIn,
// UP2b), is that sensitivity's alone.
func unfilledStress(path string) (string, error) {
	path, name := runner.SplitSensitivity(path)
	data, err := yamlx.ReadYAML(path)
	if err != nil {
		return path, err
	}
	var doc struct {
		Sensitivities []struct {
			Name     string `yaml:"name"`
			AllLines string `yaml:"all_lines"`
		} `yaml:"sensitivities"`
	}
	if err = yamlx.Unmarshal(data, &doc); err != nil {
		return path, err
	}
	for _, sens := range doc.Sensitivities {
		if sens.AllLines == "" || name != "" && sens.Name != name {
			continue
		}
		file := sens.AllLines
		if !filepath.IsAbs(file) {
			file = stressFile(path, file)
		}
		data, err = yamlx.ReadYAML(file)
		if err != nil {
			return file, err
		}
		var values any
		if err = yamlx.Unmarshal(data, &values); err != nil {
			return file, err
		}
		var walk func(any, string) error
		walk = func(v any, at string) error {
			switch x := v.(type) {
			case map[string]any:
				for key, value := range x {
					if (key == "times" || key == "plus") && value == nil {
						return fmt.Errorf("%s: %s%s is unfilled: supply the user's stress multiplier", file, at, key)
					}
					if err := walk(value, at+key+"."); err != nil {
						return err
					}
				}
			case []any:
				for _, value := range x {
					if err := walk(value, at); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err = walk(values, ""); err != nil {
			return file, err
		}
	}
	return "", nil
}

// StressTemplateRequirement is the compiler's readback for an unfilled or
// unreadable sensitivity template. Callers add their basis/member identity;
// they never substitute a neutral multiplier for a missing operand.
func StressTemplateRequirement(path string) *MissingInput {
	file, err := unfilledStress(path)
	if err == nil {
		return nil
	}
	return &MissingInput{What: fmt.Sprintf("stress file %s is not filled: %v", filepath.Base(path), err), Kind: "stress", Ref: strings.TrimSuffix(filepath.Base(path), ".yaml"), File: file}
}
