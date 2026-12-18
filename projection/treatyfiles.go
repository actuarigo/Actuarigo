package projection

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TreatyFile is one treaty file a line names (reinsurance:): its path, and
// the allowances the line overrides on its treaties, by treaty name
// (allowance_overrides: an allowance_pct_of_premium_by_policy_year each;
// nil for none). The overrides are the line's only (reinsurance.Join).
type TreatyFile struct {
	Path               string
	AllowanceOverrides map[string]assumptions.Varying[[]float64]
	// OverrideText is each override's value as the file gives it, by
	// treaty name, in a canonical text (JSON, keys sorted): what the LCF
	// key holds of it (internal/runner/lcfkey.go).
	OverrideText map[string]string
}

// ReinsuranceFile is the treaty file of a line that names one, "" for a
// line that names none or several.
func (l *Line) ReinsuranceFile() string {
	if len(l.Reinsurance) != 1 {
		return ""
	}
	return l.Reinsurance[0].Path
}

// ReinsurancePaths are the treaty files the line names, in list order.
func (l *Line) ReinsurancePaths() []string {
	out := make([]string, len(l.Reinsurance))
	for i, f := range l.Reinsurance {
		out[i] = f.Path
	}
	return out
}

// treatyFilesFile is a line's reinsurance key as written: one path (List
// false), or a list whose items are paths or {file, allowance_overrides}.
type treatyFilesFile struct {
	One    string
	List   []treatyLinkFile
	IsList bool
}

// UnmarshalYAML accepts a path or a list.
func (f *treatyFilesFile) UnmarshalYAML(unmarshal func(any) error) error {
	var one string
	if err := unmarshal(&one); err == nil {
		*f = treatyFilesFile{One: one}
		return nil
	}
	var list []treatyLinkFile
	if err := unmarshal(&list); err != nil {
		return fmt.Errorf("reinsurance: give a treaty file, or a list of treaty files (each a path, or {file, allowance_overrides}): %w", err)
	}
	*f = treatyFilesFile{List: list, IsList: true}
	return nil
}

// treatyLinkFile is one item of a line's list of treaty files: a path, or
// a map.
type treatyLinkFile struct {
	Path               *string                                   `yaml:"-"`
	File               *string                                   `yaml:"file"`
	AllowanceOverrides map[string]assumptions.Varying[[]float64] `yaml:"allowance_overrides" blank:"0" blankclass:"feature"` // optional; by treaty name in the file
	overrideText       map[string]string                         // each override's canonical text (TreatyFile.OverrideText)
}

// UnmarshalYAML accepts a path or a {file, allowance_overrides} map; any
// other key is an error.
func (l *treatyLinkFile) UnmarshalYAML(unmarshal func(any) error) error {
	var p string
	if err := unmarshal(&p); err == nil {
		*l = treatyLinkFile{Path: &p}
		return nil
	}
	type plain treatyLinkFile
	if err := unmarshal((*plain)(l)); err != nil {
		return err
	}
	var raw map[string]any // the item as given, for its overrides' text
	if err := unmarshal(&raw); err != nil {
		return err
	}
	overrides, _ := raw["allowance_overrides"].(map[string]any)
	for name, v := range overrides {
		text, err := json.Marshal(v) // map keys sorted: the same value, the same text
		if err != nil {
			return fmt.Errorf("allowance_overrides: treaty %s: %w", name, err)
		}
		if l.overrideText == nil {
			l.overrideText = map[string]string{}
		}
		l.overrideText[strings.TrimSpace(name)] = string(text)
	}
	return nil
}

// treatyFiles reads a line's optional reinsurance key: nil for none (the
// key left out, blank, "none" or an empty list), else the files, relative
// paths resolved by rel.
func treatyFiles(v *treatyFilesFile, rel func(string) string, where string) ([]TreatyFile, []error) {
	if v == nil {
		return nil, nil
	}
	if !v.IsList {
		switch p := strings.TrimSpace(v.One); p {
		case "", "none":
			return nil, nil
		default:
			return []TreatyFile{{Path: rel(p)}}, nil
		}
	}
	var out []TreatyFile
	var errs []error
	for i, it := range v.List {
		at := fmt.Sprintf("%s: reinsurance[%d]", where, i)
		var p string
		switch {
		case it.Path != nil:
			p = *it.Path
		case it.File != nil:
			p = *it.File
		default:
			errs = append(errs, fmt.Errorf("%s: file is missing (the treaty file)", at))
			continue
		}
		switch p = strings.TrimSpace(p); p {
		case "", "none":
			errs = append(errs, fmt.Errorf("%s: %q is not a treaty file (leave it out of the list; an empty list is not reinsured)", at, p))
			continue
		}
		f := TreatyFile{Path: rel(p)}
		for name, a := range it.AllowanceOverrides {
			if f.AllowanceOverrides == nil {
				f.AllowanceOverrides = map[string]assumptions.Varying[[]float64]{}
			}
			f.AllowanceOverrides[strings.TrimSpace(name)] = a
		}
		f.OverrideText = it.overrideText
		out = append(out, f)
	}
	return out, errs
}
