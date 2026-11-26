package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The form must offer every key the assumptions loader accepts, and no
// others. The loader's keys are read from its YAML struct tags, so adding a
// key there without adding it here fails this test.
func TestAssumptionFieldsMatchLoader(t *testing.T) {
	loader, _ := loaderKeys(t)

	var form []string
	for _, f := range assumptionFields {
		form = append(form, f.Key)
	}
	sort.Strings(loader)
	sort.Strings(form)
	if !slices.Equal(loader, form) {
		for _, k := range loader {
			if !slices.Contains(form, k) {
				t.Errorf("the loader accepts %q but the form has no field for it", k)
			}
		}
		for _, k := range form {
			if !slices.Contains(loader, k) {
				t.Errorf("the form has %q but the loader does not accept it", k)
			}
		}
	}
}

// loaderTags are the struct tags of the loader's keys other than yaml, by
// tag and key: loaderTags(t)["tail"]["lapse.skew_by_policy_year"] = "zero".
func loaderTags(t *testing.T) map[string]map[string]string {
	_, tags := loaderKeys(t)
	return tags
}

// loaderKeys reads the keys the liability assumptions loader accepts from
// its file structs' yaml tags (go/ast over package assumptions), with their
// other tags.
func loaderKeys(t *testing.T) ([]string, map[string]map[string]string) {
	t.Helper()
	tags := map[string]map[string]string{"tail": {}}
	fset := token.NewFileSet()
	files, _ := filepath.Glob("../../assumptions/*.go")
	types := map[string]*ast.StructType{}
	defined := map[string]string{} // type X Y, Y a named type
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if ts, ok := n.(*ast.TypeSpec); ok {
				if st, ok := ts.Type.(*ast.StructType); ok {
					types[ts.Name.Name] = st
				}
				if id, ok := ts.Type.(*ast.Ident); ok {
					defined[ts.Name.Name] = id.Name
				}
			}
			return true
		})
	}
	for name, of := range defined { // a struct type redefined (ulFileKeys) has its fields
		if st, ok := types[of]; ok {
			types[name] = st
		}
	}
	// Keys a file struct holds that the block rejects: an IUL's inline
	// universal_life keys it does not take (before decoding), and the
	// minimum cash value's present value test on an FIA (an FDA's only:
	// assumptions/model805.go, validateModel805).
	rejected := map[string]bool{"indexed_universal_life.crediting": true,
		"fixed_indexed_annuity.contract.minimum_cash_value.present_value_test": true}
	root := types["liabilityFile"]
	if root == nil {
		t.Fatal("liabilityFile not found in package assumptions")
	}
	var loader []string
	var walk func(st *ast.StructType, prefix string)
	walk = func(st *ast.StructType, prefix string) {
		for _, fld := range st.Fields.List {
			if fld.Tag == nil {
				continue
			}
			tag := reflect.StructTag(strings.Trim(fld.Tag.Value, "`"))
			if tag.Get("deprecated") != "" { // still read, but no longer offered on the form
				continue
			}
			key := tag.Get("yaml")
			if key == "-" || rejected[prefix+key] { // "-": not read from the block (moved)
				continue
			}
			if form := tag.Get("form"); form == "block" || form == "map" { // a custom shape shown as one field
				loader = append(loader, prefix+key)
				continue
			}
			typ := fld.Type
			if star, ok := typ.(*ast.StarExpr); ok {
				typ = star.X
			}
			switch x := typ.(type) {
			case *ast.StructType: // a nested block such as expenses:
				walk(x, prefix+key+".")
				continue
			case *ast.Ident: // a named block such as post_level_term:
				if nested, ok := types[x.Name]; ok {
					if key == ",inline" { // its keys are the enclosing block's
						walk(nested, prefix)
					} else {
						walk(nested, prefix+key+".")
					}
					continue
				}
			}
			loader = append(loader, prefix+key)
			if v := tag.Get("tail"); v != "" {
				tags["tail"][prefix+key] = v
			}
		}
	}
	walk(root, "")
	return loader, tags
}

// Product tags name real product types. (That a hidden key's default suits
// the products it is hidden for is checked by saving a file for each type.)
func TestAssumptionProductTags(t *testing.T) {
	for _, f := range assumptionFields {
		for _, p := range f.Products {
			if !slices.Contains(projection.ProductTypes, p) {
				t.Errorf("%s: unknown product type %q", f.Key, p)
			}
		}
	}
	plt := 0
	for _, f := range assumptionFields {
		if strings.HasPrefix(f.Key, "post_level_term.") {
			plt++
			if !slices.Equal(f.Products, []string{projection.ProductTerm}) {
				t.Errorf("%s should apply to term only, has %v", f.Key, f.Products)
			}
		}
	}
	if plt == 0 {
		t.Fatal("no post-level-term fields")
	}
}

// Every field's product tags are the feature table's for its block: a field
// tagged for a product the table rejects, or missing one it accepts, fails.
// Every block of the table has a field.
func TestAssumptionProductTagsMatchFeatureTable(t *testing.T) {
	covered := map[string]bool{}
	for _, f := range assumptionFields {
		block := fieldBlock(f.Key)
		covered[block] = true
		var want []string
		if block != "" {
			want = projection.ProductsTaking(block)
		}
		for _, p := range f.Products {
			if !slices.Contains(want, p) && block != "" {
				t.Errorf("%s (block %s): tagged for %s, which the feature table rejects", f.Key, block, p)
			}
		}
		for _, p := range want {
			if !slices.Contains(f.Products, p) {
				t.Errorf("%s (block %s): not tagged for %s, which the feature table accepts", f.Key, block, p)
			}
		}
		if block == "" && len(f.Products) > 0 {
			t.Errorf("%s: no block in the feature table, but tagged for %v", f.Key, f.Products)
		}
	}
	for _, b := range projection.FeatureBlocks() {
		if !covered[b] {
			t.Errorf("feature table block %s has no assumption field", b)
		}
	}
}

// assumptions.PathKeys, which extends rewrites in a base, is every path the
// form has: the path and table fields, the improvement scale and the
// corridor (a path unless gpt or none). So the two lists cannot drift.
func TestPathKeysMatchForm(t *testing.T) {
	var form []string
	for _, f := range assumptionFields {
		switch f.Kind {
		case kindPath, kindVPath:
			form = append(form, f.Key)
		case kindVImprove:
			form = append(form, f.Key+".scale")
		case kindCorridor:
			form = append(form, f.Key+":gpt,none")
		case kindRateTable: // a file, or {file, columns}
			form = append(form, f.Key, f.Key+".file")
		}
		for _, lp := range f.ListPaths { // inside each item of a list, and of its deprecated one-item form
			form = append(form, f.Key+"[]."+lp)
			if f.Key == optionalSGKeys { // only the secondary guarantees have a deprecated one-item form
				form = append(form, strings.TrimSuffix(f.Key, "s")+"."+lp)
			}
			if strings.HasSuffix(f.Key, ".glwb") { // a GLWB block is one rider or a list of designs
				form = append(form, f.Key+"."+lp)
			}
		}
	}
	// The minimum cash value's rate is one number on the form; its
	// {model805: {cmt: {series}}} form names a file the form does not draw.
	form = append(form, "account_value.contract.minimum_cash_value.rate.model805.cmt.series",
		"fixed_indexed_annuity.contract.minimum_cash_value.rate.model805.cmt.series")
	// The prudent-estimate mortality's weights are vm20 or a file, a text
	// field on the form (US1d).
	form = append(form, "mortality.toward.weights:vm20")
	// A standard table's key in its {file, between} form (TB5): its .file.
	for _, k := range slices.Clone(form) {
		key, _, _ := strings.Cut(k, ":")
		if assumptions.TablePickHasFile(key) {
			form = append(form, key+".file")
		}
	}
	keys := slices.Clone(assumptions.PathKeys)
	sort.Strings(form)
	sort.Strings(keys)
	if !slices.Equal(form, keys) {
		t.Errorf("assumptions.PathKeys = %v\nthe form's paths = %v", keys, form)
	}
}
