package gui

// A close valued on an in-force file an earlier close already valued
// (walk 8): This run's first line says so in plain words, by the products'
// names, so a quarter of large changes in estimates is not read as the
// business's. Read from the closes' own records of their inputs (each
// close's inputs.csv: the in-force files it read and their digests);
// nothing is recalculated and no file is written. A model's in-force file
// carries no date of its own, so a file "dated before the close" is one a
// close before it valued, byte for byte.

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// The line's words: the products, the earlier close's date (twice).
const (
	sameInforceOne  = "The in-force file of %s is the same as at the %s close, so this close values its contracts as they were at %s."
	sameInforceMany = "The in-force files of %s are the same as at the %s close, so this close values their contracts as they were at %s."
)

// sameInforceLines are the lines on the products in the valuation's scope
// whose in-force file at the close idx.Periods[i] is one a close before it
// valued (by its digest), one line for each such earlier close (the latest
// that valued it); none at a first close, or when a close's record cannot
// be read.
func (s *Server) sameInforceLines(vc *valuationCtx, idx *period.Index, i int) []string {
	if idx == nil || i <= 0 || i >= len(idx.Periods) {
		return nil
	}
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		return nil
	}
	inputsOf := func(e period.Entry) []period.Input {
		p, err := f.GetEntry(e)
		if err != nil {
			return nil
		}
		in, err := p.Inputs()
		if err != nil {
			return nil
		}
		return in
	}
	// The in-force files the earlier closes valued: each digest's latest
	// close.
	valuedAt := map[store.Hash]string{}
	for j := i - 1; j >= 0; j-- {
		for _, in := range inputsOf(idx.Periods[j]) {
			if _, seen := valuedAt[in.Hash]; in.Role == "inforce" && !seen {
				valuedAt[in.Hash] = idx.Periods[j].Date
			}
		}
	}
	if len(valuedAt) == 0 {
		return nil
	}
	// The products in scope, by their in-force file as the model names it.
	out := vc.setup.LinesOutOfScope(vc.regime)
	byFile := map[string]string{}
	for _, m := range s.valuationMemberList(vc, "line") {
		if slices.Contains(out, m.Name) {
			continue
		}
		for _, l := range vc.set.Lines {
			if l.Name == m.Name && l.Inforce != "" {
				byFile[filepath.Clean(l.Inforce)] = m.Label
			}
		}
	}
	var dates []string
	products := map[string][]string{}
	for _, in := range inputsOf(idx.Periods[i]) {
		name, ok := byFile[filepath.Clean(in.File)]
		date, valued := valuedAt[in.Hash]
		if in.Role != "inforce" || !ok || !valued || slices.Contains(products[date], name) {
			continue
		}
		if _, ok := products[date]; !ok {
			dates = append(dates, date)
		}
		products[date] = append(products[date], name)
	}
	var lines []string
	for _, d := range dates {
		format := sameInforceOne
		if len(products[d]) > 1 {
			format = sameInforceMany
		}
		lines = append(lines, fmt.Sprintf(format, joinAnd(products[d]), d, d))
	}
	return lines
}
