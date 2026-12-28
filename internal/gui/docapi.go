package gui

// The generic document endpoints: GET /api/schema (every kind's schema, the
// feature registry and what the page fills dropdowns from), GET /api/doc (a
// document as values), POST /api/doc (save from values, then check with the
// kind's loader) and POST /api/doc/preview (the text a save would write).

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// files is the server's Files (the local disk unless set).
func (s *Server) files() Files {
	if s == nil || s.fs == nil {
		return disk
	}
	return s.fs
}

// docResp is a document as the page opens it.
type docResp struct {
	Kind   docKind        `json:"kind"`
	Path   string         `json:"path"`
	Exists bool           `json:"exists"`
	Values map[string]any `json:"values"`
	// A file that extends another (overrides mode): its base, the base's
	// values as seen from the file, and the fields the file sets.
	Extends     string         `json:"extends,omitempty"`
	ExtendsPath string         `json:"extends_path,omitempty"`
	BaseValues  map[string]any `json:"base_values,omitempty"`
	Overrides   []string       `json:"overrides,omitempty"`
	// Operators are the fields the file scales or adds to ({times: x},
	// {plus: x}) instead of replacing, of Overrides; Values hold the
	// result (overrides mode) or the operand (an all-lines file).
	Operators map[string]fieldOp `json:"operators,omitempty"`
	// BaseLists are the lists the file leaves to a base, by key: the file
	// that gives each, where an item is added (baselists.go).
	BaseLists map[string]string `json:"base_lists,omitempty"`
	// First is a product's file as this session first found it on disk
	// (savehistory.go firstOwn: the earliest text remembered while the
	// file is as this app last wrote it, else the file now): the keys it
	// set itself then. A page control that puts a value back (the
	// premium's type) follows it; nil when not known.
	First *firstState `json:"first,omitempty"`
	// Sources name, in overrides mode, the file of the chain each
	// inherited field comes from (its nearest base that sets it), by key.
	Sources map[string]string `json:"sources,omitempty"`
	// ExtendedBy are the model's lines whose assumptions extend this file
	// (through any base), and BaseLine the first line whose assumptions
	// are this file's base: a liability file's.
	ExtendedBy []string `json:"extended_by,omitempty"`
	BaseLine   string   `json:"base_line,omitempty"`
	Version    int      `json:"format_version"`
	// Current is the version a file of the kind is saved at
	// (upgrade.Current): an older one gets the page's banner.
	Current int      `json:"current_version"`
	Errors  []string `json:"errors"`
	// Messages are Errors with the inputs each names (uiMessages), in the
	// same order: the page links each message to its field by them.
	Messages []message `json:"messages"`
	// RunError is a more precise preflight reason, shown only on Run or Check.
	RunError string `json:"run_error,omitempty"`
	// NotApplicable lists the liability fields the file sets that the
	// product does not take (they are kept in the file).
	NotApplicable []string `json:"not_applicable,omitempty"`
	// AllLines marks a sensitivity's all-lines file (loadAllLinesDoc):
	// Values hold only what it sets, Overrides the fields it sets.
	AllLines bool `json:"all_lines,omitempty"`
	// MergedParts are an all-lines file's blocks and rates with settings each
	// product runs at its own value (mergedParts): the page's note.
	MergedParts []mergedPart `json:"merged_parts,omitempty"`
	// WholeParts are an all-lines file's blocks and rates of that kind given
	// as rules (a file saved before 0.3.1): each replaces a product's whole,
	// so a setting left out runs at its default (wholeParts).
	WholeParts []string `json:"whole_parts,omitempty"`
	// Template marks a shared template (templates.go) opened as one: as an
	// all-lines file, Values hold only what it sets and Overrides the
	// fields it sets; TemplateKeys are the fields it may set (every
	// product takes them).
	Template     bool     `json:"template,omitempty"`
	TemplateKeys []string `json:"template_keys,omitempty"`
	// BaseTemplate marks a file whose base (ExtendsPath) is a shared
	// template.
	BaseTemplate bool `json:"base_template,omitempty"`
	// On are the features switched on whose fields are all still blank
	// (presentFeatures): the file has their block, empty.
	On []string `json:"on,omitempty"`
	// A sensitivity's page (SN1a §3, sensitivity_base.go). On one
	// product's override: BaseOn, the features the base has on; Switched,
	// each feature the file switches and which way ("on", "off"). On an
	// every-product file: Own, each product's own value of every field
	// its product takes, and OwnOn of every switch. Result: what each
	// operator makes of the base, in words.
	BaseOn   []string             `json:"base_on,omitempty"`
	Switched map[string]string    `json:"switched,omitempty"`
	Own      map[string]ownValue  `json:"own,omitempty"`
	OwnOn    map[string]ownSwitch `json:"own_on,omitempty"`
	Result   map[string]string    `json:"result,omitempty"`
	// ByClass is a one-portfolio stress's base, class by class
	// (stressbase.go, SN1b §3.1); Own, OwnOn and Result serve an
	// every-portfolio file too (by portfolio and class).
	ByClass map[string]ownValue `json:"by_class,omitempty"`
	// HeldItems are the named lists a product sensitivity gives as changes,
	// with the fields it gives, by item (list_changes.go): its own even
	// while they match the base. A list it holds whole is not there.
	HeldItems map[string]map[string][]heldField `json:"held_items,omitempty"`
	// HeldRules are the rules of a varied value that are a product
	// sensitivity's own while the product says the same (rule_links.go).
	HeldRules map[string][]heldRule `json:"held_rules,omitempty"`
}

// docReq is a save or preview.
type docReq struct {
	// OpenedBase holds the base values used for nested Base picks.
	OpenedBase map[string]any `json:"opened_base,omitempty"`
	// OpenedRules holds the other varied values' base, for their rules
	// left on Base alone: it never refuses a save.
	OpenedRules map[string]any `json:"opened_rules,omitempty"`
	// ReleasedItems are held fields of a list's items put back to Base on
	// the page, by list: they follow the product again even where they match
	// it now. KeptItems are the rules of one put on Default there.
	ReleasedItems map[string]itemFields `json:"released_items,omitempty"`
	KeptItems     map[string]itemFields `json:"kept_items,omitempty"`
	// ReleasedRules are held rules put back to Base on the page, by field.
	ReleasedRules map[string][]string `json:"released_rules,omitempty"`
	// KeptRules are rules put on Default on the page, by field, named as
	// ReleasedRules are: the sensitivity's own, not links to the product.
	KeptRules map[string][]string `json:"kept_rules,omitempty"`
	// RemovedRows are the rules taken out on the page, by field: their
	// places in the list as it opened. Of rules that say the same, it is
	// the one removed whose note goes (yamlx.KeepSource).
	RemovedRows yamlx.Removed `json:"removed_rows,omitempty"`
	// Only the server selects these, before applying a newer base.
	listChanges map[string]listChanges
	saveBase    map[string]any

	Kind      docKind        `json:"kind"`
	Path      string         `json:"path" path:"file"`
	Product   string         `json:"product"`
	Values    map[string]any `json:"values"`
	Extends   string         `json:"extends,omitempty" path:"file"` // the base (absolute) in overrides mode
	Overrides []string       `json:"overrides,omitempty"`
	// Operators are the fields of Overrides written as an operator
	// ({times: x}, {plus: x}) in place of their value.
	Operators map[string]fieldOp `json:"operators,omitempty"`
	// Blanked are the fields a sensitivity blanks on purpose (the page's
	// Default pick): written as their none-value (key: ~) and never left
	// out as equal to the base's (leaveOut, sensitivity_save.go).
	Blanked []string `json:"blanked,omitempty"`
	// Rewrite writes the file whole, in the standard layout, instead of
	// patching the keys that changed.
	Rewrite bool `json:"rewrite,omitempty"`
	// New creates the file, as for Save as or a new generator config.
	// A name already in use is refused.
	New bool `json:"new,omitempty"`
	// Tables are the receipts of the table files this save wrote first
	// (POST /api/table/write): a document they keep from loading is refused
	// (checkBeforeTables), and on any refusal the page takes them back
	// (tableTakeBack).
	Tables []string `json:"tables,omitempty"`
	// Before is the receipt of the document's check before those tables
	// were written: the preview's, asked with Check (checkFirst).
	Before string `json:"before,omitempty"`
	Check  bool   `json:"check,omitempty"`
	// TablesOnly judges the Tables of a save the page stopped before its
	// document was sent (judgeTables): nothing is written.
	TablesOnly bool `json:"tables_only,omitempty"`
	// AllLines saves a sensitivity's all-lines file: only the keys in
	// Overrides, with no extends and no basis_name (emitAllLines).
	AllLines bool `json:"all_lines,omitempty"`
	// Template saves a shared template: only the keys in Overrides, with no
	// extends, each one every product takes (emitTemplate).
	Template bool `json:"template,omitempty"`
	// Draft writes a new file that does not load yet: a product started
	// blank, whose page then lists what it lacks. Any other save that
	// would leave the file not loading is refused (saveDoc).
	Draft bool `json:"draft,omitempty"`
	// On are the features switched on (a liability file's): one whose
	// fields are all blank is written as its block, empty, so it stays on.
	On []string `json:"on,omitempty"`
	// Line is the product page's line (a liability file's): Save and check
	// reads its in-force records where the file reads a value per policy
	// that a record can refuse (a guarantee's end, guaranteeEnds).
	Line string `json:"line,omitempty"`
	// parCheck checks the dividends against the line's participating
	// records whatever the file (a sensitivity's base: baseRefusesDividends).
	parCheck bool
	// as is the file the model names, when Path is a copy of it being
	// checked (tableProbe).
	as string
	// loads are the loads this save's checks of its tables have made
	// (checkTable).
	loads *tableLoads
}

// inModel is the document's file as the model names it.
func (r docReq) inModel() string { return cmp.Or(r.as, r.Path) }

// UnmarshalJSON keeps digits for whole-number settings when a client
// sends a JSON integer that cannot safely pass through float64.
func (r *docReq) UnmarshalJSON(raw []byte) error {
	type request docReq
	var wire struct {
		*request
		Values map[string]json.RawMessage `json:"values"`
	}
	wire.request = (*request)(r)
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	if wire.Values == nil {
		r.Values = nil
		return nil
	}
	sch, _ := schemaFor(r.Kind) // an unknown kind is handled by the requested action
	var err error
	r.Values, err = decodeDocValues(wire.Values, sch.Fields)
	return err
}

// decodeDocValues preserves raw digits at schema-defined integer places,
// including the rows of an item list. Other values keep their JSON types.
func decodeDocValues(raw map[string]json.RawMessage, fields []assumptionField) (map[string]any, error) {
	out := make(map[string]any, len(raw))
	byKey := make(map[string]assumptionField, len(fields))
	for _, f := range fields {
		if f.Kind == kindInteger || f.WholeScalar || f.Kind == kindList && len(f.Item) > 0 {
			byKey[f.Key] = f
		}
	}
	for k, data := range raw {
		f := byKey[k]
		if f.Kind == kindInteger || f.WholeScalar {
			if text, ok := docIntegerText(data, f.ExactInteger); ok {
				out[k] = text
				continue
			}
		}
		if f.WholeScalar && data[0] == '[' {
			var rules []struct {
				When  map[string]json.RawMessage `json:"when"`
				Value json.RawMessage            `json:"value"`
				Raw   json.RawMessage            `json:"raw"`
			}
			if err := json.Unmarshal(data, &rules); err == nil && len(rules) == 1 && len(rules[0].When) == 0 &&
				(len(rules[0].Raw) == 0 || string(rules[0].Raw) == "null") {
				if text, ok := docIntegerText(rules[0].Value, false); ok {
					out[k] = []any{map[string]any{"when": map[string]any{}, "value": text}}
					continue
				}
			}
		}
		if f.Kind == kindList && data[0] == '[' {
			var items []map[string]json.RawMessage
			if err := json.Unmarshal(data, &items); err == nil {
				list := make([]any, 0, len(items))
				for _, item := range items {
					if item == nil {
						list = append(list, nil)
						continue
					}
					v, err := decodeDocValues(item, f.Item)
					if err != nil {
						return nil, err
					}
					list = append(list, v)
				}
				out[k] = list
				continue
			}
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, nil
}

// docIntegerText handles JSON numbers, leaving strings and other values to
// the usual decoder. A per-policy rule still uses the engine's float values.
func docIntegerText(raw json.RawMessage, exact bool) (string, bool) {
	if len(raw) == 0 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) {
		return "", false
	}
	text, err := exactIntegerText(string(raw))
	if err != nil {
		return "", false
	}
	n, _ := strconv.ParseInt(text, 10, 64)
	return text, exact || !safePageInteger(n)
}

// listFields are the liability fields whose values are items.
func listFields(fields []assumptionField) []assumptionField {
	var out []assumptionField
	for _, f := range fields {
		if f.Item != nil {
			out = append(out, f)
		}
	}
	return out
}

// liabilityToPage turns the liability values as the reader and emitter hold
// them (a list or block field as one rule holding the YAML) into the
// page's (items).
func liabilityToPage(s documentSchema, values map[string]any) error {
	for _, f := range listFields(s.Fields) {
		v := values[f.Key]
		if v == nil {
			continue
		}
		var node any
		switch r := v.(type) {
		case []rule:
			if len(r) > 0 {
				node = r[0].Value
			}
		default:
			rules, err := decodeRules(jsonRound(v))
			if err != nil || len(rules) == 0 {
				return fmt.Errorf("%s: %v", f.Key, err)
			}
			node = rules[0].Value
		}
		nv, err := normalize(f, jsonRound(node))
		if err != nil {
			return fmt.Errorf("%s: %w", f.Key, err)
		}
		values[f.Key] = nv
	}
	return nil
}

// liabilityToOld is the inverse: the values emitAssumptions takes.
func liabilityToOld(s documentSchema, values map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range values {
		out[k] = v
	}
	for _, f := range listFields(s.Fields) {
		v := values[f.Key]
		if v == nil {
			continue
		}
		raw, err := rawOf(f, v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Key, err)
		}
		out[f.Key] = []any{map[string]any{"when": map[string]any{}, "value": jsonRound(plain(raw))}}
	}
	return out, nil
}

// loadDoc opens a document.
func (s *Server) loadDoc(kind docKind, path, product string) (*docResp, error) {
	sch, err := schemaFor(kind)
	if err != nil {
		return nil, err
	}
	resp := &docResp{Kind: kind, Path: path, Errors: []string{}, Messages: []message{}, Version: 1, Current: upgrade.Current(upgradeKind(kind))}
	raw, exists, err := readDoc(s.files(), path)
	if err != nil {
		return nil, err
	}
	resp.Exists = exists
	if exists {
		if v, err := yamlx.Version(raw); err == nil {
			resp.Version = v
		}
	}
	if kind != docLiability {
		if !exists {
			resp.Values = map[string]any{}
			for _, f := range sch.Fields {
				resp.Values[f.Key] = nil
			}
			return resp, nil
		}
		if s.overridesMode(kind, path) && yamlx.HasExtends(raw) {
			ov, err := genericOverrides(s.files(), sch, path, raw)
			if err != nil {
				return nil, fmt.Errorf("cannot read %s as %s: %w", path, sch.Label, err)
			}
			resp.Values, resp.BaseValues, resp.Overrides, resp.Operators = ov.values, ov.baseValues, ov.overrides, ov.operators
			resp.Extends, resp.ExtendsPath, resp.Sources = ov.extends, ov.extendsPath, ov.sources
			resp.Values = jsonRoundMap(resp.Values)
			resp.BaseValues = jsonRoundMap(resp.BaseValues)
			if kind == docPortfolioStress {
				if err := s.linkedValues(resp, sch, path); err != nil {
					return nil, fmt.Errorf("cannot read %s as %s: %w", path, sch.Label, err)
				}
				s.addStressBase(resp, sch, path)
			}
			resp.addErr(s.checkInRun(kind, path))
			s.classUsers(kind, path, resp)
			return resp, nil
		}
		resp.Values, err = parseGeneric(sch.Fields, raw)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s as %s: %w", path, sch.Label, err)
		}
		if doc, _, err := yamlx.ParseFile(path); err == nil {
			if ext, _ := yamlx.Extends(doc); ext != "" {
				resp.Extends, resp.ExtendsPath = ext, yamlx.Rel(path, ext)
				resp.BaseLists = baseLists(s.files(), kind, path, raw)
			}
		}
		resp.Values = jsonRoundMap(resp.Values)
		resp.addErr(s.checkInRun(kind, path))
		s.classUsers(kind, path, resp)
		return resp, nil
	}
	var doc map[string]any // the file's YAML, for the blank-start fields
	switch {
	case !exists:
		resp.Values = defaultAssumptions()
		fillBlocks(resp.Values, product)
		doc = map[string]any{}
	case yamlx.HasExtends(raw):
		ov, err := readOverrides(path, raw, product)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s as liability assumptions: %w", path, err)
		}
		resp.Values, resp.BaseValues, resp.Overrides, resp.Operators = ov.values, ov.baseValues, ov.overrides, ov.operators
		resp.Extends, resp.ExtendsPath, resp.Sources = ov.extends, ov.extendsPath, ov.sources
		if err := liabilityToPage(sch, resp.BaseValues); err != nil {
			return nil, err
		}
		resp.BaseValues = jsonRoundMap(resp.BaseValues)
		if merged, _, _, err := yamlx.LoadMergedWith(path, pageOptions()); err == nil {
			text, _ := merged.Canonical()
			doc = parsedDoc(text)
		}
	default:
		resp.Values, err = parseAssumptions(raw)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s as liability assumptions: %w", path, err)
		}
		fillBlocks(resp.Values, product)
		for _, f := range assumptionFields {
			if resp.Values[f.Key] != nil && !f.appliesTo(product) && !isDefault(f, resp.Values[f.Key]) {
				resp.NotApplicable = append(resp.NotApplicable, f.Key)
			}
		}
		doc = parsedDoc(raw)
	}
	if doc != nil {
		blankAbsent(resp.Values, product, doc)
	}
	if err := liabilityToPage(sch, resp.Values); err != nil {
		return nil, err
	}
	resp.Values = jsonRoundMap(resp.Values)
	if doc != nil {
		resp.On = presentFeatures(doc, resp.Values, product)
	}
	if resp.ExtendsPath != "" && resp.BaseValues != nil {
		if base, err := readLineOwn(resp.ExtendsPath, product); err == nil {
			resp.BaseOn = featuresOnIn(base.values, product, base.on)
		}
		resp.Switched = switchedBy(resp.Overrides, resp.Values, product, resp.On, resp.BaseOn)
		resp.Result = opResults(resp.Operators, resp.BaseValues, false)
	}
	if exists {
		_, lerr := s.parsed.runBasis(s.runProjectionPath(), path)
		resp.addErr(lerr)
		resp.RunError = tableRateRunWords(lerr)
		if model := s.modelPath(); model != "" {
			resp.ExtendedBy, resp.BaseLine = extendsUsers(&s.parsed, model, path, resp.ExtendsPath)
		}
	}
	resp.BaseTemplate = s.isTemplate(resp.ExtendsPath)
	return resp, nil
}

// loadAllLinesDoc opens a sensitivity's all-lines file (internal/runner
// alllines.go): the values it sets, every other field nil (each line's own),
// nothing filled in, and the fields it sets as Overrides.
func (s *Server) loadAllLinesDoc(path string) (*docResp, error) {
	resp, err := s.loadOwnKeys(path)
	if err != nil {
		return nil, err
	}
	resp.AllLines = true
	if resp.Exists {
		if raw, _, err := readDoc(s.files(), path); err == nil {
			resp.MergedParts, resp.WholeParts = s.mergedParts(path, raw), wholeParts(raw)
		}
		resp.addErr(runner.CheckAllLinesFile(path))
	}
	s.fillOwn(resp)
	resp.Result = opResults(resp.Operators, nil, true)
	for k, text := range s.notChangedTexts(path, slices.Collect(maps.Keys(resp.Result))) {
		resp.Result[k] += text
	}
	return resp, nil
}

// loadTemplateDoc opens a shared template (templates.go) as an all-lines
// file is opened, with the fields it may set and the lines that extend it.
// A template whose YAML extends another opens as any file that extends
// another (loadDoc): the GUI does not chain templates.
func (s *Server) loadTemplateDoc(path string) (*docResp, error) {
	if raw, exists, err := readDoc(s.files(), path); err != nil {
		return nil, err
	} else if exists && yamlx.HasExtends(raw) {
		return s.loadDoc(docLiability, path, "")
	}
	resp, err := s.loadOwnKeys(path)
	if err != nil {
		return nil, err
	}
	resp.Template, resp.TemplateKeys = true, templateKeys()
	if resp.Exists {
		resp.addErr(checkTemplate(path))
		if model := s.modelPath(); model != "" {
			resp.ExtendedBy, _ = extendsUsers(&s.parsed, model, path, "")
		}
	}
	return resp, nil
}

// loadOwnKeys reads a partial liability file: the values it sets, every
// other field nil, nothing filled in, and the fields it sets as Overrides
// (an operator as its operand, in Operators).
func (s *Server) loadOwnKeys(path string) (*docResp, error) {
	sch, err := schemaFor(docLiability)
	if err != nil {
		return nil, err
	}
	resp := &docResp{Kind: docLiability, Path: path, Errors: []string{}, Messages: []message{}, Version: 1, Current: upgrade.Current(upgrade.KindLiability), Overrides: []string{}}
	raw, exists, err := readDoc(s.files(), path)
	if err != nil {
		return nil, err
	}
	resp.Exists = exists
	own := map[string]any{}
	if exists {
		if v, err := yamlx.Version(raw); err == nil {
			resp.Version = v
		}
		if own, err = ownMap(raw); err != nil {
			return nil, fmt.Errorf("cannot read %s as liability assumptions: %w", path, err)
		}
		resp.Operators = ownOperators(own)
		// An operator reads as its operand: the value the form edits.
		if tree, _, err := yamlx.ParseFile(path); err == nil {
			raw, _ = assumptions.OperandsOnly(tree).Canonical()
		}
	}
	values, err := parseAssumptions(raw)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s as liability assumptions: %w", path, err)
	}
	for _, f := range assumptionFields {
		if childSets(own, f.Key) {
			resp.Overrides = append(resp.Overrides, f.Key)
			// Set to ~, or under a block set to ~ (switchedoff.go): none,
			// not the default the reader fills in.
			if offAt(own, f.Key) {
				values[f.Key] = nil
			}
			if rs, ok := values[f.Key].([]rule); ok && (mapKinds[f.Kind] || f.Kind == kindVRate) {
				for i := range rs {
					rs[i].Value = withoutCleared(rs[i].Value)
				}
			}
		} else {
			values[f.Key] = nil
		}
	}
	if err := liabilityToPage(sch, values); err != nil {
		return nil, err
	}
	resp.Values = jsonRoundMap(values)
	return resp, nil
}

// checkDoc loads a document with its kind's loader, the way a run would;
// a liability or projection file through the cache c (nil: none).
func checkDoc(c *parseCache, kind docKind, path string) error {
	var err error
	switch kind {
	case docLiability:
		_, err = c.basisWith(path, "", assumptions.LoadOptions{})
	case docReinsurance:
		_, err = reinsurance.Load(path)
	case docSensitivities:
		_, err = runner.LoadSensitivities(path)
	case docFinancials:
		_, err = financials.LoadConfig(path)
	case docProjection:
		_, _, err = c.settings(path)
	case docRun:
		_, err = runner.LoadRunFile(path)
	case docGenerator:
		_, _, err = loadGeneratorDraft(path)
	case docPortfolio:
		_, err = assets.LoadPortfolioAssumptions(path, nil)
	case docAssetClass:
		_, err = assets.LoadClassAssumptions(path, nil)
	case docStrategy:
		_, err = assets.CheckStrategy(path, "", time.Now().UTC(), assets.LoadOptions{})
	case docPlan:
		err = runner.CheckPlanFile(path)
	case docMarket:
		_, err = scenarios.LoadSnapshot(path)
	case docAssetOverlay:
		_, err = assets.LoadOverlay(path)
	case docEntities, docBlocks, docSegments:
		err = projection.CheckStructureFile(string(kind), path)
	}
	return err
}

// runSettings are the run's projection's settings; nil when there is no
// run projection or it does not load.
func (s *Server) runSettings() *projection.Settings {
	if p := s.runProjectionPath(); p != "" {
		if set, err := projection.LoadSettings(p); err == nil {
			return &set
		}
	}
	return nil
}

// runLiabilityOptions are the liability loader's options in the run: the
// run's projection's interest rate and index scenarios, when it names
// them. A basis whose rates read a tenor (a renewal rate following the
// scenario) loads only with them, as the run loads it.
func (s *Server) runLiabilityOptions() assumptions.LoadOptions {
	if set := s.runSettings(); set != nil && set.HasScenarios() {
		return assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: set.IndexLevels}
	}
	return assumptions.LoadOptions{}
}

// runAssetOptions are the asset loader's options in the run: the run's
// projection's interest rate scenarios, when it names the scenarios.
func (s *Server) runAssetOptions() assets.LoadOptions {
	if set := s.runSettings(); set != nil && set.HasScenarios() {
		return assets.LoadOptions{InterestRates: set.InterestRates}
	}
	return assets.LoadOptions{}
}

// checkInRun is checkDoc as the run reads the file: a portfolio, its
// override, a strategy and financials, on the run's projection's scenario
// files.
func (s *Server) checkInRun(kind docKind, path string) error {
	return s.checkInRunAs(kind, path, path)
}

// checkInRunAs is checkInRun of the file at path in the place of the
// model's file as.
func (s *Server) checkInRunAs(kind docKind, as, path string) error {
	switch kind {
	case docPortfolio:
		return s.checkPortfolioInRun(as, path)
	case docPortfolioStress:
		return s.checkPortfolioOverride(as, path)
	case docStrategy:
		return s.checkStrategyInRun(path)
	case docFinancials:
		_, err := financials.LoadConfigWith(path, s.runAssetOptions())
		return err
	}
	return checkDoc(&s.parsed, kind, path)
}

// emitDoc is the text a save writes, and how: "created" (a new file),
// "patched" (the changed keys of the file on disk) or "rewritten" (whole).
func (s *Server) emitDoc(req docReq) ([]byte, string, error) {
	if err := s.newPartAges(req); err != nil {
		return nil, "", err
	}
	req = clearedBlanks(s.linkBlankRows(s.switchedOnBlank(req)))
	text, mode, err := s.emitDocText(req)
	if err == nil && req.Extends != "" && !req.New {
		before, _, _ := readDoc(s.files(), req.Path)
		text = s.linkRules(req, before, text)
	}
	if err == nil && req.Kind != docLiability {
		text, err = writeBlanked(text, blockBlanks(req))
	}
	if err == nil && req.Kind == docLiability && req.Extends == "" && !req.AllLines && !req.Template {
		text, err = writeOn(text, req)
	}
	if err != nil || mode != "patched" {
		return text, mode, err
	}
	// What the save leaves as it was keeps the file's own text, inside
	// the lists it changes too: only what changed is written.
	raw, exists, err := readDoc(s.files(), req.Path)
	if err != nil || !exists {
		return text, mode, err
	}
	if slices.Contains(versionedKinds, req.Kind) {
		if up, _, err := upgrade.Text(raw, string(req.Kind)); err == nil {
			raw = up // the save writes the current format's keys
		}
	}
	return yamlx.KeepSource(raw, text, s.fileRows(req, raw)), mode, nil
}

// newPartAges refuses an issue age that is not whole where this save puts
// it in: one the file holds already, or its base, stays as it is.
func (s *Server) newPartAges(req docReq) error {
	var known map[string]any // the file's own, then its base's
	for _, f := range assumptionFields {
		if req.Extends != "" && !slices.Contains(req.Overrides, f.Key) {
			continue
		}
		ages := partAges(req.Values[f.Key])
		if len(ages) == 0 {
			continue
		}
		if known == nil {
			known = map[string]any{}
			if raw, exists, err := readDoc(s.files(), req.Path); err == nil && exists {
				known["file"] = parsedDoc(raw)
			}
			if req.Extends != "" {
				if doc, _, _, err := yamlx.LoadMergedWith(req.Extends, assumptions.Options(nil)); err == nil {
					var base any
					if doc.Decode(&base) == nil {
						known["base"] = plain(base)
					}
				}
			}
		}
		had := map[string]bool{}
		for _, doc := range known {
			m, _ := doc.(map[string]any)
			v, _ := lookup(m, f.Key)
			maps.Copy(had, partAges(jsonRound(plain(v))))
		}
		for age := range ages {
			if !had[age] {
				return fmt.Errorf("%s: issue_age must be two whole numbers", f.Name)
			}
		}
	}
	return nil
}

// partAges are the issue age conditions in a value that are not whole.
func partAges(v any) map[string]bool {
	out := map[string]bool{}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			maps.Copy(out, partAges(e))
		}
	case map[string]any:
		for k, e := range x {
			l, ok := e.([]any)
			if k != "issue_age" || !ok || len(l) != 2 {
				maps.Copy(out, partAges(e))
				continue
			}
			lo, err1 := num(l[0])
			hi, err2 := num(l[1])
			if err1 == nil && err2 == nil && (lo != math.Trunc(lo) || hi != math.Trunc(hi)) {
				out[fmtNum(lo)+"-"+fmtNum(hi)] = true
			}
		}
	}
	return out
}

// fileRows are the rules removed on the page by their places in the file.
// Where the page lists other rules than the file (a sensitivity's, those it
// links to the product's among them) their places are not known.
func (s *Server) fileRows(req docReq, raw []byte) yamlx.Removed {
	if req.Extends == "" || len(req.RemovedRows) == 0 {
		return req.RemovedRows
	}
	d, err := s.loadDoc(req.Kind, req.Path, req.Product)
	if err != nil {
		return nil
	}
	out := yamlx.Removed{}
	own := parsedDoc(raw)
	for key, rows := range req.RemovedRows {
		v, _ := lookup(own, key)
		file, _ := v.([]any)
		page, _ := jsonRound(d.Values[key]).([]any)
		if len(file) == len(page) {
			out[key] = rows
		}
	}
	return out
}

// oneRule reports whether the file sets a key to a list of one rule with
// no condition (- {value: 0.8}).
func oneRule(raw []byte, key string) bool {
	v, _ := lookup(parsedDoc(raw), key)
	rows, _ := v.([]any)
	if len(rows) != 1 {
		return false
	}
	m, _ := rows[0].(map[string]any)
	_, has := m["value"]
	return has && len(m) == 1
}

// asOneRule writes a value for every policy as the one rule the file has it
// as (ind: the key's indentation).
func asOneRule(text, ind string) string {
	if !strings.Contains(text, "\n") {
		return "\n" + ind + "  - {value: " + strings.TrimSpace(text) + "}"
	}
	return "\n" + ind + "  - value:" + strings.ReplaceAll(text, "\n", "\n    ")
}

// writeOn writes the block of each feature switched on (req.On) whose
// fields are all blank as an empty map, so the file keeps it on, and
// removes such an empty block of one switched off.
func writeOn(text []byte, req docReq) ([]byte, error) {
	doc := parsedDoc(text)
	var p *yamlx.Patch
	for _, ft := range features {
		key := featureBlockKey(ft, req.Product)
		if key == "" {
			continue
		}
		v, has := lookup(doc, key)
		m, isMap := v.(map[string]any)
		on := slices.Contains(req.On, ft.Name)
		blank := true
		for _, f := range assumptionFields {
			// A value left out of the file (a varied number's one blank rule
			// included) is blank too.
			if v := req.Values[f.Key]; f.Feature == ft.Name && strings.HasPrefix(f.Key, key+".") && v != nil && !omitted(f, v, "") {
				blank = false
			}
		}
		if !blank || on == (has && isMap && len(m) == 0) || on && has {
			continue
		}
		if p == nil {
			var err error
			if p, err = yamlx.NewPatch(text); err != nil {
				return nil, err
			}
		}
		var err error
		if on {
			err = p.Set(key, func(string) string { return " {}" }, nil)
		} else {
			err = p.Delete(key)
		}
		if err != nil {
			return nil, err
		}
	}
	if p == nil {
		return text, nil
	}
	out := p.Bytes()
	if len(text) > 0 && text[len(text)-1] == '\n' && (len(out) == 0 || out[len(out)-1] != '\n') {
		out = append(out, '\n')
	}
	return out, nil
}

func (s *Server) emitDocText(req docReq) ([]byte, string, error) {
	sch, err := schemaFor(req.Kind)
	if err != nil {
		return nil, "", err
	}
	if !filepath.IsAbs(req.Path) {
		return nil, "", errors.New("internal error: path must be absolute")
	}
	dir := docDir(req.Path)
	var raw []byte
	var exists bool
	if !req.New {
		raw, exists, err = readDoc(s.files(), req.Path)
		if err != nil {
			return nil, "", err
		}
	}
	if err := s.baseListRefused(req, raw); err != nil {
		return nil, "", err
	}
	// A file in an older format is saved in the current one: its moved
	// keys at their new places and format_version written, then patched.
	if exists && slices.Contains(versionedKinds, req.Kind) {
		if up, _, err := upgrade.Text(raw, string(req.Kind)); err == nil {
			raw = up
		}
	}
	if req.Kind == docStrategy && exists {
		// A block the variant's kind left out whole (blockBlanks), given
		// again: its ~ goes first.
		if raw, err = reopenBlocks(raw, sch, req); err != nil {
			return nil, "", patchError{err}
		}
	}
	if req.Kind != docLiability {
		for _, f := range sch.Fields {
			if blankRate(f, req.Values[f.Key]) {
				req.Values = maps.Clone(req.Values)
				req.Values[f.Key] = nil // cleared: the key goes
			}
		}
		// Overrides mode as the file opened in it (overridesMode): the
		// run's own financials file that extends another is saved by its
		// values, whatever the page sends.
		overriding := s.overridesMode(req.Kind, req.Path) && req.Extends != ""
		var unedited, reverted map[string]bool
		if overriding || req.AllLines {
			own, err := ownValues(sch, req)
			if err != nil {
				return nil, "", patchError{err}
			}
			if overriding {
				unedited = s.assetRemovalOverrides(sch, req, raw, own)
			}
			reverted = blanksReverted(sch, req, raw)
			req.Values = own
		}
		whole := func() ([]byte, string, error) {
			text, err := emitGeneric(sch, req.Values, dir)
			if err == nil && overriding {
				text = withExtends(text, req.Extends, dir)
			}
			return text, mode(exists), err
		}
		if !exists || req.Rewrite {
			return whole()
		}
		orig, err := parseGeneric(sch.Fields, raw)
		if err != nil {
			return whole()
		}
		orig = jsonRoundMap(orig)
		if overriding && s.takesRules(req.Kind, req.Path) {
			s.rowsAsShown(orig, sch, req, raw)
		}
		byKey := map[string]assumptionField{}
		var keys []string
		changed := map[string]bool{}
		for _, f := range sch.Fields {
			byKey[f.Key] = f
			keys = append(keys, f.Key)
			if len(req.ReleasedRules[f.Key])+len(req.KeptRules[f.Key]) > 0 && req.Values[f.Key] != nil || reverted[f.Key] || !unedited[f.Key] && !sameValue(orig[f.Key], req.Values[f.Key]) {
				changed[f.Key] = true
			}
		}
		text, err := patchFields(raw, keys, changed, func(k, ind string) (string, error) {
			r, err := rawOf(byKey[k], req.Values[k])
			if err != nil {
				return "", err
			}
			return renderLeaf(byKey[k], r, dir, ind)
		}, func(k string) bool { return req.Values[k] == nil })
		if err != nil {
			var pe patchError
			if errors.As(err, &pe) {
				return nil, "", err
			}
			return whole()
		}
		return text, "patched", nil
	}

	// A block the file sets to ~ (a feature switched off, switchedoff.go):
	// a key of one the save keeps off is its none, written as the block's
	// ~, not blanked on its own.
	var off offBlocks
	if exists {
		var fieldKeys []string
		for _, f := range sch.Fields {
			fieldKeys = append(fieldKeys, f.Key)
		}
		off = offBlocksOf(raw, fieldKeys, req)
		req.Blanked = slices.DeleteFunc(slices.Clone(req.Blanked), func(k string) bool { return off.keptOff(k) || off.implied[k] })
		req.Overrides = slices.DeleteFunc(slices.Clone(req.Overrides), func(k string) bool { return off.implied[k] })
	}
	req = withoutItems(req)
	// A blank the loader needs given (BlankWrites) is written as its
	// declared meaning, so Default saves a file that runs.
	req, err = blankWritten(sch, req, raw, off.keptOff)
	if err != nil {
		return nil, "", err
	}
	values, err := liabilityToOld(sch, req.Values)
	if err != nil {
		return nil, "", err
	}
	for _, k := range req.Blanked {
		values[k] = blankedValue{}
	}
	for k := range values {
		if off.keptOff(k) {
			values[k] = nil
		}
	}
	byKey := map[string]assumptionField{}
	var keys []string
	for _, f := range sch.Fields {
		byKey[f.Key] = f
		keys = append(keys, f.Key)
	}
	render := func(k, ind string) (string, error) {
		f := byKey[k]
		if c, ok := values[k].(listChanges); ok {
			return c.render(ind), nil
		}
		if f.Item != nil {
			r, err := rawOf(f, req.Values[k])
			if err != nil {
				return "", err
			}
			lf := f
			lf.Kind = f.Shape
			if f.Shape == kindList && f.EmptyList {
				if l, _ := r.([]any); len(l) == 0 {
					return " []", nil
				}
			}
			return renderLeaf(lf, r, dir, ind)
		}
		text, err := emitField(f, values[k], dir, ind)
		if err == nil && isVarying(f.Kind) && oneRule(raw, k) {
			if rules, rerr := decodeRules(values[k]); rerr == nil && len(rules) == 1 && len(rules[0].When) == 0 {
				text = asOneRule(text, ind)
			}
		}
		return text, err
	}
	if req.AllLines {
		if exists && s.untouched(req) {
			return raw, "patched", nil // nothing changed: the file as it is
		}
		var text []byte
		if exists {
			text, err = s.emitAllLinesOver(req, raw, values, dir)
		} else {
			text, err = emitAllLines(values, setOf(req.Overrides), req.Operators, dir, rulesKept(nil))
		}
		if err == nil && exists && !req.Rewrite {
			if own, ok := patchedOnto(raw, text); ok {
				return own, "patched", nil
			}
		}
		return text, mode(exists), err
	}
	if req.Template {
		text, err := emitTemplate(values, setOf(req.Overrides), dir)
		if err == nil && exists && !req.Rewrite {
			if own, ok := patchedOnto(raw, text); ok {
				return own, "patched", nil
			}
		}
		return text, mode(exists), err
	}
	if req.Extends != "" {
		set := setOf(req.Overrides)
		baseDoc, _, _, _ := yamlx.LoadMergedWith(req.Extends, assumptions.Options(nil))
		req.Operators = operatorsOn(req, values, set, baseDoc)
		for _, k := range onlyCleared(req, set, baseDoc) {
			req.Blanked = append(slices.Clone(req.Blanked), k)
			values[k] = blankedValue{}
		}
		lists, renew := s.namedListChanges(req, raw)
		values = withChanges(values, lists)
		wholeText, err := emitOverrides(values, set, req.Operators, req.Extends, dir)
		patching := exists && !req.Rewrite && yamlx.HasExtends(raw)
		if !patching {
			return wholeText, mode(exists), err
		}
		// whole is the file written whole, where it cannot be patched.
		werr := err
		whole := func() ([]byte, string, error) { return wholeText, "rewritten", werr }
		ov, err := readOverrides(req.Path, raw, req.Product)
		if err != nil {
			return whole()
		}
		if err := liabilityToPage(sch, ov.values); err != nil {
			return whole()
		}
		origVals := jsonRoundMap(ov.values)
		if werr != nil {
			// What stops it may be a blank the file already has, in a list
			// the save leaves alone.
			if kept := keptBlanks(keys, values, origVals, req.Values); kept == nil {
				return whole()
			} else if _, err := emitOverrides(kept, set, req.Operators, req.Extends, dir); err != nil {
				return nil, "", err
			}
		}
		was := setOf(ov.overrides)
		changed := map[string]bool{}
		for _, k := range keys {
			opNow, isOp := req.Operators[k]
			opWas, wasOp := ov.operators[k]
			switch {
			case len(req.ReleasedRules[k])+len(req.KeptRules[k]) > 0:
				changed[k] = true // a held rule, as a held expense below; one kept
			case renew[k] || len(req.ReleasedItems[k])+len(req.KeptItems[k]) > 0:
				// A list an earlier version wrote, or a held field back to
				// Base: the file changes though the list the page shows
				// does not.
				changed[k] = true
			case set[k] && (isOp != wasOp || isOp && opNow != opWas):
				changed[k] = true
			case set[k] && !isOp && (!was[k] || !sameValue(origVals[k], req.Values[k])):
				changed[k] = true
			case was[k] && !set[k]:
				changed[k] = true
			}
		}
		// A key the file holds now but did not when this session first
		// found it on disk (made the file's own in the session: rules
		// entered and saved), changed back to the base's value, is the
		// base's again: left out, as the file was. A key the file held
		// then stays its own, at the base's value too (a pin), as does a
		// key it newly sets to the base's value; with no memory of the
		// file (a new session) every key it holds stays. (A sensitivity's
		// save leaves out every key equal to its base's before this:
		// leaveOut.)
		first := s.firstOwn(req.Path, raw)
		if bv := s.baseForSave(req); bv != nil {
			for k := range changed {
				if _, op := req.Operators[k]; op || !was[k] || childSets(first, k) || !set[k] || req.Values[k] == nil || slices.Contains(req.Blanked, k) {
					continue
				}
				if _, named := values[k].(listChanges); named {
					continue // already compared and retained field by field
				}
				if equalToBase(byKey[k], req.Values[k], bv[k], dir) {
					set[k] = false
				}
			}
		}
		removed := map[string]bool{}
		blanked := setOf(req.Blanked)
		for k := range changed {
			f := byKey[k]
			if _, op := req.Operators[k]; !op && set[k] && baseDoc.At(k) != nil &&
				(req.Values[k] == nil && f.Group == "" || omitted(f, values[k], dir)) {
				blanked[k] = true
			}
		}
		for k := range blanked {
			changed[k] = true
		}
		// A block the file sets to ~: kept, its keys stay as they are;
		// else the ~ goes first, and the keys the save sets are written.
		for _, k := range keys {
			switch {
			case off.keptOff(k):
				changed[k] = false
				removed[off.of[k]] = true
			case off.reopened(k) && set[k] && !blanked[k] && req.Values[k] == nil && byKey[k].Group != "" && blockOff(byKey[k].Group, values, set, req.Operators, baseDoc):
				// A block inside it switched off on its own: written again.
				changed[k] = true
			case off.reopened(k) && set[k] && !blanked[k] && req.Values[k] == nil && inherited(baseDoc, k):
				// Switched on again: a key the page leaves out (hidden by
				// a choice) that the base sets is removed from the base
				// (key: ~), so the run takes what the page shows and
				// nothing of the base's block comes back with the ~ gone.
				changed[k] = true
			}
		}
		raw, err := off.reopen(raw)
		if err != nil {
			return whole()
		}
		text, err := patchFields(raw, keys, changed, func(k, ind string) (string, error) {
			f := byKey[k]
			if op, ok := req.Operators[k]; ok && set[k] {
				return " " + op.text(), nil
			}
			if blanked[k] {
				return " ~", nil
			}
			if rules, rerr := decodeRules(values[k]); mapKinds[f.Kind] && rerr == nil && len(rules) == 1 && len(rules[0].When) == 0 {
				// Plainly when that says the same (the parts that differ
				// from the base's: rules folded back to one value return
				// to the form they had); else a one-rule list, which
				// replaces the base's value whole.
				if text, ok := ownMapText(f.Kind, rules[0].Value, baseDoc.At(k), firstAt(first, k), dir); ok {
					return text, nil
				}
				s, err := emitValue(f.Kind, rules[0].Value, dir)
				return fmt.Sprintf("\n%s  - {value: %s}", ind, s), err
			}
			text, err := render(k, ind)
			if _, given := values[k].(listChanges); err == nil && !given && liabilityMapRemoval(f) {
				text = withMapRemovals(text, baseDoc.At(k))
			}
			return text, err
		}, func(k string) bool {
			if _, ok := req.Operators[k]; ok && set[k] || blanked[k] {
				return false
			}
			return !set[k] || req.Values[k] == nil || omitted(byKey[k], values[k], dir)
		})
		if err != nil {
			return whole()
		}
		var blocks []string
		for _, k := range keys {
			if _, given := values[k].(listChanges); given {
				continue // says its changes alone already
			}
			if _, op := req.Operators[k]; changed[k] && set[k] && !op && !blanked[k] && byKey[k].Item != nil {
				blocks = append(blocks, k)
			}
		}
		if own, err := withoutInherited(first, text, blocks, baseDoc); err == nil {
			text = own
		}
		// A field switched off removes its block from the base: group: ~.
		p, err := yamlx.NewPatch(text)
		if err != nil {
			return whole()
		}
		for _, k := range keys {
			f := byKey[k]
			if !changed[k] || !set[k] || req.Values[k] != nil || f.Group == "" || removed[f.Group] || blanked[k] {
				continue
			}
			if _, op := req.Operators[k]; op {
				continue // written above, over a base that leaves it out
			}
			// The block is off when the save sets every key of it at none
			// (blockOff); else only this key is removed from the base
			// (key: null), left out where neither has the block.
			off := blockOff(f.Group, values, set, req.Operators, baseDoc)
			if !off && !inherited(baseDoc, f.Group) && nothingSet(f.Group, values, set, req.Operators) {
				continue
			}
			target := k
			if off {
				removed[f.Group] = true
				target = f.Group
			}
			// A block switched off that the base does not set leaves the
			// file whole, no ~ written (owner, 2026-12-11: off removes the
			// settings; a stated off only where the feature is
			// inherited). A key alone at none keeps its ~: it is the
			// file's own blank (a loan rate left out), its block still on.
			if off && !inherited(baseDoc, target) {
				if err := p.Delete(target); err != nil {
					return whole()
				}
				continue
			}
			if err := p.Set(target, func(string) string { return " ~" }, nil); err != nil {
				return whole()
			}
		}
		return p.Bytes(), "patched", nil
	}
	// The whole file from emitAssumptions: what a new file is, and the
	// check that every required value is there.
	fresh := func(values map[string]any) ([]byte, error) {
		v := map[string]any{}
		for k, x := range values {
			v[k] = x
		}
		if !exists {
			forProduct(v, req.Product)
		}
		return emitAssumptions(v, dir)
	}
	wholeText, werr := fresh(values)
	whole := func() ([]byte, string, error) { return wholeText, "rewritten", werr }
	if !exists || req.Rewrite {
		return wholeText, mode(exists), werr
	}
	if werr == nil && yamlx.HasExtends(raw) {
		return nil, "", errors.New("this file is based on another: open it from its product page to save it")
	}
	origOld, err := parseAssumptions(raw)
	if err != nil {
		return whole()
	}
	fillBlocks(origOld, req.Product)
	blankAbsent(origOld, req.Product, parsedDoc(raw))
	if err := liabilityToPage(sch, origOld); err != nil {
		return whole()
	}
	orig := jsonRoundMap(origOld)
	if werr != nil {
		// What stops it may be a blank the file already has, in a list the
		// save leaves alone.
		if kept := keptBlanks(keys, values, orig, req.Values); kept == nil {
			return whole()
		} else if _, err := fresh(kept); err != nil {
			return nil, "", err
		}
	}
	changed := map[string]bool{}
	for _, k := range keys {
		if !sameValue(orig[k], req.Values[k]) {
			changed[k] = true
		}
	}
	del := func(k string) bool { return req.Values[k] == nil || omitted(byKey[k], values[k], dir) }
	text, err := patchFields(raw, keys, changed, render, del)
	if err != nil {
		var pe patchError
		if errors.As(err, &pe) {
			return nil, "", err
		}
		return whole()
	}
	return text, "patched", nil
}

// keptBlanks is values with a 0 for each blank inside a list the save leaves
// as the file has it (was, now: the page's values, as opened and as sent): what
// is checked, never written, so that a blank already in the file stops no save
// of another input. nil when there is none.
func keptBlanks(keys []string, values, was, now map[string]any) map[string]any {
	var out map[string]any
	for _, k := range keys {
		if values[k] == nil || !sameValue(was[k], now[k]) {
			continue
		}
		if v, any := zeroBlanks(values[k]); any {
			if out == nil {
				out = maps.Clone(values)
			}
			out[k] = v
		}
	}
	return out
}

// zeroBlanks is v with a 0 for each blank item of its lists, and whether it
// had one.
func zeroBlanks(v any) (any, bool) {
	had := false
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			if item == nil {
				out[i], had = 0.0, true
				continue
			}
			o, h := zeroBlanks(item)
			out[i], had = o, had || h
		}
		return out, had
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			o, h := zeroBlanks(item)
			out[k], had = o, had || h
		}
		return out, had
	}
	return v, false
}

// mode is how a save wrote a file it emitted whole.
func mode(exists bool) string {
	if exists {
		return "rewritten"
	}
	return "created"
}

// setOf is keys as a set.
func setOf(keys []string) map[string]bool {
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[k] = true
	}
	return set
}

// patchError is a value the page sent that cannot be written: an error to
// show, not a reason to rewrite the file whole.
type patchError struct{ error }

func (s *Server) getSchema(r *http.Request) (any, error) {
	kinds := map[docKind]documentSchema{docLiability: liabilitySchema()}
	for k, v := range documentSchemas {
		kinds[k] = v
	}
	resp := map[string]any{
		"sections":                Sections,
		"features":                features,
		"page_layouts":            layouts(),
		"class_layouts":           classLayouts(),
		"class_features":          classFeatures,
		"class_types":             classTypes,
		"portfolio_layout":        portfolioLayout(),
		"picks":                   picks,
		"product_types":           productTypeList(),
		"reinsurance_products":    reinsuranceProducts(),
		"new_product_types":       pickerProducts(),
		"traditional_life":        traditionalLifeProducts(),
		"kinds":                   kinds,
		"rule_dims":               ruleDims,
		"rule_dim_fields":         ruleDimFields,
		"holding_rule_dims":       holdingRuleDims,
		"holding_rule_dim_fields": holdingRuleDimFields,
		"format_version":          yamlx.FormatVersion,
		"inforce_fields":          projection.FieldNames(),
		"monthly_methods":         monthlyMethods,
		"layouts":                 s.layoutFields(),
		"scenario_choices":        s.scenarioChoices(),
		"strategy_method_keys":    strategyMethodKeys(),
		"unvetted_note":           yamlx.UnvettedNote,
	}
	return resp, nil
}

func (s *Server) getDoc(r *http.Request) (any, error) {
	q := r.URL.Query()
	var resp *docResp
	var err error
	switch {
	case q.Get("all_lines") == "1" && (docKind(q.Get("kind")) == docPortfolio || docKind(q.Get("kind")) == docPortfolioStress):
		resp, err = s.loadAllPortfoliosDoc(q.Get("path"))
	case q.Get("all_lines") == "1":
		resp, err = s.loadAllLinesDoc(q.Get("path"))
	case q.Get("template") == "1":
		resp, err = s.loadTemplateDoc(q.Get("path"))
	default:
		resp, err = s.loadDoc(docKind(q.Get("kind")), q.Get("path"), q.Get("product"))
		// Only offer repair of an override in this file. An invalid
		// ancestor belongs to a different document.
		var target *yamlx.NamedItemError
		if errors.As(err, &target) && isNamedList(target.Key) && filepath.Clean(target.File) == filepath.Clean(q.Get("path")) {
			return nil, conflict(errors.New(namedItemWords(target)))
		}
		if err == nil && resp.Kind != docLiability && resp.Exists && resp.ExtendsPath != "" {
			if raw, ok, rerr := readDoc(s.files(), resp.Path); rerr == nil && ok {
				resp.HeldRules = s.heldRules(resp.Kind, resp.Path, raw)
			}
		}
		if err == nil && resp.Kind == docLiability && resp.Exists {
			if raw, ok, rerr := readDoc(s.files(), resp.Path); rerr == nil && ok {
				first := s.firstOwn(resp.Path, raw)
				own := []string{}
				for _, f := range assumptionFields {
					if childSets(first, f.Key) {
						own = append(own, f.Key)
					}
				}
				resp.First = &firstState{Own: own}
				resp.HeldRules = s.heldRules(resp.Kind, resp.Path, raw)
				resp.HeldItems = s.heldItems(resp.Path, raw)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *Server) saveDoc(r *http.Request) (any, error) {
	req, err := decode[docReq](r)
	if err != nil {
		return nil, err
	}
	req.loads = &tableLoads{max: maxTableLoads}
	return s.saveCounted(req), nil
}

// saveCounted is saveDoc's save, its tables' checks counted in req.loads.
func (s *Server) saveCounted(req docReq) map[string]any {
	out := map[string]any{"ok": false, "saved": false}
	if !req.TablesOnly {
		out = s.save(req)
	}
	if out["saved"] != true {
		s.judgeTables(req)
		// What the page does not say yet: a table refused beside another
		// field, or of a save it stopped; one kept that was not checked.
		refused, stops := s.tableWords(req)
		said, _ := out["errors"].([]string)
		if ls := uiTexts(refused); slices.ContainsFunc(ls, func(l string) bool { return !slices.Contains(said, l) }) {
			out["table_errors"] = uiMessages(refused)
		}
		if stops != nil {
			out["tables_unchecked"] = uiMessages(stops)
		}
	} else {
		s.tablesSaved(req)
	}
	return out
}

// namedTwice is the first name two items of one of the fields' lists of
// named items have, "" for none.
func namedTwice(fields []assumptionField, values map[string]any) string {
	for _, f := range fields {
		if !slices.ContainsFunc(f.Item, func(x assumptionField) bool { return x.Key == "name" }) {
			continue
		}
		seen := map[string]bool{}
		for _, x := range asList(values[f.Key]) {
			m, _ := x.(map[string]any)
			name, _ := m["name"].(string)
			if name = strings.TrimSpace(name); name != "" && seen[name] {
				return name
			}
			seen[name] = true
		}
	}
	return ""
}

// save writes a document ({ok, saved, mode, errors}), as saveDoc answers.
func (s *Server) save(req docReq) map[string]any {
	files := s.files()
	write := files.Write
	saveFailure := func(err error) map[string]any {
		if req.New && !req.Rewrite && (req.Kind == docGenerator || req.Template) && errors.Is(err, fs.ErrExist) {
			// Keep the existing wording on New generator and New template.
			err = fmt.Errorf("%s already exists: choose another name", filepath.Base(req.Path))
		}
		return map[string]any{"ok": false, "saved": false, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}
	}
	if req.New {
		if err := checkDestination(files, req.Path); err != nil {
			return saveFailure(err)
		}
		write = files.WriteNew
	}
	if req.Kind == docRun {
		// A projection's run file is made only by adding a projection
		// (mayWriteRunFile): one that does not exist is not saved.
		if err := s.mayWriteRunFile(req.Path, false); err != nil {
			return map[string]any{"ok": false, "saved": false, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}
		}
	}
	if err := s.wholeTableRefusal(req); err != nil {
		return saveFailure(err)
	}
	updates, err := s.refreshParts(&req)
	if err != nil {
		return saveFailure(err)
	}
	updates = s.settleItems(&req, updates)
	req, dropped := s.leaveOut(req)
	if err := s.dropRefusal(req); err != nil {
		// Nothing written: the page keeps its draft and names the field at
		// the top ("Not saved:"), where a field its choice hides is seen.
		return map[string]any{"ok": false, "saved": false, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}
	}
	if req.Kind == docValuation {
		// Said as the valuation's page says it, before its loader's words
		// (every other kind's list is its loader's to refuse).
		if name := namedTwice(documentSchemas[req.Kind].Fields, req.Values); name != "" {
			return saveFailure(fmt.Errorf(textNameTaken, name))
		}
	}
	text, mode, err := s.emitDoc(req)
	if err != nil {
		if refused := refusedValues(nil, err, nil, nil); refused != nil {
			// A value its field cannot take, found before anything is
			// written: said at its field, the page keeping it.
			return map[string]any{"ok": false, "saved": false, "refused": true, "errors": uiTexts(err), "messages": uiMessages(err)}
		}
		return map[string]any{"ok": false, "saved": false, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}
	}
	// A save must leave a file that loads. The exceptions are a file that
	// did not load before (a product being finished: what it still lacks
	// is listed, not refused), a draft, and a product's file that exists:
	// it is always written, what keeps it from loading is listed, and the
	// product shows as incomplete and is left out of runs. Other documents
	// (portfolios, strategies, scenarios, templates, all-lines files) keep
	// the refusal. None of the exceptions writes a value of the save's
	// that breaks its range (refusedValues).
	var before []byte
	var existed bool
	if !req.New {
		before, existed, err = readDoc(files, req.Path)
		if err != nil {
			return saveFailure(err)
		}
	}
	product := req.Kind == docLiability && !req.Template && !req.AllLines
	if existed && (req.Kind == docEntities || req.Kind == docBlocks || req.Kind == docSegments) {
		// The Structure page's own patch: items added, changed or removed,
		// the rest of the file (comments too) kept byte for byte.
		patched, perr := yamlx.PatchNamedSequence(before, text, string(req.Kind))
		if perr != nil {
			patched, perr = yamlx.PreserveListComments(before, text)
		}
		if perr != nil {
			return map[string]any{"ok": false, "saved": false, "errors": []string{"This file's layout could not be kept for this change: make it on Structure › Mapping, or edit the file as text."}}
		}
		text = patched
	}
	// A number where only a table file loads is never written (K56): the
	// file stays as it was and the page keeps its draft.
	if req.Kind == docLiability {
		if err := flatRateRefusal(before, text); err != nil {
			return map[string]any{"ok": false, "saved": false, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}
		}
	}
	// The file as it was, checked: what the save's own values add to it.
	var was error
	tableBroke := false
	if existed {
		was, tableBroke = s.checkBeforeTables(req)
	}
	strict := !req.Draft && (!existed || (!product && was == nil))
	// A sensitivity's file over a product that loads is never given a
	// schedule with no rate (an emptied rule among rules by policy: Default
	// alone is written as left out, leaveOut): the run would stop on it
	// for every line (K64). The save is refused and the file left byte for
	// byte, the page keeping its draft.
	sensOver := product && existed && s.sensitivityOverride(req.Path)
	if sensOver && !req.Draft && was == nil && len(emptySchedulesLeft(req.Values, setOf(req.Overrides))) > 0 {
		strict = true
	}
	if existed {
		// Back to what it was earlier in this session: as it was then.
		text = s.earlierText(req, before, text)
	}
	// A code mapping the loader refuses whatever the assumption (codes
	// mapped to a table block: a rider's rate, assumptions.CodesFormErrors)
	// is never written, on any liability file, a product's or a
	// sensitivity's: refused before the file is touched, said at its field,
	// the page's draft kept. One the file already held is not the save's.
	if req.Kind == docLiability {
		if err := addedCodesForms(before, text); err != nil {
			return saveFailure(err)
		}
	}
	// The sensitivities over a product that change its lists' items by name
	// follow a rename or removal this save makes (list_renames.go).
	var followers []listFollower
	if product && existed && !req.Draft && !sensOver {
		followers = s.listFollowers(req.Path)
	}
	// A rule left with no value where the file needs one is refused before
	// the file is written, on a file that loads (blankrules.go): the file
	// kept as it was, the page keeping the rules to finish.
	if product && existed && was == nil && !req.Draft {
		if refused := s.checkBlankRules(req, text); refused != nil {
			return map[string]any{"ok": false, "saved": false, "refused": true, "errors": uiTexts(refused), "messages": uiMessages(refused)}
		}
	}
	// Standard loans left with no collateral rate by this save: refused
	// before anything is written, at the field (loancollateral.go).
	var prior []byte
	if existed {
		prior = before
	}
	if product && !req.Draft {
		if cerr := collateralRefusal(req.Path, req.Product, prior, []byte(text), s.sensitivityOverride(req.Path)); cerr != nil {
			return map[string]any{"ok": false, "saved": false, "refused": true, "errors": uiTexts(cerr), "messages": uiMessages(cerr)}
		}
	}
	// A sensitivity's file that loads is never given dividends mixing two
	// methods, nor dividends its line's participating records cannot run
	// (ACT-158): the text is checked before anything is written, the file
	// left byte for byte and the page keeping its draft.
	if sensOver && was == nil && !req.Draft && dividendsChanged(before, text) {
		if checked, derr := s.checkText(req.Path, text, func(tmp string) error { return s.liabilityCheck(req, tmp) }); checked && dividendsRefusal(derr) && !s.baseRefusesDividends(req) {
			return map[string]any{"ok": false, "saved": false, "errors": uiTexts(derr), "messages": uiMessages(derr)}
		}
	}
	if err := write(req.Path, text); err != nil {
		return saveFailure(err)
	}
	s.wrote(req.Path, text)
	err = s.saveCheck(req)
	// Codes the loader refuses for the assumption's type (a mapping of one
	// number to each code on a table block, which the text alone does not
	// show) are put back the same way: never left on disk.
	if refused := refusedCodesForms(was, err); refused != nil {
		err, strict = refused, true
	}
	// A list or block saved with text where a number goes is put back too
	// (heldtext.go), also when the file held the text before.
	if existed && req.Kind == docLiability && !req.Draft {
		if refused := refusedText(before, text, was, err); refused != nil {
			err, strict = refused, true
		}
	}
	var tableStops error // what kept a table this save wrote from being checked
	// A table this save wrote over that keeps the document from loading is
	// refused with it, a product's as well: the page takes it back.
	// So is a table it wrote that the document now names, when the loader's
	// error names it.
	// So is one refused on its own account, beside or behind an error the
	// document already had: what is said is then the table's.
	if err != nil && !req.Draft {
		if tableBroke || s.newTableRefused(req, was, err) {
			strict = true
		} else if own, stops := s.ownTableErrors(req); own != nil {
			err, strict = own, true
		} else {
			tableStops = stops
		}
	}
	// A value the save set that breaks its range is never written, on any
	// file (IV1f): it is said at its field, the file left as it was.
	rangeOnly := false
	if refused := refusedValues(was, err, parsedDoc(before), parsedDoc(text)); refused != nil && !strict {
		err = refused
		strict, rangeOnly = true, true
	}
	// An every-product file whose crediting would newly stop a product's run
	// is put back; what else stops one is said on a file that is kept.
	var wontRun []error
	var unchecked error
	if err == nil {
		var stops []error
		if stops, wontRun, unchecked = s.everyProductStops(req, before); stops != nil {
			err, strict = errors.Join(stops...), true
		}
	}
	// A blank is never a reason to refuse a save: it loads as none. A file
	// the loader refuses for another reason is put back.
	if err != nil && strict {
		// Put the file back as it was (or remove the new one), and say why.
		var rerr error
		if existed {
			rerr = s.files().Write(req.Path, before)
			s.wrote(req.Path, before)
		} else {
			rerr = s.files().Remove(req.Path)
		}
		out := map[string]any{"ok": false, "saved": false, "errors": uiTexts(errors.Join(err, rerr)), "messages": uiMessages(errors.Join(err, rerr))}
		if rangeOnly && rerr == nil {
			// Only values outside their range: the page keeps its draft
			// and says the range at each field, quietly.
			out["refused"] = true
		}
		return out
	}
	followed, ferr := s.followItemNames(followers)
	err = errors.Join(err, ferr)
	out := map[string]any{"ok": err == nil, "saved": true, "mode": mode, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}
	if wontRun != nil {
		out["wont_run"] = uiMessages(errors.Join(wontRun...))
	} else if unchecked != nil {
		out["unchecked"] = projectionMessages(unchecked)
	}
	if tableStops != nil {
		out["tables_unchecked"] = uiMessages(tableStops)
	}
	if len(followed) > 0 {
		out["followed"] = followed
	}
	if len(updates) > 0 {
		out["base_updates"] = updates
	}
	if sensOver {
		if held := s.heldItems(req.Path, text); held != nil {
			out["held_items"] = held
		}
	}
	if left := leftToBase(req, text); len(left) > 0 {
		out["to_base"] = left
	}
	if len(dropped) > 0 {
		out["dropped"] = dropped
	}
	if req.Kind == docLiability && req.AllLines {
		out["merged_parts"], out["whole_parts"] = s.mergedParts(req.Path, text), wholeParts(text)
	}
	if req.Kind == docLiability && !req.New {
		if users := s.assumptionsUsers(req.Path); len(users) > 1 {
			out["shared_with"] = users
		}
	}
	return out
}

// assumptionsUsers are the open model's products whose assumptions file is
// the file at path, by its name or through a symbolic link (the same file
// once links are followed), in the model's order: a save of a shared file
// changes it for each of them (owner, group 171), and the page says so.
func (s *Server) assumptionsUsers(path string) []string {
	proj := s.modelPath()
	if proj == "" {
		return nil
	}
	want, err := resolvedPath(path)
	if err != nil {
		return nil
	}
	lines, err := projectionLines(proj)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range lines {
		if l.Assumptions == "" {
			continue
		}
		if p, err := resolvedPath(resolve(filepath.Dir(proj), l.Assumptions)); err == nil && p == want {
			out = append(out, l.Name)
		}
	}
	return out
}

// addedCodesForms are the code mappings in after, the text a save would
// write, that map codes to a mapping or a list (assumptions.CodesFormErrors)
// and that before, the file as it is (nil: a new file), did not hold:
// ones the save adds. nil when there are none.
func addedCodesForms(before, after []byte) error {
	had := map[string]int{}
	for _, e := range codesFormsIn(assumptions.CodesFormErrors(before)) {
		had[e.Key]++
	}
	var out []error
	for _, e := range codesFormsIn(assumptions.CodesFormErrors(after)) {
		if had[e.Key] > 0 {
			had[e.Key]--
			continue
		}
		out = append(out, e)
	}
	return errors.Join(out...)
}

// refusedCodesForms are the loader's refusals of codes for an
// assumption's type (assumptions.CodesFormRule) in after, the check of a
// file a save wrote, that before, the check of the file as it was, did not
// have, each as the loader says it; nil when there are none. They are
// found by their words: over a base the decode keeps an error's text, not
// its type.
func refusedCodesForms(before, after error) error {
	of := func(err error) []string {
		var out []string
		for _, m := range splitErr(err) {
			for _, l := range strings.Split(m, "\n") {
				if strings.Contains(l, assumptions.CodesFormRule) {
					out = append(out, strings.TrimSpace(l))
				}
			}
		}
		return out
	}
	had := map[string]int{}
	for _, m := range of(before) {
		had[m]++
	}
	var out []error
	for _, m := range of(after) {
		if had[m] > 0 {
			had[m]--
			continue
		}
		out = append(out, errors.New(m))
	}
	return errors.Join(out...)
}

// codesFormsIn are the CodesFormErrors in err (a join, a wrap, a tree of
// them), each once, in order.
func codesFormsIn(err error) []*assumptions.CodesFormError {
	if err == nil {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []*assumptions.CodesFormError
		for _, e := range j.Unwrap() {
			out = append(out, codesFormsIn(e)...)
		}
		return out
	}
	for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
		if _, ok := e.(interface{ Unwrap() []error }); ok {
			return codesFormsIn(e)
		}
	}
	var cf *assumptions.CodesFormError
	if errors.As(err, &cf) {
		return []*assumptions.CodesFormError{cf}
	}
	return nil
}

// saveCheck loads a saved document with its kind's loader, the way a run
// would: a liability file on the run's projection's scenario files (when
// it names any), and checked against its product when the page names one.
func (s *Server) saveCheck(req docReq) error {
	switch {
	case req.AllLines && (req.Kind == docPortfolio || req.Kind == docPortfolioStress):
		return s.checkAllPortfolios(req.Path)
	case req.AllLines:
		return runner.CheckAllLinesFile(req.Path)
	case req.Template:
		return checkTemplate(req.Path)
	case req.Kind != docLiability:
		return s.checkInRunAs(req.Kind, req.inModel(), req.Path)
	}
	return s.liabilityCheck(req, req.Path)
}

// liabilityCheck is saveCheck of a liability file, the save's, read at
// path (the file itself, or the text a save would write: checkBlankRules).
func (s *Server) liabilityCheck(req docReq, path string) error {
	opts := s.runLiabilityOptions()
	opts.Blocks = projection.ProductBlocks(req.Product) // a product block left out loads blank
	b, err := assumptions.LoadBasisWith(path, opts)
	if err == nil && req.Product != "" {
		err = projection.CheckBasis(req.Product, b)
	}
	if err == nil && req.Line != "" { // a guarantee's end read per policy, on the line's records, as the run reads them
		err = s.guaranteeEnds(req.Line, guaranteesOf(b)).err
	}
	if err == nil && req.Line != "" && (req.parCheck || s.sensitivityOverride(req.inModel())) { // a sensitivity's dividends against the line's participating records
		if perr := s.parRecords(req.Line, req.Product, b); perr != nil && (req.parCheck || !s.baseRefusesDividends(req)) {
			err = perr // not a sensitivity's when its base has it too (inherited)
		}
	}
	return err
}

func (s *Server) previewDoc(r *http.Request) (any, error) {
	req, err := decode[docReq](r)
	if err != nil {
		return nil, err
	}
	if req.Check { // only the file's check, before its save writes a table
		return map[string]any{"yaml": "", "errors": []string{}, "before": s.checkFirst(req)}, nil
	}
	if _, err := s.refreshParts(&req); err != nil {
		return map[string]any{"yaml": "", "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}, nil
	}
	req, _ = s.leaveOut(req)
	text, mode, err := s.emitDoc(req)
	if err != nil {
		return map[string]any{"yaml": "", "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}, nil
	}
	return map[string]any{"yaml": string(text), "mode": mode, "errors": []string{}}, nil
}

// ruleDimFields are the in-force fields a varies-by rule's conditions read,
// by condition, with the condition's name on the page: the loader's keys
// and fields (assumptions.BuiltinRuleKeys, BuiltinRuleFields), named by
// ruleDimNames.
var ruleDimFields = func() map[string]map[string]string {
	keys, fields := assumptions.BuiltinRuleKeys(), assumptions.BuiltinRuleFields()
	out := make(map[string]map[string]string, len(keys))
	for i, k := range keys {
		out[k] = map[string]string{"field": fields[i], "name": ruleDimNames[k]}
	}
	return out
}()

// ruleDimNames are the policy conditions' names on the page, by rule key.
var ruleDimNames = map[string]string{
	"sex":       "Sex",
	"issue_age": "Issue age",
	"plan":      "Plan",
	"uw_class":  "Underwriting class",
	"smoker":    "Smoker status",
	"cohort":    "Cohort",
}

// holdingRuleDimFields are a holding rule's conditions with their names on
// the page (ruleDimFields' counterpart; the holdings' own fields).
var holdingRuleDimFields = map[string]map[string]string{
	"kind":               {"field": "kind", "name": "Kind"},
	"rating":             {"field": "rating", "name": "Rating"},
	"sector":             {"field": "asset_class", "name": "Sector"},
	"portfolio":          {"field": "portfolio", "name": "Portfolio"},
	"statement_schedule": {"field": "statement_schedule", "name": "Statement schedule"},
}

// layoutFields lists, for each in-force layout next to the projection, the
// catalog fields it maps.
func (s *Server) layoutFields() map[string][]string {
	out := map[string][]string{}
	p := s.modelPath()
	if p == "" {
		return out
	}
	for _, path := range layoutsIn(filepath.Dir(p)) {
		if l, err := s.parsed.layout(path); err == nil {
			out[path] = l.FieldNames()
		}
	}
	return out
}

// scenarioChoices are the current projection's interest rate tenors and
// index columns, for the rate source and strategy index dropdowns, read
// through its chain: the sets' files and names (setName), and the
// scenarios it runs (run: the run file's scenarios, else the chain's
// scenarios.run, else 1; run_own when the run file sets them).
func (s *Server) scenarioChoices() map[string]any {
	out := map[string]any{"tenors": []string{}, "indices": []string{}, "interest_set": "", "index_set": "", "run": "1", "run_own": false}
	p := s.runProjectionPath()
	if p == "" {
		return out
	}
	runOwn := false
	if rf, err := loadRunFileOrDefault(s.prefs.RunFile); err == nil && rf.Scenarios != "" {
		out["run"], out["run_own"], runOwn = rf.Scenarios, true, true
	}
	set, err := projection.LoadSettings(p)
	if err != nil {
		// Each message once: the page puts one naming a set under its row,
		// the rest in the card's box (EM_1).
		out["error"], out["messages"] = uiErr(err), uiMessagesOrEmpty(err)
		return out
	}
	if set.ScenarioRun != "" && !runOwn {
		out["run"] = set.ScenarioRun
	}
	tenors, indices := []string{}, []string{}
	if r := set.InterestRates; r != nil {
		for _, t := range r.Tenors {
			tenors = append(tenors, t.Label)
		}
		out["interest_file"], out["interest_count"], out["interest_set"] = r.LayoutFile, len(r.Scenarios), setName(r.LayoutFile)
	}
	if l := set.IndexLevels; l != nil {
		indices = slices.Clone(l.Indices)
		out["index_file"], out["index_count"], out["index_set"] = l.LayoutFile, len(l.Scenarios), setName(l.LayoutFile)
	}
	out["tenors"], out["indices"] = tenors, indices
	return out
}

// classUsers sets an asset class file's ExtendedBy: the model's classes
// reading it, sharing it or extending it (extendsUsers; the class page
// leaves itself out).
func (s *Server) classUsers(kind docKind, path string, resp *docResp) {
	if kind != docAssetClass {
		return
	}
	if model := s.modelPath(); model != "" {
		resp.ExtendedBy, _ = extendsUsers(&s.parsed, model, path, "")
	}
}
