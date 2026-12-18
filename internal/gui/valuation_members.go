package gui

// A table of a valuation's members with a column for each of several
// inputs (kind vkMemberTable), and a member's own value as a row of a
// group drawn per legal entity (kind vkMemberField): two kinds any basis
// could use, drawn by web/pages/valuation_members.js.
//
// A member table is a group's rows of that kind, each a column (or, with
// Parts, a column for each part of one value: a share or an amount), one
// table at the first of them: a line per member of the rows' Per (a
// product of the valuation's legal entities, grouped by its block; a
// legal entity; a block), each cell the standard cell of the column's Cell
// kind (a tick, a dropdown, a number), its blank drawn as the kit draws an
// inherited value: the value it runs as, muted. A cell may be quiet (read
// only) unless another column's value for the member is one of some values
// (CellWhen), or read only in the server's words (a member's Fixed). Its
// place is its input's: a key under the valuation file's own block with
// "*" for the member's name (block:ifrs17.lines.*.in_scope), or a setting
// per member, a product's own value over its legal entity's ({default,
// entities, lines}). A member's value equal to what its blank runs as is
// saved as no key: a product's own value only where it differs.
//
// A row's own facts beyond the frame's (a product type's choice, a cell
// read only, the line beneath) are its place's: memberTablePlace(more),
// one line in valuationPlaces by the row's input.

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The two kinds.
const (
	vkMemberTable = "member_table"
	vkMemberField = "member_field"
)

// memberAny is the "*" a key under the valuation file's own block holds in
// the member's name's place.
const memberAny = "*"

// The members' headings in a member table, by Per.
var memberHeads = map[string]string{"line": "Product", "entity": "Legal entity", "block": "Block"}

// The words a member table's cells and refusals say.
const (
	textRangeBoth = "%s for %s: %s must be from %s to %s"
	textRangeMin  = "%s for %s: %s must be %s or more"
	textRangeMax  = "%s for %s: %s must be %s or less"
)

// cellHome is h as its value is read and checked: a column's or member
// field's Cell kind in place of its own.
func cellHome(h valuationHome) valuationHome {
	if h.Cell != "" {
		h.Kind = h.Cell
	}
	return h
}

// memberGroupKey is the key of a per-member setting's map holding its
// members' own values: blocks, entities, lines.
func memberGroupKey(per string) string {
	switch per {
	case "entity":
		return "entities"
	case "line":
		return "lines"
	}
	return "blocks"
}

// valuationMemberList are the members of a per-member row: per line the
// products of the valuation's legal entities (no new-sales product) in the
// model's order, each by its name, a product switched out of scope among
// them; per entity or block the valuation's own.
func (s *Server) valuationMemberList(vc *valuationCtx, per string) []valuationMember {
	var out []valuationMember
	switch per {
	case "entity":
		for _, n := range vc.members.Entities {
			m := valuationMember{Name: n, Label: n}
			if st := vc.set.Structure; st != nil {
				for _, e := range st.Entities {
					if e.Name == n && e.Label != "" {
						m.Label = e.Label
					}
				}
			}
			out = append(out, m)
		}
		return out
	case "block":
		for _, n := range vc.members.Blocks {
			out = append(out, valuationMember{Name: n, Label: n})
		}
		return out
	}
	st := vc.set.Structure
	for _, l := range vc.set.Lines {
		if l.NewSalesOf != "" {
			continue
		}
		if st != nil && vc.membersKnown {
			if b := st.BlockOf(l.Name); b == nil || !slices.Contains(vc.lineEntities, b.Entity) {
				continue
			}
		}
		out = append(out, valuationMember{Name: l.Name, Label: l.Name})
	}
	return out
}

// lineEntity is the legal entity of a product ("" for none).
func lineEntity(vc *valuationCtx, line string) string {
	if st := vc.set.Structure; st != nil {
		if b := st.BlockOf(line); b != nil {
			return b.Entity
		}
	}
	return ""
}

// memberKey is h's key under the valuation file's own block for member.
func memberKey(h valuationHome, member string) string {
	return strings.Replace(h.Key, memberAny, member, 1)
}

// isShareOrAmount: a setting's value is one share or amount for every
// member, not a member map (a map holding none of default, blocks,
// entities, lines).
func isPlainMap(m map[string]any) bool {
	for _, k := range []string{"default", "blocks", "entities", "lines"} {
		if _, ok := m[k]; ok {
			return false
		}
	}
	return len(m) > 0
}

// memberRunsAs is what a member's blank runs as for a setting per member:
// per line its legal entity's value (its own, else the setting's default),
// per entity or block the setting's default; else the basis's declared
// default (nil for none).
func memberRunsAs(vc *valuationCtx, h valuationHome, raw any, member string) any {
	def, _ := memberValues(raw, h.Per)
	if h.Per == "line" {
		if m, ok := raw.(map[string]any); ok && !isPlainMap(m) {
			if byEntity, ok := m["entities"].(map[string]any); ok {
				if v, ok := byEntity[lineEntity(vc, member)]; ok && v != nil {
					def = v
				}
			}
		}
	}
	if def == nil {
		def = settingDefault(vc.plan, h.Key)
	}
	return def
}

// cellBlank is what a blank cell says: the value it runs as, in words,
// else the row's blank up to its first colon.
func cellBlank(h valuationHome, runsAs any) string {
	if runsAs != nil {
		if m, ok := runsAs.(map[string]any); ok && len(h.Parts) > 0 {
			for _, part := range h.Parts {
				if x, ok := m[part.Value]; ok {
					return part.Label + " " + fmt.Sprint(x)
				}
			}
		}
		if f, ok := runsAs.(float64); ok {
			return strconv.FormatFloat(f, 'g', -1, 64)
		}
		return valuationValueWords(cellHome(h), runsAs)
	}
	short, _, _ := strings.Cut(h.Blank, ": ")
	return short
}

// memberTablePlace is the place of a member table's column (or of a member
// field: one member's value), its row given more by more (nil for none):
// the members and their own values, what each blank runs as and says.
func memberTablePlace(more func(p *plainReader, h valuationHome, r *valuationRow)) valuationPlace {
	var place valuationPlace
	place = valuationPlace{
		Read: func(p *plainReader, h valuationHome, member string) any {
			if h.In == vinSetting {
				raw, _ := settingValue(p.vc, h)
				return raw
			}
			return nil
		},
		Row: func(p *plainReader, h valuationHome, member string, raw any, r *valuationRow) {
			r.Cell, r.CellWhen, r.Parts, r.Value = h.Cell, h.CellWhen, h.Parts, nil
			if member != "" {
				// A member field: the one member's own value.
				m := p.memberOf(h, raw, valuationMember{Name: member, Label: member})
				r.Value, r.Blank = m.Value, m.Blank
			} else {
				r.MemberHead = memberHeads[h.Per]
				for _, m := range p.s.valuationMemberList(p.vc, h.Per) {
					r.Members = append(r.Members, p.memberOf(h, raw, m))
				}
			}
			if more != nil {
				more(p, h, r)
			}
		},
		// Saved against the members as the page draws them: what each
		// blank runs as, a cell read only.
		SaveMembers: func(sv *valuationSaving, h valuationHome, in string, byMember map[string]any) error {
			p := sv.s.plainReader(sv.vc)
			var r valuationRow
			place.Row(p, h, "", place.Read(p, h, ""), &r)
			drawn := map[string]valuationMember{}
			for _, m := range r.Members {
				drawn[m.Name] = m
			}
			return saveMemberCells(sv, h, in, byMember, drawn)
		},
	}
	return place
}

// memberOf is m with its own value of h and what its blank runs as and
// says.
func (p *plainReader) memberOf(h valuationHome, raw any, m valuationMember) valuationMember {
	if h.In == vinSetting {
		_, own := memberValues(raw, h.Per)
		m.Value = own[m.Name]
		m.Default = memberRunsAs(p.vc, h, raw, m.Name)
	} else {
		m.Value = lookupPath(p.fileDoc(), memberKey(h, m.Name))
		if b, ok := m.Value.(bool); ok && h.Cell == vkChoice {
			m.Value = strconv.FormatBool(b)
		}
		m.Default = h.BlankValue
	}
	m.Blank = cellBlank(h, m.Default)
	return m
}

// saveMemberCells writes a member table column's (or member field's)
// value for each member sent: each read as its Cell kind (a share or an
// amount by its parts), a member not of the row refused; a value outside
// the basis's declared range refused for that member alone; a value equal
// to what the member's blank runs as (drawn: the members as the row draws
// them) given as no key; a cell read only refused.
func saveMemberCells(sv *valuationSaving, h valuationHome, in string, byMember map[string]any, drawn map[string]valuationMember) error {
	vc := sv.vc
	known := map[string]bool{}
	for _, m := range sv.s.valuationMemberList(vc, h.Per) {
		known[m.Name] = true
	}
	ch := cellHome(h)
	var raw any
	if h.In == vinSetting {
		raw, _ = settingValue(vc, h)
	}
	next := map[string]any{}
	for _, m := range slices.Sorted(maps.Keys(byMember)) {
		if !known[m] {
			sv.Refuse(in, fmt.Sprintf(textOutside, h.Label, m, "a member of the valuation"), false)
			continue
		}
		if drawn[m].Fixed != "" {
			sv.Refuse(in, fmt.Sprintf(textNotEntered, h.Label+" for "+drawn[m].Label), false)
			continue
		}
		v, err := valuationValue(ch, byMember[m])
		if err != nil {
			sv.Refuse(in, uiMessage(err).Text, false)
			continue
		}
		if s, ok := v.(string); ok && h.Cell == vkChoice && len(h.Options) > 0 && !slices.ContainsFunc(h.Options, func(o choiceItem) bool { return o.Value == s }) {
			sv.Refuse(in, fmt.Sprintf(textNotRate, h.Label, s), false)
			continue
		}
		if why := memberRangeProblem(vc.plan, h, m, v); why != "" {
			sv.Refuse(in, why, false)
			continue
		}
		var runsAs any = h.BlankValue
		if d, ok := drawn[m]; ok && d.Default != nil {
			runsAs = d.Default
		} else if h.In == vinSetting {
			runsAs = memberRunsAs(vc, h, raw, m)
		}
		if v != nil && runsAs != nil && sameCell(v, runsAs) {
			v = nil
		}
		next[m] = v
	}
	if len(next) == 0 {
		return nil
	}
	if h.In == vinSetting {
		sv.settingMembers(ch, in, next)
		return nil
	}
	for m, v := range next {
		putPath(sv.file, memberKey(h, m), v)
	}
	return nil
}

// sameCell: a value sent and what a blank runs as are the same (a tick
// and a yes or no alike, a number by its value).
func sameCell(a, b any) bool {
	if x, ok := a.(bool); ok {
		return fmt.Sprint(x) == fmt.Sprint(b)
	}
	return sameMemberValue(a, b)
}

// memberRangeProblem is why a member's number is outside the range the
// basis declares for the setting ("" when it is inside, or none is
// declared).
func memberRangeProblem(p *plan.Plan, h valuationHome, member string, v any) string {
	f, ok := v.(float64)
	if !ok || p == nil || h.In != vinSetting {
		return ""
	}
	var lo, hi *float64
	for _, d := range p.Settings {
		if d.Name == h.Key {
			lo, hi = d.Min, d.Max
		}
	}
	num := func(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }
	switch {
	case lo != nil && hi != nil && (f < *lo || f > *hi):
		return fmt.Sprintf(textRangeBoth, h.Label, member, num(f), num(*lo), num(*hi))
	case lo != nil && hi == nil && f < *lo:
		return fmt.Sprintf(textRangeMin, h.Label, member, num(f), num(*lo))
	case hi != nil && lo == nil && f > *hi:
		return fmt.Sprintf(textRangeMax, h.Label, member, num(f), num(*hi))
	}
	return ""
}

// memberFilePlace is a file a setting per legal entity names for each
// entity (kind vkFile in a group drawn per entity): the entity's own file,
// read and said as a file row says it, saved relative to the valuation's
// file (a file that cannot be found or read refused alone, as a file).
var memberFilePlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, member string) any {
		raw, _ := settingValue(p.vc, h)
		_, own := memberValues(raw, h.Per)
		v, _ := own[member].(string)
		return v
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		file, _ := raw.(string)
		if file != "" {
			file = yamlx.Resolve(filepath.Dir(p.vc.setup.File), file)
		}
		p.s.fileRow(p.vc, h, file, r)
	},
	SaveMembers: func(sv *valuationSaving, h valuationHome, in string, byMember map[string]any) error {
		dir := filepath.Dir(sv.vc.setup.File)
		next := map[string]any{}
		for m, v := range byMember {
			path, _ := v.(string)
			if strings.TrimSpace(path) == "" {
				next[m] = nil
				continue
			}
			path = yamlx.Resolve(dir, path)
			if why := sv.s.fileSaveProblem(sv.vc, h, path); why != "" {
				sv.Refuse(in, why, true)
				continue
			}
			next[m] = relTo(dir, path)
		}
		if len(next) > 0 {
			sv.settingMembers(h, in, next)
		}
		return nil
	},
}

// valuationSectionNotes are a section's quiet line, by "<basis>/<section>"
// ("" for none): a line of the page's one note while the section is
// shown. One line each.
var valuationSectionNotes = map[string]func(s *Server, vc *valuationCtx) string{
	"ifrs17/" + vsecRisk:      ifrs17RiskNote,      // IP2d: valuation_ifrs17_inputs.go
	"ifrs17/" + vsecScenarios: ifrs17ScenariosNote, // IP2d
}
