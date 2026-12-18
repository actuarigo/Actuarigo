package assets

// VM-20's prescribed gross spreads for reinvestment purchases (US2a; VM-20
// 9.F.8.a–c, 7.E.1.d; VM-22 4.D.4.a.ii), through the strategy's spread
// keys (spreads:, in an asset file, a strategy file or an asset overlay).
// Valuation basis: VM-20 (and VM-22) prescribed asset assumptions; regime:
// US statutory. These calculations have not been vetted. Do not rely on
// them for valuation reporting. (VM20Unvetted, in the config's warnings.)
//
//	spreads:
//	  method: vm20
//	  table: table_f_g.csv                 # NAIC Tables F and G, this close's; blank: none
//	  long_term_table: table_h_i.csv       # NAIC Tables H and I; blank: F and G throughout
//	  pbr_rating_table:                    # blank: the shipped Table K (tables/USA_Assets/vm20_table_k.csv)
//	  rating_columns: pbr_rows.csv         # optional, as defaults'
//
// The tables are the default costs' (rating, wal_at_valuation, spread).
// A purchase's spread is read for its rating's PBR credit rating (Table K:
// a letters rating as S&P's, an NAIC designation its second least
// favorable, 9.F.3.c) at its term, the nearest WAL in the table, at most
// 30: the current benchmark in projection year one, the long-term from year
// four, linear in yearly steps between (SpreadTable.GradeYears 3,
// Nearest). The table is today's SpreadTable, keyed by the scheme's
// ratings, so the templates, purchases and repricing read it unchanged,
// and by each PBR credit rating's key (PBR1 to PBR21, on the same terms),
// which a template rated by its PBR credit rating reads.
// Swap spreads (9.F.8.d) are not built: no projected asset reads a swap
// curve.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// SpreadsVM20 is spreads.method vm20.
const SpreadsVM20 = "vm20"

// vm20GradeYears are the years over which VM-20's spreads grade from the
// current to the long-term benchmark (9.F.8.c): reached in year four.
const vm20GradeYears = 3

// loadVM20Spreads reads spreads under method vm20 for a portfolio rated in
// scheme, its paths resolved by resolve.
func loadVM20Spreads(sp *spreadsFile, scheme string, resolve func(string) string) (*SpreadTable, errList) {
	var errs errList
	file := func(p *string) string {
		if p == nil || strings.TrimSpace(*p) == "" {
			return ""
		}
		return resolve(strings.TrimSpace(*p))
	}
	cur, long, kpath, cpath := file(sp.Table), file(sp.LongTermTable), file(sp.PBRRatingTable), file(sp.RatingColumns)
	if sp.GradeMonths != nil {
		errs.addf("spreads.grade_months is not read under spreads.method: %s: the spreads grade in yearly steps to the long-term table by projection year four (VM-20 9.F.8.c); remove it", SpreadsVM20)
	}
	switch {
	case len(errs) > 0:
		return nil, errs
	case cur == "": // no table is none: each template gives its own spread
		return nil, nil
	case scheme == "":
		errs.addf("spreads.table is by rating, so give ratings.scheme")
		return nil, errs
	}
	read := func(key, path string) (*assumptions.HoldingRules[float64], string) {
		if path == "" {
			return nil, ""
		}
		body, err := yamlx.ReadFile(path)
		if err != nil {
			errs.addf("spreads.%s: %w", key, err)
			return nil, ""
		}
		_, _, check := vm20TableShape("spreads", key, path)
		t, err := assumptions.LoadHoldingRateTable(path, "spreads."+key, "spread", []string{assumptions.IndexWALAtValuation})
		if err == nil && t.Index() != assumptions.IndexWALAtValuation {
			err = fmt.Errorf("spreads.%s %s: the table's rows are by WAL: give it the column %s", key, path, assumptions.IndexWALAtValuation)
		}
		if err == nil {
			err = errors.Join(t.Validate(check)...)
		}
		if err != nil {
			errs = append(errs, err)
			return nil, ""
		}
		sum := sha256.Sum256(body)
		return &t, hex.EncodeToString(sum[:])
	}
	ct, csum := read("table", cur)
	lt, lsum := read("long_term_table", long)
	var tk *tableK
	var sources []string
	{
		var err error // blank: the shipped Table K
		if tk, err = loadTableK(kpath); err != nil {
			errs.addf("spreads.pbr_rating_table: %w", err)
		}
		if kpath != "" {
			sources = append(sources, kpath)
		}
	}
	var columns map[string]string
	if cpath != "" {
		var err error
		if columns, err = readRatingColumns(cpath, "spreads.rating_columns", pbrRatings); err != nil {
			errs = append(errs, err)
		}
		sources = append(sources, cpath)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	// Each scheme rating's rows, through its PBR credit rating.
	type rows struct{ cur, long *assumptions.IndexSchedule }
	byRating := map[string]rows{}
	var ratings []string
	var terms []float64
	for _, r := range ratingScales[scheme] {
		n, err := tk.ofRating(scheme, r)
		if err != nil || n == 0 {
			continue // NR: no PBR credit rating
		}
		row, ok := columns[pbrKey(n)]
		if !ok {
			row = pbrKey(n)
		}
		h := assumptions.Holding{Rating: row}
		x := rows{cur: ct.Schedule(h)}
		if lt != nil {
			x.long = lt.Schedule(h)
		}
		if x.cur == nil || lt != nil && x.long == nil {
			continue // no row: a template of the rating gives its own spread
		}
		byRating[r] = x
		ratings = append(ratings, r)
		terms = append(terms, x.cur.At...)
		if x.long != nil {
			terms = append(terms, x.long.At...)
		}
	}
	slices.Sort(terms)
	terms = slices.Compact(terms)
	if len(ratings) == 0 {
		// A typed table with no row any rating reads: a mistake in the
		// table or in rating_columns, not a blank input.
		errs.addf("spreads.table %s: no rating of the %s scheme reads a row of it (each reads the row of its PBR credit rating, PBR1 to PBR%d, or the row the rating reading names)", cur, scheme, pbrMax)
		return nil, errs
	}
	build := func(path, sum string, long bool) *SpreadTable {
		t := &SpreadTable{Rows: map[string]*assumptions.IndexSchedule{}, Ratings: ratings, File: path, SHA256: sum, Nearest: true}
		for _, r := range ratings {
			s := byRating[r].cur
			if long {
				s = byRating[r].long
			}
			v := make([]float64, len(terms))
			for i, term := range terms {
				v[i] = nearestWAL(s, term)
			}
			t.Rows[r] = &assumptions.IndexSchedule{Index: s.Index, At: terms, Values: v}
		}
		return t
	}
	// Each PBR credit rating's rows too, under its key (PBR1 to PBR21): what
	// a template rated by its PBR credit rating reads, on the rating's own
	// terms (its table rows), so a purchase reads its own rating's nearest
	// WAL, not a term another rating's rows add.
	byPBR := map[string]rows{}
	for _, key := range pbrRatings {
		row, ok := columns[key]
		if !ok {
			row = key
		}
		h := assumptions.Holding{Rating: row}
		x := rows{cur: ct.Schedule(h)}
		if lt != nil {
			x.long = lt.Schedule(h)
		}
		if x.cur != nil && (lt == nil || x.long != nil) {
			byPBR[key] = x
		}
	}
	withPBR := func(t *SpreadTable, long bool) *SpreadTable {
		for _, key := range pbrRatings {
			x, ok := byPBR[key]
			if !ok {
				continue
			}
			s := x.cur
			if long {
				s = x.long
			}
			t.Rows[key] = &assumptions.IndexSchedule{Index: s.Index, At: s.At, Values: s.Values}
		}
		return t
	}
	out := withPBR(build(cur, csum, false), false)
	out.Sources = sources
	if lt != nil {
		out.Long, out.GradeYears, out.GradeMonths = withPBR(build(long, lsum, true), true), vm20GradeYears, 12*vm20GradeYears
	}
	return out, nil
}
