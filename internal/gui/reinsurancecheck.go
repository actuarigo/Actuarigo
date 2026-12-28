package gui

// The engine's verdict on a line's treaty set, for the product page's
// Reinsurance section (web/pages/reinsurance.js) and the line's status
// (web/model.js lineIncomplete). The page draws what this returns and
// does no band, share-sum or over-full arithmetic of its own (SPEC_R3):
//
//	POST /api/reinsurance/check {line, files?, face?}
//
// files are the line's treaty files as the page has them, in order, each
// {path, values?}: values are a file's treaties as edited and not yet saved
// (read as the loader reads the file, reinsurance.Parse), none the file on
// disk; no files: the line's files as saved. The answer:
//
//   - errors: the engine's load errors for the line, its own words (a file
//     that does not load; the join; the treaty-set rules,
//     projection.CheckTreatySet; the bands, reinsurance's CheckBands; the
//     forms the product takes, projection.CheckTreaties), each with where
//     the page shows it: a treaty, a band of a ladder, a file, or the line;
//   - ladders: the line's ladders (reinsurance's Treaties.Ladders), each
//     band with its total share, what the company keeps of it and whether
//     it is over-full;
//   - the annuity view's share stack, and the life view's Check a policy:
//     the faces it offers, the most the company keeps on one life, and
//     with face, what each reinsurer holds of a policy of that face, each
//     amount the engine's ceding (projection.CededAt).
//
// The line's allowance overrides come from the model as saved; runs read
// the files as saved (a line with errors here is not run, lineIncomplete).

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

type reinsCheckReq struct {
	Line  string           `json:"line"`
	Files []reinsCheckFile `json:"files,omitempty"`
	Face  float64          `json:"face,omitempty"`
}

type reinsCheckFile struct {
	Path   string         `json:"path" path:"file"`
	Values map[string]any `json:"values,omitempty"`
}

// reinsMessage is one engine error and where the page shows it: next to
// Treaty, in band Band (its lower edge) of ladder Ladder, under File, or
// at the top (none of them).
type reinsMessage struct {
	Text   string   `json:"text"`
	Treaty string   `json:"treaty,omitempty"`
	Ladder *int     `json:"ladder,omitempty"`
	Band   *float64 `json:"band,omitempty"`
	File   string   `json:"file,omitempty"`
}

// reinsShare is a treaty's share on a ladder or a stack. Proportional: a
// coinsurance or modco treaty's share of every dollar of the whole NAR,
// on the whole-NAR ladder beside it.
type reinsShare struct {
	Name         string  `json:"name"`
	Share        float64 `json:"share"`
	Proportional bool    `json:"proportional,omitempty"`
	Unread       bool    `json:"unread,omitempty"` // no policy gives the share
}

// reinsBand is a band of a ladder: from Lower to Upper (nil: no upper
// edge), Total the shares covering it, Kept what the company keeps of it
// (0 when over-full), Over whether the shares add up to more than all of
// it. Filler marks the band below a ladder's lowest edge, added for the
// drawing (no treaty covers it; the engine's ladder starts at that edge).
type reinsBand struct {
	Lower    float64      `json:"lower"`
	Upper    *float64     `json:"upper"`
	Total    float64      `json:"total"`
	Kept     float64      `json:"kept"`
	Over     bool         `json:"over"`
	Filler   bool         `json:"filler,omitempty"`
	Treaties []reinsShare `json:"treaties"`
}

// reinsLadder is one ladder: Amount face, nar or retained (the NAR the
// coinsurance and modco leave the company), When the business and time
// it covers in words ("" for all of it), Kept on the retained ladder the
// share of every policy the coinsurance and modco leave the company and
// CededBelow the share they cede (nil when that varies by face or by
// policy), bands lowest first.
type reinsLadder struct {
	Amount     string      `json:"amount"`
	When       string      `json:"when"`
	Kept       *float64    `json:"kept,omitempty"`
	CededBelow *float64    `json:"ceded_below,omitempty"`
	Bands      []reinsBand `json:"bands"`
}

// reinsHeld is what each reinsurer (a treaty's reinsurer, else its name)
// holds of one policy of Face, and the company.
type reinsHeld struct {
	Face float64        `json:"face"`
	Rows []reinsHeldRow `json:"rows"`
	Kept reinsHeldRow   `json:"kept"`
}

type reinsHeldRow struct {
	Label    string   `json:"label"`
	Treaties []string `json:"treaties,omitempty"`
	Amount   float64  `json:"amount"`
	Share    float64  `json:"share"` // of the face
}

// reinsStack is the annuity view's split of every cash flow: each
// coinsurance or modco treaty's share, and the company's.
type reinsStack struct {
	Treaties []reinsShare `json:"treaties"`
	Kept     float64      `json:"kept"`
}

type reinsCheckResp struct {
	OK      bool           `json:"ok"`
	Errors  []reinsMessage `json:"errors"`
	Ladders []reinsLadder  `json:"ladders"`
	// Varies are the treaties whose share varies by policy: the ladders
	// hold their largest share, and the stack and Check a policy are not
	// drawn. OnPolicies: a share is read from the policies, so each band is
	// that of the policy ceding the most of it; Unread are the treaties
	// whose share none of them gives.
	Varies     []string    `json:"varies"`
	OnPolicies bool        `json:"on_policies,omitempty"`
	Unread     []string    `json:"unread,omitempty"`
	Stack      *reinsStack `json:"stack,omitempty"`
	Samples    []float64   `json:"samples,omitempty"`
	Most       string      `json:"most,omitempty"`
	Held       *reinsHeld  `json:"held,omitempty"`
}

func (s *Server) reinsuranceCheck(r *http.Request) (any, error) {
	req, err := decode[reinsCheckReq](r)
	if err != nil {
		return nil, err
	}
	return s.checkLineTreaties(req)
}

// Keep what the check read of the last few lines' in-force files across
// keystrokes and pages. The run always reads its own inputs. Only what was
// read from the file is reused, so changes to other shares, layer edges and
// dates are checked against the current draft.
type editorShareCache struct {
	mu    sync.Mutex
	lines []lineBounds // the last used first
}

type lineBounds struct {
	key    summaryKey
	keep   []projection.KeepRule
	stamps [2]fileStamp
	bounds reinsurance.ShareBounds
}

// maxLineBounds is the number of lines kept: Home checks every line in turn.
const maxLineBounds = 16

// same reports whether the bounds kept as b are of the same read as c's.
func (b *lineBounds) same(c *lineBounds) bool {
	return b.key == c.key && b.stamps == c.stamps && reflect.DeepEqual(b.keep, c.keep)
}

func (c *editorShareCache) check(files Files, set *projection.Settings, l projection.Line, links []reinsurance.Link) (*reinsurance.Treaties, error) {
	if l.Inforce == "" || !slices.ContainsFunc(links, func(link reinsurance.Link) bool {
		return link.Treaties.ReadsRecords() || link.Treaties.ReadsPolicyDates()
	}) {
		return runner.JoinTreatiesForLine(set, l, links, nil)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	at := lineBounds{key: summaryKey{l.Inforce, l.InforceLayout, l.Product, l.AllowDuplicateIDs}, keep: l.KeepRecords}
	stamps := func() ([2]fileStamp, bool) {
		var result [2]fileStamp
		for i, path := range []string{l.Inforce, l.InforceLayout} {
			fi, err := files.Stat(path)
			if err != nil {
				return result, false
			}
			result[i] = stampOf(fi)
			if !result[i].settled(time.Now()) {
				return result, false
			}
		}
		return result, true
	}
	before, ok := stamps()
	if !ok {
		return runner.JoinTreatiesForLine(set, l, links, nil)
	}
	at.stamps = before
	if i := slices.IndexFunc(c.lines, func(b lineBounds) bool { return b.same(&at) }); i >= 0 {
		at.bounds = c.lines[i].bounds
	}
	ts, err := runner.JoinTreatiesForLine(set, l, links, &at.bounds)
	if after, ok := stamps(); !ok || before != after {
		// Do not display a cached verdict for files replaced during the check.
		return runner.JoinTreatiesForLine(set, l, links, nil)
	}
	// The line's older reads give way to this one.
	c.lines = slices.DeleteFunc(c.lines, func(b lineBounds) bool { return b.key == at.key && reflect.DeepEqual(b.keep, at.keep) })
	c.lines = slices.Insert(c.lines, 0, at)
	c.lines = c.lines[:min(len(c.lines), maxLineBounds)]
	return ts, err
}

// checkLineTreaties is POST /api/reinsurance/check's answer.
func (s *Server) checkLineTreaties(req reinsCheckReq) (*reinsCheckResp, error) {
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	lines, err := projectionLines(model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == req.Line })
	if i < 0 {
		return nil, fmt.Errorf("the model has no product %q", req.Line)
	}
	line := lines[i]
	dir := filepath.Dir(model)
	// The line's allowance overrides, by file, from the projection as the
	// run reads it (none when it does not load: its errors are the run's).
	source := projection.Line{Name: line.Name, Product: line.Product}
	overrides := map[string]map[string]assumptions.Varying[[]float64]{}
	set := &projection.Settings{}
	if loaded, err := projection.LoadSettings(model); err == nil {
		set = &loaded
		for _, l := range set.Lines {
			if l.Name == line.Name {
				source = l
				for _, f := range l.Reinsurance {
					overrides[cleanPath(f.Path)] = f.AllowanceOverrides
				}
			}
		}
	}
	files := req.Files
	if files == nil {
		for _, p := range treatyPaths(line.Reinsurance) {
			files = append(files, reinsCheckFile{Path: resolve(dir, p)})
		}
	}
	out := &reinsCheckResp{Errors: []reinsMessage{}, Ladders: []reinsLadder{}, Varies: []string{}}
	sch, err := schemaFor(docReinsurance)
	if err != nil {
		return nil, err
	}
	var links []reinsurance.Link
	var unfinished []reinsMessage
	for _, f := range files {
		if !filepath.IsAbs(f.Path) {
			return nil, errors.New("internal error: path must be absolute")
		}
		var ts *reinsurance.Treaties
		if f.Values == nil {
			ts, err = reinsurance.Load(f.Path)
		} else {
			var text []byte
			if text, err = emitGeneric(sch, f.Values, filepath.Dir(f.Path)); err == nil {
				if len(text) > yamlx.MaxYAMLBytes {
					err = fmt.Errorf("%s: %w", f.Path, yamlx.OverLimit("size", "more than "+fmt.Sprint(yamlx.MaxYAMLBytes>>20)+" MB", fmt.Sprint(yamlx.MaxYAMLBytes>>20)+" MB", "a YAML input is settings, not data"))
				} else {
					ts, err = reinsurance.Parse(text, f.Path)
				}
			}
		}
		if err != nil {
			for _, msg := range uiTexts(err) {
				out.Errors = append(out.Errors, reinsMessage{Text: msg, File: f.Path})
			}
			continue
		}
		// Keys that do not go together, one read per policy: the file loads
		// and the run stops. Listed, and the rest of the check goes on.
		for _, t := range ts.Treaties {
			for _, msg := range uiTexts(t.Unfinished()) {
				unfinished = append(unfinished, reinsMessage{Text: msg, Treaty: t.Name})
			}
		}
		links = append(links, reinsurance.Link{Treaties: ts, AllowanceOverrides: overrides[cleanPath(f.Path)], OverridesFile: set.SourceFile})
	}
	if len(out.Errors) > 0 || len(links) == 0 {
		out.Errors = append(out.Errors, unfinished...)
		out.OK = len(out.Errors) == 0
		return out, nil
	}
	// The run's own check of the line's set, and the forms its product
	// takes, as the run words them (runner.checkLineBasis).
	ts, err := s.treatyShares.check(s.files(), set, source, links)
	if ts != nil {
		if ferr := projection.CheckTreaties(line.Product, ts); ferr != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", ts.SourceFile, ferr))
		}
	}
	ladders := []reinsurance.TreatyLadder{}
	if ts != nil {
		ladders = ts.Ladders()
	}
	out.Errors = append(placeErrors(err, ladders), unfinished...)
	out.OK = len(out.Errors) == 0
	if ts == nil {
		return out, nil
	}
	for _, t := range ts.Treaties {
		if t.QuotaShareSet && (t.QuotaShare.ReadsInforce() || !t.QuotaShare.IsFlat()) {
			out.Varies = append(out.Varies, t.Name)
		}
	}
	out.OnPolicies, out.Unread = ts.OnRecords(), ts.UnreadShares()
	for i := range ladders {
		out.Ladders = append(out.Ladders, ladderOf(&ladders[i], ts, line.Product))
	}
	if len(out.Varies) > 0 {
		return out, nil
	}
	if viewOf(line.Product) == "annuity" {
		out.Stack = stackOf(ts, line.Product)
		return out, nil
	}
	out.Samples = sampleFaces(ts, line.Product)
	out.Most = mostKeptText(ts, line.Product)
	if req.Face > 0 {
		out.Held = heldAt(ts, line.Product, req.Face)
	}
	return out, nil
}

// cleanPath is a path as compared between the model and the page.
func cleanPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return filepath.Clean(p)
}

// placeErrors is each error of a joined error (its leaves) with where the
// page shows it: a band error at its band, a treaty-set error at its
// treaty, the others for the line.
func placeErrors(err error, ladders []reinsurance.TreatyLadder) []reinsMessage {
	out := []reinsMessage{}
	var walk func(error)
	walk = func(err error) {
		if err == nil {
			return
		}
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			for _, e := range j.Unwrap() {
				walk(e)
			}
			return
		}
		m := reinsMessage{Text: uiErr(err)}
		var be *reinsurance.BandError
		var se *projection.TreatySetError
		switch {
		case errors.As(err, &be):
			for i := range ladders {
				l := &ladders[i]
				if l.Amount == be.Ladder.Amount && l.Scope == be.Ladder.Scope && l.From.Equal(be.Ladder.From) && l.To.Equal(be.Ladder.To) {
					m.Ladder, m.Band = &i, &be.Band.Lower
					break
				}
			}
		case errors.As(err, &se):
			m.Treaty = se.Treaty
		default:
			for _, msg := range uiTexts(err) {
				out = append(out, reinsMessage{Text: msg})
			}
			return
		}
		out = append(out, m)
	}
	walk(err)
	return out
}

// ladderOf is a ladder as the page draws it: below its lowest edge, a band
// the treaties leave the company whole.
func ladderOf(l *reinsurance.TreatyLadder, ts *reinsurance.Treaties, product string) reinsLadder {
	out := reinsLadder{Amount: map[reinsurance.LadderAmount]string{reinsurance.AmountFace: "face", reinsurance.AmountNAR: "nar",
		reinsurance.AmountRetainedNAR: "retained"}[l.Amount], When: l.When(l.Bands...), Bands: []reinsBand{}}
	if l.Amount == reinsurance.AmountRetainedNAR {
		if out.Kept = retainedShare(ts, product); out.Kept != nil {
			below := 1 - *out.Kept
			out.CededBelow = &below
		}
	}
	proportional := map[string]bool{}
	for _, p := range l.ProportionalTreaties {
		proportional[p.Name] = true
	}
	if len(l.Bands) > 0 && l.Bands[0].Lower > 0 {
		up := l.Bands[0].Lower
		out.Bands = append(out.Bands, reinsBand{Upper: &up, Kept: 1, Filler: true, Treaties: []reinsShare{}})
	}
	for _, b := range l.Bands {
		rb := reinsBand{Lower: b.Lower, Total: b.Total, Kept: math.Max(0, 1-b.Total), Over: b.OverFull(), Treaties: []reinsShare{}}
		if !math.IsInf(b.Upper, 1) {
			up := b.Upper
			rb.Upper = &up
		}
		for _, t := range b.Treaties {
			rb.Treaties = append(rb.Treaties, reinsShare{Name: t.Name, Share: t.Share, Proportional: proportional[t.Name], Unread: slices.Contains(ts.UnreadShares(), t.Name)})
		}
		out.Bands = append(out.Bands, rb)
	}
	return out
}

// retainedShare is the share of every policy the coinsurance and modco
// treaties leave the company, as the engine cedes them (CededAt on an
// amount of 1), when each cedes a flat share of the whole policy; nil when
// one has a band edge (the share then depends on the face).
func retainedShare(ts *reinsurance.Treaties, product string) *float64 {
	if slices.ContainsFunc(ts.Treaties, func(t *reinsurance.Treaty) bool { return t.Ceding() && t.Layered() }) {
		return nil
	}
	kept := 1 - cedingAt(ts, product, 1)
	return &kept
}

// cedingAt is what the coinsurance and modco treaties cede of a policy of
// an amount, as the engine cedes it (projection.CededAt).
func cedingAt(ts *reinsurance.Treaties, product string, amount float64) float64 {
	ceded, _ := projection.CededAt(ts, product, amount)
	out := 0.0
	for k, t := range ts.Treaties {
		if t.Ceding() {
			out += ceded[k]
		}
	}
	return out
}

// stackOf is the annuity view's share stack: what the engine cedes of
// every 1 of a cash flow (CededAt), by treaty, and what the company keeps.
func stackOf(ts *reinsurance.Treaties, product string) *reinsStack {
	ceded, kept := projection.CededAt(ts, product, 1)
	out := &reinsStack{Treaties: []reinsShare{}, Kept: math.Max(0, kept)}
	for k, t := range ts.Treaties {
		if t.Ceding() {
			out.Treaties = append(out.Treaties, reinsShare{Name: t.Name, Share: ceded[k]})
		}
	}
	return out
}

// Check a policy (the life view): an illustration at issue, the amount at
// risk taken as the face, each treaty at its share (no share varies by
// policy here). What each treaty cedes and the company keeps is the
// engine's, projection.CededAt (the ceding of a month of a projection,
// TestCededAtIsTheProjection); this page chooses only the faces it shows.

// heldAt is what each reinsurer holds of a policy of a face, and the
// company (CededAt, each reinsurer's treaties together).
func heldAt(ts *reinsurance.Treaties, product string, face float64) *reinsHeld {
	ceded, kept := projection.CededAt(ts, product, face)
	share := func(a float64) float64 {
		if face == 0 {
			return 0
		}
		return a / face
	}
	out := &reinsHeld{Face: face, Rows: []reinsHeldRow{}}
	for i, t := range ts.Treaties {
		label := t.Name
		if t.Reinsurer != "" {
			label = t.Reinsurer
		}
		j := slices.IndexFunc(out.Rows, func(r reinsHeldRow) bool { return r.Label == label })
		if j < 0 {
			out.Rows = append(out.Rows, reinsHeldRow{Label: label})
			j = len(out.Rows) - 1
		}
		out.Rows[j].Treaties = append(out.Rows[j].Treaties, t.Name)
		out.Rows[j].Amount += ceded[i]
	}
	for j := range out.Rows {
		out.Rows[j].Share = share(out.Rows[j].Amount)
	}
	out.Kept = reinsHeldRow{Label: "You", Amount: kept, Share: share(kept)}
	return out
}

// edgesOnFace are the faces at which a treaty's band starts or ends: the
// edges of the engine's ladders of the face and of the whole NAR (the NAR
// taken as the face), and for its ladders of the retained NAR the face
// whose retained amount (the face less what the engine's coinsurance and
// modco cede of it) reaches the edge, found by bisection.
func edgesOnFace(ts *reinsurance.Treaties, product string) []float64 {
	var out []float64
	for _, l := range ts.Ladders() {
		for _, b := range l.Bands {
			for _, e := range []float64{b.Lower, b.Upper} {
				if !(e > 0) || math.IsInf(e, 1) {
					continue
				}
				if l.Amount == reinsurance.AmountRetainedNAR {
					var ok bool
					if e, ok = faceRetaining(ts, product, e); !ok {
						continue
					}
				}
				out = append(out, e)
			}
		}
	}
	sort.Float64s(out)
	return slices.Compact(out)
}

// faceRetaining is the face of which the coinsurance and modco leave the
// company the amount; false when no face does (they cede all of it).
func faceRetaining(ts *reinsurance.Treaties, product string, amount float64) (float64, bool) {
	left := func(f float64) float64 { return f - cedingAt(ts, product, f) }
	lo, hi := amount, amount
	for left(hi) < amount {
		if hi *= 2; hi > 1e15 {
			return 0, false
		}
	}
	for range 200 {
		mid := (lo + hi) / 2
		if left(mid) < amount {
			lo = mid
		} else {
			hi = mid
		}
		if hi-lo <= 1e-9*hi {
			break
		}
	}
	return math.Round(hi*1e6) / 1e6, true
}

// mostKeptText is the line under the ladder: the most the company keeps on
// any one life (the engine's kept amount at each edge), or the share it
// keeps above the top edge when it keeps a share of every dollar there (no
// maximum).
func mostKeptText(ts *reinsurance.Treaties, product string) string {
	edges := edgesOnFace(ts, product)
	top := 0.0
	if len(edges) > 0 {
		top = edges[len(edges)-1]
	}
	keptAt := func(f float64) float64 { _, k := projection.CededAt(ts, product, f); return k }
	far := math.Max(top, 1) * 10
	if slope := (keptAt(far*2) - keptAt(far)) / far; slope > 1e-9 {
		above := ""
		if top > 0 {
			above = " above " + amountText(top)
		}
		return "No maximum: you keep " + shareWord(slope) + " of every policy" + above
	}
	most := 0.0
	for _, e := range edges {
		most = math.Max(most, keptAt(e))
	}
	return "The most you keep on any one life: " + amountText(most)
}

// sampleFaces are the faces Check a policy offers: either side of each
// edge, rounded to a figure that reads well.
func sampleFaces(ts *reinsurance.Treaties, product string) []float64 {
	edges := edgesOnFace(ts, product)
	if len(edges) == 0 {
		return []float64{100000, 1000000}
	}
	nice := func(x float64) float64 {
		p := math.Pow(10, math.Floor(math.Log10(x)))
		return math.Round(x/p*2) / 2 * p
	}
	out := []float64{nice(edges[0] / 2)}
	for i, e := range edges {
		next := e * 3
		if i+1 < len(edges) {
			next = edges[i+1]
		}
		if e*2 > next {
			out = append(out, nice((e+next)/2))
		} else {
			out = append(out, nice(e*2))
		}
	}
	out = append(out, nice(edges[len(edges)-1]*1.5))
	out = slices.DeleteFunc(out, func(x float64) bool { return !(x > 0) })
	sort.Float64s(out)
	return slices.Compact(out)
}

// amountText is an amount to the cent at most, its thousands separated by
// commas: "1,000,000", "1,234.5".
func amountText(x float64) string {
	s := reinsurance.FormatMoney(x)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		s = "0"
	}
	return s
}
