package gui

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
)

// TestEveryFieldSaveReplay replays, through the API the pages use (GET and
// POST /api/doc), every field the schemas declare: it sets a value, saves,
// reopens and checks the value reads back as set, then puts the page back
// as it opened (the field restored, any switch it turned on turned back
// off), saves again and checks the file is its original bytes.
//
// Areas:
//   - product: every product type's liability fields, top level;
//   - item: the fields inside a named list item (commission and expense
//     items, riders, income riders, strategies, secondary guarantees,
//     survival benefits; treaties and an asset strategy's lists under
//     document);
//   - sensitivity: every product type's fields on a sensitivity's
//     override over its base (set, save, reopen, restored to Base), the
//     every-product file, and the asset stresses (a portfolio's stress, a
//     strategy variant, a financials override): the base is never written;
//   - document: every other document kind's fields;
//   - and in each area one case of two edits in one save: two fields set
//     to a plain value together, both read back.
//
// A product's or sensitivity's file starts as the app writes it (a blank
// page saved untouched); a document's is a testdata fixture of its kind
// (documents). A list item's field is set in the file's first item (one
// named item made where the list has none).
//
// The read-back after the save is a hard failure unless
// replayReadBackKnown holds it exactly. A restore that
// leaves other bytes fails unless replayRestoreKnown holds it, exactly.
// A save the page refuses is retried with the field's other candidates
// (candidates) and the fields it depends on (replayWith); refused by all,
// the case is listed as not exercised with the page's reason.
//
// A varied field (Varies by…) is also set from a table, from an in-force
// column where its source menu offers one, and as Varies by rules, not only
// as a value.
//
// By default each field is replayed on the first product type that takes
// it, and on a sensitivity's file as a value only (the fast subset);
// REPLAY_ALL=1 replays every product type and every source everywhere. Set
// REPLAY_REPORT to a file to write the counts and every failure there.
func TestEveryFieldSaveReplay(t *testing.T) {
	r := &replayRun{all: os.Getenv("REPLAY_ALL") != "", counts: map[string]int{},
		held: map[string]heldDiff{}, ran: map[string]int{}, heldNow: map[string]bool{},
		heldRead: map[string]heldReadBack{}, readRan: map[string]bool{}, readNow: map[string]bool{}}
	for _, h := range replayReadBackKnown {
		r.heldRead[h.key()] = h
	}
	for _, list := range replayRestoreKnown {
		for _, h := range list {
			r.held[h.key()] = h
		}
	}
	t.Run("product", func(t *testing.T) { r.products(t, false) })
	t.Run("sensitivity", func(t *testing.T) {
		r.products(t, true)
		r.everyProduct(t)
		r.assetStresses(t)
	})
	t.Run("document", r.documents)
	// A held entry whose case ran and came back whole: take it off.
	for _, key := range slices.Sorted(maps.Keys(r.held)) {
		if h := r.held[key]; r.ran[key] > 0 && !r.heldNow[key] {
			r.fail(t, h.area, h.name, h.source, "held in replayRestoreKnown but no longer differs as held: take it off the list")
		}
	}
	for _, key := range slices.Sorted(maps.Keys(r.heldRead)) {
		if h := r.heldRead[key]; r.readRan[key] && !r.readNow[key] {
			r.fail(t, h.area, h.name, h.source, "held in replayReadBackKnown but no longer reads back as held: take it off the list")
		}
	}
	r.report(t)
}

// heldDiff is a restore known to leave the file with other bytes: one
// field (its area, its name as the report gives it, its id: kind and
// keys) and source, and the exact difference (byteDiff).
type heldDiff struct{ area, name, id, source, diff string }

func (h heldDiff) key() string { return h.area + "|" + h.name + "|" + h.id + "|" + h.source }

// heldReadBack is a save known to read back otherwise: one field and
// source, the value set and what reopened (short).
type heldReadBack struct{ area, name, id, source, set, got string }

func (h heldReadBack) key() string { return heldDiff{h.area, h.name, h.id, h.source, ""}.key() }

// replayReadBackReason is why each held read-back fault is held.
const replayReadBackReason = "said Saved and wrote nothing; same on main (b40bb414); a Structure page fault outside the walk3 findings, raised in the PR"

// replayReadBackKnown are the saves known to read back otherwise
// (replayReadBackReason). Any other read-back fault fails; an entry whose
// case runs and now reads back as set fails too: the list only shrinks.
var replayReadBackKnown = []heldReadBack{
	{"document", "Entities › General › Label", "entities/group.label", "value", `"test"`, `"HoldCo"`},
	{"document", "Entities › General › Name", "entities/group.name", "value", `"test"`, `"holdco"`},
}

// replayHeldReason is why each held entry is held.
const replayHeldReason = "same on main (b40bb414), raised in the walk3 PR, not fixed in it"

// replayRestoreKnown are the restores known to leave the file with other
// bytes, by kind (replayHeldReason). A restore that differs and is not
// here fails, as does one that differs otherwise; an entry whose case
// runs and no longer differs fails too: the list only shrinks.
var replayRestoreKnown = map[string][]heldDiff{
	"a key blanked with a switch left as key: ~ once back on Base": {
		{"sensitivity", "Sensitivity › Financial statements › Investment income › Earned rate by product", "financials/nier_by_line", "value", "line 6 \"\" now \"opening_assets:\"; line 7 \"\" now \"  scale_to: ~\""},
		{"sensitivity", "Sensitivity › Financial statements › Investment income › Investment income", "financials/investment_income", "value", "line 6 \"\" now \"opening_assets:\"; line 7 \"\" now \"  scale_to: ~\""},
		{"sensitivity", "Sensitivity › Financial statements › Investment income › Net investment earned rate", "financials/nier", "value", "line 6 \"\" now \"opening_assets:\"; line 7 \"\" now \"  scale_to: ~\""},
	},
	"quoted booleans": {
		{"product", "Endowment › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Product features › Free withdrawal also applies on full surrender", "liability/account_value.contract.free_withdrawal_on_full_surrender", "value", "line 3 \"\" now \"account_value:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    free_withdrawal_on_full_surrender: \\\"true\\\"\""},
		{"product", "Fixed indexed annuity (FIA) › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Fixed indexed annuity (FIA) › Product features › Free withdrawal also applies on full surrender", "liability/fixed_indexed_annuity.contract.free_withdrawal_on_full_surrender", "value", "line 3 \"\" now \"fixed_indexed_annuity:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    free_withdrawal_on_full_surrender: \\\"true\\\"\""},
		{"product", "Indexed universal life (IUL) › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Interest-sensitive whole life (ISWL) › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Payout annuity (SPIA / DIA) › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Preneed (funeral) whole life › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Term life › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Universal life (UL) › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
		{"product", "Whole life › Modeling › Lapse at the horizon", "liability/lapse_at_horizon", "value", "line 3 \"\" now \"lapse_at_horizon: \\\"false\\\"\""},
	},
	"quoted dates and numbers": {
		{"document", "Market data snapshot › General › Valuation date", "market/valuation_date", "value", "line 5 \"valuation_date: 2026-01-31\" now \"valuation_date: \\\"2026-01-31\\\"\""},
		{"document", "Projection › General › Scenarios to run", "projection/scenarios.run", "value", "line 16 \"  run: 1\" now \"  run: \\\"1\\\"\""},
		{"document", "Projection › General › Valuation date", "projection/valuation_date", "value", "line 9 \"valuation_date: 2026-01-31   # projection month 1 starts the next day\" now \"valuation_date: \\\"2026-01-31\\\" # projection month 1 starts the next day\""},
		{"document", "Scenario generator › Generator › Scenarios", "generator/scenarios", "value", "line 5 \"scenarios: 5\" now \"scenarios: \\\"5\\\"\""},
		{"document", "Valuation › General › First valuation date", "valuation/first_valuation_date", "value", "line 9 \"first_valuation_date: 2026-01-31\" now \"first_valuation_date: \\\"2026-01-31\\\"\""},
	},
	"the all-lines file's header replaced": {
		{"sensitivity", "Every product › Expenses and commissions › Expense scale", "every/liability/expenses.scale", "in-force", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Expenses and commissions › Expense scale", "every/liability/expenses.scale", "rules", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Expenses and commissions › Expense scale", "every/liability/expenses.scale", "table", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Expenses and commissions › Expense scale", "every/liability/expenses.scale", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Expenses and commissions › Premium tax", "every/liability/expenses.premium_tax", "in-force", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Expenses and commissions › Premium tax", "every/liability/expenses.premium_tax", "rules", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Expenses and commissions › Premium tax", "every/liability/expenses.premium_tax", "table", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Expenses and commissions › Premium tax", "every/liability/expenses.premium_tax", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › General › Discount rate", "every/liability/discount_rate", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › General › Lapse at the horizon", "every/liability/lapse_at_horizon", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Addition to the rate", "every/liability/mortality.additive", "in-force", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Addition to the rate", "every/liability/mortality.additive", "rules", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Addition to the rate", "every/liability/mortality.additive", "table", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Addition to the rate", "every/liability/mortality.additive", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Central date of the company experience", "every/liability/mortality.toward.experience_date", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Company rates alone through", "every/liability/mortality.toward.company_to", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Credibility method", "every/liability/mortality.toward.credibility_method", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Credibility", "every/liability/mortality.toward.credibility", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Date of the industry table", "every/liability/mortality.toward.table_date", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Grading ends at", "every/liability/mortality.toward.grade_to", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Industry table", "every/liability/mortality.toward.table", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Last duration with 50 or more claims", "every/liability/mortality.toward.claims_duration", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Margins", "every/liability/mortality.toward.margins", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Mortality improvement", "every/liability/mortality.improvement", "rules", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Mortality improvement", "every/liability/mortality.improvement", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Mortality monthly conversion", "every/liability/mortality.monthly_conversion", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Mortality table", "every/liability/mortality.table", "rules", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Mortality table", "every/liability/mortality.table", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Scale", "every/liability/mortality.scalar", "in-force", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Scale", "every/liability/mortality.scalar", "rules", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Scale", "every/liability/mortality.scalar", "table", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Scale", "every/liability/mortality.scalar", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
		{"sensitivity", "Every product › Mortality › Weights", "every/liability/mortality.toward.weights", "value", "line 1 \"# Sensitivity every on every product: merged over each product's assumptions; add only what it changes.\" now \"# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's\"; line 2 \"# A product that does not take a value is left alone. Paths are relative to this file.\" now \"# assumptions, each key below replacing the line's own (a line's product that does not take\"; line 3 \"\" now \"# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each\""},
	},
	"an ISWL table left as table: \"\"": {
		{"product", "Interest-sensitive whole life (ISWL) › Product features › Increased sum assured cash value table", "liability/interest_sensitive_whole_life.pua_cash_value_rate.table", "rules", "line 3 \"\" now \"interest_sensitive_whole_life:\"; line 4 \"\" now \"  pua_cash_value_rate:\"; line 5 \"\" now \"    table: \\\"\\\"\""},
		{"product", "Interest-sensitive whole life (ISWL) › Product features › Increased sum assured cash value table", "liability/interest_sensitive_whole_life.pua_cash_value_rate.table", "value", "line 3 \"\" now \"interest_sensitive_whole_life:\"; line 4 \"\" now \"  pua_cash_value_rate:\"; line 5 \"\" now \"    table: \\\"\\\"\""},
		{"product", "Interest-sensitive whole life (ISWL) › Product features › Surrender charge per 1,000 table", "liability/interest_sensitive_whole_life.surrender_charge_per_1000.table", "rules", "line 3 \"\" now \"interest_sensitive_whole_life:\"; line 4 \"\" now \"  surrender_charge_per_1000:\"; line 5 \"\" now \"    table: \\\"\\\"\""},
		{"product", "Interest-sensitive whole life (ISWL) › Product features › Surrender charge per 1,000 table", "liability/interest_sensitive_whole_life.surrender_charge_per_1000.table", "value", "line 3 \"\" now \"interest_sensitive_whole_life:\"; line 4 \"\" now \"  surrender_charge_per_1000:\"; line 5 \"\" now \"    table: \\\"\\\"\""},
	},
	"empty lists": {
		{"product", "Endowment › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Endowment › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Endowment › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Endowment › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Partial withdrawals › Partial withdrawals by policy year", "liability/account_value.contract.partial_withdrawal_by_policy_year", "in-force", "line 3 \"\" now \"account_value:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    partial_withdrawal_by_policy_year: []\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Partial withdrawals › Partial withdrawals by policy year", "liability/account_value.contract.partial_withdrawal_by_policy_year", "rules", "line 3 \"\" now \"account_value:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    partial_withdrawal_by_policy_year: []\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Partial withdrawals › Partial withdrawals by policy year", "liability/account_value.contract.partial_withdrawal_by_policy_year", "table", "line 3 \"\" now \"account_value:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    partial_withdrawal_by_policy_year: []\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Partial withdrawals › Partial withdrawals by policy year", "liability/account_value.contract.partial_withdrawal_by_policy_year", "value", "line 3 \"\" now \"account_value:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    partial_withdrawal_by_policy_year: []\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Surrenders › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Surrenders › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Surrenders › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Surrenders › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Fixed indexed annuity (FIA) › Partial withdrawals › Partial withdrawals by policy year", "liability/fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year", "in-force", "line 3 \"\" now \"fixed_indexed_annuity:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    partial_withdrawal_by_policy_year: []\""},
		{"product", "Fixed indexed annuity (FIA) › Partial withdrawals › Partial withdrawals by policy year", "liability/fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year", "rules", "line 3 \"\" now \"fixed_indexed_annuity:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    partial_withdrawal_by_policy_year: []\""},
		{"product", "Fixed indexed annuity (FIA) › Partial withdrawals › Partial withdrawals by policy year", "liability/fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year", "table", "line 3 \"\" now \"fixed_indexed_annuity:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    partial_withdrawal_by_policy_year: []\""},
		{"product", "Fixed indexed annuity (FIA) › Partial withdrawals › Partial withdrawals by policy year", "liability/fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year", "value", "line 3 \"\" now \"fixed_indexed_annuity:\"; line 4 \"\" now \"  contract:\"; line 5 \"\" now \"    partial_withdrawal_by_policy_year: []\""},
		{"product", "Fixed indexed annuity (FIA) › Surrenders › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Fixed indexed annuity (FIA) › Surrenders › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Fixed indexed annuity (FIA) › Surrenders › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Fixed indexed annuity (FIA) › Surrenders › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Index strategies › Account value bonus by policy year", "liability/indexed_universal_life.account_value_bonus_pct_by_policy_year", "in-force", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  account_value_bonus_pct_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Index strategies › Account value bonus by policy year", "liability/indexed_universal_life.account_value_bonus_pct_by_policy_year", "rules", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  account_value_bonus_pct_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Index strategies › Account value bonus by policy year", "liability/indexed_universal_life.account_value_bonus_pct_by_policy_year", "table", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  account_value_bonus_pct_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Index strategies › Account value bonus by policy year", "liability/indexed_universal_life.account_value_bonus_pct_by_policy_year", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  account_value_bonus_pct_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Partial withdrawals › Partial withdrawals by policy year", "liability/indexed_universal_life.partial_withdrawal_by_policy_year", "in-force", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  partial_withdrawal_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Partial withdrawals › Partial withdrawals by policy year", "liability/indexed_universal_life.partial_withdrawal_by_policy_year", "rules", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  partial_withdrawal_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Partial withdrawals › Partial withdrawals by policy year", "liability/indexed_universal_life.partial_withdrawal_by_policy_year", "table", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  partial_withdrawal_by_policy_year: []\""},
		{"product", "Indexed universal life (IUL) › Partial withdrawals › Partial withdrawals by policy year", "liability/indexed_universal_life.partial_withdrawal_by_policy_year", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  partial_withdrawal_by_policy_year: []\""},
		{"product", "Interest-sensitive whole life (ISWL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Interest-sensitive whole life (ISWL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Interest-sensitive whole life (ISWL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Interest-sensitive whole life (ISWL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Preneed (funeral) whole life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Preneed (funeral) whole life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Preneed (funeral) whole life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Preneed (funeral) whole life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Term life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Term life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Term life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Term life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Universal life (UL) › Crediting rates › Account value bonus by policy year", "liability/universal_life.account_value_bonus_pct_by_policy_year", "in-force", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  account_value_bonus_pct_by_policy_year: []\""},
		{"product", "Universal life (UL) › Crediting rates › Account value bonus by policy year", "liability/universal_life.account_value_bonus_pct_by_policy_year", "rules", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  account_value_bonus_pct_by_policy_year: []\""},
		{"product", "Universal life (UL) › Crediting rates › Account value bonus by policy year", "liability/universal_life.account_value_bonus_pct_by_policy_year", "table", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  account_value_bonus_pct_by_policy_year: []\""},
		{"product", "Universal life (UL) › Crediting rates › Account value bonus by policy year", "liability/universal_life.account_value_bonus_pct_by_policy_year", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  account_value_bonus_pct_by_policy_year: []\""},
		{"product", "Universal life (UL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Universal life (UL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Universal life (UL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Universal life (UL) › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Universal life (UL) › Partial withdrawals › Partial withdrawals by policy year", "liability/universal_life.partial_withdrawal_by_policy_year", "in-force", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  partial_withdrawal_by_policy_year: []\""},
		{"product", "Universal life (UL) › Partial withdrawals › Partial withdrawals by policy year", "liability/universal_life.partial_withdrawal_by_policy_year", "rules", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  partial_withdrawal_by_policy_year: []\""},
		{"product", "Universal life (UL) › Partial withdrawals › Partial withdrawals by policy year", "liability/universal_life.partial_withdrawal_by_policy_year", "table", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  partial_withdrawal_by_policy_year: []\""},
		{"product", "Universal life (UL) › Partial withdrawals › Partial withdrawals by policy year", "liability/universal_life.partial_withdrawal_by_policy_year", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  partial_withdrawal_by_policy_year: []\""},
		{"product", "Whole life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "in-force", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Whole life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "rules", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Whole life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "table", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
		{"product", "Whole life › Lapse › Lapse skew by policy year", "liability/lapse.skew_by_policy_year", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  skew_by_policy_year: []\""},
	},
	"defaults written out": {
		{"product", "Endowment › Lapse › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Endowment › Lapse › Lapses in a premium month", "liability/lapse.on_due_date", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  on_due_date: after_premium\""},
		{"product", "Endowment › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Endowment › Product features › Death benefit after a survival benefit", "liability/endowment.face_after_survival_benefit", "value", "line 3 \"\" now \"endowment:\"; line 4 \"\" now \"  face_after_survival_benefit: unchanged\""},
		{"product", "Endowment › Product features › Death benefit", "liability/endowment.death_benefit", "value", "line 3 \"\" now \"endowment:\"; line 4 \"\" now \"  death_benefit: face\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Premiums › Premium type", "liability/account_value.premium_type", "value", "line 3 \"\" now \"account_value:\"; line 4 \"\" now \"  premium_type: single\""},
		{"product", "Fixed deferred annuity (FDA / MYGA) › Surrenders › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Fixed indexed annuity (FIA) › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Fixed indexed annuity (FIA) › Premiums › Premium type", "liability/fixed_indexed_annuity.premium_type", "value", "line 3 \"\" now \"fixed_indexed_annuity:\"; line 4 \"\" now \"  premium_type: single\""},
		{"product", "Fixed indexed annuity (FIA) › Surrenders › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Indexed universal life (IUL) › COI and charges › % of account value charge taken on", "liability/indexed_universal_life.pct_of_av_on", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  pct_of_av_on: start_of_month\""},
		{"product", "Indexed universal life (IUL) › COI and charges › COI table rates are", "liability/indexed_universal_life.coi.rate_basis", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    rate_basis: annual_divided_by_12\""},
		{"product", "Indexed universal life (IUL) › COI and charges › Charge source", "liability/indexed_universal_life.charge_source", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  charge_source: pro_rata\""},
		{"product", "Indexed universal life (IUL) › COI and charges › Per 1,000 charge on", "liability/indexed_universal_life.charges.per_1000_on", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  charges:\"; line 5 \"\" now \"    per_1000_on: current_face\""},
		{"product", "Indexed universal life (IUL) › COI and charges › Scale", "liability/indexed_universal_life.coi.scalar", "in-force", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    scalar: 1\""},
		{"product", "Indexed universal life (IUL) › COI and charges › Scale", "liability/indexed_universal_life.coi.scalar", "rules", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    scalar: 1\""},
		{"product", "Indexed universal life (IUL) › COI and charges › Scale", "liability/indexed_universal_life.coi.scalar", "table", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    scalar: 1\""},
		{"product", "Indexed universal life (IUL) › COI and charges › Scale", "liability/indexed_universal_life.coi.scalar", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    scalar: 1\""},
		{"product", "Indexed universal life (IUL) › Lapse › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Indexed universal life (IUL) › Lapse › Lapse when this runs out", "liability/indexed_universal_life.lapse_trigger", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  lapse_trigger: account_value\""},
		{"product", "Indexed universal life (IUL) › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Indexed universal life (IUL) › Product features › Net amount at risk discount rate", "liability/indexed_universal_life.nar_discount_rate", "in-force", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  nar_discount_rate: 0\""},
		{"product", "Indexed universal life (IUL) › Product features › Net amount at risk discount rate", "liability/indexed_universal_life.nar_discount_rate", "rules", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  nar_discount_rate: 0\""},
		{"product", "Indexed universal life (IUL) › Product features › Net amount at risk discount rate", "liability/indexed_universal_life.nar_discount_rate", "table", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  nar_discount_rate: 0\""},
		{"product", "Indexed universal life (IUL) › Product features › Net amount at risk discount rate", "liability/indexed_universal_life.nar_discount_rate", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  nar_discount_rate: 0\""},
		{"product", "Indexed universal life (IUL) › Product features › Net amount at risk taken on", "liability/indexed_universal_life.nar_on", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  nar_on: start_of_month\""},
		{"product", "Indexed universal life (IUL) › Product features › Surrender charge steps", "liability/indexed_universal_life.surrender_charge_grading", "value", "line 3 \"\" now \"indexed_universal_life:\"; line 4 \"\" now \"  surrender_charge_grading: annual\""},
		{"product", "Interest-sensitive whole life (ISWL) › Lapse › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Interest-sensitive whole life (ISWL) › Modeling › Conversion", "liability/interest_sensitive_whole_life.conversion", "value", "line 3 \"\" now \"interest_sensitive_whole_life:\"; line 4 \"\" now \"  conversion: annual\""},
		{"product", "Interest-sensitive whole life (ISWL) › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Interest-sensitive whole life (ISWL) › Product features › Excess interest", "liability/interest_sensitive_whole_life.increase", "value", "line 3 \"\" now \"interest_sensitive_whole_life:\"; line 4 \"\" now \"  increase: paid_up_additions\""},
		{"product", "Payout annuity (SPIA / DIA) › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Preneed (funeral) whole life › Lapse › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Preneed (funeral) whole life › Lapse › Lapses in a premium month", "liability/lapse.on_due_date", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  on_due_date: after_premium\""},
		{"product", "Preneed (funeral) whole life › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Preneed (funeral) whole life › Product features › Covers", "liability/eti_amount", "value", "line 3 \"\" now \"eti_amount: face_less_debt\""},
		{"product", "Preneed (funeral) whole life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "in-force", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Preneed (funeral) whole life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "rules", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Preneed (funeral) whole life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "table", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Preneed (funeral) whole life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "value", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Term life › Lapse › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Term life › Lapse › Lapses in a premium month", "liability/lapse.on_due_date", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  on_due_date: after_premium\""},
		{"product", "Term life › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Term life › Product features › Covers", "liability/eti_amount", "value", "line 3 \"\" now \"eti_amount: face_less_debt\""},
		{"product", "Term life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "in-force", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Term life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "rules", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Term life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "table", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Term life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "value", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Universal life (UL) › COI and charges › % of account value charge taken on", "liability/universal_life.pct_of_av_on", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  pct_of_av_on: start_of_month\""},
		{"product", "Universal life (UL) › COI and charges › COI table rates are", "liability/universal_life.coi.rate_basis", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    rate_basis: annual_divided_by_12\""},
		{"product", "Universal life (UL) › COI and charges › Per 1,000 charge on", "liability/universal_life.charges.per_1000_on", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  charges:\"; line 5 \"\" now \"    per_1000_on: current_face\""},
		{"product", "Universal life (UL) › COI and charges › Scale", "liability/universal_life.coi.scalar", "in-force", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    scalar: 1\""},
		{"product", "Universal life (UL) › COI and charges › Scale", "liability/universal_life.coi.scalar", "rules", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    scalar: 1\""},
		{"product", "Universal life (UL) › COI and charges › Scale", "liability/universal_life.coi.scalar", "table", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    scalar: 1\""},
		{"product", "Universal life (UL) › COI and charges › Scale", "liability/universal_life.coi.scalar", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  coi:\"; line 5 \"\" now \"    scalar: 1\""},
		{"product", "Universal life (UL) › Lapse › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Universal life (UL) › Lapse › Lapse when this runs out", "liability/universal_life.lapse_trigger", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  lapse_trigger: account_value\""},
		{"product", "Universal life (UL) › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Universal life (UL) › Product features › Net amount at risk discount rate", "liability/universal_life.nar_discount_rate", "in-force", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  nar_discount_rate: 0\""},
		{"product", "Universal life (UL) › Product features › Net amount at risk discount rate", "liability/universal_life.nar_discount_rate", "rules", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  nar_discount_rate: 0\""},
		{"product", "Universal life (UL) › Product features › Net amount at risk discount rate", "liability/universal_life.nar_discount_rate", "table", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  nar_discount_rate: 0\""},
		{"product", "Universal life (UL) › Product features › Net amount at risk discount rate", "liability/universal_life.nar_discount_rate", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  nar_discount_rate: 0\""},
		{"product", "Universal life (UL) › Product features › Net amount at risk taken on", "liability/universal_life.nar_on", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  nar_on: start_of_month\""},
		{"product", "Universal life (UL) › Product features › Surrender charge steps", "liability/universal_life.surrender_charge_grading", "value", "line 3 \"\" now \"universal_life:\"; line 4 \"\" now \"  surrender_charge_grading: annual\""},
		{"product", "Whole life › Lapse › Lapse monthly conversion", "liability/lapse.monthly_conversion", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Whole life › Lapse › Lapses in a premium month", "liability/lapse.on_due_date", "value", "line 3 \"\" now \"lapse:\"; line 4 \"\" now \"  on_due_date: after_premium\""},
		{"product", "Whole life › Mortality › Mortality monthly conversion", "liability/mortality.monthly_conversion", "value", "line 3 \"\" now \"mortality:\"; line 4 \"\" now \"  monthly_conversion: exponential\""},
		{"product", "Whole life › Product features › Covers", "liability/eti_amount", "value", "line 3 \"\" now \"eti_amount: face_less_debt\""},
		{"product", "Whole life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "in-force", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Whole life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "rules", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Whole life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "table", "line 3 \"\" now \"eti_election: 0\""},
		{"product", "Whole life › Product features › When a policy stops paying during the premium period", "liability/eti_election", "value", "line 3 \"\" now \"eti_election: 0\""},
	},
	"a fixture's text rewritten: comments, number forms, key order, flow and block style": {
		{"document", "Market data snapshot › General › Curves › Extrapolation method", "market/curves/extrapolation.method", "value", "line 9 \"    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}\" now \"    values: {10y: 0.04, 1y: 0.03, 3m: 0.028, 5y: 0.035}\""},
		{"document", "Reinvestment strategy › What it buys › Change the mix later › Shares", "strategy/weights_by_projection_year/weights", "value", "line 7 \"weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.4}\" now \"shortfall: sell_shortest\"; line 8 \"shortfall: sell_shortest\" now \"min_trade: 1000\"; line 9 \"min_trade: 1000\" now \"\""},
		{"document", "Financial statements › Investment income › Earned rate by product", "financials/nier_by_line", "value", "line 8 \"opening_assets: {scale_to: liabilities_plus_surplus}   # the holdings scaled to the opening reserves plus surplus\" now \"initial_surplus: 250000   # company capital and surplus at the valuation date\"; line 9 \"initial_surplus: 250000   # company capital and surplus at the valuation date\" now \"opening_assets:\"; line 10 \"\" now \"  scale_to: liabilities_plus_surplus\""},
		{"document", "Market data snapshot › General › Curves › Convergence tolerance", "market/curves/extrapolation.convergence_tolerance", "value", "line 9 \"    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}\" now \"    values: {10y: 0.04, 1y: 0.03, 3m: 0.028, 5y: 0.035}\""},
		{"document", "Reinvestment strategy › What it buys › Change the mix later › From year", "strategy/weights_by_projection_year/from_year", "value", "line 7 \"weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.4}\" now \"shortfall: sell_shortest\"; line 8 \"shortfall: sell_shortest\" now \"min_trade: 1000\"; line 9 \"min_trade: 1000\" now \"\""},
		{"document", "Scenario generator › AIRG › Mean reversion point", "generator/airg.mean_reversion_point.value", "value", "line 14 \"  mean_reversion_point: {history: ust20_history.csv}\" now \"  mean_reversion_point:\"; line 15 \"output:\" now \"    history: ust20_history.csv\"; line 16 \"  interest: out/airg_interest.yaml\" now \"output:\""},
		{"document", "Scenario generator › Starting curve › Or a curve file", "generator/starting_curve.file", "value", "line 10 \"  values: {3m: 0.0437, 6m: 0.0424, 1y: 0.0416, 2y: 0.0425, 3y: 0.0427, 5y: 0.0438,\" now \"  values: {10y: 0.0458, 1y: 0.0416, 20y: 0.0486, 2y: 0.0425, 30y: 0.0478, 3m: 0.0437, 3y: 0.0427, 5y: 0.0438, 6m: 0.0424, 7y: 0.0448}\"; line 11 \"           7y: 0.0448, 10y: 0.0458, 20y: 0.0486, 30y: 0.0478}\" now \"airg:\"; line 12 \"airg:\" now \"  parameters: default\""},
		{"document", "Asset overlay › Bonds › Default rate by rating", "asset_overlay/replace.defaults.by_rating", "value", "line 5 \"  defaults: {method: par_decrement, rate: 0.001, by_rating: {AA: 0.0005, A: 0.001}}\" now \"  defaults: {method: par_decrement, rate: 0.001, by_rating: {A: 0.001, AA: 0.0005}}\""},
		{"document", "Asset overlay › Strategy › Investment strategy", "asset_overlay/replace.strategy", "value", "line 6 \"  strategy: {kind: invest_new_money, weights: {short: 0.3, middle: 0.4, long: 0.3}, shortfall: sell_pro_rata, min_trade: 0.000001}\" now \"  strategy: {kind: invest_new_money, min_trade: 0.000001, shortfall: sell_pro_rata, weights: {long: 0.3, middle: 0.4, short: 0.3}}\""},
		{"document", "Financial statements › Investment income › Net investment earned rate", "financials/nier", "value", "line 8 \"opening_assets: {scale_to: liabilities_plus_surplus}   # the holdings scaled to the opening reserves plus surplus\" now \"initial_surplus: 250000   # company capital and surplus at the valuation date\"; line 9 \"initial_surplus: 250000   # company capital and surplus at the valuation date\" now \"opening_assets:\"; line 10 \"\" now \"  scale_to: liabilities_plus_surplus\""},
		{"document", "Market data snapshot › General › Curves › Compounding", "market/curves/rates.compounding", "value", "line 9 \"    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}\" now \"    values: {10y: 0.04, 1y: 0.03, 3m: 0.028, 5y: 0.035}\""},
		{"document", "Market data snapshot › General › Curves › Name", "market/curves/name", "value", "line 4 \"- name: rf\" now \"  - name: rf\"; line 5 \"  source: synthetic flat\" now \"    source: synthetic flat\"; line 6 \"  values:\" now \"    values: {10y: 0, 1y: 0, 3m: 0, 5y: 0}\""},
		{"document", "Market data snapshot › General › Curves › Published", "market/curves/published", "value", "line 9 \"    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}\" now \"    values: {10y: 0.04, 1y: 0.03, 3m: 0.028, 5y: 0.035}\""},
		{"document", "Market data snapshot › General › Curves › Quoted as", "market/curves/rates.type", "value", "line 9 \"    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}\" now \"    values: {10y: 0.04, 1y: 0.03, 3m: 0.028, 5y: 0.035}\""},
		{"document", "Market data snapshot › General › Curves › Rates by tenor", "market/curves/values", "value", "line 9 \"    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}\" now \"    values: {10y: 0.04, 1y: 0.03, 3m: 0.028, 5y: 0.035}\""},
		{"document", "Market data snapshot › General › Curves › Rates file", "market/curves/file", "value", "line 9 \"    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}\" now \"    values: {10y: 0.04, 1y: 0.03, 3m: 0.028, 5y: 0.035}\""},
		{"document", "Market data snapshot › General › Curves › Source", "market/curves/source", "value", "line 9 \"    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}\" now \"    values: {10y: 0.04, 1y: 0.03, 3m: 0.028, 5y: 0.035}\""},
		{"document", "Market data snapshot › General › Parameters › Name", "market/parameters/name", "value", "line 10 \"shocks:\" now \"\"; line 11 \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\" now \"shocks:\"; line 12 \"  - {name: s2, base: rf, kind: parallel, shift: -0.01}\" now \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\""},
		{"document", "Market data snapshot › General › Parameters › Source", "market/parameters/source", "value", "line 10 \"shocks:\" now \"\"; line 11 \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\" now \"shocks:\"; line 12 \"  - {name: s2, base: rf, kind: parallel, shift: -0.01}\" now \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\""},
		{"document", "Market data snapshot › General › Parameters › Unit", "market/parameters/unit", "value", "line 10 \"shocks:\" now \"\"; line 11 \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\" now \"shocks:\"; line 12 \"  - {name: s2, base: rf, kind: parallel, shift: -0.01}\" now \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\""},
		{"document", "Market data snapshot › General › Parameters › Value", "market/parameters/value", "value", "line 10 \"shocks:\" now \"\"; line 11 \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\" now \"shocks:\"; line 12 \"  - {name: s2, base: rf, kind: parallel, shift: -0.01}\" now \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\""},
		{"document", "Market data snapshot › General › Shock sets", "market/shock_sets", "value", "line 16 \"shock_sets:\" now \"shock_sets: {graded: {curve: rf, deterministic: graded_definition.yaml}, ny7: {curve: rf, deterministic: ny7}, three: {curve: rf, shocks: [s3, s1, s5]}, three_no_base: {base: false, curve: rf, shocks: [s3, s1, s5]}}\"; line 17 \"  three: {curve: rf, shocks: [s3, s1, s5]}\" now \"\"; line 18 \"  three_no_base: {curve: rf, shocks: [s3, s1, s5], base: false}\" now \"\""},
		{"document", "Market data snapshot › General › Shocks", "market/shocks", "value", "line 10 \"shocks:\" now \"shocks: [{name: s1, base: rf, kind: parallel, shift: 0.01}, {name: s2, base: rf, kind: parallel, shift: -0.01}, {name: s3, base: rf, kind: parallel, shift: 0.02}, {name: s4, base: rf, kind: parallel, shift: -0.02}, {name: s5, base: rf, kind: twist, long: 0.005, pivot: 5y, short: -0.005}]\"; line 11 \"  - {name: s1, base: rf, kind: parallel, shift: 0.01}\" now \"shock_sets:\"; line 12 \"  - {name: s2, base: rf, kind: parallel, shift: -0.01}\" now \"  three: {curve: rf, shocks: [s3, s1, s5]}\""},
		{"document", "Projection › General › Asset portfolios › Assumptions", "projection/asset_portfolios/assumptions", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Asset portfolios › Classes › Assumptions", "projection/asset_portfolios/classes/assumptions", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Asset portfolios › Classes › File format", "projection/asset_portfolios/classes/layout", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Asset portfolios › Classes › Files read beside it › File format", "projection/asset_portfolios/classes/companions/layout", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Asset portfolios › Classes › Files read beside it › File", "projection/asset_portfolios/classes/companions/file", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Asset portfolios › Classes › Holdings file", "projection/asset_portfolios/classes/file", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Asset portfolios › Classes › Name", "projection/asset_portfolios/classes/name", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Asset portfolios › Classes › Type", "projection/asset_portfolios/classes/type", "value", "line 165 \"    assumptions: ../ebs/assets/assumptions.yaml\" now \"    classes:\"; line 166 \"    classes:\" now \"      - name: p_term\"; line 167 \"      - {name: p_term, file: assets/holdings_term.csv, layout: ../ebs/assets/layout.yaml, assumptions: ../ebs/assets/class_assumptions.yaml}\" now \"        file: assets/holdings_term.csv\""},
		{"document", "Projection › General › Asset portfolios › Name", "projection/asset_portfolios/name", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Asset portfolios › Tags", "projection/asset_portfolios/tags", "value", "line 29 \"    assumptions: assets/portfolio_assumptions.yaml   # rating scheme, default method, sale priority\" now \"    classes:\"; line 30 \"    classes:                                         # each holdings file with its own assumptions\" now \"      - name: Bonds\"; line 31 \"      - name: Bonds\" now \"        type: bonds\""},
		{"document", "Projection › General › Interest rate scenarios", "projection/scenarios.interest", "value", "line 15 \"  interest: assets/interest_scenarios.yaml   # the curve the crediting rate and the assets read\" now \"  interest: assets/interest_scenarios.yaml        # the curve the crediting rate and the assets read\""},
		{"document", "Projection › General › Products in this model › Allow repeated policy IDs", "projection/lines_of_business/allow_duplicate_ids", "value", "line 15 \"    reinsurance: deal_7.yaml\" now \"    reserve_method: pv_cash_flows\"; line 16 \"    reserve_method: pv_cash_flows\" now \"    reinsurance: deal_7.yaml\"; line 22 \"    reinsurance: deal_7.yaml\" now \"    reserve_method: pv_cash_flows\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Allowance by policy year", "reinsurance/treaties/allowance_pct_of_premium_by_policy_year", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Band from (retention)", "reinsurance/treaties/excess_of_retention", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Band up to (layer limit)", "reinsurance/treaties/layer_limit", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Ceding commission (% of ceded reserve)", "reinsurance/treaties/initial_ceding_commission_pct_of_ceded_reserve", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Ceding commission", "reinsurance/treaties/initial_ceding_commission", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Covers", "reinsurance/treaties/applies_to", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Interest credited", "reinsurance/treaties/modco_rate", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Name", "reinsurance/treaties/name", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Only records tagged with it", "reinsurance/treaties/applies_to_treaty_field", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Rates are not guaranteed", "reinsurance/treaties/rates_not_guaranteed", "value", "line 13 \"    layer_limit: 10000000\" now \"    quota_share: 0.4\"; line 14 \"    quota_share: 0.40\" now \"    layer_limit: 10000000\"; line 16 \"    rates:\" now \"    rates: {table: yrt_rates_made_up.csv, scalar: 1}\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Recapture after policy year", "reinsurance/treaties/recapture_after_policy_year", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Recapture fee (% of ceded reserve)", "reinsurance/treaties/recapture_fee_pct_of_ceded_reserve", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Recapture fee", "reinsurance/treaties/recapture_fee", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Recapture on a date", "reinsurance/treaties/recapture_date", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Reinsurer", "reinsurance/treaties/reinsurer", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Retention follows the amount at risk", "reinsurance/treaties/retention_basis", "value", "line 13 \"    layer_limit: 10000000\" now \"    quota_share: 0.4\"; line 14 \"    quota_share: 0.40\" now \"    layer_limit: 10000000\"; line 16 \"    rates:\" now \"    rates: {table: yrt_rates_made_up.csv, scalar: 1}\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Share ceded", "reinsurance/treaties/quota_share", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Takes effect", "reinsurance/treaties/effective", "value", "line 6 \"  - {name: synthetic_modco, form: modco, quota_share: 0.5, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\" now \"  - name: synthetic_modco\"; line 7 \"\" now \"    form: modco\"; line 8 \"\" now \"    quota_share: 0.5\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Treaty fee per policy", "reinsurance/treaties/per_policy_annual", "value", "line 13 \"    layer_limit: 10000000\" now \"    quota_share: 0.4\"; line 14 \"    quota_share: 0.40\" now \"    layer_limit: 10000000\"; line 16 \"    rates:\" now \"    rates: {table: yrt_rates_made_up.csv, scalar: 1}\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › Works on what the treaties above leave you", "reinsurance/treaties/applies_to_retained", "value", "line 13 \"    layer_limit: 10000000\" now \"    quota_share: 0.4\"; line 14 \"    quota_share: 0.40\" now \"    layer_limit: 10000000\"; line 16 \"    rates:\" now \"    rates: {table: yrt_rates_made_up.csv, scalar: 1}\""},
		{"document", "Reinsurance treaties › Reinsurance › Treaties › YRT rates", "reinsurance/treaties/rates", "value", "line 13 \"    layer_limit: 10000000\" now \"    quota_share: 0.4\"; line 14 \"    quota_share: 0.40\" now \"    layer_limit: 10000000\"; line 16 \"    rates:\" now \"    rates: {table: yrt_rates_made_up.csv, scalar: 1}\""},
		{"document", "Reinvestment strategy › Cash › Cash rate", "strategy/cash.rate", "value", "line 17 \"cash: {rate: {tenor: 3m, scalar: 1.0, spread: -0.0025}, minimum_pct: 0.01}\" now \"cash: {rate: {tenor: 3m, scalar: 1, spread: -0.0025}, minimum_pct: 0.01}\""},
		{"document", "Reinvestment strategy › Costs of what it buys › Default rate", "strategy/bought_assets.defaults.rate", "value", "line 28 \"      - {rating: BB, value: 0.0060}\" now \"      - {rating: BB, value: 0.006}\"; line 29 \"      - {value: 0.0020}\" now \"      - {value: 0.002}\""},
		{"document", "Reinvestment strategy › Costs of what it buys › Investment expense", "strategy/bought_assets.investment_expense", "value", "line 21 \"  investment_expense: 0.0010\" now \"  investment_expense: 0.001\""},
		{"document", "Reinvestment strategy › What it buys › What it buys › Coupons a year", "strategy/templates/frequency", "value", "line 12 \"  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}\" now \"  - name: corp_a_10y\"; line 13 \"  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}\" now \"    term_years: 10\"; line 14 \"\" now \"    frequency: \\\"2\\\"\""},
		{"document", "Reinvestment strategy › What it buys › What it buys › Floating on tenor", "strategy/templates/floating.index", "value", "line 12 \"  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}\" now \"  - name: corp_a_10y\"; line 13 \"  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}\" now \"    term_years: 10\"; line 14 \"\" now \"    frequency: \\\"2\\\"\""},
		{"document", "Reinvestment strategy › What it buys › What it buys › Rating", "strategy/templates/rating", "value", "line 12 \"  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}\" now \"  - name: corp_a_10y\"; line 13 \"  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}\" now \"    term_years: 10\"; line 14 \"\" now \"    frequency: \\\"2\\\"\""},
		{"document", "Reinvestment strategy › What it buys › What it buys › SBA category", "strategy/templates/sba_category", "value", "line 12 \"  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}\" now \"  - name: corp_a_10y\"; line 13 \"  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}\" now \"    term_years: 10\"; line 14 \"\" now \"    frequency: \\\"2\\\"\""},
		{"document", "Reinvestment strategy › What it buys › What it buys › Sector", "strategy/templates/asset_class", "value", "line 12 \"  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}\" now \"  - name: corp_a_10y\"; line 13 \"  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}\" now \"    term_years: 10\"; line 14 \"\" now \"    frequency: \\\"2\\\"\""},
		{"document", "Reinvestment strategy › What it buys › What it buys › Spread", "strategy/templates/spread", "value", "line 12 \"  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}\" now \"  - name: corp_a_10y\"; line 13 \"  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}\" now \"    term_years: 10\"; line 14 \"\" now \"    frequency: \\\"2\\\"\""},
		{"document", "Reinvestment strategy › What it buys › What it buys › Term", "strategy/templates/term_years", "value", "line 12 \"  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}\" now \"  - name: corp_a_10y\"; line 13 \"  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}\" now \"    term_years: 10\"; line 14 \"\" now \"    frequency: \\\"2\\\"\""},
		{"document", "Run › Advanced › Detail for policies", "run/detail", "value", "line 13 \"detail: SML100000,SML100002    # list the policies you want monthly detail for (comma-separated IDs)\" now \"detail: \\\"SML100000,SML100002\\\"  # list the policies you want monthly detail for (comma-separated IDs)\""},
		{"document", "Sales plan › General › Every policy", "plan/mix.every_policy", "value", "line 9 \"  every_policy:\" now \"  every_policy: {pay_years: 1, premium_mode: single}\"; line 10 \"    premium_mode: single\" now \"  splits:\"; line 11 \"    pay_years: 1\" now \"    plan_code: {SPDA7: 0.70, SPDA5: 0.30}\""},
		{"document", "Sales plan › General › Issue day", "plan/issue_day", "value", "line 7 \"size: annual_premium\" now \"\"; line 8 \"mix:\" now \"size: annual_premium\"; line 9 \"  every_policy:\" now \"mix:\""},
		{"document", "Sales plan › General › Splits", "plan/mix.splits", "value", "line 12 \"  splits:\" now \"  splits: {issue_age: {45-49: 0.06, 50-54: 0.1, 55-59: 0.17, 60-64: 0.24, 65-69: 0.21, 70-74: 0.13, 75-79: 0.06, 80-84: 0.03}, modal_premium: {\\\"100000\\\": 0.3, \\\"25000\\\": 0.2, \\\"250000\\\": 0.15, \\\"50000\\\": 0.35}, plan_code: {SPDA5: 0.3, SPDA7: 0.7}, sex: {F: 0.45, M: 0.55}}\"; line 13 \"    plan_code: {SPDA7: 0.70, SPDA5: 0.30}\" now \"  only:\"; line 14 \"    sex: {M: 0.55, F: 0.45}\" now \"    - when: {plan_code: SPDA5}\""},
		{"document", "Sales plan › General › Through each year", "plan/seasonality", "value", "line 7 \"size: annual_premium\" now \"\"; line 8 \"mix:\" now \"size: annual_premium\"; line 9 \"  every_policy:\" now \"mix:\""},
		{"document", "Scenario generator › Forward curve › Floor", "generator/forward.floor", "value", "line 11 \"  floor: 0.0\" now \"  floor: 0\""},
		{"document", "Scenario generator › Generator › Funds", "generator/funds", "value", "line 10 \"funds: {SP500: Large Cap, BONDS: Long Inv Corp Bonds}\" now \"funds: {BONDS: Long Inv Corp Bonds, SP500: Large Cap}\""},
		{"document", "Scenario generator › Starting curve › Rates by tenor", "generator/starting_curve.values", "value", "line 10 \"  values: {3m: 0.0437, 6m: 0.0424, 1y: 0.0416, 2y: 0.0425, 3y: 0.0427, 5y: 0.0438,\" now \"  values: {10y: 0.0458, 1y: 0.0416, 20y: 0.0486, 2y: 0.0425, 30y: 0.0478, 3m: 0.0437, 3y: 0.0427, 5y: 0.0438, 6m: 0.0424, 7y: 0.0448}\"; line 11 \"           7y: 0.0448, 10y: 0.0458, 20y: 0.0486, 30y: 0.0478}\" now \"airg:\"; line 12 \"airg:\" now \"  parameters: default\""},
		{"document", "Sensitivities › General › Sensitivities › Every portfolio", "sensitivities/sensitivities/all_portfolios", "value", "line 6 \"    all_lines: sens/all_stress.yaml\" now \"    lines:\"; line 7 \"    lines:\" now \"      preneed: sens/preneed_stress.yaml\"; line 8 \"      preneed: sens/preneed_stress.yaml\" now \"      fda: sens/fda_stress.yaml\""},
		{"document", "Sensitivities › General › Sensitivities › Every product", "sensitivities/sensitivities/all_lines", "value", "line 6 \"    all_lines: sens/all_stress.yaml\" now \"    lines:\"; line 7 \"    lines:\" now \"      preneed: sens/preneed_stress.yaml\"; line 8 \"      preneed: sens/preneed_stress.yaml\" now \"      fda: sens/fda_stress.yaml\""},
		{"document", "Sensitivities › General › Sensitivities › Financial statements", "sensitivities/sensitivities/financials", "value", "line 6 \"    all_lines: sens/all_stress.yaml\" now \"    lines:\"; line 7 \"    lines:\" now \"      preneed: sens/preneed_stress.yaml\"; line 8 \"      preneed: sens/preneed_stress.yaml\" now \"      fda: sens/fda_stress.yaml\""},
		{"document", "Sensitivities › General › Sensitivities › Name", "sensitivities/sensitivities/name", "value", "line 6 \"    all_lines: sens/all_stress.yaml\" now \"    lines:\"; line 7 \"    lines:\" now \"      preneed: sens/preneed_stress.yaml\"; line 8 \"      preneed: sens/preneed_stress.yaml\" now \"      fda: sens/fda_stress.yaml\""},
		{"document", "Sensitivities › General › Sensitivities › Portfolios changed", "sensitivities/sensitivities/portfolios", "value", "line 6 \"    all_lines: sens/all_stress.yaml\" now \"    lines:\"; line 7 \"    lines:\" now \"      preneed: sens/preneed_stress.yaml\"; line 8 \"      preneed: sens/preneed_stress.yaml\" now \"      fda: sens/fda_stress.yaml\""},
		{"document", "Sensitivities › General › Sensitivities › Products changed", "sensitivities/sensitivities/lines", "value", "line 6 \"    all_lines: sens/all_stress.yaml\" now \"    lines:\"; line 7 \"    lines:\" now \"      preneed: sens/preneed_stress.yaml\"; line 8 \"      preneed: sens/preneed_stress.yaml\" now \"      fda: sens/fda_stress.yaml\""},
		{"document", "Sensitivities › General › Sensitivities › Strategy", "sensitivities/sensitivities/strategy", "value", "line 6 \"    all_lines: sens/all_stress.yaml\" now \"    lines:\"; line 7 \"    lines:\" now \"      preneed: sens/preneed_stress.yaml\"; line 8 \"      preneed: sens/preneed_stress.yaml\" now \"      fda: sens/fda_stress.yaml\""},
		{"document", "Valuation › General › Moody's averages", "valuation/us_stat.vm20.npr_rates.series", "value", "line 15 \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}\" now \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, \\\"10to20\\\": 0.035, gt20: 0.0325}}\""},
		{"document", "Valuation › General › Rate, guarantees of 10 to 20 years", "valuation/us_stat.vm20.npr_rates.seed.10to20", "value", "line 15 \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}\" now \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, \\\"10to20\\\": 0.035, gt20: 0.0325}}\""},
		{"document", "Valuation › General › Rate, guarantees of 10 years or less", "valuation/us_stat.vm20.npr_rates.seed.le10", "value", "line 15 \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}\" now \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, \\\"10to20\\\": 0.035, gt20: 0.0325}}\""},
		{"document", "Valuation › General › Rate, guarantees over 20 years", "valuation/us_stat.vm20.npr_rates.seed.gt20", "value", "line 15 \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}\" now \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, \\\"10to20\\\": 0.035, gt20: 0.0325}}\""},
		{"document", "Valuation › General › Values by close", "valuation/at_close", "value", "line 20 \"at_close:\" now \"at_close: {\\\"2026-01-31\\\": {market: ../market/2026-01-31.yaml}}\"; line 21 \"  2026-01-31:\" now \"\"; line 22 \"    market: ../market/2026-01-31.yaml\" now \"\""},
		{"document", "Valuation › General › Year", "valuation/us_stat.vm20.npr_rates.seed.year", "value", "line 15 \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}\" now \"    npr_rates: {series: ../../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, \\\"10to20\\\": 0.035, gt20: 0.0325}}\""},
	},
}

// replaySources name how a value is given: as a value, from a table, from
// an in-force column, as Varies by rules.
const (
	srcValue   = "value"
	srcTable   = "table"
	srcInforce = "in-force"
	srcRules   = "rules"
)

type replayRun struct {
	all      bool
	mu       sync.Mutex
	counts   map[string]int // area/source → cases
	failures []string
	refused  []string // not exercised: the page said Not saved
	pairs    []string // the cases of two edits in one save
	// held is replayRestoreKnown by area|name|source; ran counts the
	// cases by the same key, heldNow the held ones that differed as held.
	held    map[string]heldDiff
	ran     map[string]int
	heldNow map[string]bool
	unheld  []heldDiff // restore differences not held as they are, as entries
	// heldRead is replayReadBackKnown by key; readRan the held ones whose
	// case ran, readNow those that read back as held.
	heldRead map[string]heldReadBack
	readRan  map[string]bool
	readNow  map[string]bool

	fixturesOnce sync.Once
	fixtureDocs  map[docKind][]map[string]any
}

func (r *replayRun) count(area, source string) {
	r.mu.Lock()
	r.counts[area+"/"+source]++
	r.mu.Unlock()
}

func (r *replayRun) fail(t *testing.T, area, name, source, what string) {
	t.Helper()
	line := fmt.Sprintf("%s | %s | %s: %s", area, name, source, what)
	r.mu.Lock()
	r.failures = append(r.failures, line)
	r.mu.Unlock()
	t.Error(line)
}

func (r *replayRun) report(t *testing.T) {
	var b strings.Builder
	areas := map[string]int{}
	for _, k := range slices.Sorted(maps.Keys(r.counts)) {
		areas[strings.Split(k, "/")[0]] += r.counts[k]
	}
	scope := "first product type per field"
	if r.all {
		scope = "every product type"
	}
	fmt.Fprintf(&b, "Every-field save replay (%s)\n", scope)
	for _, a := range slices.Sorted(maps.Keys(areas)) {
		fmt.Fprintf(&b, "%s: %d cases (", a, areas[a])
		var parts []string
		for _, src := range []string{srcValue, srcTable, srcInforce, srcRules, "two edits"} {
			if n := r.counts[a+"/"+src]; n > 0 {
				parts = append(parts, fmt.Sprintf("%s %d", src, n))
			}
		}
		fmt.Fprintf(&b, "%s)\n", strings.Join(parts, ", "))
	}
	sort.Strings(r.failures)
	fmt.Fprintf(&b, "failing: %d\n", len(r.failures))
	for _, f := range r.failures {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	sort.Strings(r.refused)
	fmt.Fprintf(&b, "not exercised (the save was refused: the page says Not saved): %d\n", len(r.refused))
	for _, f := range r.refused {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	if len(r.unheld) > 0 {
		fmt.Fprintf(&b, "restore differences not held as they are, as replayRestoreKnown entries:\n")
		sort.Slice(r.unheld, func(i, j int) bool { return r.unheld[i].key() < r.unheld[j].key() })
		for _, h := range r.unheld {
			fmt.Fprintf(&b, "  {%q, %q, %q, %q, %q},\n", h.area, h.name, h.id, h.source, h.diff)
		}
	}
	fmt.Fprintf(&b, "two edits in one save: %d\n", len(r.pairs))
	sort.Strings(r.pairs)
	for _, f := range r.pairs {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	fmt.Fprintf(&b, "held read-back faults (%s): %d of %d held\n", replayReadBackReason, len(r.readNow), len(replayReadBackKnown))
	for _, h := range replayReadBackKnown {
		fmt.Fprintf(&b, "  %s | %s | %s: set %s, reopened %s\n", h.area, h.name, h.source, h.set, h.got)
	}
	fmt.Fprintf(&b, "held restore differences (%s), as they differed in this run:\n", replayHeldReason)
	for _, kind := range slices.Sorted(maps.Keys(replayRestoreKnown)) {
		n := 0
		for _, h := range replayRestoreKnown[kind] {
			if r.heldNow[h.key()] {
				n++
			}
		}
		fmt.Fprintf(&b, "  %s: %d of %d held\n", kind, n, len(replayRestoreKnown[kind]))
	}
	t.Log("\n" + b.String())
	if p := os.Getenv("REPLAY_REPORT"); p != "" {
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			t.Error(err)
		}
	}
}

// replayTable and replayAttr are the table and the in-force attribute a
// source field is set to read.
const (
	replayTable = "replay_rates.csv"
	replayAttr  = "replay_attr"
	// replayWholeTable is a table of 2s, for a field that takes whole
	// numbers or at least 1; replaySmallTable one of 0.001s.
	replayWholeTable = "replay_whole.csv"
	replaySmallTable = "replay_small.csv"
)

// replayRules is a Varies by rule list: one value for one sex, another for
// any other.
func replayRules(v any) any {
	return []any{
		map[string]any{"when": map[string]any{"sex": "female"}, "value": v},
		map[string]any{"when": map[string]any{}, "value": v},
	}
}

// replaySourcesOf are the sources a field's page offers: a varied field's
// standard source menu offers a table (numbers, lists by year, choices),
// a column of the in-force file (numbers read per record, lists by year)
// and Varies by….
func replaySourcesOf(kind docKind, f assumptionField) []string {
	out := []string{srcValue}
	if kind != docLiability || !isVarying(f.Kind) || f.ValueOnly {
		return out
	}
	switch f.Kind {
	case kindVNumber, kindVVector, kindVVectorEnding, kindVChoice:
		out = append(out, srcTable)
	}
	switch f.Kind {
	case kindVNumber, kindVVector, kindVVectorEnding:
		if !f.NoRecord {
			out = append(out, srcInforce)
		}
	}
	return append(out, srcRules)
}

// sources are the sources a case replays: on a sensitivity's file, in the
// fast subset, the value alone (a sensitivity's save is the slow one).
func (r *replayRun) sources(f assumptionField, sens bool) []string {
	if sens && !r.all {
		return []string{srcValue}
	}
	return replaySourcesOf(docLiability, f)
}

// replayValue is the page value of a field from a source; cur is the
// field's value as the page opened it (a switch is set to its other state).
func replayValue(f assumptionField, source string, cur any) any {
	raw := func(m map[string]any) any { return []any{map[string]any{"when": map[string]any{}, "raw": m}} }
	switch source {
	case srcTable:
		return raw(map[string]any{"from_table": replayTable})
	case srcInforce:
		return raw(map[string]any{"from_inforce": replayAttr})
	case srcRules:
		rules, _ := roundTripSample(f).([]any)
		first, _ := rules[0].(map[string]any)
		return replayRules(first["value"])
	}
	if f.Kind == kindBool {
		return cur != true
	}
	if f.Kind == kindRateSource {
		return map[string]any{"rate": 0.04}
	}
	if (f.List || f.Kind == kindTextList) && len(f.Options) > 0 {
		return []any{f.Options[0]} // a list of the choice's words
	}
	return roundTripSample(f)
}

// setIn is cur, the page's value of the fixture's top key, with the
// fixture's field set to v: in the first item of each list it passes
// through (the first rule's, in a list that varies), an item made, named,
// where there is none.
func (f fieldFixture) setIn(cur, v any) any {
	return f.setLevel(0, jsonRound(cur), v)
}

// readIn is the fixture's field in v as setIn sets it: in the first item
// of each list.
func (f fieldFixture) readIn(v any) any {
	for i, row := range f.path[:len(f.path)-1] {
		shape := roundTripShape(row)
		if shape == kindVList {
			rules, _ := v.([]any)
			if len(rules) == 0 {
				return nil
			}
			r, _ := rules[0].(map[string]any)
			v = r["value"]
		}
		if shape == kindList || shape == kindVList {
			list, _ := v.([]any)
			if len(list) == 0 {
				return nil
			}
			v = list[0]
		}
		item, _ := v.(map[string]any)
		v = item[f.path[i+1].Key]
	}
	return v
}

func (f fieldFixture) setLevel(i int, cur, v any) any {
	if i == len(f.path)-1 {
		return v
	}
	row, child := f.path[i], f.path[i+1]
	shape := roundTripShape(row)
	inItem := func(item map[string]any) map[string]any {
		if item == nil {
			item = map[string]any{}
			if shape == kindList || shape == kindVList {
				for _, c := range row.Item {
					if c.Key == "name" && child.Key != "name" {
						item["name"] = "replay"
					}
				}
			}
		}
		item[child.Key] = f.setLevel(i+1, item[child.Key], v)
		return item
	}
	first := func(list []any) []any {
		var item map[string]any
		if len(list) > 0 {
			item, _ = list[0].(map[string]any)
		}
		item = inItem(item)
		if len(list) == 0 {
			return []any{item}
		}
		list[0] = item
		return list
	}
	switch shape {
	case kindList:
		list, _ := cur.([]any)
		return first(list)
	case kindVList:
		rules, _ := cur.([]any)
		if len(rules) == 0 {
			return roundTripRule(first(nil))
		}
		r, _ := rules[0].(map[string]any)
		list, _ := r["value"].([]any)
		r["value"] = first(list)
		return rules
	}
	item, _ := cur.(map[string]any)
	return inItem(item)
}

// replayDep is a field set with another: its id (kind/key/.../leaf) and
// its value as one value for every policy.
type replayDep struct {
	id    string
	value any
}

// replayWith are the fields a field depends on, by its id (or its id and
// the value set, id=value): set with it in one save, as the page asks
// before it takes the field (the loader's message names each).
var replayWith = map[string][]replayDep{
	// "Present value test maturity = 0 must be at least 1".
	"liability/account_value.contract.minimum_cash_value.present_value_test.max_rate_over_contract": {{"liability/account_value.contract.minimum_cash_value.present_value_test.maturity_years", float64(5)}},
	// "nier is for investment income: nier; remove it or switch".
	// ("opening_assets is for investment income: asset_portfolio").
	"financials/nier":         {{"financials/investment_income", "nier"}, {"financials/opening_assets.scale_to", nil}},
	"financials/nier_by_line": {{"financials/investment_income", "nier"}, {"financials/opening_assets.scale_to", nil}, {"financials/nier", 0.04}},
	// Switched to a fixed earned rate: its rate, and no opening assets.
	"financials/investment_income=nier": {{"financials/nier", 0.04}, {"financials/opening_assets.scale_to", nil}},
	// "give exactly one of value or history"; "give exactly one of values
	// or file".
	"generator/airg.mean_reversion_point.value": {{"generator/airg.mean_reversion_point.history", nil}},
	"generator/starting_curve.file":             {{"generator/starting_curve.values", nil}},
	// A mix item: its name, rating and weight (the weights sum to 1).
	"asset_overlay/reinvest_as.frequency":  {{"asset_overlay/reinvest_as.mix/name", "replay"}, {"asset_overlay/reinvest_as.mix/rating", "A"}, {"asset_overlay/reinvest_as.mix/weight", float64(1)}},
	"asset_overlay/reinvest_as.label":      {{"asset_overlay/reinvest_as.mix/name", "replay"}, {"asset_overlay/reinvest_as.mix/rating", "A"}, {"asset_overlay/reinvest_as.mix/weight", float64(1)}},
	"asset_overlay/reinvest_as.mix/name":   {{"asset_overlay/reinvest_as.mix/rating", "A"}, {"asset_overlay/reinvest_as.mix/weight", float64(1)}},
	"asset_overlay/reinvest_as.mix/rating": {{"asset_overlay/reinvest_as.mix/name", "replay"}, {"asset_overlay/reinvest_as.mix/weight", float64(1)}},
	"asset_overlay/reinvest_as.mix/weight": {{"asset_overlay/reinvest_as.mix/name", "replay"}, {"asset_overlay/reinvest_as.mix/rating", "A"}},
	// Change the mix later: its first entry is from year 1, with shares.
	"strategy/weights_by_projection_year/targets": {{"strategy/weights", nil}, {"strategy/weights_by_projection_year/from_year", float64(1)}, {"strategy/weights_by_projection_year/weights", map[string]any{"corp_a_10y": 0.5, "corp_bbb_5y": 0.5}}},
	// A curve's extrapolation: "missing required key method",
	// "last_liquid_point".
	// (Smith-Wilson also needs the ultimate forward rate and the
	// convergence point; the last liquid point is a tenor of the curve.)
	"market/curves/extrapolation.method=smith_wilson":   {{"market/curves/extrapolation.last_liquid_point", "10y"}, {"market/curves/extrapolation.ultimate_forward_rate", 0.036}, {"market/curves/extrapolation.convergence_point", "60y"}, {"market/curves/extrapolation.convergence_tolerance", 0.0001}},
	"market/curves/extrapolation.method=flat_forward":   {{"market/curves/extrapolation.last_liquid_point", "10y"}},
	"market/curves/extrapolation.last_liquid_point":     {{"market/curves/extrapolation.method", "flat_forward"}},
	"market/curves/extrapolation.ultimate_forward_rate": {{"market/curves/extrapolation.method", "smith_wilson"}, {"market/curves/extrapolation.last_liquid_point", "10y"}, {"market/curves/extrapolation.convergence_point", "60y"}},
	"market/curves/extrapolation.convergence_point":     {{"market/curves/extrapolation.method", "smith_wilson"}, {"market/curves/extrapolation.last_liquid_point", "10y"}, {"market/curves/extrapolation.ultimate_forward_rate", 0.036}},
	"market/curves/extrapolation.convergence_tolerance": {{"market/curves/extrapolation.method", "smith_wilson"}, {"market/curves/extrapolation.last_liquid_point", "10y"}, {"market/curves/extrapolation.ultimate_forward_rate", 0.036}, {"market/curves/extrapolation.convergence_point", "60y"}},
	// "give exactly one of values or file"; a parameter's "missing
	// required key value".
	"market/curves/file":       {{"market/curves/values", nil}},
	"market/parameters/name":   {{"market/parameters/value", 0.01}},
	"market/parameters/source": {{"market/parameters/value", 0.01}},
	"market/parameters/unit":   {{"market/parameters/value", 0.01}},
	// A row filter: "give one test"; a test's "missing required key field".
	"projection/lines_of_business/keep_records/field":    {{"projection/lines_of_business/keep_records/at_least", float64(0)}},
	"projection/lines_of_business/keep_records/above":    {{"projection/lines_of_business/keep_records/field", "issue_age"}},
	"projection/lines_of_business/keep_records/at_least": {{"projection/lines_of_business/keep_records/field", "issue_age"}},
	"projection/lines_of_business/keep_records/below":    {{"projection/lines_of_business/keep_records/field", "issue_age"}},
	"projection/lines_of_business/keep_records/at_most":  {{"projection/lines_of_business/keep_records/field", "issue_age"}},
	"projection/lines_of_business/keep_records/between":  {{"projection/lines_of_business/keep_records/field", "issue_age"}},
	"projection/lines_of_business/keep_records/blank":    {{"projection/lines_of_business/keep_records/field", "issue_age"}},
	"projection/lines_of_business/keep_records/in":       {{"projection/lines_of_business/keep_records/field", "sex"}},
	"projection/lines_of_business/keep_records/not_in":   {{"projection/lines_of_business/keep_records/field", "sex"}},
	"projection/lines_of_business/keep_records/left_out": {{"projection/lines_of_business/keep_records/field", "sex"}, {"projection/lines_of_business/keep_records/in", []any{"M"}}},
	// "is a deal's key: add deal: or remove it".
	"reinsurance/assets.portfolio":        {{"reinsurance/deal", "replay"}},
	"reinsurance/assets.kind":             {{"reinsurance/deal", "replay"}},
	"reinsurance/intercompany.assumed_by": {{"reinsurance/deal", "replay"}},
	// "a recapture fee needs a recapture"; "a ceding commission at
	// inception needs effective".
	"reinsurance/treaties/recapture_fee":                                  {{"reinsurance/treaties/recapture_after_policy_year", float64(10)}},
	"reinsurance/treaties/recapture_fee_pct_of_ceded_reserve":             {{"reinsurance/treaties/recapture_after_policy_year", float64(10)}},
	"reinsurance/treaties/initial_ceding_commission":                      {{"reinsurance/treaties/effective", "2026-01-31"}},
	"reinsurance/treaties/initial_ceding_commission_pct_of_ceded_reserve": {{"reinsurance/treaties/effective", "2026-01-31"}},
	// "give borrowing limit, or remove beyond the limit"; "limits
	// borrowing under strategy.shortfall: borrow".
	"strategy/beyond_limit":             {{"strategy/shortfall", "borrow"}, {"strategy/cash.borrowing_limit_pct", 0.05}},
	"strategy/cash.borrowing_limit_pct": {{"strategy/shortfall", "borrow"}, {"strategy/beyond_limit", "sell_pro_rata"}},
	// "missing required key Months to grade".
	"strategy/spreads.long_term_table": {{"strategy/spreads.grade_months", float64(36)}},
	// "give weights or change the mix later, not both".
	"strategy/weights_by_projection_year/from_year": {{"strategy/weights", nil}, {"strategy/weights_by_projection_year/weights", map[string]any{"corp_a_10y": 0.5, "corp_bbb_5y": 0.5}}},
	"strategy/weights_by_projection_year/weights":   {{"strategy/weights", nil}, {"strategy/weights_by_projection_year/from_year", float64(1)}},
}

// replaySamples are the values a field takes in place of its kind's
// sample, by id, where the kind's sample cannot be one: a date as text, a
// mix's one weight, a file the replay writes (dir is the file's folder).
var replaySamples = map[string]func(dir string) any{
	"reinsurance/treaties/effective":                func(string) any { return "2026-01-31" },
	"asset_overlay/reinvest_as.mix/weight":          func(string) any { return float64(1) },
	"strategy/templates/rating":                     func(string) any { return "BBB" },
	"strategy/weights_by_projection_year/from_year": func(string) any { return float64(1) },
	"strategy/weights_by_projection_year/weights":   func(string) any { return map[string]any{"corp_a_10y": 0.5, "corp_bbb_5y": 0.5} },
	"generator/airg.funds":                          func(string) any { return []any{"money_market"} },
	"generator/airg.subset":                         func(string) any { return "none" },
	"generator/starting_curve.file": func(dir string) any {
		os.WriteFile(filepath.Join(dir, "replay_curve.csv"), []byte("tenor,rate\n1y,0.03\n10y,0.035\n"), 0o644)
		return "replay_curve.csv"
	},
	// testdata's index scenarios: the description and the file it reads.
	"projection/scenarios.index": func(dir string) any {
		td, _ := filepath.Abs("../../testdata")
		for _, f := range []string{"index_scenarios.yaml", "index_scenarios.csv"} {
			raw, _ := os.ReadFile(filepath.Join(td, f))
			os.WriteFile(filepath.Join(dir, "replay_"+f), []byte(strings.ReplaceAll(string(raw), "index_scenarios.csv", "replay_index_scenarios.csv")), 0o644)
		}
		return "replay_index_scenarios.yaml"
	},
	"strategy/templates/floating.index": func(string) any { return "3m" },
	"strategy/buckets/ratings":          func(string) any { return []any{"A"} },
	// The starter model's spreads table, as the long-term table too.
	"strategy/spreads.long_term_table": func(string) any { return "../assets/spreads.csv" },
	"market/curves/file": func(dir string) any {
		os.WriteFile(filepath.Join(dir, "replay_curve.csv"), []byte("tenor,rate\n1y,0.03\n10y,0.035\n"), 0o644)
		return "replay_curve.csv"
	},
}

// replayFieldByID is the field of a kind's schema with an id.
func replayFieldByID(kind docKind, id string) (fieldFixture, bool) {
	sch, _ := schemaFor(kind)
	if kind == docLiability {
		sch = liabilitySchema()
	}
	var out fieldFixture
	found := false
	eachFieldFixture(sch.Fields, nil, func(f fieldFixture) {
		if !found && fixtureID(kind, f) == id {
			out, found = f, true
		}
	})
	return out, found
}

// replayCase is one field of one document replayed from one source.
type replayCase struct {
	area, id, name, source string
	kind                   docKind
	product                string
	field                  fieldFixture
	// retry marks a case tried again on another start file (not counted
	// again); quiet, a try whose refusal is not listed but kept in why.
	retry, quiet bool
	why          *string
}

// replayDoc is a document the cases replay on: its path, its original
// bytes, and in overrides mode its base, which is never written.
type replayDoc struct {
	s        *Server
	kind     docKind
	product  string
	path     string
	original []byte
	base     string
	baseText []byte
	allLines bool
	// clean are the cases that set a plain value and restored the file
	// whole, for the case of two edits in one save.
	clean []replaySet
	// withItem holds, by list key, the original with one named item in
	// the list: an item's fields are replayed on an item the file has.
	withItem map[string][]byte
}

// seeded is the original a case starts from: for a field of a list's
// items, the original with one item, named, in the list (made through the
// page's save); the blank original when the save refuses it.
func (d *replayDoc) seeded(t *testing.T, c replayCase) []byte {
	t.Helper()
	top := c.field.path[0]
	if len(c.field.path) == 1 || len(top.Item) == 0 {
		return d.original
	}
	if text, ok := d.withItem[top.Key]; ok {
		return text
	}
	if d.withItem == nil {
		d.withItem = map[string][]byte{}
	}
	d.withItem[top.Key] = d.original
	os.WriteFile(d.path, d.original, 0o644)
	opened := d.open(t)
	req := reqFrom(opened, d.product)
	d.prepare(&req)
	req.Values = maps.Clone(opened.Values)
	req.On = slices.Clone(opened.On)
	if top.Feature != "" && !slices.Contains(req.On, top.Feature) {
		req.On = append(req.On, top.Feature)
	}
	req.Values[top.Key] = seedItem(top)
	if opened.ExtendsPath != "" || d.allLines {
		req.Overrides = append(slices.Clone(req.Overrides), top.Key)
	}
	if out := apiSaveDoc(t, d.s, req); out["saved"] == true {
		d.withItem[top.Key], _ = os.ReadFile(d.path)
	}
	os.WriteFile(d.path, d.original, 0o644)
	return d.withItem[top.Key]
}

// seedItem is a list's value with one item, named replay (or, an item
// with no name, its first field given).
func seedItem(top assumptionField) any {
	for _, c := range top.Item {
		if c.Key == "name" {
			return fieldFixture{[]assumptionField{top, c}}.value("replay")
		}
	}
	for _, c := range top.Item {
		if !c.Legacy && len(c.Item) == 0 {
			return fieldFixture{[]assumptionField{top, c}}.value(roundTripSample(c))
		}
	}
	return nil
}

// canonical makes path the file the app writes for a page opened and saved
// untouched, and keeps its bytes as the original.
func (d *replayDoc) canonical(t *testing.T) {
	t.Helper()
	req := reqFrom(d.open(t), d.product)
	d.prepare(&req)
	if out := apiSaveDoc(t, d.s, req); out["saved"] != true {
		t.Fatalf("%s: the untouched save: %v", d.path, out["errors"])
	}
	var err error
	if d.original, err = os.ReadFile(d.path); err != nil {
		t.Fatal(err)
	}
	if d.base != "" {
		if d.baseText, err = os.ReadFile(d.base); err != nil {
			t.Fatal(err)
		}
	}
}

func (d *replayDoc) open(t *testing.T) docResp {
	t.Helper()
	q := url.Values{"kind": {string(d.kind)}, "path": {d.path}, "product": {d.product}}
	if d.allLines {
		q.Set("all_lines", "1")
	}
	rec := httptest.NewRecorder()
	handle(d.s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?"+q.Encode(), nil))
	var out docResp
	if rec.Code != 200 {
		t.Fatalf("GET %s: %s", d.path, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

// prepare makes req the save the page sends (doc.js save and own()).
func (d *replayDoc) prepare(req *docReq) {
	if d.allLines {
		req.AllLines = true
		if req.Overrides == nil {
			req.Overrides = []string{}
		}
	}
}

// replaySet is one field set to one value in a save.
type replaySet struct {
	c replayCase
	v any
}

// edit is the page's save of the document as opened with each of sets
// made (a switch a set field belongs to turned on), and its answer.
func (d *replayDoc) edit(t *testing.T, opened docResp, sets ...replaySet) map[string]any {
	t.Helper()
	req := reqFrom(opened, d.product)
	d.prepare(&req)
	req.Values = maps.Clone(opened.Values)
	req.On = slices.Clone(opened.On)
	overrides := opened.ExtendsPath != "" || d.allLines
	if overrides {
		req.Overrides = slices.Clone(req.Overrides)
	}
	for _, x := range sets {
		top := x.c.field.path[0]
		if top.Feature != "" && !slices.Contains(req.On, top.Feature) {
			req.On = append(req.On, top.Feature)
		}
		if top.Method != "" {
			req.Values["dividends.method"] = top.Method
		}
		req.Values[top.Key] = x.c.field.setIn(req.Values[top.Key], x.v)
		if overrides {
			req.Overrides = append(req.Overrides, top.Key)
			if top.Method != "" {
				req.Overrides = append(req.Overrides, "dividends.method")
			}
		}
		// What the field depends on, set with it (replayWith).
		for _, dep := range append(slices.Clone(replayWith[x.c.id]), replayWith[x.c.id+"="+fmt.Sprint(x.v)]...) {
			f, ok := replayFieldByID(x.c.kind, dep.id)
			if !ok {
				t.Fatalf("replayWith %s: no field %s", x.c.id, dep.id)
			}
			v := dep.value
			if isVarying(f.path[len(f.path)-1].Kind) {
				v = roundTripRule(v)
			}
			k := f.path[0].Key
			req.Values[k] = f.setIn(req.Values[k], v)
			if overrides {
				req.Overrides = append(req.Overrides, k)
				if v == nil && len(f.path) == 1 {
					req.Blanked = append(req.Blanked, k) // Default: blank on purpose
				}
			}
		}
	}
	return apiSaveDoc(t, d.s, req)
}

// restore is the page's save of the document back as it opened (a
// sensitivity's fields to Base, a switch an edit turned on off again),
// and its answer.
func (d *replayDoc) restore(t *testing.T, opened docResp) map[string]any {
	t.Helper()
	back := reqFrom(d.open(t), d.product)
	d.prepare(&back)
	back.Values = maps.Clone(opened.Values)
	back.On = slices.Clone(opened.On)
	if opened.ExtendsPath != "" || d.allLines {
		back.Overrides, back.Operators = slices.Clone(opened.Overrides), opened.Operators
		if back.Overrides == nil {
			back.Overrides = []string{}
		}
	}
	return apiSaveDoc(t, d.s, back)
}

// baseWritten fails a case whose step wrote the base file.
func (r *replayRun) baseWritten(t *testing.T, d *replayDoc, c replayCase, step string) {
	t.Helper()
	if d.base == "" {
		return
	}
	if now, _ := os.ReadFile(d.base); string(now) != string(d.baseText) {
		r.fail(t, c.area, c.name, c.source, step+" wrote the base file")
		os.WriteFile(d.base, d.baseText, 0o644)
	}
}

// replay runs one case on d. A value the save refuses (the page says Not
// saved) is tried again with the next of the field's candidates (whole
// numbers, the value it has changed a little, values the testdata
// fixtures give it); refused by all, the case is listed as not
// exercised, with the page's reason.
func (r *replayRun) replay(t *testing.T, d *replayDoc, c replayCase) bool {
	t.Helper()
	if !c.retry {
		r.count(c.area, c.source)
	}
	original := d.seeded(t, c)
	if err := os.WriteFile(d.path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	top := c.field.path[0]
	opened := d.open(t)
	cur := c.field.readIn(opened.Values[top.Key])
	var want any
	var refusals []string
	for _, try := range r.candidates(d, c, cur) {
		out := d.edit(t, opened, replaySet{c, try})
		r.baseWritten(t, d, c, "the save")
		if out["saved"] == true && droppedOut(out, top.Key) {
			// Equal to the base's: a sensitivity's save leaves it out.
			refusals = append(refusals, fmt.Sprintf("%s: the base's own value, left out", short(try)))
			os.WriteFile(d.path, original, 0o644)
			continue
		}
		if out["saved"] == true {
			want = try
			break
		}
		refusals = append(refusals, fmt.Sprintf("%s: %v", short(try), out["errors"]))
		if now, _ := os.ReadFile(d.path); string(now) != string(original) {
			r.fail(t, c.area, c.name, c.source, fmt.Sprintf("set %s, Not saved, but the file changed: %s", short(try), byteDiff(original, now)))
			os.WriteFile(d.path, original, 0o644)
		}
	}
	if want == nil {
		r.notExercised(c, strings.Join(refusals, "; then "))
		return false
	}
	again := d.open(t)
	got := c.field.readIn(again.Values[top.Key])
	r.readBack(t, c, short(want), short(got), sameValue(rawRulesOnly(jsonRound(want)), rawRulesOnly(got)))
	if (opened.ExtendsPath != "" || d.allLines) && !slices.Contains(again.Overrides, top.Key) && !sameValue(jsonRound(want), cur) {
		r.fail(t, c.area, c.name, c.source, fmt.Sprintf("set %s, reopened on Base: the file does not set it", short(want)))
	}
	out := d.restore(t, opened)
	r.baseWritten(t, d, c, "the restore")
	if out["saved"] != true {
		r.notExercised(c, fmt.Sprintf("set %s, the restore: %v", short(want), out["errors"]))
		return false
	}
	now, _ := os.ReadFile(d.path)
	diff := ""
	if string(now) != string(original) {
		diff = byteDiff(original, now)
	}
	if r.restored(t, c, diff) && c.source == srcValue {
		d.clean = append(d.clean, replaySet{c, want})
	}
	return true
}

// droppedOut reports whether a save's answer says it left key out.
func droppedOut(out map[string]any, key string) bool {
	list, _ := out["dropped"].([]any)
	for _, x := range list {
		if m, _ := x.(map[string]any); m != nil && m["key"] == key {
			return true
		}
	}
	return false
}

// readBack checks a case's read-back after its save against the held
// read-back faults: a fault not held exactly fails, a held one is logged.
func (r *replayRun) readBack(t *testing.T, c replayCase, want, got string, ok bool) {
	t.Helper()
	key := heldDiff{c.area, c.name, c.id, c.source, ""}.key()
	r.mu.Lock()
	held, isHeld := r.heldRead[key]
	if isHeld {
		r.readRan[key] = true
	}
	matches := isHeld && !ok && held.set == want && held.got == got
	if matches {
		r.readNow[key] = true
	}
	r.mu.Unlock()
	if !ok && !matches {
		r.fail(t, c.area, c.name, c.source, fmt.Sprintf("set %s, reopened %s", want, got))
	}
}

// notExercised lists a case the page refused, with its reason.
func (r *replayRun) notExercised(c replayCase, why string) {
	if c.quiet {
		if c.why != nil && *c.why == "" {
			*c.why = why
		}
		return
	}
	r.mu.Lock()
	r.refused = append(r.refused, fmt.Sprintf("%s | %s | %s | %s: %s", c.area, c.name, c.id, c.source, why))
	r.mu.Unlock()
}

// restored checks a restore's difference from the original bytes ("" for
// none) against the held list: a difference not on it fails, as does one
// other than the list's. It reports whether the file came back whole.
func (r *replayRun) restored(t *testing.T, c replayCase, diff string) bool {
	t.Helper()
	now := heldDiff{c.area, c.name, c.id, c.source, diff}
	key := now.key()
	r.mu.Lock()
	if diff != "" && (!isHeldKey(r.held, key) || r.held[key].diff != diff) {
		r.unheld = append(r.unheld, now)
	}
	r.ran[key]++
	twice := r.ran[key] == 2
	held, isHeld := r.held[key]
	if isHeld && diff == held.diff {
		r.heldNow[key] = true
	}
	r.mu.Unlock()
	if twice {
		r.fail(t, c.area, c.name, c.source, "two cases share this name: the held list cannot tell them apart")
	}
	switch {
	case diff == "":
		return true // a held entry that no longer differs fails at the end
	case !isHeld:
		r.fail(t, c.area, c.name, c.source, "restored, file not its original bytes: "+diff)
	case diff != held.diff:
		r.fail(t, c.area, c.name, c.source, fmt.Sprintf("restored, file not its original bytes: %s (the held list has: %s)", diff, held.diff))
	}
	return false
}

func isHeldKey(held map[string]heldDiff, key string) bool { _, ok := held[key]; return ok }

// pair is the area's case of two edits in one save: two fields whose own
// cases set a plain value and restored the file whole, set together in
// one save, both read back, and the file restored whole.
func (r *replayRun) pair(t *testing.T, d *replayDoc, area string, sameItem bool) {
	t.Helper()
	var sets []replaySet
	for _, x := range d.clean {
		top := x.c.field.path[0].Key
		item := len(x.c.field.path) > 1
		if x.c.area != area || item != sameItem || len(sets) == 1 && (sets[0].c.field.path[0].Key == top) != sameItem ||
			len(sets) == 1 && sameItem && fixtureID(x.c.kind, x.c.field) == fixtureID(sets[0].c.kind, sets[0].c.field) {
			continue
		}
		if sets = append(sets, x); len(sets) == 2 {
			break
		}
	}
	name := area + " › two edits in one save"
	r.count(area, "two edits")
	if len(sets) < 2 {
		r.fail(t, area, name, srcValue, "no two fields to set together")
		return
	}
	name += ": " + sets[0].c.name + " and " + sets[1].c.name
	original := d.seeded(t, sets[0].c)
	os.WriteFile(d.path, original, 0o644)
	opened := d.open(t)
	out := d.edit(t, opened, sets...)
	r.baseWritten(t, d, sets[0].c, "the save")
	if out["saved"] != true {
		r.fail(t, area, name, srcValue, fmt.Sprintf("Not saved: %v", out["errors"]))
		return
	}
	again := d.open(t)
	for _, x := range sets {
		if got := x.c.field.readIn(again.Values[x.c.field.path[0].Key]); !sameValue(jsonRound(x.v), got) {
			r.fail(t, area, name, srcValue, fmt.Sprintf("%s set %s, reopened %s", x.c.name, short(x.v), short(got)))
		}
	}
	if out := d.restore(t, opened); out["saved"] != true {
		r.fail(t, area, name, srcValue, fmt.Sprintf("the restore: Not saved: %v", out["errors"]))
	} else if now, _ := os.ReadFile(d.path); string(now) != string(original) {
		r.fail(t, area, name, srcValue, "restored, file not its original bytes: "+byteDiff(original, now))
	}
	r.mu.Lock()
	r.pairs = append(r.pairs, name)
	r.mu.Unlock()
}

// candidates are the values a case tries, in order: the field's sample
// (replayValue), the same with whole numbers, and for a value the field's
// value as opened changed a little and the values the testdata fixtures
// of its kind give it.
func (r *replayRun) candidates(d *replayDoc, c replayCase, cur any) []any {
	leaf := c.field.path[len(c.field.path)-1]
	first := replayValue(leaf, c.source, cur)
	if c.source == srcTable && leaf.Kind == kindVChoice {
		// A table of the choice's words.
		rules, _ := roundTripSample(leaf).([]any)
		word := fmt.Sprint(rules[0].(map[string]any)["value"])
		file := "replay_choice_" + word + ".csv"
		os.WriteFile(filepath.Join(filepath.Dir(d.path), file), []byte("policy_year,value\n1,"+word+"\n"), 0o644)
		first = []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": file}}}
	}
	if sample, ok := replaySamples[c.id]; ok && c.source == srcValue {
		first = sample(filepath.Dir(d.path))
	}
	out := []any{first}
	add := func(v any) {
		if f, ok := v.(float64); ok && leaf.Kind == kindText {
			v = fmt.Sprint(f) // a text field holds the words typed
		}
		if v == nil || len(out) >= 8 || sameValue(jsonRound(v), jsonRound(cur)) {
			return
		}
		for _, x := range out {
			if sameValue(x, v) {
				return
			}
		}
		out = append(out, v)
	}
	add(wholeNumbers(first))
	add(smallNumbers(first))
	add(numbersAs(first, 0.002, replaySmallTable))
	if c.source == srcValue && (leaf.Kind == kindChoice || leaf.Kind == kindVChoice) {
		for _, o := range leaf.Options {
			if leaf.Kind == kindVChoice {
				add(roundTripRule(o))
			} else {
				add(o)
			}
		}
	}
	if c.source != srcValue {
		return out
	}
	add(nudge(cur))
	add(shiftShares(cur))
	add(otherFiles(filepath.Dir(d.path), cur))
	if leaf.Kind == kindVYAML {
		add(roundTripRule(float64(2))) // a tier, a count: one whole number
	}
	for _, v := range r.fixtureValues(c) {
		add(v)
	}
	return out
}

// shiftShares is shares that sum to 1 (a mix) with a tenth moved from
// the last to the first; nil for anything else.
func shiftShares(v any) any {
	m, ok := v.(map[string]any)
	if !ok || len(m) < 2 {
		return nil
	}
	keys := slices.Sorted(maps.Keys(m))
	sum := 0.0
	for _, k := range keys {
		f, ok := m[k].(float64)
		if !ok {
			return nil
		}
		sum += f
	}
	last := m[keys[len(keys)-1]].(float64)
	if math.Abs(sum-1) > 1e-9 || last < 0.1 {
		return nil
	}
	out := maps.Clone(m)
	out[keys[0]] = math.Round((m[keys[0]].(float64)+0.1)*1e9) / 1e9
	out[keys[len(keys)-1]] = math.Round((last-0.1)*1e9) / 1e9
	return out
}

// otherFiles is v with each file it names that exists (beside dir)
// copied to another name and named by it: another file the field can
// read; nil when v names none.
func otherFiles(dir string, v any) any {
	switch x := v.(type) {
	case string:
		p := x
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, x)
		}
		raw, err := os.ReadFile(p)
		if err != nil || !strings.Contains(filepath.Base(x), ".") {
			return nil
		}
		other := filepath.Join(filepath.Dir(x), "replay_"+filepath.Base(x))
		target := other
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, other)
		}
		os.WriteFile(target, raw, 0o644)
		return other
	case []any:
		out := make([]any, len(x))
		changed := false
		for i, y := range x {
			if out[i] = otherFiles(dir, y); out[i] == nil {
				out[i] = y
			} else {
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return out
	case map[string]any:
		out := map[string]any{}
		changed := false
		for k, y := range x {
			out[k] = y
			if k == "when" {
				continue
			}
			if n := otherFiles(dir, y); n != nil {
				out[k], changed = n, true
			}
		}
		if !changed {
			return nil
		}
		return out
	}
	return nil
}

// nudge is a value changed a little, as a user would: a whole number one
// more, another number a tenth more, a switch turned, each rule's value
// and each list's numbers so; nil for a value it cannot change.
func nudge(v any) any {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) {
			return x + 1
		}
		return math.Round(x*1.1*1e9) / 1e9
	case bool:
		return !x
	case []any:
		out := make([]any, len(x))
		changed := false
		for i, y := range x {
			if out[i] = nudge(y); out[i] == nil {
				out[i] = y
			} else {
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return out
	case map[string]any:
		out := map[string]any{}
		changed := false
		for k, y := range x {
			out[k] = y
			if k == "when" || k == "raw" {
				continue
			}
			if n := nudge(y); n != nil {
				out[k], changed = n, true
			}
		}
		if !changed {
			return nil
		}
		return out
	}
	return nil
}

// fixtureValues are the values the testdata fixtures of a case's kind
// give its field (in the first item of a list), as the page opens them.
func (r *replayRun) fixtureValues(c replayCase) []any {
	r.fixturesOnce.Do(func() {
		r.fixtureDocs = map[docKind][]map[string]any{}
		td, _ := filepath.Abs("../../testdata")
		files := replayFixtureFiles(td)
		for _, p := range slices.Sorted(maps.Keys(files)) {
			k := files[p]
			if doc, err := noMemory(&Server{}).loadDoc(k, p, ""); err == nil {
				r.fixtureDocs[k] = append(r.fixtureDocs[k], jsonRoundMap(doc.Values))
			}
		}
	})
	kind := c.kind
	if kind == docPortfolioStress {
		kind = docPortfolio
	}
	var out []any
	for _, values := range r.fixtureDocs[kind] {
		if v := c.field.readIn(values[c.field.path[0].Key]); v != nil {
			out = append(out, v)
		}
	}
	return out
}

// changedKeys are the keys whose values differ between two openings (a
// single blank rule is blank).
func changedKeys(was, now map[string]any) []string {
	blank := func(v any) any {
		if sameValue(v, roundTripRule(nil)) {
			return nil
		}
		return v
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(now)) {
		if !sameValue(blank(was[k]), blank(now[k])) {
			out = append(out, fmt.Sprintf("%s %s → %s", k, short(was[k]), short(now[k])))
		}
	}
	return out
}

// wholeNumbers is v with each number 2, its table one of 2s and its
// in-force column's blank cells 2: a second try for a field that takes
// whole numbers or at least 1.
func wholeNumbers(v any) any { return numbersAs(v, 2, replayWholeTable) }

// smallNumbers is v with each number 0.001 and its table one of 0.001s:
// a try for a field that takes a small decimal (a cost in basis points).
func smallNumbers(v any) any { return numbersAs(v, 0.001, replaySmallTable) }

func numbersAs(v any, n float64, table string) any {
	switch x := v.(type) {
	case float64:
		return n
	case int:
		return n
	case string:
		if x == replayTable {
			return table
		}
		return x
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = numbersAs(y, n, table)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, y := range x {
			out[k] = numbersAs(y, n, table)
		}
		if _, ok := x["from_inforce"]; ok {
			out["default"] = n
		}
		return out
	}
	return v
}

// rawRulesOnly drops the empty value the page's rules carry beside a raw
// one (a table or an in-force column).
func rawRulesOnly(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = rawRulesOnly(y)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, y := range x {
			if k == "value" && y == nil && x["raw"] != nil {
				continue
			}
			out[k] = rawRulesOnly(y)
		}
		return out
	}
	return v
}

// short is a value as JSON, cut to a readable length.
func short(v any) string {
	s := fmt.Sprint(v)
	if b, err := json.Marshal(v); err == nil {
		s = string(b)
	}
	if len(s) > 160 {
		s = s[:157] + "..."
	}
	return s
}

// byteDiff names the first lines where two texts differ.
func byteDiff(want, got []byte) string {
	w, g := strings.Split(string(want), "\n"), strings.Split(string(got), "\n")
	var out []string
	for i := 0; i < max(len(w), len(g)) && len(out) < 3; i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			out = append(out, fmt.Sprintf("line %d %q now %q", i+1, a, b))
		}
	}
	return strings.Join(out, "; ")
}

// replayName is a field in the page's words: product (or document),
// section, then each label down to the field.
func replayName(kind docKind, sch documentSchema, field fieldFixture, product string) string {
	top := field.path[0]
	title, page := sch.Label, top.Section
	if kind == docLiability && product != "" {
		for _, p := range productTypeList() {
			if p.ID == product {
				title = p.Label
			}
		}
		if home := layoutFor(product).sectionOf(top.Key); home != "" {
			page = home
		}
	}
	names := []string{title}
	if page != "" {
		names = append(names, page)
	}
	for _, level := range field.path {
		label := level.Name
		if label == "" {
			label = level.Label
		}
		names = append(names, label)
	}
	return strings.Join(names, " › ")
}

func fixtureID(kind docKind, field fieldFixture) string {
	id := string(kind)
	for _, level := range field.path {
		id += "/" + level.Key
	}
	return id
}

// appliesAll reports whether every level of a fixture applies to product.
func (f fieldFixture) appliesAll(product string) bool {
	for _, level := range f.path {
		if !level.appliesTo(product) {
			return false
		}
	}
	return true
}

// productCases are the cases on one product type: every field it takes
// (in the fast subset, only those no earlier product type took), from
// every source it offers.
func (r *replayRun) productCases(product string, seen map[string]bool, sens bool) []replayCase {
	sch := liabilitySchema()
	var out []replayCase
	eachFieldFixture(sch.Fields, nil, func(field fieldFixture) {
		leaf := field.path[len(field.path)-1]
		if !field.appliesAll(product) || len(leaf.Item) > 0 {
			return // a list or block is replayed by its fields
		}
		id := fixtureID(docLiability, field)
		if !r.all && seen[id] {
			return
		}
		seen[id] = true
		area := "product"
		if len(field.path) > 1 {
			area = "item"
		}
		if sens {
			area = "sensitivity"
		}
		for _, src := range r.sources(leaf, sens) {
			out = append(out, replayCase{area: area, id: id, name: replayName(docLiability, sch, field, product), source: src, kind: docLiability, product: product, field: field})
		}
	})
	return out
}

// products replays every product type's fields on a product's own file,
// or (sens) on a sensitivity's override of it.
func (r *replayRun) products(t *testing.T, sens bool) {
	dir := t.TempDir()
	replayTables(dir)
	seen := map[string]bool{}
	for _, p := range productIDs() {
		cases := r.productCases(p, seen, sens)
		if len(cases) == 0 {
			continue
		}
		t.Run(p, func(t *testing.T) {
			t.Parallel()
			d := &replayDoc{s: noMemory(&Server{}), kind: docLiability, product: p, path: filepath.Join(dir, p+".yaml")}
			if sens {
				// A model of its own, so the products replay side by side.
				home := filepath.Join(dir, p)
				os.MkdirAll(home, 0o755)
				d.s, d.path, d.base = replayLineModel(t, home), filepath.Join(home, "sens", p+"_replay.yaml"), filepath.Join(home, p+".yaml")
				replayTables(filepath.Join(home, "sens"))
			} else {
				os.WriteFile(d.path, []byte("# Replay.\n"), 0o644)
			}
			d.canonical(t)
			for _, c := range cases {
				r.replay(t, d, c)
			}
			if p == productIDs()[0] {
				if sens {
					r.pair(t, d, "sensitivity", false)
				} else {
					r.pair(t, d, "product", false)
					r.pair(t, d, "item", true)
				}
			}
		})
	}
}

// setFields counts the fields a file sets, its lists' items' included.
func setFields(t *testing.T, kind docKind, path string) int {
	doc, err := noMemory(&Server{}).loadDoc(kind, path, "")
	if err != nil {
		return 0
	}
	sch, _ := schemaFor(kind)
	n := 0
	values := jsonRoundMap(doc.Values)
	eachFieldFixture(sch.Fields, nil, func(f fieldFixture) {
		if f.readIn(values[f.path[0].Key]) != nil {
			n++
		}
	})
	return n
}

// replayStarts are the files a kind with no loading fixture starts from:
// the fewest keys it loads with.
var replayStarts = map[docKind]string{
	docMarket:    "valuation_date: 2026-01-31\n",
	docPortfolio: "format_version: 2\n\ndefault_method: haircut\n",
}

// replayTables writes the tables a source field is set to read beside the
// files in dir.
func replayTables(dir string) {
	os.WriteFile(filepath.Join(dir, replayTable), []byte("policy_year,rate\n1,0.01\n"), 0o644)
	os.WriteFile(filepath.Join(dir, replayWholeTable), []byte("policy_year,rate\n1,2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, replaySmallTable), []byte("policy_year,rate\n1,0.001\n"), 0o644)
}

// replayLineModel is a model with one line of each product type, each on
// its own blank assumptions file, and a sensitivity of every line (made by
// New sensitivity) and one of every product (its every-product file).
func replayLineModel(t *testing.T, dir string) *Server {
	t.Helper()
	proj := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"
	for _, p := range productIDs() {
		path := filepath.Join(dir, p+".yaml")
		os.WriteFile(path, []byte("# Replay base.\n"), 0o644)
		// The base as the app writes it.
		req := reqFrom(apiGetDoc(t, noMemory(&Server{}), docLiability, path, p), p)
		if out := apiSaveDoc(t, noMemory(&Server{}), req); out["saved"] != true {
			t.Fatalf("base %s: %v", p, out["errors"])
		}
		proj += fmt.Sprintf("  - {name: %s, product: %s, inforce: mp.csv, assumptions: %s.yaml}\n", p, p, p)
	}
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	run := filepath.Join(dir, "run.yaml")
	os.WriteFile(run, []byte("projection: projection.yaml\nout: out\n"), 0o644)
	s := noMemory(&Server{prefs: prefs{RunFile: run}})
	for _, req := range []createSensReq{{Name: "replay", Lines: productIDs()}, {Name: "every", AllLines: true}} {
		if out := call(t, s, "POST", "/api/sensitivities/create", req); out["ok"] != true {
			t.Fatalf("New sensitivity %s: %v", req.Name, out)
		}
	}
	return s
}

// everyProduct replays every field an every-product file may set (one
// every product takes) on that file: it has no base.
func (r *replayRun) everyProduct(t *testing.T) {
	t.Run("every-product", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		s := replayLineModel(t, dir)
		replayTables(filepath.Join(dir, "sens"))
		d := &replayDoc{s: s, kind: docLiability, path: filepath.Join(dir, "sens", "all_every.yaml"), allLines: true}
		d.canonical(t)
		sch := liabilitySchema()
		eachFieldFixture(sch.Fields, nil, func(field fieldFixture) {
			leaf := field.path[len(field.path)-1]
			if len(leaf.Item) > 0 || len(field.path[0].Products) > 0 || !field.appliesAll("") {
				return
			}
			id := fixtureID(docLiability, field)
			for _, src := range r.sources(leaf, true) {
				r.replay(t, d, replayCase{area: "sensitivity", id: "every/" + id, name: "Every product › " + strings.TrimPrefix(replayName(docLiability, sch, field, ""), sch.Label+" › "), source: src, kind: docLiability, field: field})
			}
		})
	})
}

// assetStresses replays every field of a portfolio's stress, a strategy
// variant and a financials override (New sensitivity's files) over their
// bases.
func (r *replayRun) assetStresses(t *testing.T) {
	t.Run("assets", func(t *testing.T) {
		t.Parallel()
		s, files := sn1bStresses(t)
		for _, c := range []struct {
			name string
			kind docKind
		}{{"portfolio", docPortfolioStress}, {"strategy", docStrategy}, {"financials", docFinancials}} {
			d := &replayDoc{s: s, kind: c.kind, path: files[c.name]}
			d.base = apiGetDoc(t, s, c.kind, d.path, "").ExtendsPath
			if d.base == "" {
				t.Fatalf("%s: not in overrides mode", c.name)
			}
			d.canonical(t)
			sch, _ := schemaFor(c.kind)
			eachFieldFixture(sch.Fields, nil, func(field fieldFixture) {
				if len(field.path[len(field.path)-1].Item) > 0 {
					return
				}
				id := fixtureID(c.kind, field)
				r.replay(t, d, replayCase{area: "sensitivity", id: id, name: "Sensitivity › " + replayName(c.kind, sch, field, ""), source: srcValue, kind: c.kind, field: field})
			})
		}
	})
}

// replayFixtureFiles are the YAML files under td the page opens as a
// document of a kind with a schema, by path.
func replayFixtureFiles(td string) map[string]docKind {
	out := map[string]docKind{}
	filepath.WalkDir(td, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() || filepath.Ext(p) != ".yaml" {
			return nil
		}
		kf, err := upgrade.KindOfFile(p)
		if err != nil {
			return nil
		}
		k := docKind(kf)
		if _, ok := documentSchemas[k]; !ok && filepath.Base(filepath.Dir(p)) == "strategies" {
			k = docStrategy // a strategy file says no kind of its own
		}
		if _, ok := documentSchemas[k]; ok || k == docLiability {
			out[p] = k
		}
		return nil
	})
	return out
}

// replayAltStarts is how many start files a document case tries before
// it is listed as not exercised.
const replayAltStarts = 6

// documents replays every other document kind's fields on its own file:
// a copy, beside it (so the files it names are found), of the testdata
// fixture of its kind that loads and sets the most fields, else
// replayStarts' file, else a blank one. A case the page refuses there is
// tried on the next richest fixtures (one whose other settings take the
// field: a treaty of the basis that takes it, a strategy of the kind).
func (r *replayRun) documents(t *testing.T) {
	td := copyTree(t)
	fx := replayFixtureFiles(td)
	for _, kind := range slices.Sorted(maps.Keys(documentSchemas)) {
		if kind == docLiability {
			continue
		}
		sch := documentSchemas[kind]
		type start struct {
			path string
			n    int
		}
		var starts []start
		for _, p := range slices.Sorted(maps.Keys(fx)) {
			if fx[p] != kind || noMemory(&Server{}).checkInRun(kind, p) != nil {
				continue
			}
			starts = append(starts, start{p, setFields(t, kind, p)})
		}
		sort.SliceStable(starts, func(i, j int) bool { return starts[i].n > starts[j].n })
		if len(starts) > replayAltStarts {
			starts = starts[:replayAltStarts]
		}
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			docs := make([]*replayDoc, max(len(starts), 1))
			if kind == docStrategy {
				// A strategy loads only in a run (its ratings scheme, its
				// scenarios): the starter model's own strategy, first.
				s, dir := almModel(t)
				d := &replayDoc{s: noMemory(s), kind: kind, path: filepath.Join(dir, "strategies", "starter_fixed.yaml")}
				d.canonical(t)
				docs = append([]*replayDoc{d}, docs...)
				starts = append([]start{{}}, starts...)
			}
			doc := func(i int) *replayDoc {
				if docs[i] != nil {
					return docs[i]
				}
				text := []byte("# Replay.\n")
				if s, ok := replayStarts[kind]; ok {
					text = []byte(s)
				}
				path := filepath.Join(td, "replay_"+string(kind)+".yaml")
				if len(starts) > 0 {
					text, _ = os.ReadFile(starts[i].path)
					path = filepath.Join(filepath.Dir(starts[i].path), fmt.Sprintf("replay_%s_%d.yaml", kind, i))
				}
				d := &replayDoc{s: noMemory(&Server{}), kind: kind, path: path}
				os.WriteFile(d.path, text, 0o644)
				d.canonical(t)
				docs[i] = d
				return d
			}
			eachFieldFixture(sch.Fields, nil, func(field fieldFixture) {
				if len(field.path[len(field.path)-1].Item) > 0 {
					return
				}
				c := replayCase{area: "document", id: fixtureID(kind, field), name: replayName(kind, sch, field, ""), source: srcValue, kind: kind, field: field}
				// The first start's refusal is the one listed.
				var why string
				c.why = &why
				for i := range docs {
					c.retry, c.quiet = i > 0, true
					if r.replay(t, doc(i), c) {
						return
					}
				}
				c.quiet = false
				r.notExercised(c, fmt.Sprintf("%s (refused on each of %d start files)", why, len(docs)))
			})
			if kind == docFinancials {
				r.pair(t, doc(0), "document", false)
			}
		})
	}
}

// noMemory is a server with the save's memory of earlier texts off
// (savehistory.go): the replay reports how the save path itself writes a
// key put back, as it does in a fresh session.
func noMemory(s *Server) *Server {
	s.noEarlier = true
	return s
}
