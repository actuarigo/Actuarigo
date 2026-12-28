package reinsurance

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Bands. The one band calculator of the engine: given the layers on one
// amount (each a share of the band from its lower edge to its upper edge),
// it cuts the amount at every layer edge and adds up, for each band
// between two edges, the shares of the layers covering it. A band is
// over-full when its shares add up to more than 1 (all of it), with the
// rounding shareTolerance allows (0.1 + 0.2 + 0.7 is all of it). The
// per-month check of a policy's treaties (projection's checkLayers) and
// the load-time check of a line's treaty set (Ladders) both read it.

// BandLayer is one treaty's layer on a ladder.
type BandLayer struct {
	Name string
	Layer
}

// Band is the stretch of the amount between two edges of a ladder's
// layers: from Lower to Upper (math.Inf(1): no upper edge), with Total the
// shares of the layers covering it added up, and Treaties those layers
// (the ones with a share above 0), in ladder order. On a line's records
// (WithRecords) it is the policy ceding the most of the band, and a treaty
// whose share that policy does not give follows at 0; Policy is its name
// and Issued its issue date.
type Band struct {
	Lower, Upper, Total float64
	Treaties            []BandLayer
	Policy              string
	Issued              time.Time
}

// OverFull reports whether the band's shares add up to more than all of
// it.
func (b *Band) OverFull() bool { return overFull(b.Total) }

func overFull(total float64) bool { return total > 1+shareTolerance }

// Ladder is the bands of the layers' amount, one from each edge up to the
// next (the last with no upper edge), lowest first.
func Ladder(layers []BandLayer) []Band {
	layer := func(i int) Layer { return layers[i].Layer }
	edges := bandEdges(len(layers), layer, nil)
	out := make([]Band, 0, len(edges))
	for i, lo := range edges {
		b := Band{Lower: lo, Upper: upperEdge(edges, i), Total: bandTotal(len(layers), layer, lo)}
		for _, l := range layers {
			if l.Covers(lo) && l.Share > 0 {
				b.Treaties = append(b.Treaties, l)
			}
		}
		out = append(out, b)
	}
	return out
}

// OverFullBand is the lowest over-full band of n layers (layer(i) the
// i-th): from lo to hi (math.Inf(1): no upper edge), at total; ok false
// when there is none. It does not allocate for up to 32 layers.
func OverFullBand(n int, layer func(int) Layer) (lo, hi, total float64, ok bool) {
	var buf [64]float64
	edges := bandEdges(n, layer, buf[:0])
	for i, lo := range edges {
		if total := bandTotal(n, layer, lo); overFull(total) {
			return lo, upperEdge(edges, i), total, true
		}
	}
	return 0, 0, 0, false
}

// bandEdges appends the layers' edges to buf, sorted, each once: every
// lower edge, and every upper edge but none.
func bandEdges(n int, layer func(int) Layer, buf []float64) []float64 {
	for i := range n {
		l := layer(i)
		buf = append(buf, l.Lower)
		if !math.IsInf(l.Upper, 1) {
			buf = append(buf, l.Upper)
		}
	}
	slices.Sort(buf)
	return slices.Compact(buf)
}

// bandTotal is the shares of the layers covering the band from edge lo up
// to the next, added up in layer order.
func bandTotal(n int, layer func(int) Layer, lo float64) float64 {
	total := 0.0
	for i := range n {
		if l := layer(i); l.Covers(lo) {
			total += l.Share
		}
	}
	return total
}

// Covers reports whether the layer covers the band from edge lo up to the
// next.
func (l Layer) Covers(lo float64) bool { return l.Lower <= lo && lo < l.Upper }

// upperEdge is the upper edge of the band from edges[i]: the next edge, or
// none (math.Inf(1)).
func upperEdge(edges []float64, i int) float64 {
	if i+1 < len(edges) {
		return edges[i+1]
	}
	return math.Inf(1)
}

// Ladders: the load-time view of a line's treaty set. Band edges are in
// the dollars the user wrote them in:
//
//   - the coinsurance and modco layers are bands of the face;
//   - with no coinsurance or modco on the line, every YRT treaty sits on
//     one ladder of the whole net amount at risk, whatever
//     applies_to_retained says (the retained NAR is then the whole NAR);
//   - beside coinsurance or modco, the YRT treaties with
//     applies_to_retained sit on a ladder of the retained NAR (the NAR
//     times one less the coinsurance and modco shares), and those without
//     on the whole-NAR ladder, where every band also holds the coinsurance
//     and modco shares of the whole NAR (Proportional).
//
// Each treaty's share is the largest it can take for any policy: the
// largest value its quota_share rules give, or all of its layer for a
// layered treaty given none. A line with a share read from the in-force
// file, or whose treaties limited by issue date are too large together, is
// checked policy by policy instead (WithRecords, shares.go); a set given no
// records counts that share as 1, and a policy of any issue date. Recapture only lowers a share to
// zero, so the share as written is the largest a treaty ever cedes, and the
// check is exact for one policy taking each treaty's largest share; shares
// that change over time would need a check per share period. The
// coinsurance and modco shares of the whole NAR are, for each policy, the
// face ladder's shares averaged over the face (a layered coinsurance cedes
// share × the face in its layer ÷ the face): Proportional is the largest
// that average reaches at any face.
//
// Treaties that never cede the same policy in the same month are not
// compared: one applying to the in-force business only and one to new
// business only (by issue date, for one with a dated effective), and a
// treaty recaptured at a date and one taking effect in the same projection
// month or later (Months, months.go). A treaty restricted to the records naming it
// (applies_to_treaty_field) is compared with every other, as a record may
// name several.

// LadderAmount is what a ladder's bands are of.
type LadderAmount string

const (
	AmountFace        LadderAmount = "face"
	AmountNAR         LadderAmount = "net amount at risk"
	AmountRetainedNAR LadderAmount = "retained net amount at risk"
)

// TreatyLadder is one ladder of a line's treaty set: the bands of one
// amount, for the business Scope covers (ScopeInforceOnly: the policies
// in force at the valuation date; ScopeNewBusinessOnly: new issues;
// ScopeAll: both) from From (the zero time: the projection start) to To
// (zero: no end).
type TreatyLadder struct {
	Amount   LadderAmount
	Scope    Scope
	From, To time.Time
	// Proportional is the share of every dollar of the whole NAR the
	// coinsurance and modco treaties cede, on the whole-NAR ladder beside
	// them (else 0), and ProportionalTreaties each one's part of it; both
	// are in every band's Total and Treaties.
	Proportional         float64
	ProportionalTreaties []BandLayer
	Bands                []Band
	// members are the treaties on the ladder, and onRecords says it is
	// drawn on the line's records (WithRecords only).
	members   []*Treaty
	onRecords bool
}

// MaxShare is the largest share of its layer the treaty cedes for any
// policy: all of it (1) for a layered treaty given no quota_share or one
// reading its share from an unverified in-force file
// or with a rule with no value (all of the layer for its policies), else
// the largest value its quota_share rules give.
func (t *Treaty) MaxShare() float64 {
	if t.maxInforceShare != nil {
		return *t.maxInforceShare
	}
	if (t.Layered() && (!t.QuotaShareSet || t.QuotaShare.HasNoValue())) || t.QuotaShare.ReadsInforce() {
		return 1
	}
	vals := t.QuotaShare.Values()
	share := 0.0
	for _, v := range vals {
		share = math.Max(share, v)
	}
	return share
}

// ladderSpec is a ladder before its shares: its amount, business and time,
// the coinsurance and modco treaties beside it (base) and the treaties on
// it, in file order.
type ladderSpec struct {
	amount         LadderAmount
	scope          Scope
	from, to       time.Time
	base, treaties []*Treaty
}

// ladder is the ladder with each treaty at its share.
func (s *ladderSpec) ladder(share func(*Treaty) float64) TreatyLadder {
	l := TreatyLadder{Amount: s.amount, Scope: s.scope, From: s.from, To: s.to}
	l.ProportionalTreaties = proportionalShares(s.base, share)
	for _, b := range l.ProportionalTreaties {
		l.Proportional += b.Share
	}
	layers := slices.Clone(l.ProportionalTreaties)
	for _, t := range s.treaties {
		layers = append(layers, BandLayer{Name: t.Name, Layer: Layer{Lower: t.Lower(), Upper: t.Upper(), Share: share(t)}})
	}
	l.Bands = Ladder(layers)
	return l
}

// Ladders is the line's ladders (see Ladders above), for each part of the
// business and each stretch of time in which a different set of treaties
// cedes: the face ladder of the coinsurance and modco treaties, and the
// YRT treaties' ladders of the NAR.
func (ts *Treaties) Ladders() []TreatyLadder {
	if ts.recordLadders != nil {
		return slices.Clone(ts.recordLadders)
	}
	var out []TreatyLadder
	for _, newIssue := range []bool{false, true} {
		f := ts.foldOf(newIssue, nil)
		f.anyPolicy(false, (*Treaty).MaxShare)
		out = append(out, f.ladders()...)
	}
	return mergeScopes(out)
}

// ladderSpecs are the ladders of one part of the business, of the treaties
// that can take a policy of it.
func (ts *Treaties) ladderSpecs(scope Scope) []ladderSpec {
	var out []ladderSpec
	cuts := ts.cuts()
	for i, c := range cuts {
		from, to := c.date, time.Time{}
		if i+1 < len(cuts) {
			to = cuts[i+1].date
		}
		var ceding, whole, retained []*Treaty
		for _, t := range ts.Treaties {
			if !t.mayCover(scope == ScopeNewBusinessOnly) || !ts.months(t).Cedes(c.month) {
				continue
			}
			switch {
			case t.Ceding():
				ceding = append(ceding, t)
			case t.AppliesToRetained:
				retained = append(retained, t)
			default:
				whole = append(whole, t)
			}
		}
		if len(ceding) == 0 { // the retained NAR is the whole NAR
			whole, retained = append(whole, retained...), nil
			slices.SortStableFunc(whole, func(a, b *Treaty) int { return ts.index(a) - ts.index(b) })
		}
		at := func(amount LadderAmount, base, treaties []*Treaty) {
			if len(treaties) > 0 {
				out = append(out, ladderSpec{amount, scope, from, to, base, treaties})
			}
		}
		at(AmountFace, nil, ceding)
		at(AmountNAR, ceding, whole)
		at(AmountRetainedNAR, nil, retained)
	}
	return out
}

// index is the treaty's place in the file.
func (ts *Treaties) index(t *Treaty) int { return slices.Index(ts.Treaties, t) }

// proportionalShares are the coinsurance and modco treaties' shares of
// every dollar of the whole NAR for the policy whose shares add up to the
// most: a flat treaty's share; a layered one's, share × the face in its
// layer ÷ the face, largest at a face on one of the layers' edges or with
// no limit on the face (where a layer with an upper edge gives 0 and one
// without its share).
func proportionalShares(ceding []*Treaty, share func(*Treaty) float64) []BandLayer {
	if len(ceding) == 0 {
		return nil
	}
	var faces []float64
	for _, t := range ceding {
		for _, e := range []float64{t.Lower(), t.Upper()} {
			if e > 0 && !math.IsInf(e, 1) {
				faces = append(faces, e)
			}
		}
	}
	faces = append(faces, math.Inf(1))
	var best []BandLayer
	bestTotal := -1.0
	for _, face := range faces {
		shares := make([]BandLayer, 0, len(ceding))
		total := 0.0
		for _, t := range ceding {
			s := share(t)
			switch {
			case !t.Layered():
			case math.IsInf(face, 1) && math.IsInf(t.Upper(), 1):
			case math.IsInf(face, 1):
				s = 0
			default:
				s *= t.InLayer(face) / face
			}
			shares = append(shares, BandLayer{Name: t.Name, Layer: Layer{Lower: 0, Upper: math.Inf(1), Share: s}})
			total += s
		}
		if total > bestTotal {
			best, bestTotal = shares, total
		}
	}
	return best
}

// mergeScopes keeps one copy of a ladder that is the same for the in-force
// business and new business, as ScopeAll. Where only one of them has records
// (WithRecords), the same treaties' ladder is that one's.
func mergeScopes(ls []TreatyLadder) []TreatyLadder {
	var out []TreatyLadder
	used := make([]bool, len(ls))
	for i, l := range ls {
		if l.Scope != ScopeInforceOnly {
			continue
		}
		for j, nb := range ls {
			if nb.Scope == ScopeNewBusinessOnly && !used[j] && (sameLadder(l, nb) || oneOnRecords(l, nb)) {
				if nb.onRecords {
					l = nb
				}
				l.Scope, used[j] = ScopeAll, true
				break
			}
		}
		out = append(out, l)
		used[i] = true
	}
	for j, nb := range ls {
		if !used[j] {
			out = append(out, nb)
		}
	}
	return out
}

// oneOnRecords reports whether two ladders are of the same treaties and
// amount over the same time, only one of them drawn on records.
func oneOnRecords(a, b TreatyLadder) bool {
	return a.onRecords != b.onRecords && a.Amount == b.Amount && a.From.Equal(b.From) && a.To.Equal(b.To) && slices.Equal(a.members, b.members)
}

// sameLadder reports whether two ladders are of the same amount over the
// same time with the same bands and treaties.
func sameLadder(a, b TreatyLadder) bool {
	if a.Amount != b.Amount || !a.From.Equal(b.From) || !a.To.Equal(b.To) || a.Proportional != b.Proportional || len(a.Bands) != len(b.Bands) {
		return false
	}
	for i := range a.Bands {
		x, y := a.Bands[i], b.Bands[i]
		if x.Lower != y.Lower || x.Upper != y.Upper || x.Total != y.Total || !slices.Equal(x.Treaties, y.Treaties) {
			return false
		}
	}
	return true
}

// BandError is an over-full band of a line's treaty set, found when the
// file loads (CheckBands). Its message starts with the line's name, when
// it has one.
type BandError struct {
	Line   string
	Ladder *TreatyLadder
	Band   Band
}

func (e *BandError) Error() string {
	l := e.Ladder
	what := "the " + string(l.Amount)
	if l.Amount == AmountRetainedNAR {
		what = "the net amount at risk the coinsurance and modco leave the company"
	}
	band := "from " + FormatAmount(e.Band.Lower) + " up"
	if !math.IsInf(e.Band.Upper, 1) {
		band = "from " + FormatAmount(e.Band.Lower) + " to " + FormatAmount(e.Band.Upper)
	}
	if when := l.When(e.Band); when != "" {
		band += " (" + when + ")"
	}
	var parts []string
	for _, t := range e.Band.Treaties {
		if t.Share > 0 {
			parts = append(parts, t.Name+" "+percent(t.Share))
		}
	}
	fix := "Lower the shares so they add up to at most 100% in that band."
	if l.Proportional > 0 {
		fix = "Lower the shares so they add up to at most 100% in that band, or give the YRT treaties applies_to_retained: true so they cede only what the coinsurance and modco leave the company."
	}
	policy := ""
	if e.Band.Policy != "" {
		policy = " on " + e.Band.Policy
		if !e.Band.Issued.IsZero() {
			policy += ", issued " + e.Band.Issued.Format(yamlx.DateLayout)
		}
	}
	msg := fmt.Sprintf("the treaties cede more than all of %s %s — %s in total (%s)%s. %s", what, band, percent(e.Band.Total), strings.Join(parts, ", "), policy, fix)
	if e.Line == "" {
		return msg
	}
	return fmt.Sprintf("Line %q: %s", e.Line, msg)
}

// When is the business and time of bands of the ladder in words, "" for all
// of it: the policies issued before or from the dates of the treaties ceding
// those bands, where they are limited by issue date, else the ladder's part
// of the business.
func (l *TreatyLadder) When(bands ...Band) string {
	var when []string
	issued, ceded := l.issuedWords(bands), ""
	if issued != "" {
		ceded = "ceded " // the ladder's time beside the policies' own dates
	}
	switch {
	case issued != "" && l.Scope == ScopeNewBusinessOnly:
		when = append(when, "on new business issued "+issued)
	case issued != "":
		when = append(when, "on policies issued "+issued)
	case l.Scope == ScopeInforceOnly:
		when = append(when, "on the business in force at the valuation date")
	case l.Scope == ScopeNewBusinessOnly:
		when = append(when, "on new business")
	}
	if !l.From.IsZero() {
		when = append(when, ceded+"from "+l.From.Format(yamlx.DateLayout))
	}
	if !l.To.IsZero() {
		when = append(when, ceded+"until "+l.To.Format(yamlx.DateLayout))
	}
	return strings.Join(when, ", ")
}

// issuedWords are the issue dates of a policy every treaty ceding the bands
// takes: "before 2018-02-15"; "" when none is limited by issue date, or no
// policy is taken by all of them (the bands are of different policies).
func (l *TreatyLadder) issuedWords(bands []Band) string {
	var from, before time.Time
	for _, b := range bands {
		for _, bl := range b.Treaties {
			i := slices.IndexFunc(l.members, func(t *Treaty) bool { return t.Name == bl.Name })
			if i < 0 || bl.Share == 0 || !l.members[i].ScopeReadsIssueDate() {
				continue
			}
			t := l.members[i]
			if d := t.Effective.Date; t.AppliesTo == ScopeInforceOnly {
				if before.IsZero() || d.Before(before) {
					before = d
				}
			} else if d.After(from) {
				from = d
			}
		}
	}
	switch {
	case !from.IsZero() && !before.IsZero() && !from.Before(before):
		return ""
	case !from.IsZero() && !before.IsZero():
		return "from " + from.Format(yamlx.DateLayout) + " and before " + before.Format(yamlx.DateLayout)
	case !from.IsZero():
		return "on or after " + from.Format(yamlx.DateLayout)
	case !before.IsZero():
		return "before " + before.Format(yamlx.DateLayout)
	}
	return ""
}

// CheckBands checks the line's treaty set when the file loads, before any
// policy is read: in every band of every ladder (Ladders), the treaties
// may cede at most all of it. Each over-full band is a BandError, all of
// them joined, each once; line is the line's name ("" for none).
func (ts *Treaties) CheckBands(line string) error {
	var errs []error
	seen := map[string]bool{}
	ladders := ts.Ladders()
	for i := range ladders {
		for _, b := range ladders[i].Bands {
			if !b.OverFull() {
				continue
			}
			err := &BandError{Line: line, Ladder: &ladders[i], Band: b}
			if msg := err.Error(); !seen[msg] {
				seen[msg] = true
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// percent is a share as a percentage, to 4 decimals at most: "105%".
func percent(x float64) string {
	return strconv.FormatFloat(math.Round(x*1e6)/1e4, 'f', -1, 64) + "%"
}

// FormatAmount is an amount as a message shows it: its whole part with the
// thousands separated by commas, "1,000,000", then its decimals if any.
func FormatAmount(x float64) string { return grouped(x, -1) }

// FormatMoney is an amount to the cent, its thousands separated by commas:
// "100,000.00".
func FormatMoney(x float64) string { return grouped(x, 2) }

// grouped is x with prec decimals (-1: as many as it needs) and its whole
// part's thousands separated by commas.
func grouped(x float64, prec int) string {
	s := strconv.FormatFloat(math.Abs(x), 'f', prec, 64)
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	if x < 0 && strings.Trim(s, "0.") != "" {
		b.WriteByte('-')
	}
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if frac != "" {
		b.WriteString("." + frac)
	}
	return b.String()
}
