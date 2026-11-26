package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A coded field's codes as the file writes them, their policies and the
// value each reads as: through the code table when the layout gives one
// (a code it lacks is unmatched, and its rows rejected), else as the
// engine reads the code; an unmatched code's suggestion where its words
// read as a value; the blanks.
func TestCodedFields(t *testing.T) {
	files := (&Server{}).files()
	inforce, lay := "../../testdata/inforce/sunset_preneed.txt", "../../testdata/inforce/sunset_preneed.yaml"
	s := summarize(files, inforce, lay, "")
	sex := s.Codes["sex"]
	if sex == nil || sex.Column != "INSD_SEX" || !sex.Coded || sex.Unmatched != 0 || len(sex.Codes) != 2 {
		t.Fatalf("sex %+v", sex)
	}
	for _, c := range sex.Codes {
		if want := map[string]string{"1": "M", "2": "F"}[c.Code]; c.Value != want || c.Policies == 0 || c.Unmatched {
			t.Errorf("sex code %+v", c)
		}
	}
	if m := s.Codes["premium_mode"]; m == nil || m.Unmatched != 0 || len(m.Codes) == 0 {
		t.Errorf("premium mode %+v", m)
	}
	if _, ok := s.Codes["issue_age"]; ok {
		t.Error("issue_age is not a coded field")
	}

	// The table without "2": the code is unmatched, its rows rejected.
	dir := t.TempDir()
	raw, _ := os.ReadFile(lay)
	lay2 := filepath.Join(dir, "sunset.yaml")
	os.WriteFile(lay2, []byte(strings.Replace(string(raw), `values: {"1": M, "2": F}`, `values: {"1": M}`, 1)), 0o644)
	s = summarize(files, inforce, lay2, "")
	sex = s.Codes["sex"]
	twos := 0
	for _, c := range sex.Codes {
		if c.Code == "2" {
			twos = c.Policies
			if !c.Unmatched || c.Value != "" {
				t.Errorf("code 2 %+v", c)
			}
		}
	}
	if sex.Unmatched != 1 || sex.UnmatchedPolicies != twos || twos == 0 || s.Rejected != twos {
		t.Errorf("unmatched %d on %d (2 on %d), %d rejected", sex.Unmatched, sex.UnmatchedPolicies, twos, s.Rejected)
	}

	// No table: the engine's reading of each code; a suggestion where the
	// words read as a value.
	csv := "id,sex,issue_age,issue_date,dividend_option\nA,M,40,2020-01-01,PUA\nB,male,40,2020-01-01,Paid-up\nC,F,40,2020-01-01,X\nD,F,40,2020-01-01,\nE,F,40,2020-01-01,cash\n"
	in := filepath.Join(dir, "par.csv")
	os.WriteFile(in, []byte(csv), 0o644)
	lay3 := filepath.Join(dir, "par.yaml")
	os.WriteFile(lay3, []byte("name: par\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date}\n  dividend_option: {column: dividend_option}\n"), 0o644)
	s = summarize(files, in, lay3, "")
	got := map[string]codeRow{}
	for _, c := range s.Codes["dividend_option"].Codes {
		got[c.Code] = c
	}
	if got["PUA"].Value != "pua" || got["cash"].Value != "cash" || !got["Paid-up"].Unmatched || got["Paid-up"].Suggest != "pua" || !got["X"].Unmatched || got["X"].Suggest != "" {
		t.Errorf("dividend option codes %+v", got)
	}
	if d := s.Codes["dividend_option"]; d.Blanks != 1 || d.Unmatched != 2 || d.UnmatchedPolicies != 2 || d.Coded {
		t.Errorf("dividend option %+v", d)
	}
	for _, c := range s.Codes["sex"].Codes {
		if c.Unmatched || c.Value == "" {
			t.Errorf("sex %+v", c)
		}
	}
}

// Every coded field's choices have words, and the words given by hand are
// for its choices.
func TestChoiceWords(t *testing.T) {
	cat := projection.InforceCatalogue()
	for field, words := range choiceWordsOver {
		i := cat.Field(field)
		if i < 0 {
			t.Errorf("%s is not an in-force field", field)
			continue
		}
		for v := range words {
			if !strings.Contains(" "+strings.Join(cat.Fields[i].Choices, " ")+" ", " "+v+" ") {
				t.Errorf("%s: %q is not a choice", field, v)
			}
		}
	}
	for field, codes := range codeWords {
		for code, v := range codes {
			if _, ok := projection.ChoiceOf(field, v); !ok {
				t.Errorf("%s: %s suggests %q, not a value", field, code, v)
			}
		}
	}
	for _, f := range cat.Fields {
		for _, c := range f.Choices {
			if w := choiceWords(f); f.Kind.String() == "text" && w[c] == "" {
				t.Errorf("%s: %q has no words", f.Name, c)
			}
		}
	}
}

// UWC_1: a file's code for the SOA's residual standard suggests standard,
// the one standard class.
func TestSuggestResidualStandard(t *testing.T) {
	for _, code := range []string{"RS", "rs", "RESID", "RESIDUAL", "RESIDUAL STD", "Residual Standard", "RES-STD"} {
		if got := suggestCode("uw_class", code); got != "standard" {
			t.Errorf("suggestCode(uw_class, %q) = %q, want standard", code, got)
		}
	}
}
