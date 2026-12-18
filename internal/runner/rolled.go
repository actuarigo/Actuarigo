package runner

// The rolled snapshot (VB01_3e): a base run's expected position at month t
// written as input files the engine reads as ordinary inputs, under
// <dir>/rolled/: per line, the in-force records rolled to month t
// (projection.Engine.RollRecord) through the line's own layout
// (rolled/<line>/inforce_t<t>.csv and its layout, inforce_t<t>_layout.yaml),
// and the run's interest scenarios as seen from month t
// (rolled/scenarios/interest_t<t>.yaml and .csv: scenarios.InterestRates.Shift,
// each scenario's expected path, which for a deterministic run is the curve
// rolled forward). The holdings at month t are assets.WriteHoldings', which
// the expected rung (VB01_8a) calls on its company projection.
// Every product rolls (term, whole life, preneed, endowment, SPIA, FDA,
// FIA, UL, IUL and ISWL); a record or holding whose state at t is not
// carried yet is refused, naming it, before anything is written.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// RollSnapshot writes the run o's expected position at month t under
// dir/rolled/: each in-force line's records (writeRolledInforce) and the
// interest scenarios seen from t. Every product rolls; refusals are per
// record or holding: a record (or holding) whose state at t is not carried
// yet refuses the snapshot, naming it and its line, before any file is
// written. New business lines
// (sales plans) have nothing in force at the valuation date: left out.
func RollSnapshot(o Options, t int, dir string) error {
	_, err := RollSnapshotWith(o, t, dir, RollOptions{})
	return err
}

// RollOptions are RollSnapshotWith's choices.
type RollOptions struct {
	// HeldAssets rolls the actual held base using ordinary company earned-rate
	// settlement and retained per-segment snapshots. Reporting expected rungs
	// opt in; the ordinary CLI roll keeps its existing single-pass behavior.
	HeldAssets bool

	// AssetClasses keeps class inputs and their assumptions distinct when
	// the expected rung places the roll back into the model.
	AssetClasses bool

	// HoldingsOptional writes the snapshot without the company's holdings
	// when they do not roll (an external asset, asset segments), the
	// refusal in RollResult.HoldingsRefused, instead of refusing it all.
	HoldingsOptional bool
}

// RollResult is what RollSnapshotWith wrote beside the in-force.
type RollResult struct {
	// HoldingsRefused is why the holdings were not written (with
	// RollOptions.HoldingsOptional); nil when written or not projected.
	HoldingsRefused error
	Segments        []RolledSegment
}

// RollSnapshotWith is RollSnapshot with its choices (the analysis of
// change's expected rung, VB01_12b: HoldingsOptional).
func RollSnapshotWith(o Options, t int, dir string, ro RollOptions) (RollResult, error) {
	var res RollResult
	if o.Log == nil {
		o.Log = io.Discard
	}
	if t <= 0 {
		return res, fmt.Errorf("rolled snapshot: -roll-months %d must be above 0", t)
	}
	sh, lines, err := loadWithAssetState(o, newRunInputs(), assetLoadState{trackFiles: ro.AssetClasses})
	if err != nil {
		return res, err
	}
	if o.Scenarios != "" && o.Scenarios != strconv.Itoa(sh.scenario) {
		return res, errors.New("rolled snapshot: a run of several scenarios is not supported yet; give one scenario")
	}
	skipHoldings := false
	if fc := sh.finCfg; !ro.HeldAssets && sh.segments != nil && fc != nil && fc.Assets != nil && fc.InvestmentIncome == financials.IncomeAssetPortfolio {
		err := errors.New("rolled snapshot: the holdings of a run with asset segments (structure) are not supported yet: they would be rolled from the whole pool, not per segment")
		if !ro.HoldingsOptional {
			return res, err
		}
		res.HoldingsRefused, skipHoldings = err, true
	}
	var pls []*preparedLine
	for _, l := range lines {
		if l.SalesOnly() {
			continue
		}
		if err := projection.RolledSupport(l.Product); err != nil {
			return res, fmt.Errorf("%s: %w", l.Name, err)
		}
		pl, err := prepareLine(l, sh)
		if err != nil {
			return res, err
		}
		if pl.plan != nil {
			continue
		}
		if t >= pl.engine.Months() {
			return res, fmt.Errorf("rolled snapshot: month %d is outside the projection's months 1 to %d", t, pl.engine.Months()-1)
		}
		pls = append(pls, pl)
	}
	// Every line rolled before any file is written: a refusal leaves none.
	root := filepath.Join(dir, "rolled")
	var files [][]rolledFile
	var totals []*projection.Aggregate
	var statements []*financials.Statement
	var held *rolledHeld
	if ro.HeldAssets {
		files, totals, statements, held, err = rolledProjection(sh, pls, t, root, o.Log)
	} else {
		files, totals, held, err = ordinaryRolledProjection(sh, pls, t, root)
	}
	if err != nil {
		return res, err
	}
	// The company's holdings at t, when its statements project an asset
	// portfolio: refused (a cash flow file splitting principal) before any file.
	var holdings []rolledFile
	if !skipHoldings {
		if ro.HeldAssets {
			holdings, err = rolledHoldingsFrom(sh, pls, totals, statements, t, filepath.Join(root, "assets"), &res, ro.AssetClasses)
		} else {
			holdings, err = rolledHoldings(sh, pls, totals, t, filepath.Join(root, "assets"))
		}
	}
	if err != nil {
		if !ro.HoldingsOptional {
			return res, err
		}
		res.HoldingsRefused, holdings = err, nil
	}
	if err := held.add(rolledFilesBytes(holdings)); err != nil {
		return res, err
	}
	for i, pl := range pls {
		if err := writeRolledFiles(files[i]); err != nil {
			return res, err
		}
		fmt.Fprintf(o.Log, "rolled      %s: in-force at month %d written to %s\n", pl.line.Name, t, filepath.Join(root, pl.line.Name))
	}
	if holdings != nil {
		if err := writeRolledFiles(holdings); err != nil {
			return res, err
		}
		fmt.Fprintf(o.Log, "rolled      the company's holdings and cash at month %d written to %s\n", t, filepath.Join(root, "assets"))
	}
	if r := sh.settings.InterestRates; r != nil {
		if err := writeRolledScenarios(r, t, filepath.Join(root, "scenarios")); err != nil {
			return res, err
		}
	}
	return res, nil
}

// rolledInforceFiles are the in-force file and layout writeRolledInforce
// writes for month t, by their names in the line's folder.
func rolledInforceFiles(t int) (data, lay string) {
	return fmt.Sprintf("inforce_t%d.csv", t), fmt.Sprintf("inforce_t%d_layout.yaml", t)
}

// writeRolledInforce projects pl's in-force records seriatim, each with its
// monthly detail (RunOptions.OnDetail), rolls each to month t and writes
// the rolled records into dir/<line>/: each base row as read with the
// fields the roll changes written over it through the line's layout
// (layout.WriteRecords), and the layout to read it with (the line's, with
// any field it does not map by a column moved to an added column). Every
// record of the line rolls or the line is refused: never a partial file.
func writeRolledInforce(pl *preparedLine, sh shared, t int, dir string) error {
	fs, _, err := rolledInforce(pl, sh, t, dir, new(rolledHeld))
	if err != nil {
		return err
	}
	return writeRolledFiles(fs)
}

// rolledFile is a file of the rolled snapshot, before it is written.
type rolledFile struct {
	path string
	body []byte
}

// writeRolledFiles writes fs, each through createOutput.
func writeRolledFiles(fs []rolledFile) error {
	for _, f := range fs {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			return err
		}
		if err := writeOutput(f.path, f.body); err != nil {
			return err
		}
	}
	return nil
}

// rolledHeld counts the bytes a rolled snapshot holds before writing (every
// line rolls before any file is written): the input file's rows as they
// are read (readRawRows), the rolled records' changes and the files'
// bodies, against the in-flight limit (yamlx.MaxInFlightBytes).
type rolledHeld struct{ bytes int64 }

// add counts n more bytes, refusing the snapshot once they are over the
// limit.
func (h *rolledHeld) add(n int64) error {
	h.bytes += n
	if limit := projection.InFlightLimit(); h.bytes > limit {
		return yamlx.OverLimit("the rolled snapshot's records held before writing (bytes)", h.bytes, limit, "roll fewer lines at a time (-lines)")
	}
	return nil
}

// rolledRowBytes is about the memory of a row and its changes.
func rolledRowBytes(row []string, ch map[string]string) int64 {
	n := int64(24 + 16*len(row))
	for _, c := range row {
		n += int64(len(c))
	}
	for k, v := range ch {
		n += int64(48 + len(k) + len(v))
	}
	return n
}

// rolledFilesBytes is the bytes of fs' bodies.
func rolledFilesBytes(fs []rolledFile) int64 {
	n := int64(0)
	for _, f := range fs {
		n += int64(len(f.body))
	}
	return n
}

// rolledHoldings are the company's holdings and cash at month t
// (assets.RolledHoldings) in dir, when the run's statements project an
// asset portfolio (investment_income: asset_portfolio): the statements'
// company asset projection (financials.Build on the lines' totals summed,
// totals in pls' order) keeping its snapshot at t (Config.RollMonth). None
// without a portfolio. Bonds, floaters, cash and external assets (their
// remaining flows re-dated to t, VB01_13c).
func rolledHoldings(sh shared, pls []*preparedLine, totals []*projection.Aggregate, t int, dir string) ([]rolledFile, error) {
	fc := sh.finCfg
	if fc == nil || fc.Assets == nil || fc.InvestmentIncome != financials.IncomeAssetPortfolio || len(pls) == 0 {
		return nil, nil
	}
	if err := fc.Assets.RolledSupport(); err != nil {
		return nil, err
	}
	s, err := rolledCompanyStatement(sh, pls, totals, t)
	if err != nil {
		return nil, err
	}
	fs, err := assets.RolledHoldings(s.Portfolio, t)
	if err != nil {
		return nil, err
	}
	out := make([]rolledFile, len(fs))
	for i, f := range fs {
		out[i] = rolledFile{filepath.Join(dir, f.Name), f.Body}
	}
	return out, nil
}

// rolledCompanyStatement is the company's statement over pls (their
// totals summed), its asset projection keeping its snapshot at month t.
func rolledCompanyStatement(sh shared, pls []*preparedLine, totals []*projection.Aggregate, t int) (*financials.Statement, error) {
	company := projection.RunResult{Groups: map[string]*projection.Aggregate{projection.TotalGroup: projection.NewAggregate(totals[0].Len())}}
	for i, pl := range pls {
		addAggregate(company, pl.line.Name, totals[i])
	}
	cfg := *sh.finCfg
	cfg.RollMonth = t
	s, err := financials.Build(projection.TotalGroup, company.Groups[projection.TotalGroup], pls[0].engine.PeriodStarts(), &cfg, cfg.InitialSurplus, sh.settings.CashFlowTiming)
	if err != nil {
		return nil, fmt.Errorf("rolled snapshot: the company's assets: %w", err)
	}
	if s.Portfolio == nil {
		return nil, errors.New("rolled snapshot: the company's statement projected no asset portfolio")
	}
	return s, nil
}

// rolledInforce is writeRolledInforce's files, not written, and the line's
// total; held counts what they hold.
func rolledInforce(pl *preparedLine, sh shared, t int, dir string, held *rolledHeld) ([]rolledFile, *projection.Aggregate, error) {
	lay := pl.layout.Layout
	if lay.FixedWidth || !lay.Header {
		return nil, nil, fmt.Errorf("%s: rolled snapshot: the in-force layout %s reads a fixed width file or one with no header row; writing it is not supported yet", pl.line.Name, lay.SourceFile)
	}
	header, rows, sourceRows, err := readRawRowsNumbered(pl.line.Inforce, lay, held)
	if err != nil {
		return nil, nil, err
	}
	// The rows by record ID: the id column's, or R and the data row number.
	byID := map[string]int{}
	bySourceRow := map[int]int{}
	for i, row := range sourceRows {
		bySourceRow[row] = i
	}
	idCol := -1
	for _, m := range lay.Mappings() {
		if m.Field == "id" && m.Column != "" {
			idCol = slices.IndexFunc(header, func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), m.Column) })
		}
	}
	for i, r := range rows {
		id := "R" + strconv.Itoa(i+1)
		if idCol >= 0 && idCol < len(r) {
			id = strings.TrimSpace(r[idCol])
		}
		if j, ok := byID[id]; ok && !pl.line.AllowDuplicateIDs {
			// Its rolled records would take one row's cells: refused.
			return nil, nil, fmt.Errorf("%s: rolled snapshot: record id %q is on data rows %d and %d of %s; a rolled snapshot needs each record's id once", pl.line.Name, id, j+1, i+1, pl.line.Inforce)
		}
		byID[id] = i
	}
	src, f, err := pl.openInforce(sh)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var outRows [][]string
	var changes []map[string]string
	// Every policy's monthly detail is kept per batch: a batch of 100
	// holds about a tenth of the default's (the in-flight check on detail).
	opt := projection.RunOptions{Workers: 1, BatchSize: 100,
		Detail: func(projection.ModelPoint) bool { return true },
		OnDetail: func(res projection.Result) error {
			i, ok := byID[res.ModelPointID]
			if res.ModelPoint.SourceRow > 0 {
				i, ok = bySourceRow[res.ModelPoint.SourceRow]
			}
			if !ok {
				return fmt.Errorf("rolled snapshot: no row in %s", pl.line.Inforce) // the run names the record
			}
			recs, err := pl.engine.RollRecord(&res.ModelPoint, &res, t)
			if err != nil {
				// The run names the record: RollRecord's own prefix dropped.
				return errors.New(strings.TrimPrefix(err.Error(), res.ModelPointID+": "))
			}
			for k := range recs {
				ch, err := rolledChanges(&res.ModelPoint, &recs[k], pl.layout)
				if err != nil {
					return err
				}
				// The row itself is counted as read (readRawRows): only
				// its reference and the changes are new.
				if err := held.add(rolledRowBytes(nil, ch)); err != nil {
					return err
				}
				outRows = append(outRows, rows[i])
				changes = append(changes, ch)
			}
			return nil
		}}
	roll, err := pl.engine.ForRoll(t)
	if err != nil {
		return nil, nil, err
	}
	res, err := roll.Run(context.Background(), src, opt)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", pl.line.Name, err)
	}
	var b bytes.Buffer
	added, err := lay.WriteRecords(&b, header, outRows, changes)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: rolled snapshot: %w", pl.line.Name, err)
	}
	layYAML, err := rolledLayout(pl.layout, added)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: rolled snapshot: %w", pl.line.Name, err)
	}
	if err := held.add(int64(b.Len() + len(layYAML))); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", pl.line.Name, err)
	}
	out := filepath.Join(dir, pl.line.Name)
	data, layName := rolledInforceFiles(t)
	return []rolledFile{{filepath.Join(out, data), b.Bytes()}, {filepath.Join(out, layName), layYAML}}, res.Groups[projection.TotalGroup], nil
}

// writeOutput writes a whole output file through createOutput.
func writeOutput(path string, body []byte) error {
	f, err := createOutput(path)
	if err != nil {
		return err
	}
	if _, err := f.Write(body); err != nil {
		f.Abort()
		return err
	}
	return f.Close()
}

// readRawRows reads an in-force file's header and data rows as they are,
// with the layout's delimiter, after its skip_rows; each row kept is
// counted on held as it is read (the rows are held to the end of the
// snapshot: the rolled records are written from them).
func readRawRows(path string, lay *layout.Layout, held *rolledHeld) ([]string, [][]string, error) {
	header, rows, _, err := readRawRowsNumbered(path, lay, held)
	return header, rows, err
}

func readRawRowsNumbered(path string, lay *layout.Layout, held *rolledHeld) ([]string, [][]string, []int, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, nil, nil, err
	}
	defer f.Close()
	r := yamlx.NewCSVReader(f)
	r.Comma = lay.Delimiter
	r.FieldsPerRecord = -1
	var header []string
	var rows [][]string
	var sourceRows []int
	for n := 0; ; n++ {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", path, err)
		}
		switch {
		case n < lay.SkipRows:
			continue
		case header == nil:
			header = row
		case strings.TrimSpace(strings.Join(row, "")) == "":
			continue // a whitespace-only line, which the reader skips
		default:
			rows = append(rows, row)
			sourceRows = append(sourceRows, n-lay.SkipRows)
		}
		if err := held.add(rolledRowBytes(row, nil)); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	if header == nil {
		return nil, nil, nil, fmt.Errorf("%s: no header row", path)
	}
	return header, rows, sourceRows, nil
}

// rolledNum is a number's text, exact on reading back.
func rolledNum(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

// rolledChanges are the in-force fields (engine text) in which the rolled
// record r differs from the base record mp, as projection's rolledFields
// lists them.
func rolledChanges(mp, r *projection.ModelPoint, l *projection.InforceLayout) (map[string]string, error) {
	ch := map[string]string{"policy_count": rolledNum(r.PolicyCount)}
	set := func(field string, differs bool, v string) {
		if differs || l.Maps(field) {
			ch[field] = v
		}
	}
	if r.ID != mp.ID {
		ch["id"] = r.ID
	}
	if r.Face != mp.Face {
		ch["face"] = rolledNum(r.Face)
	}
	set("loan_balance", r.Loans.Balance != mp.Loans.Balance, rolledNum(r.Loans.Balance))
	p, q := &r.Participating, &mp.Participating
	set("pua_face", p.PUAFace != q.PUAFace, rolledNum(p.PUAFace))
	set("dividend_accumulations", p.DividendAccumulations != q.DividendAccumulations, rolledNum(p.DividendAccumulations))
	set("premium_credit", p.PremiumCredit != q.PremiumCredit, rolledNum(p.PremiumCredit))
	set("premium_credit_held", p.PremiumCreditHeld != q.PremiumCreditHeld, rolledNum(p.PremiumCreditHeld))
	if e := r.Traditional.ETI; e != nil {
		ch["eti_amount"], ch["eti_expiry_month"], ch["eti_endowment"] = rolledNum(e.Amount), strconv.Itoa(e.ExpiryMonth), rolledNum(e.Endowment)
	} else if mp.Traditional.ETI != nil {
		ch["eti_amount"], ch["eti_expiry_month"], ch["eti_endowment"] = "", "", ""
	}
	rolledAVChanges(mp, r, set)
	if r.CommissionPaid != nil {
		ch["commission_paid"] = rolledNum(*r.CommissionPaid)
	}
	if r.PremiumsPaid != nil {
		ch["premiums_paid"] = rolledNum(*r.PremiumsPaid)
	}
	if r.PremiumFace != nil {
		ch["premium_face"] = rolledNum(*r.PremiumFace)
	}
	a, b := &r.Annuity, &mp.Annuity
	if a.Status != b.Status {
		ch["annuitant_status"] = annuitantStatusText(a)
	}
	if a.Payment != b.Payment || a.PaymentBasis != b.PaymentBasis {
		ch["annuity_payment"], ch["payment_basis"] = rolledNum(a.Payment), "original"
	}
	if a.PaymentsToDateGiven && a.PaymentsToDate != b.PaymentsToDate {
		ch["payments_to_date"] = rolledNum(a.PaymentsToDate)
	}
	switch {
	case l.Maps("rider_amounts") && (len(r.Riders.Attached) > 0 || len(mp.Riders.Attached) > 0):
		// The riders and their amounts as | lists, entry by entry
		// (heldRiders' pairs), on every record holding any: the layout
		// then reads both from their added columns (VB01_4d).
		names, amounts := make([]string, len(r.Riders.Attached)), make([]string, len(r.Riders.Attached))
		for i, ra := range r.Riders.Attached {
			names[i] = ra.Name
			if ra.Amount != nil {
				amounts[i] = rolledNum(*ra.Amount)
			}
		}
		ch["riders"], ch["rider_amounts"] = strings.Join(names, "|"), strings.Join(amounts, "|")
		if r.Riders.Life == nil && mp.Riders.Life != nil {
			ch["rider_life_sex"], ch["rider_life_issue_age"] = "", ""
		}
	case len(r.Riders.Attached) != len(mp.Riders.Attached):
		var parts []string
		for _, ra := range r.Riders.Attached {
			if ra.Amount != nil {
				parts = append(parts, ra.Name+"="+rolledNum(*ra.Amount))
			} else {
				parts = append(parts, ra.Name)
			}
		}
		ch["riders"] = strings.Join(parts, "|")
		if r.Riders.Life == nil && mp.Riders.Life != nil {
			ch["rider_life_sex"], ch["rider_life_issue_age"] = "", ""
		}
	}
	return ch, nil
}

// annuitantStatusText is the in-force text of a's status.
func annuitantStatusText(a *projection.AnnuityTerms) string {
	switch {
	case a.Status != projection.StatusAllAlive:
		return string(a.Status)
	case a.Joint:
		return "both_alive"
	}
	return "alive"
}

// rolledLayout is the layout file the rolled in-force file is read with:
// the line's layout file (the built-in standard layout's text for it) with
// each added column's field mapped to it, alone (no code table or scale)
// and no rows skipped.
func rolledLayout(l *projection.InforceLayout, added []layout.AddedColumn) ([]byte, error) {
	var raw []byte
	if l.Standard() {
		raw = []byte(projection.StandardLayoutYAML())
	} else {
		var err error
		if raw, err = yamlx.ReadFile(l.SourceFile); err != nil {
			return nil, err
		}
	}
	if len(added) == 0 && l.SkipRows == 0 {
		return raw, nil
	}
	// The layout's own keys, in order, with the added fields' entries
	// set (yamlx.Parse checks the file is a layout first).
	var f layout.File
	if _, err := yamlx.Parse(raw, l.SourceFile, &f); err != nil {
		return nil, err
	}
	var doc yaml.MapSlice
	if err := yaml.UnmarshalWithOptions(raw, &doc, yaml.UseOrderedMap()); err != nil {
		return nil, err
	}
	fields := yaml.MapSlice{}
	fi := -1
	for i, it := range doc {
		switch it.Key {
		case "fields":
			fi = i
			if m, ok := it.Value.(yaml.MapSlice); ok {
				fields = m
			}
		case "file":
			if m, ok := it.Value.(yaml.MapSlice); ok {
				doc[i].Value = slices.DeleteFunc(slices.Clone(m), func(x yaml.MapItem) bool { return x.Key == "skip_rows" })
			}
		}
	}
	for _, a := range added {
		entry := yaml.MapSlice{{Key: "column", Value: a.Column}}
		if k := slices.IndexFunc(fields, func(x yaml.MapItem) bool { return x.Key == a.Field }); k >= 0 {
			fields[k].Value = entry
		} else {
			fields = append(fields, yaml.MapItem{Key: a.Field, Value: entry})
		}
	}
	if fi >= 0 {
		doc[fi].Value = fields
	} else {
		doc = append(doc, yaml.MapItem{Key: "fields", Value: fields})
	}
	body, err := yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return append([]byte("# The rolled snapshot's in-force layout (VB01_3e), written by actuarigo from "+filepath.Base(l.SourceFile)+".\n"), body...), nil
}

// writeRolledScenarios writes r as seen from month t (Shift) into dir:
// interest_t<t>.yaml and its CSV, every month from t to the file's last,
// the rates as the file quotes them.
func writeRolledScenarios(r *scenarios.InterestRates, t int, dir string) error {
	s := r.Shift(t)
	base := fmt.Sprintf("interest_t%d", t)
	var b strings.Builder
	b.WriteString("scenario,time")
	for _, tn := range s.Tenors {
		b.WriteString("," + tn.Label)
	}
	b.WriteString("\n")
	for _, sc := range s.Scenarios {
		for m, row := range sc.Rates {
			fmt.Fprintf(&b, "%d,%d", sc.Number, m)
			for _, v := range row {
				b.WriteString("," + rolledNum(v))
			}
			b.WriteString("\n")
		}
	}
	var l strings.Builder
	fmt.Fprintf(&l, "# The rolled snapshot's interest scenarios (VB01_3e): %s as seen from month %d, written by actuarigo.\n", filepath.Base(r.LayoutFile), t)
	fmt.Fprintf(&l, "name: %q\nfile:\n  path: %s.csv\nscenario: {column: scenario}\ntime: {column: time}\n", base, base)
	if r.Rates.Type != "" || r.Rates.Compounding != "" {
		typ, comp := r.Rates.Type, r.Rates.Compounding
		if typ == "" {
			typ = scenarios.RateSpot
		}
		if comp == "" {
			comp = scenarios.CompoundAnnual
		}
		fmt.Fprintf(&l, "rates: {type: %s, compounding: %s}\n", typ, comp)
	}
	l.WriteString("tenors:\n")
	for _, tn := range s.Tenors {
		fmt.Fprintf(&l, "  - {tenor: %s, column: %s}\n", tn.Label, tn.Label)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeOutput(filepath.Join(dir, base+".csv"), []byte(b.String())); err != nil {
		return err
	}
	return writeOutput(filepath.Join(dir, base+".yaml"), []byte(l.String()))
}

// rolledAVChanges sets an account value record's rolled fields (VB01_4d)
// through set: the account value, the minimum cash value, the declared
// rate in progress, a UL's or IUL's charge faces when its face changed,
// and an FIA's or IUL's strategies (values, current
// parameters, returns to date, the term clock and the premium allocation),
// lists joined by | with a blank for a nil entry.
func rolledAVChanges(mp, r *projection.ModelPoint, set func(field string, differs bool, v string)) {
	opt := func(p *float64) string {
		if p == nil {
			return ""
		}
		return rolledNum(*p)
	}
	optDiffers := func(a, b *float64) bool { return (a == nil) != (b == nil) || a != nil && *a != *b }
	list := func(xs []*float64) string {
		parts := make([]string, len(xs))
		for i, x := range xs {
			parts[i] = opt(x)
		}
		return strings.Join(parts, "|")
	}
	nums := func(xs []float64) string {
		parts := make([]string, len(xs))
		for i, x := range xs {
			parts[i] = rolledNum(x)
		}
		return strings.Join(parts, "|")
	}
	a, b := &r.AccountValue, &mp.AccountValue
	set("account_value", a.Value != b.Value, rolledNum(a.Value))
	set("minimum_cash_value", optDiffers(a.MinimumCashValue, b.MinimumCashValue), opt(a.MinimumCashValue))
	set("credited_rate", optDiffers(a.CreditedRate, b.CreditedRate), opt(a.CreditedRate))
	set("loan_collateral", optDiffers(r.Loans.Collateral, mp.Loans.Collateral), opt(r.Loans.Collateral))
	set("guaranteed_fund", optDiffers(r.ISWL.GuaranteedFund, mp.ISWL.GuaranteedFund), opt(r.ISWL.GuaranteedFund))
	set("increased_face", r.ISWL.IncreasedFace != mp.ISWL.IncreasedFace, rolledNum(r.ISWL.IncreasedFace))
	glwb := func(g *projection.GLWBTerms) bool {
		return g.BenefitBase != nil || g.WithdrawalsStarted || g.StartAge != nil || g.Rider != "" || g.RollUpYears != 0 || g.GuaranteedAmount != nil || g.Utilized != 0 || g.RollUpBase != nil || g.Withdrawing != nil
	}
	if x, y := &a.GLWB, &b.GLWB; glwb(x) || glwb(y) {
		set("glwb_benefit_base", optDiffers(x.BenefitBase, y.BenefitBase), opt(x.BenefitBase))
		started := "N"
		if x.WithdrawalsStarted {
			started = "Y"
		}
		set("glwb_withdrawals_started", x.WithdrawalsStarted != y.WithdrawalsStarted, started)
		age := ""
		if x.StartAge != nil {
			age = strconv.Itoa(*x.StartAge)
		}
		set("glwb_start_age", (x.StartAge == nil) != (y.StartAge == nil) || x.StartAge != nil && *x.StartAge != *y.StartAge, age)
		set("glwb_roll_up_years", x.RollUpYears != y.RollUpYears, strconv.Itoa(x.RollUpYears))
		set("glwb_guaranteed_amount", optDiffers(x.GuaranteedAmount, y.GuaranteedAmount), opt(x.GuaranteedAmount))
		set("glwb_utilization_reached", x.Utilized != y.Utilized, rolledNum(x.Utilized))
		set("glwb_roll_up_base", optDiffers(x.RollUpBase, y.RollUpBase), opt(x.RollUpBase))
		// A withdrawing pool carried on the record (VB01_13c).
		if w := x.Withdrawing; w != nil || y.Withdrawing != nil {
			var pol, vals, base, amount string
			var rollUp, minimum *float64
			if w != nil {
				pol, vals, base, amount, rollUp, minimum = rolledNum(w.Policies), nums(w.Values), rolledNum(w.Base), rolledNum(w.Amount), w.RollUpBase, w.MinimumCashValue
			}
			set("glwb_withdrawing_policies", true, pol)
			set("glwb_withdrawing_values", true, vals)
			set("glwb_withdrawing_base", true, base)
			set("glwb_withdrawing_amount", true, amount)
			set("glwb_withdrawing_roll_up_base", true, opt(rollUp))
			set("glwb_withdrawing_minimum_cash_value", true, opt(minimum))
		}
	}
	u, v := &r.UniversalLife, &mp.UniversalLife
	// A UL or IUL face changed by t: the charges' faces as at the start
	// (rollAccountValue), in an added column when the layout maps none.
	set("surrender_charge_face", optDiffers(u.SurrenderChargeFace, v.SurrenderChargeFace), opt(u.SurrenderChargeFace))
	set("initial_face", optDiffers(u.InitialFace, v.InitialFace), opt(u.InitialFace))
	if x, y := &u.Grace, &v.Grace; x.MonthsInDefault != nil || y.MonthsInDefault != nil || x.ArrearsFees != y.ArrearsFees || x.ArrearsCOI != y.ArrearsCOI {
		months := ""
		if x.MonthsInDefault != nil {
			months = strconv.Itoa(*x.MonthsInDefault)
		}
		set("grace_months_in_default", true, months)
		set("grace_arrears_fees", true, rolledNum(x.ArrearsFees))
		set("grace_arrears_coi", true, rolledNum(x.ArrearsCOI))
	}
	if u.HasSecondaryGuaranteeFields() || v.HasSecondaryGuaranteeFields() {
		status := "active"
		if u.SGStatus == projection.SGLost {
			status = string(projection.SGLost)
		}
		set("sg_status", u.SGStatus != v.SGStatus, status)
		set("sg_lost_guarantees", strings.Join(u.SGLostGuarantees, "|") != strings.Join(v.SGLostGuarantees, "|"), strings.Join(u.SGLostGuarantees, "|"))
		set("shadow_account_value", list(u.ShadowAccountValues) != list(v.ShadowAccountValues), list(u.ShadowAccountValues))
		set("sg_premiums_paid", list(u.SGPremiumsPaid) != list(v.SGPremiumsPaid), list(u.SGPremiumsPaid))
		set("sg_minimum_due", list(u.SGMinimumDue) != list(v.SGMinimumDue), list(u.SGMinimumDue))
		set("sg_failed_last_test", strings.Join(u.SGFailedLastTest, "|") != strings.Join(v.SGFailedLastTest, "|"), strings.Join(u.SGFailedLastTest, "|"))
		set("sg_deficit", optDiffers(u.SGDeficit, v.SGDeficit), opt(u.SGDeficit))
	}
	f, g := &r.FIA, &mp.FIA
	if len(f.Strategies) == 0 {
		return
	}
	set("strategies", strings.Join(f.Strategies, "|") != strings.Join(g.Strategies, "|"), strings.Join(f.Strategies, "|"))
	set("strategy_values", !slices.Equal(f.Values, g.Values), nums(f.Values))
	set("strategy_current_rates", list(f.CurrentRates) != list(g.CurrentRates), list(f.CurrentRates))
	set("strategy_term_returns_to_date", list(f.ReturnsToDate) != list(g.ReturnsToDate), list(f.ReturnsToDate))
	set("strategy_average_sum", list(f.AverageSum) != list(g.AverageSum), list(f.AverageSum))
	set("strategy_average_months", list(f.AverageMonths) != list(g.AverageMonths), list(f.AverageMonths))
	set("strategy_average_start", list(f.AverageStart) != list(g.AverageStart), list(f.AverageStart))
	// Always stated: the projected record (mp) carries the allocation as
	// resolved, which the input row may leave to the strategy values'
	// shares, and those have moved by t.
	set("strategy_premium_allocation", len(f.PremiumAllocation) > 0, nums(f.PremiumAllocation))
	if f.TermMonthsElapsed != nil {
		set("term_months_elapsed", g.TermMonthsElapsed == nil || *f.TermMonthsElapsed != *g.TermMonthsElapsed, strconv.Itoa(*f.TermMonthsElapsed))
	}
}
