package gui

// The server's guard against one table written over a whole setting
// (ACT-427), whatever the page offered: a setting that is a block of parts
// or a list of items (NoTablePage) never takes {from_table: file} as its
// value, and no table file is made for one, or for a key no document has.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// wholeTableWords is the refusal, by the setting's name.
func wholeTableWords(name string) error {
	return fmt.Errorf("%s is made up of several settings, so one table cannot take its place. Nothing was saved. Choose the table on the setting inside it", name)
}

// tableKeyRefusal refuses a table written for key: a new file for a whole
// block or for an item or a rule of one (an existing one is a part's, edited
// from the Tables page), and any for a key no document has. nil when it may be
// written. A block inside a block (account_value.crediting.renewal) is not
// known here: no page leads to one, and a save that gives it one table is said
// not to load (TestNestedBlockOnOneTableIsSaid).
func tableKeyRefusal(key string, exists bool) error {
	within := func(f string) bool {
		return key == f || strings.HasPrefix(key, f+".") || strings.HasPrefix(key, f+"[")
	}
	if strings.HasPrefix(key, "treaty.") {
		return nil
	}
	for _, f := range assumptionFields {
		if trailingIndex.ReplaceAllString(key, "") == f.Key && f.NoTablePage && !exists {
			return wholeTableWords(f.Name)
		}
		if within(f.Key) {
			return nil
		}
	}
	for _, d := range documentSchemas {
		if slices.ContainsFunc(d.Fields, func(f assumptionField) bool { return within(f.Key) }) {
			return nil
		}
	}
	if slices.ContainsFunc(valuationHomes, func(h valuationHome) bool { return h.Key != "" && within(h.Key) }) {
		return nil
	}
	return errors.New("this page is for a setting the program does not have. Nothing was saved. Open the product again")
}

// wholeTableRefusal refuses a liability save that gives a block, or a list's
// item, one table as its value. One the file already holds is not the
// save's: the page can still be saved, and the setting put right.
func (s *Server) wholeTableRefusal(req docReq) error {
	if req.Kind != docLiability {
		return nil
	}
	var held map[string]any
	for _, f := range assumptionFields {
		v, given := req.Values[f.Key]
		if !given || !f.NoTablePage || f.Kind == kindVRate || !wholeTable(v) {
			continue
		}
		if held == nil {
			held = map[string]any{}
			if before, existed, err := readDoc(s.files(), req.Path); err == nil && existed {
				_ = yamlx.Unmarshal(before, &held)
			}
		}
		var x any = held
		for _, k := range strings.Split(f.Key, ".") {
			m, _ := x.(map[string]any)
			x = m[k]
		}
		if !wholeTable(x) {
			return wholeTableWords(f.Name)
		}
	}
	return nil
}

// wholeTable reports whether a block's or a list's value is a table: the
// mapping {from_table: file}, alone, as an item, or as a rule's (raw, value).
func wholeTable(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		if t, ok := x["from_table"]; ok && t != nil {
			return true
		}
		return wholeTable(x["raw"]) || isRuleValue(x) && wholeTable(x["value"])
	case []any:
		return slices.ContainsFunc(x, wholeTable)
	}
	return false
}

// isRuleValue reports whether m is a rule as the page sends one.
func isRuleValue(m map[string]any) bool { _, ok := m["when"]; return ok }
