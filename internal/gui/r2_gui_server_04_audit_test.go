//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// Enums load in any case. Home's Assets card reads
// investment_income and strategy: none as written.
func TestAuditHomeIncomeCase(t *testing.T) {
	td := copyTree(t)
	for _, c := range []struct{ src, from, to, want string }{
		{"financials.yaml", "nier: 0.05", "investment_income: NIER\nnier: 0.05", financials.IncomeNIER},
		{"financials_assets.yaml", "investment_income: asset_portfolio", "investment_income: Asset_Portfolio", financials.IncomeAssetPortfolio},
	} {
		raw, _ := os.ReadFile(filepath.Join(td, c.src))
		p := filepath.Join(td, "case_"+c.src)
		os.WriteFile(p, []byte(strings.Replace(string(raw), c.from, c.to, 1)), 0o644)
		cfg, err := financials.LoadConfig(p)
		if err != nil {
			t.Fatalf("%s: loader refuses it: %v", c.src, err)
		}
		run := filepath.Join(td, "run.yaml")
		a := homeAssetsOf(projectionRow{RunFile: run, rf: runner.RunFile{Financials: filepath.Base(p)}}, []string{"p1"})
		if a.Income != cfg.InvestmentIncome {
			t.Errorf("%s: loader reads %q, Home says income %q (nier rate %v, portfolios %v)", c.src, cfg.InvestmentIncome, a.Income, a.NIERRate, a.Portfolios)
		}
	}
	a := homeAssetsOf(projectionRow{RunFile: filepath.Join(td, "run.yaml"), rf: runner.RunFile{Financials: "financials_assets.yaml", Strategy: "None"}}, []string{"p1"})
	if a.Strategy != "" {
		t.Errorf("strategy None (the runner's none, EqualFold in internal/runner/portfolios.go:97): Home says strategy %q", a.Strategy)
	}
}
