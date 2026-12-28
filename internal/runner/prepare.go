package runner

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
)

// preparedLine is a line of business with its basis, engine and in-force
// layout loaded, ready to project (once, or once per scenario).
type preparedLine struct {
	// reportingKeys is shared cold metadata installed only by an opted-in Model.
	reportingKeys *reportingProjectionKeys
	refusalScope  *recordRefusalScope // only prepared by a statutory Model

	line   projection.Line
	basis  *assumptions.Basis
	engine *projection.Engine
	layout *projection.InforceLayout
	// resBasis is the line's reserve basis, or nil.
	resBasis *reserves.Basis
	ledger   *Ledger // the line's ledger, or nil
	// factors are the anchoring factors by group once worked out (on the
	// first projection, or given from a base run), applied to every later
	// projection of the line; nil until then.
	factors map[string]float64
	// fin is the statements' config for the scenario being projected in a
	// multi-scenario run (its asset portfolio on that scenario), or nil for
	// the run's.
	fin *financials.Config
	// scenario is the scenario being projected, for the statements
	// workbook's header: the run's one scenario in a single run, the
	// scenario in a multi-scenario run, 0 for a line projected once for
	// every scenario.
	scenario int
	// A new business line's plan, its new issues on the projection's months
	// and the plan's warnings (newbusiness.go); nil for an in-force line.
	plan      *Plan
	newIssues []projection.ModelPoint
	planWarns []string
	// planAbsent are the columns the parent's format names that its
	// in-force file lacks, as the plan's inherited values read them.
	planAbsent []absentRecord
	// unmapped warns of rules on a built-in characteristic the layout
	// does not map (unmappedWarnings).
	unmapped []string
	// nier is the earned rate path a line crediting the earned rate on NIER
	// financials is given (its line's NIER, set in prepareLine), nil
	// otherwise: in the line's LCF key (lcfKey.Earned).
	nier []float64
	// inforceSHA is the in-force file's SHA-256 (hex), taken the first time
	// openInforce's reader reaches its end; "" until then (inforceHash).
	inforceSHA string
	// keepTally is what the line's keep_records did with its rows, taken
	// when a projection has read the file; nil until then (rowsUsed) and
	// for a line without rules.
	keepTally *projection.KeepTally
	// midTermWarned is set once the run log has warned of the line's index
	// strategies mid-term with no return to date (midterm.go).
	midTermWarned bool
	// faceChangeNoted is set once the run log has the line's note on
	// records whose change in the face is valued from issue (facechange.go).
	faceChangeNoted bool
	// totalLabelWarned is set once the run log has warned of a plan coded
	// as the total's label (projection.PlanCodeTotalWarning).
	totalLabelWarned bool
	// recordNotesLogged is set once the run log has the reserve method's
	// notes on the model points it valued (us_stat on a payout line: AG
	// IX), so a line projected again (scenarios, earned-rate passes) logs
	// them once.
	recordNotesLogged bool
	// mayRepeat is set when the run projects the line more than once
	// (several scenarios, an earned rate solve's passes): its records are
	// then held after the first read for the projections after it
	// (heldrecords.go). held are those records, nil until read;
	// heldTooLarge is set once they were found too large to hold.
	mayRepeat    bool
	heldTooLarge bool
	held         *heldRecords
}

// lineEngine loads a line's basis and sets up its engine with its reserve
// basis, the run's nonforfeiture basis, its treaties and, on NIER
// financials, its earned rate. It reads neither the line's layout nor its
// records (prepareLine).
func lineEngine(line projection.Line, sh shared) (*preparedLine, error) {
	basis, err := loadBasis(line, sh)
	if err != nil {
		return nil, err
	}
	engine, err := projection.NewEngine(basis, sh.settings.Config(&line))
	if err != nil {
		return nil, err
	}
	if sh.scenario > 0 { // a single run on the projection's one scenario
		if err := engine.SetScenario(sh.scenario); err != nil {
			return nil, err
		}
	}
	// pv_cash_flows at the line's own discount_rate, as loaded; us_stat with
	// the line's best-estimate mortality (ix_c_qualifying_table pricing)
	// and its own run-log tally.
	rb := sh.resBasis[line.Name].ForLine(basis.DiscountRate).ForLineAssumptions(basis)
	if rb != nil {
		engine.SetReserveBasis(rb)
	}
	if nf := sh.nfBasis[line.Name]; nf != nil {
		engine.SetNonforfeitureBasis(nf)
	}
	if ts := sh.treaties[line.Name]; ts != nil {
		if err := engine.SetTreaties(ts); err != nil {
			return nil, err
		}
	}
	var nier []float64
	if engine.ReadsEarnedRate() && !readsPool(basis, sh.finCfg) { // on NIER financials: the flat NIER (the pool's is solved over the run, earnedrate.go)
		if sh.finCfg == nil {
			return nil, errors.New("a product's crediting follows the portfolio's earned rate: choose financial statements with an asset portfolio or a fixed earned rate")
		}
		rates, err := sh.finCfg.ForLine(line.Name).EarnedRates(engine.Months()) // the line's own rate, nier_by_line
		if err != nil {
			return nil, fmt.Errorf("earned rates for crediting: %w", err)
		}
		if err := engine.SetEarnedPath(rates, nil); err != nil {
			return nil, err
		}
		nier = rates
	}
	return &preparedLine{line: line, basis: basis, engine: engine, resBasis: rb, scenario: sh.scenario, nier: nier}, nil
}

// prepareLine sets up a line's engine (lineEngine) and loads its in-force
// layout or sales plan.
func prepareLine(line projection.Line, sh shared) (*preparedLine, error) {
	pl, err := lineEngine(line, sh)
	if err != nil {
		return nil, err
	}
	basis, engine := pl.basis, pl.engine
	layout, plan, err := lineLayout(line, basis, sh.inheritOf(line))
	if err != nil {
		return nil, err
	}
	sh.recordRecords(line, layout, plan)
	if err := checkTreatyFields(sh.treaties[line.Name], layout); err != nil {
		return nil, err
	}
	if err := checkAttributes(basis, sh.treaties[line.Name], layout); err != nil {
		return nil, err
	}
	pl.layout, pl.ledger = layout, sh.ledgers[line.Name]
	pl.unmapped = unmappedWarnings(line.Name, basis, sh.treaties[line.Name], layout)
	if nf := sh.nfBasis[line.Name]; nf != nil && !nf.IncludesFaceGrowth() && faceSchedule(basis) {
		pl.unmapped = append(pl.unmapped, "include_face_growth: false now excludes face growth only: the face schedule by policy year (death_benefit.face_by_policy_year) is contractual and is always valued")
	}
	if plan != nil {
		engine.SetAllowFutureIssue(true)
		pl.plan = plan
		issues, warns, err := pl.plan.schedule(engine.PeriodStarts())
		if err != nil {
			return nil, err
		}
		pl.newIssues, pl.planWarns = pl.plan.modelPoints(issues, engine.PeriodStarts()), append(warns, plan.Notes...)
		pl.planAbsent = absentOf(line.Name, "in-force file of "+line.NewSalesOf+" (its new sales take what they do not give from it)", plan.Inherited, plan.InheritedAbsent)
		sh.inputs.noteAbsent(pl.planAbsent...)
	}
	return pl, nil
}

// faceSchedule reports whether any of a basis' death benefit patterns is a
// face schedule by policy year.
func faceSchedule(b *assumptions.Basis) bool {
	for _, db := range b.DeathBenefit.Values() {
		if db != nil && db.FaceByPolicyYear != nil {
			return true
		}
	}
	return false
}

// NoMortalityTable is the shipped table of q = 0 (tables/), the GUI's
// default for a new product: a line on it projects no deaths, which is
// usually a mistake outside FDA-style tests, so the run log says so.
const NoMortalityTable = "no_mortality.csv"

// noMortality reports whether a basis' mortality table is the
// no-mortality table for some policy.
func noMortality(b *assumptions.Basis) bool {
	for _, t := range b.MortalityTable.Values() {
		if t != nil && filepath.Base(t.Name) == NoMortalityTable {
			return true
		}
	}
	return false
}

// openInforce opens the line's in-force file for reading, each record
// checked against the line's product, basis, valuation date and treaties.
// The caller closes the file.
func (pl *preparedLine) openInforce(sh shared) (*projection.InforceReader, *os.File, error) {
	line := pl.line
	if inforceOpened != nil {
		inforceOpened(line.Name)
	}
	f, err := yamlx.Open(line.Inforce)
	if err != nil {
		return nil, nil, err
	}
	var in io.Reader = f
	if pl.inforceSHA == "" {
		in = &hashingReader{r: f, h: sha256.New(), done: func(sum string) {
			pl.inforceSHA = sum
			sh.lineIn(line.Name).addHashed("inforce", line.Inforce, sum) // the hash run_inputs.csv records
		}}
	}
	src, err := pl.inforceReader(in, sh)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return src, f, nil
}

// inforceReader reads the line's in-force records from in, each checked
// against the line's product, basis, valuation date and treaties: the
// reader Run projects from and Check reads the header with.
func (pl *preparedLine) inforceReader(in io.Reader, sh shared) (*projection.InforceReader, error) {
	line := pl.line
	src, err := projection.NewInforceReader(bufio.NewReaderSize(in, 1<<20), pl.layout)
	if err == nil {
		src.SetBasis(pl.basis) // a record naming what the basis lacks is a row error (rejectable); first, for the fields it gives
		err = src.SetProduct(line.Product)
		if err == nil {
			err = src.SetAllowDuplicateIDs(line.AllowDuplicateIDs)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", line.Inforce, err)
	}
	if err := src.SetKeep(line.Name, line.KeepRecords); err != nil { // the rows the line uses; each rule's field is in the layout
		return nil, err
	}
	src.SetValuationDate(sh.settings.ValuationDate) // in force on or before it: the account value and blank premium checks
	src.SetTreaties(pl.engine.Treaties())
	if b := pl.readerBlock(sh); b != "" {
		src.SetBlock(line.Name, b)
	}
	if pl.ignoresSG(sh) {
		src.IgnoreSecondaryGuaranteeFields()
	}
	if pl.ignoresPLT(sh) {
		src.IgnorePostLevelTermAge()
	}
	if err := pl.setFundByDepositYear(src); err != nil {
		return nil, err
	}
	return src, nil
}

// readerBlock is the block the reader checks the line's records' block
// column against, or "" for none. With no declared structure and no deal
// with assets, structure is the invisible default and no check can fail
// (D7): a block column is then an ordinary attribute, whatever its values.
func (pl *preparedLine) readerBlock(sh shared) string {
	if sh.structure != nil && hasStructureChecks(&sh.settings, dealsWithAssets(sh.settings.Lines, sh.structureTreaties())) {
		if b := sh.structure.BlockOf(pl.line.Name); b != nil {
			return b.Name
		}
	}
	return ""
}

// ignoresSG reports whether the reader blanks the records' secondary
// guarantee fields: a guarantees-off sensitivity, whose basis does not
// read the guarantees' state the base's extract carries.
func (pl *preparedLine) ignoresSG(sh shared) bool {
	return sh.sensitivity != "" && projection.ProductTakes(pl.line.Product, projection.SecondaryGuaranteeFields[0]) && !hasSecondaryGuarantees(pl.basis)
}

// ignoresPLT reports whether the reader blanks the records' post-level
// term to age: a sensitivity with post-level term switched off, whose
// policies end with their level term, as a policy without the age does.
func (pl *preparedLine) ignoresPLT(sh shared) bool {
	return sh.sensitivity != "" && projection.ProductTakes(pl.line.Product, "plt_to_age") && pl.basis.PostLevelTerm == nil
}

// hashingReader hashes the bytes read through it and, when its reader
// returns io.EOF, passes the hex sum to done: the in-force file's hash for
// the run log, taken on the read the projection makes anyway.
type hashingReader struct {
	r    io.Reader
	h    hash.Hash
	done func(sum string)
}

func (hr *hashingReader) Read(p []byte) (int, error) {
	n, err := hr.r.Read(p)
	hr.h.Write(p[:n])
	if err == io.EOF && hr.done != nil {
		hr.done(hex.EncodeToString(hr.h.Sum(nil)))
		hr.done = nil
	}
	return n, err
}

// inforceHash is the line's in-force file's SHA-256 (hex): the one taken
// as the file was read (openInforce), else, for a header written before
// any read (a line read once per scenario), the file read for it now; ""
// when it cannot be read.
func (pl *preparedLine) inforceHash() string {
	if pl.inforceSHA != "" {
		return pl.inforceSHA
	}
	f, err := yamlx.Open(pl.line.Inforce)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	pl.inforceSHA = hex.EncodeToString(h.Sum(nil))
	return pl.inforceSHA
}

// hasSecondaryGuarantees reports whether a basis' universal life block (UL's
// or IUL's) has secondary guarantees.
func hasSecondaryGuarantees(b *assumptions.Basis) bool {
	return b.UniversalLife != nil && len(b.UniversalLife.SecondaryGuarantees) > 0 ||
		b.IndexedUniversalLife != nil && b.IndexedUniversalLife.UL != nil && len(b.IndexedUniversalLife.UL.SecondaryGuarantees) > 0
}

// checkRecords reads the line's in-force file through openInforce without
// projecting it: an error lists every bad record.
func (pl *preparedLine) checkRecords(sh shared) error {
	src, f, err := pl.openInforce(sh)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		if _, err := src.Next(); err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("%s: %w", pl.line.Inforce, err)
		}
	}
}

// observeBlocks passes every record of the line's in-force file to the
// reserve method's block test (reserves.Basis.ObserveBlock), then tests the
// blocks (FinishBlocks). A row the reader refuses is left out here; the
// projection reports or rejects it.
func (pl *preparedLine) observeBlocks(sh shared) error {
	src, f, err := pl.openInforce(sh)
	if err != nil {
		return err
	}
	defer f.Close()
	src.Reject = func(projection.Rejection) {}
	for {
		mp, err := src.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			break // the projection reads the file again and reports it
		}
		pl.resBasis.ObserveBlock(&mp)
	}
	pl.resBasis.FinishBlocks()
	return nil
}

// countRows counts the records of an in-force file: its non-blank lines
// after the layout's skipped rows and header (0 when it cannot be read; the
// reader reports that).
func countRows(path, layout string) int {
	l, err := projection.LoadInforceLayout(layout)
	if err != nil {
		return 0
	}
	f, err := yamlx.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	skip := l.SkipRows
	if l.Header {
		skip++
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	n := 0
	for i := 0; sc.Scan(); i++ {
		if i >= skip && len(bytes.TrimSpace(sc.Bytes())) > 0 {
			n++
		}
	}
	return n
}
