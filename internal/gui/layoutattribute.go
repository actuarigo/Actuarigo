package gui

// POST /api/layouts/attribute {layout, column, name, line, kind, copy}:
// declares a column of an in-force file as an attribute in its layout
// without the wizard (UI01_6c: an In-force pick of a column nothing reads
// yet, or, with alongside, one a field reads; with no name, the name is
// the header's, attrNameFor) (ui.js's declareAttribute, and the Varies by list's
// other columns, widgets.js's declareColumn): `name: {column: <column>}`
// (with kind: number for a column of numbers) added to the layout's
// attributes through the wizard's own save path (layoutBytes: patchLayout,
// then the "not used" comment), so the file changes by that entry only. A
// file without a header row reads it by position. With copy (and a line),
// the layout is first copied for the line alone (inforce/<line>_format.yaml
// next to the model, the product page's "Copy it for this product only")
// and the line made to read its copy; nothing is copied when the
// attribute would be refused. It answers the attribute's name, the layout
// written and, for a line, the line's summary as it now is.

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// declareAttrReq is POST /api/layouts/attribute's body.
type declareAttrReq struct {
	Layout string `json:"layout" path:"file"` // the layout file, absolute
	Column string `json:"column"`             // a header name, or Column n without a header row (summary Unused)
	Name   string `json:"name"`               // the attribute's name
	Line   string `json:"line"`               // optional: the line whose summary to answer, and whose in-force file names the columns
	Kind   string `json:"kind"`               // "" or text, or number: the cells are numbers (rules may give ranges)
	Copy   bool   `json:"copy"`               // copy the layout for Line alone first
	// Alongside allows a column a catalog field already reads (the
	// account value, the issue age ...): the attribute reads the same
	// cell, as the file writes it. A column an attribute reads is still
	// refused.
	Alongside bool `json:"alongside"`
}

func (s *Server) declareAttribute(r *http.Request) (any, error) {
	req, err := decode[declareAttrReq](r)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(req.Layout) || filepath.Ext(req.Layout) != ".yaml" {
		return nil, errors.New("the layout's file must be an absolute path ending .yaml")
	}
	inforce, err := s.layoutInforce(req.Layout, req.Line)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Name) == "" {
		if req.Name, err = attrNameFor(req.Layout, req.Column); err != nil {
			return nil, err
		}
	}
	raw, err := addAttribute(s.files(), req, inforce)
	if err != nil {
		return nil, err
	}
	if req.Copy {
		if req.Line == "" {
			return nil, errors.New("copy needs the line to copy the layout for")
		}
		if req.Layout, err = s.copyLayoutFor(req.Layout, req.Line); err != nil {
			return nil, err
		}
		if raw, err = addAttribute(s.files(), req, inforce); err != nil {
			return nil, err
		}
	}
	if err := s.files().Write(req.Layout, raw); err != nil {
		return nil, err
	}
	forgetSummaries(req.Layout)
	out := map[string]any{"ok": true, "name": req.Name, "layout": req.Layout}
	if req.Line != "" {
		sum, err := s.summaryFor("", "", req.Line)
		if err != nil {
			return nil, err
		}
		out["summary"] = sum
	}
	return out, nil
}

// copyLayoutFor copies a layout for one line alone, to the first free
// inforce/<line>_format.yaml (then _format_2 ...) next to the model
// (newFormatPath, which keeps it in that folder), and points the line at
// the copy; it answers the copy's path. A line the model does not have is
// refused before anything is written.
func (s *Server) copyLayoutFor(layoutPath, line string) (string, error) {
	proj := s.modelPath()
	dir := filepath.Join(filepath.Dir(proj), "inforce")
	lines, err := projectionLines(proj)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(lines, func(l lineForm) bool { return l.Name == line }) {
		return "", fmt.Errorf("the model has no product %s", line)
	}
	dst, err := newFormatPath(s.files(), proj, line)
	if err != nil {
		return "", err
	}
	text, err := rebaseCopy(s.files(), layoutPath, dst, nil)
	if err != nil {
		return "", err
	}
	if err := s.files().MkdirAll(dir); err != nil {
		return "", err
	}
	if err := s.files().Write(dst, []byte(text)); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(filepath.Dir(proj), dst)
	if err != nil {
		rel = dst
	}
	found := false
	err = s.changeDoc(docProjection, proj, func(v map[string]any) {
		items, _ := v["lines_of_business"].([]any)
		for _, it := range items {
			if m, _ := it.(map[string]any); m != nil && m["name"] == line {
				m["inforce_layout"], found = filepath.ToSlash(rel), true
			}
		}
	})
	if err == nil && !found {
		err = fmt.Errorf("no line %q", line)
	}
	if err != nil {
		return "", err
	}
	return dst, nil
}

// layoutInforce is the in-force file whose columns a declared attribute
// reads: the line's, else the first line's reading through the layout.
func (s *Server) layoutInforce(layoutPath, line string) (string, error) {
	proj := s.modelPath()
	lines, err := projectionLines(proj)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(proj)
	for _, l := range lines {
		if line != "" && l.Name != line {
			continue
		}
		if filepath.Clean(resolve(dir, l.InforceLayout)) != filepath.Clean(layoutPath) {
			if line != "" {
				return "", fmt.Errorf("line %s does not read its in-force file through %s", line, filepath.Base(layoutPath))
			}
			continue
		}
		if l.Inforce == "" {
			return "", fmt.Errorf("line %s has no in-force file", l.Name)
		}
		return resolve(dir, l.Inforce), nil
	}
	if line != "" {
		return "", fmt.Errorf("no line %q", line)
	}
	return "", fmt.Errorf("no line reads its in-force file through %s", filepath.Base(layoutPath))
}

// addAttribute is the layout file's text with the attribute added (kind:
// number when asked), checked as the wizard checks it: a name that is a
// valid attribute name and not declared yet, a kind that is text or
// number, a column of the file that no field or attribute reads, and a
// layout that still loads.
func addAttribute(files Files, req declareAttrReq, inforce string) ([]byte, error) {
	name := strings.TrimSpace(req.Name)
	if err := assumptions.CheckAttributeName(name); err != nil {
		return nil, err
	}
	var number bool
	switch strings.TrimSpace(req.Kind) {
	case "", "text":
	case "number":
		number = true
	default:
		return nil, fmt.Errorf("an attribute's kind is text or number, not %q", req.Kind)
	}
	l, err := projection.LoadInforceLayout(req.Layout)
	if err != nil {
		return nil, err
	}
	raw, err := files.Read(req.Layout)
	if err != nil {
		return nil, err
	}
	st, err := fromYAML(raw, req.Layout)
	if err != nil {
		return nil, err
	}
	if st.Attributes[name] != nil {
		return nil, fmt.Errorf("the layout already declares an attribute %s", name)
	}
	if st.Fields[name] != nil || projection.InforceCatalog().Field(name) >= 0 {
		return nil, fmt.Errorf("attribute name %q is an in-force field's name", name)
	}
	if l.FixedWidth {
		return nil, errors.New("a fixed-width file's attribute is read by its characters: declare it in the layout wizard")
	}
	cols := fileColumns(files, inforce, l)
	i := slices.IndexFunc(cols, func(c layoutColumn) bool { return strings.EqualFold(c.Name, strings.TrimSpace(req.Column)) })
	if i < 0 {
		return nil, fmt.Errorf("%s has no column %q", filepath.Base(inforce), req.Column)
	}
	by := readBy(st, cols, i)
	if req.Alongside && strings.HasPrefix(by, "field ") {
		by = readBy(&layoutState{Attributes: st.Attributes}, cols, i)
	}
	if by != "" {
		return nil, fmt.Errorf("column %s is already read by %s", cols[i].Name, by)
	}
	sp := &specState{}
	if l.Header {
		c := cols[i].Name
		sp.Column = &c
	} else {
		p := i + 1
		sp.Position = &p
	}
	if number {
		k := "number"
		sp.Kind = &k
	}
	if st.Attributes == nil {
		st.Attributes = map[string]*specState{}
	}
	st.Attributes[name] = sp
	out, err := layoutBytes(files, saveLayoutReq{Path: req.Layout, Edit: true, Layout: st, Columns: cols}, time.Now())
	if err != nil {
		return nil, err
	}
	if _, err := projection.ParseInforceLayout(out, req.Layout); err != nil {
		return nil, err
	}
	return out, nil
}

// attrNameFor is the name an attribute declared from a column is given
// (UI01_6c §2): the header in snake case (GUAR_MIN_RT: guar_min_rt; a
// leading digit c_), with _col (then _col_2, _col_3 ...) added while the
// name is a catalog field's, a reserved rule key or another name the
// loader refuses, or one the layout already declares.
func attrNameFor(layoutPath, column string) (string, error) {
	base := snakeName(column)
	if base == "" {
		return "", fmt.Errorf("column %q makes no attribute name", column)
	}
	l, err := projection.LoadInforceLayout(layoutPath)
	if err != nil {
		return "", err
	}
	taken := func(n string) bool {
		return assumptions.CheckAttributeName(n) != nil || projection.InforceCatalog().Field(n) >= 0 ||
			slices.Contains(l.Attributes(), n) || slices.Contains(l.FieldNames(), n)
	}
	if !taken(base) {
		return base, nil
	}
	for n := 1; n < 1000; n++ {
		name := base + "_col"
		if n > 1 {
			name = fmt.Sprintf("%s_col_%d", base, n)
		}
		if !taken(name) {
			return name, nil
		}
	}
	return "", fmt.Errorf("column %q makes no free attribute name", column)
}

// snakeName is a header in lower snake case (ui.js's snake).
func snakeName(s string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if under && b.Len() > 0 {
				b.WriteByte('_')
			}
			under = false
			b.WriteRune(r)
			continue
		}
		under = true
	}
	out := b.String()
	if out != "" && out[0] >= '0' && out[0] <= '9' {
		out = "c_" + out
	}
	return out
}

// readBy names what reads the i-th of cols ("field face", "attribute
// state"), "" when nothing does (unusedColumns' rule).
func readBy(st *layoutState, cols []layoutColumn, i int) string {
	for _, b := range []struct {
		what  string
		specs map[string]*specState
	}{{"field", st.Fields}, {"attribute", st.Attributes}} {
		names := make([]string, 0, len(b.specs))
		for n := range b.specs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			one := &layoutState{Fields: map[string]*specState{n: b.specs[n]}}
			if !slices.Contains(unusedColumns(one, cols), cols[i].Name) {
				return b.what + " " + n
			}
		}
	}
	return ""
}

// forgetSummaries drops the cached summaries read through a layout (its
// file was just written, perhaps within its modification time's tick).
func forgetSummaries(layoutPath string) {
	summaryCache.drop(func(k summaryKey) bool { return filepath.Clean(k.layout) == filepath.Clean(layoutPath) })
}
