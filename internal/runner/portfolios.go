package runner

// The asset pool a projection selects: the model's asset portfolios
// (projection.yaml's asset_portfolios) it names in portfolios: (all of the
// complete ones when it names none) and the one strategy (strategy:, a name
// in asset_strategies; none when blank, absent or the model has none),
// pooled into one asset portfolio (assets.LoadPool) that the statements
// project when financials.yaml says investment_income: asset_portfolio. A
// portfolio without a holdings file, or with
// a holdings or cash flow file that is missing, is incomplete: a projection
// that selects every portfolio leaves it out, with a run-log line; one that
// names it is an error.

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// AssetClassName reports whether name is an asset class (assets.AssetClasses),
// in any case: a portfolio may not take one, as both name output columns.
func AssetClassName(name string) bool {
	return slices.ContainsFunc(assets.AssetClasses, func(c string) bool { return strings.EqualFold(c, name) })
}

// ReservedPortfolioNames are every name no portfolio may take, in any
// case: the engine's (projection.ReservedPortfolioNames) and the asset
// classes.
func ReservedPortfolioNames() []string {
	return append(projection.ReservedPortfolioNames(), assets.AssetClasses...)
}

// ReservedPortfolioName reports whether name is one of
// ReservedPortfolioNames, in any case.
func ReservedPortfolioName(name string) bool {
	return projection.ReservedPortfolioName(name) || AssetClassName(name)
}

// selectPool builds the pool spec of the run's selection: nil when the
// model lists no portfolio (or none is complete), with the run log's notes.
func selectPool(o Options, set projection.Settings) (*assets.PoolSpec, []string, error) {
	if err := checkPortfolioNames(set); err != nil {
		return nil, nil, err
	}
	var picked []projection.AssetPortfolio
	var notes []string
	if spec := strings.TrimSpace(o.Portfolios); spec == "" {
		picked, notes = completePortfolios(set)
	} else {
		var err error
		if picked, err = namedPortfolios(set, spec); err != nil {
			return nil, nil, err
		}
	}
	return poolOf(o, set, picked, notes)
}

// checkPortfolioNames refuses a model portfolio named as an asset class.
func checkPortfolioNames(set projection.Settings) error {
	for _, p := range set.Portfolios {
		if AssetClassName(p.Name) {
			return fmt.Errorf("%s: asset portfolio name %q is an asset class (%s), and both name output columns: rename the portfolio",
				set.SourceFile, p.Name, strings.Join(assets.AssetClasses, ", "))
		}
	}
	return nil
}

// portfolioExists reports whether a portfolio's file exists.
func portfolioExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// completePortfolios are the model's complete portfolios, in model order,
// with a run-log note for each incomplete one left out.
func completePortfolios(set projection.Settings) (picked []projection.AssetPortfolio, notes []string) {
	for _, p := range set.Portfolios {
		if !p.Complete(portfolioExists) {
			notes = append(notes, fmt.Sprintf("portfolio %s is left out: %s", p.Name, incomplete(p, portfolioExists)))
			continue
		}
		picked = append(picked, p)
	}
	return picked, notes
}

// namedPortfolios are the portfolios spec names (comma-separated), each
// once, in model order; a name the model does not have, or an incomplete
// portfolio, is an error.
func namedPortfolios(set projection.Settings, spec string) ([]projection.AssetPortfolio, error) {
	byName := map[string]projection.AssetPortfolio{}
	for _, p := range set.Portfolios {
		byName[p.Name] = p
	}
	var picked []projection.AssetPortfolio
	seen := map[string]bool{}
	for _, name := range strings.Split(spec, ",") {
		name = strings.TrimSpace(name)
		p, ok := byName[name]
		switch {
		case !ok:
			return nil, fmt.Errorf("portfolios: no asset portfolio %q in the model %s (asset_portfolios)", name, set.SourceFile)
		case !p.Complete(portfolioExists):
			return nil, fmt.Errorf("portfolios: portfolio %s is incomplete: %s", name, incomplete(p, portfolioExists))
		case seen[name]:
			continue
		}
		seen[name] = true
		picked = append(picked, p)
	}
	sortModelOrder(set, picked)
	return picked, nil
}

// sortModelOrder sorts portfolios in model order, whatever the order named.
func sortModelOrder(set projection.Settings, picked []projection.AssetPortfolio) {
	slices.SortStableFunc(picked, func(a, b projection.AssetPortfolio) int {
		return slices.IndexFunc(set.Portfolios, func(p projection.AssetPortfolio) bool { return p.Name == a.Name }) -
			slices.IndexFunc(set.Portfolios, func(p projection.AssetPortfolio) bool { return p.Name == b.Name })
	})
}

// poolOf is the pool spec of the picked portfolios under the run's
// strategy (nil when none is picked), with the notes.
func poolOf(o Options, set projection.Settings, picked []projection.AssetPortfolio, notes []string) (*assets.PoolSpec, []string, error) {
	var strategy *assets.StrategyRef
	switch name := strings.TrimSpace(o.Strategy); {
	case name == "" || strings.EqualFold(name, projection.StrategyNone):
	default:
		i := slices.IndexFunc(set.Strategies, func(s projection.AssetStrategy) bool { return s.Name == name })
		if i < 0 {
			var have []string
			for _, s := range set.Strategies {
				have = append(have, s.Name)
			}
			if len(have) == 0 {
				have = []string{"none"}
			}
			return nil, nil, fmt.Errorf("strategy: no asset strategy %q in the model %s (asset_strategies: %s)", name, set.SourceFile, strings.Join(have, ", "))
		}
		strategy = &assets.StrategyRef{Name: name, File: set.Strategies[i].File}
	}
	if len(picked) == 0 {
		return nil, notes, nil
	}
	spec := &assets.PoolSpec{Source: set.SourceFile, ValuationDate: set.ValuationDate, Strategy: strategy, RejectRows: o.RejectRows}
	for _, p := range picked {
		spec.Portfolios = append(spec.Portfolios, portfolioSpec(p))
	}
	return spec, notes, nil
}

// portfolioSpec is the pool's spec of one of the model's portfolios.
func portfolioSpec(p projection.AssetPortfolio) assets.PortfolioSpec {
	ps := assets.PortfolioSpec{Name: p.Name, Tags: p.Tags, Assumptions: p.Assumptions}
	refs := func(fs []projection.AssetFile) []assets.FileRef {
		var out []assets.FileRef
		for _, f := range fs {
			out = append(out, assets.FileRef{File: f.File, Layout: f.Layout})
		}
		return out
	}
	for _, c := range p.Classes {
		ps.Classes = append(ps.Classes, assets.ClassSpec{Name: c.Name, Type: c.Type, Holdings: assets.FileRef{File: c.File, Layout: c.Layout},
			Assumptions: c.Assumptions, Companions: refs(c.Companions), Cashflows: refs(c.Cashflows)})
	}
	return ps
}

// incomplete says why a portfolio is incomplete.
func incomplete(p projection.AssetPortfolio, exists func(string) bool) string {
	if len(p.Classes) == 0 {
		return "it has no asset class"
	}
	for _, c := range p.Classes {
		for _, f := range c.Files() {
			if !exists(f.File) {
				return fmt.Sprintf("its file %s is missing", f.File)
			}
		}
	}
	return "it is complete"
}

// printPool writes the run log's lines on the pool: each portfolio with
// its tags, assumptions and files (layout, SHA-256), the strategy with its
// chain and universe, and the pooled holdings by kind.
func printPool(w io.Writer, a *assets.Config, notes []string) {
	for _, n := range notes {
		fmt.Fprintf(w, "portfolio   %s\n", n)
	}
	if a == nil {
		return
	}
	bonds, external, mortgages := 0, 0, 0
	structured := map[string]int{}
	for _, p := range a.Pool.Portfolios {
		tags := ""
		if len(p.Tags) > 0 {
			tags = "  [" + strings.Join(p.Tags, ", ") + "]"
		}
		fmt.Fprintf(w, "portfolio   %s%s: %d bonds%s%s, %d external; assumptions %s (sha256 %.12s)\n", p.Name, tags, p.Bonds, mortgageCount(p.Mortgages), structuredCount(p.StructuredBy), p.External,
			strings.Join(p.Assumptions.SourceFiles, " extends "), p.Assumptions.SourceSHA256)
		// The operators of the portfolio's file and its classes' (each
		// once: classes may share a file).
		ops := slices.Clone(p.Assumptions.Operators)
		for _, c := range p.Classes {
			for _, op := range c.Assumptions.Operators {
				if !slices.Contains(ops, op) {
					ops = append(ops, op)
				}
			}
		}
		if len(ops) > 0 {
			fmt.Fprintf(w, "operators   %s  %s\n", p.Name, strings.Join(ops, "; "))
		}
		for _, f := range p.Files {
			fmt.Fprintf(w, "            %s %s (layout %s, %s; sha256 %.12s)\n", f.Role, f.File, f.Layout, f.Record, f.SHA256)
		}
		// A column a file's format names that the file lacks: once per
		// file, what each input read in its place (absentcolumns.go).
		for _, f := range p.Files {
			for _, l := range absentLines(p.Name+" "+f.Class, f.Role+" file "+filepath.Base(f.File), f.Absent) {
				fmt.Fprintln(w, l)
			}
		}
		if n := len(p.YellowLine); n > 0 {
			fmt.Fprintf(w, "warning     %s: %s %s (asset_load_report.csv lists them)\n", p.Name, structuredHoldings(n), assets.YellowLineMessage)
		}
		bonds += p.Bonds
		external += p.External
		mortgages += p.Mortgages
		for k, n := range p.StructuredBy {
			structured[k] += n
		}
	}
	if s := a.Pool.Strategy; s != nil {
		fmt.Fprintf(w, "strategy    %s: %s (sha256 %.12s)\n", s.Name, strings.Join(s.SourceFiles, " extends "), s.SourceSHA256)
		if u := s.Universe; u != nil {
			fmt.Fprintf(w, "            universe %s (layout %s; sha256 %.12s)\n", u.File, u.Layout, u.SHA256)
			for _, l := range absentLines("strategy "+s.Name, "universe file "+filepath.Base(u.File), u.Absent) {
				fmt.Fprintln(w, l)
			}
		}
		if len(s.Operators) > 0 {
			fmt.Fprintf(w, "operators   %s  %s\n", s.Name, strings.Join(s.Operators, "; "))
		}
	} else {
		fmt.Fprintf(w, "strategy    none: holds every bond to maturity\n")
	}
	fmt.Fprintf(w, "assets      pooled holdings: %d bonds%s%s, %d external (%d portfolios)\n", bonds, mortgageCount(mortgages), structuredCount(structured), external, len(a.Pool.Portfolios))
	if n := len(a.Pool.Rejected); n > 0 {
		fmt.Fprintf(w, "rejected    %d asset rows (asset_rejected_records.csv)\n", n)
	}
}

// writeAssetLoadReport writes, for a pool, asset_load_report.csv (one row
// per holdings, cash flow and universe file: portfolio, role, file,
// layout, record, sha256, rows read, accepted and rejected, a row per
// orphan cash flow ID left out, and a row per universe column the built-in
// layout does not read, named in the asset_id column; first, for each
// portfolio whose assumptions give sale_priority, a sale_priority row
// whose asset_id column summarizes its tiers, "tiers 1, 2; never 3"; last,
// for each portfolio with structured holdings rated below A, a yellow_line
// row per holding (the file column its rating, or blank, and the asset_id
// column its ID) and a summary row (the file column the count, the
// asset_id column assets.YellowLineMessage)) and, when rows were rejected,
// asset_rejected_records.csv (file, line, reason, row).
func writeAssetLoadReport(dir string, cfg *financials.Config) error {
	if cfg == nil || cfg.Assets == nil {
		return nil
	}
	pool := cfg.Assets.Pool
	var files []assets.FileInfo
	for _, p := range pool.Portfolios {
		files = append(files, p.Files...)
	}
	if s := pool.Strategy; s != nil && s.Universe != nil {
		files = append(files, *s.Universe)
	}
	write := func(name string, head []string, rows [][]string) error {
		return writeCSV(filepath.Join(dir, name), head, func(w *csv.Writer) error { w.WriteAll(rows); return nil })
	}
	var rows [][]string
	for _, p := range pool.Portfolios { // sale_priority's tiers, only when the portfolio gives it
		if t := p.SaleTiers; t != nil {
			rows = append(rows, []string{p.Name, "sale_priority", p.Assumptions.SourceFile, "", "", p.Assumptions.SourceSHA256, "", "", "", t.String()})
		}
	}
	for _, f := range files {
		rows = append(rows, []string{f.Portfolio, f.Role, f.File, f.Layout, f.Record, f.SHA256,
			strconv.Itoa(f.Stats.Read), strconv.Itoa(f.Stats.Accepted), strconv.Itoa(f.Stats.Rejected), ""})
		for _, id := range f.Orphans {
			rows = append(rows, []string{f.Portfolio, "orphan_cashflows", f.File, f.Layout, f.Record, "", "", "", "", id})
		}
		for _, col := range f.Unread { // a warning: the column is kept, not read
			rows = append(rows, []string{f.Portfolio, "unread_column", f.File, f.Layout, f.Record, "", "", "", "", col})
		}
	}
	for _, p := range pool.Portfolios { // the yellow line (AM3d), only when some holding is below it
		if len(p.YellowLine) == 0 {
			continue
		}
		for _, y := range p.YellowLine {
			rating := y.Rating
			if rating == "" {
				rating = "blank"
			}
			rows = append(rows, []string{p.Name, "yellow_line", rating, "", "", "", "", "", "", y.ID})
		}
		rows = append(rows, []string{p.Name, "yellow_line", strconv.Itoa(len(p.YellowLine)) + " structured", "", "", "", "", "", "", assets.YellowLineMessage})
	}
	if err := write("asset_load_report.csv", []string{"portfolio", "role", "file", "layout", "record", "sha256", "rows_read", "rows_accepted", "rows_rejected", "asset_id"}, rows); err != nil {
		return err
	}
	if len(pool.Rejected) == 0 {
		return nil
	}
	rows = rows[:0]
	for _, r := range pool.Rejected {
		rows = append(rows, []string{r.File, strconv.Itoa(r.Line), r.Reason, strings.Join(r.Raw, ",")})
	}
	return write("asset_rejected_records.csv", []string{"file", "line", "reason", "row"}, rows)
}

// mortgageCount is ", N mortgages" for the pool's lines, or "" with none,
// so a run without mortgage loans logs as before.
func mortgageCount(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(", %d mortgages", n)
}

// structuredHoldings is "1 structured holding" or "N structured holdings".
func structuredHoldings(n int) string {
	if n == 1 {
		return "1 structured holding"
	}
	return fmt.Sprintf("%d structured holdings", n)
}

// structuredCount is ", N structured (cmbs a, clo b, abs c)" for the pool's
// lines, the structures in assets.Structures order and only those held, or
// "" with none, so a run without structured holdings logs as before.
func structuredCount(by map[string]int) string {
	total, parts := 0, []string(nil)
	for _, s := range assets.Structures {
		if n := by[s]; n > 0 {
			total += n
			parts = append(parts, fmt.Sprintf("%s %d", s, n))
		}
	}
	if total == 0 {
		return ""
	}
	return fmt.Sprintf(", %d structured (%s)", total, strings.Join(parts, ", "))
}
