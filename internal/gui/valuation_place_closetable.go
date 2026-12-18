package gui

// A table of the current close that the basis's asset rules read
// (vinCloseTable, by the asset rules key naming it; UP1a placed the rows,
// UP2d reads and saves them). The tables belong to the close (UP_overview
// D3, P2): each is read from the asset rules the close runs under (the
// close's at_close entry names them, else an earlier close's, else the
// valuation file's one standing file: reporting.Setup.AtDate), shown and
// edited as a table of the close (the standard table field on its
// declared shape, its table page within the valuation's page: InPage),
// and saved into an asset rules file of the close's own, which the program
// writes beside the close's other files (<valuation>/asset_rules/<date>.yaml)
// and names in the close's entry. The user never sees that file.
//
// The rows of the asset rules the engine replaces whole are saved together,
// as VP2c's are (ruleBlockOf): a save starts from the rules the close reads
// and applies all accepted table edits before writing either block. An
// existing file of the same close is rewritten in place. With every table
// blank and nothing else in the rules, the chapter's built-in rules apply
// (an entry that would carry an earlier close's tables is set blank).
// A place of valuationPlaces.

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
)

// closeRulesChapter is the chapter of the basis whose asset rules the
// close's tables are written into (reporting.USStatChapters).
const closeRulesChapter = "vm20"

const (
	closeCostTable    = "replace.defaults.baseline_table"
	closeCurrentTable = "replace.defaults.current_spread_table"
	closeLongTable    = "replace.defaults.long_term_spread_table"
)

// closeTablesWrittenWith are the asset rules keys no row shows, each with
// the close table row it is written with (withCloseTables: the spreads
// block takes the current and long-term spread tables): Used by says them
// as that row.
var closeTablesWrittenWith = map[string]string{
	"replace.spreads.table":           closeCurrentTable,
	"replace.spreads.long_term_table": closeLongTable,
}

// closeTables lists the table rows in save order and gives their default
// file names, as the published tables are called.
var closeTables = [...]struct{ key, name string }{
	{closeCostTable, "table_a"},
	{closeCurrentTable, "tables_f_g"},
	{closeLongTable, "tables_h_i"},
}

var closeTablePlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		rules, _ := p.s.closeRules(p.vc)
		doc, _ := p.s.marketDoc(rules)
		return closeTableIn(doc, rules, h.Key)
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		r.InPage = true
		r.TableShape = h.Table
		r.NewTable = p.s.newCloseTable(p.vc, h.Key)
		if h.Table == tableSpreadWAL && h.Blank != "" {
			r.Notes = map[string]string{"": h.Blank}
		}
		if path, _ := raw.(string); path != "" {
			r.ValueName = "#" + strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			if !p.s.files().Exists(path) {
				r.Error = fmt.Sprintf("%s: %s cannot be found.", h.Label, filepath.Base(path))
			}
			if _, from := p.s.closeRules(p.vc); from != "" && from != p.vc.date {
				r.Small = withCarried(r.Small, from, p.vc.date)
			}
		}
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		return sv.stageCloseTable(h, in, v)
	},
}

// closeRules is the asset rules file the current close reads for the
// chapter (a whole path, "" for the chapter's built-in rules) and the date
// of the at_close entry naming it ("" for the valuation file's standing
// one, or none).
func (s *Server) closeRules(vc *valuationCtx) (path, from string) {
	at := vc.setup.AtDate(vc.date)
	p := strings.TrimSpace(at.USStat.Chapters[closeRulesChapter].AssetRules)
	if p != "" {
		p = yamlx.Resolve(filepath.Dir(vc.setup.File), p)
	}
	_, from, _ = vc.setup.CloseAssetRules(vc.date, closeRulesChapter)
	return p, from
}

// closeTableIn is the table an asset rules file (doc, read from path) names at
// key, a whole path; nil for none.
func closeTableIn(doc map[string]any, path, key string) any {
	p, _ := lookupPath(doc, key).(string)
	if strings.TrimSpace(p) == "" {
		return nil
	}
	return filepath.Clean(yamlx.Rel(path, strings.TrimSpace(p)))
}

// closeRulesDir is the folder of the valuation's asset rules of its
// closes: <valuation>/asset_rules beside the valuation's file, as its
// curves are in <valuation>/curves.
func closeRulesDir(vc *valuationCtx) string {
	return filepath.Join(filepath.Dir(vc.setup.File), safeName(vc.name), "asset_rules")
}

// closeRulesTarget is the file a save of the current close's tables writes:
// the close's own (named by its own entry, in place), else a new one,
// <valuation>/asset_rules/<date>.yaml, with _2, _3, … when another file
// has the name.
func (s *Server) closeRulesTarget(vc *valuationCtx) string {
	if p, from := s.closeRules(vc); p != "" && from == vc.date {
		return p
	}
	dir := closeRulesDir(vc)
	for n := 1; ; n++ {
		name := vc.date + ".yaml"
		if n > 1 {
			name = vc.date + "_" + strconv.Itoa(n) + ".yaml"
		}
		if p := filepath.Join(dir, name); !s.files().Exists(p) {
			return p
		}
	}
}

// newCloseTable is the file a new table of the row at key is written to,
// in the close's folder of tables (<valuation>/asset_rules/<date>/), by
// the published table's name, _2, _3, … when a file has the name.
func (s *Server) newCloseTable(vc *valuationCtx, key string) string {
	dir := filepath.Join(closeRulesDir(vc), vc.date)
	for _, table := range closeTables {
		if table.key != key {
			continue
		}
		for n := 1; ; n++ {
			name := table.name
			if n > 1 {
				name += "_" + strconv.Itoa(n)
			}
			if p := filepath.Join(dir, name+".csv"); !s.files().Exists(p) {
				return p
			}
		}
	}
	return ""
}

// closeEntryKey is the valuation file's key naming the close's asset rules
// (reporting's at_close.<date>.us_stat.<chapter>.asset_rules).
func closeEntryKey(date string) string {
	return "at_close." + date + "." + reporting.CloseBlockKey + "." + closeRulesChapter + ".asset_rules"
}

// stageCloseTable validates a row's edit before the save applies all the
// accepted table changes together. An empty string clears the table.
func (sv *valuationSaving) stageCloseTable(h valuationHome, in string, v any) error {
	s, vc := sv.s, sv.vc
	table := ""
	if p, _ := v.(string); strings.TrimSpace(p) != "" {
		table = yamlx.Resolve(filepath.Dir(vc.setup.File), strings.TrimSpace(p))
		// A table that cannot be what its row reads refuses this row's
		// change alone, in plain words; one that cannot be found is the
		// page's one red.
		if !s.files().Exists(table) {
			sv.Refuse(in, fmt.Sprintf("%s: %s cannot be found.", h.Label, filepath.Base(table)), true)
			return nil
		}
		if c := shapeCheck(h.Table, table, filepath.Base(table)); c.Wrong != "" || c.Problem != "" {
			sv.Refuse(in, h.Label+": "+c.Wrong+c.Problem, false)
			return nil
		}
	}
	if sv.closeTableEdits == nil {
		sv.closeTableEdits = map[string]string{}
	}
	sv.closeTableEdits[h.Key] = table
	return nil
}

// saveCloseTables writes the close's two whole replacement blocks once,
// using saved row values for every table this request leaves alone.
func (sv *valuationSaving) saveCloseTables() error {
	if len(sv.closeTableEdits) == 0 {
		return nil
	}
	s, vc := sv.s, sv.vc
	from, _ := s.closeRules(vc)
	var doc map[string]any
	if from != "" {
		d, err := s.marketDoc(from)
		if err != nil {
			return err
		}
		doc = copyDoc(d)
		wholePaths(doc, from)
	}
	before := copyDoc(doc)
	doc = withCloseTables(doc, sv.closeTableEdits)
	if from != "" && sameRule(before, doc) {
		return nil
	}
	entry := closeEntryKey(vc.date)
	if builtinOnly(doc) {
		// The entry is blank where it would otherwise read carried or
		// standing rules. The chapter's built-in rules then apply.
		if from != "" {
			putPath(sv.file, entry, "")
		}
		return nil
	}
	target := s.closeRulesTarget(vc)
	data, err := closeRulesText(vc, doc, target)
	if err != nil {
		return err
	}
	sv.Write(target, data)
	putPath(sv.file, entry, relTo(filepath.Dir(vc.setup.File), target))
	return nil
}

// withCloseTables sets the default-cost tables in published order, then
// derives both reinvestment paths from the finished default-cost block.
// With no current table, the long-term table is kept for default costs
// and reinvestment uses each block's own spreads.
func withCloseTables(doc map[string]any, edits map[string]string) map[string]any {
	if doc == nil {
		doc = map[string]any{}
	}
	rep, _ := doc["replace"].(map[string]any)
	if rep == nil {
		rep = map[string]any{}
		doc["replace"] = rep
	}
	defaults, _ := rep[ruleBlockName(ruleDefaults)].(map[string]any)
	if defaults == nil {
		defaults = map[string]any{}
		rep[ruleBlockName(ruleDefaults)] = defaults
	}
	defaults["method"] = assets.DefaultVM20
	for _, table := range closeTables {
		if path, sent := edits[table.key]; sent {
			setOrDelete(defaults, strings.TrimPrefix(table.key, ruleDefaults+"."), path)
		}
	}

	_, currentEdited := edits[closeCurrentTable]
	_, longEdited := edits[closeLongTable]
	if !currentEdited && (!longEdited || ruleBlank(defaults["current_spread_table"])) {
		return doc
	}

	spreads, _ := rep[ruleBlockName(ruleSpreads)].(map[string]any)
	if spreads == nil {
		spreads = map[string]any{}
	}
	if current := defaults["current_spread_table"]; !ruleBlank(current) {
		spreads["method"] = assets.SpreadsVM20
		spreads["table"] = current
		setOrDelete(spreads, "long_term_table", defaults["long_term_spread_table"])
	} else {
		delete(spreads, "table")
		delete(spreads, "long_term_table")
		delete(spreads, "method")
	}
	if len(spreads) == 0 {
		delete(rep, ruleBlockName(ruleSpreads))
	} else {
		rep[ruleBlockName(ruleSpreads)] = spreads
	}
	return doc
}

// ruleBlockName is a block's key under replace: ("replace.defaults":
// "defaults").
func ruleBlockName(block string) string { return strings.TrimPrefix(block, "replace.") }

// builtinOnly reports whether the asset rules give nothing but the
// chapter's built-in rules: VM-20's default costs with no table, nothing
// else replaced, no cash, forbid or reinvestment mix.
func builtinOnly(doc map[string]any) bool {
	for k, v := range doc {
		switch k {
		case "format_version", "asset_overlay", "label":
		case "replace":
			rep, _ := v.(map[string]any)
			for b, x := range rep {
				d, _ := x.(map[string]any)
				if b != ruleBlockName(ruleDefaults) || len(d) != 1 || d["method"] != assets.DefaultVM20 {
					return false
				}
			}
		default:
			if !ruleBlank(v) {
				return false
			}
		}
	}
	return true
}

// wholePaths makes the asset rules' file paths (assets.OverlayPathKeys)
// whole, against the rules file at path.
func wholePaths(doc map[string]any, path string) {
	for _, k := range assets.OverlayPathKeys {
		if p, ok := lookupPath(doc, k).(string); ok && strings.TrimSpace(p) != "" {
			putPath(doc, k, filepath.Clean(yamlx.Rel(path, strings.TrimSpace(p))))
		}
	}
}

// closeRulesText is the close's asset rules file: the program's line on
// what it is, then doc with each file path relative to the file (at
// target), every number a plain decimal.
func closeRulesText(vc *valuationCtx, doc map[string]any, target string) ([]byte, error) {
	out := copyDoc(doc)
	for _, k := range assets.OverlayPathKeys {
		if p, ok := lookupPath(out, k).(string); ok && filepath.IsAbs(p) {
			putPath(out, k, relTo(filepath.Dir(target), p))
		}
	}
	out["format_version"] = 1
	if ruleBlank(out["asset_overlay"]) {
		out["asset_overlay"] = safeName(vc.name) + "_" + closeRulesChapter
	}
	if ruleBlank(out["label"]) {
		out["label"] = "VM-20 asset rules of the " + vc.date + " close"
	}
	body, err := yaml.Marshal(plainNumbers(out))
	if err != nil {
		return nil, err
	}
	head := "# " + vc.name + "'s VM-20 asset rules at the " + vc.date + " close: the NAIC tables entered on Assets and Reinvestment, written by the valuation's pages.\n"
	text := append([]byte(head), body...)
	if err := yamlx.CheckFinite(text, target); err != nil {
		return nil, err
	}
	return text, nil
}
