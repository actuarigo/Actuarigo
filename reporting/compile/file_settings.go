package compile

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A file setting (kind: file, EB1a) names a file of the model's: a path
// relative to the reporting setup file. Blank, it reads the plan's own
// default (the program's blank template), or none.

// settingPath is a file setting's value resolved against the setup's
// folder, "" when the value is blank.
func settingPath(setup reporting.Setup, v any) string {
	s, _ := v.(string)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return yamlx.Resolve(filepath.Dir(setup.File), s)
}

// assetOverlaysOf are the asset overlays a run step reads, in order (EB2b
// §1.1): each path, and for setting.<name> the file the setting names,
// else the setting's default; a setting with neither reads nothing. None
// for a step with no overlay.
func (c *compiler) assetOverlaysOf(fs *fstep) []string {
	var out []string
	for _, p := range fs.s.Run.AssetOverlay {
		name, ok := strings.CutPrefix(p, "setting.")
		if !ok {
			out = append(out, p)
			continue
		}
		if file := settingPath(c.setup, fs.settings[name]); file != "" {
			out = append(out, file)
		} else if def, _ := settingDecls(fs.p)[name].Default.(string); def != "" {
			out = append(out, def)
		}
	}
	return out
}

// OverlayTables are the tables the asset overlay files read (their spread
// and default cost tables, assets.Overlay.Tables), for a close to hold
// with the files; a file that does not load names none (its solve says
// why).
func OverlayTables(files []string) []string {
	var out []string
	for _, f := range files {
		ov, err := assets.LoadOverlay(f)
		if err != nil {
			continue
		}
		for _, t := range ov.Tables {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// snapshotOverlayOf is the liability overlay an assumptions snapshot step
// names: its path, or for overlay: setting.<name> the file the setting
// names (US4); "" for none. blank is, for a setting left blank, its
// declared blank meaning (the plan's words, said once in the close's
// information), "" otherwise.
func (c *compiler) snapshotOverlayOf(fs *fstep) (path, blank, missing string) {
	p := fs.s.Snapshot.Overlay
	name, ok := strings.CutPrefix(p, "setting.")
	if !ok {
		return p, "", ""
	}
	if file := settingPath(c.setup, fs.settings[name]); file != "" {
		// One of a sensitivities file's sensitivities, by its name (UP2b):
		// a name the file no longer holds (renamed or removed) is none.
		f, sens := runner.SplitSensitivity(file)
		if sens == "" || runner.HasSensitivity(f, sens) {
			return file, "", ""
		}
		missing = fmt.Sprintf("The sensitivity %q is no longer in the model.", sens)
	}
	return "", settingDecls(fs.p)[name].Blank, missing
}

// Chapter settings (US4): a chapter's nested plan may declare settings the
// valuation file gives under its chapter's key (us_stat: <chapter>:), not
// under settings:. These are their names, each with the chapter choice it
// reads.
const (
	SettingPrudentEstimate = "prudent_estimate" // a file: ChapterChoices.PrudentEstimate, one of its sensitivities by name where it gives one (runner.SensitivityIn)
	SettingAssetRules      = "asset_rules"      // a file: ChapterChoices.AssetRules
	// SettingAltStrategy is VM-20 7.E.1.g's strategies run: both
	// (AltStrategyBoth, the blank) or the company's alone (AltStrategyCompany,
	// ChapterChoices.AltDemonstrated).
	SettingAltStrategy = "alt_strategy"
	AltStrategyBoth    = "both"
	AltStrategyCompany = "company_only"
)

// givenSettings are the settings setup gives plan p: its regime's
// settings:, with, for a chapter's plan, the chapter choices it declares
// a setting for (a value under settings: stands).
func givenSettings(setup reporting.Setup, p *plan.Plan, chapter string) map[string]any {
	given := setup.Settings[p.Regime]
	if chapter == "" {
		return given
	}
	ch, ok := setup.USStat.Chapters[chapter]
	if !ok {
		return given
	}
	declared := map[string]bool{}
	for _, d := range p.Settings {
		declared[d.Name] = true
	}
	out := maps.Clone(given)
	put := func(name string, v any, set bool) {
		if !set || !declared[name] {
			return
		}
		if _, stands := out[name]; stands {
			return
		}
		if out == nil {
			out = map[string]any{}
		}
		out[name] = v
	}
	put(SettingPrudentEstimate, runner.SensitivityIn(ch.PrudentEstimate, ch.PrudentEstimateName), ch.PrudentEstimate != "")
	put(SettingAssetRules, ch.AssetRules, ch.AssetRules != "")
	put(SettingAltStrategy, AltStrategyCompany, ch.AltDemonstrated)
	return out
}

// SettingFiles are the files a plan's file settings read under setup, its
// nested plans' too: each value the setup gives (a member map's values
// included), resolved against the setup's folder, and each declared
// default. A period snapshots them with the plan's files.
func SettingFiles(setup reporting.Setup, p *plan.Plan) []string {
	var out []string
	add := func(path string) {
		if path != "" && !slices.Contains(out, path) {
			out = append(out, path)
		}
	}
	var overlays []string // the files an asset_overlay: setting.<name> reads
	var walk func(p *plan.Plan, chapter string)
	walk = func(p *plan.Plan, chapter string) {
		if p == nil {
			return
		}
		given := givenSettings(setup, p, chapter)
		if r := setup.USStat.Chapters[chapter].NPRRates; chapter != "" && r != nil {
			add(settingPath(setup, r.Series)) // the net premium reserve's Moody's averages (US4)
		}
		asOverlay := map[string]bool{}
		for _, s := range p.Steps {
			if s.Run != nil {
				for _, o := range s.Run.AssetOverlay {
					if name, ok := strings.CutPrefix(o, "setting."); ok {
						asOverlay[name] = true
					}
				}
			}
		}
		for _, d := range p.Settings {
			if d.Kind != "file" {
				continue
			}
			add := add
			if base := add; asOverlay[d.Name] {
				add = func(path string) {
					base(path)
					if path != "" {
						overlays = append(overlays, path)
					}
				}
			}
			if def, _ := d.Default.(string); def != "" {
				add(def)
			}
			switch v := given[d.Name].(type) {
			case map[string]any:
				for _, k := range slices.Sorted(maps.Keys(v)) {
					if members, ok := v[k].(map[string]any); ok {
						for _, m := range slices.Sorted(maps.Keys(members)) {
							add(settingPath(setup, members[m]))
						}
						continue
					}
					add(settingPath(setup, v[k]))
				}
			default:
				add(settingPath(setup, v))
			}
		}
		for _, s := range p.Steps {
			if s.Nested != nil {
				ch, _ := s.Scope["chapter"].(string)
				walk(s.Nested.Loaded, ch)
			}
		}
	}
	walk(p, "")
	// The tables an asset rules file names, wherever they are (its spread
	// and default cost tables, VM-20's NAIC tables), are held with it (EB2b
	// §1, US2a).
	for _, t := range OverlayTables(overlays) {
		add(t)
	}
	return out
}
