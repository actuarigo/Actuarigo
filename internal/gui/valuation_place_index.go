package gui

// Index scenarios (owner, 2026-12-13): the index scenario set a valuation's
// indexed products credit from, a row on every basis's Scenarios and rates
// page. Its choices are the index scenario sets under Economics, each said
// by its name, its paths and its indices; blank is a flat index, 0%
// returns, never the model's own set (a valuation never reads it). Saved
// in the close's at_close entry beside its curves file
// (reporting.IndexScenariosKey, a path relative to the valuation's file),
// carried to a later close as the curves are; cleared where an earlier
// close's entry names one, the entry says blank ("").

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// vkChoiceMenu is a choice of one item from a list drawn with the app's
// dropdown, the kit's menuField (web/pages/valuation_choicemenu.js): the
// closed field reads the choice's name, a blank in its blank's muted
// words; a choice is purple; the menu lists each choice in full.
const vkChoiceMenu = "choice_menu"

// The row's words.
const (
	textIndexHelp  = "The index paths this valuation's indexed products credit from. Blank: a flat index, 0% returns."
	textIndexBlank = "Flat index, 0% returns"
	textIndexVM20  = "VM-20's prescribed scenario sets credit from their own index paths."
)

// indexHome is the row on basis's page: in its Scenarios group (group),
// after the rows already there (order), headed with the close's date as
// the group's other rows are (atDate).
func indexHome(basis, group string, order int, atDate bool, note string) valuationHome {
	return valuationHome{Basis: basis, In: vinClose, Key: reporting.IndexScenariosKey, Section: vsecScenarios, Group: group, Order: order, AtDate: atDate,
		Label: "Index scenarios", Small: textIndexHelp, Kind: vkChoiceMenu, Blank: textIndexBlank, CloseCarry: "index scenarios", Note: note}
}

// indexSetWords are an index scenario set as the row says it: its name,
// its paths and its indices ("index_up · 1 path · SP500, NDX").
func indexSetWords(set scenarioSet) string {
	return strings.Join([]string{set.Name, compile.PathsWords(set.Count), strings.Join(set.Labels, ", ")}, " · ")
}

// indexChoices are the row's choices: the index scenario sets under
// Economics, each by its path relative to the valuation's file, and the
// one the valuation names where it is none of them; and whether the set
// named reads (false for one that does not; true for none named). It is
// the one function a valuation's page reads an index scenario file in
// (TestRoutesReachNoModelIndexReader): the sets it may choose, the
// model's own among them, and the one it chose.
func (s *Server) indexChoices(vc *valuationCtx, named string) ([]choiceItem, bool) {
	dir := filepath.Dir(vc.setup.File)
	var out []choiceItem
	found, reads := false, true
	for _, set := range s.scenarioSets().Sets {
		if set.Kind != "index" || set.Error != "" {
			continue
		}
		w := indexSetWords(set)
		out = append(out, choiceItem{Value: relTo(dir, set.Path), Label: w, Description: w, Name: set.Name})
		found = found || filepath.Clean(set.Path) == filepath.Clean(named)
	}
	if named != "" && !found {
		w := describeSet(s.files(), named, "index")
		label := w.Name
		if w.Error == "" {
			label = indexSetWords(w)
		}
		reads = w.Error == ""
		out = append(out, choiceItem{Value: relTo(dir, named), Label: label, Description: label, Name: w.Name})
	}
	return out, reads
}

// indexPlace reads the set the current close names (its own entry's, else
// an earlier close's) and saves the page's choice into the close's entry.
var indexPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		path, _ := p.vc.setup.IndexScenarios(p.vc.date)
		return path
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		path, _ := raw.(string)
		r.Options, _ = p.s.indexChoices(p.vc, path)
		r.Value = nil
		if path != "" {
			r.Value = relTo(filepath.Dir(p.vc.setup.File), path) // its line the choice's own words (valuation_choicemenu.js)
		}
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		key := "at_close." + sv.vc.date + "." + h.Key
		rel, _ := v.(string)
		if strings.TrimSpace(rel) == "" {
			// Blank from this close on: an earlier close's set is not
			// carried to it.
			if earlier, from := sv.vc.setup.IndexScenarios(sv.vc.date); earlier != "" && from != sv.vc.date {
				putPath(sv.file, key, "")
			} else {
				putPath(sv.file, key, nil)
			}
			return nil
		}
		path := resolve(filepath.Dir(sv.vc.setup.File), rel)
		if _, reads := sv.s.indexChoices(sv.vc, path); !reads {
			sv.Refuse(in, fmt.Sprintf(textFileBad, filepath.Base(path)), true)
			return nil
		}
		putPath(sv.file, key, relTo(filepath.Dir(sv.vc.setup.File), path))
		return nil
	},
}
