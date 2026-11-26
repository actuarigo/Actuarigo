package gui

// The product page's coded field rows (SPEC_V0c): a coded in-force field
// (one value per record from a fixed set: sex, smoker, premium mode,
// dividend option, annuity form, rider life sex ...) read from a column
// opens to each code the file holds, its policies, the value it reads as
// and, for a code not matched, a suggestion where the code reads as a
// value. A code is matched when the field's code table (values:) has it,
// or, with no table, when the engine reads it as a value
// (projection.ChoiceOf). The codes are the file's cells as written
// (scanCodes), not the reader's: a code the table lacks rejects its row,
// and the row is where it is matched. Saving writes the layout's values:
// for the field, as step 4 of the layout wizard does.

import (
	"bufio"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/projection"
)

// codeRow is one code a coded field's column holds: as written (trimmed),
// the rows holding it, the value it reads as (Value; "" when unmatched),
// and, unmatched, the value its words suggest.
type codeRow struct {
	Code      string `json:"code"`
	Policies  int    `json:"policies"`
	Value     string `json:"value,omitempty"`
	Unmatched bool   `json:"unmatched,omitempty"`
	Suggest   string `json:"suggest,omitempty"`
}

// codedField is what a coded field's column holds: its codes (the most
// held first), its blank cells, and what a blank reads as (the layout's
// blank:, else the field's default: Blank is then ""); Coded when the
// layout gives a code table; Many when the column holds more distinct
// values than a code field can (summaryCap). Unmatched counts the codes
// not matched and UnmatchedPolicies the rows holding one: a run is refused
// until each is matched.
type codedField struct {
	Column            string    `json:"column"`
	Codes             []codeRow `json:"codes"`
	Blanks            int       `json:"blanks"`
	Blank             string    `json:"blank,omitempty"`
	Coded             bool      `json:"coded,omitempty"`
	Many              bool      `json:"many,omitempty"`
	Unmatched         int       `json:"unmatched"`
	UnmatchedPolicies int       `json:"unmatched_policies"`
}

// codedFieldsOf scans the file for each coded field the layout reads from
// one column (a text field with choices), up to summaryMaxRecords rows:
// by field.
func codedFieldsOf(files Files, inforce string, l *projection.InforceLayout) map[string]*codedField {
	cat := projection.InforceCatalogue()
	type plan struct {
		name string
		m    projection.FieldMapping
		idx  int // the column's 0-based index (delimited)
	}
	var plans []plan
	for _, m := range l.Mappings() {
		i := cat.Field(m.Field)
		// glwb_rider's values are the line's designs: matched to them by
		// the line's summary (resolveRiderCodes).
		if i < 0 || cat.Fields[i].Kind != layout.Text || len(cat.Fields[i].Choices) == 0 && m.Field != glwbRiderField || m.Constant != nil || m.Multi() {
			continue
		}
		plans = append(plans, plan{name: m.Field, m: m, idx: m.Position - 1})
	}
	if len(plans) == 0 {
		return nil
	}
	counts := make([]map[string]int, len(plans))
	blanks := make([]int, len(plans))
	for k := range counts {
		counts[k] = map[string]int{}
	}
	add := func(k int, v string) {
		v = strings.TrimSpace(v)
		switch {
		case v == "":
			blanks[k]++
		case len(counts[k]) <= summaryCap:
			counts[k][v]++
		default:
			if _, ok := counts[k][v]; ok {
				counts[k][v]++
			}
		}
	}
	// A row as read: its cells (delimited) or the line, one item (fixed
	// width).
	cell := func(rec []string, k int) string {
		if l.FixedWidth {
			s, n := plans[k].m.Start-1, plans[k].m.Length
			if s < 0 || s >= len(rec[0]) {
				return ""
			}
			return rec[0][s:min(len(rec[0]), s+n)]
		}
		if i := plans[k].idx; i >= 0 && i < len(rec) {
			return rec[i]
		}
		return ""
	}
	scanRows(files, inforce, l, func(c *layout.CSV) {
		for k := range plans {
			if h := plans[k].m.Column; h != "" {
				plans[k].idx = -1
				if i, ok := c.Index(h); ok {
					plans[k].idx = i
				}
			}
		}
	}, func(rec []string) {
		for k := range plans {
			add(k, cell(rec, k))
		}
	})
	out := map[string]*codedField{}
	for k, p := range plans {
		cf := &codedField{Column: mappingColumn(p.m), Codes: []codeRow{}, Blanks: blanks[k], Coded: len(p.m.Values) > 0, Many: len(counts[k]) > summaryCap}
		if p.m.Blank != nil {
			cf.Blank = strings.TrimSpace(*p.m.Blank)
		}
		for code, n := range counts[k] {
			r := codeRow{Code: code, Policies: n}
			if p.name == glwbRiderField { // the line's designs say (resolveRiderCodes)
				r.Value = code
				if p.m.Values != nil {
					r.Value, _ = codeOf(p.m.Values, code)
				}
			} else if v, ok := matchCode(p.name, code, p.m.Values); ok {
				r.Value = v
			} else {
				r.Unmatched, r.Suggest = true, suggestCode(p.name, code)
				cf.Unmatched++
				cf.UnmatchedPolicies += n
			}
			cf.Codes = append(cf.Codes, r)
		}
		sort.Slice(cf.Codes, func(i, j int) bool {
			a, b := cf.Codes[i], cf.Codes[j]
			if a.Policies != b.Policies {
				return a.Policies > b.Policies
			}
			return a.Code < b.Code
		})
		out[p.name] = cf
	}
	return out
}

// mappingColumn names a single-column mapping's column: its header, else
// "Column n", else "characters a-b".
func mappingColumn(m projection.FieldMapping) string {
	if src := sourceOf(m); len(src.Columns) > 0 {
		return src.Columns[0]
	}
	return ""
}

// scanRows reads a file's data rows as written, up to summaryMaxRecords,
// blank ones aside, each to see: delimited, its cells (header sees the
// header first); fixed width, the line as one item.
func scanRows(files Files, inforce string, l *projection.InforceLayout, header func(c *layout.CSV), see func(rec []string)) {
	f, err := files.Open(inforce)
	if err != nil {
		return
	}
	defer f.Close()
	rows := 0
	if l.FixedWidth {
		br := bufio.NewReaderSize(f, 1<<20)
		for line := 1; rows < summaryMaxRecords; line++ {
			s, rerr := br.ReadString('\n')
			if s == "" && rerr != nil {
				return
			}
			if s = strings.TrimRight(s, "\r\n"); line > l.SkipRows && strings.TrimSpace(s) != "" {
				rows++
				see([]string{s})
			}
			if rerr != nil {
				return
			}
		}
		return
	}
	c, err := layout.OpenCSV(f, layout.CSVSpec{Delimiter: l.Delimiter, Header: l.Header, SkipRows: l.SkipRows})
	if err != nil {
		return
	}
	header(c)
	for rows < summaryMaxRecords {
		rec, err := c.Next()
		if err != nil {
			return
		}
		if len(rec) == 0 || (len(rec) == 1 && strings.TrimSpace(rec[0]) == "") {
			continue
		}
		rows++
		see(rec)
	}
}

// matchCode is the value a code reads as: through the code table, as the
// reader looks it up (as written, then upper case), when the layout gives
// one; else as the engine reads it (projection.ChoiceOf). False when the
// code is not matched (the table lacks it, or the engine reads it as no
// value).
func matchCode(field, code string, values map[string]string) (string, bool) {
	if values != nil {
		v, ok := codeOf(values, code)
		if !ok {
			return "", false
		}
		return projection.ChoiceOf(field, v)
	}
	return projection.ChoiceOf(field, code)
}

// codeWords are, by coded field, the value a code commonly stands for,
// keyed by the code upper case with only its letters and digits
// (normHeader): the suggestions for codes the engine does not read.
var codeWords = func() map[string]map[string]string {
	modes := map[string]string{"A": "annual", "ANN": "annual", "AN": "annual", "YEARLY": "annual", "S": "semiannual", "SA": "semiannual", "SEMI": "semiannual", "SEMIANNUALLY": "semiannual",
		"Q": "quarterly", "QTR": "quarterly", "QTRLY": "quarterly", "M": "monthly", "MO": "monthly", "MTH": "monthly", "MON": "monthly", "MTHLY": "monthly"}
	single := map[string]string{"SP": "single", "SGL": "single", "SINGLEPREMIUM": "single", "LS": "single", "LUMPSUM": "single"}
	premium := map[string]string{}
	for k, v := range modes {
		premium[k] = v
	}
	for k, v := range single {
		premium[k] = v
	}
	return map[string]map[string]string{
		"premium_mode":      premium,
		"annuity_frequency": modes,
		"dividend_option": {"PUA": "pua", "PUAS": "pua", "PAIDUP": "pua", "PAIDUPADDITIONS": "pua", "PAIDUPADDITION": "pua", "ADD": "pua",
			"CASH": "cash", "C": "cash", "PAID": "cash", "PAIDINCASH": "cash",
			"ACC": "accumulate", "ACCUM": "accumulate", "ACCUMULATION": "accumulate", "AI": "accumulate", "DEP": "accumulate", "DEPOSIT": "accumulate", "INTEREST": "accumulate", "LEFTONDEPOSIT": "accumulate",
			"PR": "premium_reduction", "RP": "premium_reduction", "REDUCE": "premium_reduction", "REDUCEPREMIUM": "premium_reduction", "PREMRED": "premium_reduction", "REDUCTION": "premium_reduction"},
		"smoker":   {"N": "nonsmoker", "NON": "nonsmoker", "NT": "nonsmoker", "NONTOBACCO": "nonsmoker", "T": "smoker", "TOB": "smoker", "TOBACCO": "smoker", "SMK": "smoker"},
		"uw_class": {"STD": "standard", "RS": "standard", "RESID": "standard", "RESIDUAL": "standard", "RESIDUALSTD": "standard", "RESSTD": "standard", "PREF": "preferred", "PRF": "preferred", "SPREF": "super_preferred", "SUPERPREF": "super_preferred", "SUB": "substandard", "SUBSTD": "substandard", "STDPLUS": "standard_plus", "STDP": "standard_plus"},
		"annuity_form": {"C": "certain", "CERT": "certain", "PC": "certain", "PERIODCERTAIN": "certain", "L": "life", "SL": "life", "LIFEONLY": "life", "STRAIGHTLIFE": "life",
			"CT": "certain_temporary", "CERTAINTEMP": "certain_temporary", "T": "temporary", "TEMP": "temporary"},
		"db_option":              {"1": "A", "2": "B", "LVL": "A", "INC": "B", "OPTA": "A", "OPTB": "B"},
		"refund_type":            {"N": "none", "NO": "none", "CR": "cash_refund", "CASH": "cash_refund", "IR": "installment_refund", "INST": "installment_refund", "INSTALLMENT": "installment_refund"},
		"cola_type":              {"C": "compound", "COMP": "compound", "S": "simple", "SIMP": "simple"},
		"payment_basis":          {"O": "original", "ORIG": "original", "C": "current", "CUR": "current", "CURR": "current"},
		"payment_timing":         {"I": "immediate", "IMM": "immediate", "ARR": "immediate", "D": "due", "ADV": "due"},
		"deferral_death_benefit": {"N": "none", "NO": "none", "ROP": "return_of_premium", "RETURNOFPREMIUM": "return_of_premium"},
		"impairment_basis":       {"N": "none", "NO": "none", "STD": "none", "IXA": "ix_a", "IXC": "ix_c"},
		"sg_status":              {"A": "active", "ACT": "active", "Y": "active", "L": "lost", "N": "lost", "LAPSED": "lost"},
		"premium_pattern":        {"P": "planned", "PLAN": "planned", "MIN": "minimum", "M": "minimum"},
		"reduce_on":              {"ANY": "any_death", "FIRST": "any_death", "PRIMARY": "primary_death", "P": "primary_death"},
	}
}()

// suggestCode is the value an unmatched code's words point to: the
// engine's reading of it (a code the table lacks but the engine reads,
// MALE), else the field's common codes (codeWords); "" for none.
func suggestCode(field, code string) string {
	if v, ok := projection.ChoiceOf(field, code); ok {
		return v
	}
	if v, ok := codeWords[field][normHeader(code)]; ok {
		if c, ok := projection.ChoiceOf(field, v); ok {
			return c
		}
	}
	return ""
}

// choiceWordsOver are the coded fields' values in plain words where the
// value's own words (underscores as spaces, the first letter capital) do
// not say it.
var choiceWordsOver = map[string]map[string]string{
	"sex":               {"M": "Male", "F": "Female"},
	"joint_sex":         {"M": "Male", "F": "Female"},
	"rider_life_sex":    {"M": "Male", "F": "Female"},
	"premium_mode":      {"single": "Single premium"},
	"benefit_type":      {"annuity": "Recurring payments", "lump_sum": "Lump sum"},
	"annuity_form":      {"certain": "Certain only", "certain_temporary": "Certain and temporary", "life": "Life", "temporary": "Temporary"},
	"db_option":         {"A": "Level (A)", "B": "Increasing (B)"},
	"annuitant_status":  {"both_alive": "Both lives alive", "primary_only": "The primary life only", "secondary_only": "The secondary life only", "alive": "The one life alive", "deceased": "No one alive"},
	"payment_timing":    {"immediate": "Immediate: one period after issue", "due": "Due: on the issue date"},
	"refund_type":       {"none": "No refund"},
	"payment_basis":     {"original": "Original: the first payment", "current": "Current: the payment today"},
	"dividend_option":   {"cash": "Paid in cash", "pua": "Buy paid-up additions", "premium_reduction": "Reduce the premium", "accumulate": "Left to accumulate"},
	"sg_status":         {"active": "Active", "lost": "Lost"},
	"premium_pattern":   {"planned": "Planned premium", "minimum": "Minimum premium"},
	"smoker":            {"smoker": "Smoker", "nonsmoker": "Nonsmoker"},
	"reduce_on":         {"any_death": "Any death", "primary_death": "The primary life's death"},
	"cola_type":         {"compound": "Compound", "simple": "Simple"},
	"annuity_frequency": {},
}

// choiceWords is a coded field's values in plain words, by value: the
// GUI's code tables show them; nil for a field with no choices or a
// switch (Y, N).
func choiceWords(c layout.Field) map[string]string {
	if c.Kind != layout.Text || len(c.Choices) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, v := range c.Choices {
		w := choiceWordsOver[c.Name][v]
		if w == "" {
			w = strings.ReplaceAll(v, "_", " ")
			w = strings.ToUpper(w[:1]) + w[1:]
		}
		out[v] = w
	}
	return out
}
