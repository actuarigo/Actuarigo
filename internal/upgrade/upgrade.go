// Package upgrade rewrites input files to the current format version
// (yamlx.FormatVersion), line by line so the comments and layout a user
// wrote are kept: the keys a version moved are moved (yamlx.RewriteMoves),
// and format_version is written on the kinds of file that carry one. It is
// what `actuarigo upgrade` runs.
package upgrade

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// Document kinds, as the GUI's document schemas name them.
const (
	KindLiability     = "liability"
	KindReinsurance   = "reinsurance"
	KindAssets        = "assets"
	KindSensitivities = "sensitivities"
	KindFinancials    = "financials"
	KindProjection    = "projection"
	KindRun           = "run"
	KindGenerator     = "generator"
	// KindPortfolio and KindStrategy are a model's portfolio assumptions
	// and strategy files (format version 3; assets/portfolio.go,
	// strategyfile.go).
	KindPortfolio = "portfolio"
	KindStrategy  = "strategy"
	// KindAssetClass is an asset class's assumptions file (AC1): the
	// per-holding keys that were a portfolio file's, at the portfolio
	// file's version. Kind reads one as KindPortfolio (no step moves it).
	KindAssetClass = "asset_class"
	// KindLayout is an in-force file layout (projection.InforceLayout): it
	// carries no format_version; the upgrade rewrites the deprecated values
	// it gives a field (payment_timing's arrears and advance).
	KindLayout = "layout"
	// KindPlan is a sales plan (internal/runner/newbusiness.go): no
	// format_version, no moves yet.
	KindPlan = "plan"
	// KindValuationBasis is a us_stat reserve method's valuation-basis file
	// (reserves/us_stat_basis.go): format version 1, no moves yet, so it is
	// not in Versioned (the upgrade writes no format_version on it).
	KindValuationBasis = "valuation_basis"
	// KindValuation is a valuation file (reporting/setup.go, EB2a): format
	// version 1, no moves.
	KindValuation = "valuation"
	// KindMarket is a market data snapshot (scenarios/market.go), format
	// version 1.
	KindMarket = "market"
	// KindAssetOverlay is a regime's asset overlay (assets/overlay.go):
	// format version 1.
	KindAssetOverlay = "asset_overlay"
	// KindRegimePlan is a regime package's plan.yaml (reporting/plan):
	// format version 1, no moves.
	KindRegimePlan = "regime_plan"
	// KindEntities, KindBlocks and KindSegments are a model's structure
	// files (projection/structure.go), versioned from 1.
	KindEntities = "entities"
	KindBlocks   = "blocks"
	KindSegments = "segments"
	// KindPeriod is a reporting close's period.yaml (reporting/period):
	// format version 2 added the history keys a re-opening writes (OT2d).
	KindPeriod = "period"
)

// PeriodSignedFile is the file a signed close holds beside its
// period.yaml (reporting/period's SignedFile; cmd/actuarigo's tests check
// the two agree): the upgrade never rewrites a signed close's
// period.yaml, whose bytes are in the close's hash.
const PeriodSignedFile = "SIGNED"

// Versioned are the kinds of file that carry format_version.
var Versioned = []string{KindLiability, KindReinsurance, KindAssets, KindSensitivities, KindFinancials, KindGenerator, KindPortfolio, KindStrategy, KindValuation, KindMarket, KindAssetOverlay, KindRegimePlan, KindEntities, KindBlocks, KindSegments, KindPeriod}

// Kind tells what a YAML file is from its top-level keys: one of the Kind
// constants, or "" when it is none of them (a scenario layout, a reserve
// basis).
func Kind(raw []byte) string {
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil {
		return ""
	}
	has := func(keys ...string) bool {
		for _, k := range keys {
			if _, ok := doc[k]; ok {
				return true
			}
		}
		return false
	}
	switch {
	case has("asset_overlay"):
		return KindAssetOverlay
	case has("lines_of_business"):
		return KindProjection
	case has("basis") || has("at_close", "closes"):
		return KindValuation
	case has("regime") && has("steps"):
		return KindRegimePlan
	case has("prior") && has("engine") && has("inputs"):
		return KindPeriod // before entities: a period.yaml lists its entities
	case has("entities"):
		return KindEntities
	case has("blocks"):
		return KindBlocks
	case has("segments"):
		return KindSegments
	case has("fields") && has("file"):
		return KindLayout
	case has("generator") && has("starting_curve", "output"):
		return KindGenerator
	case has("curves") && has("valuation_date"):
		return KindMarket
	case has("treaties"):
		return KindReinsurance
	case has("products") && productsHaveBands(doc["products"]):
		return KindValuationBasis
	case has("issues") && has("cells", "mix"):
		return KindPlan
	case has("projection") && has("out", "lines", "workers", "detail"):
		return KindRun // before sensitivities: a run file may name a sensitivities file
	case has("sensitivities"):
		return KindSensitivities
	case has("nier", "initial_surplus", "investment_income", "label"):
		return KindFinancials
	case has("inforce", "valuation_date", "holdings", "strategy", "templates", "external_cashflows") ||
		has("investment_expense") && has("spreads", "cash", "transaction_costs_bps", "realised_gains", "opening_assets"):
		return KindAssets
	case has("bought_assets", "universe", "shortfall") || has("kind") && has("weights", "buckets", "targets", "first_trade", "cash", "spreads"):
		return KindStrategy
	case has("investment_expense", "defaults", "require_scenario_cashflows") && !has("basis_name", "mortality", "lapse"):
		return KindPortfolio
	case has("basis_name", "discount_rate", "mortality", "expenses", "commissions", "lapse", "lapse_by_policy_year",
		"account_value", "universal_life", "fixed_indexed_annuity", "indexed_universal_life", "interest_sensitive_whole_life",
		"riders", "policy_loans", "dividends", "endowment", "premium", "cash_values", "death_benefit", "post_level_term"):
		return KindLiability
	}
	return ""
}

// productsHaveBands reports whether a products map gives a product its
// bands (a valuation-basis file).
func productsHaveBands(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for _, p := range m {
		if pm, ok := p.(map[string]any); ok {
			if _, ok := pm["bands"]; ok {
				return true
			}
		}
	}
	return false
}

// KindOfFile is Kind of a file on disk; a file that extends another is of
// its base's kind (its own keys may be too few to tell).
func KindOfFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	doc, _, err := yamlx.ParseFile(path)
	if err == nil {
		if base, _ := yamlx.Extends(doc); base != "" {
			if k, err := KindOfFile(yamlx.Rel(path, base)); err == nil && k != "" {
				return k, nil
			}
		}
	}
	return Kind(raw), nil
}

// Moves are the keys each kind of file moved.
func Moves(kind string) []yamlx.Move {
	if kind == KindLiability {
		return assumptions.UpgradeMoves
	}
	return nil
}

// Text upgrades one file's text of the given kind: it returns the new text
// and what changed (one line per change, empty when the file is current).
// A legacy asset file is never written (the kind is retired), and a
// financials file naming one only moves with its model (SplitAssets): both
// are returned as they are.
func Text(raw []byte, kind string) ([]byte, []string, error) {
	if kind == KindAssets || kind == KindFinancials && HasLegacyAssets(raw) {
		return raw, nil, nil
	}
	if kind == KindLayout {
		return layoutValues(raw)
	}
	out, made, err := yamlx.RewriteMoves(raw, Moves(kind))
	if err != nil {
		return nil, nil, err
	}
	if slices.Contains(Versioned, kind) {
		want := Current(kind)
		if kind == KindPeriod {
			want = periodVersion(out)
		}
		if have, err := yamlx.Version(out); err == nil && have > want {
			want = have // never written down
		}
		v, err := yamlx.SetVersion(out, want)
		if err != nil {
			return nil, nil, err
		}
		if !bytes.Equal(v, out) {
			made = append(made, fmt.Sprintf("format_version: %d", want))
		}
		out = v
	}
	return out, made, nil
}

// layoutValues rewrites a layout's deprecated field values: payment_timing's
// arrears and advance, given as its value, blank or the values its code
// table maps to, become immediate and due (projection.DeprecatedPaymentTimings).
func layoutValues(raw []byte) ([]byte, []string, error) {
	out, made, err := yamlx.RewriteEntryValues(raw, "fields.payment_timing", projection.DeprecatedPaymentTimings())
	for i, m := range made {
		made[i] = "fields.payment_timing: " + m
	}
	return out, made, err
}

// Current is the format version a file of a kind is written at: the last
// version that changed the kind. Version 2 moved the liability keys; version
// 3 moved the asset files into the model (SplitAssets, which writes the
// financials files it moves at 3) and made the portfolio assumptions and
// strategy kinds, so it is theirs; the valuation-basis kind is new at 1;
// every other kind is current at 2.
func Current(kind string) int {
	switch kind {
	case KindValuationBasis:
		return 1
	case KindPortfolio, KindStrategy, KindAssetClass:
		return yamlx.FormatVersion
	case KindValuation, KindMarket, KindRegimePlan, KindEntities, KindBlocks, KindSegments:
		return 1
	case KindAssetOverlay:
		return 1 // assets.OverlayFormatVersion
	case KindPeriod:
		return 2 // reporting/period's PeriodFormatVersion
	}
	return 2
}

// periodVersion is the version a period.yaml is upgraded to: 2 when a
// history entry carries a re-opening's balances or groups (the keys
// version 2 added), else 1, as reporting/period writes it (File.version).
func periodVersion(raw []byte) int {
	var doc struct {
		History []struct {
			Balances string `yaml:"balances"`
			Groups   string `yaml:"groups"`
		} `yaml:"history"`
	}
	if yaml.Unmarshal(raw, &doc) == nil {
		for _, h := range doc.History {
			if h.Balances != "" || h.Groups != "" {
				return 2
			}
		}
	}
	return 1
}

// Change is one file the upgrade rewrites.
type Change struct {
	Path string
	Kind string
	Old  []byte
	New  []byte
	Made []string
}

// File upgrades the file at path (its kind from Kind when kind is "") and
// returns the change, nil when the file is current or not a kind the
// upgrade knows.
func File(path, kind string) (*Change, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		if kind, err = KindOfFile(path); err != nil {
			return nil, err
		}
	}
	if kind == "" {
		return nil, nil
	}
	if kind == KindPeriod {
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), PeriodSignedFile)); err == nil {
			return nil, nil // a signed close is never rewritten: its period.yaml is in its hash
		}
	}
	out, made, err := Text(raw, kind)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(made) == 0 || bytes.Equal(out, raw) {
		return nil, nil
	}
	return &Change{Path: path, Kind: kind, Old: raw, New: out, Made: made}, nil
}

// Write writes a change, keeping the old text beside it as PATH.v1.bak
// (an existing backup is kept as it is).
func (c *Change) Write() error {
	info, err := os.Stat(c.Path)
	if err != nil {
		return err
	}
	bak := c.Path + ".v1.bak"
	if _, err := os.Stat(bak); os.IsNotExist(err) {
		if err := yamlx.WriteFileAtomic(bak, c.Old, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return yamlx.WriteFileAtomic(c.Path, c.New, info.Mode().Perm())
}

// Chain lists a file and the bases it extends, the file first (absolute
// paths).
func Chain(path string) ([]string, error) {
	var out []string
	for path != "" {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if slices.Contains(out, abs) {
			return nil, fmt.Errorf("%s: extends cycle", path)
		}
		out = append(out, abs)
		doc, _, err := yamlx.ParseFile(abs)
		if err != nil {
			return nil, err
		}
		base, err := yamlx.Extends(doc)
		if err != nil {
			return nil, err
		}
		if base == "" {
			break
		}
		path = yamlx.Rel(abs, base)
	}
	return out, nil
}
