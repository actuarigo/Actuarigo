package assets

// The PBR credit rating (US2a; VM-20 9.F.3, App2.H): Table K converts the
// NAIC-approved rating organizations' ratings and NAIC designations to a
// numeric rating 1 to 20, 21 for any rating below the table. VM-22 reads
// the same (4.D.3.a.iii, 4.D.4.a.ii), so nothing here is VM-20's alone.
//
// A holding's PBR rating (pbrOf):
//   - a commercial or agricultural mortgage: its CM category's (9.F.3.d);
//   - an NAIC designation not derived solely from agency ratings
//     (designation_adjusted Y), or one with no agency rating given: the
//     second least favorable numeric rating of the designation (9.F.3.c);
//   - else the average of the numeric ratings of its agency ratings,
//     rounded to the nearest whole number, halves up (9.F.3.b). Under the
//     letters scheme the holding's rating column is one of them, read as
//     an S&P rating; the optional columns moodys_rating, sp_rating,
//     fitch_rating, dbrs_rating, realpoint_rating and am_best_rating are
//     the others (blank: not rated by that agency). Each agency counts once;
//     an explicit S&P column takes precedence over the generic letters rating.
//
// A holding with none of these (no rating, NR, no agency rating) has no PBR
// rating: it has no NAIC designation (9.F.5, the company's net yield cap).
//
// The PBR ratings are written PBR1 to PBR21 wherever a rating is a key (a
// rating_columns file, a table's rating column): a bare 1 to 6 is an NAIC
// designation, so the two scales never collide.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/tables"
)

// pbrMax is the PBR rating of any rating below Table K (9.F.3.a).
const pbrMax = 21

// pbrKey is PBR rating n as a key: PBR1 to PBR21.
func pbrKey(n int) string { return "PBR" + strconv.Itoa(n) }

// pbrOfKey is the PBR rating a key PBR1 to PBR21 names (any case, trimmed);
// false for anything else.
func pbrOfKey(s string) (int, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if !strings.HasPrefix(s, "PBR") {
		return 0, false
	}
	n, err := strconv.Atoi(s[3:])
	if err != nil || n < 1 || n > pbrMax || s[3:] != strconv.Itoa(n) {
		return 0, false
	}
	return n, true
}

// pbrRatings are the PBR credit ratings as keys, PBR1 to PBR21: rows a
// rating_columns file may map (costRatings), never a holding's rating.
var pbrRatings = func() []string {
	out := make([]string, pbrMax)
	for i := range out {
		out[i] = pbrKey(i + 1)
	}
	return out
}()

// Table K's scales: the agencies, in the holdings' column order, then the
// NAIC designation and the commercial mortgage category.
const (
	scaleNAIC = "naic"
	scaleCM   = "cm"
)

// agencies are Table K's rating organizations: the scale's name in the
// table and the holdings column that carries its rating.
var agencies = []struct{ scale, column, label string }{
	{"moodys", "moodys_rating", "Moody's rating"},
	{"sp", "sp_rating", "S&P rating"},
	{"fitch", "fitch_rating", "Fitch rating"},
	{"dbrs", "dbrs_rating", "DBRS rating"},
	{"realpoint", "realpoint_rating", "RealPoint rating"},
	{"am_best", "am_best_rating", "AM Best rating"},
}

// belowTableK are the agency codes of a lower quality than Table K shows
// (PBR rating 21), wherever the agency's own row does not give the code.
var belowTableK = []string{"C", "D", "SD", "RD", "RS"}

// notRated are agency codes that mean the agency gives no rating.
var notRated = []string{"", "NR", "WR", "N.R."}

// creditInputs are a holding's VM-20 credit columns as read (readCredit);
// nil on a holding that gives none.
type creditInputs struct {
	agency   [6]string // agencies' ratings, in agencies order; "" not rated
	adjusted bool      // designation_adjusted: the designation is not derived solely from the agency ratings
	oas      float64   // option adjusted spread at the valuation date, when hasOAS
	hasOAS   bool
}

// creditFields are the holdings records' VM-20 credit columns (US2a), read
// by every holdings catalog beside rating.
var creditFields = func() []layout.Field {
	var out []layout.Field
	for _, a := range agencies {
		out = append(out, layout.Field{Name: a.column, Label: a.label, Kind: layout.Text,
			Help: "The holding's " + a.label + " as the agency writes it (VM-20 Table K's spelling), read only by the VM-20 default costs and spreads for the PBR credit rating: the average of the agency ratings' numeric ratings, rounded. Blank: not rated by that agency."})
	}
	return append(out,
		layout.Field{Name: "designation_adjusted", Label: "Designation not from agency ratings", Kind: layout.Switch, Default: "N",
			Help: "Y: the holding's NAIC designation is not derived solely from its agency ratings (an SVO-modeled or private designation, VM-20 9.F.3.c): its PBR credit rating is the second least favorable of the designation's. Read under the NAIC rating scheme. N or blank: the agency ratings, where given."},
		layout.Field{Name: "oas", Label: "Option adjusted spread", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "left out of the VM-20 maximum net spread adjustment", Class: "feature"},
			Help: "The holding's option adjusted spread over Treasuries at the valuation date, a decimal (0.0150 for 150 bps), read only by the VM-20 maximum net spread adjustment (9.F.1.c). Blank: the holding is left out of that calculation (the run says how many)."},
	)
}()

// readCredit reads a row's VM-20 credit columns onto b (nil when all are
// blank).
func readCredit(b *Bond, get func(string) string, num func(string) float64, errs *errList) {
	var ci creditInputs
	any := false
	for i, a := range agencies {
		if v := strings.TrimSpace(get(a.column)); v != "" {
			ci.agency[i], any = v, true
		}
	}
	if v := strings.TrimSpace(get("designation_adjusted")); v != "" {
		on, err := yamlx.ParseYesNo(v)
		if err != nil {
			errs.addf("designation_adjusted %w", err)
		}
		ci.adjusted, any = on, any || on
	}
	if get("oas") != "" {
		ci.oas, ci.hasOAS, any = num("oas"), true, true
		if math.Abs(ci.oas) > 0.5 {
			errs.addf("oas = %v looks wrong (use a decimal, e.g. 0.0150 for 150 bps)", ci.oas)
		}
	}
	if any {
		b.credit = &ci
	}
}

// tableK is VM-20 Table K as read (loadTableK).
type tableK struct {
	file   string
	byCode map[string]map[string]int // scale → normalized code → numeric rating
	naic   map[string][]int          // designation → its numeric ratings, ascending
}

// normCode is an agency code as Table K is looked up: trimmed, inner spaces
// single, upper case.
func normCode(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), " ")) }

// shippedTableK names the shipped Table K in messages.
const shippedTableK = "the shipped VM-20 Table K (tables/" + tables.TableK + ")"

// ReadsShippedTableK reports whether a run reads the shipped VM-20 Table K
// (tables.TableK in tables.Prescribed, the read in shippedTableKBytes) for
// the YAML file at path, loaded through its extends chain: an asset class's
// assumptions, a strategy file or an asset overlay whose defaults or
// spreads (an overlay's replace.defaults or replace.spreads) are method
// vm20 with pbr_rating_table blank. Every read of it is there:
// loadVM20Files and loadVM20Spreads read Table K under method vm20, the
// shipped one for a blank pbr_rating_table (loadTableK("")). XL2a's
// export lists it for a model whose classes, strategies or valuations'
// asset rules read it.
func ReadsShippedTableK(path string) bool {
	doc, _, _, err := yamlx.LoadMerged(path, nil)
	if err != nil {
		return false
	}
	text := func(n *yamlx.Node) string {
		if n == nil || n.Kind != yamlx.ScalarNode {
			return ""
		}
		if n.IsStr {
			return strings.TrimSpace(n.Str)
		}
		return strings.TrimSpace(n.Raw)
	}
	reads := func(block *yamlx.Node) bool {
		if block == nil {
			return false
		}
		method := strings.ToLower(text(block.Get("method")))
		k := text(block.Get("pbr_rating_table"))
		return (method == DefaultVM20 || method == SpreadsVM20) && (k == "" || k == "null" || k == "~")
	}
	for _, at := range []*yamlx.Node{doc, doc.Get("replace")} {
		if reads(at.Get("defaults")) || reads(at.Get("spreads")) {
			return true
		}
	}
	return false
}

// shippedTableKBytes are the shipped Table K's bytes (tables.Prescribed),
// for a blank pbr_rating_table and its hash.
func shippedTableKBytes() ([]byte, error) { return fs.ReadFile(tables.Prescribed, tables.TableK) }

// loadTableK reads a Table K file: scale,rating,pbr_rating, one row per
// scale and rating (an NAIC designation one row per numeric rating it
// spans), its header comments skipped; "" reads the shipped one.
func loadTableK(path string) (*tableK, error) {
	var r io.Reader
	name := path
	if path == "" {
		body, err := shippedTableKBytes()
		if err != nil {
			return nil, err
		}
		r, name = bytes.NewReader(body), shippedTableK
	} else {
		f, err := yamlx.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	}
	k, err := readTableK(r, name)
	if err != nil {
		return nil, err
	}
	return k, nil
}

// readTableK reads Table K from r, named name in messages.
func readTableK(r io.Reader, path string) (*tableK, error) {
	h, err := yamlx.ReadHeadedCSV(r, path, `"scale,rating,pbr_rating"`, "scale", "rating", "pbr_rating")
	if err != nil {
		return nil, err
	}
	h.Max = 3
	k := &tableK{file: path, byCode: map[string]map[string]int{}, naic: map[string][]int{}}
	scales := []string{scaleNAIC, scaleCM}
	for _, a := range agencies {
		scales = append(scales, a.scale)
	}
	var errs []error
	for {
		row, err := h.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		scale, code := strings.ToLower(strings.TrimSpace(row[0])), normCode(row[1])
		n, err := strconv.Atoi(strings.TrimSpace(row[2]))
		switch {
		case !slices.Contains(scales, scale):
			errs = append(errs, h.Errorf("line %d: scale %q is not one of %s", h.Line(), row[0], strings.Join(scales, ", ")))
			continue
		case code == "":
			errs = append(errs, h.Errorf("line %d: the rating is blank", h.Line()))
			continue
		case err != nil || n < 1 || n > pbrMax-1:
			errs = append(errs, h.Errorf("line %d: pbr_rating %q must be a whole number from 1 to %d", h.Line(), row[2], pbrMax-1))
			continue
		}
		if scale == scaleNAIC {
			k.naic[code] = append(k.naic[code], n)
			continue
		}
		m := k.byCode[scale]
		if m == nil {
			m = map[string]int{}
			k.byCode[scale] = m
		}
		if _, dup := m[code]; dup {
			errs = append(errs, h.Errorf("line %d: %s %s is given twice", h.Line(), scale, row[1]))
			continue
		}
		m[code] = n
	}
	for _, v := range k.naic {
		slices.Sort(v)
	}
	return k, errors.Join(errs...)
}

// agency is the numeric rating of an agency's code: Table K's, 21 for a
// code below the table, 0 for not rated; an error for a code it does not
// know.
func (k *tableK) agency(scale, code string) (int, error) {
	c := normCode(code)
	if n, ok := k.byCode[scale][c]; ok {
		return n, nil
	}
	switch {
	case slices.Contains(notRated, c):
		return 0, nil
	case slices.Contains(belowTableK, c):
		return pbrMax, nil
	}
	return 0, fmt.Errorf("%q is not a rating of %s in Table K (%s)", code, scale, k.file)
}

// designation is the PBR rating of an NAIC designation not derived solely
// from agency ratings: the second least favorable numeric rating it spans
// (9.F.3.c), the one it has when it spans one.
func (k *tableK) designation(d string) (int, error) {
	v := k.naic[normCode(d)]
	switch len(v) {
	case 0:
		return 0, fmt.Errorf("NAIC designation %q is not in Table K (%s)", d, k.file)
	case 1:
		return v[0], nil
	}
	return v[len(v)-2], nil
}

// ofRating is the PBR rating of a rating in scale scale (a portfolio's
// scheme, or cm): letters read as S&P's, an NAIC designation by 9.F.3.c, a
// CM category by 9.F.3.d; 0 for none (blank, NR).
func (k *tableK) ofRating(scale, rating string) (int, error) {
	switch {
	case strings.TrimSpace(rating) == "":
		return 0, nil
	case scale == RatingsCM:
		if n, ok := k.byCode[scaleCM][normCode(rating)]; ok {
			return n, nil
		}
		return 0, fmt.Errorf("commercial mortgage category %q is not in Table K (%s)", rating, k.file)
	case scale == RatingsNAIC:
		return k.designation(rating)
	case scale == RatingsLetters:
		return k.agency("sp", rating)
	}
	return 0, nil
}

// pbrOf is holding b's PBR credit rating, its rating in scheme (a
// mortgage's in cm): 0 for none (no designation, 9.F.5).
func (k *tableK) pbrOf(b *Bond, scheme string) (int, error) {
	scale := ratingScaleFor(b.Kind(), scheme)
	ci := b.credit
	if scale == RatingsCM {
		return k.ofRating(scale, b.Rating)
	}
	var nums []int
	if ci != nil {
		for i, a := range agencies {
			n, err := k.agency(a.scale, ci.agency[i])
			if err != nil {
				return 0, fmt.Errorf("%s: %w", a.column, err)
			}
			if n > 0 {
				nums = append(nums, n)
			}
		}
	}
	if scale == RatingsNAIC && strings.TrimSpace(b.Rating) != "" && (len(nums) == 0 || ci.adjusted) {
		return k.designation(b.Rating)
	}
	if scale == RatingsLetters && (ci == nil || strings.TrimSpace(ci.agency[1]) == "") {
		n, err := k.ofRating(scale, b.Rating)
		if err != nil {
			return 0, fmt.Errorf("rating: %w", err)
		}
		if n > 0 {
			nums = append(nums, n)
		}
	}
	if len(nums) == 0 {
		return 0, nil
	}
	sum := 0
	for _, n := range nums {
		sum += n
	}
	// The average rounded to the nearest whole number, halves up, in whole
	// numbers: floor((2·sum + n) / (2n)).
	return (2*sum + len(nums)) / (2 * len(nums)), nil
}

// ratingConflictNote counts holdings whose two S&P columns disagree; the
// explicit agency column is authoritative on the letters scheme.
func ratingConflictNote(bonds []Bond, scheme string) string {
	conflicts := 0
	for i := range bonds {
		b := &bonds[i]
		if ratingScaleFor(b.Kind(), scheme) == RatingsLetters && b.credit != nil &&
			strings.TrimSpace(b.Rating) != "" && strings.TrimSpace(b.credit.agency[1]) != "" && normCode(b.Rating) != normCode(b.credit.agency[1]) {
			conflicts++
		}
	}
	if conflicts == 0 {
		return ""
	}
	return fmt.Sprintf("%d holdings have conflicting S&P ratings; the explicit S&P rating is used", conflicts)
}
