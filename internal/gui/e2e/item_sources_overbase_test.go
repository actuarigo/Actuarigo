//go:build e2e

package e2e

// A sensitivity over a base whose field is itself varied (kickback 1 of
// the item-source fix): for each field of a named item on a sensitivity's
// page, the base's field is given as rules by sex, a table or an in-force
// column, and the sensitivity then sets the field as a user does: rules by
// sex with a row left on Base and a row typed as the base's, rules by band,
// a table, a column. Each save must reopen as chosen, never write the
// base, and the sensitivity's file must give each policy what the page
// showed: its rules resolved policy by policy (sex, band) to the values
// typed, the base's for a row on Base, the table or column chosen
// (resolved from the sensitivity's own folder).

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
)

// overBaseForms are the base's forms of the field: rules by sex, a table,
// a column.
var overBaseForms = []string{"rules", "table", "column"}

// overBaseCases are the sensitivity's cases over each base: rules by sex
// with a row on Base (and the rest typed as the base's), rules by band, a
// table, a column.
var overBaseCases = []string{"rules3 on base", "rules5", "table", "column"}

// setYAML sets the value at a dotted path (name[i] an item of a list) in a
// YAML document decoded with ordered maps, making the maps on the way;
// false when a part on the way is not a map or a list.
func setYAML(doc any, path string, v any) (any, bool) {
	parts := strings.Split(path, ".")
	var set func(cur any, i int) (any, bool)
	set = func(cur any, i int) (any, bool) {
		m := pathPart.FindStringSubmatch(parts[i])
		ms, ok := cur.(yaml.MapSlice)
		if cur == nil {
			ms, ok = yaml.MapSlice{}, true
		}
		if !ok {
			return nil, false
		}
		at := -1
		for j := range ms {
			if fmt.Sprint(ms[j].Key) == m[1] {
				at = j
			}
		}
		var child any
		if at >= 0 {
			child = ms[at].Value
		}
		var next any
		switch {
		case m[2] != "":
			l, ok := child.([]any)
			n, _ := strconv.Atoi(m[2])
			if !ok || n >= len(l) {
				return nil, false
			}
			if i == len(parts)-1 {
				l[n] = v
			} else if x, ok := set(l[n], i+1); ok {
				l[n] = x
			} else {
				return nil, false
			}
			next = l
		case i == len(parts)-1:
			next = v
		default:
			x, ok := set(child, i+1)
			if !ok {
				return nil, false
			}
			next = x
		}
		if at >= 0 {
			ms[at].Value = next
		} else {
			ms = append(ms, yaml.MapItem{Key: m[1], Value: next})
		}
		return ms, true
	}
	return set(doc, 0)
}

// writeBaseField writes the base file with the page's field set to v;
// false when the field's place cannot hold it (a parent given as text).
func (e *env) writeBaseField(p isPage, key string, v any) bool {
	e.t.Helper()
	path := filepath.Join(e.td, p.file)
	raw, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	var doc any
	if err := yaml.UnmarshalWithOptions(raw, &doc, yaml.UseOrderedMap()); err != nil {
		e.t.Fatal(err)
	}
	doc, ok := setYAML(doc, e.fieldPathOf(p, key), v)
	if !ok {
		return false
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		e.t.Fatal(err)
	}
	return true
}

// numOf is a typed number as YAML holds it.
func numOf(s string) any {
	x, _ := strconv.ParseFloat(s, 64)
	if x == math.Trunc(x) {
		return uint64(x)
	}
	return x
}

// baseFormOf is the base's field in form (rules by sex: v's first three
// values; a table; a column), a list by year's values one-year lists.
func baseFormOf(form string, v itemSrcValues, vector bool) any {
	val := func(s string) any {
		if vector {
			return []any{numOf(s)}
		}
		return numOf(s)
	}
	switch form {
	case "rules":
		return []any{yaml.MapSlice{{Key: "sex", Value: "female"}, {Key: "value", Value: val(v.vals[0])}},
			yaml.MapSlice{{Key: "sex", Value: "male"}, {Key: "value", Value: val(v.vals[1])}},
			yaml.MapSlice{{Key: "value", Value: val(v.vals[2])}}}
	case "table":
		return yaml.MapSlice{{Key: "from_table", Value: v.table}}
	}
	return yaml.MapSlice{{Key: "from_inforce", Value: v.column}}
}

// srcOf is what a field (decoded YAML; a rule list, a read or a value)
// gives a policy of sex and band: "v:<number>", "t:<table, absolute>",
// "c:<column>", "blank" (a rule with no value), "none" (no rule matches),
// "?" (a form not read here). dir is the folder its tables are read from.
func srcOf(field any, dir, sex, band string) string {
	return srcOfPolicy(field, dir, map[string]string{"sex": sex, srcBand: band})
}

// srcOfPolicy is srcOf for a policy's sex, band and plan (pol's sex,
// band, plan).
func srcOfPolicy(field any, dir string, pol map[string]string) string {
	sex, band := pol["sex"], pol[srcBand]
	read := func(m map[string]any) (string, bool) {
		// (A key written ~ removes the base's of a map merged key by key.)
		if t, ok := m["from_table"]; ok && t != nil {
			return "t:" + filepath.Clean(filepath.Join(dir, fmt.Sprint(t))), true
		}
		if c, ok := m["from_inforce"]; ok && c != nil {
			return "c:" + fmt.Sprint(c), true
		}
		if v, ok := m["value"]; ok {
			if v == nil {
				return "blank", true
			}
			return "v:" + numText(v), true
		}
		return "blank", true
	}
	switch f := field.(type) {
	case map[string]any:
		s, _ := read(f)
		return s
	case []any:
		if len(f) > 0 {
			if _, rules := f[0].(map[string]any); !rules {
				return "v:" + numText(f)
			}
		}
		for _, r := range f {
			m, _ := r.(map[string]any)
			match := true
			for k, want := range m {
				switch k {
				case "value", "from_table", "from_inforce", "default", "between":
				case "sex":
					w := strings.ToLower(fmt.Sprint(want))
					match = match && (w == sex || w == sex[:1])
				case srcBand:
					match = match && fmt.Sprint(want) == band
				case "plan":
					w := fmt.Sprint(want)
					if l, ok := want.([]any); ok && len(l) == 1 {
						w = fmt.Sprint(l[0])
					}
					match = match && w == pol["plan"]
				default:
					return "?"
				}
			}
			if match {
				s, _ := read(m)
				return s
			}
		}
		return "none"
	case nil:
		return "none"
	}
	return "v:" + numText(field)
}

var overBasePolicies = [][2]string{{"female", "A"}, {"male", "B"}, {"female", "C"}, {"male", "D"}}

// sameSrc compares two srcOf answers, numbers as numbers.
func sameSrc(a, b string) bool {
	if a == b {
		return true
	}
	if strings.HasPrefix(a, "v:") && strings.HasPrefix(b, "v:") {
		x, e1 := strconv.ParseFloat(a[2:], 64)
		y, e2 := strconv.ParseFloat(b[2:], 64)
		return e1 == nil && e2 == nil && x == y
	}
	return false
}

// overBaseReopened reports whether the field reopened as rules by sex
// (three rules, or more: the base's after the rows typed).
func (e *env) overBaseReopened(sel string) bool {
	src, text := e.srcShown(sel)
	return src == "Varies by" && strings.Contains(text, "Sex") || src == "Table" && strings.Contains(text, "varies by sex") ||
		src == "Varies by" && regexp.MustCompile(`\d+ rules`).MatchString(text)
}

// overBaseRows is the kickback's steps on the sensitivity's field: Value
// (over rules by sex: the rows, each on Base; else Varies by › Sex, each
// on Base), Female typed a new value, Male left on Base, Any other typed as
// the base's own (over rules) or left on Base.
func (e *env) overBaseRows(sel, form string, v itemSrcValues) {
	e.t.Helper()
	if form == "rules" {
		e.srcPick(sel, "value")
		e.keepFirstBranch()
	} else {
		e.srcPick(sel, "more:Varies by…")
		e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
		e.clickSel(`.kmenu button[data-value="dim:sex"]`)
	}
	e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied-toggle], "+sel+` [data-branch="female"]`) + `)`)
	if !e.has(sel + ` [data-branch="female"]`) {
		e.clickSel(sel + " [data-varied-toggle]")
	}
	e.wait(`!!document.querySelector(` + jsString(sel+` [data-branch="female"]`) + `)`)
	rows := []struct{ row, val string }{{`[data-branch="female"]`, v.vals[3]}}
	if form == "rules" {
		rows = append(rows, struct{ row, val string }{`[data-branch-rest]`, v.vals[2]})
	}
	for _, r := range rows {
		rs := sel + " " + r.row
		for j := 0; j < 2 && !e.has(rs+" input:not([readonly])"); j++ {
			e.sensPick(rs, "value")
		}
		e.wait(`!!document.querySelector(` + jsString(rs+" input:not([readonly])") + `)`)
		e.typeIn(rs+" input", r.val)
	}
}

// onBaseShowing reports whether the field in row sel is on Base showing
// the source c (table, column) of v.
func (e *env) onBaseShowing(sel string, v itemSrcValues, c string) bool {
	src, text := e.srcShown(sel)
	want := v.table
	if c == "column" {
		want = v.column
	}
	return src == "Base" && strings.Contains(text, want)
}
