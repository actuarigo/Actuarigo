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
// (the ones with a share above 0), in ladder order.
type Band struct {
	Lower, Upper, Total float64
	Treaties            []BandLayer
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
// largest value its quota_share rules give (a share read from the
// in-force file counts as all of it, 1), or all of its
// layer for a layered treaty given none. Recapture only lowers a share to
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
// business only, and a treaty recaptured at a date and one taking effect
// on or after it. A treaty restricted to the records naming it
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
}

// MaxShare is the largest share of its layer the treaty cedes for any
// policy: all of it (1) for a layered treaty given no quota_share or one
// reading its share from the in-force file (a record may hold any share)
// or with a rule with no value (all of the layer for its policies), else
// the largest value its quota_share rules give.
func (t *Treaty) MaxShare() float64 {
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

// bandLayer is the treaty's layer at its largest share.
func (t *Treaty) bandLayer() BandLayer {
	return BandLayer{Name: t.Name, Layer: Layer{Lower: t.Lower(), Upper: t.Upper(), Share: t.MaxShare()}}
}

// Ladders is the line's ladders (see Ladders above), for each part of the
// business and each stretch of time in which a different set of treaties
// cedes: the face ladder of the coinsurance and modco treaties, and the
// YRT treaties' ladders of the NAR.
func (ts *Treaties) Ladders() []TreatyLadder {
	var out []TreatyLadder
	for _, scope := range []Scope{ScopeInforceOnly, ScopeNewBusinessOnly} {
		cuts := ts.dateCuts()
		for i := 0; i <= len(cuts); i++ {
			var from, to time.Time
			if i > 0 {
				from = cuts[i-1]
			}
			if i < len(cuts) {
				to = cuts[i]
			}
			var ceding, whole, retained []*Treaty
			for _, t := range ts.Treaties {
				if !t.Covers(scope == ScopeNewBusinessOnly) || !t.cedesAt(from) {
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
			at := func(amount LadderAmount, base []BandLayer, treaties []*Treaty) {
				if len(treaties) == 0 {
					return
				}
				l := TreatyLadder{Amount: amount, Scope: scope, From: from, To: to}
				layers := slices.Clone(base)
				for _, b := range base {
					l.Proportional += b.Share
				}
				l.ProportionalTreaties = base
				for _, t := range treaties {
					layers = append(layers, t.bandLayer())
				}
				l.Bands = Ladder(layers)
				out = append(out, l)
			}
			at(AmountFace, nil, ceding)
			at(AmountNAR, proportionalShares(ceding), whole)
			at(AmountRetainedNAR, nil, retained)
		}
	}
	return mergeScopes(out)
}

// index is the treaty's place in the file.
func (ts *Treaties) index(t *Treaty) int { return slices.Index(ts.Treaties, t) }

// dateCuts are the dates at which a treaty starts or stops ceding (an
// effective date, a recapture date), sorted, each once.
func (ts *Treaties) dateCuts() []time.Time {
	var cuts []time.Time
	for _, t := range ts.Treaties {
		if t.Effective != nil && !t.Effective.ValuationDate {
			cuts = append(cuts, t.Effective.Date)
		}
		if !t.RecaptureDate.IsZero() {
			cuts = append(cuts, t.RecaptureDate)
		}
	}
	slices.SortFunc(cuts, time.Time.Compare)
	return slices.CompactFunc(cuts, time.Time.Equal)
}

// cedesAt reports whether the treaty cedes from the date at (zero: the
// projection start) up to the next cut: in effect by then, not yet
// recaptured at a date. A treaty recaptured after a policy year may still
// cede a policy issued later, so it counts as ceding.
func (t *Treaty) cedesAt(at time.Time) bool {
	if e := t.Effective; e != nil && !e.ValuationDate && e.Date.After(at) {
		return false
	}
	return t.RecaptureDate.IsZero() || t.RecaptureDate.After(at)
}

// proportionalShares are the coinsurance and modco treaties' shares of
// every dollar of the whole NAR for the policy whose shares add up to the
// most: a flat treaty's share; a layered one's, share × the face in its
// layer ÷ the face, largest at a face on one of the layers' edges or with
// no limit on the face (where a layer with an upper edge gives 0 and one
// without its share).
func proportionalShares(ceding []*Treaty) []BandLayer {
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
			s := t.MaxShare()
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
// business and new business, as ScopeAll.
func mergeScopes(ls []TreatyLadder) []TreatyLadder {
	var out []TreatyLadder
	used := make([]bool, len(ls))
	for i, l := range ls {
		if l.Scope != ScopeInforceOnly {
			continue
		}
		for j, nb := range ls {
			if nb.Scope == ScopeNewBusinessOnly && !used[j] && sameLadder(l, nb) {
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
	var when []string
	switch l.Scope {
	case ScopeInforceOnly:
		when = append(when, "on the business in force at the valuation date")
	case ScopeNewBusinessOnly:
		when = append(when, "on new business")
	}
	if !l.From.IsZero() {
		when = append(when, "from "+l.From.Format(yamlx.DateLayout))
	}
	if !l.To.IsZero() {
		when = append(when, "until "+l.To.Format(yamlx.DateLayout))
	}
	if len(when) > 0 {
		band += " (" + strings.Join(when, ", ") + ")"
	}
	parts := make([]string, len(e.Band.Treaties))
	for i, t := range e.Band.Treaties {
		parts[i] = t.Name + " " + percent(t.Share)
	}
	fix := "Lower the shares so they add up to at most 100% in that band."
	if l.Proportional > 0 {
		fix = "Lower the shares so they add up to at most 100% in that band, or give the YRT treaties applies_to_retained: true so they cede only what the coinsurance and modco leave the company."
	}
	msg := fmt.Sprintf("the treaties cede more than all of %s %s — %s in total (%s). %s", what, band, percent(e.Band.Total), strings.Join(parts, ", "), fix)
	if e.Line == "" {
		return msg
	}
	return fmt.Sprintf("Line %q: %s", e.Line, msg)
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
