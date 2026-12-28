package gui

// The model's reinsurance deals (SPEC_47): a deal is a treaty file with a
// top-level deal: name, named by one product's reinsurance: or several
// (SPEC_45b). Liabilities › Deals (web/pages/deals.js) lists them, the
// product page's Reinsurance section reads who shares each one, and Delete
// deal (or the last product taken out of one) removes it.
//
//	GET  /api/deals                    the deals: {dir, deals: [deal]}
//	POST /api/deals {action: delete, path}
//	                                   the deal's links taken off every line, then its file deleted
//
// The deals are the files the model's lines name and the .yaml files in
// the deals/ folder beside the model (where the page writes a new deal, so
// one no product names any more is still listed), each read once.

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// dealsDir is the folder beside the model new deals are written in.
const dealsDir = "deals"

// dealProduct is a line naming a deal: its name, its product type and the
// view the Reinsurance section gives it (life: it takes YRT; annuity).
type dealProduct struct {
	Line    string `json:"line"`
	Product string `json:"product"`
	View    string `json:"view"`
}

// dealInfo is one deal file.
type dealInfo struct {
	Path string `json:"path"` // absolute
	Rel  string `json:"rel"`  // as the model's lines name it (relative to the model's folder when inside it)
	Name string `json:"name"` // its deal: key
	// Products are the lines naming the file, in the model's order (a
	// linked new-sales line is its parent's, so not listed).
	Products []dealProduct `json:"products"`
	// Treaties are the file's treaties as the page reads them (the
	// document's values, api.doc's).
	Treaties []any  `json:"treaties"`
	Error    string `json:"error,omitempty"` // it cannot be read
}

type dealsResp struct {
	Dir   string     `json:"dir"`
	Deals []dealInfo `json:"deals"`
}

type dealReq struct {
	Action string `json:"action"`
	Path   string `json:"path" path:"file"`
}

// viewOf is the Reinsurance section's view of a product type: life when
// it takes YRT (the feature table's forms), else annuity.
func viewOf(product string) string {
	if slices.Contains(reinsuranceProducts()[product].Forms, string(reinsurance.YRT)) {
		return "life"
	}
	return "annuity"
}

func (s *Server) getDeals(r *http.Request) (any, error) {
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	return s.deals(model)
}

// deals reads the model's deal files.
func (s *Server) deals(model string) (dealsResp, error) {
	dir := filepath.Dir(model)
	out := dealsResp{Dir: dir, Deals: []dealInfo{}}
	lines, err := projectionLines(model)
	if err != nil {
		return out, err
	}
	var paths []string
	users := map[string][]dealProduct{}
	add := func(p string) {
		if abs, _ := filepath.Abs(p); !slices.Contains(paths, abs) {
			paths = append(paths, abs)
		}
	}
	for _, l := range lines {
		if l.NewSalesOf != "" {
			continue
		}
		for _, p := range treatyPaths(l.Reinsurance) {
			abs, _ := filepath.Abs(resolve(dir, p))
			add(abs)
			if !slices.ContainsFunc(users[abs], func(u dealProduct) bool { return u.Line == l.Name }) {
				users[abs] = append(users[abs], dealProduct{Line: l.Name, Product: l.Product, View: viewOf(l.Product)})
			}
		}
	}
	for _, p := range yamlFilesIn(filepath.Join(dir, dealsDir)) {
		add(p)
	}
	for _, p := range paths {
		if !s.files().Exists(p) {
			continue
		}
		d := dealInfo{Path: p, Rel: relInside(dir, p), Products: users[p], Treaties: []any{}}
		if d.Products == nil {
			d.Products = []dealProduct{}
		}
		doc, err := s.loadDoc(docReinsurance, p, "")
		if err != nil {
			// A file that does not read is listed only where it is
			// clearly meant as a deal: in the deals folder.
			if filepath.Dir(p) != filepath.Join(dir, dealsDir) {
				continue
			}
			d.Error = uiErr(err)
			d.Name = strings.TrimSuffix(filepath.Base(p), ".yaml")
			out.Deals = append(out.Deals, d)
			continue
		}
		name, _ := doc.Values["deal"].(string)
		if strings.TrimSpace(name) == "" {
			continue
		}
		d.Name = name
		if ts, ok := doc.Values["treaties"].([]any); ok {
			d.Treaties = ts
		}
		out.Deals = append(out.Deals, d)
	}
	return out, nil
}

// hasDeals reports whether the model has a deal (Liabilities › Deals is
// shown).
func (s *Server) hasDeals() bool {
	model := s.modelPath()
	if model == "" {
		return false
	}
	list, err := s.deals(model)
	return err == nil && len(list.Deals) > 0
}

func (s *Server) postDeals(r *http.Request) (any, error) {
	req, err := decode[dealReq](r)
	if err != nil {
		return nil, err
	}
	if req.Action != "delete" {
		return nil, fmt.Errorf("internal error: unknown action %q: delete", req.Action)
	}
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	if s.run.isRunning() {
		return nil, conflict(errors.New("a run is in progress: delete the deal when the run has finished"))
	}
	list, err := s.deals(model)
	if err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(req.Path)
	i := slices.IndexFunc(list.Deals, func(d dealInfo) bool { return d.Path == abs })
	if i < 0 {
		return nil, fmt.Errorf("%s is not a deal of this model", req.Path)
	}
	if !inside(filepath.Dir(model), abs) {
		return nil, fmt.Errorf("%s is outside the model's folder: it is not deleted from here", req.Path)
	}
	users, err := s.inheritedDealUsers(model, abs)
	if err != nil {
		return nil, err
	}
	if len(users) > 0 {
		treaties := "the treaty file "
		if len(users) > 1 {
			treaties = "the treaty files "
		}
		return nil, conflict(fmt.Errorf("Cannot delete %s. It is still used by %s%s.", list.Deals[i].Name, treaties, andList(users)))
	}
	changed := []string{}
	if len(list.Deals[i].Products) > 0 {
		dir := filepath.Dir(model)
		if err := s.changeDoc(docProjection, model, func(v map[string]any) {
			items, _ := v["lines_of_business"].([]any)
			for _, it := range items {
				if l, ok := it.(map[string]any); ok {
					unlinkDeal(l, func(p string) bool { a, _ := filepath.Abs(resolve(dir, p)); return a == abs })
				}
			}
		}); err != nil {
			return nil, err
		}
		changed = append(changed, model)
	}
	if err := s.files().Remove(abs); err != nil {
		return nil, err
	}
	changed = append(changed, abs)
	return map[string]any{"ok": true, "changed": changed}, nil
}

// unlinkDeal takes the treaty files that is picks out of a line's reinsurance
// key (a path, or a list of paths and {file, allowance_overrides}); a key
// left naming none is dropped.
func unlinkDeal(line map[string]any, is func(string) bool) {
	switch v := line["reinsurance"].(type) {
	case string:
		if is(strings.TrimSpace(v)) {
			delete(line, "reinsurance")
		}
	case []any:
		var left []any
		for _, it := range v {
			p := it
			if m, ok := it.(map[string]any); ok {
				p = m["file"]
			}
			if s, ok := p.(string); ok && is(strings.TrimSpace(s)) {
				continue
			}
			left = append(left, it)
		}
		if len(left) == 0 {
			delete(line, "reinsurance")
		} else {
			line["reinsurance"] = left
		}
	}
}
