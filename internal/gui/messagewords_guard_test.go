package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/reserves"
)

// guardDir holds the fixtures that produce each engine check's error
// (testdata/gui_messages).
const guardDir = "../../testdata/gui_messages"

// guardErrors are one real error from each engine check that can reach
// the GUI, each produced by loading a fixture (EM_1 §5): its name, the
// error and the input its first message must name (a ref's key; "" when
// the message names a file, not an input).
func guardErrors(t *testing.T) []struct {
	name string
	err  error
	ref  string
} {
	t.Helper()
	basis := func(file, product string) error {
		_, err := assumptions.LoadBasisWith(filepath.Join(guardDir, file), assumptions.LoadOptions{Blocks: projection.ProductBlocks(product)})
		return err
	}
	// A pool of the portfolio, under the strategy, actuarigo upgrade wrote
	// from the old single asset files assets_*.yaml (TD1c), read with no
	// interest rate scenarios. The pool names them in words (a user's names
	// for them are what a message shows).
	pool := func(portfolio, strategy string) error {
		name := map[string]string{"asset_inforce_external": "external", "asset_inforce_rated": "rated"}[portfolio]
		class := assets.ClassSpec{Name: name, Holdings: assets.FileRef{File: filepath.Join(guardDir, "../assets", portfolio+".csv"), Layout: assets.BuiltinLegacyHoldings},
			Assumptions: filepath.Join(guardDir, "assets", portfolio+"_class_assumptions.yaml")}
		if portfolio == "asset_inforce_external" {
			class.Cashflows = []assets.FileRef{{File: filepath.Join(guardDir, "../assets/external_cashflows.csv"), Layout: assets.BuiltinLegacyCashflows}}
		}
		_, err := assets.LoadPool(assets.PoolSpec{Source: filepath.Join(guardDir, "projection.yaml"), ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
			Portfolios: []assets.PortfolioSpec{{Name: name, Assumptions: filepath.Join(guardDir, "assets", portfolio+"_assumptions.yaml"), Classes: []assets.ClassSpec{class}}},
			Strategy:   &assets.StrategyRef{Name: strings.TrimPrefix(strategy, "assets_"), File: filepath.Join(guardDir, "strategies", strategy+".yaml")}}, assets.LoadOptions{})
		return err
	}
	table := func() error {
		// A select-and-ultimate table keeps its blocks (TB5): a policy with
		// none is an error naming the input.
		tbl, err := assumptions.LoadSelectUltimateCSV(filepath.Join(guardDir, "table_male_only.csv"))
		if err == nil {
			_, err = tbl.For("mortality.table", assumptions.TableKey{Sex: assumptions.Female})
		}
		return err
	}
	inforce := func() error {
		l, err := projection.LoadInforceLayout(filepath.Join(guardDir, "inforce_layout.yaml"))
		if err != nil {
			return err
		}
		f, err := os.Open(filepath.Join(guardDir, "inforce_missing_column.csv"))
		if err != nil {
			return err
		}
		defer f.Close()
		// The in-force reader reads a column its format names that the
		// file lacks as blank; the layout reader alone, as other record
		// files are read, still refuses the header.
		_, err = layout.NewReader(f, l.Layout)
		return err
	}
	settings := func(file string) error {
		_, err := projection.LoadSettings(filepath.Join(guardDir, file))
		return err
	}
	cases := []struct {
		name string
		err  error
		ref  string
	}{
		{"UL tenor (stub, issue, renewal)", basis("ul_tenor.yaml", projection.ProductUL), "projection.scenarios.interest"},
		{"ISWL tenor and MVA market rate", basis("iswl_tenor.yaml", projection.ProductISWL), "projection.scenarios.interest"},
		{"FDA tenor and dynamic lapse market rate", basis("fda_tenor.yaml", projection.ProductFDA), "projection.scenarios.interest"},
		{"policy loans charged rate", basis("ul_loans_tenor.yaml", projection.ProductUL), "projection.scenarios.interest"},
		{"FIA renewal and index scenarios", basis("fia_scenarios.yaml", projection.ProductFIA), "projection.scenarios.interest"},
		{"floaters", pool("asset_inforce_rated", "assets_floaters"), "projection.scenarios.interest"},
		{"external assets", pool("asset_inforce_external", "assets_external"), "projection.scenarios.interest"},
		{"floating purchase template", pool("asset_inforce_rated", "assets_templates"), "projection.scenarios.interest"},
		{"keyed table no rates for", table(), "mortality.table"},
		{"missing in-force column", inforce(), "modal_premium"},
		{"YAML decode failure", basis("broken.yaml", projection.ProductWholeLife), ""},
		{"a scenario CSV named as the set's description", settings("projection_csv_scenarios.yaml"), "projection.scenarios.interest"},
		{"a scenario description that is not YAML", settings("projection_broken_scenarios.yaml"), "projection.scenarios.interest"},
		// A close's information on business still in force at the horizon
		// (EB2b §3), as the reporting pages show it.
		{"business in force at the horizon", errors.New(compile.HorizonText(runner.HorizonFacts{Line: "fda", InForce: 32, Policies: 1000,
			Date: time.Date(2041, 1, 31, 0, 0, 0, 0, time.UTC), Value: 1250000, AccountValue: true})), ""},
		{"business in force at the horizon, lapse at horizon", errors.New(compile.HorizonText(runner.HorizonFacts{Line: "wl", InForce: 32, Policies: 1000,
			Date: time.Date(2041, 1, 31, 0, 0, 0, 0, time.UTC), Value: 5000, Lapsed: true})), ""},
		// The requirement when a stress file the program writes does not
		// load (EB3): never the file's name or the key it changes.
		{"a program's stress that does not load", errors.New(compile.StressChangeFailure(&plan.StressComparisonDecl{Target: "lapse.scalar", Operator: "times", Direction: "up"}, "block=deal_7")), ""},
		// IFRS 17's risk adjustment stresses (IF2c): mortality and the
		// maintenance expenses, the failure and the read-back.
		{"a program's mortality stress that does not load", errors.New(compile.StressChangeFailure(&plan.StressComparisonDecl{Target: "mortality.scalar", Operator: "times", Direction: "down"}, "block=deal_7")), ""},
		{"a program's expense stress that does not load", errors.New(compile.StressChangeFailure(&plan.StressComparisonDecl{Target: "expenses.items", Operator: "times", Direction: "up"}, "block=deal_7")), ""},
		{"a mortality stress's read-back", errors.New(compile.StressChangeText(&plan.StressComparisonDecl{Target: "mortality.scalar", Operator: "times", Direction: "up"}, 0.15)), ""},
		{"an expense stress's read-back", errors.New(compile.StressChangeText(&plan.StressComparisonDecl{Target: "expenses.items", Operator: "times", Direction: "up"}, 0.10)), ""},
		// The requirement of a formula reserve whose basis has no method for
		// a line's product (US4 question 10, OT2b: indexed UL and ISWL on
		// the VM-20 chapter's net premium reserve).
		{"US statutory reserve not available for indexed UL", reserveRefused(t, "iul", projection.ProductIUL), ""},
		{"US statutory reserve not available for ISWL", reserveRefused(t, "iswl", projection.ProductISWL), ""},
		// The IFRS 17 close's information (IF1a):
		// a line out of scope, a portfolio's finance income choice.
		{"IFRS 17 line out of scope", errors.New(compile.IFRS17OutOfScopeText("spia")), ""},
		{"IFRS 17 finance income choice not used", errors.New("term and wl are in the portfolio protection, which takes profit or loss for insurance finance income or expenses from term: the choice of profit or loss and other comprehensive income for wl is not used."), ""},
	}
	// What IFRS 17 does not cover (IF5 §4): the common line and each
	// product's line, as a close says them.
	missing, err := compile.LoadIFRS17Missing(filepath.Join("..", "..", "regimes", "ifrs17", compile.IFRS17MissingFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projection.ProductTypes {
		cases = append(cases, struct {
			name string
			err  error
			ref  string
		}{"IFRS 17 not covered for " + p, errors.New(compile.IFRS17MissingLineText("mine", missing[p])), ""})
	}
	cases = append(cases, struct {
		name string
		err  error
		ref  string
	}{"IFRS 17 not covered for every product", errors.New(compile.IFRS17MissingCommonText(missing[compile.IFRS17MissingCommon])), ""})
	// A close's information, as EB3's two-entity model's first closes say
	// it (frozen by TestEBSTwoEntities).
	infos, _ := filepath.Glob(filepath.Join(closeInformationDir, "information_*.txt"))
	if len(infos) == 0 {
		t.Fatalf("no close information in %s", closeInformationDir)
	}
	for _, file := range infos {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
			cases = append(cases, struct {
				name string
				err  error
				ref  string
			}{fmt.Sprintf("%s line %d", filepath.Base(file), i+1), errors.New(line), ""})
		}
	}
	return cases
}

// reserveRefused is a formula reserve's requirement for a line of product
// on a US statutory basis (the us_stat fixture's) with no method for it.
func reserveRefused(t *testing.T, line, product string) error {
	t.Helper()
	rb, err := reserves.NewStatutory("../../testdata/us_stat/fixture_basis.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	refusal := rb.RefusesProduct(product)
	if refusal == nil {
		t.Fatalf("the us_stat basis values %s", product)
	}
	return errors.New(compile.ReserveRefusedText(line, refusal))
}

// closeInformationDir holds EB3's frozen close information lines.
const closeInformationDir = "../../testdata/reporting/ebs_two_entities/expected"

// engineKey is a dotted or underscored word: an engine key name. A file's
// name (with its extension) and a header column the file writes (quoted
// after "column") are the user's own words, not keys.
var (
	engineKey     = regexp.MustCompile(`[A-Za-z0-9]+(?:[._][A-Za-z0-9]+)+`)
	guardFileName = regexp.MustCompile(`\S+\.(?:yaml|yml|csv|txt|parquet)\b`)
	userColumn    = regexp.MustCompile(`column "[^"]*"`)
	// A user's own names the fixtures give (a strategy, a template, an
	// asset; EB3's model's blocks and segment), decimals and the BMA's own
	// name for its method ("method 1.B").
	userWords = regexp.MustCompile(`\b(?:SP500_CAP|corp_aa_30y|deal_7|fw_7|annuity_life|\d+\.\d+)\b|\bmethod 1\.B\b`)
)

// subKeyWords are a block's parts said by their keys ("roll up.from",
// "fee pct"), a lone number said as a rule list ("1 rule"), and a list
// said only by its count ("13 rules") where an item describer has words.
var subKeyWords = regexp.MustCompile(`\b[a-z]+ [a-z]+\.[a-z]+\b|\bfee pct\b|\bpct by\b|(^|· )[a-z ]+ 1 rule\b|^\d+ rules$`)

// Every engine message the GUI shows reads in the page's labels: no
// engine key, no multi-line excerpt, and the input it names among its
// refs (EM_1 §5).
func TestGUIMessagesHaveNoKeys(t *testing.T) {
	checkSensitivityWords(t)
	checkAssetSensitivityWords(t)
	for _, c := range guardErrors(t) {
		if c.err == nil {
			t.Errorf("%s: the fixture loaded without the error", c.name)
			continue
		}
		ms := uiMessages(c.err)
		if len(ms) == 0 {
			t.Errorf("%s: no message for %v", c.name, c.err)
		}
		for _, m := range ms {
			if strings.Contains(m.Text, "\n") {
				t.Errorf("%s: more than one line: %q", c.name, m.Text)
			}
			rest := userWords.ReplaceAllString(userColumn.ReplaceAllString(guardFileName.ReplaceAllString(m.Text, ""), ""), "")
			if k := engineKey.FindString(rest); k != "" {
				t.Errorf("%s: %q names the engine key %s", c.name, m.Text, k)
			}
			if strings.Contains(m.Text, "deprecated") || strings.Contains(m.Text, "/") {
				t.Errorf("%s: %q has a deprecated-key hint or a path", c.name, m.Text)
			}
		}
		if c.ref != "" && len(ms) > 0 {
			found := false
			for _, m := range ms {
				for _, r := range m.Refs {
					found = found || r.Key == c.ref
				}
			}
			if !found {
				t.Errorf("%s: no message names %s: %+v", c.name, c.ref, ms)
			}
		}
	}
}

// The tenor messages say where the input is: the scenarios are chosen on
// the projection's Scenarios card, and the rate is on its own section
// (EM_1, the 5btest session's tooltip).
func TestGUITenorMessageSaysWhere(t *testing.T) {
	_, err := assumptions.LoadBasisWith(filepath.Join(guardDir, "ul_tenor.yaml"), assumptions.LoadOptions{Blocks: projection.ProductBlocks(projection.ProductUL)})
	var issue *message
	for _, m := range uiMessages(err) {
		if strings.HasPrefix(m.Text, "New business credited rate") {
			issue = &m
		}
	}
	const want = "New business credited rate reads a scenario rate: choose interest rate scenarios on the projection's Scenarios card"
	if issue == nil || issue.Text != want {
		t.Fatalf("the new business rate's message: %+v, want %q", issue, want)
	}
	refs := map[string]messageRef{}
	for _, r := range issue.Refs {
		refs[r.Key] = r
	}
	if r := refs["projection.scenarios.interest"]; r.Href != "#/projection?s=scenarios-card" || r.Where != "on the projection's Scenarios card" {
		t.Errorf("the scenarios' ref: %+v", r)
	}
	if r := refs["universal_life.crediting.issue"]; r.Label != "New business credited rate" || r.Href != "#/product/{line}/crediting" {
		t.Errorf("the rate's ref: %+v", r)
	}
}

// A file path in a message reads as the file's name; the whole path is
// the message's title, for hovering. A wrapped "<projection file>: <key>:
// <file>: reason" leads with the key's label.
func TestGUIMessageWrappedPath(t *testing.T) {
	_, err := projection.LoadSettings(filepath.Join(guardDir, "projection_broken_scenarios.yaml"))
	var got *message
	for _, m := range uiMessages(err) {
		if strings.HasPrefix(m.Text, "Interest rate scenarios:") {
			got = &m
		}
	}
	if got == nil || got.Text != "Interest rate scenarios: broken.yaml: line 4: ',' or ']' must be specified" || !strings.Contains(got.Title, filepath.Join(guardDir, "broken.yaml")) {
		t.Fatalf("the scenario file's message: %+v", got)
	}
}

// The command line keeps the engine's own text: the key names (EM_1: only
// the GUI translates).
func TestEngineMessagesKeepKeys(t *testing.T) {
	_, err := assumptions.LoadBasisWith(filepath.Join(guardDir, "ul_tenor.yaml"), assumptions.LoadOptions{Blocks: projection.ProductBlocks(projection.ProductUL)})
	if err == nil || !strings.Contains(err.Error(), "universal_life.crediting.issue reads a tenor, so give projection.scenarios.interest") {
		t.Errorf("the engine's message moved: %v", err)
	}
}

// guardAllowed are the .Error() calls in internal/gui that do not hand an
// error to a page: each with why.
var guardAllowed = map[string]string{
	"handle.go:func (e httpError) Error() string { return e.err.Error() }":                        "the error type's own method",
	"parrecords.go:func (e parRecordsError) Error() string { return e.err.Error() }":              "the error type's own method; the save shows it through uiTexts",
	"api.go:return []string{err.Error()}":                                                         "splitErr, the splitter uiMessages reads",
	"api.go:if msg := err.Error(); strings.Contains(msg, \"internal error\") {":                   "statusError reads an internal error's first line, then uiText",
	"layoutwizard.go:for _, msg := range strings.Split(checkErr.Error(), \"\\n\") {":              "each line goes through uiText",
	"layoutwizard_assets.go:if strings.HasPrefix(err.Error(), \"layout \") {":                     "a test of the text, not a message",
	"valuation.go:text := err.Error()":                                                            "the loader's refusal of the asset rules, its keys said by the rows' labels and its paths dropped, then through uiText (rulesRefused, rulesWords)",
	"valuation_rules.go:if share != \"\" && strings.Contains(err.Error(), \"downgrade_share\") {": "the engine's refusal only tested for the phase-in's key, never shown: the row's own words are (shareRefused)",
	"valuation_closes.go:msg := err.Error()":                                                      "checkWords tests Verify's refusal for its kind and reads the build it names; the text is never shown (CL1a)",
	"valuation_scenarios.go:text := err.Error()":                                                  "curveTableProblem reads the curve reader's refusal to choose its own plain words; the text is never shown",
	"valuation.go:if err == nil || strings.Contains(err.Error(), filepath.Base(path)) {":          "a test of the text, not a message (namingFile wraps the error, written by writeErr through uiErr)",
	"layoutwizard_assets.go:out.Errors = append(out.Errors, wizardError{Step: step, Message: uiText(strings.TrimPrefix(err.Error(), \"layout \"+parsed.SourceFile+\": \")).Text})": "through uiText",
	"mortality.go:err = errors.New(\"rule \" + strconv.Itoa(i+1) + \": \" + err.Error())":                                                                                          "an error wrapped, handed on through describe (plainMessage)",
	"newsales.go:return nil, warnings, errors.New(strings.ReplaceAll(err.Error(), filepath.Dir(planPath)+string(filepath.Separator), \"\"))":                                                               "an error wrapped, handed on through planWords (plainMessage)",
	"valuation_run.go:m := settingNoValue.FindStringSubmatch(err.Error())":                                                                                                         "a test of the text, the setting it names said by its label (valuationRunError), not the text",
	"valuation_run.go:if m := fileSaid.FindStringSubmatch(err.Error()); m != nil {":                                                                                                "a test of the text, the file it names said in words (valuationRunError), not the text",
	"reporting_words_cache.go:text := w.plain(err.Error())":                                                                                                                        "the reporting words, which end in plainMessage",
	"reporting_words_cache.go:if text == err.Error() {":                                                                                                                            "a test of the text, not a message",
	"scenarioimport.go:msg := err.Error()":                                                                                                                                         "an error's paths cut to file names, then handed on through uiErr",
	"server.go:return errors.New(\"bad request: \" + err.Error())":                                                                                                                 "an error wrapped, written through uiErr (writeErr)",
	"starter.go:return out.Bytes(), cw.Error()":                                                                                                                                    "a CSV writer's error, not a message",
}

// errorCall is a call of an error's Error method.
var errorCall = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\.Error\(\)`)

// No response's error is an engine error's own text: every .Error() in
// internal/gui hands its error to uiMessage (uiErr, uiText, uiTexts), or
// is listed in guardAllowed with why (EM_1 §5).
func TestGUIErrorsGoThroughUIMessage(t *testing.T) {
	paths, _ := filepath.Glob("*.go")
	used := map[string]bool{}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") || p == "messagewords.go" {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if !errorCall.MatchString(line) || strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			key := p + ":" + strings.TrimSpace(line)
			if _, ok := guardAllowed[key]; ok {
				used[key] = true
				continue
			}
			t.Errorf("%s:%d: an error's own text handed on: use uiErr (or uiText, uiTexts), or list it in guardAllowed with why:\n\t%s", p, i+1, strings.TrimSpace(line))
		}
	}
	for k := range guardAllowed {
		if !used[k] {
			t.Errorf("guardAllowed lists %q, which is not in the source any more", k)
		}
	}
}

// checkSensitivityWords: a sensitivity's words (SN1a §4), what an
// every-product file does on each line (GET /api/sensitivities/effects)
// and every input it changes (GET /api/sensitivities/changes), read in the
// page's labels, on the fixture testdata/gui_messages/sensitivity: two
// preneed lines, one with a mortality scale of its own, in a projection
// and run file written here (a projection under testdata is a line the
// grouping test reads).
func checkSensitivityWords(t *testing.T) {
	t.Helper()
	dir, _ := filepath.Abs(filepath.Join(guardDir, "sensitivity"))
	td, _ := filepath.Abs("../../testdata")
	run := t.TempDir()
	proj := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - {name: preneed, product: preneed, inforce: mp.csv, inforce_layout: layout.yaml, assumptions: " + filepath.Join(td, "liability_assumptions.yaml") + "}\n" +
		"  - {name: preneed_b, product: preneed, inforce: mp.csv, inforce_layout: layout.yaml, assumptions: " + filepath.Join(dir, "preneed_b.yaml") + "}\n" +
		"  - {name: fda, product: fda, inforce: mp.csv, inforce_layout: layout.yaml, assumptions: " + filepath.Join(td, "fda_glwb.yaml") + "}\n"
	os.WriteFile(filepath.Join(run, "projection.yaml"), []byte(proj), 0o644)
	os.WriteFile(filepath.Join(run, "run.yaml"), []byte("projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\nsensitivities: "+filepath.Join(dir, "sensitivities.yaml")+"\n"), 0o644)
	s := &Server{prefs: prefs{RunFile: filepath.Join(run, "run.yaml")}}
	get := func(h func(*http.Request) (any, error), url string) map[string]any {
		rec := httptest.NewRecorder()
		handle(h)(rec, httptest.NewRequest("GET", url, nil))
		var out map[string]any
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %s", url, rec.Body.String())
		}
		return out
	}
	var texts []string
	byKey := map[string][]string{} // a value's words, by its field
	eff := get(s.sensitivityEffects, "/api/sensitivities/effects")["stress"].(map[string]any)
	for _, e := range eff["effects"].([]any) {
		for _, x := range e.(map[string]any)["text"].([]any) {
			texts = append(texts, x.(string))
		}
	}
	for _, x := range eff["not_changed"].([]any) {
		texts = append(texts, x.(string))
	}
	ch := get(s.sensitivityChanges, "/api/sensitivities/changes?name=stress")
	rows, _ := ch["rows"].([]any)
	for _, r := range rows {
		m := r.(map[string]any)
		for _, k := range []string{"where", "section", "label", "text"} {
			texts = append(texts, m[k].(string))
		}
		sides := strings.Split(m["text"].(string), " → ")
		byKey[m["key"].(string)] = append(byKey[m["key"].(string)], sides...)
		if len(sides) == 2 && sides[0] == sides[1] {
			t.Errorf("change %s reads the same on both sides: %q", m["key"], m["text"])
		}
		if m["href"] == "" {
			t.Errorf("change %v has no link", m)
		}
	}
	if len(texts) < 8 || len(rows) < 7 {
		t.Fatalf("too few words: %q", texts)
	}
	// Each product's own words on the every-product file's page: the
	// fixture's two lines, and testdata's five-line projection (choices,
	// blocks, rules on every product type it has).
	own := func(s *Server, all string) {
		d := apiGetAllLines(t, s, all)
		for k, o := range d.Own {
			for _, b := range o.ByProduct {
				byKey[k] = append(byKey[k], b.Text)
				texts = append(texts, b.Text)
			}
		}
	}
	own(s, filepath.Join(dir, "sens", "all_stress.yaml"))
	five := filepath.Join(t.TempDir(), "run.yaml")
	os.WriteFile(five, []byte("projection: "+filepath.Join(td, "projection.yaml")+"\n"), 0o644)
	own(&Server{prefs: prefs{RunFile: five}}, filepath.Join(dir, "sens", "all_stress.yaml"))
	// And over testdata's lists and blocks of items: GLWBs, riders, index
	// strategies, secondary guarantees.
	items := t.TempDir()
	var lines strings.Builder
	for i, l := range [][2]string{{"fda", "fda_glwb.yaml"}, {"fia", "fia_glwb.yaml"}, {"iul", "liability_assumptions_iul.yaml"},
		{"term", "riders_term.yaml"}, {"ul", "liability_assumptions_ulsg.yaml"}, {"fia", "liability_assumptions_fia.yaml"}} {
		fmt.Fprintf(&lines, "  - {name: l%d, product: %s, inforce: mp.csv, inforce_layout: layout.yaml, assumptions: %s}\n", i, l[0], filepath.Join(td, l[1]))
	}
	os.WriteFile(filepath.Join(items, "projection.yaml"), []byte("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+lines.String()), 0o644)
	os.WriteFile(filepath.Join(items, "run.yaml"), []byte("projection: projection.yaml\n"), 0o644)
	own(&Server{prefs: prefs{RunFile: filepath.Join(items, "run.yaml")}}, filepath.Join(dir, "sens", "all_stress.yaml"))
	for _, k := range []string{"account_value.contract.glwb", "fixed_indexed_annuity.contract.glwb", "riders", "fixed_indexed_annuity.strategies", "indexed_universal_life.strategies", "universal_life.secondary_guarantees"} {
		if !slices.ContainsFunc(byKey[k], func(w string) bool { return w != "none" }) {
			t.Errorf("%s: no item read in words: %q", k, byKey[k])
		}
	}
	// A value reads in words: never the placeholder "set", raw JSON, or
	// an option's value as the file writes it (face_less_debt, udd,
	// after_premium) where the page labels it.
	for k, ws := range byKey {
		f, _ := fieldByKey(k)
		raw := map[string]bool{}
		for _, o := range f.Options {
			raw[o] = true
		}
		layoutFor("").walk(func(it layoutItem, _ string) {
			if it.Key == k {
				for _, o := range it.Options {
					raw[o.Value] = true
				}
			}
		})
		for _, p := range productIDs() {
			layoutFor(p).walk(func(it layoutItem, _ string) {
				if it.Key == k {
					for _, o := range it.Options {
						raw[o.Value] = true
					}
				}
			})
		}
		for _, w := range ws {
			bare := guardFileName.ReplaceAllString(w, "")
			switch {
			case w == "" || w == "set" || strings.Contains(w, "set on its page"):
				t.Errorf("%s: %q says nothing of the value", k, w)
			case strings.ContainsAny(w, "{}[]") || strings.Contains(w, "map["):
				t.Errorf("%s: %q is raw", k, w)
			case raw[w] && strings.ToLower(w) == w && w != "none": // "none" is a blank's word
				t.Errorf("%s: %q is the option's value, not its label", k, w)
			case strings.Contains(bare, "_"):
				t.Errorf("%s: %q has a word as the file writes it", k, w)
			case subKeyWords.MatchString(bare):
				t.Errorf("%s: %q names a part by its key, or a number as a rule", k, w)
			}
		}
	}
	for _, text := range texts {
		rest := userWords.ReplaceAllString(guardFileName.ReplaceAllString(text, ""), "")
		rest = strings.ReplaceAll(rest, "preneed_b", "") // a line's name: the user's own
		if k := engineKey.FindString(rest); k != "" {
			t.Errorf("%q names the engine key %s", text, k)
		}
	}
	t.Logf("sensitivity words: %q", texts)
}

// checkAssetSensitivityWords: an asset stress's words (SN1b §3, §4), every
// input its sensitivities change (GET /api/sensitivities/changes) and each
// class's own value on a portfolio's stress and an every-portfolio file,
// read in the page's labels: no engine key, no placeholder, nothing raw.
// The fixture is sn1bChangesModel's (sn1b_changes_test.go): bonds and
// mortgage loans, one of each asset stress.
func checkAssetSensitivityWords(t *testing.T) {
	t.Helper()
	s, sp, files := sn1bChangesModel(t)
	var texts []string
	for _, name := range []string{"every", "up", "variant", "fin", "hold"} {
		rows := sn1bChanges(t, s, sp, name)
		if len(rows) == 0 {
			t.Errorf("%s: no change in words", name)
		}
		for _, r := range rows {
			texts = append(texts, r.Where, r.Section, r.Label, r.Text)
			if r.Href == "" {
				t.Errorf("change %+v has no link", r)
			}
		}
	}
	for _, o := range apiGetDoc(t, s, docPortfolioStress, files["portfolio"], "").ByClass {
		for _, b := range o.ByClass {
			texts = append(texts, b.Text)
		}
	}
	for _, o := range allPortfoliosDoc(t, s, files["all"]).Own {
		for _, b := range o.ByPortfolio {
			texts = append(texts, b.Text)
		}
	}
	user := regexp.MustCompile(`\bstarter_fixed\b`) // the user's strategy's name
	for _, text := range texts {
		rest := user.ReplaceAllString(userWords.ReplaceAllString(guardFileName.ReplaceAllString(text, ""), ""), "")
		switch {
		case text == "set" || strings.ContainsAny(text, "{}[]") || strings.Contains(text, "map["):
			t.Errorf("%q says nothing of the value, or is raw", text)
		case engineKey.FindString(rest) != "":
			t.Errorf("%q names the engine key %s", text, engineKey.FindString(rest))
		}
	}
}
