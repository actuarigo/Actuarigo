package runner

// Sensitivity runs. Options.Sensitivities names a sensitivities YAML: a
// list of named sensitivities, each giving, for the lines it changes, an
// assumptions file that extends a base (yamlx extends) and changes one
// thing, and optionally a financials file:
//
//	sensitivities:
//	  - name: mort_up_10
//	    lines:
//	      preneed: sens/preneed_mort_up_10.yaml
//	  - name: nier_down_100bp
//	    financials: sens/financials_nier_down_100bp.yaml
//	  - name: sales_down_20
//	    lines:
//	      preneed_nb: {new_business: sens/nb_preneed_down_20.yaml}
//	  - name: lapse_up_10
//	    all_lines: sens/all_lapse_up_10.yaml
//
// A line's entry is its override assumptions file, or a mapping with
// assumptions:, new_business: or both: new_business: replaces the sales
// plan of a line that projects one (a linked new-sales line or a
// new-sales-only line, newbusiness.go), and need not extend the line's own.
// An assumptions override of a parent also reaches each of its linked lines
// the sensitivity does not name: the override's own keys over the linked
// line's assumptions (inheritOverrides). all_lines: names
// one file merged over every line's assumptions (alllines.go), under a
// line's own override; such a sensitivity re-projects every line.
//
// The base run goes first, exactly as without sensitivities. Then each
// sensitivity, one at a time, re-projects only the lines whose LCF key it
// changes (senskeys.go: the lines it names, on their override assumptions;
// under all_lines, each line its file applies a key to; with a financials
// override, a line crediting the NIER when its NIER changes; the lines
// reading the asset pool's earned rate when anything changes), and reuses
// the base results of every other line (as a multi-scenario run reuses a
// line that reads no scenario). The run log says per line "reused" or
// "projected (why)". With scenarios, each sensitivity runs the run's
// scenario set.
//
// Every sensitivity loads before base runs (prepareSensitivities): one
// that does not load stops the run before anything is projected. One
// that fails while it runs fails alone: its files from this run are
// dropped (outputWatch), it has no rows in sensitivity_summary.csv, and
// the sensitivities after it run as usual. The run then ends as failed,
// its error (and the run log's last line) naming each failed sensitivity
// with the first line of its error (sensitivitiesFailed). A run the user
// stops ends at once, as any run does.
//
// Output, under the output folder:
//
//	sensitivity_summary.csv         one row per sensitivity, scenario and line, and ALL, with deltas against the base
//	sensitivities/<name>/           the sensitivity's company totals and statements, laid out as a single run's
//	sensitivities/<name>/<line>/    a re-projected line's results
//	sensitivities/<name>/scenario_<n>/ and scenario_summary.csv, with scenarios

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// Sensitivity is one named sensitivity. Paths are resolved against the
// sensitivities file.
type Sensitivity struct {
	Name       string
	Lines      map[string]string // line name -> override assumptions file
	Plans      map[string]string // new business line name -> override sales plan
	LineOrder  []string          // the lines as the file names them
	Financials string            // override financials file, or ""
	AllLines   string            // the file merged over every line's assumptions (alllines.go), or ""
	// Portfolios are, by portfolio name, the file each portfolio's
	// assumptions are overridden by (it extends them), in PortfolioOrder;
	// AllPortfolios is a file merged over every selected portfolio's
	// assumptions, under its own override; Strategy is the pool's strategy
	// for the sensitivity, a name in the model's asset_strategies (or none)
	// or a strategy file (StrategyFile, resolved against the sensitivities
	// file). See sensassets.go.
	Portfolios     map[string]string
	PortfolioOrder []string
	AllPortfolios  string
	Strategy       string
	StrategyFile   string
}

type sensitivitiesFile struct {
	Sensitivities []struct {
		Name          *string          `yaml:"name"`
		Lines         sensLines        `yaml:"lines"`
		Financials    *string          `yaml:"financials"`
		AllLines      *string          `yaml:"all_lines"`
		Portfolios    yamlx.OrderedMap `yaml:"portfolios"`
		AllPortfolios *string          `yaml:"all_portfolios"`
		Strategy      *string          `yaml:"strategy"`
	} `yaml:"sensitivities"`
}

// sensLine is one entry of a sensitivity's lines: the line, and its
// override assumptions and sales plan files ("" for none).
type sensLine struct {
	Line, Assumptions, NewBusiness string
}

// sensLines are a sensitivity's lines, in the order written. An entry is a
// file path (the assumptions) or a mapping of assumptions and new_business.
type sensLines []sensLine

func (l *sensLines) UnmarshalYAML(raw []byte) error {
	// raw is a fragment of a file yamlx.Load has read, which scanned the
	// whole file for NaN and ±Inf (yamlx.CheckFinite) before decoding.
	var ms yaml.MapSlice
	if err := yamlx.Unmarshal(raw, &ms, yaml.UseOrderedMap()); err != nil {
		return err
	}
	out := sensLines{}
	for _, it := range ms {
		e := sensLine{Line: fmt.Sprint(it.Key)}
		switch v := it.Value.(type) {
		case nil:
		case string:
			e.Assumptions = v
		case yaml.MapSlice:
			for _, kv := range v {
				s, ok := kv.Value.(string)
				if !ok && kv.Value != nil {
					return fmt.Errorf("%s.%v: expected a file path, got %v", e.Line, kv.Key, kv.Value)
				}
				switch kv.Key {
				case "assumptions":
					e.Assumptions = s
				case "new_business":
					e.NewBusiness = s
				default:
					return fmt.Errorf("%s: unknown key %v (a line takes assumptions and new_business)", e.Line, kv.Key)
				}
			}
		default:
			return fmt.Errorf("%s: expected a file path, or a mapping of assumptions and new_business, got %v", e.Line, it.Value)
		}
		out = append(out, e)
	}
	*l = out
	return nil
}

var sensitivityName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// sensitivityRef joins a sensitivities file and one of its sensitivities'
// names in a stress (SensitivityIn).
const sensitivityRef = "#sensitivity="

// SensitivityIn is the stress (LineRun.Sensitivity, BlockSolve.Sensitivity)
// that is the sensitivity name of the sensitivities file file, a file
// that may hold several (UP2b: a valuation's prudent estimate names one of
// the model's sensitivities); name "" is file itself, a file holding one.
func SensitivityIn(file, name string) string {
	if name == "" || file == "" {
		return file
	}
	return file + sensitivityRef + name
}

// SplitSensitivity is a stress's sensitivities file and the name of the
// sensitivity of it it is ("" for a file holding one): SensitivityIn's
// inverse.
func SplitSensitivity(stress string) (file, name string) {
	if i := strings.LastIndex(stress, sensitivityRef); i >= 0 {
		return stress[:i], stress[i+len(sensitivityRef):]
	}
	return stress, ""
}

// HasSensitivity reports whether the sensitivities file file holds a
// sensitivity named name; a file that does not load reports true (its
// own error is said where it is read).
func HasSensitivity(file, name string) bool {
	list, err := LoadSensitivities(file)
	if err != nil {
		return true
	}
	return slices.ContainsFunc(list, func(s Sensitivity) bool { return s.Name == name })
}

// LoadSensitivities reads a sensitivities YAML strictly: every sensitivity
// has a unique name of letters, digits, _ and - (it becomes a folder name)
// and names some lines, an all-lines file or a financials file.
func LoadSensitivities(path string) ([]Sensitivity, error) {
	var f sensitivitiesFile
	if _, err := yamlx.Load(path, &f); err != nil {
		return nil, err
	}
	if f.Sensitivities == nil {
		return nil, fmt.Errorf("%s: %w", path, yamlx.Missing("sensitivities"))
	}
	dir := filepath.Dir(path)
	var out []Sensitivity
	var errs []error
	seen := map[string]bool{}
	for i, e := range f.Sensitivities {
		where := fmt.Sprintf("%s: sensitivities[%d]", path, i)
		if e.Name == nil || strings.TrimSpace(*e.Name) == "" {
			errs = append(errs, fmt.Errorf("%s: %w", where, yamlx.Missing("name")))
			continue
		}
		s := Sensitivity{Name: strings.TrimSpace(*e.Name), Lines: map[string]string{}, Plans: map[string]string{}}
		where = fmt.Sprintf("%s: sensitivity %s", path, s.Name)
		switch {
		case !sensitivityName.MatchString(s.Name):
			errs = append(errs, fmt.Errorf("%s: the name may use only letters, digits, _ and -", where))
		case s.Name == "base":
			errs = append(errs, fmt.Errorf("%s: base is the name of the base run's rows", where))
		case seen[s.Name]:
			errs = append(errs, fmt.Errorf("%s: the name is used twice", where))
		}
		seen[s.Name] = true
		for _, l := range e.Lines {
			a, nb := strings.TrimSpace(l.Assumptions), strings.TrimSpace(l.NewBusiness)
			if a == "" && nb == "" {
				errs = append(errs, fmt.Errorf("%s, line %s: give an assumptions file (or a new business line's new_business plan)", where, l.Line))
				continue
			}
			if a != "" {
				s.Lines[l.Line] = yamlx.Resolve(dir, a)
			}
			if nb != "" {
				s.Plans[l.Line] = yamlx.Resolve(dir, nb)
			}
			s.LineOrder = append(s.LineOrder, l.Line)
		}
		if e.Financials != nil && strings.TrimSpace(*e.Financials) != "" {
			s.Financials = yamlx.Resolve(dir, strings.TrimSpace(*e.Financials))
		}
		if e.AllLines != nil && strings.TrimSpace(*e.AllLines) != "" {
			s.AllLines = yamlx.Resolve(dir, strings.TrimSpace(*e.AllLines))
		}
		for _, kv := range e.Portfolios {
			if strings.TrimSpace(kv.Value) == "" {
				errs = append(errs, fmt.Errorf("%s, portfolio %s: give the file that extends its assumptions", where, kv.Key))
				continue
			}
			if s.Portfolios == nil {
				s.Portfolios = map[string]string{}
			}
			if _, dup := s.Portfolios[kv.Key]; dup {
				errs = append(errs, fmt.Errorf("%s: portfolio %s is given twice", where, kv.Key))
				continue
			}
			s.Portfolios[kv.Key] = yamlx.Resolve(dir, strings.TrimSpace(kv.Value))
			s.PortfolioOrder = append(s.PortfolioOrder, kv.Key)
		}
		if e.AllPortfolios != nil && strings.TrimSpace(*e.AllPortfolios) != "" {
			s.AllPortfolios = yamlx.Resolve(dir, strings.TrimSpace(*e.AllPortfolios))
		}
		if e.Strategy != nil && strings.TrimSpace(*e.Strategy) != "" {
			s.Strategy = strings.TrimSpace(*e.Strategy)
			s.StrategyFile = yamlx.Resolve(dir, s.Strategy)
		}
		if len(s.LineOrder) == 0 && s.Financials == "" && s.AllLines == "" && !s.changesAssets() {
			errs = append(errs, fmt.Errorf("%s: give lines, all_lines, financials, portfolios, all_portfolios, strategy or a mix", where))
		}
		out = append(out, s)
	}
	return out, errors.Join(errs...)
}

// sensitivityRun is a sensitivity checked against the run, ready to run.
type sensitivityRun struct {
	Sensitivity
	// project are the lines to re-project, by name: the lines it names, on
	// their override assumptions, with a financials override the lines
	// crediting the earned rate, on their own, and when it changes anything
	// the lines reading the asset pool's earned rate (portfolio), on their
	// own.
	project   map[string]projection.Line
	portfolio map[string]bool
	// pool is the asset pool the sensitivity changes (portfolios,
	// all_portfolios, strategy: sensitivityRun.assetPool), nil when it
	// changes none: a stressed block solve's segment takes its layers and
	// strategy (VB01_12a, shared.stressPool).
	pool        *assets.PoolSpec
	extendsBase map[string]bool     // whether a named line's override extends the line's own assumptions
	chain       map[string][]string // each override's files, the override first
	finCfg      *financials.Config  // the override financials, or nil
	// overlays are, with all_lines, what each line merges over its
	// assumptions (alllines.go), and notes what the run log says of them.
	overlays map[string]lineOverlay
	notes    []string
	// inherited are, by linked new-sales line the sensitivity does not
	// name, its parent's override assumptions file: the file's own keys
	// are laid over the linked line's assumptions.
	inherited map[string]string
	// operators are, by line, what each {times: x} or {plus: x} of the
	// line's files resolved to (assumptions.Basis.Operators).
	operators map[string][]string
	// rules are the lines the rules above name (prepareSensitivities);
	// project holds the lines whose key changes (decide, senskeys.go), and
	// reason why each is projected.
	rules  map[string]bool
	reason map[string]string
	// rewrite are the lines an all_lines sensitivity names (rules) but does
	// not change (decide; a line reading the asset pool's earned rate
	// left out): not re-projected, each gets its folder under
	// sensitivities/<name>/ written from the base run's result, through
	// the LCF store (VB01_11a), with its load report's "not applied" rows.
	rewrite map[string]projection.Line
}

// PickSensitivities keeps the sensitivities named (all when names is
// empty), in the file's order: a run's sensitivities_run.
func PickSensitivities(list []Sensitivity, names []string) ([]Sensitivity, error) {
	if len(names) == 0 {
		return list, nil
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var out []Sensitivity
	for _, s := range list {
		if want[s.Name] {
			out = append(out, s)
			delete(want, s.Name)
		}
	}
	if len(want) > 0 {
		var missing []string
		for _, n := range names {
			if want[n] {
				missing = append(missing, n)
			}
		}
		return nil, fmt.Errorf("sensitivities_run names %s, not in the file", strings.Join(missing, ", "))
	}
	return out, nil
}

// prepareSensitivities loads the sensitivities file and checks every
// sensitivity against the run before anything is projected: each line it
// names is in the run, each override file extends a base and loads (and
// suits the line's product), and the financials override loads.
func prepareSensitivities(o Options, sh shared, lines []projection.Line) ([]*sensitivityRun, error) {
	list, err := LoadSensitivities(o.Sensitivities)
	if err != nil {
		return nil, err
	}
	sh.inputs.scoped(scopeSensitivities).add("sensitivities", o.Sensitivities)
	if list, err = PickSensitivities(list, o.SensitivitiesRun); err != nil {
		return nil, fmt.Errorf("%s: %w", o.Sensitivities, err)
	}
	byName := map[string]projection.Line{}
	for _, l := range lines {
		byName[l.Name] = l
	}
	var out []*sensitivityRun
	var errs []error
	keys := newSensKeys(o, sh)
	for _, s := range list {
		failed := len(errs)
		sr := &sensitivityRun{Sensitivity: s, project: map[string]projection.Line{}, extendsBase: map[string]bool{}, chain: map[string][]string{},
			operators: map[string][]string{}, inherited: map[string]string{}, portfolio: map[string]bool{}}
		sh.inputScope = s.Name
		sh.recordOverrides(s)
		for _, name := range s.LineOrder {
			line, ok := byName[name]
			if !ok {
				errs = append(errs, fmt.Errorf("sensitivity %s: line %s is not in this run", s.Name, name))
				continue
			}
			over := line
			if plan, ok := s.Plans[name]; ok {
				if !line.SalesOnly() {
					errs = append(errs, fmt.Errorf("sensitivity %s, line %s: new_business replaces the sales plan of a line that projects one (a linked new-sales line or a new-sales-only line), and %s is an in-force line", s.Name, name, name))
					continue
				}
				over.NewBusiness = plan
			}
			path, ok := s.Lines[name]
			if !ok { // the plan only
				if _, err := prepareLine(over, sh); err != nil {
					errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", s.Name, name, err))
					continue
				}
				sr.project[name] = over
				continue
			}
			_, sources, _, err := yamlx.LoadMergedWith(path, assumptions.Options(nil))
			if err != nil {
				errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", s.Name, name, err))
				continue
			}
			if len(sources) < 2 {
				errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %s does not extend a base file", s.Name, name, yamlx.RelTo(filepath.Dir(o.Sensitivities), path)))
				continue
			}
			over.Assumptions = path
			basis, err := loadBasis(over, sh)
			if err != nil {
				errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", s.Name, name, err))
				continue
			}
			sr.operators[name] = basis.Operators
			if over.NewBusiness != line.NewBusiness {
				if _, err := prepareLine(over, sh); err != nil {
					errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", s.Name, name, err))
					continue
				}
			}
			sr.project[name], sr.chain[name] = over, sources
			sr.extendsBase[name] = inChain(sources[1:], line.Assumptions)
		}
		errs = append(errs, sr.inheritOverrides(sh, lines)...)
		if s.AllLines != "" {
			if err := sr.applyAllLines(sh, lines); err != nil {
				errs = append(errs, fmt.Errorf("sensitivity %s, all_lines: %w", s.Name, err))
			}
		}
		finPath, shF := s.Financials, sh
		switch {
		case s.changesAssets() && finPath == "" && o.Financials == "none":
			// Only the financial statements read the asset portfolios.
			errs = append(errs, fmt.Errorf("sensitivity %s: portfolios, all_portfolios and strategy change the asset portfolios, which only the financial statements read, and this run has no financials: give the sensitivity its own financials, or run with financials", s.Name))
		case s.changesAssets():
			pool, notes, err := sr.assetPool(o, sh)
			if err != nil {
				errs = append(errs, fmt.Errorf("sensitivity %s: %w", s.Name, err))
				finPath = ""
			} else {
				shF.pool, sr.notes, sr.pool = pool, append(sr.notes, notes...), pool
				if finPath == "" {
					finPath = o.Financials
				}
			}
		}
		if finPath != "" {
			cfg, err := shF.loadFinancials(finPath)
			if err == nil && s.changesAssets() && cfg.Assets == nil {
				err = fmt.Errorf("%s does not read the projection's asset portfolios (it needs investment_income: asset_portfolio), so portfolios, all_portfolios and strategy change nothing", finPath)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("sensitivity %s, financials: %w", s.Name, err))
			} else {
				sr.finCfg = cfg
				shF.finCfg = cfg
				shF.recordFinancials()
				// A line crediting the earned rate depends on the financials.
				shS := sh
				shS.finCfg, shS.overlays = cfg, sr.overlays
				for _, line := range lines {
					l := line
					if over, ok := sr.project[line.Name]; ok {
						l = over
					}
					if basis, err := assumptions.LoadBasisWith(l.Assumptions, shS.basisOptions(line)); err == nil && basis.PolicyLoans != nil {
						if err := cfg.CheckLoans(); err != nil { // policy loans: not yet with an asset portfolio
							errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", s.Name, line.Name, err))
						}
					}
				}
				for _, line := range lines {
					if _, ok := sr.project[line.Name]; ok {
						continue
					}
					pl, err := prepareLine(line, shS)
					if err != nil { // on the sensitivity's financials
						errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", s.Name, line.Name, err))
						continue
					}
					if pl.engine.ReadsEarnedRate() && !readsPool(pl.basis, shS.finCfg) {
						sr.project[line.Name] = line
					}
				}
			}
		}
		// A line reading the asset pool's earned rate depends on every
		// line's cash flows and the pool: projected again whenever the
		// sensitivity changes anything.
		if len(sr.project) > 0 || sr.finCfg != nil {
			shS := sh
			if sr.finCfg != nil {
				shS.finCfg = sr.finCfg
			}
			shS.overlays = sr.overlays
			for _, line := range lines {
				if _, ok := sr.project[line.Name]; ok {
					continue
				}
				basis, err := assumptions.LoadBasisWith(line.Assumptions, shS.basisOptions(line))
				if err != nil {
					errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", s.Name, line.Name, err))
					continue
				}
				if readsPool(basis, shS.finCfg) {
					sr.project[line.Name] = line
					sr.portfolio[line.Name] = true
				}
			}
		}
		if len(errs) == failed { // the lines' keys decide (senskeys.go)
			if err := sr.decide(keys, lines); err != nil {
				errs = append(errs, fmt.Errorf("sensitivity %s: %w", s.Name, err))
			}
		}
		errs = append(errs, sr.checkRecords(o, sh, lines)...)
		names := make([]string, 0, len(sr.project))
		for n := range sr.project {
			names = append(names, n)
		}
		slices.Sort(names)
		sh.inputs.setSensitivityLines(s.Name, names)
		out = append(out, sr)
	}
	return out, errors.Join(errs...)
}

// inheritOverrides lays a parent's override over each of its linked
// new-sales lines in the run that the sensitivity does not name: the
// override file's own keys (not its base) over the linked line's
// assumptions, so a key both set takes the override's value and the linked
// line's other differences are kept. A linked line the sensitivity names
// takes its own entry only.
func (sr *sensitivityRun) inheritOverrides(sh shared, lines []projection.Line) []error {
	var errs []error
	for _, line := range lines {
		if line.NewSalesOf == "" || slices.Contains(sr.LineOrder, line.Name) {
			continue
		}
		override, ok := sr.Lines[line.NewSalesOf]
		if _, loaded := sr.project[line.NewSalesOf]; !ok || !loaded {
			continue
		}
		if sr.overlays == nil {
			sr.overlays = map[string]lineOverlay{}
		}
		sr.inherited[line.Name] = override
		sr.overlays[line.Name] = lineOverlay{layers: []yamlx.Layer{ownKeysLayer(override)}, sensitivity: sr.Name}
		shS := sh
		shS.overlays = sr.overlays
		basis, err := loadBasis(line, shS)
		if err != nil {
			errs = append(errs, fmt.Errorf("sensitivity %s, line %s (the override of %s): %w", sr.Name, line.Name, line.NewSalesOf, err))
			continue
		}
		sr.operators[line.Name] = basis.Operators
		sr.project[line.Name] = line
	}
	return errs
}

// checkRecords prepares each line the sensitivity re-projects on the
// sensitivity's own basis and reads its in-force records against it, so a
// record the sensitivity's basis refuses (the secondary guarantee fields on
// a guarantees-off basis) fails before the base run writes anything. With
// reject_rows such a record is rejected when it is read, so is not checked
// here.
func (sr *sensitivityRun) checkRecords(o Options, sh shared, lines []projection.Line) []error {
	shS := sh
	if sr.finCfg != nil {
		shS.finCfg = sr.finCfg
	}
	shS.overlays, shS.sensitivity = sr.overlays, sr.Name
	var errs []error
	for _, line := range lines {
		over, ok := sr.project[line.Name]
		if !ok {
			continue
		}
		pl, err := prepareLine(over, shS)
		if err != nil { // only the lines that loaded are in sr.project
			errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", sr.Name, line.Name, err))
			continue
		}
		if pl.plan != nil || o.RejectRows {
			continue
		}
		if err := pl.checkRecords(shS); err != nil {
			errs = append(errs, fmt.Errorf("sensitivity %s, line %s: %w", sr.Name, line.Name, err))
		}
	}
	return errs
}

// inChain reports whether path is one of the files (as absolute paths).
func inChain(files []string, path string) bool {
	want, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	for _, f := range files {
		if abs, err := filepath.Abs(f); err == nil && abs == want {
			return true
		}
	}
	return false
}

// runSensitivities runs each sensitivity after the base run (base) and
// writes sensitivity_summary.csv. A sensitivity that fails while it runs
// fails alone (see the top of this file).
func runSensitivities(ctx context.Context, o Options, sh shared, lines []projection.Line, base *scenarioResults, sens []*sensitivityRun, began time.Time) error {
	w := o.Log
	var summary *sensitivitySummary
	if o.Out != "" {
		var err error
		if summary, err = newSensitivitySummary(filepath.Join(o.Out, "sensitivity_summary.csv"), rejectedByLine(base.info[base.nums[0]]) != nil,
			anyChargebacks(base.company[base.nums[0]])); err != nil {
			return err
		}
		defer summary.abort() // finished by close at the end; dropped on an error
		if err := summary.write("base", base, base, lines, nil); err != nil {
			return err
		}
	}
	var failed []sensitivityFailure
	for _, s := range sens {
		if err := ctx.Err(); err != nil {
			return err
		}
		fmt.Fprintf(w, "\n== sensitivity %s\n", s.Name)
		var names []string
		for _, l := range lines {
			if over, ok := s.project[l.Name]; ok {
				names = append(names, l.Name)
				if _, ok := s.overlays[l.Name]; ok {
					on := over.Assumptions
					if s.AllLines != "" {
						on = s.AllLines + " over " + on
					}
					if inh := s.inherited[l.Name]; inh != "" {
						on = inh + " (its own keys: the override of " + l.NewSalesOf + ") over " + on
					} else if o := s.Lines[l.Name]; o != "" {
						on = o + " over " + on
					}
					fmt.Fprintf(w, "line        %s  %s\n", l.Name, on)
				} else if chain := s.chain[l.Name]; chain != nil {
					fmt.Fprintf(w, "line        %s  %s\n", l.Name, strings.Join(chain, " extends "))
				} else if s.portfolio[l.Name] {
					fmt.Fprintf(w, "line        %s  on its own assumptions (%s): it reads the asset pool's earned rate\n", l.Name, over.Assumptions)
				} else if _, ok := s.Plans[l.Name]; !ok {
					fmt.Fprintf(w, "line        %s  on its own assumptions (%s): it credits the earned rate\n", l.Name, over.Assumptions)
				}
				if plan, ok := s.Plans[l.Name]; ok {
					fmt.Fprintf(w, "line        %s  sales plan %s\n", l.Name, plan)
				}
				if ops := s.operators[l.Name]; len(ops) > 0 {
					fmt.Fprintf(w, "operators   %s  %s\n", l.Name, strings.Join(ops, "; "))
				}
			}
		}
		for _, n := range s.notes {
			fmt.Fprintf(w, "note        %s\n", n)
		}
		if s.finCfg != nil {
			fmt.Fprintf(w, "financials  %s  (%s, sha256 %.12s)\n", s.finCfg.IncomeBasis(), strings.Join(s.finCfg.SourceFiles, " extends "), s.finCfg.SourceSHA256)
			if s.changesAssets() {
				printPool(w, s.finCfg.Assets, nil)
				sh.inputs.noteAbsent(poolAbsent(s.finCfg.Assets)...)
			}
		}
		for _, l := range lines {
			if why, ok := s.reason[l.Name]; ok {
				fmt.Fprintf(w, "line        %s  projected (%s)\n", l.Name, why)
			} else {
				fmt.Fprintf(w, "line        %s  reused\n", l.Name)
			}
		}
		so := o
		var watch *outputWatch
		stopWatch := func() {}
		var before map[string]bool // the sensitivity's folders that existed before it ran
		if o.Out != "" {
			so.Out = filepath.Join(o.Out, "sensitivities", s.Name)
			before = existing(append(foldersUnder(so.Out), filepath.Dir(so.Out))...)
			watch, stopWatch = watchOutputs(so.Out)
		}
		shS := sh
		if s.finCfg != nil {
			shS.finCfg = s.finCfg
		}
		shS.overlays, shS.sensitivity = s.overlays, s.Name
		// The lines written: those re-projected, and those whose folder is
		// written from the base's result (rewrite).
		written := maps.Clone(s.project)
		maps.Copy(written, s.rewrite)
		// The labels' reserve rates are the sensitivity's lines' own.
		projected := make([]projection.Line, len(lines))
		for i, l := range lines {
			projected[i] = l
			if over, ok := written[l.Name]; ok {
				projected[i] = over
			}
		}
		shS.bindReserves(projected)
		var res *scenarioResults
		var err error
		if strings.TrimSpace(o.Scenarios) != "" {
			res, err = runSensitivityScenarios(ctx, so, shS, lines, base, s, written)
		} else {
			res, err = runSingle(ctx, so, shS, lines, written, base, began)
		}
		stopWatch()
		if err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil { // stopped by the user: at once
				return fmt.Errorf("sensitivity %s: %w", s.Name, err)
			}
			fmt.Fprintf(w, "sensitivity %s failed: %v\nno results are written for it, and sensitivity_summary.csv leaves it out\n", s.Name, err)
			failed = append(failed, sensitivityFailure{name: s.Name, err: err})
			if watch != nil { // what this run wrote into its folder, and nothing else there
				existed := maps.Clone(before)
				for _, d := range foldersUnder(so.Out) {
					existed[d] = before[d]
				}
				if err := watch.remove(existed); err != nil {
					return err
				}
			}
			continue
		}
		if summary != nil {
			if err := summary.write(s.Name, res, base, lines, s); err != nil {
				return err
			}
		}
		fmt.Fprintf(w, "sensitivity %s done\n", s.Name)
	}
	if summary != nil {
		if err := summary.close(); err != nil {
			return err
		}
		fmt.Fprintln(w, "\nwrote each sensitivity's results to", filepath.Join(o.Out, "sensitivities", "<name>"), "and a summary to", filepath.Join(o.Out, "sensitivity_summary.csv"))
	}
	if len(failed) > 0 {
		err := &sensitivitiesFailed{of: len(sens), failed: failed}
		fmt.Fprintf(w, "\n%v\n", err)
		return err
	}
	return nil
}

// sensitivityFailure is a sensitivity that failed while it ran, and why.
type sensitivityFailure struct {
	name string
	err  error
}

// sensitivitiesFailed is the error of a run whose sensitivities failed
// while they ran (of them, in run order): "2 of 6 sensitivities failed:
// lapse_up_10: ...; mort_up_10: ...", each with its error's first line
// (an internal error's stack stays in the run log). It unwraps to each
// failure's error.
type sensitivitiesFailed struct {
	of     int
	failed []sensitivityFailure
}

func (e *sensitivitiesFailed) Error() string {
	parts := make([]string, len(e.failed))
	for i, f := range e.failed {
		first, _, _ := strings.Cut(f.err.Error(), "\n")
		parts[i] = f.name + ": " + first
	}
	return fmt.Sprintf("%d of %d sensitivities failed: %s", len(e.failed), e.of, strings.Join(parts, "; "))
}

func (e *sensitivitiesFailed) Unwrap() []error {
	out := make([]error, len(e.failed))
	for i, f := range e.failed {
		out[i] = f.err
	}
	return out
}

// foldersUnder is dir and every folder under it that exists now (none
// when dir does not exist).
func foldersUnder(dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			out = append(out, filepath.Clean(p))
		}
		return nil
	})
	return out
}

// runSensitivityScenarios runs a sensitivity on the run's scenarios,
// writing the lines in written (its re-projected lines and its rewrite).
func runSensitivityScenarios(ctx context.Context, o Options, sh shared, lines []projection.Line, base *scenarioResults, s *sensitivityRun, written map[string]projection.Line) (*scenarioResults, error) {
	set := scenarioSet{out: o.Out, nums: base.nums, lines: lines, project: map[string]*preparedLine{}, reuse: base, periodStarts: base.periodStarts}
	top := maxOf(base.nums)
	for _, line := range lines {
		over, ok := written[line.Name]
		if !ok {
			continue
		}
		pl, err := prepareLine(over, sh)
		if err != nil {
			return nil, lineErr(line.Name, err)
		}
		if readsScenarios(pl) && top > pl.engine.Scenarios() {
			return nil, fmt.Errorf("line %s: scenario %d is not in %s (it has %d)", line.Name, top, pl.engine.ScenarioFile(), pl.engine.Scenarios())
		}
		set.project[line.Name] = pl
	}
	return set.run(ctx, o, sh, keepSummary)
}

// sensitivityCols are the summary's value columns: the summary measures
// (summarymeasures.go) and the company's end surplus. Those from
// pv_premiums (deltaFrom) have a _delta and _delta_pct against the base.
var sensitivityCols = []string{"records", "policies", "pv_premiums", "pv_death_benefits", "pv_surrenders", "pv_expenses", "pv_commissions",
	"pv_option_budget", "pv_outgo_less_premiums", "opening_reserve", "pv_net_after_reinsurance", "opening_reserve_net_of_all_reinsurance", "end_capital_and_surplus",
	"pv_new_loans", "pv_loan_netting", "pv_loan_write_off", "pv_guarantee_cost", "end_guaranteed_zero_av_inforce", "horizon_inforce", "horizon_account_value",
	"opening_reserve_net_of_coinsurance",
	"pv_annuity_payments", "pv_annuitizations", "pv_total_outgo", "end_inforce", "opening_cash_value"}

// deltaFrom is the first column with deltas: every PV, the reserve and the
// surplus.
const deltaFrom = 2

// sensitivitySummary writes sensitivity_summary.csv: for each sensitivity
// (the base first), scenario and line, and ALL, the PVs, opening reserve
// and end surplus, and their changes from the base row of the same scenario
// and line. The rows are held until close, which writes the header and
// them: the optional columns are there when any run written needs them.
type sensitivitySummary struct {
	csvOut
	base map[string][]string // the base row's values, by scenario/line
	// rejected adds a rejected_records column, for a run (the base or a
	// sensitivity) that rejected in-force rows.
	rejected bool
	// chargebacks adds pv_commission_chargebacks, pv_commissions_net and
	// their _delta, last, for a run (the base or a sensitivity) with
	// commission chargebacks (chargeback_output.go); cbBase is the base
	// rows' values, by scenario/line.
	chargebacks bool
	cbBase      map[string][]string
	rows        []summaryLine
}

// summaryLine is one row of sensitivity_summary.csv before the optional
// columns are chosen: its fixed columns, its rejected rows, and its
// chargeback values with their deltas, side by side.
type summaryLine struct {
	fixed    []string
	rejected int
	cb       []string
}

// newSensitivitySummary starts the file; rejected and chargebacks add their
// columns from the start (the base run's), and a sensitivity that needs one
// adds it as it is written.
func newSensitivitySummary(path string, rejected, chargebacks bool) (*sensitivitySummary, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	out, err := newCSVOut(path)
	if err != nil {
		return nil, err
	}
	return &sensitivitySummary{csvOut: out, base: map[string][]string{}, rejected: rejected, chargebacks: chargebacks, cbBase: map[string][]string{}}, nil
}

// write adds a run's rows: res is the sensitivity's results (the base's for
// the base rows, where s is nil).
func (s *sensitivitySummary) write(name string, res, base *scenarioResults, lines []projection.Line, sr *sensitivityRun) error {
	ff := ff6
	for _, sc := range res.nums {
		scText := ""
		if sc != 0 {
			scText = strconv.Itoa(sc)
		}
		surplus := map[string]string{}
		for g, x := range res.surplus[sc] {
			surplus[g] = ff(x)
		}
		groups := make([]string, 0, len(lines)+1)
		for _, l := range lines {
			groups = append(groups, l.Name)
		}
		groups = append(groups, projection.TotalGroup)
		count := rejectedByLine(res.info[sc])
		s.rejected = s.rejected || count != nil
		s.chargebacks = s.chargebacks || anyChargebacks(res.company[sc])
		for _, k := range groups {
			g := res.company[sc].Groups[k]
			vals := summaryRow(sensitivityCols, g, func(name string) string {
				if name == "end_capital_and_surplus" {
					return surplus[k]
				}
				panic("runner: sensitivity_summary.csv has no column " + name)
			})
			reproj, ext, basisName := "Y", "", "(all lines)"
			if b := res.basisOf[k]; b != nil {
				basisName = b.Name
			}
			if sr != nil {
				_, re := sr.project[k]
				reproj = yn(re)
				if k == projection.TotalGroup {
					reproj = yn(len(sr.project) > 0)
				}
				if _, named := sr.Lines[k]; named {
					ext = yn(sr.extendsBase[k])
				}
			}
			row := append([]string{name, scText, projection.GroupLabel(k), reproj, ext, basisName}, vals...)
			key := scText + "/" + k
			if sr == nil {
				s.base[key] = vals
				row = append(row, make([]string, 2*(len(sensitivityCols)-deltaFrom))...)
			} else {
				bv := s.base[key]
				var deltas, pcts []string
				for i := deltaFrom; i < len(vals); i++ {
					d, p := delta(vals[i], bv[i])
					deltas, pcts = append(deltas, d), append(pcts, p)
				}
				row = append(append(row, deltas...), pcts...)
			}
			line := summaryLine{fixed: row}
			if count != nil {
				line.rejected = count(k)
			}
			vs := measureValues(chargebackMeasures, g)
			if sr == nil {
				s.cbBase[key] = vs
			}
			for i, v := range vs {
				d := ""
				if sr != nil {
					d, _ = delta(v, s.cbBase[key][i])
				}
				line.cb = append(line.cb, v, d)
			}
			s.rows = append(s.rows, line)
		}
	}
	return nil
}

// close writes the header, with the optional columns any run needed, and
// the rows, and finishes the file.
func (s *sensitivitySummary) close() error {
	if s.closed {
		return nil
	}
	head := append([]string{"sensitivity", "scenario", "line", "reprojected", "extends_line_base", "basis_name"}, sensitivityCols...)
	for _, c := range sensitivityCols[deltaFrom:] {
		head = append(head, c+"_delta")
	}
	for _, c := range sensitivityCols[deltaFrom:] {
		head = append(head, c+"_delta_pct")
	}
	if s.rejected {
		head = append(head, "rejected_records")
	}
	if s.chargebacks {
		for _, c := range measureNames(chargebackMeasures) {
			head = append(head, c, c+"_delta")
		}
	}
	s.w.Write(head)
	for _, r := range s.rows {
		row := r.fixed
		if s.rejected {
			row = append(row, strconv.Itoa(r.rejected))
		}
		if s.chargebacks {
			row = append(row, r.cb...)
		}
		s.w.Write(row)
	}
	s.rows = nil
	return s.csvOut.close()
}

// delta is a value's change from the base, and that as a share of the base
// (blank when the base is 0, or either is blank).
func delta(v, base string) (string, string) {
	x, err1 := strconv.ParseFloat(v, 64)
	b, err2 := strconv.ParseFloat(base, 64)
	if err1 != nil || err2 != nil {
		return "", ""
	}
	d := fixed(x-b, 6)
	if b == 0 {
		return d, ""
	}
	return d, strconv.FormatFloat((x-b)/b, 'f', 8, 64)
}

// SensitivitiesFileShape is a zero value of the struct a sensitivities file
// decodes into, for the GUI's document schema (which reads its yaml tags).
func SensitivitiesFileShape() any { return sensitivitiesFile{} }
