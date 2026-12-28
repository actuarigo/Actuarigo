package gui

// Experience assumptions › Mortality (SPEC_V8): what a mortality table
// file is, read by the engine's table reader (GET /api/table/describe),
// and the block's read-back (describers["mortality"]): the table,
// the improvement, the scale and the addition in one sentence, each read
// through the loader (assumptions.LoadSelectUltimateCSV,
// assumptions.ReadImprovement). The section is mortalitySection (layout.go);
// its improvement rows are web/mortality.js.

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// The worked example's life: age 70 in 2030 (the formula block's).
const (
	exampleAge  = 70
	exampleYear = 2030
)

// tableDescribed is what a table file is, in words, or why it can't be read.
type tableDescribed struct {
	Text  string `json:"text"`
	Error string `json:"error,omitempty"`
}

// tableDescribe answers GET /api/table/describe?path=: a mortality table
// read by the engine's reader, put in words (tableWords).
func (s *Server) tableDescribe(r *http.Request) (any, error) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		return nil, errors.New("path: give a table file")
	}
	t, err := assumptions.LoadSelectUltimateCSV(path)
	if err != nil {
		return tableDescribed{Error: uiErr(err)}, nil
	}
	return tableDescribed{Text: tableWords(t.Shape())}, nil
}

// keyWords are a table's key columns in words: "sex", "sex and smoker
// status", "sex, smoker status and underwriting class".
func keyWords(keys []string) string {
	names := map[string]string{"sex": "sex", "smoker": "smoker status", "uw_class": "underwriting class"}
	var ws []string
	for _, k := range keys {
		if n, ok := names[k]; ok {
			ws = append(ws, n)
		} else {
			ws = append(ws, k)
		}
	}
	return andList(ws)
}

// andList joins words: "a", "a and b", "a, b and c".
func andList(ws []string) string {
	switch len(ws) {
	case 0:
		return ""
	case 1:
		return ws[0]
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// tableWords is what a table holds: "Select and ultimate, 15-year select
// period, by sex. Issue ages 30 to 95. Each policy reads its own sex.", or
// "Ultimate only. Ages 0 to 120. One set of rates for every policy."
func tableWords(s assumptions.TableShape) string {
	var b strings.Builder
	if s.SelectPeriod > 0 {
		b.WriteString("Select and ultimate, " + strconv.Itoa(s.SelectPeriod) + "-year select period")
	} else {
		b.WriteString("Ultimate only")
	}
	if len(s.Keys) > 0 {
		b.WriteString(", by " + keyWords(s.Keys))
	}
	b.WriteString(". ")
	if s.SelectPeriod > 0 {
		b.WriteString("Issue ages " + strconv.Itoa(s.FirstAge) + " to " + strconv.Itoa(s.MaxAge) + ", rates to age " + strconv.Itoa(s.LastAge) + ". ")
	} else {
		b.WriteString("Ages " + strconv.Itoa(s.FirstAge) + " to " + strconv.Itoa(s.MaxAge) + ". ")
	}
	if len(s.Keys) > 0 {
		b.WriteString("Each policy reads its own " + keyWords(s.Keys) + ".")
	} else {
		b.WriteString("One set of rates for every policy.")
	}
	return b.String()
}

// mortalityKeys are the block's fields, in the value describeMortality
// is given.
const (
	mTable      = "mortality.table"
	mScalar     = "mortality.scalar"
	mAdditive   = "mortality.additive"
	mImprove    = "mortality.improvement"
	mConversion = "mortality.monthly_conversion"
	mValuation  = "valuation_year"
	partFactor  = "improvement_factor"
	partExample = "example"
)

// describeMortality is the Mortality block's read-back: "Deaths follow
// preneed_exp_2022.csv, each policy by its own sex, improving 0.01 per
// year from 2017 for 20 years from the valuation date, with no scale or
// addition." value holds the block's fields as the page holds them (rule
// lists, by key) and the valuation year (the worked example's: the
// improvement factor at age 70 in 2030, in Parts[improvement_factor]);
// dir is the liability file's folder, its paths' base. Loader errors come
// back on the field they are about.
func describeMortality(_ string, value map[string]any, dir string) described {
	out := described{Errors: []describeError{}, Parts: map[string]string{}}
	base := filepath.Join(dir, "basis.yaml") // the loader resolves against the file's path
	bad := func(key string, err error) {
		for _, m := range splitErr(err) {
			out.Errors = append(out.Errors, describeError{Key: key, Message: key + ": " + m})
		}
	}

	// No table, or the no-mortality table for every policy: no deaths
	// (SPEC_E1b).
	if noDeaths(value[mTable]) {
		out.Text = "No deaths are projected."
		return out
	}

	// The table, rule by rule.
	tables, err := blockRules(value[mTable], "a table", func(v any) (string, error) {
		p := strings.TrimSpace(stringOf(v))
		if p == "" {
			return "", errors.New("choose a table file")
		}
		t, err := assumptions.LoadSelectUltimateCSV(assumptions.TablePath(base, p))
		if err != nil {
			return "", err
		}
		if x, ok := assumptions.FlatRate(p); ok {
			return "a flat rate of " + shareWord(x) + " at every age", nil
		}
		w := filepath.Base(p)
		if keys := t.KeyColumns(); len(keys) > 0 {
			w += ", each policy by its own " + keyWords(keys)
		}
		return w, nil
	})
	if err != nil {
		bad(mTable, err)
	}

	// The improvement: none while the switch is off (the none value, a
	// flat rate of 0).
	valYear := 0
	if y, err := num(value[mValuation]); err == nil {
		valYear = int(y)
	}
	var factor *float64
	var improve string
	if value[mImprove] != nil {
		improve, err = blockRules(value[mImprove], "improving as", func(v any) (string, error) {
			text, err := emitValue(kindVImprove, v, dir)
			if err != nil {
				return "", err
			}
			mi, reads, err := assumptions.ReadImprovement([]byte(text), base)
			if err != nil {
				return "", err
			}
			if valYear > 0 && !reads.Any() {
				if m, err := mi.ForSex(assumptions.Male); err == nil {
					f := m.Factor(exampleAge, exampleYear, valYear)
					factor = &f
				}
			}
			return improvementWords(mi, reads, v), nil
		})
		if err != nil {
			bad(mImprove, err)
		}
	}
	if factor != nil && countRules(value[mImprove]) == 1 {
		out.Parts[partFactor] = strconv.FormatFloat(*factor, 'g', 12, 64)
	}

	scale, err := blockRules(value[mScalar], "scaled by a number", func(v any) (string, error) {
		x, err := num(v)
		if err != nil {
			return "", err
		}
		if x == 1 {
			return "", nil
		}
		return "scaled × " + timesWord(x), nil
	})
	if err != nil {
		bad(mScalar, err)
	}
	add, err := blockRules(value[mAdditive], "plus a yearly rate", func(v any) (string, error) {
		if v == nil || stringOf(v) == "" {
			return "", nil
		}
		x, err := num(v)
		if err != nil {
			return "", err
		}
		if x == 0 {
			return "", nil
		}
		return "plus " + per1000Words(x), nil
	})
	if err != nil {
		bad(mAdditive, err)
	}
	if len(out.Errors) > 0 {
		return out
	}

	var adjust string
	switch {
	case scale == "" && add == "":
	case scale == "":
		adjust = add
	case add == "":
		adjust = scale
	default:
		adjust = scale + ", " + add
	}
	w := "Deaths follow " + tables
	switch {
	case improve == "" && adjust == "":
		w += ", with no improvement, scale or addition."
	case improve == "":
		w += ", with no improvement, " + adjust + "."
	case adjust == "":
		w += ", " + improve + ", with no scale or addition."
	default:
		w += ", " + improve + ", " + adjust + "."
	}
	out.Text = w
	return out
}

// improvementWords is an improvement in words: "improving 0.01 per year
// from 2017 for 20 years from the valuation date", "improving by
// mp2021.csv's rates by attained age from 2019, frozen at the valuation year"; "" for none
// (a flat rate of 0). reads are its numbers read per policy, said with
// their source ("improving by a yearly rate read per policy from the
// in-force column mi_rate, from 2017").
func improvementWords(mi assumptions.MortalityImprovement, reads assumptions.ItemReads, raw any) string {
	rate, rated := reads.Source("rate")
	if mi.IsZero() && !rated {
		return ""
	}
	base := strconv.Itoa(mi.BaseYear)
	if s, ok := reads.Source("base_year"); ok {
		base = "a base year " + readWords(s, nil)
	}
	var w string
	if mi.Scale != nil {
		// The scale is read at each policy's attained age (and calendar
		// year): MortalityImprovement.Factor.
		name := "an improvement scale's rates"
		if m, ok := raw.(map[string]any); ok {
			if p := strings.TrimSpace(stringOf(m["scale"])); p != "" {
				name = filepath.Base(p) + "'s rates"
			}
		}
		w = "improving by " + name + " by attained age from " + base
	} else if rated {
		w = "improving by a yearly rate " + readWords(rate, shareWord) + ", from " + base
	} else {
		w = "improving " + shareWord(mi.Rate) + " per year from " + base
	}
	years, yearsRead := reads.Source("years")
	last, lastRead := reads.Source("last_year")
	switch {
	case yearsRead:
		w += " for a number of years from the valuation date " + readWords(years, nil)
	case lastRead:
		w += " to a last year " + readWords(last, nil)
	case mi.Years == 1:
		w += " for 1 year from the valuation date"
	case mi.Years > 0:
		w += " for " + strconv.Itoa(mi.Years) + " years from the valuation date"
	case mi.LastYear > 0:
		w += " to " + strconv.Itoa(mi.LastYear)
	}
	if mi.Type == assumptions.Static {
		w += ", frozen at the valuation year"
	}
	return w
}

// per1000Words is an annual rate per 1,000: 0.0005 is "0.5 per 1,000 per
// year".
func per1000Words(x float64) string {
	y := math.Round(x*1000*1e9) / 1e9
	return minus(strconv.FormatFloat(y, 'f', -1, 64)) + " per 1,000 per year"
}

// stringOf is a page value as text ("" for none).
func stringOf(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if x, ok := v.(float64); ok {
		return fmtNum(x)
	}
	return fmt.Sprint(v)
}

// countRules is how many rules a page value holds (1 for a plain value).
func countRules(v any) int {
	if rs, err := decodeRules(v); err == nil {
		return len(rs)
	}
	return 1
}

// blockRules puts a field's value (the page's rule list, or a plain value)
// in words rule by rule through words: one rule for every policy as it is;
// several joined, each after its condition ("A (for plan WL10), B (every
// other policy)"). A value read per policy is what with its source ("scaled by a
// number read per policy from the table sc.csv"), or "read from the in-force
// file" for one read by codes. Rules whose words are "" are left out; all "" is "".
func blockRules(v any, what string, words func(any) (string, error)) (string, error) {
	if v == nil {
		return words(nil)
	}
	rules, err := decodeRules(v)
	if err != nil {
		return words(v)
	}
	if len(rules) == 0 {
		return words(nil)
	}
	var parts []string
	var errs []error
	for i, r := range rules {
		var w string
		if r.Raw != nil {
			w = rawWords(r.Raw, what)
		} else if w, err = words(r.Value); err != nil {
			if len(rules) > 1 {
				err = errors.New("rule " + strconv.Itoa(i+1) + ": " + err.Error())
			}
			errs = append(errs, err)
			continue
		}
		if len(rules) == 1 && len(r.When) == 0 {
			return w, nil
		}
		if w == "" {
			continue
		}
		cond, err := emitWhen(r.When)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		parts = append(parts, w+" ("+lowerFirst(whenWords(cond))+")")
	}
	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return strings.Join(parts, ", "), nil
}

// rawWords is a value the page holds as written ({from_inforce: a, default:
// d}, {from_table: f}) in words: what with its source (readWords).
func rawWords(raw any, what string) string {
	m, _ := raw.(map[string]any)
	s := assumptions.ReadSource{}
	if m["codes"] == nil {
		s.Column, s.Table = stringOf(m["from_inforce"]), stringOf(m["from_table"])
	}
	if s.Column == "" && s.Table == "" {
		return "read from the in-force file"
	}
	if x, err := num(m["default"]); err == nil && m["default"] != nil {
		s.Default, s.HasDefault = x, true
	}
	return what + " " + readWords(s, nil)
}

// noDeaths reports whether a mortality table value (the page's rule list,
// or a plain path) projects no deaths: no rule gives a table, or every
// rule's is the shipped no_mortality.csv; a blank rule beside a table is
// not none.
func noDeaths(v any) bool {
	if v == nil {
		return true
	}
	rules, err := decodeRules(v)
	if err != nil {
		rules = []rule{{Value: v}}
	}
	blank, file := 0, 0
	for _, r := range rules {
		p := strings.TrimSpace(stringOf(r.Value))
		switch {
		case r.Raw != nil:
			return false
		case p == "":
			blank++
		case filepath.Base(p) == runner.NoMortalityTable:
			file++
		}
	}
	return blank == len(rules) || file == len(rules)
}
