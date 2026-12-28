package gui

// A product save that would take the collateral's rate away from
// standard policy loans on an account value product (universal life,
// indexed universal life, interest-sensitive whole life) is refused before
// anything is written (K40). The rate has no default: the engine refuses
// a file without one (projection.CheckLoanCollateral), so writing it would
// turn loan settings that run into ones that stop the run. The refusal is
// said at Collateral earns, quietly, and the page keeps its draft (doc.js
// refusedNotes), as a value outside its range is. Only a file whose loans
// were on and complete before the save is kept so: a file that already
// lacked the rate, or had no loans (Loans just switched on), is written and
// listed as before, as every incomplete product file is (save, docapi.go).

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// collateralRefusal is the refusal of a save whose text would leave the
// collateral rate out where before (the file as it is, nil for none) had
// loans that gave one, or needed none; nil otherwise. sensitivity: the
// file is a sensitivity's (its refusal also names Base).
func collateralRefusal(path, product string, before, text []byte, sensitivity bool) error {
	if product == "" || !missingCollateral(path, product, text) || !completeLoans(path, product, before) {
		return nil
	}
	return collateralNeeded(sensitivity)
}

// completeLoans reports whether the liability text at path (merged over
// its chain) has a policy_loans block the collateral check passes: loans
// that were on and complete. false for nil (no file), no block, or a
// block the reader cannot take.
func completeLoans(path, product string, text []byte) bool {
	if text == nil {
		return false
	}
	on, missing := collateralState(path, product, text)
	return on && !missing
}

// collateralNeeded is the refusal's words, at the field's key (uiMessage
// says it as Collateral earns).
func collateralNeeded(sensitivity bool) error {
	how := "choose Value and type the rate, or read it from the in-force file or a table"
	if sensitivity {
		how += ", or choose Base to keep the base's rate"
	}
	return fmt.Errorf("%s: standard loans need the rate the collateral earns, and there is no default: %s", loanCreditedKey, how)
}

// isMissingCollateral reports whether err holds the engine's refusal of
// standard loans with no collateral rate.
func isMissingCollateral(err error) bool {
	var m *projection.MissingCollateralError
	return errors.As(err, &m)
}

// missingCollateral reports whether the liability text at path (merged
// over the chain it extends) gives product standard loans with no
// collateral rate, as the engine's check reads the block: it agrees with
// the save's check of the written file (projection.CheckLoanCollateral
// through saveCheck) on every form the rate takes, which
// TestCollateralTextMatchesEngine holds. A text whose block the reader
// cannot take on its own (a chain that does not load, a block the loader
// refuses) reports false: the loader refuses that file before the
// collateral check, for its own reason.
func missingCollateral(path, product string, text []byte) bool {
	_, missing := collateralState(path, product, text)
	return missing
}

// collateralState reads the text's policy_loans block (on: there is one
// the reader takes) and whether it lacks the collateral's rate
// (missingCollateral).
func collateralState(path, product string, text []byte) (on, missing bool) {
	doc, err := yamlx.ParseText(text, path)
	if err != nil || doc == nil {
		return false, false
	}
	ext, err := yamlx.Extends(doc)
	if err != nil {
		return false, false
	}
	if ext != "" {
		base, _, _, err := yamlx.LoadMerged(resolve(filepath.Dir(path), ext), nil)
		if err != nil {
			return false, false
		}
		doc = doc.Clone()
		doc.Delete(yamlx.ExtendsKey)
		doc = yamlx.Merge(base, doc)
	}
	pl := doc.Get(loansKey)
	if pl == nil || pl.Kind != yamlx.MapNode {
		return false, false
	}
	// A rate given in any form (a table's is read only on a run, with the
	// file's folder: ReadPolicyLoans leaves it unread) is given; whether
	// it loads is the loader's.
	if r := pl.Get(strings.TrimPrefix(loanCreditedKey, loansKey+".")); r != nil && r.Kind != yamlx.NullNode {
		return true, false
	}
	one := &yamlx.Node{Kind: yamlx.MapNode, Keys: []string{loansKey}, Values: []*yamlx.Node{pl}, KeyPos: []yamlx.Pos{{}}}
	raw, _ := one.Canonical()
	l, err := assumptions.ReadPolicyLoans(raw)
	if err != nil {
		return false, false
	}
	return true, isMissingCollateral(projection.CheckLoanCollateral(product, l))
}
