package assets

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The holdings files, read through layouts: a bond holdings file (record
// bond_holdings) and an external holdings file (external_holdings), each
// one row per asset, and the external assets' cash flow file
// (external_cashflows, cashflows.go). The legacy holdings CSV (assets.yaml's
// inforce:) holds both kinds in one file, split by its source column; it is
// read through the built-in layouts in layouts/ by the legacy reader below.

//go:embed layouts/*.yaml
var layoutFiles embed.FS

// BuiltinLegacyHoldings is the reserved name of the built-in pair of
// layouts that read the legacy holdings CSV (bonds and external rows in
// one file, split by source).
const BuiltinLegacyHoldings = "builtin:legacy_holdings"

// legacyLayouts are the built-in layouts of the legacy files.
type legacyLayouts struct {
	bonds, external, flows *layout.Layout
}

var builtinLayouts = sync.OnceValues(func() (*legacyLayouts, error) {
	read := func(name string) (*layout.Layout, error) {
		raw, err := layoutFiles.ReadFile("layouts/" + name)
		if err != nil {
			return nil, err
		}
		return ParseLayout(raw, "built-in layout "+name)
	}
	var ls legacyLayouts
	var errs [3]error
	ls.bonds, errs[0] = read("legacy_bond_holdings.yaml")
	ls.external, errs[1] = read("legacy_external_holdings.yaml")
	ls.flows, errs[2] = read("legacy_external_cashflows.yaml")
	return &ls, errors.Join(errs[:]...)
})

// BuiltinLayoutFiles are the built-in layouts' files (layouts/), by file
// name: read only, for showing them.
func BuiltinLayoutFiles() (map[string][]byte, error) {
	ents, err := layoutFiles.ReadDir("layouts")
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, e := range ents {
		raw, err := layoutFiles.ReadFile("layouts/" + e.Name())
		if err != nil {
			return nil, err
		}
		out[e.Name()] = raw
	}
	return out, nil
}

// ReadBondHoldings reads a bond holdings file in a bond_holdings layout.
// reject, when set, receives each bad row and the read goes on
// (reject_rows); nil fails on bad rows, listing them. The warnings are the
// load's notes for the run log.
func ReadBondHoldings(r io.Reader, l *layout.Layout, reject func(layout.Rejection)) ([]Bond, []string, error) {
	return readBondHoldings(r, l, reject, nil)
}

// readBondHoldings is ReadBondHoldings, counting the rows into stats when
// it is not nil.
func readBondHoldings(r io.Reader, l *layout.Layout, reject func(layout.Rejection), stats *layout.ReadStats) ([]Bond, []string, error) {
	var warnings []string
	bonds, err := readHoldings(r, l, bondHoldingsCatalogue, reject, stats, func(get func(string) string) (Bond, error) {
		return parseBond(get, func(w string) { warnings = append(warnings, w) })
	})
	return bonds, warnings, err
}

// ReadExternalHoldings reads an external holdings file in an
// external_holdings layout: each asset's par is its opening par, which its
// cash flows must add up to (loadExternal), and its asset_id is its key
// into the cash flows file. reject is as for ReadBondHoldings.
func ReadExternalHoldings(r io.Reader, l *layout.Layout, reject func(layout.Rejection)) ([]Bond, error) {
	return readExternalHoldings(r, l, reject, nil)
}

// readExternalHoldings is ReadExternalHoldings, counting the rows into
// stats when it is not nil.
func readExternalHoldings(r io.Reader, l *layout.Layout, reject func(layout.Rejection), stats *layout.ReadStats) ([]Bond, error) {
	return readHoldings(r, l, externalHoldingsCatalogue, reject, stats, func(get func(string) string) (Bond, error) {
		b, err := parseExternal(get)
		if b.ext != nil {
			b.ext.parGiven = true
		}
		return b, err
	})
}

func readHoldings(r io.Reader, l *layout.Layout, cat *layout.Catalogue, reject func(layout.Rejection), stats *layout.ReadStats, parse func(func(string) string) (Bond, error)) ([]Bond, error) {
	if l.Catalogue() != cat {
		return nil, fmt.Errorf("layout %q (%s) is a %s layout, not a %s one", l.Name, l.SourceFile, l.Catalogue().RecordName(), cat.RecordName())
	}
	rd, err := layout.NewReader(r, l)
	if err != nil {
		return nil, err
	}
	rd.SetKey(cat.Field("asset_id"))
	var out []Bond
	st, err := readRows(rd, func(row *layout.Row) error {
		b, err := parse(func(name string) string {
			if i := cat.Field(name); i >= 0 {
				return row.Fields[i]
			}
			return ""
		})
		if err != nil {
			return err
		}
		if err := rd.Unique(); err != nil {
			return err
		}
		b.Attrs, b.line = row.Attributes(), rd.Line()
		out = append(out, b)
		return nil
	}, reject)
	if err != nil {
		return nil, err
	}
	if stats != nil {
		*stats = st
	}
	if len(out) == 0 {
		return nil, noRows(st, reject, "holdings")
	}
	return out, nil
}

// ReadBonds reads the legacy holdings CSV: a header row naming the columns
// asset_id, coupon_type (fixed or float), par, book_value, market_value,
// coupon_rate, frequency (1, 2, 4 or 12), maturity_date (YYYY-MM-DD), index
// and spread, in any order. index (a tenor such as 3m) and spread are for
// floaters and must be blank for fixed bonds. Two columns are optional:
// rating (checked against ratings.scheme by the config) and default_rate
// (an annual rate, net of recoveries, for that asset); either may be blank
// on a row. Unknown columns are errors.
//
// An optional source column marks each row bond (or blank) or external: an
// asset whose cash flows were projected outside the engine (external.go).
// An external row gives par, book_value, market_value and optionally
// rating, default_rate, accrued_interest, apply_defaults, cashflow_id and
// vendor_duration, and leaves the bond columns blank; a file of externals
// only may leave the bond columns out. The last three are for external rows
// and must be blank on a bond's. A bond's accrued_interest, when given, is
// its accrued interest at the valuation date (else whole months since the
// last coupon date).
//
// The rows are read through the built-in layouts (layouts/): the bond rows
// through legacy_bond_holdings.yaml, the external rows through
// legacy_external_holdings.yaml, the cashflow_id column by this reader.
func ReadBonds(r io.Reader) ([]Bond, error) {
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	bonds, _, err := readLegacyHoldings(body)
	return bonds, err
}

// readLegacyHoldings is ReadBonds, with the load's warnings.
func readLegacyHoldings(body []byte) ([]Bond, []string, error) {
	col, unknown, err := readHeader(body, func(h string) bool { return contains(bondColumns, h) || contains(optionalBondColumns, h) })
	if err != nil {
		return nil, nil, err
	}
	if len(unknown) > 0 {
		return nil, nil, fmt.Errorf("unknown column %q (columns are %s, and optionally %s)", unknown[0], strings.Join(bondColumns, ", "), strings.Join(optionalBondColumns, ", "))
	}
	// With a source column, the bond-only columns are needed only by bond rows.
	sourced := col.has("source")
	var missing []string
	for _, h := range bondColumns {
		if !col.has(h) {
			if !sourced || !contains(bondOnlyColumns, h) {
				return nil, nil, fmt.Errorf("missing column %q", h)
			}
			missing = append(missing, h)
		}
	}
	raw := func(rec []string, k string) string {
		if i, ok := col[k]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}

	// Each row's kind, by line: bond, external, or "" for a bad source.
	cr := yamlx.NewCSVReader(bytes.NewReader(body))
	cr.TrimLeadingSpace = true
	if _, err := cr.Read(); err != nil { // the header, read above
		return nil, nil, err
	}
	kinds := map[int]string{}
	var bad lineErrs
	for line := 2; ; line++ {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		src := raw(rec, "source")
		if src != "" {
			if src, err = yamlx.Choice("source", src, SourceBond, SourceExternal); err != nil {
				bad = append(bad, lineErr{line, fmt.Errorf("asset %s: %w", raw(rec, "asset_id"), err).Error()})
				continue
			}
		}
		if src != SourceExternal && len(missing) > 0 {
			return nil, nil, fmt.Errorf("line %d: a bond row needs the columns %s", line, strings.Join(missing, ", "))
		}
		kinds[line] = src
		if src == "" {
			kinds[line] = SourceBond
		}
	}

	ls, err := builtinLayouts()
	if err != nil {
		return nil, nil, err
	}
	type read struct {
		line int
		b    Bond
	}
	var got []read
	var warnings []string
	for _, kind := range []string{SourceBond, SourceExternal} {
		l, cat := ls.bonds, bondHoldingsCatalogue
		parse := func(get func(string) string) (Bond, error) {
			return parseBond(get, func(w string) { warnings = append(warnings, w) })
		}
		if kind == SourceExternal {
			l, cat, parse = ls.external, externalHoldingsCatalogue, parseExternal
		}
		var lines []int
		for line, k := range kinds {
			if k == kind {
				lines = append(lines, line)
			}
		}
		if len(lines) == 0 {
			continue
		}
		rd, err := layout.NewReader(bytes.NewReader(body), l.Without(absent(l, col)...))
		if err != nil {
			return nil, nil, err
		}
		rd.Skip = func([]string) bool { return kinds[rd.Line()] != kind }
		var rec []string
		rd.OnRow(func(row []string) { rec = row })
		if _, err := readRows(rd, func(row *layout.Row) error {
			// The catalogue's fields through the layout; the other kind's
			// columns and cashflow_id as the file has them, for today's
			// checks (a bond row with an external column set, ...).
			b, err := parse(func(name string) string {
				if i := cat.Field(name); i >= 0 {
					return row.Fields[i]
				}
				return raw(rec, name)
			})
			if err != nil {
				return err
			}
			got = append(got, read{rd.Line(), b})
			return nil
		}, bad.add); err != nil {
			return nil, nil, err
		}
	}
	slices.SortFunc(got, func(a, b read) int { return a.line - b.line })
	seen := map[string]bool{}
	var out []Bond
	for _, g := range got {
		if seen[g.b.ID] {
			bad = append(bad, lineErr{g.line, fmt.Sprintf("asset_id %q appears twice", g.b.ID)})
		}
		seen[g.b.ID] = true
		out = append(out, g.b)
	}
	slices.SortStableFunc(bad, func(a, b lineErr) int { return a.line - b.line })
	if err := bad.err(); err != nil {
		return nil, nil, err
	}
	if len(out) == 0 {
		return nil, nil, errors.New("no holdings")
	}
	return out, warnings, nil
}

// readFiles reads the holdings and cash flow files of LoadOptions.Files
// into c: the bonds, then the external assets, and the external cash flow
// file block, the assets.yaml block (for require_scenario_cashflows),
// returned as loadExternal takes it.
func (c *Config) readFiles(files *Files, block *externalFile) (*externalFile, error) {
	reject := func(path string) func(layout.Rejection) {
		if files.Reject == nil {
			return nil
		}
		return func(r layout.Rejection) { files.Reject(path, r) }
	}
	read := func(path string, l *layout.Layout, what string) ([]byte, error) {
		if l == nil {
			return nil, fmt.Errorf("%s: give its layout", path)
		}
		body, err := yamlx.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		if c.InforceFile == "" {
			sum := sha256.Sum256(body)
			c.InforceFile, c.InforceSHA256 = path, hex.EncodeToString(sum[:])
		}
		return body, nil
	}
	if files.Bonds == "" && files.External == "" {
		return nil, errors.New("assets: give a bond holdings file, an external holdings file, or both")
	}
	if files.Bonds != "" {
		body, err := read(files.Bonds, files.BondLayout, "bond holdings")
		if err != nil {
			return nil, err
		}
		bonds, warnings, err := ReadBondHoldings(bytes.NewReader(body), files.BondLayout, reject(files.Bonds))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", files.Bonds, err)
		}
		// Calls with their prices on the rows only: this path reads no
		// call schedule file (a pool's portfolio does), and calls.threshold
		// is the default.
		if _, err := attachCalls(bonds, nil, nil); err != nil {
			return nil, fmt.Errorf("%s: %w", files.Bonds, err)
		}
		if note := makeWholeNote(bonds); note != "" {
			warnings = append(warnings, note)
		}
		c.Bonds, c.Warnings = append(c.Bonds, bonds...), append(c.Warnings, warnings...)
	}
	if files.External == "" {
		if len(c.Bonds) == 0 {
			return nil, fmt.Errorf("%s: every holding was rejected", files.Bonds)
		}
		if files.Cashflows != "" {
			return nil, fmt.Errorf("%s: a cash flow file needs an external holdings file, which says the assets to look up in it", files.Cashflows)
		}
		return block, nil
	}
	body, err := read(files.External, files.ExternalLayout, "external holdings")
	if err != nil {
		return nil, err
	}
	ext, err := ReadExternalHoldings(bytes.NewReader(body), files.ExternalLayout, reject(files.External))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", files.External, err)
	}
	ids := map[string]bool{}
	for _, b := range c.Bonds {
		ids[b.ID] = true
	}
	for _, b := range ext {
		if ids[b.ID] {
			return nil, fmt.Errorf("asset_id %q is in both %s and %s: give each asset one id", b.ID, files.Bonds, files.External)
		}
	}
	c.Bonds = append(c.Bonds, ext...)
	if len(c.Bonds) == 0 {
		return nil, errors.New("assets: every holding was rejected")
	}
	if files.Cashflows == "" {
		return nil, yamlx.Missing("cash flows file", "the external assets' cash flows, read through an external_cashflows layout")
	}
	f := &externalFile{}
	if block != nil {
		f.RequireScenarioCashflows = block.RequireScenarioCashflows
	}
	f.path = files.Cashflows
	f.require = f.RequireScenarioCashflows != nil && *f.RequireScenarioCashflows
	if files.CashflowLayout == nil {
		return nil, fmt.Errorf("%s: give its layout", files.Cashflows)
	}
	raw, err := yamlx.ReadFile(f.path)
	if err != nil {
		return nil, fmt.Errorf("external cash flows: %w", err)
	}
	sum := sha256.Sum256(raw)
	f.sha256 = hex.EncodeToString(sum[:])
	if f.assets, f.warnings, err = ReadExternalFlows(bytes.NewReader(raw), files.CashflowLayout, c.ValuationDate, reject(files.Cashflows)); err != nil {
		return nil, fmt.Errorf("%s: %w", f.path, err)
	}
	return f, nil
}

// readLegacyExternal reads the external cash flow file assets.yaml's
// external_cashflows names, through the built-in layout, when some holding
// is external; loadExternal says what is missing otherwise.
func (c *Config) readLegacyExternal(f *externalFile, resolve func(string) string) (*externalFile, error) {
	if f == nil || !slices.ContainsFunc(c.Bonds, func(b Bond) bool { return b.ext != nil }) {
		return f, nil
	}
	if f.File == nil || strings.TrimSpace(*f.File) == "" {
		return nil, yamlx.Missing("external_cashflows.file", "the external assets' cash flow CSV, relative to this file")
	}
	f.path = resolve(strings.TrimSpace(*f.File))
	f.require = f.RequireScenarioCashflows != nil && *f.RequireScenarioCashflows
	body, err := yamlx.ReadFile(f.path)
	if err != nil {
		return nil, fmt.Errorf("external_cashflows: %w", err)
	}
	sum := sha256.Sum256(body)
	f.sha256 = hex.EncodeToString(sum[:])
	if f.assets, err = ReadExternalCashFlows(bytes.NewReader(body), c.ValuationDate); err != nil {
		return nil, fmt.Errorf("external_cashflows %s: %w", f.path, err)
	}
	return f, nil
}
