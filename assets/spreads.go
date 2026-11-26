package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Rating schemes: one per asset file, declared in ratings.scheme.
const (
	RatingsLetters = "letters" // AAA, AA, A, BBB, BB, B, CCC, NR
	RatingsNAIC    = "naic"    // NAIC designations 1 to 6
)

// RatingsCM is the commercial mortgage scale CM1 to CM5. It is not a
// ratings.scheme (a portfolio's scheme is for its securities): mortgage
// records rate in it whatever the scheme (ratingScaleFor).
const RatingsCM = "cm"

var ratingScales = map[string][]string{
	RatingsLetters: {"AAA", "AA", "A", "BBB", "BB", "B", "CCC", "NR"},
	RatingsNAIC:    {"1", "2", "3", "4", "5", "6"},
	RatingsCM:      {"CM1", "CM2", "CM3", "CM4", "CM5"},
}

// ratingScaleFor is the scale a holding kind's rating field is in
// (assumptions.HoldingKinds): mortgage records always cm, bond, structured
// and external records the portfolio's scheme.
func ratingScaleFor(kind, scheme string) string {
	if kind == "mortgages" {
		return RatingsCM
	}
	return scheme
}

// scaleWords names a scale for messages: "the letters scheme (AAA … NR)",
// "the commercial mortgage scale (CM1 … CM5)".
func scaleWords(scale string) string {
	codes := ratingScales[scale]
	span := fmt.Sprintf("(%s … %s)", codes[0], codes[len(codes)-1])
	if scale == RatingsCM {
		return "the commercial mortgage scale " + span
	}
	return "the " + scale + " scheme " + span
}

// checkRatingKey checks a rating a rule or defaults.by_rating keys on: in
// the portfolio's scheme or in the cm scale (the scales cannot collide), and
// returns it as its scale writes it. A cm key needs no scheme; a letters or
// NAIC one does, as for a holding's rating.
func checkRatingKey(scheme, rating string) (string, error) {
	if r, err := yamlx.ChoiceUpper("rating", rating, ratingScales[RatingsCM]...); err == nil {
		return r, nil
	}
	if _, ok := ratingScales[scheme]; !ok || scheme == RatingsCM {
		return "", fmt.Errorf("rating %q is not in %s, and a letters or NAIC rating needs ratings.scheme (%s or %s)",
			rating, scaleWords(RatingsCM), RatingsLetters, RatingsNAIC)
	}
	if r, err := yamlx.ChoiceUpper("rating", rating, ratingScales[scheme]...); err == nil {
		return r, nil
	}
	return "", fmt.Errorf("rating %s is in neither %s nor %s", strings.TrimSpace(rating), scaleWords(scheme), scaleWords(RatingsCM))
}

// checkRating checks rating is in scheme and returns it as the scheme
// writes it: trimmed, in upper case (aa is AA).
func checkRating(scheme, rating string) (string, error) {
	scale, ok := ratingScales[scheme]
	if !ok {
		return "", fmt.Errorf("rating %q needs ratings.scheme (%s or %s)", rating, RatingsLetters, RatingsNAIC)
	}
	r, err := yamlx.ChoiceUpper("rating", rating, scale...)
	return r, yamlx.Hint(err, "the "+scheme+" scheme")
}

// SpreadTable holds annual credit spreads over the scenario curve by rating
// and years to maturity, for new money and for repricing purchased bonds.
// A spread is linear in the years to maturity between a rating's rows and
// flat outside them.
type SpreadTable struct {
	// Rows are each rating's rows: its years to maturity, increasing, and
	// the spread at each.
	Rows     map[string]*assumptions.IndexSchedule
	Ratings  []string // in their scales' order (letters, NAIC, commercial mortgage)
	File     string
	SHA256   string
	stepRows bool

	// Long is spreads.long_term_table, or nil: the spreads graded to,
	// linearly in the projection month, reached at GradeMonths.
	Long        *SpreadTable
	GradeMonths int
	// GradeYears, when above 0, grades to Long in yearly steps instead,
	// reached in projection year GradeYears + 1 (VM-20 9.F.8: 3).
	GradeYears int
	// Nearest reads the spread at the nearest row, at most 30 years
	// (VM-20 9.F.2.c), not between rows.
	Nearest bool
	// Sources are the further files the table was built from (Table K, a
	// rating_columns file), resolved.
	Sources []string
}

// AtMonth is At at the end of projection month: with a long-term table,
// (1 − w) × this table's + w × the long-term table's, w = month /
// GradeMonths up to 1; without one, At.
func (s *SpreadTable) AtMonth(rating string, years float64, month int) (float64, bool) {
	cur, ok := s.At(rating, years)
	if s.Long == nil || !ok {
		return cur, ok
	}
	long, ok := s.Long.At(rating, years)
	if !ok {
		return 0, false
	}
	w := min(max(float64(month)/float64(s.GradeMonths), 0), 1)
	if s.GradeYears > 0 { // yearly steps: projection year y reads (y − 1) / GradeYears
		w = min(float64(max(month-1, 0)/12)/float64(s.GradeYears), 1)
	}
	return (1-w)*cur + w*long, true
}

// At returns the spread for a rating at years to maturity, and false when
// the table has no row for the rating: the first row's at or before it,
// the last row's at or past it, and between two rows
//
//	(1 − w) × the earlier row's + w × the later row's,   w = (years − earlier) / (later − earlier)
func (s *SpreadTable) At(rating string, years float64) (float64, bool) {
	r, ok := s.Rows[rating]
	if !ok {
		return 0, false
	}
	if r.Index == assumptions.IndexTenor {
		years *= 12 // a tenor schedule's coordinates are months
	}
	at, row := r.At, r.Values
	n := len(at)
	if s.Nearest {
		return row[nearestTerm(at, years)], true
	}
	if s.stepRows {
		return r.Value(years), true
	}
	if years <= at[0] {
		return row[0], true
	}
	if years >= at[n-1] {
		return row[n-1], true
	}
	k := 1
	for at[k] < years {
		k++
	}
	w := (years - at[k-1]) / (at[k] - at[k-1])
	return (1-w)*row[k-1] + w*row[k], true
}

// spreadLayout says what a spread table's layout is, for the message a file
// in another layout gets.
const spreadLayout = "a spread table has one row for each rating and years to maturity (the columns rating, years_to_maturity or tenor, and value, the value the annual spread as a decimal)"

// LoadSpreadTable reads a spread table (spreads.table or
// spreads.long_term_table, key naming which in messages): a holdings table
// (assumptions.LoadHoldingTable) whose key column is rating and whose rows
// step along years_to_maturity, its value the annual spread as a decimal
// (0.0150 for 150 bps):
//
//	rating,years_to_maturity,value
//	A,1,0.0070
//	A,5,0.0090
//	BBB,1,0.0120
//
// A rating's rows may come in any order and need not be the years another
// rating gives. Rows in the letters, NAIC and commercial mortgage scales may
// share a table: a lookup reads the rows of the rating it is given, in the
// portfolio's scheme. Between rows and outside them a spread is read as At
// says. The layout with one line per rating and the years across the top is
// refused.
func LoadSpreadTable(path, key string) (*SpreadTable, error) {
	key = "spreads." + key
	body, err := yamlx.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	if err := oldSpreadLayout(body, path, key); err != nil {
		return nil, err
	}
	rules, err := assumptions.LoadHoldingRateTable(path, key, "", []string{assumptions.IndexYearsToMaturity, assumptions.IndexTenor})
	if err != nil {
		return nil, err
	}
	if !slices.Equal(rules.Attributes(), []string{"rating"}) || len(rules.Indexes()) != 1 || (rules.Index() != assumptions.IndexYearsToMaturity && rules.Index() != assumptions.IndexTenor) {
		return nil, fmt.Errorf("%s %s: %s", key, path, spreadLayout)
	}
	given := map[string]string{} // each rating, as the file first wrote it
	errs := rules.MapCondition("rating", func(r string) (string, error) {
		code, err := anyScaleRating(r)
		if err != nil {
			return "", err
		}
		if was, dup := given[code]; dup && was != r {
			return "", fmt.Errorf("rating %s is given twice (as %s and as %s)", code, was, r)
		}
		given[code] = r
		return code, nil
	})
	errs = append(errs, rules.Validate(func(x float64) error {
		if math.Abs(x) > 0.2 {
			return fmt.Errorf("%s %s: spread %v looks wrong (use a decimal, e.g. 0.0150 for 150 bps)", key, path, x)
		}
		return nil
	})...)
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	t := &SpreadTable{Rows: map[string]*assumptions.IndexSchedule{}, File: path, SHA256: hex.EncodeToString(sum[:]), stepRows: rules.TableBetween() == "step"}
	for _, scale := range []string{RatingsLetters, RatingsNAIC, RatingsCM} {
		for _, r := range ratingScales[scale] {
			if s := rules.Schedule(assumptions.Holding{Rating: r}); s != nil {
				t.Rows[r] = &assumptions.IndexSchedule{Index: s.Index, At: s.At, Values: s.Values, Interpolate: !t.stepRows}
				t.Ratings = append(t.Ratings, r)
			}
		}
	}
	return t, nil
}

// OldSpreadLayout is the message a spread table file in the layout read
// before EF1b gets (one line for each rating with the years across the
// top), nil for a file in any other layout or one that cannot be read: the
// loader's own words, for a page that shows a spread table (key
// spreads.table or spreads.long_term_table).
func OldSpreadLayout(path, key string) error {
	body, err := yamlx.ReadFile(path)
	if err != nil {
		return nil
	}
	return oldSpreadLayout(body, path, key)
}

// oldSpreadLayout is OldSpreadLayout on the file's bytes.
func oldSpreadLayout(body []byte, path, key string) error {
	if yearsAcrossTheTop(body) {
		return fmt.Errorf("%s %s: this file has one line for each rating with the years across the top, a layout that is no longer read: %s", key, path, spreadLayout)
	}
	return nil
}

// anyScaleRating checks a spread table's rating is in one of the scales
// (letters, NAIC or commercial mortgage; they cannot collide) and returns
// it as its scale writes it: trimmed, in upper case (aa is AA).
func anyScaleRating(rating string) (string, error) {
	for _, scale := range []string{RatingsLetters, RatingsNAIC, RatingsCM} {
		if r, err := yamlx.ChoiceUpper("rating", rating, ratingScales[scale]...); err == nil {
			return r, nil
		}
	}
	return "", fmt.Errorf("it is in none of %s, %s and %s", scaleWords(RatingsLetters), scaleWords(RatingsNAIC), scaleWords(RatingsCM))
}

// yearsAcrossTheTop reports whether a spread table's bytes are in the
// layout read before spread tables were holdings tables: a header "rating"
// followed by years (rating,1,5,10,30) and one line per rating.
func yearsAcrossTheTop(body []byte) bool {
	_, rows, _, err := yamlx.TableMetadataReader(bytes.NewReader(body))
	if err != nil {
		return false
	}
	cr := yamlx.NewCSVReader(rows)
	cr.FieldsPerRecord = -1
	for {
		head, err := cr.Read()
		if err != nil {
			return false
		}
		if yamlx.CommentRecord(head) {
			continue
		}
		if len(head) < 2 || !strings.EqualFold(strings.TrimSpace(head[0]), "rating") {
			return false
		}
		for _, h := range head[1:] {
			if _, err := yamlx.ParseFinite(strings.TrimSpace(h)); err != nil {
				return false
			}
		}
		return true
	}
}
