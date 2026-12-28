package gui

// UP1a: the rows of a valuation's page whose kind no page spec draws yet
// (valuationHome.Plain), and the places they read from that any basis
// could use: a key under the valuation file's own block for its basis
// (vinBlock), an entry of the current close's market file (vinMarket), a
// table of the close the basis's asset rules read (vinCloseTable), a value
// the server computes (vinComputed), a line of text (vinText). A plain row
// says its saved value in words, the server's; the page computes nothing
// (web/pages/valuation.js draws it read only). A group drawn per legal
// entity (GroupPer) is placed here too, each covered entity's groups in
// turn.

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// plainReader reads, once per page, the documents plain rows say values
// from: the valuation's file as the engine merges it, the current close's
// market file, and the asset rules files the basis's run steps read.
type plainReader struct {
	s  *Server
	vc *valuationCtx

	fileRead, marketRead, rulesRead bool
	file, market                    map[string]any
	rules                           []map[string]any // each asset rules file the valuation reads, in the order the engine lists them
}

func (s *Server) plainReader(vc *valuationCtx) *plainReader {
	return &plainReader{s: s, vc: vc}
}

// fileDoc is the valuation's file, the files it extends merged (nil when
// it cannot be read: the page names that file elsewhere).
func (p *plainReader) fileDoc() map[string]any {
	if !p.fileRead {
		p.fileRead = true
		if doc, _, _, err := yamlx.LoadMerged(p.vc.setup.File, nil); err == nil {
			text, _ := doc.Canonical()
			_ = yamlx.Decode(text, &p.file)
			putRight(p.file, p.vc.repairs)
		}
	}
	return p.file
}

// marketDoc is the current close's market file as the run reads it.
func (p *plainReader) marketDoc() map[string]any {
	if !p.marketRead {
		p.marketRead = true
		if path, _, _ := p.vc.closeMarket(); path != "" {
			p.market, _ = p.s.mergedDoc(path)
		}
	}
	return p.market
}

// rulesDocs are the asset rules files the valuation's run steps read: the
// files its plan's settings name that load as asset rules (compile.
// SettingFiles: each declared default, then each given value).
func (p *plainReader) rulesDocs() []map[string]any {
	if !p.rulesRead {
		p.rulesRead = true
		if p.vc.plan != nil {
			for _, f := range compile.SettingFiles(p.vc.setup, p.vc.plan) {
				if _, err := assets.LoadOverlay(f); err != nil {
					continue
				}
				if doc, err := p.s.marketDoc(f); err == nil && doc != nil {
					p.rules = append(p.rules, doc)
				}
			}
		}
	}
	return p.rules
}

// row is a row of a place beside the frame's own (valuationPlaces), or a
// plain row (member the legal entity of a group drawn per entity, "" for
// none): its value its place's Read, a plain row's words the saved
// value's.
func (p *plainReader) row(h valuationHome, member string) valuationRow {
	vc := p.vc
	r := valuationRow{Input: homeID(h), Label: h.Label, Small: h.Small, Unit: h.Unit, Kind: h.Kind, Per: h.Per, PerClose: h.PerClose, Blank: h.Blank, Options: h.Options,
		ReadOnly: h.ReadOnly, Joined: h.Joined, Action: h.Action, Note: h.Note, ShowWhen: h.ShowWhen, Needs: h.Needs, TableShape: h.Table, Column: h.Column, Notes: h.Notes,
		BlankValue: h.BlankValue, Plain: h.Plain, Member: member, Parts: h.Parts}
	if strings.Contains(r.Small, "%s") {
		r.Small = fmt.Sprintf(r.Small, vc.date)
	}
	place, placed := valuationPlaceOf(h)
	if !h.Plain && !placed {
		return r // a line of text: its Note
	}
	var raw any
	switch {
	case placed && place.Read != nil:
		raw = place.Read(p, h, member)
	case h.In == vinSetting:
		raw, _ = settingValue(vc, h)
	}
	// (UP2d) A two-way choice the file holds as a yes or no is the page's
	// option by its value ("true", "false"), as it is saved.
	if b, ok := raw.(bool); ok && h.Kind == vkChoice {
		raw = fmt.Sprint(b)
	}
	if h.In != vinSetting {
		r.Value = plainShownValue(raw)
	}
	if h.Plain {
		r.Words = plainWords(h, raw)
	}
	if placed && place.Row != nil {
		place.Row(p, h, member, raw, &r)
	}
	return r
}

// perEntityRows are a section's groups drawn per legal entity: for each
// entity the valuation covers, each such group (headed "<entity> ·
// <group>") with its rows, that entity's.
func (s *Server) perEntityRows(vc *valuationCtx, homes []valuationHome, section string, p *plainReader) []placedRow {
	members, _ := s.valuationEntities(vc)
	var out []placedRow
	for _, m := range members {
		if !m.Covered {
			continue
		}
		for _, h := range homes {
			if h.GroupPer == "" || h.Section != section {
				continue
			}
			placed := h
			placed.Group = m.Label + " · " + h.Group
			out = append(out, placedRow{placed, p.row(h, m.Name)})
		}
	}
	return out
}

// lookupEntries is the value at a dotted path, a path through a list
// giving each item's value at the rest of the path, as an entry under the
// item's name (its "name", else its "group"): [{name, value}].
func lookupEntries(doc map[string]any, path string) any {
	var cur any = doc
	parts := strings.Split(path, ".")
	for i, k := range parts {
		switch x := cur.(type) {
		case map[string]any:
			cur = x[k]
		case []any:
			rest := strings.Join(parts[i:], ".")
			var out []plainEntry
			for _, item := range x {
				m, _ := item.(map[string]any)
				name := fmt.Sprint(firstOf(m, "name", "group"))
				out = append(out, plainEntry{name, lookupEntries(m, rest)})
			}
			return out
		default:
			return nil
		}
	}
	return cur
}

// plainEntry is a list item's value under its name.
type plainEntry struct {
	Name  string
	Value any
}

func firstOf(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return ""
}

func asList(v any) []any {
	list, _ := v.([]any)
	return list
}

// plainShownValue is a saved value as the page's conditions read it (a choice
// another row's show_when names): a plain value as it is, nil for a list.
func plainShownValue(v any) any {
	switch v.(type) {
	case []plainEntry, []any, map[string]any:
		return nil
	}
	return v
}

// plainWords are a plain row's saved value in words: a choice by its
// label, a table or file by its name, a line's cells, a list's items; a
// blank its blank's meaning.
func plainWords(h valuationHome, v any) string {
	if h.Fixed != "" {
		return h.Fixed
	}
	if b, ok := v.(bool); ok && h.Kind == vkItemSwitch {
		return map[bool]string{true: "On", false: "Off"}[b]
	}
	words := plainValueWords(h, v)
	if words == "" {
		return h.Blank
	}
	return words
}

// plainValueWords are a value in words, "" for blank.
func plainValueWords(h valuationHome, v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		x = strings.TrimSpace(x)
		if x == "" {
			return ""
		}
		if strings.HasPrefix(x, "#") {
			return x
		}
		for _, o := range h.Options {
			if o.Value == x {
				return o.Label
			}
		}
		if ext := strings.ToLower(filepath.Ext(x)); ext == ".csv" || ext == ".yaml" || ext == ".yml" || strings.ContainsAny(x, `/\`) {
			// A file the user does not see (D14): by its name.
			base := filepath.Base(x)
			if h.Kind == vkTable {
				return "#" + strings.TrimSuffix(base, filepath.Ext(base))
			}
			if h.Kind == vkScenarioFile {
				return base
			}
			return strings.TrimSuffix(base, filepath.Ext(base))
		}
		return x
	case bool:
		for _, o := range h.Options {
			if o.Value == fmt.Sprint(x) {
				return o.Label
			}
		}
		return map[bool]string{true: "Yes", false: "No"}[x]
	case map[string]any:
		// A line's cells in their order, or a scenario set by its file.
		if len(h.Parts) > 0 {
			var cells []string
			given := false
			for _, part := range h.Parts {
				w := plainValueWords(valuationHome{}, x[part.Value])
				given = given || w != ""
				if w == "" {
					w = "blank"
				}
				cells = append(cells, part.Label+" "+w)
			}
			if !given {
				return ""
			}
			return strings.Join(cells, " · ")
		}
		if f := fileIn(x); f != "" {
			return filepath.Base(f)
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			if w := plainValueWords(valuationHome{}, x[k]); w != "" {
				parts = append(parts, k+" "+w)
			}
		}
		return strings.Join(parts, ", ")
	case []any:
		var parts []string
		for _, item := range x {
			if w := plainValueWords(valuationHome{}, item); w != "" {
				parts = append(parts, w)
			}
		}
		return strings.Join(parts, ", ")
	case []plainEntry:
		var parts []string
		for _, e := range x {
			if w := plainValueWords(valuationHome{}, e.Value); w != "" {
				parts = append(parts, e.Name+": "+w)
			}
		}
		return strings.Join(parts, "; ")
	}
	return fmt.Sprint(v)
}

// fileIn is the first file an entry names (a scenario set's goes: {file:}),
// "" for none.
func fileIn(m map[string]any) string {
	if f, ok := m["file"].(string); ok && f != "" {
		return f
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if sub, ok := m[k].(map[string]any); ok {
			if f := fileIn(sub); f != "" {
				return f
			}
		}
	}
	return ""
}

// putPath sets a dotted path's value in a nested request map (a key under
// the valuation file's own block, written as its top-level keys are).
func putPath(req map[string]any, path string, v any) {
	parts := strings.Split(path, ".")
	cur := req
	for _, k := range parts[:len(parts)-1] {
		next, ok := cur[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[k] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = v
}
