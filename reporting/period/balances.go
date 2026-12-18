package period

// Balances and history (VB01_7b; handoff 01 §4): the period chain carries
// the regimes' balances from one close to the next opening, and builds the
// history some regimes replay from the signed periods' actuals.
//
//   - balances.csv (basis, entity, block, unit, name, kind, value, ref,
//     node), sorted by basis, entity, block, unit, name: written at
//     sign-off from the run's balances writes, never edited after.
//   - The balances step kind's runtime (compile.BalancesRuntime): a read is
//     keyed on the prior's SIGNED hash (or the opening import's) and the
//     names, so a restatement of the prior changes exactly the opening; a
//     balance the prior does not have is a requirement unless the plan says
//     opening: zero_if_absent.
//   - A period with no prior, or the first of a newly turned-on basis, opens
//     from an opening balances import: a balances.csv given at New (or
//     SetOpening), stored by hash (inputs.csv role opening_balances).
//   - History: the signed periods' actuals.csv laid end to end.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The files of balances and history.
const (
	BalancesFile = "balances.csv"
	ActualsFile  = "actuals.csv" // the close's actuals file, kept by New and Refresh (writeActuals)
	// balancesRun is a run's closing rows in an open period, renamed to
	// balances.csv at sign-off.
	balancesRun = "balances.run.csv"
	// RoleOpening is the opening balances import's role in inputs.csv.
	RoleOpening = "opening_balances"
)

// BalancesHeader is balances.csv's header.
var BalancesHeader = []string{"basis", "entity", "block", "unit", "name", "kind", "value", "ref", "node"}

// The kinds of a balance.
var balanceKinds = []string{"amount", "rate", "curve", "count"}

// ReadBalances reads a balances.csv (a signed period's, or an opening
// import): the header, every value finite, a curve's ref a blob hash and
// no other row's, no owner and name twice.
func ReadBalances(path string) ([]compile.BalanceRow, error) {
	fh, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	return readBalances(fh, path)
}

func readBalances(r io.Reader, name string) ([]compile.BalanceRow, error) {
	cr := yamlx.NewCSVReader(r)
	cr.Comment = '#'        // a basis's notice (balancesBytes)
	cr.FieldsPerRecord = -1 // a row's width is checked here, with the header's
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if len(rows) == 0 || !slices.Equal(rows[0], BalancesHeader) {
		return nil, fmt.Errorf("%s: the header is not %s", name, strings.Join(BalancesHeader, ","))
	}
	var out []compile.BalanceRow
	seen := map[string]int{}
	for i, r := range rows[1:] {
		at := fmt.Sprintf("%s row %d", name, i+2)
		if len(r) != len(BalancesHeader) {
			return nil, fmt.Errorf("%s: %d columns, the header has %d", at, len(r), len(BalancesHeader))
		}
		b := compile.BalanceRow{Basis: r[0], Entity: r[1], Block: r[2], Unit: r[3], Name: r[4], Kind: r[5], Ref: r[7], Node: r[8]}
		switch {
		case b.Basis == "":
			return nil, fmt.Errorf("%s: basis is blank", at)
		case b.Name == "":
			return nil, fmt.Errorf("%s: name is blank", at)
		case !slices.Contains(balanceKinds, b.Kind):
			return nil, fmt.Errorf("%s: kind %q is not one of %s", at, b.Kind, strings.Join(balanceKinds, ", "))
		case b.Kind == "curve" && !blobHash(b.Ref):
			return nil, fmt.Errorf("%s: a curve's ref is the blob hash of its curve file", at)
		case b.Kind != "curve" && b.Ref != "":
			return nil, fmt.Errorf("%s: ref is for a curve only", at)
		}
		if b.Value, err = yamlx.ParseFinite(r[6]); err != nil {
			return nil, fmt.Errorf("%s: value %q is not a %s", at, r[6], yamlx.Number(err))
		}
		k := balanceKey(b)
		if j, ok := seen[k]; ok {
			return nil, fmt.Errorf("%s: %s is row %d's too", at, describeRow(b), j)
		}
		seen[k] = i + 2
		out = append(out, b)
	}
	return out, nil
}

// blobHash reports whether s is a blob hash: SHA-256, lowercase hex.
func blobHash(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil && strings.ToLower(s) == s
}

func balanceKey(b compile.BalanceRow) string {
	return strings.Join([]string{b.Basis, b.Entity, b.Block, b.Unit, b.Name}, "\x00")
}

// describeRow names a balance: "tp of block trad in basis ebs".
func describeRow(b compile.BalanceRow) string {
	owner := ""
	switch {
	case b.Unit != "":
		owner = " of unit " + b.Unit
	case b.Block != "":
		owner = " of block " + b.Block
	case b.Entity != "":
		owner = " of entity " + b.Entity
	}
	return b.Name + owner + " in basis " + b.Basis
}

// sortBalances sorts rows by basis, entity, block, unit, name.
func sortBalances(rows []compile.BalanceRow) {
	sort.SliceStable(rows, func(i, j int) bool { return balanceKey(rows[i]) < balanceKey(rows[j]) })
}

// balancesBytes is balances.csv's text: the header and the rows sorted,
// each value in the shortest form that reads back to the same float.
func balancesBytes(rows []compile.BalanceRow) []byte {
	rows = slices.Clone(rows)
	sortBalances(rows)
	var b bytes.Buffer
	// A basis's notice (US4: the US stat basis's, P10), once each, first.
	var said []string
	for _, r := range rows {
		if line := r.Basis + ": " + r.Notice; r.Notice != "" && !slices.Contains(said, line) {
			said = append(said, line)
			b.WriteString("# " + line + "\n")
		}
	}
	b.WriteString(strings.Join(BalancesHeader, ",") + "\n")
	for _, r := range rows {
		fields := []string{r.Basis, r.Entity, r.Block, r.Unit, r.Name, r.Kind, strconv.FormatFloat(r.Value, 'g', -1, 64), r.Ref, r.Node}
		for i, f := range fields {
			fields[i] = csvField(f)
		}
		b.WriteString(strings.Join(fields, ",") + "\n")
	}
	return b.Bytes()
}

// closing are the rows a run's balances writes produced, and the
// requirements they raise (a balance written twice).
func closing(rep *rungraph.Report) (rows []compile.BalanceRow, open []string) {
	by := map[string]string{}
	for _, n := range rep.Nodes {
		out, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		r, ok := out.(*compile.Result)
		if !ok {
			continue
		}
		for _, b := range r.Balances {
			k := balanceKey(b)
			if was, dup := by[k]; dup {
				open = append(open, fmt.Sprintf("balances: %s is written twice (%s, %s)", describeRow(b), was, n.ID))
				continue
			}
			by[k] = n.ID
			rows = append(rows, b)
		}
	}
	sortBalances(rows)
	return rows, open
}

// opening is a period's opening: the prior's closing balances (its
// balances.csv as signed) and the opening import's rows, and the balances
// step kind's runtime over them (compile.BalancesRuntime).
type opening struct {
	key  string
	rows []compile.BalanceRow
	// why is the requirement when the opening cannot be read (the prior
	// not signed, changed since its sign-off, or the import overlapping it).
	why string
	// from names the opening for messages: "the 2026-06-30 close".
	from string
	// priorSigned is the prior's SIGNED hash, "" when it has none.
	priorSigned string
}

func hashParts(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		io.WriteString(h, p)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// readImport reads a period's opening balances import from the store, nil
// when it has none.
func (f *Folder) readImport(inputs []Input) ([]compile.BalanceRow, *Input, error) {
	for _, in := range inputs {
		if in.Role != RoleOpening {
			continue
		}
		r, err := f.st.Open(in.Hash)
		if err != nil {
			return nil, nil, fmt.Errorf("opening balances %s: %w", in.File, err)
		}
		rows, err := readBalances(r, in.File)
		r.Close()
		if err != nil {
			return nil, nil, err
		}
		return rows, &in, nil
	}
	return nil, nil, nil
}

// opening reads a period's opening: its prior's closing balances.csv on
// the close c (closeOf: the prior's current SIGNED, so a restated prior is
// read as restated; or its last signed close's blob; none: the opening's
// requirement, VB01_11e) and its opening import. A nil c is the prior's
// current close.
func (f *Folder) opening(meta *File, inputs []Input, c *priorClose) (*opening, error) {
	o := &opening{}
	parts := []string{"opening"}
	var froms []string
	prior := meta.Prior
	if !none(prior) {
		froms = append(froms, "the "+prior+" close")
		if c == nil {
			var err error
			if c, err = f.closeOf(prior, false); err != nil {
				return nil, err
			}
		}
		switch {
		case c.signed == "":
			o.why = c.why
		case c.dir != "":
			now, err := Hash(c.dir)
			if err != nil {
				return nil, err
			}
			if now != c.signed {
				o.why = fmt.Sprintf("the prior period %s has changed since its sign-off (its files hash to %s, its SIGNED says %s)", prior, now, c.signed)
				break
			}
			o.priorSigned = c.signed
			parts = append(parts, "prior", c.signed)
			path := filepath.Join(c.dir, BalancesFile)
			if _, err := os.Stat(path); err == nil {
				if o.rows, err = ReadBalances(path); err != nil {
					return nil, err
				}
			}
		default:
			// The last signed close: its balances.csv as signed.
			r, err := f.st.Open(c.balances)
			if err != nil {
				return nil, fmt.Errorf("the %s close's balances: %w", prior, err)
			}
			o.rows, err = readBalances(r, filepath.Join(f.signedDir(prior), BalancesFile))
			r.Close()
			if err != nil {
				return nil, err
			}
			o.priorSigned = c.signed
			parts = append(parts, "prior", c.signed)
		}
	}
	imp, in, err := f.readImport(inputs)
	if err != nil {
		return nil, err
	}
	if in != nil {
		froms = append(froms, "the opening import")
		parts = append(parts, "import", string(in.Hash))
		carried := map[string]bool{}
		for _, r := range o.rows {
			carried[r.Basis] = true
		}
		for _, r := range imp {
			if carried[r.Basis] && o.why == "" {
				o.why = fmt.Sprintf("the opening import has balances of basis %s, which the prior period %s carries: the prior's close is its opening; take %s out of the import", r.Basis, prior, r.Basis)
			}
		}
		o.rows = append(o.rows, imp...)
	}
	if len(froms) == 0 {
		froms = append(froms, "no prior and no opening import")
	}
	o.from = strings.Join(froms, " and ")
	o.key = hashParts(parts...)
	return o, nil
}

// memberOwner is the level and owner of a member (compile.MemberOwner, the
// one rule, VB01_13b) and the owner in words: "block=b" → block b.
func memberOwner(member string) (runner.Level, string, string) {
	level, owner := compile.MemberOwner(member)
	if owner == "" {
		return level, "", ""
	}
	kind, _, _ := strings.Cut(member, "=")
	return level, owner, kind + " " + owner
}

// matches reports whether a row is the member's: every row for "", the
// block's own rows (no unit) for a block, the entity's own for an entity,
// the unit's for a unit: the unit itself, or an IFRS 17 cohort by its
// label in words (compile.IFRS17CohortWords, "Whole life 2025 · Other")
// on a row of its block (or treaty) and entity.
func matches(b compile.BalanceRow, member string) bool {
	kind, owner, _ := strings.Cut(member, "=")
	switch kind {
	case "block":
		return b.Block == owner && b.Unit == ""
	case "entity":
		return b.Entity == owner && b.Block == "" && b.Unit == ""
	case "unit":
		return compile.IFRS17RowNames(b, owner)
	}
	return true
}

// rowScalar is a row as a scalar: owner and level from the row (the
// deepest of unit, block, entity; a unit at its block's level, else its
// entity's).
func rowScalar(b compile.BalanceRow) runner.Scalar {
	s := runner.Scalar{Name: b.Name, Value: b.Value, Level: runner.LevelEntity, Owner: b.Entity}
	switch {
	case b.Unit != "":
		s.Owner = b.Unit
		if b.Block != "" {
			s.Level = runner.LevelBlock
		}
	case b.Block != "":
		s.Level, s.Owner = runner.LevelBlock, b.Block
	}
	return s
}

// OpeningRows are the opening's rows (compile.OpeningRows), none when it
// cannot be read.
func (o *opening) OpeningRows() []compile.BalanceRow {
	if o.why != "" {
		return nil
	}
	return o.rows
}

// Read is a balances read's node (compile.BalancesRuntime): keyed on the
// opening and the names; its output the matching rows as scalars.
func (o *opening) Read(r compile.BalancesRead) (store.Hash, compile.RunFunc, string) {
	if o.why != "" {
		return "", nil, o.why
	}
	names := slices.Clone(r.Names)
	var decl []string
	for _, n := range names {
		if v := r.Opening[n]; v != "" {
			decl = append(decl, n+"="+v)
		}
	}
	key := store.Hash(hashParts("balances read", o.key, r.Basis, r.Member, strings.Join(names, ","), strings.Join(decl, ",")))
	var mine []compile.BalanceRow
	for _, b := range o.rows {
		if b.Basis == r.Basis && slices.Contains(names, b.Name) && matches(b, r.Member) {
			if unit, ok := strings.CutPrefix(r.Member, "unit="); ok {
				b.Unit = unit // a cohort named in words: its scalars the unit's
			}
			mine = append(mine, b)
		}
	}
	from := o.from
	return key, func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		out := &compile.Result{}
		var missing []string
		level, owner, ownerText := memberOwner(r.Member)
		for _, n := range names {
			found := false
			for _, b := range mine {
				if b.Name == n {
					out.Scalars = append(out.Scalars, rowScalar(b))
					found = true
					if b.Kind == "curve" && b.Ref != "" {
						if out.Refs == nil {
							out.Refs = map[string]string{}
						}
						out.Refs[n] = b.Ref
					}
				}
			}
			if found || r.Opening[n] == plan.OpeningAbsentIsNew {
				continue // absent is new: the compiler's node gives the unit its curve
			}
			if r.Opening[n] == plan.OpeningZeroIfAbsent {
				out.Scalars = append(out.Scalars, runner.Scalar{Name: n, Level: level, Owner: owner})
				out.Notes = append(out.Notes, fmt.Sprintf("opening %s is zero: %s has none (opening: %s)", strings.TrimSpace(n+" of "+ownerText), from, plan.OpeningZeroIfAbsent))
				continue
			}
			missing = append(missing, n)
		}
		if len(missing) > 0 {
			who := ""
			if ownerText != "" {
				who = " for " + ownerText
			}
			return &compile.Result{NotComputed: fmt.Sprintf("not computed: no opening %s%s in basis %s (%s): import opening balances", strings.Join(missing, ", "), who, r.Basis, from)}, nil
		}
		return out, nil
	}, ""
}

// Write is a balances write's node (compile.BalancesRuntime): the named
// scalars of the steps it writes, as rows (kind amount unless declared; a
// curve's ref the file its step gives under the name; the node each came
// from as provenance).
func (o *opening) Write(w compile.BalancesWrite) compile.RunFunc {
	return func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		src, why := w.Sources(in)
		if why != "" {
			return &compile.Result{NotComputed: why}, nil
		}
		out := &compile.Result{}
		seen := map[string]string{}
		found := map[string]bool{}
		for _, s := range src {
			sc := s.Scalar
			if !slices.Contains(w.Names, sc.Name) {
				continue
			}
			kind := w.Kinds[sc.Name]
			if kind == "" {
				kind = "amount"
			}
			b := compile.BalanceRow{Basis: w.Basis, Name: sc.Name, Kind: kind, Value: sc.Value, Node: s.Node, Notice: w.Notice}
			if kind == "curve" {
				// A curve is its file: the ref its step gives under the name.
				if s.Ref == "" {
					return &compile.Result{NotComputed: fmt.Sprintf("not computed: balance %s is a curve, and %s gives no curve file for it", sc.Name, s.Node)}, nil
				}
				b.Ref, b.Value = s.Ref, 0
			}
			switch {
			case sc.Owner != "" && compile.NodeOfMember(s.Node, "unit="+sc.Owner):
				b.Unit, b.Entity = sc.Owner, w.Entity
				if sc.Level == runner.LevelBlock {
					b.Entity = ""
				}
			case sc.Level == runner.LevelBlock:
				b.Block, b.Entity = sc.Owner, w.Entities[sc.Owner]
			case sc.Level == runner.LevelEntity || sc.Level == runner.LevelConsolidation:
				b.Entity = sc.Owner
			default:
				return &compile.Result{NotComputed: fmt.Sprintf("not computed: balance %s is at %s level (%s): balances are kept by unit, block or entity", sc.Name, sc.Level, sc.Owner)}, nil
			}
			k := balanceKey(b)
			if was, dup := seen[k]; dup {
				return &compile.Result{NotComputed: fmt.Sprintf("not computed: two values for balance %s (%s, %s)", describeRow(b), was, s.Node)}, nil
			}
			seen[k] = s.Node
			found[sc.Name] = true
			out.Scalars = append(out.Scalars, sc)
			out.Balances = append(out.Balances, b)
		}
		for _, n := range w.Names {
			if !found[n] && w.NoUnits != "" && !slices.ContainsFunc(src, func(s compile.Sourced) bool {
				return s.Scalar.Owner != "" && compile.NodeOfMember(s.Node, "unit="+s.Scalar.Owner)
			}) {
				return &compile.Result{NotComputed: "not computed: " + w.NoUnits, Information: []string{w.NoUnits}}, nil
			}
			if !found[n] && !(w.NoneOK && len(src) == 0) {
				return &compile.Result{NotComputed: fmt.Sprintf("not computed: balance %s is not a scalar of the steps %s writes", n, w.Step)}, nil
			}
		}
		sortBalances(out.Balances)
		return out, nil
	}
}

// SetOpening sets an open period's opening balances import (a balances.csv
// with the same columns; "" removes it): stored by hash, role
// opening_balances. Sign-off waits for a run on it.
func (p *Period) SetOpening(path string) error {
	if !p.Open() {
		return fmt.Errorf("period %s is signed: re-open it to change its opening", p.Date)
	}
	in, err := p.Inputs()
	if err != nil {
		return err
	}
	var keep []Input
	for _, r := range in {
		if r.Role != RoleOpening {
			keep = append(keep, r)
		}
	}
	if path != "" {
		r, err := p.f.putOpening(path)
		if err != nil {
			return err
		}
		keep = append(keep, r)
	}
	for _, name := range []string{RequirementsFile, RunLogFile} {
		if err := os.Remove(filepath.Join(p.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := writeInputs(p.Dir, keep); err != nil {
		return err
	}
	delete(p.Meta.Inputs, RoleOpening)
	for _, r := range keep {
		if r.Role == RoleOpening {
			p.Meta.Inputs[RoleOpening] = []store.Hash{r.Hash}
		}
	}
	return p.writeMeta()
}

// putOpening checks an opening balances import and stores it.
func (f *Folder) putOpening(path string) (Input, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return Input{}, err
	}
	if _, err := ReadBalances(p); err != nil {
		return Input{}, fmt.Errorf("opening balances: %w", err)
	}
	h, n, err := f.put(p)
	if err != nil {
		return Input{}, err
	}
	return Input{Role: RoleOpening, File: p, Hash: h, Size: n}, nil
}

// ActualsHistory is a basis's history: the signed periods' actuals.csv
// laid end to end in date order (VB01_7b).
type ActualsHistory struct {
	Basis string
	// From is where the history starts (inclusive: that period and the
	// ones after it, VB01_13b), "" for the chain's start; To the last
	// period in it.
	From, To string
	// Header is the actuals' columns (every period's the same); Periods
	// the periods in date order with their rows (of the basis, when the
	// actuals have a basis column), as text: their columns are roadmap
	// 1.7's.
	Header  []string
	Periods []ActualsPeriod
	// Start is the basis's first period when the history reaches it (no
	// prior, or a prior without the basis), "" otherwise; Opening the
	// basis's rows of its opening import: the ratios that cover business
	// older than the first signed period.
	Start   string
	Opening []compile.BalanceRow
	// NoActuals are the signed periods with no actuals.csv (no rows).
	NoActuals []string
}

// ActualsPeriod is one period's actuals.
type ActualsPeriod struct {
	Date, Signed string
	Rows         [][]string
}

// History is basis's history for the chain ending at period to (a period
// date: this period's prior), from from (inclusive, VB01_13b: the history
// starts at that period; "" takes the setup's history_from for the basis,
// else the chain's start): each period on the chain from from must be signed ("history needs 2025-12-31, which is not
// signed"). The chain is followed by each period's prior, on the periods
// folder's index (HistoryOf).
func (f *Folder) History(basis, from, to string) (*ActualsHistory, error) {
	return f.HistoryOf(nil, basis, from, to)
}

// HistoryOf is History on the index x (Scan of the periods folder; nil
// scans it): the chain is followed by each entry's prior, and a period is
// signed when the index says so (signed or needs_rerun, with its SIGNED).
func (f *Folder) HistoryOf(x *Index, basis, from, to string) (*ActualsHistory, error) {
	if _, err := parseDate("history to", to); err != nil {
		return nil, err
	}
	if from == "" {
		from = f.setup.HistoryFrom[basis]
	}
	if from != "" {
		if _, err := parseDate("history from", from); err != nil {
			return nil, err
		}
	}
	if x == nil {
		var err error
		if x, err = Scan(f.Dir); err != nil {
			return nil, err
		}
	}
	signedEntry := func(date string) (Entry, bool) {
		e, ok := x.Get(date)
		return e, ok && e.Signed != "" && (e.State == StateSigned || e.State == StateNeedsRerun)
	}
	h := &ActualsHistory{Basis: basis, From: from, To: to}
	var chain []ActualsPeriod
	var first *Entry
	headerFrom := ""
	for date := to; !none(date) && (from == "" || date >= from); {
		e, ok := signedEntry(date)
		if !ok {
			return nil, fmt.Errorf("history of %s needs %s, which is not signed", basis, date)
		}
		if !slices.Contains(e.Bases, basis) {
			break // the basis was turned on after this period
		}
		dir := e.Dir
		ap := ActualsPeriod{Date: date, Signed: e.Signed}
		path := filepath.Join(dir, ActualsFile)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			h.NoActuals = append(h.NoActuals, date)
		} else {
			header, rows, err := readActuals(path)
			if err != nil {
				return nil, err
			}
			if h.Header == nil {
				h.Header, headerFrom = header, date
			} else if !slices.Equal(header, h.Header) {
				return nil, fmt.Errorf("history of %s: %s's actuals.csv columns are %s, %s's are %s: the periods' actuals must share columns", basis, date, strings.Join(header, ","), headerFrom, strings.Join(h.Header, ","))
			}
			col := slices.Index(header, "basis")
			for _, r := range rows {
				if col < 0 || r[col] == basis {
					ap.Rows = append(ap.Rows, r)
				}
			}
		}
		chain = append(chain, ap)
		first = &e
		if p, err := parseDate("prior", e.Prior); err == nil {
			if d, _ := parseDate("period", date); !p.Before(d) {
				return nil, fmt.Errorf("%s: prior %s is not before the period", filepath.Join(dir, PeriodFile), e.Prior)
			}
		}
		date = e.Prior
	}
	slices.Reverse(chain)
	h.Periods = chain
	slices.Reverse(h.NoActuals)
	// The chain's start for the basis: no prior, or a prior without it.
	if first != nil {
		starts := none(first.Prior)
		if !starts {
			if pe, ok := x.Get(first.Prior); ok && !slices.Contains(pe.Bases, basis) {
				starts = true
			}
		}
		if starts {
			h.Start = chain[0].Date
			in, err := (&Period{Dir: first.Dir, f: f}).Inputs()
			if err != nil {
				return nil, err
			}
			rows, _, err := f.readImport(in)
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				if r.Basis == basis {
					h.Opening = append(h.Opening, r)
				}
			}
		}
	}
	return h, nil
}

// readActuals reads an actuals.csv: its header and rows, each row as wide
// as the header.
func readActuals(path string) ([]string, [][]string, error) {
	fh, err := yamlx.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer fh.Close()
	rows, err := yamlx.NewCSVReader(fh).ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(rows) == 0 || len(rows[0]) == 0 {
		return nil, nil, fmt.Errorf("%s: no header", path)
	}
	for i, r := range rows[1:] {
		if len(r) != len(rows[0]) {
			return nil, nil, fmt.Errorf("%s row %d: %d columns, as the header", path, i+2, len(rows[0]))
		}
	}
	return rows[0], rows[1:], nil
}
