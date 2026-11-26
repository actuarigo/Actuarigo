package gui

// Shared assumption templates: liability files in a shared/ folder next to
// the model's projection file, holding the values a team keeps standard
// (decrements, expenses). A product is built on one through extends, as on
// another product's file. Nothing but the folder marks a template. A
// template sets only keys every product takes (projection.TakesKey for
// every product type), so a product of any type can be based on it.
//
// GET /api/templates lists them; GET /api/doc?template=1 opens one and
// POST /api/doc with template saves one (docapi.go): only the keys it
// sets, with no extends.

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// TemplatesFolder is the folder, next to the model's projection file, that
// holds the shared templates.
const TemplatesFolder = "shared"

// templateInfo is a template as Products and assumptions lists it.
type templateInfo struct {
	Path      string `json:"path"`
	Name      string `json:"name"`       // the file's name without .yaml
	BasisName string `json:"basis_name"` // its basis_name, "" for none
	// Keys are the fields it sets (basis_name aside), in the form's order.
	Keys   []string `json:"keys"`
	UsedBy []string `json:"used_by"` // the lines whose files extend it, directly or through a chain
	Error  string   `json:"error,omitempty"`
}

// templatesDir is the model's templates folder, "" when there is no model.
func (s *Server) templatesDir() string {
	model := s.modelPath()
	if model == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(model), TemplatesFolder)
}

// isTemplate reports whether a file is in the model's templates folder.
func (s *Server) isTemplate(path string) bool {
	dir := s.templatesDir()
	if dir == "" || path == "" {
		return false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	d, _ := filepath.Abs(dir)
	return filepath.Dir(abs) == d
}

func (s *Server) getTemplates(r *http.Request) (any, error) {
	dir := s.templatesDir()
	out := map[string]any{"dir": dir, "templates": []templateInfo{}}
	if dir == "" {
		return out, nil
	}
	entries, err := s.files().ReadDir(dir)
	if err != nil {
		// No folder: no templates.
		return out, nil
	}
	model := s.modelPath()
	list := []templateInfo{}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		t := templateInfo{Path: path, Name: strings.TrimSuffix(e.Name(), ".yaml"), Keys: []string{}, UsedBy: []string{}}
		if raw, err := s.files().Read(path); err != nil {
			t.Error = uiErr(err)
		} else if own, err := ownMap(raw); err != nil {
			t.Error = uiErr(err)
		} else {
			if b, ok := own["basis_name"].(string); ok {
				t.BasisName = b
			}
			for _, f := range assumptionFields {
				if f.Key != "basis_name" && childSets(own, f.Key) {
					t.Keys = append(t.Keys, f.Key)
				}
			}
		}
		if users, _ := extendsUsers(&s.parsed, model, path, ""); users != nil {
			t.UsedBy = users
		}
		list = append(list, t)
	}
	out["templates"] = list
	return out, nil
}

// ownMap is a liability file's own keys as a map, moved keys at their new
// places.
func ownMap(raw []byte) (map[string]any, error) {
	own := map[string]any{}
	if err := yaml.Unmarshal(raw, &own); err != nil {
		return nil, err
	}
	if own == nil {
		own = map[string]any{}
	}
	yamlx.MoveMap(own, assumptions.UpgradeMoves)
	return own, nil
}

// everyProductTakes reports whether every product type takes a dotted
// assumption key: what a template may set.
func everyProductTakes(key string) bool {
	for _, p := range projection.ProductTypes {
		if !projection.TakesKey(p, key) {
			return false
		}
	}
	return true
}

// templateKeys are the form's fields every product takes, in its order.
func templateKeys() []string {
	var out []string
	for _, f := range assumptionFields {
		if everyProductTakes(f.Key) {
			out = append(out, f.Key)
		}
	}
	return out
}

// notForTemplate is the error for a key some product does not take: the
// products that take it, from the feature table ("account_value.contract
// is FDA's and FIA's; set it in the product, not the template").
func notForTemplate(key string) error {
	var names []string
	for _, p := range projection.ProductTypes {
		if projection.TakesKey(p, key) {
			names = append(names, shortProductName(p)+"'s")
		}
	}
	whose := "no product's"
	if len(names) > 0 {
		whose = andWords(names)
	}
	return fmt.Errorf("%s is %s; set it in the product, not the template", key, whose)
}

// shortProductName is a product type's short name: the abbreviation its
// label gives in brackets (FDA of "Fixed deferred annuity (FDA / MYGA)"),
// else its label.
func shortProductName(id string) string {
	for _, p := range products {
		if p.ID != id {
			continue
		}
		if i := strings.Index(p.Label, "("); i >= 0 {
			short := strings.TrimSuffix(p.Label[i+1:], ")")
			if j := strings.Index(short, " /"); j >= 0 {
				short = short[:j]
			}
			return short
		}
		return p.Label
	}
	return id
}

// andWords writes words as "A", "A and B", "A, B and C".
func andWords(xs []string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

// checkTemplate reads a template as the loader reads a base (its extends
// chain, if its YAML has one) and checks it: only liability assumption
// keys, each one every product takes (the highest key that is not, as
// lapse for lapse.scalar).
func checkTemplate(path string) error {
	doc, _, err := yamlx.ReadLayer(path, assumptions.Options(nil))
	if err != nil {
		return err
	}
	if err := assumptions.CheckKeys(doc); err != nil {
		return err
	}
	var errs []error
	var walk func(n *yamlx.Node, prefix string)
	walk = func(n *yamlx.Node, prefix string) {
		for i, k := range n.Keys {
			key := k
			if prefix != "" {
				key = prefix + "." + k
			}
			if prefix == "" && (k == yamlx.FormatVersionKey || k == yamlx.ExtendsKey) {
				continue
			}
			switch v := n.Values[i]; {
			case !everyProductTakes(key):
				errs = append(errs, notForTemplate(key))
			case v.Kind == yamlx.MapNode && !yamlx.IsOperator(v):
				walk(v, key)
			}
		}
	}
	walk(doc, "")
	return errors.Join(errs...)
}

// emitTemplate writes a template with only the keys in overrides (its
// basis_name among them), no extends and no operators.
func emitTemplate(values map[string]any, overrides map[string]bool, dir string) ([]byte, error) {
	var errs []error
	for _, f := range assumptionFields {
		if overrides[f.Key] && !everyProductTakes(f.Key) {
			errs = append(errs, notForTemplate(f.Key))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString(`# A shared assumption template, saved by the Actuarigo GUI: the values below are the base
# of every product whose assumptions extend this file; a product's own value wins. It sets
# only keys every product takes. Paths are relative to this file.
`)
	fmt.Fprintf(&b, "\n%s: %d\n", yamlx.FormatVersionKey, upgrade.Current(upgrade.KindLiability))
	return emitOwnKeys(&b, values, overrides, nil, dir, false)
}
