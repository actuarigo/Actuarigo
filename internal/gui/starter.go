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
// It copies the files to the same places beside the model. When one is there
// already (kept when an earlier starter was removed) it writes nothing and
// answers which (keptfiles.go); the page then asks for the kept files, used
// as they are with the missing ones copied again (offered only when they are
// an earlier starter's and no portfolio reads them: usableStarter), or for a
// new folder's name (starterReq). The files are the holdings (their maturity dates moved by the
// months from the starter's valuation date to the projection's, so they
// keep their terms), their bond holdings format, the portfolio assumptions,
// the strategy, its spreads and the starter's curve. The model lists the
// portfolio (starter) and the strategy (starter_fixed); the run selects the
// strategy (and the portfolio, when it lists its portfolios) and its
// financials earn the portfolio's income (investment_income:
// asset_portfolio, the opening assets scaled to the liabilities plus
// surplus; nier removed). The cash account and floaters read the 3-month
// rate: when the projection names no interest rate scenarios, the model
// names the starter's curve. The portfolio and strategy are then checked
// as a run reads them; if they do not load, every change is undone and the
// errors answered.

import (
	"bytes"
	"cmp"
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
	starterFormat    = "formats/assets/starter_bonds.yaml"
	starterHoldings  = "assets/holdings.csv"
	starterCurve     = "assets/interest_scenarios.yaml"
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

// starterReq is the page's choice when the starter's files are there
// already: UseKept uses them, Name copies the starter into the folder Name.
type starterReq struct {
	UseKept bool   `json:"use_kept"`
	Name    string `json:"name"`
}

// starterAssets answers {ok, errors, changed}, or the files kept.
func (s *Server) starterAssets(r *http.Request) (any, error) {
	return postChange(r, func(req starterReq) (map[string]any, error) {
		changed, err := s.startPortfolio(req)
		return map[string]any{"ok": true, "errors": []string{}, "portfolio": starterPortfolio, "changed": changed}, err
	})
}

// starterPlace is where the starter's file n goes beside the model: its own
// place, or, copied under a name, that folder; the holdings format stays in
// formats/assets/, where File formats lists it, with the name in its own.
func starterPlace(name, n string) string {
	if name == "" {
		return n
	}
	if n == starterFormat {
		return path.Join(path.Dir(n), name+"_bonds.yaml")
	}
	return path.Join(name, n)
}

// usableStarter reports whether the files kept, relative to dir, can be the
// starter's again. None may be read by a portfolio of the model: its assets
// would count twice. And they must be what an earlier starter left, not the
// user's own files of the same names: one of the two files only the starter
// names is among them, and the holdings, when kept, still hold one of its
// assets (they may have been edited since).
func usableStarter(files Files, dir string, ps []portfolioForm, kept []string, name string) bool {
	is := func(n string) bool { return slices.Contains(kept, starterPlace(name, n)) }
	if !is(starterFormat) && !is("strategies/"+starterStrategy+".yaml") {
		return false
	}
	for _, p := range ps {
		reads := []string{p.Assumptions}
		for _, f := range append(p.holdings(), p.cashflows()...) {
			reads = append(reads, f.File, f.Layout)
		}
		for _, c := range p.Classes {
			reads = append(reads, c.Assumptions)
		}
		for _, r := range reads {
			if r != "" && slices.ContainsFunc(kept, func(k string) bool {
				return yamlx.SamePath(files.Stat, layoutRef(dir, r), resolve(dir, k))
			}) {
				return false
			}
		}
	}
	if !is(starterHoldings) {
		return true
	}
	raw, err := files.Read(resolve(dir, starterPlace(name, starterHoldings)))
	if err != nil {
		return false
	}
	shipped, err := starterFS.ReadFile(path.Join(starterDir, starterHoldings))
	if err != nil {
		return false
	}
	own := starterAssetKeys(shipped)
	return slices.ContainsFunc(starterAssetKeys(raw), func(k string) bool { return slices.Contains(own, k) })
}

// starterAssetKeys are the assets of a holdings file in the starter's
// columns, each by its id, coupon type and rate; none in other columns.
func starterAssetKeys(raw []byte) []string {
	rows, err := yamlx.NewCSVReader(bytes.NewReader(raw)).ReadAll()
	if err != nil || len(rows) == 0 {
		return nil
	}
	cols := []int{slices.Index(rows[0], "asset_id"), slices.Index(rows[0], "coupon_type"), slices.Index(rows[0], "coupon_rate")}
	if slices.Contains(cols, -1) {
		return nil
	}
	var out []string
	for _, r := range rows[1:] {
		out = append(out, r[cols[0]]+","+r[cols[1]]+","+r[cols[2]])
	}
	return out
}

func (s *Server) startPortfolio(req starterReq) ([]string, error) {
	run := s.prefs.RunFile
	rf, err := loadRunFileOrDefault(run)
	if err != nil {
		return nil, err
	}
	if rf.Financials == "" || rf.Financials == "none" {
		return nil, errors.New("this run has no financial statements: choose a statements file under Statements, with Advanced on, on the projection's page first")
	}
	fin := resolve(filepath.Dir(run), rf.Financials)
	if !s.files().Exists(fin) {
		return nil, fmt.Errorf("the run's financials file %s does not exist", fin)
	}
	model, proj := s.modelPath(), s.runProjectionPath()
	if req.Name != "" && !productName.MatchString(req.Name) {
		return nil, errors.New("the folder's name may use only letters, digits, _ and -")
	}
	ps, ss, err := modelAssets(s.files(), model)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(ps, func(p portfolioForm) bool { return p.Name == starterPortfolio }) {
		return nil, fmt.Errorf("the model has a portfolio %s already", starterPortfolio)
	}
	dir := filepath.Dir(model)
	names, err := starterFiles()
	if err != nil {
		return nil, err
	}
	// A strategy of the starter's name still in the model stays as it is.
	hasStrategy := slices.ContainsFunc(ss, func(x strategyForm) bool { return x.Name == starterStrategy })
	if hasStrategy {
		names = slices.DeleteFunc(names, func(n string) bool { return n == "strategies/"+starterStrategy+".yaml" })
	}
	place := func(name, n string) string { return filepath.Join(dir, filepath.FromSlash(starterPlace(name, n))) }
	keptUnder := func(name string) ([]string, error) {
		paths := make([]string, len(names))
		for i, n := range names {
			paths[i] = place(name, n)
		}
		return keptOf(s.files(), dir, paths...)
	}
	kept, err := keptUnder(req.Name)
	if err != nil {
		return nil, err
	}
	usable := usableStarter(s.files(), dir, ps, kept, req.Name)
	if len(kept) > 0 && !(req.UseKept && usable) {
		free := freeName(cmp.Or(req.Name, starterPortfolio), func(n string) bool {
			got, err := keptUnder(n)
			return (err != nil || len(got) == 0) && !s.files().Exists(filepath.Join(dir, n))
		})
		return nil, &keptFiles{Files: kept, Name: free, Usable: usable}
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
	copyFile := func(n string, change func([]byte) ([]byte, error)) error {
		p := place(req.Name, n)
		if slices.Contains(kept, relTo(dir, p)) {
			return nil // used as it is
		}
		raw, err := starterFS.ReadFile(path.Join(starterDir, n))
		if err == nil && change != nil {
			raw, err = change(raw)
		}
		if err != nil {
			return err
		}
		if err := s.files().WriteNew(p, raw); err != nil {
			return err
		}
		done = append(done, was{p, nil})
		changed = append(changed, p)
		return nil
	}
	for _, n := range names {
		if n == starterHoldings {
			continue // after the projection's date is read
		}
		if err := copyFile(n, nil); err != nil {
			return fail(err)
		}
	}
	// Read only now: a projection that still names the starter's curve loads
	// again once a missing file of it is back.
	set, err := projection.LoadSettings(proj)
	if err != nil {
		return fail(fmt.Errorf("the projection does not load: %w", err))
	}
	if err := copyFile(starterHoldings, func(raw []byte) ([]byte, error) { return shiftMaturities(raw, set.ValuationDate) }); err != nil {
		return fail(err)
	}
	at := func(n string) string { return starterPlace(req.Name, n) }
	keep(model)
	ps = append(ps, portfolioForm{Name: starterPortfolio, Tags: []string{starterPortfolio}, Assumptions: at("assets/portfolio_assumptions.yaml"),
		Classes: []classForm{{Name: starterClass, Type: assets.ClassBonds, File: at(starterHoldings), Layout: at(starterFormat), Assumptions: at("assets/bonds_assumptions.yaml")}}})
	if err := s.writePortfolios(model, ps); err != nil {
		return fail(err)
	}
	if !hasStrategy {
		if err := s.writeStrategies(model, append(ss, strategyForm{Name: starterStrategy, File: at("strategies/" + starterStrategy + ".yaml")})); err != nil {
			return fail(err)
		}
	}
	namedCurve := set.InterestRates == nil
	if namedCurve {
		if err := s.changeDoc(docProjection, model, func(v map[string]any) {
			v["scenarios.interest"] = at(starterCurve)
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
	sp := ps[len(ps)-1]
	if row := summarizePortfolio(s.files(), dir, sp, set.ValuationDate); len(row.Errors) > 0 {
		return fail(errors.New(strings.Join(row.Errors, "\n")))
	}
	// The run's own load of it, on the starter projection's date: the
	// starter is set up for that run.
	spec := assets.PoolSpec{Source: sp.Name, ValuationDate: set.ValuationDate, RejectRows: true, Portfolios: []assets.PortfolioSpec{portfolioSpec(dir, sp, resolve(dir, sp.Assumptions))}}
	if _, err := assets.LoadPool(spec, assets.LoadOptions{InterestRates: set.InterestRates}); err != nil {
		return fail(err)
	}
	if !hasStrategy {
		if _, err := checkStrategyFile(place(req.Name, "strategies/"+starterStrategy+".yaml"), assets.RatingsLetters, &set); err != nil {
			return fail(err)
		}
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
