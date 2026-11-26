package gui

// The starter asset portfolio (spec 16c; spec 19 puts it in 18a's shape): a
// model with no asset portfolio starts from a small one of the GUI's own,
// embedded here (starter/: assets/, formats/assets/ and strategies/), since
// the exe ships alone. It is not the shipped starter model's (SM4: the
// starter, examples/starter/model/, holds its own portfolios); its source
// is the old ALM example, frozen in testdata/examples_legacy/alm/, which
// TestStarterAssetsMatchExample keeps it equal to.
//
//	POST /api/assets/starter   copies it beside the model and lists it there
//
// It copies the files to the same places beside the model, refusing when
// one is there already: the holdings (their maturity dates moved by the
// months from the starter's valuation date to the projection's, so they
// keep their terms), their bond holdings format, the portfolio assumptions,
// the strategy, its spreads and the starter's curve. The model lists the
// portfolio (starter) and the strategy (starter_fixed); the run selects the
// strategy (and the portfolio, when it lists its portfolios) and its
// financials earn the portfolio's income (investment_income:
// asset_portfolio, the opening assets scaled to the liabilities plus
// surplus; nier removed). The cash account and floaters read the 3-month
// rate: when the projection names no interest rate scenarios, the model
// names the starter's curve (refused, everything undone, when a line still
// names its own: the deprecated per-block keys; actuarigo
// upgrade-scenarios moves them). The portfolio and strategy are then checked
// as a run reads them; if they do not load, every change is undone and the
// errors answered.

import (
	"bytes"
	"embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

//go:embed all:starter
var starterFS embed.FS

// starterDir is the embedded starter's folder, starterDate its holdings'
// valuation date as shipped, and the names of its portfolio, strategy and
// asset class.
const (
	starterDir       = "starter"
	starterDate      = "2026-01-31"
	starterPortfolio = "starter"
	starterStrategy  = "starter_fixed"
	starterClass     = "Bonds"
)

// starterFiles are the embedded starter's files, relative to its folder
// (and to the model's), in order.
func starterFiles() ([]string, error) {
	var out []string
	err := fs.WalkDir(starterFS, starterDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		out = append(out, strings.TrimPrefix(p, starterDir+"/"))
		return nil
	})
	return out, err
}

// starterAssets answers {ok, errors, changed}.
func (s *Server) starterAssets(r *http.Request) (any, error) {
	changed, err := s.startPortfolio()
	if err != nil {
		return map[string]any{"ok": false, "errors": uiTexts(err), "changed": []string{}}, nil
	}
	return map[string]any{"ok": true, "errors": []string{}, "portfolio": starterPortfolio, "changed": changed}, nil
}

func (s *Server) startPortfolio() ([]string, error) {
	run := s.prefs.RunFile
	rf, err := loadRunFileOrDefault(run)
	if err != nil {
		return nil, err
	}
	if rf.Financials == "" || rf.Financials == "none" {
		return nil, errors.New("this run has no financial statements: choose a financials file on Projections › Settings first")
	}
	fin := resolve(filepath.Dir(run), rf.Financials)
	if !s.files().Exists(fin) {
		return nil, fmt.Errorf("the run's financials file %s does not exist", fin)
	}
	model, proj := s.modelPath(), s.runProjectionPath()
	set, err := projection.LoadSettings(proj)
	if err != nil {
		return nil, fmt.Errorf("the projection does not load: %w", err)
	}
	ps, ss, err := modelAssets(s.files(), model)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(ps, func(p portfolioForm) bool { return p.Name == starterPortfolio }) {
		return nil, fmt.Errorf("the model has a portfolio %s already", starterPortfolio)
	}
	if slices.ContainsFunc(ss, func(x strategyForm) bool { return x.Name == starterStrategy }) {
		return nil, fmt.Errorf("the model has a strategy %s already", starterStrategy)
	}
	dir := filepath.Dir(model)
	names, err := starterFiles()
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if p := filepath.Join(dir, filepath.FromSlash(n)); s.files().Exists(p) {
			return nil, fmt.Errorf("%s already exists: move it away first, or use New portfolio… instead", p)
		}
	}

	// Undo puts back what was changed, should the result not load.
	type was struct {
		path string
		raw  []byte // nil: the file was new
	}
	var done []was
	undo := func() {
		for i := len(done) - 1; i >= 0; i-- {
			if done[i].raw == nil {
				s.files().Remove(done[i].path)
			} else {
				s.files().Write(done[i].path, done[i].raw)
			}
		}
	}
	keep := func(p string) {
		raw, err := s.files().Read(p)
		if err != nil {
			raw = nil
		}
		done = append(done, was{p, raw})
	}
	fail := func(err error) ([]string, error) {
		undo()
		return nil, err
	}

	var changed []string
	for _, n := range names {
		raw, err := starterFS.ReadFile(path.Join(starterDir, n))
		if err != nil {
			return fail(err)
		}
		if n == "assets/holdings.csv" {
			if raw, err = shiftMaturities(raw, set.ValuationDate); err != nil {
				return fail(err)
			}
		}
		p := filepath.Join(dir, filepath.FromSlash(n))
		done = append(done, was{p, nil})
		if err := s.files().Write(p, raw); err != nil {
			return fail(err)
		}
		changed = append(changed, p)
	}
	keep(model)
	ps = append(ps, portfolioForm{Name: starterPortfolio, Tags: []string{starterPortfolio}, Assumptions: "assets/portfolio_assumptions.yaml",
		Classes: []classForm{{Name: starterClass, Type: assets.ClassBonds, File: "assets/holdings.csv", Layout: "formats/assets/starter_bonds.yaml", Assumptions: "assets/bonds_assumptions.yaml"}}})
	if err := s.writePortfolios(model, ps); err != nil {
		return fail(err)
	}
	if err := s.writeStrategies(model, append(ss, strategyForm{Name: starterStrategy, File: "strategies/" + starterStrategy + ".yaml"})); err != nil {
		return fail(err)
	}
	namedCurve := set.InterestRates == nil
	if namedCurve {
		if err := s.changeDoc(docProjection, model, func(v map[string]any) {
			v["scenarios.interest"] = "assets/interest_scenarios.yaml"
		}); err != nil {
			return fail(err)
		}
	}
	changed = append(changed, model)
	keep(run)
	if err := s.changeDoc(docRun, run, func(v map[string]any) {
		if st, _ := v["strategy"].(string); st == "" || st == "none" {
			v["strategy"] = starterStrategy
		}
		if l, _ := v["portfolios"].([]any); len(l) > 0 {
			v["portfolios"] = append(l, starterPortfolio)
		}
	}); err != nil {
		return fail(err)
	}
	changed = append(changed, run)
	keep(fin)
	if err := s.changeDoc(docFinancials, fin, func(v map[string]any) {
		v["investment_income"] = financials.IncomeAssetPortfolio
		v["nier"] = nil // the loader takes it with investment_income: nier only
		if v["opening_assets.scale_to"] == nil {
			v["opening_assets.scale_to"] = assets.ScaleLiabilitiesPlusSurplus
		}
	}); err != nil {
		return fail(err)
	}
	changed = append(changed, fin)
	// Checked as the run reads them: the portfolio alone, the strategy on
	// its rating scheme, the financials.
	set, err = projection.LoadSettings(proj)
	if err != nil {
		return fail(fmt.Errorf("the projection does not load: %w", err))
	}
	// A curve named for the model reaches every line: one that names its
	// own (the deprecated per-block keys) no longer loads.
	if namedCurve && set.HasScenarios() {
		opts := assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: set.IndexLevels, ScenarioFromProjection: true}
		for _, l := range set.Lines {
			if l.Assumptions == "" {
				continue
			}
			if _, err := assumptions.LoadBasisWith(l.Assumptions, opts); err != nil && strings.Contains(err.Error(), "projection.scenarios") {
				return fail(fmt.Errorf("the starter's cash and floaters need the projection's interest rate scenarios, and %s's assumptions use an older key for their own (%w): run actuarigo upgrade-scenarios to move it, then start again", l.Name, err))
			}
		}
	}
	if row := summarizePortfolio(s.files(), dir, ps[len(ps)-1], &set); len(row.Errors) > 0 {
		return fail(errors.New(strings.Join(row.Errors, "\n")))
	}
	if _, err := checkStrategyFile(filepath.Join(dir, "strategies", starterStrategy+".yaml"), assets.RatingsLetters, &set); err != nil {
		return fail(err)
	}
	if err := s.checkInRun(docFinancials, fin); err != nil {
		return fail(err)
	}
	return changed, nil
}

// shiftMaturities moves the starter holdings' maturity dates by the months
// from the starter's valuation date to to, a month-end staying a month-end.
func shiftMaturities(raw []byte, to time.Time) ([]byte, error) {
	from, _ := time.Parse(yamlx.DateLayout, starterDate)
	months := (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
	if months == 0 {
		return raw, nil
	}
	cr := yamlx.NewCSVReader(bytes.NewReader(raw))
	var out bytes.Buffer
	cw := csv.NewWriter(&out)
	col := -1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if col < 0 {
			for i, h := range rec {
				if h == "maturity_date" {
					col = i
				}
			}
			if col < 0 {
				return nil, errors.New("the starter holdings have no maturity_date")
			}
		} else if d, err := time.Parse(yamlx.DateLayout, rec[col]); err == nil {
			rec[col] = addMonths(d, months).Format(yamlx.DateLayout)
		}
		cw.Write(rec)
	}
	cw.Flush()
	return out.Bytes(), cw.Error()
}

// addMonths is d moved by n months, its day kept (at most the month's
// last), a month-end staying one.
func addMonths(d time.Time, n int) time.Time {
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	day := d.Day()
	if day > last || d.AddDate(0, 0, 1).Day() == 1 {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC)
}
