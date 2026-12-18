package gui

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// sbaRuleKeys are the keys the SBA asset rules accept, from the loader's
// own shape (assets.OverlayFileShape): its leaves, a map, a list or a value
// with its own reader (the strategy, a cash rate) one key each.
func sbaRuleKeys() []string {
	var out []string
	unmarshaler := reflect.TypeOf((*interface{ UnmarshalYAML(func(any) error) error })(nil)).Elem()
	var walk func(string, reflect.Type)
	walk = func(p string, ty reflect.Type) {
		for ty.Kind() == reflect.Pointer {
			ty = ty.Elem()
		}
		if ty.Kind() != reflect.Struct || reflect.PointerTo(ty).Implements(unmarshaler) {
			out = append(out, p)
			return
		}
		for i := 0; i < ty.NumField(); i++ {
			f := ty.Field(i)
			tag := strings.Split(f.Tag.Get("yaml"), ",")[0]
			if tag == "" || tag == "-" {
				if f.Anonymous {
					walk(p, f.Type)
				}
				continue
			}
			if p != "" {
				tag = p + "." + tag
			}
			walk(tag, f.Type)
		}
	}
	walk("", reflect.TypeOf(assets.OverlayFileShape()))
	return out
}

// blockKeys are the keys the valuation file accepts under its own block
// for the basis (us_stat: for US statutory), from the loader's own shape
// (reporting.ValuationFileShape, usStatFile): its leaves by dotted path, a
// list of items walked into (each item's keys), a map or a value with its
// own reader one key each; none for a basis with no block.
func blockKeys(regime string) []string {
	var out []string
	unmarshaler := reflect.TypeOf((*interface{ UnmarshalYAML(func(any) error) error })(nil)).Elem()
	var walk func(string, reflect.Type)
	walk = func(p string, ty reflect.Type) {
		for ty.Kind() == reflect.Pointer || ty.Kind() == reflect.Slice && ty.Elem().Kind() == reflect.Struct {
			ty = ty.Elem()
		}
		if ty.Kind() != reflect.Struct || reflect.PointerTo(ty).Implements(unmarshaler) {
			out = append(out, p)
			return
		}
		for i := 0; i < ty.NumField(); i++ {
			f := ty.Field(i)
			tag := strings.Split(f.Tag.Get("yaml"), ",")[0]
			if tag == "" || tag == "-" {
				continue
			}
			walk(p+"."+tag, f.Type)
		}
	}
	top := reflect.TypeOf(reporting.ValuationFileShape())
	for i := 0; i < top.NumField(); i++ {
		if f := top.Field(i); strings.Split(f.Tag.Get("yaml"), ",")[0] == regime {
			walk(regime, f.Type)
		}
	}
	return out
}

// marketSets are the scenario sets a basis's run steps read from the
// close's market file (scenarios: <market step>.<set>), its nested plans'
// too; a set built from a curve (forward.setting.<curve>) is not one.
func marketSets(p *plan.Plan) []string {
	var out []string
	var walk func(*plan.Plan)
	walk = func(p *plan.Plan) {
		if p == nil {
			return
		}
		for _, s := range p.Steps {
			if s.Run != nil {
				if _, set, ok := strings.Cut(s.Run.Scenarios, "."); ok && !strings.Contains(set, ".") && !slices.Contains(out, set) {
					out = append(out, set)
				}
			}
			if s.Nested != nil {
				walk(s.Nested.Loaded)
			}
		}
	}
	walk(p)
	return out
}

// underKey: a row's key places a key the loader accepts (the key itself,
// a row over a struct of keys, or a row for one entry of a map).
func underKey(row, key string) bool {
	return row == key || strings.HasPrefix(key, row+".") || strings.HasPrefix(row, key+".")
}

// Every input of each built-in basis (regimes.Names) has a
// row on the valuation's page, or is on the short list of inputs
// deliberately not shown with its reason: each setting the basis declares,
// each key the SBA asset rules accept (EBS), each key the valuation file
// accepts under the basis's own block (us_stat:), each scenario set the
// run steps read from the close and the curve a key names there, and each
// table an asset rules file can name (US statutory's tables of the close).
// A dated VM-20 option market's risk-free row also expands its named indices.
// No row or list entry names an input that no longer exists; a row's kind
// agrees with the declaration (per block, per entity, per close; a
// choice's values; a list setting's values).
func TestValuationInputsPlaced(t *testing.T) {
	for _, basis := range regimes.Names() {
		t.Run(basis, func(t *testing.T) { valuationInputsPlaced(t, basis) })
	}
}

func valuationInputsPlaced(t *testing.T, basis string) {
	ps, err := compile.LoadPlans(reporting.Setup{Bases: []string{basis}}, compile.StoreBuiltins(t.TempDir()))
	if err != nil || len(ps) != 1 {
		t.Fatalf("the built-in basis: %v", err)
	}
	p := ps[0]
	homeless := valuationHomeless[p.Regime]
	exists := map[string]bool{"close:market": true}
	rows := map[string]valuationHome{}
	for _, h := range valuationHomesFor(p.Regime) {
		id := homeID(h)
		if _, twice := rows[id]; twice {
			t.Errorf("%s has two rows", id)
		}
		rows[id] = h
		if h.Section == "" || h.Group == "" || h.Kind == "" || h.Label == "" && h.Kind != vkLine {
			t.Errorf("%s: a row needs a section, group, label and kind", id)
		}
		if !h.ReadOnly && h.Kind != vkEntities && h.Blank == "" && !h.BlankDefault {
			t.Errorf("%s: no blank meaning", id)
		}
		if !slices.ContainsFunc(valuationSectionInfo, func(s struct{ ID, Title string }) bool { return s.ID == h.Section }) || h.Section == vsecResults {
			t.Errorf("%s: section %q is not an input section", id, h.Section)
		}
		if h.Sub != "" && !slices.ContainsFunc(valuationSubsFor(p.Regime), func(s valuationSub) bool { return s.ID == h.Sub && s.Section == h.Section }) {
			t.Errorf("%s: on subpage %q, which %s has not", id, h.Sub, h.Section)
		}
		if h.GroupPer != "" && h.GroupPer != "entity" {
			t.Errorf("%s: a group drawn per %q", id, h.GroupPer)
		}
	}
	for _, d := range p.Settings {
		id := vinSetting + ":" + d.Name
		exists[id] = true
		var placed []valuationHome
		for _, h := range rows {
			if h.In == vinSetting && h.Key == d.Name {
				placed = append(placed, h)
			}
		}
		if len(placed) == 0 {
			if homeless[id] == "" {
				t.Errorf("setting %s has no row and is not on the list of inputs not shown", d.Name)
			}
			continue
		}
		if homeless[id] != "" {
			t.Errorf("setting %s has a row and is on the list of inputs not shown", d.Name)
		}
		for _, h := range placed {
			if h.Per != d.Per || h.PerClose != d.PerClose {
				t.Errorf("setting %s: row per %q per close %v, declared per %q per close %v", d.Name, h.Per, h.PerClose, d.Per, d.PerClose)
			}
			if h.Item != "" {
				// One value of a list setting a row: a value it takes.
				exists[homeID(h)] = d.Kind == "list" && slices.Contains(d.Values, h.Item)
				continue
			}
			// A blank's meaning agrees with the basis's declared default:
			// read from it (BlankDefault), or written starting with its value.
			if h.BlankDefault && d.Default == nil {
				t.Errorf("setting %s: its blank is the basis's default, which declares none", d.Name)
			}
			if d.Default != nil && !h.BlankDefault && !strings.HasPrefix(h.Blank, fmt.Sprint(d.Default)) {
				t.Errorf("setting %s: blank %q, the basis's default is %v", d.Name, h.Blank, d.Default)
			}
			if d.Kind == "choice" {
				var values []string
				for _, o := range h.Options {
					values = append(values, o.Value)
				}
				if !slices.Equal(values, d.Values) {
					t.Errorf("setting %s: the row offers %v, the basis declares %v", d.Name, values, d.Values)
				}
			}
		}
		// A list setting placed a value a row: each of its values has one.
		if placed[0].Item != "" {
			for _, v := range d.Values {
				if _, ok := rows[id+"="+v]; !ok {
					t.Errorf("setting %s: value %s has no row", d.Name, v)
				}
			}
		}
	}
	if basisReadsRules(p.Regime) {
		// A yes or no the basis's own rules give is the row's blank, in
		// words; a row of a block the engine replaces whole is saved with
		// its block (ruleBlockOf).
		baseRaw, err := os.ReadFile(filepath.Join(p.Dir, "overlays", "sba.base.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		var baseDoc map[string]any
		if err := yamlx.Decode(baseRaw, &baseDoc); err != nil {
			t.Fatal(err)
		}
		for id, h := range rows {
			if h.In != vinRules {
				continue
			}
			if strings.HasPrefix(h.Key, "replace.defaults.") || strings.HasPrefix(h.Key, "replace.spreads.") {
				if ruleBlockOf(h.Key) == "" {
					t.Errorf("%s: of a block replaced whole, saved alone", id)
				}
			}
			if b, ok := lookupPath(baseDoc, h.Key).(bool); ok && h.Blank != map[bool]string{true: "yes", false: "no"}[b] {
				t.Errorf("%s: blank %q, the basis's own rules give %v", id, h.Blank, b)
			}
		}
		for _, k := range sbaRuleKeys() {
			id := vinRules + ":" + k
			exists[id] = true
			_, placed := rows[id]
			if placed == (homeless[id] != "") {
				t.Errorf("SBA asset rule %s: placed %v, on the list of inputs not shown %v (exactly one)", k, placed, homeless[id] != "")
			}
		}
	}
	// The keys under the valuation file's own block for the basis
	// (UP1a): each placed (a row at the key, over it, or at one entry of
	// it) or not shown, exactly one.
	keys := blockKeys(p.Regime)
	for _, k := range keys {
		id := vinBlock + ":" + k
		placed := false
		for _, h := range rows {
			if h.In == vinBlock && underKey(h.Key, k) {
				placed = true
			}
		}
		if placed == (homeless[id] != "") {
			t.Errorf("valuation file key %s: placed %v, on the list of inputs not shown %v (exactly one)", k, placed, homeless[id] != "")
		}
		exists[id] = homeless[id] != ""
	}
	// The scenario sets the run steps read from the close's market file,
	// each placed or not shown; the tables an asset rules file can name,
	// for a basis whose tables are the close's.
	for _, set := range marketSets(p) {
		id := vinMarket + ":shock_sets." + set
		exists[id] = true
		if _, placed := rows[id]; placed == (homeless[id] != "") {
			t.Errorf("scenario set %s: placed %v, on the list of inputs not shown %v (exactly one)", set, placed, homeless[id] != "")
		}
	}
	closeTables := slices.ContainsFunc(valuationHomesFor(p.Regime), func(h valuationHome) bool { return h.In == vinCloseTable })
	for _, k := range assets.OverlayPathKeys {
		id := vinCloseTable + ":" + k
		exists[id] = true
		if _, placed := rows[id]; closeTables && placed == (homeless[id] != "") {
			t.Errorf("a table of the close, %s: placed %v, on the list of inputs not shown %v (exactly one)", k, placed, homeless[id] != "")
		}
	}
	// VM-20's typed close option market has one common rate. The same
	// placement expands the names of the indices in the close's scope.
	if p.Regime == "us_stat" && slices.Contains(reporting.CloseChapterKeys, reporting.CloseOptionPricingKey) {
		field, found := reflect.TypeOf(reporting.OptionPricing{}).FieldByName("RiskFree")
		key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if !found || key == "" {
			t.Fatal("the close option market has no declared risk-free rate")
		}
		id := vinCloseOption + ":" + key
		h, placed := rows[id]
		if !placed || h.Kind != vkRate || h.Expand == nil {
			t.Errorf("the close option market needs a common rate row and named index expansion")
		}
		exists[id] = true
	}
	for id, h := range rows {
		switch h.In {
		case vinBlock:
			exists[id] = slices.ContainsFunc(keys, func(k string) bool { return underKey(h.Key, k) })
		case vinMarket:
			// A close's curve by the name a key of the valuation's file
			// gives it.
			if h.NamedBy != "" {
				exists[id] = slices.Contains(keys, h.NamedBy) && homeless[vinBlock+":"+h.NamedBy] != ""
			}
		case vinComputed, vinText:
			exists[id] = h.ReadOnly // no input: shown, never set
		}
		if h.Plain && h.In == vinSetting && h.Item == "" {
			t.Errorf("%s: a plain row of a setting the page already saves", id)
		}
	}
	for _, k := range []string{"entities", "horizon_years"} {
		if _, err := patchSetupText([]byte("format_version: 1\n"), map[string]any{k: nil}); err != nil {
			t.Errorf("valuation file key %s: %v", k, err)
		}
		exists[vinFile+":"+k] = true
	}
	exists[vinClose+":date"] = true
	// The valuation's index scenario set (owner, 2026-12-13), every basis's.
	exists[vinClose+":"+reporting.IndexScenariosKey] = true
	// (IP2c) A close's imported opening balances (period.SetOpening), any
	// basis's close's.
	exists[vinCloseInput+":"+period.RoleOpening] = true
	// (IP2c) A close's actuals file (IF1c), for a basis with a step reading
	// the snapshot source actuals: placed or not shown, exactly one.
	if slices.ContainsFunc(p.Steps, func(st plan.Step) bool { return st.Snapshot != nil && st.Snapshot.Source == compile.ActualsRole }) {
		id := vinClose + ":" + reporting.ActualsKey
		exists[id] = true
		if _, placed := rows[id]; placed == (homeless[id] != "") {
			t.Errorf("the close's actuals file: placed %v, on the list of inputs not shown %v (exactly one)", placed, homeless[id] != "")
		}
	}
	// The nine scenarios' source and file (VP2d): the shock set the basis's
	// market step runs on, a scenario file given in its place (EF1c).
	if (&valuationCtx{plan: p}).scenarioSetName() != "" {
		exists[vinClose+":scenarios"], exists[vinClose+":scenario_file"] = true, true
	}
	// A pointer shows an input placed elsewhere, read only (a setting by
	// its name, any other input by "<in>:<key>").
	for id, h := range rows {
		if h.In == vinSee {
			target := h.Key
			if !strings.Contains(target, ":") {
				target = vinSetting + ":" + target
			}
			_, placed := rows[target]
			exists[id] = placed && h.ReadOnly
		}
	}
	for id := range rows {
		if !exists[id] {
			t.Errorf("a row names %s, which is no input of a valuation", id)
		}
	}
	for id := range homeless {
		if !exists[id] {
			t.Errorf("the list of inputs not shown names %s, which is no input of a valuation", id)
		}
	}
}

// valuationServer is a server on a copy of the EBS fixture; two lays the
// two-valuation fixture (testdata/reporting/ebs_two) over it, with the
// model listing its valuations life and re.
func valuationServer(t *testing.T, two bool) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, dir := range []string{"regimes", "testdata/reporting/ebs", "tables"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repo, dir))); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata/reporting/ebs")
	if two {
		if err := os.CopyFS(dir+".two", os.DirFS(filepath.Join(repo, "testdata/reporting/ebs_two"))); err != nil {
			t.Fatal(err)
		}
		_ = filepath.WalkDir(dir+".two", func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(dir+".two", path)
			raw, _ := os.ReadFile(path)
			_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
			return os.WriteFile(filepath.Join(dir, rel), raw, 0o644)
		})
		model := filepath.Join(dir, "projection.yaml")
		raw, _ := os.ReadFile(model)
		next := strings.Replace(string(raw), "valuations: [{name: ebs, file: reporting/setup.yaml}]", "valuations: [{name: life, file: reporting/life.yaml}, {name: re, file: reporting/re.yaml}]", 1)
		if next == string(raw) {
			t.Fatal("the fixture's valuations line moved")
		}
		if err := os.WriteFile(model, []byte(next), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: testdata/reporting/ebs/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s, dir
}

// rowOf is the page's row for input, nil for none (a subpage's too).
func valuationRowOf(page map[string]any, input string) map[string]any {
	for _, sec := range page["sections"].([]any) {
		groups := sec.(map[string]any)["groups"].([]any)
		subs, _ := sec.(map[string]any)["subs"].([]any)
		for _, sub := range subs {
			groups = append(groups, sub.(map[string]any)["groups"].([]any)...)
		}
		for _, g := range groups {
			for _, r := range g.(map[string]any)["rows"].([]any) {
				if row := r.(map[string]any); row["input"] == input {
					return row
				}
			}
		}
	}
	return nil
}

func valuationMemberValue(row map[string]any, name string) any {
	for _, m := range row["members"].([]any) {
		if mm := m.(map[string]any); mm["name"] == name {
			return mm["value"]
		}
	}
	return "absent"
}

// The EBS fixture's valuation: the eight sections in D3's order, the
// current close's date on its per-close group, the basis's note, values
// read from the valuation's file, its SBA asset rules and the close's
// entry; an unknown name is not found.
func TestValuationPageSections(t *testing.T) {
	s, _ := valuationServer(t, false)
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	var ids, groups []string
	for _, sec := range page["sections"].([]any) {
		ids = append(ids, sec.(map[string]any)["id"].(string))
		for _, g := range sec.(map[string]any)["groups"].([]any) {
			groups = append(groups, g.(map[string]any)["heading"].(string))
		}
	}
	if want := []string{"results", "change", "covered", "methodology", "liabilities", "assets", "reinvestment", "scenarios", "capital"}; !slices.Equal(ids, want) {
		t.Fatalf("sections %v, want %v", ids, want)
	}
	if page["date"] != "2026-01-31" || !slices.Contains(groups, "Modified ECR at 2026-01-31") {
		t.Fatalf("the close's date: %v, groups %v", page["date"], groups)
	}
	if !strings.HasPrefix(page["note"].(string), yamlx.UnvettedNote) || page["subtitle"] != "Bermuda EBS valuation · close 2026-01-31" {
		t.Fatalf("note %q subtitle %q", page["note"], page["subtitle"])
	}
	if page["first"] != "covered" || page["has_run"] != false {
		t.Fatalf("a valuation with no run opens on Covered business: %v", page["first"])
	}
	if v := valuationRowOf(page, "setting:coc_rate")["value"]; v != 0.06 {
		t.Fatalf("cost of capital rate %v", v)
	}
	if v := valuationMemberValue(valuationRowOf(page, "setting:ecr"), "reinsurer_a"); v != 5000.0 {
		t.Fatalf("modified ECR %v", v)
	}
	if v := valuationMemberValue(valuationRowOf(page, "setting:bel_method"), "deal_7"); v != "sba" {
		t.Fatalf("deal_7's method %v", v)
	}
	if v := valuationRowOf(page, "rules:replace.transaction_costs_bps")["value"]; v != 1.0 {
		t.Fatalf("transaction costs %v", v)
	}
	// A blank's meaning read from the basis's own default and the engine's.
	shock := valuationRowOf(page, "setting:lapse_shock_up")["members"].([]any)
	if b := shock[len(shock)-1].(map[string]any)["blank"]; b != "0.40" {
		t.Fatalf("the increase shock's blank reads %v", b)
	}
	if b := valuationRowOf(page, "file:horizon_years")["blank"]; b != "50 years" {
		t.Fatalf("the horizon's blank reads %v", b)
	}
	if valuationRowOf(page, "setting:sba_asset_rules") != nil {
		t.Fatal("the SBA asset rules file is shown")
	}
	if r := s.call("GET", "/api/valuation?name=nope", nil); r.Code != http.StatusNotFound {
		t.Fatalf("an unknown valuation: %d %s", r.Code, r.Body)
	}
}

// A save of one setting, one asset rule and one per-close value lands in
// the three files P2 names: the valuation's file, its SBA asset rules file
// and the current close's entry.
func TestValuationSaveLandsInItsFiles(t *testing.T) {
	s, dir := valuationServer(t, false)
	rulesPath := filepath.Join(dir, "reporting", "sba_asset_rules.yaml")
	page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{
		"values":  map[string]any{"setting:coc_rate": "0.07", "rules:replace.transaction_costs_bps": 5},
		"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": 6000}},
	})
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "setup.yaml"), "ebs")
	if err != nil {
		t.Fatal(err)
	}
	if v := setup.Settings[setup.Regime]["coc_rate"]; v != 0.07 {
		t.Fatalf("cost of capital rate saved as %v", v)
	}
	ecr, _ := setup.AtClose["2026-01-31"]["ecr"].(map[string]any)
	if ent, _ := ecr["entities"].(map[string]any); ent["reinsurer_a"] != uint64(6000) && ent["reinsurer_a"] != 6000 && ent["reinsurer_a"] != 6000.0 {
		t.Fatalf("modified ECR at the close: %#v", setup.AtClose)
	}
	raw, _ := os.ReadFile(rulesPath)
	if !strings.Contains(string(raw), "transaction_costs_bps: 5") || !strings.Contains(string(raw), "Filled synthetic TEST FIXTURE") {
		t.Fatalf("the asset rules file:\n%s", raw)
	}
	if v := valuationRowOf(page, "setting:coc_rate")["value"]; v != 0.07 {
		t.Fatalf("the answer reads %v", v)
	}
	text, _ := os.ReadFile(filepath.Join(dir, "reporting", "setup.yaml"))
	if !strings.Contains(string(text), "# Synthetic capital inputs, not regulatory assumptions.") {
		t.Fatalf("comments lost:\n%s", text)
	}
}

// Two valuations: each page reads its own values; saving one leaves the
// other's files byte-identical; the first asset rule saved on a valuation
// with none writes the file beside its file and names it.
func TestValuationTwoValuations(t *testing.T) {
	s, dir := valuationServer(t, true)
	life := reportingOK(t, s, "GET", "/api/valuation?name=life", nil)
	re := reportingOK(t, s, "GET", "/api/valuation?name=re", nil)
	if valuationMemberValue(valuationRowOf(life, "setting:ecr"), "company_b") != 3000.0 || valuationMemberValue(valuationRowOf(re, "setting:ecr"), "reinsurer_a") != 5000.0 {
		t.Fatalf("each valuation's own ECR: %v %v", valuationRowOf(life, "setting:ecr"), valuationRowOf(re, "setting:ecr"))
	}
	files := func() map[string][]byte {
		out := map[string][]byte{}
		_ = filepath.WalkDir(filepath.Join(dir, "reporting"), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				out[p], _ = os.ReadFile(p)
			}
			return nil
		})
		return out
	}
	before := files()
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"setting:coc_rate": 0.05, "rules:replace.investment_expense": 0.001}})
	after := files()
	reFile := filepath.Join(dir, "reporting", "re.yaml")
	reRules := filepath.Join(dir, "reporting", "sba_asset_rules.yaml")
	for _, p := range []string{reFile, reRules} {
		if !bytes.Equal(before[p], after[p]) {
			t.Errorf("saving life changed %s", filepath.Base(p))
		}
	}
	created := filepath.Join(dir, "reporting", "life_sba_asset_rules.yaml")
	if _, had := before[created]; had {
		t.Fatal("the fixture already has life's rules file")
	}
	if !strings.Contains(string(after[created]), "investment_expense: 0.001") {
		t.Fatalf("life's rules file:\n%s", after[created])
	}
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "life.yaml"), "life")
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := setup.Settings[setup.Regime][sbaAssetRulesSetting].(string); p != created && filepath.Join(filepath.Dir(setup.File), p) != created {
		t.Fatalf("life names its rules file as %q", p)
	}
	if v := setup.Settings[setup.Regime]["coc_rate"]; v != 0.05 {
		t.Fatalf("life's rate %v", v)
	}
	again := reportingOK(t, s, "GET", "/api/valuation?name=life", nil)
	if v := valuationRowOf(again, "rules:replace.investment_expense")["value"]; v != 0.001 {
		t.Fatalf("life reads its rules back as %v", v)
	}
	if v := valuationRowOf(reportingOK(t, s, "GET", "/api/valuation?name=re", nil), "setting:coc_rate")["value"]; v != 0.06 {
		t.Fatalf("re's rate moved to %v", v)
	}
}

// A valuation the model lists whose file, or whose SBA asset rules file,
// cannot be read is not "not found": the answer names the file.
func TestValuationUnreadableFileNamed(t *testing.T) {
	s, dir := valuationServer(t, false)
	rules := filepath.Join(dir, "reporting", "sba_asset_rules.yaml")
	if err := os.WriteFile(rules, []byte("replace: [unclosed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := s.call("GET", "/api/valuation?name=ebs", nil)
	if r.Code == http.StatusOK || r.Code == http.StatusNotFound || !strings.Contains(r.Body.String(), "sba_asset_rules.yaml") {
		t.Fatalf("an unreadable rules file: %d %s", r.Code, r.Body)
	}
	if err := os.WriteFile(filepath.Join(dir, "reporting", "setup.yaml"), []byte("basis: [unclosed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = s.call("GET", "/api/valuation?name=ebs", nil)
	if r.Code == http.StatusOK || r.Code == http.StatusNotFound || !strings.Contains(r.Body.String(), "setup.yaml") {
		t.Fatalf("an unreadable valuation file: %d %s", r.Code, r.Body)
	}
}

// reportingFiles are the files of the model's reporting folder, by path.
func reportingFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	_ = filepath.WalkDir(filepath.Join(dir, "reporting"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out[p], _ = os.ReadFile(p)
		}
		return nil
	})
	return out
}

// A first asset rule saved never adopts a file already at the new name
// (P2: one file per valuation): it takes a free name. A save the asset
// side's loader refuses writes nothing: no rules file, no change to the
// valuation's file, no scratch file left.
func TestValuationRulesFileOwnAndAtomic(t *testing.T) {
	s, dir := valuationServer(t, true)
	taken := filepath.Join(dir, "reporting", "life_sba_asset_rules.yaml")
	if err := os.WriteFile(taken, []byte("# another valuation's rules\nformat_version: 1\nasset_overlay: other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := reportingFiles(t, dir)
	r := s.call("POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.spreads.table": "no_such_table.csv", "setting:coc_rate": 0.05}})
	if r.Code == http.StatusOK {
		t.Fatalf("a rule the loader refuses was saved: %s", r.Body)
	}
	// The refusal in the page's words: the row's label, never the rules
	// file's name, the scratch file or the engine's key (VP2c).
	if body := r.Body.String(); !strings.Contains(body, "Current spreads: the file no_such_table.csv cannot be found") || strings.Contains(body, "testdata") || strings.Contains(body, "sba_asset_rules") || strings.Contains(body, ".sba-asset-rules-") || strings.Contains(body, "replace.spreads") || strings.Contains(body, "spreads.table") {
		t.Fatalf("the refusal: %s", body)
	}
	if after := reportingFiles(t, dir); !reflect.DeepEqual(before, after) {
		var changed []string
		for p := range after {
			if !bytes.Equal(before[p], after[p]) {
				changed = append(changed, filepath.Base(p))
			}
		}
		t.Fatalf("a refused save changed files: %v", changed)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.investment_expense": 0.002}})
	after := reportingFiles(t, dir)
	if !bytes.Equal(before[taken], after[taken]) {
		t.Fatal("the save adopted a file already at its name")
	}
	own := filepath.Join(dir, "reporting", "life_sba_asset_rules_2.yaml")
	if !strings.Contains(string(after[own]), "investment_expense: 0.002") {
		t.Fatalf("life's own rules file:\n%s", after[own])
	}
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "life.yaml"), "life")
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := setup.Settings[setup.Regime][sbaAssetRulesSetting].(string); filepath.Base(p) != filepath.Base(own) {
		t.Fatalf("life names %q", p)
	}
	for p := range after {
		if strings.HasPrefix(filepath.Base(p), ".sba-asset-rules-") {
			t.Fatalf("a scratch file was left: %s", p)
		}
	}
}

// A per-block value saved where the file gives the setting as one plain
// value (life's bel_method: standard): the setting becomes the block form,
// the plain value kept as every other block's default.
func TestValuationMemberOverPlainValue(t *testing.T) {
	s, dir := valuationServer(t, true)
	page := reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"members": map[string]any{"setting:bel_method": map[string]any{"general": "sba"}}})
	if v := valuationMemberValue(valuationRowOf(page, "setting:bel_method"), "general"); v != "sba" {
		t.Fatalf("general's method reads %v", v)
	}
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "life.yaml"), "life")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := setup.Settings[setup.Regime]["bel_method"].(map[string]any)
	blocks, _ := got["blocks"].(map[string]any)
	if got["default"] != "standard" || blocks["general"] != "sba" {
		t.Fatalf("bel_method saved as %#v", setup.Settings[setup.Regime]["bel_method"])
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "reporting", "life.yaml"))
	if !strings.Contains(string(raw), "# Synthetic capital inputs, not regulatory assumptions.") {
		t.Fatalf("comments lost:\n%s", raw)
	}
}
