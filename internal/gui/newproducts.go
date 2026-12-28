package gui

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// productsReq is a change to the model's products (POST /api/products):
//
//   - create: New product, a line of product Product named Name, its
//     assumptions file liability_assumptions_<Name>.yaml started (Start)
//     blank (the defaults, a draft), a copy of line From's, or extending
//     (extend) a shared template (From, its path) or line From's file (a
//     draft); the line is added to the projection.
//   - assumptions: the same file alone, no line added (new sales only:
//     the steps add the line at Finish); with Parent, a file extending
//     the parent line's (linked new sales).
//   - duplicate: Duplicate product, a second line named Name of line From:
//     its assumptions (How) a copy of From's, the same file (share), or a
//     file extending Base (a template's path, or a line's name; "" From
//     itself); its treaties a copy of its treaty file, the same list of
//     treaty files, or none (Treaties false); its in-force file the same
//     file, read through a copy of From's file format (newFormatPath).
//
// Each refuses while a run is in progress, and refuses a file it would
// write that exists already, so it never writes over a file no line uses.
type productsReq struct {
	Action   string `json:"action"`
	Name     string `json:"name"`
	Product  string `json:"product"`
	Start    string `json:"start"`
	From     string `json:"from"`
	Parent   string `json:"parent"`
	How      string `json:"how"`
	Base     string `json:"base"`
	Treaties bool   `json:"treaties"`
}

func (s *Server) postProducts(r *http.Request) (any, error) {
	return postChange(r, func(req productsReq) (map[string]any, error) {
		asm, err := s.changeProducts(req)
		return map[string]any{"ok": true, "errors": []string{}, "assumptions": asm}, err
	})
}

// postChange is a change request's handler, POST /api/products' and POST
// /api/asset-classes' (assetclasses.go): the request decoded, the change
// made, its answer, or the change's error as a failure the page shows
// (failed).
func postChange[T any](r *http.Request, change func(T) (map[string]any, error)) (any, error) {
	req, err := decode[T](r)
	if err != nil {
		return nil, err
	}
	out, err := change(req)
	if err != nil {
		return failed(err), nil
	}
	return out, nil
}

// inheritedKeys are the keys a linked new-sales line (new_sales_of) takes
// from its parent when it does not write them (model.js's INHERITED).
var inheritedKeys = []string{"product", "inforce_layout", "reinsurance", "assumptions"}

// modelLine is a line of the projection as its document holds it, reading
// a linked line's inherited keys from its parent.
type modelLine struct {
	own    map[string]any
	parent map[string]any
}

func (l modelLine) get(key string) any {
	v, has := l.own[key]
	if (!has || v == nil || v == "") && l.parent != nil && slices.Contains(inheritedKeys, key) {
		return l.parent[key]
	}
	return v
}

func (l modelLine) str(key string) string {
	v, _ := l.get(key).(string)
	return v
}

// besideRel is newName in the folder of rel (a path as the projection in
// dir writes it): rel's own spelling of the folder, but for a \ in it, which
// is written as the folder rel is read in (yamlx.Resolve).
func besideRel(dir, rel, newName string) string {
	if strings.Contains(rel, `\`) {
		return relTo(dir, filepath.Join(filepath.Dir(resolve(dir, rel)), newName))
	}
	if !strings.Contains(rel, "/") {
		return newName
	}
	return rel[:strings.LastIndex(rel, "/")+1] + newName
}

// productFile is a file a product change writes: its text, or a document
// saved as the page would save it (doc).
type productFile struct {
	path string
	text string
	doc  *docReq
}

// changeProducts carries out a product change on the model and returns the
// new assumptions file's path as the projection writes it ("" when it
// shares its source's).
func (s *Server) changeProducts(req productsReq) (string, error) {
	return s.changeProductsWith(req, nil)
}

// changeProductsWith lets the sales editor save its plan after the new
// product's assumptions destination is checked, but before it is written.
// The editor owns rolling its own files back if the assumptions save fails.
// beforeWrite is told the assumptions file's path and whether a file is
// there already: with no error from it, that file is kept and used.
func (s *Server) changeProductsWith(req productsReq, beforeWrite func(assumptions string, kept bool) error) (string, error) {
	model := s.modelPath()
	if model == "" {
		return "", errNoModel
	}
	if s.run.isRunning() {
		return "", errors.New("a run is in progress: change the products when it has finished")
	}
	dir := filepath.Dir(model)
	d, err := s.loadDoc(docProjection, model, "")
	if err != nil {
		return "", err
	}
	items, _ := d.Values["lines_of_business"].([]any)
	var lines []modelLine
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			lines = append(lines, modelLine{own: m})
		}
	}
	find := func(name string) *modelLine {
		i := slices.IndexFunc(lines, func(l modelLine) bool { return l.own["name"] == name })
		if i < 0 {
			return nil
		}
		return &lines[i]
	}
	for i := range lines {
		if p, _ := lines[i].own["new_sales_of"].(string); p != "" {
			if parent := find(p); parent != nil {
				lines[i].parent = parent.own
			}
		}
	}
	switch {
	case !productName.MatchString(req.Name):
		return "", fmt.Errorf("name %q may use only letters, digits, _ and -", req.Name)
	case slices.ContainsFunc(lines, func(l modelLine) bool { n, _ := l.own["name"].(string); return strings.EqualFold(n, req.Name) }):
		return "", fmt.Errorf("name %q is already used", req.Name)
	}
	fileName := "liability_assumptions_" + req.Name + ".yaml"
	var plan []productFile
	// extend plans a file extending src (absolute): in src's folder,
	// written there as rel's folder, or beside the projection.
	extend := func(src, rel, product string, draft, beside bool) string {
		dst, asm := filepath.Join(filepath.Dir(src), fileName), besideRel(dir, rel, fileName)
		if beside {
			dst, asm = filepath.Join(dir, fileName), fileName
		}
		plan = append(plan, productFile{path: dst, doc: &docReq{Kind: docLiability, Path: dst, Product: product, Extends: src,
			Overrides: []string{"basis_name"}, Values: map[string]any{"basis_name": req.Name}, Draft: draft}})
		return asm
	}
	lineFile := func(name string) (*modelLine, string, error) {
		l := find(name)
		if l == nil {
			return nil, "", fmt.Errorf("the model has no product %s", name)
		}
		if l.str("assumptions") == "" {
			return nil, "", fmt.Errorf("%s has no assumptions file", name)
		}
		return l, l.str("assumptions"), nil
	}
	template := func(path string) bool { return path != "" && s.isTemplate(path) && s.files().Exists(path) }
	var asm string
	var add map[string]any
	switch req.Action {
	case "create", "assumptions":
		switch {
		case req.Parent != "":
			p, rel, err := lineFile(req.Parent)
			if err != nil {
				return "", err
			}
			asm = extend(resolve(dir, rel), rel, p.str("product"), false, false)
		case req.Start == "" || req.Start == "blank":
			dst := filepath.Join(dir, fileName)
			if req.Action == "assumptions" {
				if err := checkDestination(s.files(), dst); beforeWrite != nil && errors.Is(err, fs.ErrExist) {
					plan = append(plan, productFile{path: dst}) // its own text is never read into the new one's
					asm = fileName
					break
				} else if err != nil {
					return "", err
				}
			}
			doc, err := s.loadDoc(docLiability, dst, req.Product)
			if err != nil {
				return "", err
			}
			// Saved whether or not it loads yet (a draft): the product
			// page says what it lacks.
			plan = append(plan, productFile{path: dst, doc: &docReq{Kind: docLiability, Path: dst, Product: req.Product, Values: jsonRoundMap(doc.Values), Draft: true}})
			asm = fileName
		case req.Start == "copy":
			_, rel, err := lineFile(req.From)
			if err != nil {
				return "", err
			}
			dst := filepath.Join(dir, fileName)
			text, err := rebaseCopy(s.files(), resolve(dir, rel), dst, assumptions.PathKeys)
			if err != nil {
				return "", err
			}
			plan = append(plan, productFile{path: dst, text: text})
			asm = fileName
		case req.Start == "extend" && template(req.From):
			// Saved whether or not it loads yet as this product (a draft).
			asm = extend(req.From, "", req.Product, true, true)
		case req.Start == "extend":
			_, rel, err := lineFile(req.From)
			if err != nil {
				return "", err
			}
			asm = extend(resolve(dir, rel), rel, req.Product, true, false)
		default:
			return "", fmt.Errorf("unknown start %q: blank, copy or extend", req.Start)
		}
		if req.Action == "create" {
			// No in-force file and no file format: never another line's
			// format, which a column chosen here would change for both.
			add = map[string]any{"name": req.Name, "product": req.Product, "assumptions": asm}
		}
	case "duplicate":
		l := find(req.From)
		if l == nil {
			return "", fmt.Errorf("the model has no product %s", req.From)
		}
		add = maps.Clone(l.own)
		add["name"] = req.Name
		rel := l.str("assumptions")
		switch req.How {
		case "", "copy":
			if rel != "" {
				src := resolve(dir, rel)
				dst := filepath.Join(filepath.Dir(src), fileName)
				text, err := rebaseCopy(s.files(), src, dst, assumptions.PathKeys)
				if err != nil {
					return "", err
				}
				plan = append(plan, productFile{path: dst, text: text})
				asm = besideRel(dir, rel, fileName)
			}
		case "extend":
			switch {
			case template(req.Base):
				// Saved whether or not it loads yet (the template sets only
				// some values).
				asm = extend(req.Base, "", l.str("product"), true, true)
			case rel != "":
				base := l
				if req.Base != "" && req.Base != req.From {
					if base = find(req.Base); base == nil || base.str("assumptions") == "" {
						return "", fmt.Errorf("no product %q with assumptions to extend", req.Base)
					}
				}
				asm = extend(resolve(dir, base.str("assumptions")), base.str("assumptions"), l.str("product"), base != l, false)
			}
		case "share":
		default:
			return "", fmt.Errorf("unknown duplicate %q: copy, share or extend", req.How)
		}
		if asm != "" {
			add["assumptions"] = asm
		}
		// The copy reads a copy of the line's own file format (its in-force
		// file stays the same file), so a column changed for one product
		// never changes the other's. A built-in format (builtin:standard)
		// is no file: the copy keeps the same reference.
		if lay, _ := l.own["inforce_layout"].(string); lay != "" && !layout.Builtin(strings.TrimSpace(lay)) {
			src := resolve(dir, lay)
			dst, err := newFormatPath(s.files(), model, req.Name)
			if err != nil {
				return "", err
			}
			text, err := rebaseCopy(s.files(), src, dst, nil)
			if err != nil {
				return "", err
			}
			plan = append(plan, productFile{path: dst, text: replaceTopKey(text, "name", yamlString(req.Name+" in-force file"))})
			add["inforce_layout"] = relTo(dir, dst)
		}
		switch v := l.get("reinsurance").(type) {
		case []any:
			if req.Treaties && len(v) > 0 {
				add["reinsurance"] = v
			} else {
				delete(add, "reinsurance")
			}
		case string:
			if req.Treaties && v != "" && v != "none" {
				src := resolve(dir, v)
				newName := "reinsurance_" + req.Name + ".yaml"
				dst := filepath.Join(filepath.Dir(src), newName)
				text, err := rebaseCopy(s.files(), src, dst, reinsurance.PathKeys)
				if err != nil {
					return "", err
				}
				plan = append(plan, productFile{path: dst, text: text})
				add["reinsurance"] = besideRel(dir, v, newName)
			} else {
				delete(add, "reinsurance")
			}
		default:
			delete(add, "reinsurance")
		}
	default:
		return "", fmt.Errorf("unknown action %q", req.Action)
	}
	kept := false
	for _, f := range plan {
		if req.Action == "assumptions" {
			if err := checkDestination(s.files(), f.path); beforeWrite != nil && errors.Is(err, fs.ErrExist) {
				kept = true
			} else if err != nil {
				return "", err
			}
		} else if s.files().Exists(f.path) {
			return "", fmt.Errorf("%s already exists: choose another name", filepath.Base(f.path))
		}
	}
	if beforeWrite != nil {
		if err := beforeWrite(plan[0].path, kept); err != nil {
			return "", err
		}
		if kept {
			return asm, nil // "assumptions" plans this one file and adds no line
		}
	}
	var written []string
	undo := func() {
		for _, p := range written {
			s.files().Remove(p)
		}
	}
	for _, f := range plan {
		if f.doc != nil {
			doc := *f.doc
			doc.New = req.Action == "assumptions"
			if r := s.save(doc); r["saved"] != true {
				undo()
				errs, _ := r["errors"].([]string)
				return "", fmt.Errorf("%s: %s", filepath.Base(f.path), strings.Join(errs, "; "))
			}
		} else {
			write := s.files().Write
			if req.Action == "assumptions" {
				write = s.files().WriteNew
			}
			if err := write(f.path, []byte(f.text)); err != nil {
				undo()
				return "", err
			}
		}
		written = append(written, f.path)
	}
	if add != nil {
		if err := s.changeDoc(docProjection, model, func(v map[string]any) {
			items, _ := v["lines_of_business"].([]any)
			v["lines_of_business"] = append(items, add)
		}); err != nil {
			undo()
			return "", err
		}
	}
	return asm, nil
}
