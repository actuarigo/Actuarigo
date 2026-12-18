package runner

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// runLine projects one line of business on its own assumptions and writes
// its results to <out>/<line name>/. A line that anchors its reserves takes
// the factors in base when given (a sensitivity takes the base run's). The
// line is set up on its first projection and kept in prepared; a line
// reading the asset pool's earned rate takes the pass' path (ep) and logs
// into the pass' log, written once the rate settles.
func runLine(ctx context.Context, o Options, line projection.Line, sh shared, base map[string]float64, ep *earnedPass, prepared map[string]*preparedLine) (lineRun, []time.Time, error) {
	lr := lineRun{line: line}
	pl := prepared[line.Name]
	if pl == nil {
		var err error
		if pl, err = prepareLine(line, sh); err != nil {
			return lr, nil, err
		}
		prepared[line.Name] = pl
	}
	pl.factors = base
	reads, err := ep.apply(line.Name, pl)
	if err != nil {
		return lr, nil, err
	}
	pl.mayRepeat = reads // projected on each pass of the earned rate solve: its records are held (heldrecords.go)
	lr.basis, lr.reads = pl.basis, readsScenarios(pl)
	dir := ""
	if o.Out != "" {
		dir = filepath.Join(o.Out, line.Name)
	}
	// A line reading the earned rate writes its outputs once, after the
	// solve (earnedPass.outputs).
	dir, kept, err := ep.outputs(o, sh, pl, reads, dir)
	if err != nil {
		return lr, nil, err
	}
	if kept != nil {
		lr.result = kept
		return lr, pl.engine.PeriodStarts(), nil
	}
	if reads { // logged once the earned rate settles; counted in the progress once
		o.Log, pl.midTermWarned, pl.totalLabelWarned, pl.recordNotesLogged = ep.log(line.Name), false, false, false
		pl.faceChangeNoted = false
		if ep.pass > 1 || ep.writing {
			o.Progress = nil
		}
	}
	if lr.result, err = pl.projectStored(ctx, o, sh, dir, "", ep, reads); err != nil {
		return lr, nil, err
	}
	return lr, pl.engine.PeriodStarts(), nil
}

// projectLogged projects the line into dir, logging its header (and note
// after it, when given), its groups and a high opening minimum cash value.
// The header names the in-force file's hash, taken as the projection reads
// the file: it is written once the file is read.
func (pl *preparedLine) projectLogged(ctx context.Context, o Options, sh shared, dir, note string) (*lineResult, error) {
	log := &headerFirst{w: o.Log, header: func(w io.Writer) {
		pl.printHeader(w)
		if note != "" {
			fmt.Fprintln(w, note)
		}
	}}
	lr, err := pl.project(ctx, o, sh, dir, log)
	log.flush()
	if err != nil {
		return lr, err
	}
	printGroups(o.Log, lr.res, sh)
	warnHighMinimum(o.Log, lr.res)
	return lr, nil
}

// project projects the line (projectLine) and, with a dir, writes its
// results there (writeLine); log takes the grouping and anchoring notes.
func (pl *preparedLine) project(ctx context.Context, o Options, sh shared, dir string, log io.Writer) (*lineResult, error) {
	lr, err := pl.projectLine(ctx, o, sh, dir, log)
	if err != nil || dir == "" {
		return lr, err
	}
	return lr, pl.writeLine(o, sh, dir, lr)
}

// projectLine reads the line's in-force file and projects it on the engine
// as set up now (including its scenario), and anchors its reserves when its
// basis says so: the line's result. With a dir, the files the projection
// streams (policy_summary.csv, monthly detail, rejected_records.csv,
// model_point_groups.csv) are written there as it goes; the rest are
// written from the result (writeLine). log takes the grouping and anchoring
// notes.
func (pl *preparedLine) projectLine(ctx context.Context, o Options, sh shared, dir string, log io.Writer) (*lineResult, error) {
	line, engine := pl.line, pl.engine
	var source projection.Source
	var stats func() projection.ReadStats
	keepTally := func() *projection.KeepTally { return nil }
	ignoredSG := func() int { return 0 }
	ignored := func() []projection.IgnoredEntry { return nil }
	oldTimings := func() int { return 0 }
	faceChanges := func() int { return 0 }
	fundCounts := func() (blank, scaled int) { return 0, 0 }
	blanks := func() []projection.BlankField { return nil }
	tableMisses := func() []string { return nil }
	absent := func() []projection.AbsentColumn { return nil }
	rej := &rejectedFile{delimiter: pl.layout.Delimiter, fixed: pl.layout.FixedWidth}
	engine.SetCommissionYear1(o.CommissionYear1)
	engine.SetDeathCashValue(o.CommissionYear1) // the IFRS 17 investment component at death, with the same close's acquisition cash flows
	engine.SetDeathBenefitInForce(o.CommissionYear1)
	if o.unitRules != nil {
		if pl.plan != nil {
			return nil, fmt.Errorf("%s: unit rules (%s) group in-force records; a new business line has none", line.Name, o.unitRules.Name)
		}
		if err := o.unitRules.CheckStickyLine(&line, pl.layout); err != nil {
			return nil, err
		}
		bound := line
		bound.SecondaryGuarantees = hasSecondaryGuarantees(pl.basis)
		engine.SetUnitRules(o.unitRules, &bound, o.unitYearEnd, o.unitResults)
	}
	if pl.plan != nil {
		// A new business line's records are its plan's new issues, built
		// when the line was prepared: nothing to reject.
		source = &NewBusinessSource{mps: pl.newIssues}
		n := len(pl.newIssues)
		stats = func() projection.ReadStats { return projection.ReadStats{Read: n, Accepted: n} }
	}
	// The records are observed as read (the load report, the mid-term
	// tally) when either is on: held records keep them for that.
	observed := pl.plan == nil && (o.LoadReport || pl.ledger != nil || newMidTermTally(line.Product, pl.basis, sh.settings.ValuationDate) != nil)
	var held *heldRecords // the line's records as an earlier projection read them, replayed
	var capt *capture     // this projection's read, held for the next
	var reader *projection.InforceReader
	if pl.plan == nil {
		// Rows the reader rejects (with reject_rows) go to rejected_records.csv.
		if dir != "" {
			rej.path = filepath.Join(dir, "rejected_records.csv")
			if err := os.Remove(rej.path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err // a file from an earlier run
			}
		}
	}
	var key string
	if pl.holdsRecords(o, sh) {
		key = pl.readerKey(o, sh, observed)
		held = pl.heldFor(key)
	}
	if held != nil {
		// Read once in this run with the same set-up: its records and the
		// reader's reports as they were (heldrecords.go). Nothing is
		// rejected without reject_rows, under which nothing is held.
		h := held
		ignoredSG = func() int { return h.ignoredSG }
		oldTimings = func() int { return h.oldTimings }
		faceChanges = func() int { return h.faceChanges }
		fundCounts = func() (int, int) { return h.fundCounts[0], h.fundCounts[1] }
		ignored = func() []projection.IgnoredEntry { return h.ignored }
		blanks = func() []projection.BlankField { return h.blanks }
		tableMisses = func() []string { return h.tableMisses }
		absent = func() []projection.AbsentColumn { return h.absent }
		stats = func() projection.ReadStats { return h.stats }
		keepTally = func() *projection.KeepTally { return h.keep }
		source = &heldSource{mps: h.raw}
	} else if pl.plan == nil {
		src, f, err := pl.openInforce(sh)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		reader = src
		src.SetUnitCheck(engine) // a record with no reporting unit is rejected (reject_rows) or stops the run, with the reason
		ignoredSG, oldTimings, ignored, blanks = src.IgnoredSecondaryGuarantees, src.OldPaymentTimings, src.Ignored, src.BlankFields
		tableMisses = src.TableMissNotes
		absent = src.Absent
		faceChanges = src.FaceChanges
		fundCounts = src.FundByDepositYearCounts
		if o.RejectRows {
			src.Reject = rej.reject
			src.SetProjectionCheck(engine) // a record the projection refuses is rejected too
		}
		if o.RecordFilter != nil { // a scope's records only: the rest are passed over before any check, not rejected
			src.SetFilter(o.RecordFilter)
		}
		source, stats = src, src.Stats
		keepTally = src.KeepTally
		if key != "" {
			capt = newCapture(key, o.Seriatim || observed, sh)
			defer capt.abort() // nothing, once finished
			source = capt.rawSource(source)
		}
	}
	// The load report sees every record as read, before grouping; the
	// reconciliation takes its face by group.
	var mid *midTermTally // index strategies mid-term with no return to date (midterm.go); not new issues
	if pl.plan == nil {
		if mid = newMidTermTally(line.Product, pl.basis, sh.settings.ValuationDate); mid != nil {
			source = observedSource{src: source, see: mid.see}
		}
	}
	var report *loadReport
	if o.LoadReport || pl.ledger != nil {
		report = newLoadReport(line, sh.settings.ValuationDate, pl.layout.Attributes())
		report.plan, report.basis, report.midTerm = pl.plan, pl.basis, mid
		for _, warn := range pl.unmapped {
			report.warnings = append(report.warnings, [2]string{"unmapped_field", warn})
		}
		source = observedSource{src: source, see: report.observe}
	}

	// AG IX-B's block test (us_stat on a payout line whose band sets
	// ag9b_method, reserves/us_stat_ag9b.go) reads the line's in-force once,
	// before its first projection; a new business line has none to read.
	if pl.plan == nil && pl.resBasis != nil && pl.resBasis.WantsBlocks() {
		if err := pl.observeBlocks(sh); err != nil {
			return nil, err
		}
	}

	// The reserve method's notes on the model points it values (us_stat on a
	// payout line: their AG IX classifications and impairments, recorded by
	// the valuation itself, bounded by yamlx.MaxRecordNotes), logged once
	// per line in the run (sh.notesOwner).
	logNotes := pl.resBasis != nil && pl.resBasis.Method == "us_stat" && !pl.recordNotesLogged && sh.notesOwner.claim(line.Name, pl)
	if logNotes {
		pl.resBasis.ResetRecordNotes()
	}

	opt := projection.RunOptions{
		Workers: o.Workers, BatchSize: o.Batch,
		GroupBy:     func(mp projection.ModelPoint) string { return mp.PlanCode },
		GroupByName: "plan_code",
	}
	if u := o.unitRules; u != nil {
		// Each unit is a group; the reader has refused any record without one.
		opt.GroupBy = func(mp projection.ModelPoint) string {
			unit, err := engine.UnitOf(&mp)
			if err != nil {
				panic(err) // recovered per batch into the run's error
			}
			return unit
		}
		opt.GroupByName = u.Name
	}
	if scope := pl.refusalScope; scope != nil {
		opt.DeferProjectionError = func(mp projection.ModelPoint, err error) bool {
			return scope.records.add(line.Name, scope.reserve, mp.ID, err)
		}
	}

	wantDetail := detailFilter(o.Detail)
	// Unique files need at most one record per requested ID. Opt-in
	// settlement files count the selected streams, not the whole line.
	if spec := strings.TrimSpace(o.Detail); spec != "" && dir != "" {
		if spec != "all" && line.AllowDuplicateIDs && pl.plan == nil {
			var err error
			opt.Records, opt.DetailMax, err = pl.detailRecordCounts(sh, wantDetail, o.RejectRows)
			if err != nil {
				return nil, err
			}
			if opt.DetailMax == 0 {
				wantDetail = nil
			}
		} else {
			if spec != "all" {
				opt.DetailMax = len(strings.Split(spec, ","))
			}
			if pl.plan == nil {
				opt.Records = countRows(line.Inforce, line.InforceLayout)
			} else {
				opt.Records = len(pl.newIssues) // a sales plan's records, known once prepared
			}
		}
	}

	if p := o.Progress; p != nil && pl.plan == nil {
		opt.OnBatch = func(records int) { p.Done.Add(int64(records)) }
	}
	// The line's open output files: finished (close) after a projection
	// that succeeded, dropped (abort) otherwise, keeping what was there.
	closers := []closer{{rej.close, rej.abort}}
	defer func() {
		for _, c := range closers {
			c.abort() // nothing, once closed
		}
	}()
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if o.PolicySummary {
			sg := projection.ProductTakes(line.Product, projection.SecondaryGuaranteeFields[0]) && hasSecondaryGuarantees(pl.basis)
			fia := projection.ProductTakesStrategies(line.Product)                // the strategy columns
			bonus := pl.basis.Dividends != nil && pl.basis.Dividends.Bonus != nil // the bonus column names
			// premium_pattern only on a line that can have a non-level premium,
			// so a level line's file is as before.
			prem := pl.basis.Premium != nil && (pl.basis.Premium.Modified() || pl.basis.Premium.SteppedRates()) || pl.layout.Maps("modal_premium_by_policy_year")
			w, closeFn, err := newPolicySummaryWriter(filepath.Join(dir, "policy_summary.csv"), fia, sg, prem, bonus, pl.plan != nil, pl.basis.Chargebacks != nil, hasMaturityIncome(pl.basis), pl.layout.Attributes())
			if err != nil {
				return nil, err
			}
			closers = append(closers, closeFn)
			opt.OnPolicy = w
		}
		if want := wantDetail; want != nil {
			opt.Detail = want
			// A payout file can have several benefit records for one policy.
			// Preserve every selected record's detail, including name collisions
			// after sanitizing an ID, without changing the policy ID itself.
			names := newDetailFileNames()
			opt.OnDetail = func(r projection.Result) error {
				return writeCashFlows(filepath.Join(dir, names.next(r.ModelPointID)), r)
			}
		}
	}
	if sh.recordValues != nil {
		// Every record's values, in memory (Model.RecordValues), in place
		// of any monthly detail file: the numbers a per-record reserve
		// reads, never the record's monthly output.
		opt.Detail, opt.OnDetail, opt.DetailMax = detailFilter("all"), nil, 0
		opt.DetailValues, opt.OnValues, opt.RecordMeasure = true, sh.recordValues, sh.recordMeasure
	}
	groupStart := time.Now()
	if !o.Seriatim && pl.plan == nil { // new issues are never grouped
		var g projection.Source
		var done closer
		var err error
		if held != nil {
			// The observers see every record, as grouping would have read
			// them; the model points are those grouping served.
			if observed {
				if err := drain(source); err != nil {
					return nil, err
				}
			}
			g, done, err = replayGroups(held, dir, log)
		} else {
			g, done, err = groupRecords(engine, source, o.Detail, dir, log, capt)
		}
		if err != nil {
			return nil, err
		}
		source = g
		closers = append([]closer{done}, closers...)
	}
	if rt := readerTime; rt != nil { // a benchmark's
		rt.Add(int64(time.Since(groupStart)))
		source = timedSource{src: source, t: rt}
	}
	engineRuns.Add(1)
	if engineRan != nil {
		engineRan(line.Name)
	}
	res, runErr := engine.Run(ctx, source, opt)
	for _, c := range closers {
		if runErr != nil {
			break // the deferred aborts drop the rest
		}
		runErr = c.close()
	}
	if runErr != nil {
		return nil, runErr
	}
	if capt != nil {
		capt.finish(pl, reader)
	}
	st := stats()
	recordsProjected.Add(int64(st.Accepted))
	if t := keepTally(); t != nil {
		pl.keepTally = t
	}
	// The warnings on the records as read, kept with the result
	// (lineResult.readWarnings), so a line written from it says them too.
	// A column the format names that the in-force file lacks: once per
	// line, what each input read in its place (absentcolumns.go).
	readWarnings := absentLines(line.Name, "in-force file", absent())
	if n := ignoredSG(); n > 0 {
		readWarnings = append(readWarnings, fmt.Sprintf("warning     %s: sensitivity %s has no secondary guarantees, so the in-force fields %s are ignored (%d records set them)",
			line.Name, sh.sensitivity, strings.Join(projection.SecondaryGuaranteeFields, ", "), n))
	}
	if n := oldTimings(); n > 0 {
		readWarnings = append(readWarnings, fmt.Sprintf("warning     %s: %d records give payment_timing arrears or advance; they are read as immediate and due, the values that replaced them. "+
			"Write immediate or due in the in-force file (or the layout's values table); actuarigo upgrade rewrites them in the layout", line.Name, n))
	}
	// A field the product needs that records leave blank runs at its blank
	// meaning: one warning per field, never a refusal (UI02_2a).
	for _, b := range blanks() {
		readWarnings = append(readWarnings, fmt.Sprintf("warning     %s: %d records leave %s blank: run at %s", line.Name, b.N, b.Label, b.Blank))
	}
	// A record a table has no row for ran at the key's blank meaning:
	// information, one note per table (TB D10).
	for _, n := range tableMisses() {
		readWarnings = append(readWarnings, fmt.Sprintf("note        %s: %s", line.Name, n))
	}
	if n := pl.fundByDepositYearNote(fundCounts()); n != "" {
		readWarnings = append(readWarnings, n)
	}
	for _, w := range readWarnings {
		fmt.Fprintln(log, w)
	}
	info := &lineInfo{ledger: pl.ledger, unanchored: openingReserves(res), rejected: st.Rejected, rejectedReasons: rej.reasons}
	base := pl.factors // the base run's anchoring factors, when given
	if o.LoadReport && pl.plan != nil {
		fmt.Fprintf(log, "loaded      %d new issues from the plan (%d cells)\n", st.Read, len(pl.plan.Cells))
	} else if o.LoadReport && len(line.KeepRecords) > 0 {
		fmt.Fprintf(log, "loaded      %d in-force rows: %d left out by keep_records, %d accepted, %d rejected\n", st.Read, st.LeftOut, st.Accepted, st.Rejected)
	} else if o.LoadReport {
		fmt.Fprintf(log, "loaded      %d in-force rows: %d accepted, %d rejected\n", st.Read, st.Accepted, st.Rejected)
	}
	if o.LoadReport && st.Filtered > 0 {
		fmt.Fprintf(log, "scope       %d in-force rows out of the run's scope: not projected, not rejected\n", st.Filtered)
	}
	if pl.heldTooLarge { // its records are read again for each projection
		fmt.Fprintln(log, heldNote(line.Name))
	}
	if st.Rejected > 0 {
		fmt.Fprintln(log, rejectedNote(st.Rejected, dir))
	}
	if logNotes {
		for _, n := range pl.resBasis.RecordNotes() {
			fmt.Fprintf(log, "us_stat     %s: %s\n", line.Name, n)
		}
		pl.recordNotesLogged = true
	}
	midTerm := mid.warning(line.Name)
	if midTerm != "" && !pl.midTermWarned { // once per line, not per scenario
		fmt.Fprintln(log, midTerm)
		pl.midTermWarned = true
	}
	changeNote := faceChangeNote(line.Name, sh.nfBasis[line.Name], faceChanges())
	if changeNote != "" && !pl.faceChangeNoted { // once per line, not per scenario
		fmt.Fprintln(log, changeNote)
		pl.faceChangeNoted = true
	}
	pl.printResultWarnings(log, res)
	if report != nil {
		info.face = map[string]float64{projection.TotalGroup: report.total.face}
		for g, t := range report.byGroup {
			info.face[g] = t.face
		}
	}
	if report != nil {
		report.stats, report.keep, report.ignored = st, keepTally(), ignored()
	}
	if sh.anchorsLine(line.Name) {
		factors, err := anchorReserves(&res, pl.ledger, pl.resBasis.AnchorMissingUnscaled, pl.factors)
		if err != nil {
			return nil, err
		}
		if pl.factors == nil {
			pl.factors = factors
			fmt.Fprintf(log, "anchored    reserves to the ledger, factor by group: %s\n", factorList(factors))
		} else if base != nil {
			fmt.Fprintf(log, "anchored    reserves with the base run's factors: %s\n", factorList(factors))
		}
		info.anchored, info.factors = true, factors
	}
	lr := &lineResult{res: res, info: info, report: report, grouped: !o.Seriatim, inforceSHA: pl.inforceSHA,
		readWarnings: readWarnings, midTermWarning: midTerm, faceChangeNote: changeNote, absent: absent()}
	sh.inputs.noteAbsent(absentOf(line.Name, "in-force file", line.Inforce, lr.absent)...)
	if o.keepStreamed && dir != "" {
		if err := lr.keepStreamed(dir, pl.streamedFiles(o)); err != nil {
			return nil, err
		}
	}
	return lr, nil
}

// groupRecords groups a line's records (projection.Engine.Group), leaving
// those whose monthly detail is wanted on their own. With an output folder,
// it writes which model point each record went into to
// model_point_groups.csv; done, called once the run has read every record,
// closes it, keeps it only when some records were merged, and logs the
// grouping.
// With a capture (heldrecords.go), the model points grouping serves and
// the pairs it reports are held for the line's next projection.
func groupRecords(engine *projection.Engine, src projection.Source, detail, dir string, log io.Writer, capt *capture) (projection.Source, closer, error) {
	gf, err := newGroupsFile(dir)
	if err != nil {
		return nil, closer{}, err
	}
	onRecord := gf.onRecord
	if capt != nil {
		onRecord = capt.onRecord(onRecord)
	}
	grouped, err := engine.Group(src, detailFilter(detail), onRecord)
	if err != nil {
		gf.f.Abort()
		return nil, closer{}, err
	}
	var out projection.Source = grouped
	if capt != nil {
		out = capt.groupedSource(grouped)
	}
	done := func() error {
		st := grouped.Stats()
		if capt != nil {
			capt.h.groupStats = st
		}
		return gf.finish(st, log)
	}
	return out, closer{done, gf.f.Abort}, nil
}

// replayGroups serves held's grouped model points and writes and logs the
// grouping as groupRecords did when they were read.
func replayGroups(held *heldRecords, dir string, log io.Writer) (projection.Source, closer, error) {
	gf, err := newGroupsFile(dir)
	if err != nil {
		return nil, closer{}, err
	}
	if gf.onRecord != nil {
		for _, p := range held.pairs {
			if err := gf.onRecord(p[0], p[1]); err != nil {
				gf.f.Abort()
				return nil, closer{}, err
			}
		}
	}
	done := func() error { return gf.finish(held.groupStats, log) }
	return &heldSource{mps: held.grouped}, closer{done, gf.f.Abort}, nil
}

// groupsFile is model_point_groups.csv being written: which model point
// each record went into. With no output folder it writes nothing
// (onRecord nil).
type groupsFile struct {
	path     string
	f        *outFile
	w        *csv.Writer
	onRecord func(record, modelPoint string) error
}

func newGroupsFile(dir string) (*groupsFile, error) {
	gf := &groupsFile{path: filepath.Join(dir, "model_point_groups.csv")}
	if dir != "" {
		var err error
		if gf.f, err = createOutput(gf.path); err != nil {
			return nil, err
		}
		gf.w = csv.NewWriter(gf.f)
		gf.w.Write([]string{"id", "model_point"})
		gf.onRecord = func(record, modelPoint string) error { return gf.w.Write([]string{record, modelPoint}) }
	}
	return gf, nil
}

// finish closes the file once every record is read, keeps it only when
// some records were merged, and logs the grouping.
func (gf *groupsFile) finish(st projection.GroupStats, log io.Writer) error {
	if gf.w != nil {
		if err := flushClose(gf.w, gf.f); err != nil {
			return err
		}
		if st.ModelPoints == st.Records {
			if err := os.Remove(gf.path); err != nil {
				return err
			}
		}
	}
	note := ""
	if st.GaveUp {
		note = "; mostly unique, so the rest were projected one by one"
	}
	fmt.Fprintf(log, "grouped     %d records into %d model points%s (-seriatim projects each record)\n", st.Records, st.ModelPoints, note)
	for _, warn := range st.Warnings {
		fmt.Fprintf(log, "warning     %s\n", warn)
	}
	return nil
}

func detailFilter(spec string) func(projection.ModelPoint) bool {
	spec = strings.TrimSpace(spec)
	switch spec {
	case "":
		return nil
	case "all":
		return func(projection.ModelPoint) bool { return true }
	}
	ids := map[string]bool{}
	for _, id := range strings.Split(spec, ",") {
		ids[strings.TrimSpace(id)] = true
	}
	return func(mp projection.ModelPoint) bool { return ids[mp.ID] }
}

// detailRecordCounts reads exactly the line's accepted records to bound
// monthly detail for a selection containing repeated policy IDs. Projection
// refusals can only reduce this upper bound. No records or flows are retained.
func (pl *preparedLine) detailRecordCounts(sh shared, want func(projection.ModelPoint) bool, rejectRows bool) (total, selected int, err error) {
	src, f, err := pl.openInforce(sh)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	if rejectRows {
		src.Reject = func(projection.Rejection) {}
	}
	for {
		mp, err := src.Next()
		if errors.Is(err, io.EOF) {
			return total, selected, nil
		}
		if err != nil {
			return 0, 0, err
		}
		total++
		if want(mp) {
			selected++
		}
	}
}

// lineErr is a line's error, prefixed by the line's name; a run stopped on
// a keyed table's missing block (projection.TableGapError) names the line
// as its product, after the policy, instead (EM_2a).
func lineErr(line string, err error) error {
	if g := projection.WithProduct(err, line); g != nil {
		return g
	}
	return fmt.Errorf("line %s: %w", line, err)
}

// lineScenarioErr is lineErr naming the scenario too.
func lineScenarioErr(line string, sc int, err error) error {
	if g := projection.WithProduct(err, line); g != nil {
		return g
	}
	return fmt.Errorf("line %s, scenario %d: %w", line, sc, err)
}
