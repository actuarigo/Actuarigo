package gui

// The layout wizard's records and the asset files' part of it (Assets ›
// File formats):
//
//	GET /api/layouts/catalogs  every record a layout can read, its fields and the rating presets
//	GET /api/layouts/assets      the asset layouts in formats/assets/, and the built-in ones
//
// An asset layout is previewed through the assets package's own readers
// (ReadBondHoldings, ReadExternalHoldings, ReadExternalFlows), as a run
// reads it, with the load summary; an external cash flow layout can be
// checked against a holdings file (crossCheck) and shows its first asset's
// balances against the engine's par (reconcilePreview).

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// wizardCatalog is a record the wizard sets layouts up for: its name and
// one line of help (step 2's choice), and its catalog.
type wizardCatalog struct {
	Record string `json:"record"`
	Name   string `json:"name"`
	Help   string `json:"help"`
	Asset  bool   `json:"asset"` // an asset file's (Assets › File formats)
	// Role is the part a file of this record plays in a portfolio
	// (holdings or cashflows); "" for a record no portfolio file holds.
	Role string `json:"role,omitempty"`
	cat  *layout.Catalog
}

// layoutCatalogs are the records, in-force first: an explicit list naming
// each package's catalog (no registration at init). Every record the
// loaders accept is here (TestLayoutCatalogsListEveryRecord).
var layoutCatalogs = []wizardCatalog{
	{Record: layout.InForce, Name: "In-force file", Help: "One row per policy or model point.", cat: projection.InforceCatalog()},
	{Record: assets.RecordBondHoldings, Name: "Bond holdings", Help: "One row per bond, fixed or floating.", Asset: true, Role: "holdings", cat: assets.BondHoldingsCatalog()},
	{Record: assets.RecordMortgageHoldings, Name: "Mortgage loan holdings", Help: "One row per commercial mortgage loan: fixed or floating, interest only, amortizing with a balloon, or fully amortizing. " + assets.MortgageRedLine, Asset: true, Role: "holdings", cat: assets.MortgageHoldingsCatalog()},
	{Record: assets.RecordStructuredHoldings, Name: "Structured holdings", Help: "One row per CMBS, CLO or ABS tranche: fixed or floating, principal paid in equal amounts over its expected window. " + assets.StructuredRedLine, Asset: true, Role: "holdings", cat: assets.StructuredHoldingsCatalog()},
	{Record: assets.RecordExternalHoldings, Name: "External asset holdings", Help: "One row per asset whose cash flows a vendor projected.", Asset: true, Role: "holdings", cat: assets.ExternalHoldingsCatalog()},
	{Record: assets.RecordExternalCashflows, Name: "External cash flows", Help: "One row per asset and date (a long file).", Asset: true, Role: "cashflows", cat: assets.ExternalCashflowsCatalog()},
	{Record: assets.RecordPrincipalSchedule, Name: "Bond principal schedules", Help: "One row per bond and date its par is repaid (irregular sinking funds).", Asset: true, Role: "holdings", cat: assets.PrincipalScheduleCatalog()},
	{Record: assets.RecordBondCallSchedule, Name: "Bond call schedule", Help: "One row per callable bond and date: step-down call prices (a long file).", Asset: true, Role: "holdings", cat: assets.BondCallScheduleCatalog()},
	{Record: assets.RecordMortgagePenalties, Name: "Mortgage prepayment penalties", Help: "One row per step_down mortgage loan and date: the penalty as a share of the prepaid balance (a long file).", Asset: true, Role: "holdings", cat: assets.MortgagePenaltiesCatalog()},
	{Record: assets.RecordPurchaseUniverse, Name: "Purchase universe", Help: "One row per bond a strategy can buy (a strategy file's universe).", Asset: true, cat: assets.PurchaseUniverseCatalog()},
}

// wizardCatalogOf is the record's entry ("" is in_force), or nil.
func wizardCatalogOf(record string) *wizardCatalog {
	if record == "" {
		record = layout.InForce
	}
	for i := range layoutCatalogs {
		if layoutCatalogs[i].Record == record {
			return &layoutCatalogs[i]
		}
	}
	return nil
}

// recordNames are the records, for messages.
func recordNames() []string {
	out := make([]string, len(layoutCatalogs))
	for i, c := range layoutCatalogs {
		out[i] = c.Record
	}
	return out
}

// recordOrder is the record's fields in catalog order, for writing them
// (none for an unknown record: its fields are written as they come, and
// the loader says why the record is wrong).
func recordOrder(record string) []string {
	if wc := wizardCatalogOf(record); wc != nil {
		return catalogOrder(wc.cat)
	}
	return nil
}

// ---- rating presets -----------------------------------------------------------

// ratingPreset is a code table for the rating field: an agency's codes onto
// a rating scheme's grades. Notches are combined into the grades, so
// assumptions by rating can't tell A+ from A−; the wizard says so under the
// table, which the user can change code by code.
type ratingPreset struct {
	ID     string            `json:"id"`
	Label  string            `json:"label"`
	Scheme string            `json:"scheme"` // the portfolio's ratings.scheme the codes map onto
	Codes  map[string]string `json:"codes"`  // file code (upper case) → grade
	Blank  string            `json:"blank,omitempty"`
}

// ratingPresets are the wizard's presets: the one table (TestRatingPresets).
var ratingPresets = func() []ratingPreset {
	notched := func(m map[string]string, grade string, codes ...string) {
		for _, c := range codes {
			m[c] = grade
		}
	}
	sp := map[string]string{}
	notched(sp, "AAA", "AAA")
	for _, g := range []string{"AA", "A", "BBB", "BB", "B"} {
		notched(sp, g, g+"+", g, g+"-")
	}
	notched(sp, "CCC", "CCC+", "CCC", "CCC-", "CC", "C", "D")
	notched(sp, "NR", "NR", "WR")
	moodys := map[string]string{}
	notched(moodys, "AAA", "AAA")
	for _, g := range [][2]string{{"AA", "AA"}, {"A", "A"}, {"BAA", "BBB"}, {"BA", "BB"}, {"B", "B"}, {"CAA", "CCC"}} {
		notched(moodys, g[1], g[0]+"1", g[0]+"2", g[0]+"3")
	}
	notched(moodys, "CCC", "CA", "C")
	notched(moodys, "NR", "NR", "WR")
	naic := map[string]string{}
	for d, last := range []string{"G", "C", "C", "C", "C"} {
		g := strconv.Itoa(d + 1)
		naic[g] = g
		for l := 'A'; l <= rune(last[0]); l++ {
			naic[g+"."+string(l)] = g
			naic[g+string(l)] = g
		}
	}
	naic["6"] = "6"
	return []ratingPreset{
		{ID: "sp", Label: "S&P / Fitch → letters", Scheme: assets.RatingsLetters, Codes: sp, Blank: "NR"},
		{ID: "moodys", Label: "Moody's → letters", Scheme: assets.RatingsLetters, Codes: moodys, Blank: "NR"},
		{ID: "naic", Label: "NAIC → naic", Scheme: assets.RatingsNAIC, Codes: naic},
	}
}()

// normRating is a rating code as the presets look it up: trimmed, upper
// case, the Unicode minus as a hyphen.
func normRating(s string) string {
	return strings.ToUpper(strings.NewReplacer("−", "-", "–", "-", " ", "").Replace(strings.TrimSpace(s)))
}

// apply is the code table the preset gives a column's values: each value it
// knows, mapped (those it doesn't are left for the user).
func (p *ratingPreset) apply(values []string) map[string]string {
	out := map[string]string{}
	for _, v := range values {
		if g, ok := p.Codes[normRating(v)]; ok {
			out[v] = g
		}
	}
	return out
}

func (s *Server) layoutCatalogs(r *http.Request) (any, error) {
	type entry struct {
		wizardCatalog
		Fields []wizardField `json:"fields"`
	}
	out := make([]entry, len(layoutCatalogs))
	for i, c := range layoutCatalogs {
		out[i] = entry{c, s.reportingFields(wizardFields(c.cat), nil)}
	}
	return map[string]any{"catalogs": out, "rating_presets": ratingPresets, "red_line": assets.StructuredRedLine, "yellow_line": assets.YellowLineMessage}, nil
}

// ---- sniffing asset samples -------------------------------------------------------

// suggestLoosely adds, for each field with no column yet, the first column
// not suggested for another field whose header starts or ends with the
// field's name or an alias of four letters or more ("MOODYS RATING",
// "CURRENT FACE AMT"): vendor headers carry words around the usual ones.
func suggestLoosely(cat *layout.Catalog, cols []sniffColumn, suggest map[string]int) {
	taken := map[int]bool{}
	for _, i := range suggest {
		taken[i] = true
	}
	for _, f := range cat.Fields {
		if _, ok := suggest[f.Name]; ok {
			continue
		}
		want := append([]string{normHeader(f.Name)}, f.Aliases...)
		for _, col := range cols {
			h := normHeader(col.Name)
			if taken[col.Index] || h == "" {
				continue
			}
			if slices.ContainsFunc(want, func(a string) bool { return len(a) >= 4 && (strings.HasPrefix(h, a) || strings.HasSuffix(h, a)) }) {
				suggest[f.Name], taken[col.Index] = col.Index, true
				break
			}
		}
	}
}

// periodHeader is a header naming a period: 12, M12, Month 12, P3, Period 3, T3.
var periodHeader = regexp.MustCompile(`(?i)^(m|month|p|period|t|pd)?\s*[_ -]?\s*\d{1,4}$`)

// looksWide reports whether a delimited sample with a header has a column
// per date or period after its ID columns: three or more headers, and at
// least half of them, are dates (in a format the wizard offers) or period
// numbers. The wizard reads long files only (tools/convert_asset_cashflows.py
// converts a wide one).
func looksWide(s *sniffResp) bool {
	if s.FileType != "delimited" || !s.Header || len(s.Columns) < 4 {
		return false
	}
	n := 0
	for _, c := range s.Columns[1:] {
		h := strings.TrimSpace(c.Name)
		if periodHeader.MatchString(h) {
			n++
			continue
		}
		for _, df := range wizardDateFormats {
			if _, err := time.Parse(goLayout(df), h); err == nil {
				n++
				break
			}
		}
	}
	return n >= 3 && 2*n >= len(s.Columns)-1
}

// ---- the asset preview ---------------------------------------------------------

// assetPreview is what the preview adds for an asset file.
type assetPreview struct {
	Record string `json:"record"`
	// Holdings are a holdings file's rows by kind and sector, with their
	// par, book and market totals.
	Holdings []assetHoldings `json:"holdings,omitempty"`
	Flows    *flowSummary    `json:"flows,omitempty"`
	Check    *crossCheck     `json:"check,omitempty"`
	// Reconcile is the first asset with a balance: its file balances
	// against the engine's par at the first three dates.
	Reconcile *reconcilePreview `json:"reconcile,omitempty"`
	Warnings  []string          `json:"warnings"`
	// YellowLine counts a structured holdings file's rows below the yellow
	// line (assets.Bond.BelowYellowLine, AM3d), for the rating row (AM5a).
	YellowLine int `json:"yellow_line"`
}

// flowSummary is an external cash flow file as read: its assets and
// scenarios, and the flows' totals on the first scenario's paths (or the
// one path).
type flowSummary struct {
	Assets    int                `json:"assets"`
	Scenarios int                `json:"scenarios"` // 0: one path for every scenario
	Totals    map[string]float64 `json:"totals"`
}

// idList is a check's assets: how many, and the first 20 ids.
type idList struct {
	Count int      `json:"count"`
	IDs   []string `json:"ids"`
}

func newIDList(ids []string) idList {
	sort.Strings(ids)
	return idList{Count: len(ids), IDs: ids[:min(20, len(ids))]}
}

// crossCheck is an external cash flow file against its holdings file.
type crossCheck struct {
	Holdings   string `json:"holdings"`
	Error      string `json:"error,omitempty"`
	Matched    int    `json:"matched"`
	NoFlows    idList `json:"no_flows"`    // holdings with no cash flows
	NoHolding  idList `json:"no_holding"`  // cash flows with no holding
	ParMissing idList `json:"par_missing"` // principal + recovery + default loss more than 0.01% from the holding's par
}

// reconcilePreview is an asset's balances in the file against the
// engine's par at the end of the month (opening par less the principal,
// recovery and default loss to date).
type reconcilePreview struct {
	Asset      string         `json:"asset"`
	OpeningPar float64        `json:"opening_par"`
	FromFlows  bool           `json:"from_flows"` // the opening par is the flows' total (no holdings file to check against)
	Rows       []reconcileRow `json:"rows"`
}

type reconcileRow struct {
	Month     int      `json:"month,omitempty"` // a file by month's
	Date      string   `json:"date,omitempty"`  // a dated file's
	EnginePar float64  `json:"engine_par"`
	Par       *float64 `json:"par"`
	Book      *float64 `json:"book"`
	Market    *float64 `json:"market"`
}

// assetReason is a reason without the asset it names, for grouping.
var assetReason = regexp.MustCompile(`^asset [^:]*: `)

// rejectInto counts a rejected row into a preview: by the fields it names
// and their raw values, and the first 20 with where the layout reads them.
// reason is the rejection's reason as grouped (without the record's id).
func rejectInto(out *previewResp, st *layoutState, rj layout.Rejection, reason string) {
	if rj.Fields == nil {
		out.ByField[""]++
	}
	for _, f := range rj.Fields {
		if out.ByField[f]++; out.ByField[f] == 1 {
			out.Reasons[f] = reason
		}
		v, ok := rj.Values[f]
		if !ok {
			continue
		}
		if out.ByValue[f] == nil {
			out.ByValue[f], out.ValueReasons[f] = map[string]int{}, map[string]string{}
		}
		if out.ByValue[f][v]++; out.ByValue[f][v] == 1 {
			out.ValueReasons[f][v] = reason
		}
	}
	if len(out.Rejects) < 20 {
		r := rejection{Line: rj.Line, Reason: rj.Reason, Words: plainMessage(rj.Reason), Fields: rj.Fields, Values: rj.Values}
		if st != nil && len(rj.Fields) > 0 {
			r.Columns = map[string]string{}
			for _, f := range rj.Fields {
				sp := st.Fields[f]
				if sp == nil {
					sp = st.Attributes[f]
				}
				if c := columnOf(sp); c != "" {
					r.Columns[f] = c
				}
			}
		}
		out.Rejects = append(out.Rejects, r)
	}
}

// readHead reads a sample's first n lines: the preview's share of it.
func readHead(files Files, path string, n int) ([]byte, error) {
	f, err := files.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 1<<20)
	var buf bytes.Buffer
	for range n {
		line, err := br.ReadBytes('\n')
		buf.Write(line)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

// previewAssets reads the sample through an asset layout's YAML: the
// loader's errors, or what the assets package's reader makes of the file,
// with the load summary.
func (s *Server) previewAssets(wc *wizardCatalog, raw []byte, req *previewReq, st *layoutState) *previewResp {
	return s.previewAssetsAt(wc, raw, req, st, "")
}

// previewAssetsAt is previewAssets for the layout saved at path ("" for
// one not saved yet): a table a field reads is relative to it; with no
// path, a field read from a table by a relative path reads blank.
func (s *Server) previewAssetsAt(wc *wizardCatalog, raw []byte, req *previewReq, st *layoutState, path string) *previewResp {
	files := s.files()
	out := &previewResp{Errors: []wizardError{}, YAML: string(raw), Rejects: []rejection{}, ByField: map[string]int{}, ByValue: map[string]map[string]int{},
		Reasons: map[string]string{}, ValueReasons: map[string]map[string]string{}, Rows: []map[string]string{}, Totals: map[string]float64{}}
	ap := &assetPreview{Record: wc.Record, Warnings: []string{}}
	out.Assets = ap
	const source = "layout"
	parsed, err := layout.Parse(raw, source, wc.cat)
	if err != nil {
		out.Errors = layoutErrors(err, source, wc.cat)
		return out
	}
	var val time.Time // the date a run reads the model's holdings at, for a format of the model
	if path != "" {
		parsed.SourceFile = path
		val = s.holdingsDate()
	} else if fs := assets.DerivedTableFields(parsed); len(fs) > 0 {
		// A format not saved yet has no place to read its tables from:
		// those fields read blank, as a column not mapped.
		parsed = parsed.Without(fs...)
	}
	sample := req.Path
	if sample == "" {
		return out
	}
	lines := parsed.SkipRows + summaryMaxRecords
	if parsed.Header {
		lines++
	}
	body, err := readHead(files, sample, lines)
	if err != nil {
		out.Errors = append(out.Errors, wizardError{Step: 1, Message: uiErr(err)})
		return out
	}

	// The records as converted, the first 20, and the first asset with a
	// balance; the rows read.
	rd, err := assets.NewRecordReader(bytes.NewReader(body), parsed, val)
	if err != nil {
		out.Errors = append(out.Errors, layoutErrors(err, source, wc.cat)...)
		return out
	}
	out.Absent = wizardAbsentOf(rd.Absent(), multiIn(parsed))
	rd.Reject = func(layout.Rejection) {}
	names := parsed.FieldNames()
	var last map[string]string
	firstAsset := ""
	rd.OnRecord(func(get func(string) string) {
		if firstAsset == "" && wc.Record == assets.RecordExternalCashflows && get("par_balance")+get("book_value_balance")+get("market_value_balance") != "" {
			firstAsset = get("asset_id")
		}
		last = nil
		if len(out.Rows) >= 20 {
			return
		}
		last = map[string]string{}
		for _, n := range names {
			last[n] = get(n)
			if last[n] == "-0" {
				last[n] = "0" // a blank or zero flow with its sign flipped
			}
		}
	})
	rd.Accept = func(row *layout.Row) error {
		if last != nil {
			for k, v := range row.Attributes() {
				last[k] = v
			}
			out.Rows = append(out.Rows, last)
			last = nil
		}
		return nil
	}
	for {
		if err := rd.Next(); err != nil {
			if err != io.EOF {
				out.Errors = append(out.Errors, wizardError{Step: 1, Message: uiErr(err)})
			}
			break
		}
	}
	out.Read = rd.Stats().Read
	out.Truncated = out.Read >= summaryMaxRecords

	// The run's read.
	in := bytes.NewReader(body)
	reject := func(rj layout.Rejection) {
		out.Rejected++
		rejectInto(out, st, rj, assetReason.ReplaceAllString(rj.Reason, ""))
	}
	readErr := func(err error) {
		// The cash flow reader's checks of the layout as a whole (date or
		// month, principal or its split) are step 3's.
		step := 1
		if strings.HasPrefix(err.Error(), "layout ") {
			step = 3
		}
		out.Errors = append(out.Errors, wizardError{Step: step, Message: uiText(strings.TrimPrefix(err.Error(), "layout "+parsed.SourceFile+": ")).Text})
	}
	switch wc.Record {
	case assets.RecordBondHoldings, assets.RecordMortgageHoldings, assets.RecordStructuredHoldings, assets.RecordExternalHoldings:
		var bonds []assets.Bond
		var warns []string
		switch wc.Record {
		case assets.RecordBondHoldings:
			bonds, warns, err = assets.ReadBondHoldings(in, parsed, reject, val)
		case assets.RecordMortgageHoldings:
			bonds, warns, err = assets.ReadMortgageHoldings(in, parsed, reject, val)
		case assets.RecordStructuredHoldings:
			bonds, warns, err = assets.ReadStructuredHoldings(in, parsed, reject, val)
		default:
			bonds, err = assets.ReadExternalHoldings(in, parsed, reject, val)
		}
		if err != nil {
			readErr(err)
			return out
		}
		ap.Warnings = append(ap.Warnings, firstWarnings(warns)...)
		// The rows the portfolio holding the file then leaves out, as its
		// Holdings files card counts them. (The load names no field.)
		later, dropped := s.portfolioRejects(raw, path, sample, bonds, val)
		for _, rj := range later {
			rj.Fields = nil
			reject(rj.Rejection)
		}
		bonds = slices.DeleteFunc(bonds, func(b assets.Bond) bool { return dropped[b.ID] })
		out.Rows = slices.DeleteFunc(out.Rows, func(r map[string]string) bool { return dropped[r["asset_id"]] })
		out.Accepted = len(bonds)
		ap.Holdings = holdingsSummary(bonds)
		for i := range bonds {
			if bonds[i].BelowYellowLine() {
				ap.YellowLine++
			}
		}
		for _, h := range ap.Holdings {
			out.Totals["par"] += h.Par
			out.Totals["book_value"] += h.Book
			out.Totals["market_value"] += h.Market
		}
	case assets.RecordPurchaseUniverse:
		// The fields' conversions are the whole check here: a row's own
		// (term, frequency, rating, spread) are its strategy's at load.
		out.Accepted = out.Read - out.Rejected
	case assets.RecordPrincipalSchedule:
		// The dates as the file gives them: no date is read (PJ1a §5).
		by, err := assets.ReadPrincipalSchedule(in, parsed, time.Time{}, reject)
		if err != nil {
			readErr(err)
			return out
		}
		out.Accepted = out.Read - out.Rejected
		out.Totals["amount"] = 0
		for _, a := range by {
			out.Totals["amount"] += a
		}
	case assets.RecordMortgagePenalties:
		if _, err := assets.ReadMortgagePenalties(in, parsed, reject); err != nil {
			readErr(err)
			return out
		}
		out.Accepted = out.Read - out.Rejected
	case assets.RecordBondCallSchedule:
		if _, err := assets.ReadBondCallSchedule(in, parsed, reject); err != nil {
			readErr(err)
			return out
		}
		out.Accepted = out.Read - out.Rejected
	case assets.RecordExternalCashflows:
		// Read against the file's own first date (PJ1a §5: no projection's
		// date is read); the balances check is at the file's dates.
		val := assets.FlowsStart(body, parsed)
		flows, warns, err := assets.ReadExternalFlows(in, parsed, val, reject)
		if err != nil {
			readErr(err)
			return out
		}
		ap.Warnings = append(ap.Warnings, firstWarnings(warns)...)
		out.Accepted = out.Read - out.Rejected
		ap.Flows = summarizeFlows(flows)
		out.Totals = ap.Flows.Totals
		var pars map[string]float64
		if req.Holdings != "" {
			ap.Check, pars = s.crossCheck(flows, req.Holdings, req.HoldingsLayout)
		}
		if firstAsset != "" {
			ap.Reconcile = reconcileFirst(flows[firstAsset], firstAsset, val, pars)
		}
	}
	return out
}

// firstWarnings are the reader's first 20 warnings, and how many more.
func firstWarnings(ws []string) []string {
	if len(ws) <= 20 {
		return ws
	}
	return append(slices.Clone(ws[:20]), fmt.Sprintf("… and %d more", len(ws)-20))
}

// holdingsSummary is the holdings by kind and sector, as the Assets pages'
// summary groups them.
func holdingsSummary(bonds []assets.Bond) []assetHoldings {
	out := []assetHoldings{}
	at := map[[2]string]int{}
	for i := range bonds {
		b := &bonds[i]
		kind := holdingBond
		if b.IsExternal() {
			kind = holdingExternal
		}
		k := [2]string{kind, b.AssetClass}
		j, ok := at[k]
		if !ok {
			j = len(out)
			at[k] = j
			out = append(out, assetHoldings{Kind: kind, Class: b.AssetClass})
		}
		h := &out[j]
		h.Count++
		h.Par += b.Par
		h.Book += b.BookValue
		h.Market += b.MarketValue
	}
	slices.SortStableFunc(out, func(x, y assetHoldings) int {
		if x.Kind != y.Kind {
			return strings.Compare(x.Kind, y.Kind)
		}
		return strings.Compare(x.Class, y.Class)
	})
	return out
}

// firstPath is an asset's first scenario's path, or its one path.
func firstPath(x *assets.ExternalAsset) *assets.Path {
	if p := x.Paths[0]; p != nil {
		return p
	}
	keys := make([]int, 0, len(x.Paths))
	for k := range x.Paths {
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return nil
	}
	return x.Paths[slices.Min(keys)]
}

// sumOf is a path field's total (0 when the file does not map it).
func sumOf(xs []float64) float64 {
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return t
}

// parOut is a path's par out in each month: principal, recovery and
// default loss.
func parOut(p *assets.Path, t int) float64 {
	v := p.Principal[t]
	if p.Recovery != nil {
		v += p.Recovery[t]
	}
	if p.DefaultLoss != nil {
		v += p.DefaultLoss[t]
	}
	return v
}

func summarizeFlows(flows map[string]*assets.ExternalAsset) *flowSummary {
	out := &flowSummary{Assets: len(flows), Totals: map[string]float64{}}
	for _, x := range flows {
		for sc := range x.Paths {
			out.Scenarios = max(out.Scenarios, sc)
		}
		p := firstPath(x)
		if p == nil {
			continue
		}
		out.Totals["interest"] += sumOf(p.Interest)
		out.Totals["principal"] += sumOf(p.Principal)
		out.Totals["prepayment"] += sumOf(p.Prepayment)
		out.Totals["default_loss"] += sumOf(p.DefaultLoss)
		out.Totals["recovery"] += sumOf(p.Recovery)
	}
	for k, v := range out.Totals {
		if v == 0 {
			delete(out.Totals, k)
		}
	}
	return out
}

// crossCheck reads a holdings file (through an external holdings layout,
// or the built-in legacy one) and checks the cash flows against it: the
// holdings with no flows, the flows with no holding, and the assets whose
// flows' principal, recovery and default loss are more than 0.01% from the
// holding's par on any path, as a run checks them. pars are the holdings'
// par by key.
func (s *Server) crossCheck(flows map[string]*assets.ExternalAsset, path, layoutPath string) (*crossCheck, map[string]float64) {
	out := &crossCheck{Holdings: path, NoFlows: newIDList(nil), NoHolding: newIDList(nil), ParMissing: newIDList(nil)}
	f, err := s.files().Open(path)
	if err != nil {
		out.Error = uiErr(err)
		return out, nil
	}
	defer f.Close()
	var bonds []assets.Bond
	switch layoutPath {
	case "":
		out.Error = "choose the holdings file's format"
		return out, nil
	case assets.BuiltinLegacyHoldings:
		bonds, err = assets.ReadBonds(f)
	default:
		l, lerr := assets.LoadLayout(layoutPath)
		if lerr != nil {
			out.Error = uiErr(lerr)
			return out, nil
		}
		bonds, err = assets.ReadExternalHoldings(f, l, func(layout.Rejection) {})
	}
	if err != nil {
		out.Error = uiErr(err)
		return out, nil
	}
	pars := map[string]float64{}
	for i := range bonds {
		if k := bonds[i].CashflowKey(); k != "" {
			pars[k] = bonds[i].Par
		}
	}
	if len(pars) == 0 {
		out.Error = "the holdings file has no external assets"
		return out, nil
	}
	var noFlows, noHolding, missing []string
	for k, par := range pars {
		x := flows[k]
		if x == nil {
			noFlows = append(noFlows, k)
			continue
		}
		out.Matched++
		for _, p := range x.Paths {
			sum := 0.0
			for t := range p.Len() {
				sum += parOut(p, t)
			}
			if math.Abs(sum-par) > 1e-4*par {
				missing = append(missing, k)
				break
			}
		}
	}
	for k := range flows {
		if _, ok := pars[k]; !ok {
			noHolding = append(noHolding, k)
		}
	}
	out.NoFlows, out.NoHolding, out.ParMissing = newIDList(noFlows), newIDList(noHolding), newIDList(missing)
	return out, pars
}

// reconcileFirst is an asset's file balances at the first three months
// that give one, against the engine's par: the holding's par (else the
// flows' total) less the par out to date.
func reconcileFirst(x *assets.ExternalAsset, id string, val time.Time, pars map[string]float64) *reconcilePreview {
	if x == nil {
		return nil
	}
	p := firstPath(x)
	if p == nil {
		return nil
	}
	out := &reconcilePreview{Asset: id, Rows: []reconcileRow{}}
	if par, ok := pars[id]; ok {
		out.OpeningPar = par
	} else {
		for t := range p.Len() {
			out.OpeningPar += parOut(p, t)
		}
		out.FromFlows = true
	}
	given := func(xs []float64, t int) *float64 {
		if xs == nil || math.IsNaN(xs[t]) {
			return nil
		}
		v := xs[t]
		return &v
	}
	par := out.OpeningPar
	start := time.Date(val.Year(), val.Month(), 1, 0, 0, 0, 0, time.UTC)
	for t := 0; t < p.Len() && len(out.Rows) < 3; t++ {
		par -= parOut(p, t)
		// A dated file's rows show their dates (val is the file's own start,
		// assets.FlowsStart); a file by month its months.
		r := reconcileRow{EnginePar: par, Par: given(p.ParBalance, t), Book: given(p.BookBalance, t), Market: given(p.MarketBalance, t)}
		if val.IsZero() {
			r.Month = t + 1
		} else {
			r.Date = start.AddDate(0, t+2, -1).Format(yamlx.DateLayout)
		}
		if r.Par != nil || r.Book != nil || r.Market != nil {
			out.Rows = append(out.Rows, r)
		}
	}
	return out
}

// ---- the asset layouts ------------------------------------------------------------

// assetLayoutsIn are the asset layouts in the model's formats/assets/
// folder (beside layoutsIn's inforce/).
func assetLayoutsIn(projDir string) []string {
	return yamlFilesIn(filepath.Join(projDir, "formats", "assets"))
}

// assetLayoutInfo is an asset layout as Assets › File formats lists it.
type assetLayoutInfo struct {
	Path     string        `json:"path,omitempty"` // a file; "" for a built-in layout
	File     string        `json:"file"`
	Name     string        `json:"name"`
	Record   string        `json:"record"`
	Kind     string        `json:"kind"` // the record's name, in words
	Builtin  bool          `json:"builtin,omitempty"`
	FileType string        `json:"file_type,omitempty"`
	Fields   []layoutField `json:"fields"`
	Text     string        `json:"text,omitempty"` // a built-in layout's YAML
	Error    string        `json:"error,omitempty"`
	// UsedBy are the portfolios' files and strategies' universes read
	// through it: {portfolio (or strategy), file}.
	UsedBy []layoutUse `json:"used_by"`
}

// layoutUse is a file read through an asset layout: its portfolio (or
// strategy) and the file's name.
type layoutUse struct {
	Portfolio string `json:"portfolio,omitempty"`
	Strategy  string `json:"strategy,omitempty"`
	File      string `json:"file"`
}

// assetLayoutUses are, by layout (a path or a built-in's name), the files
// the model reads through it.
func (s *Server) assetLayoutUses(model string) map[string][]layoutUse {
	out := map[string][]layoutUse{}
	ps, ss, err := modelAssets(s.files(), model)
	if err != nil {
		return out
	}
	dir := filepath.Dir(model)
	for _, p := range ps {
		for _, f := range p.files() {
			l := layoutRef(dir, f.Layout)
			out[l] = append(out[l], layoutUse{Portfolio: p.Name, File: filepath.Base(f.File)})
		}
	}
	for _, st := range ss {
		if row := describeStrategy(s.files(), dir, st, "", nil); row.Layout != "" {
			out[row.Layout] = append(out[row.Layout], layoutUse{Strategy: st.Name, File: filepath.Base(row.Universe)})
		}
	}
	return out
}

// describeAssetLayout loads an asset layout with the assets package's
// loader and says where each field is read.
func describeAssetLayout(raw []byte, source string) assetLayoutInfo {
	info := assetLayoutInfo{File: filepath.Base(source), Fields: []layoutField{}}
	if st, err := fromYAML(raw, source); err == nil {
		info.Name, info.Record = st.Name, st.Record
	}
	if wc := wizardCatalogOf(info.Record); wc != nil {
		info.Kind = wc.Name
	}
	l, err := assets.ParseLayout(raw, source)
	if err != nil {
		info.Error = uiErr(err)
		return info
	}
	info.FileType = "delimited"
	if l.FixedWidth {
		info.FileType = "fixed_width"
	}
	cat := l.Catalog()
	for _, m := range l.Mappings() {
		info.Fields = append(info.Fields, layoutField{Field: m.Field, Label: cat.Fields[cat.Field(m.Field)].Label, Help: cat.Fields[cat.Field(m.Field)].Help, Source: mappingSource(m), Extras: mappingExtras(m)})
	}
	for _, a := range l.Attributes() {
		info.Fields = append(info.Fields, layoutField{Field: a, Label: a, Help: "attribute: a value assumptions can vary by", Source: l.AttributeSource(a), Extras: []string{}})
	}
	return info
}

type duplicateAssetLayoutReq struct {
	Source string `json:"source" path:"file"`
	Path   string `json:"path" path:"file"`
	Name   string `json:"name"`
}

// duplicateAssetLayout copies a format beside its source, with only its
// display name changed by the same writer as an edit in the layout wizard.
func (s *Server) duplicateAssetLayout(r *http.Request) (any, error) {
	return postChange(r, func(req duplicateAssetLayoutReq) (map[string]any, error) {
		if !filepath.IsAbs(req.Source) || !filepath.IsAbs(req.Path) || filepath.Dir(req.Source) != filepath.Dir(req.Path) || filepath.Ext(req.Path) != ".yaml" {
			return nil, fmt.Errorf("save the copy beside its file format")
		}
		files := s.files()
		if err := checkDestination(files, req.Path); err != nil {
			return nil, err
		}
		raw, err := files.Read(req.Source)
		if err != nil {
			return nil, err
		}
		st, err := fromYAML(raw, req.Source)
		if err != nil {
			return nil, err
		}
		st.Name = req.Name
		copied, err := patchLayout(raw, req.Source, st)
		if err != nil {
			return nil, err
		}
		if _, err := assets.ParseLayout(copied, req.Path); err != nil {
			return nil, err
		}
		if err := files.WriteNew(req.Path, copied); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
}

func (s *Server) assetLayouts(r *http.Request) (any, error) {
	out := []assetLayoutInfo{}
	if proj := s.modelPath(); proj != "" {
		uses := s.assetLayoutUses(proj)
		for _, p := range assetLayoutsIn(filepath.Dir(proj)) {
			raw, err := s.files().Read(p)
			info := assetLayoutInfo{File: filepath.Base(p), Fields: []layoutField{}}
			if err != nil {
				info.Error = uiErr(err)
			} else {
				info = describeAssetLayout(raw, p)
			}
			info.Path = p
			info.UsedBy = orUses(uses[p])
			out = append(out, info)
		}
	}
	builtin := []assetLayoutInfo{}
	fs, err := assets.BuiltinLayoutFiles()
	if err == nil {
		names := make([]string, 0, len(fs))
		for n := range fs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			info := describeAssetLayout(fs[n], n)
			info.Builtin, info.Text = true, string(fs[n])
			info.UsedBy = []layoutUse{}
			builtin = append(builtin, info)
		}
	}
	return map[string]any{"layouts": out, "builtin": builtin}, nil
}

func orUses(xs []layoutUse) []layoutUse {
	if xs == nil {
		return []layoutUse{}
	}
	return xs
}

// assetGroup is a mapping page group of a holdings record's optional
// fields (AM5a): its title, what in the file makes it apply (when: float,
// or a structure; "" always) and its fields, in page order.
type assetGroup struct {
	title, when string
	fields      []string
}

// floatingFields are the floater fields every holdings record shares.
var floatingFields = []string{"index", "spread", "cap", "floor"}

// creditFields are the credit and label fields every holdings record
// shares.
var creditFields = []string{"rating", "default_rate", "asset_class", "statement_schedule", "segment", "sba_category", "default_survival", "accrued_interest", "purchase_date"}

// vm20CreditFields are the VM-20 credit columns (US2a): the agencies'
// ratings, whether the designation is from them, and the option adjusted
// spread, read only by VM-20's default costs (a reporting basis's asset
// rules).
var vm20CreditFields = []string{"moodys_rating", "sp_rating", "fitch_rating", "dbrs_rating", "realpoint_rating", "am_best_rating", "designation_adjusted", "oas"}

// vm20Group is the VM-20 credit columns' group.
const vm20Group = "VM-20 credit"

// assetFieldGroups are each holdings record's groups. A field in none is
// drawn in "Other fields".
var assetFieldGroups = map[string][]assetGroup{
	assets.RecordBondHoldings: {
		{"Floating bonds", "float", floatingFields},
		{"Payments", "", []string{"frequency"}},
		{"Sinking funds", "", []string{"sink_start_date", "sink_amount", "sink_frequency", "sink_basis", "original_par"}},
		{"Calls", "", []string{"call_date", "call_price", "make_whole_spread"}},
		{"Credit and labels", "", creditFields},
		{vm20Group, "", vm20CreditFields},
	},
	assets.RecordMortgageHoldings: {
		{"Floating loans", "float", floatingFields},
		{"Payments and prepayment", "", []string{"io_months", "lockout_end_date", "penalty_type", "extended"}},
		{"Credit and labels", "", append(slices.Clone(creditFields), "property_type", "ltv", "dscr")},
		{vm20Group, "", []string{"oas"}},
	},
	assets.RecordStructuredHoldings: {
		{"Floating tranches", "float", floatingFields},
		{"Window", "", []string{"window_start_date", "legal_final_date"}},
		{"CMBS", "cmbs", []string{"extended"}},
		{"CLO", "clo", []string{"reinvestment_end_date", "expected_call_date"}},
		{"ABS", "abs", []string{"collateral"}},
		{"Credit and labels", "", creditFields},
		{vm20Group, "", vm20CreditFields},
	},
}

// assetFieldGroup is a holdings record's optional field's group and when
// ("", "" for a record or field in none).
func assetFieldGroup(record, name string) (string, string) {
	for _, g := range assetFieldGroups[record] {
		if slices.Contains(g.fields, name) {
			return g.title, g.when
		}
	}
	return "", ""
}
