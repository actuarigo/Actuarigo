package runner

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
	"github.com/actuarigo/actuarigo/scenarios"
)

// reportingProjectionKeys is cold, immutable model metadata shared by its
// prepared lines. Ordinary runs leave it nil; it is never copied in Options.
type reportingProjectionKeys struct {
	block string
}

// lcfKey is what a line's projected result (lineResult) is a function of:
// the key the LCF store (lcfstore.go) files a result under.
//
// Workers are not in it: a line's results are the same for any worker
// count (Engine.Run merges batches in sequence order). The batch size is:
// it fixes the order policies are summed in.
type lcfKey struct {
	Engine, Revision string // the binary (buildIdentity)
	Line, Product    string
	// Inforce and Layout are the SHA-256s of the in-force file and its
	// layout; a new business line's plan (and its cells file) instead of
	// the in-force file.
	Inforce, Layout string
	Plan, Cells     string
	// Basis is the SHA-256 of the liability basis's files (the file, the
	// files it extends, each by its bytes, in
	// the basis's order: the same in any checkout, where the merged
	// chain's hash holds the resolved, absolute paths), BasisInputs every
	// other file it reads (tables, scenario files), by key, in the basis's
	// order.
	Basis       string
	BasisInputs []lcfFile
	// Reserve is the line's reserve (reserveKey: us_stat's settings file's
	// SHA-256, another method's settings hashed; "" for none);
	// Nonforfeiture and Reinsurance are the line's bases' SHA-256s as
	// aggregate_summary.csv echoes them ("" for none); Ledger the ledger's,
	// when the line anchors its reserves to it.
	Reserve, Nonforfeiture, Reinsurance, Ledger string
	// Inputs are the other files the line's result reads (VB01_11a): what
	// run_inputs.csv records for the line (recordFiles, lineFiles: the
	// nonforfeiture basis's tables, each treaty file joined or extended and
	// its rate tables, the ledger, a sales plan's files) that no item above
	// holds already, by role, in that order; never the path.
	Inputs []lcfFile
	// The projection settings that reach a line.
	ValuationDate  string
	HorizonYears   int
	CashFlowTiming float64
	// Interest and Index are the scenario files the line projects on
	// (the basis's, else the projection's): layout and data SHA-256s; ""
	// for a line reading none (Engine.UsesScenarios,
	// UsesIndexScenarios). Scenario is the scenario number, 0 for a line
	// reading no scenario (readsScenarios): its result is the same in each.
	Interest, Index string
	Scenario        int
	// The run options that change numbers. RejectRows changes the result:
	// on, the reader drops bad in-force rows and the projection check
	// drops refused records; off, the same input stops the run.
	Batch             int
	Seriatim          bool
	RejectRows        bool
	AllowDuplicateIDs bool
	KeepRecords       []string
	PolicySummary     bool
	// Overlay is the liability overlay the line is projected under: "none",
	// or the hash of the layers a sensitivity lays over the line's
	// assumptions (lineOverlay.Hash: the keys and values its all_lines
	// file applies to the line, and its own override's keys); the layers'
	// files are not in Basis. A sensitivity's own override file named as
	// the line's assumptions (lines:) extends the line's and is its basis,
	// in Basis.
	Overlay string
	// Earned is the hash of the earned rate path a line crediting an
	// earned rate is projected on: a line reading the asset pool's
	// (readsPool), the pass' net path then its gross path; a line on NIER
	// financials, its flat NIER path (preparedLine.nier); "" for any other
	// line.
	Earned string
	// Anchor is the hash of the anchoring factors the line is given
	// (preparedLine.factors: a base run's, or an earlier scenario's), ""
	// when the projection works them out itself: the same inputs anchored
	// with given factors project other reserves.
	Anchor string
	// Scope is the hash of the record filter the line is projected on
	// (Options.RecordFilterHash), "" for every record; Gross is set when
	// the line is projected without its treaties (Options.Gross). Each is
	// listed only when set, so a key without them is VB01_1c's.
	Scope string
	Gross bool
	// Year1 is set when the line's aggregates total the commissions of
	// policy year 1, the cash value at death and the death benefit in force
	// (Options.CommissionYear1); listed only when set.
	Year1 bool
	// ReserveOverride is the SHA-256 of a reserve basis the line is
	// projected on in place of its own (a run graph's formula_reserve,
	// LineRun.ReserveBasis), "" for none; listed only when set.
	ReserveOverride string
	// Block is the line's block and the structure that places it (VB01_11a):
	// the in-force reader keeps only the rows of the line's block
	// (InforceReader.SetBlock). Its name, quoted, then the SHA-256 of the
	// structure files (entities, blocks, segments) and every deal file with
	// assets (a derived block's name comes from them). Set, and listed,
	// only when the model declares structure or a deal has assets.
	Block string
	// Overrides are the allowances the line overrides on its treaties
	// (allowance_overrides), one per treaty file it names and treaty: the
	// file's place in the line's list, the treaty's name and the SHA-256
	// of the override's canonical text (projection.TreatyFile.OverrideText),
	// in that order; none under Options.Gross. Listed only when set.
	Overrides []string
	// Units is the reporting unit rule set the line's aggregates come out
	// by (Options.unitRules: its SHA-256 and the fiscal year end), "" for
	// none; listed only when set.
	Units string
}

// lcfFile is one input file in a key: its key in the basis and SHA-256.
type lcfFile struct{ Key, SHA256 string }

// lcfKeyFormat is the listing's first line: the key's format and version.
const lcfKeyFormat = "lcf 1"

// String is the key's canonical listing, one item a line, in a fixed
// order: the text Hash hashes. Two listings diffed explain a miss.
func (k lcfKey) String() string {
	var b strings.Builder
	item := func(name string, value any) { fmt.Fprintf(&b, "%s %v\n", name, value) }
	text := func(s string) string { return strconv.Quote(s) }
	or := func(s, none string) string {
		if s == "" {
			return none
		}
		return s
	}
	b.WriteString(lcfKeyFormat + "\n")
	item("engine", text(k.Engine))
	item("revision", text(k.Revision))
	item("line", text(k.Line))
	item("product", text(k.Product))
	if k.AllowDuplicateIDs {
		item("allow_duplicate_ids", "true")
	}
	item("inforce", or(k.Inforce, "none"))
	item("layout", or(k.Layout, "none"))
	item("plan", or(k.Plan, "none"))
	item("cells", or(k.Cells, "none"))
	item("basis", or(k.Basis, "none"))
	for _, f := range k.BasisInputs {
		item("basis_input", text(f.Key)+" "+f.SHA256)
	}
	item("reserve", or(k.Reserve, "none"))
	item("nonforfeiture", or(k.Nonforfeiture, "none"))
	item("reinsurance", or(k.Reinsurance, "none"))
	item("ledger", or(k.Ledger, "none"))
	for _, f := range k.Inputs {
		item("input", text(f.Key)+" "+f.SHA256)
	}
	item("valuation_date", k.ValuationDate)
	item("horizon_years", k.HorizonYears)
	item("cash_flow_timing", strconv.FormatFloat(k.CashFlowTiming, 'g', -1, 64))
	item("interest_scenarios", or(k.Interest, "none"))
	item("index_scenarios", or(k.Index, "none"))
	item("scenario", k.Scenario)
	item("batch", k.Batch)
	item("seriatim", k.Seriatim)
	item("reject_rows", k.RejectRows)
	if len(k.KeepRecords) == 0 {
		item("keep_records", "none")
	}
	for _, r := range k.KeepRecords {
		item("keep_records", text(r))
	}
	item("policy_summary", k.PolicySummary)
	item("overlay", or(k.Overlay, "none"))
	item("earned_path", or(k.Earned, "none"))
	item("anchor_factors", or(k.Anchor, "none"))
	if k.Scope != "" {
		item("scope", k.Scope)
	}
	if k.Gross {
		item("reinsurance_run", "gross")
	}
	if k.Year1 {
		item("commission_year1", "true")
	}
	if k.ReserveOverride != "" {
		item("reserve_override", k.ReserveOverride)
	}
	if k.Block != "" {
		item("block", k.Block)
	}
	for _, ov := range k.Overrides {
		item("allowance_override", ov)
	}
	if k.Units != "" {
		item("unit_rules", k.Units)
	}
	return b.String()
}

// Hash is the SHA-256 (lowercase hex) of the key's listing, spelled as the
// store spells a hash (VB01_1b).
func (k lcfKey) Hash() store.Hash {
	sum := sha256.Sum256([]byte(k.String()))
	return store.Hash(hex.EncodeToString(sum[:]))
}

// lcfKey is the key of the line's result projected now under o: on the
// engine's scenario, under the liability overlay overlay ("none", or
// lineOverlayHash's), on the earned rate path earned (nil for a line not
// reading the pool's), with the anchoring factors the line holds. It
// hashes the basis's files, and the in-force file when no projection has
// read it yet, with sum (nil: fileSHA256; the store's sum reuses a hash
// while the file's size and modification time are unchanged).
func (pl *preparedLine) lcfKey(o Options, sh shared, overlay string, earned []float64, sum func(path string) (string, error)) (lcfKey, error) {
	if sum == nil {
		sum = fileSHA256
	}
	fileSHA256 := sum
	version, revision := buildIdentity()
	set := sh.settings
	k := lcfKey{Engine: version, Revision: revision, Line: pl.line.Name, Product: string(pl.line.Product), AllowDuplicateIDs: pl.line.AllowDuplicateIDs,
		Layout:        pl.layout.SourceSHA256,
		ValuationDate: set.ValuationDate.Format(yamlx.DateLayout), HorizonYears: set.HorizonYears, CashFlowTiming: set.CashFlowTiming,
		Scenario: pl.engine.Scenario(), Batch: o.Batch, Seriatim: o.Seriatim, RejectRows: o.RejectRows, PolicySummary: o.PolicySummary, Overlay: overlay}
	if k.Batch <= 0 {
		k.Batch = projection.DefaultBatchSize
	}
	if o.RecordFilter != nil {
		k.Scope = o.RecordFilterHash
	}
	if o.Gross {
		k.Gross = true
	}
	k.Year1 = o.CommissionYear1
	if pl.plan != nil {
		k.Plan = pl.plan.SHA256
		if pl.plan.CellsFile != "" {
			sha, err := fileSHA256(pl.plan.CellsFile)
			if err != nil {
				return k, err
			}
			k.Cells = sha
		}
	} else {
		if pl.inforceSHA == "" {
			sha, err := fileSHA256(pl.line.Inforce)
			if err != nil {
				return k, err
			}
			pl.inforceSHA = sha
		}
		k.Inforce = pl.inforceSHA
	}
	files := pl.basis.SourceFiles
	if len(files) == 0 {
		files = []string{pl.basis.SourceFile}
	}
	if ov, ok := sh.overlays[pl.line.Name]; ok && len(ov.layers) <= len(files) {
		files = files[len(ov.layers):] // the layers come first (yamlx); they are in the overlay's hash
	}
	bh := sha256.New()
	for _, f := range files {
		sha, err := fileSHA256(f)
		if err != nil {
			return k, err
		}
		fmt.Fprintf(bh, "%s\n", sha)
	}
	k.Basis = hex.EncodeToString(bh.Sum(nil))
	for _, f := range pl.basis.InputFiles {
		sha, err := fileSHA256(f.Path)
		if err != nil {
			return k, err
		}
		k.BasisInputs = append(k.BasisInputs, lcfFile{Key: f.Key, SHA256: sha})
	}
	lb := sh.labelsFor(pl.line.Name)
	k.Reserve, k.Nonforfeiture, k.Reinsurance = reserveKey(sh.resBasis[pl.line.Name]), lb.nonforfSHA, lb.reinsuranceSHA
	if o.Gross {
		k.Reinsurance = "" // projected without its treaties
	}
	if pl.ledger != nil && sh.anchorsLine(pl.line.Name) {
		sha, err := fileSHA256(pl.ledger.Path)
		if err != nil {
			return k, err
		}
		k.Ledger = sha
	}
	if err := k.addInputs(pl, o, sh, fileSHA256); err != nil {
		return k, err
	}
	reportingBlock := ""
	if pl.reportingKeys != nil {
		reportingBlock = pl.reportingKeys.block
	}
	if err := k.addBlock(pl, sh, fileSHA256, reportingBlock); err != nil {
		return k, err
	}
	if !o.Gross {
		for i, f := range pl.line.Reinsurance {
			names := make([]string, 0, len(f.OverrideText))
			for n := range f.OverrideText {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				sum := sha256.Sum256([]byte(f.OverrideText[n]))
				k.Overrides = append(k.Overrides, fmt.Sprintf("%d %s %s", i, strconv.Quote(n), hex.EncodeToString(sum[:])))
			}
		}
	}
	if u := o.unitRules; u != nil {
		k.Units = fmt.Sprintf("%s %v", u.SHA256, o.unitYearEnd)
	}
	if r, _ := pl.basis.InterestScenarios(); r != nil && pl.engine.UsesScenarios() {
		k.Interest = r.LayoutSHA256 + " " + r.DataSHA256
	} else if r := set.InterestRates; r != nil && pl.engine.UsesScenarios() {
		k.Interest = r.LayoutSHA256 + " " + r.DataSHA256
	}
	if l, _ := pl.basis.IndexScenarios(); l != nil && pl.engine.UsesIndexScenarios() {
		k.Index = indexKey(l)
	} else if l := set.IndexLevels; l != nil && pl.engine.UsesIndexScenarios() {
		k.Index = indexKey(l)
	}
	if !readsScenarios(pl) {
		k.Scenario = 0 // the same result in every scenario (VB01_1c lists the scenario only for a line reading one)
	}
	for _, r := range pl.line.KeepRecords {
		k.KeepRecords = append(k.KeepRecords, r.String())
	}
	if earned == nil {
		earned = pl.nier
	}
	if earned != nil {
		h := sha256.New()
		var b [8]byte
		for _, x := range earned {
			binary.LittleEndian.PutUint64(b[:], math.Float64bits(x))
			h.Write(b[:])
		}
		k.Earned = hex.EncodeToString(h.Sum(nil))
	}
	if pl.factors != nil {
		groups := make([]string, 0, len(pl.factors))
		for g := range pl.factors {
			groups = append(groups, g)
		}
		sort.Strings(groups)
		h := sha256.New()
		var b [8]byte
		for _, g := range groups {
			fmt.Fprintf(h, "%q ", g)
			binary.LittleEndian.PutUint64(b[:], math.Float64bits(pl.factors[g]))
			h.Write(b[:])
		}
		k.Anchor = hex.EncodeToString(h.Sum(nil))
	}
	return k, nil
}

// reserveKey is a line's reserve in its key: us_stat's legacy settings
// file's SHA-256 (the file it reads, as aggregate_summary.csv echoes it);
// another method's keys, hashed (it reads no file); "" for none.
func reserveKey(rb *reserves.Basis) string {
	switch {
	case rb == nil:
		return ""
	case rb.SourceSHA256 != "":
		return rb.SourceSHA256
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("reserve_method %s\nreserve_anchor %t\nreserve_anchor_missing_groups unscaled %t\n", rb.Method, rb.Anchor, rb.AnchorMissingUnscaled)))
	return hex.EncodeToString(h[:])
}

// addInputs adds the files the line's result reads that no item of k
// holds (Inputs): its records' files (recordFiles) and the files load read
// for it (lineFiles), less the treaties' under Options.Gross. A file whose
// hash an item of its own holds (the reserve basis, the layout) is not
// listed again. Every other file is, once a path: what reads it is its
// place in the list, so two files that hold the same bytes, or swap them,
// are told apart.
func (k *lcfKey) addInputs(pl *preparedLine, o Options, sh shared, sum func(string) (string, error)) error {
	have := map[string]bool{}
	for _, h := range []string{k.Inforce, k.Layout, k.Plan, k.Cells, k.Reserve, k.Nonforfeiture, k.Reinsurance, k.Ledger} {
		if h != "" {
			have[h] = true
		}
	}
	listed := map[string]bool{} // by path
	files := sh.lineFiles(pl.line.Name)
	if pl.layout != nil {
		files = append(recordFiles(pl.line, pl.layout, pl.plan), files...)
	}
	for _, f := range files {
		path := strings.TrimSpace(f.path)
		if path == "" || path == "none" || layout.Builtin(path) || f.treaty && o.Gross {
			continue
		}
		sha := f.sha
		if sha == "" {
			var err error
			if sha, err = sum(path); err != nil {
				return err
			}
		}
		if have[sha] || listed[path] {
			continue
		}
		listed[path] = true
		k.Inputs = append(k.Inputs, lcfFile{Key: f.role, SHA256: sha})
	}
	return nil
}

// addBlock sets k.Block when the model declares structure or a deal has
// assets (hasStructureChecks); otherwise structure is the invisible default
// and the key is as without it.
func (k *lcfKey) addBlock(pl *preparedLine, sh shared, sum func(string) (string, error), reportingKey string) error {
	deals := dealsWithAssets(sh.settings.Lines, sh.structureTreaties())
	if sh.structure == nil || !hasStructureChecks(&sh.settings, deals) {
		return nil
	}
	name := "none"
	if b := sh.structure.BlockOf(pl.line.Name); b != nil {
		name = strconv.Quote(b.Name)
	}
	if reportingKey != "" {
		k.Block = name + " " + reportingKey
		return nil
	}
	var files []string
	if st := sh.settings.Structure; st != nil {
		files = append(files, st.Files...)
	}
	for _, d := range deals {
		files = append(files, d.file)
	}
	h := sha256.New()
	for _, f := range files {
		sha, err := sum(f)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\n", sha)
	}
	k.Block = name + " " + hex.EncodeToString(h.Sum(nil))
	return nil
}

// lineOverlayHash is the liability overlay a sensitivity lays over the
// line (lineOverlay.Hash), or "none".
func lineOverlayHash(sh shared, line string) (string, error) {
	ov, ok := sh.overlays[line]
	if !ok {
		return "none", nil
	}
	return ov.Hash()
}

// reportingStructureKey preserves resolved topology and provenance while leaving
// segment cash to the solve/snapshot dependency keys. It runs once per reporting
// model load; no per-line YAML read, map copy or serialization is needed.
func reportingStructureKey(st *projection.Structure) (string, error) {
	if st == nil {
		return "", nil
	}
	cp := *st
	cp.Files = nil // source bytes include asset-only cash; resolved topology follows
	cp.Blocks = append([]projection.Block(nil), st.Blocks...)
	for i := range cp.Blocks {
		cp.Blocks[i].LinesFrom = "" // input paths are provenance labels, not projection inputs
	}
	cp.Segments = append([]projection.Segment(nil), st.Segments...)
	for i := range cp.Segments {
		cp.Segments[i].OpeningCash = 0
	}
	body, err := json.Marshal(cp) // string map keys have deterministic ordering
	if err != nil {
		return "", fmt.Errorf("reporting projection structure key: %w", err)
	}
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:]), nil
}

// indexKey is an index scenario set in a line's key: its files' hashes,
// and for a valuation's flat index (scenarios.IndexLevels.Flat) its paths
// and that indices it does not have read flat.
func indexKey(l *scenarios.IndexLevels) string {
	k := l.LayoutSHA256 + " " + l.DataSHA256
	if l.Flat {
		k += fmt.Sprintf(" flat %d", len(l.Scenarios))
	}
	return k
}
