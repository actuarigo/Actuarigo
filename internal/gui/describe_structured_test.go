package gui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
)

// rowsOf are the keys of a type's rows on a section, in order, the
// switch's nested rows included.
func rowsOf(typ, sec string) []string {
	var out []string
	var walk func(items []layoutItem)
	walk = func(items []layoutItem) {
		for _, it := range items {
			if it.Kind == itemFeature {
				walk(it.Items)
			} else if it.Key != "" {
				out = append(out, it.Key)
			}
		}
	}
	for _, s := range classLayout(typ).Sections {
		if s.ID == sec {
			for _, b := range s.Blocks {
				walk(b.Items)
			}
		}
	}
	return out
}

func itemOf(t *testing.T, typ, sec, key string) layoutItem {
	t.Helper()
	var found *layoutItem
	var walk func(items []layoutItem)
	walk = func(items []layoutItem) {
		for i := range items {
			if items[i].Kind == itemFeature {
				walk(items[i].Items)
			} else if items[i].Key == key && found == nil {
				found = &items[i]
			}
		}
	}
	for _, s := range classLayout(typ).Sections {
		if s.ID == sec {
			for _, b := range s.Blocks {
				walk(b.Items)
			}
		}
	}
	if found == nil {
		t.Fatalf("%s %s: no row %s", typ, sec, key)
	}
	return *found
}

// TestStructuredPages checks the CMBS, CLO, ABS and Structured pages' rows
// (AC3c's table).
func TestStructuredPages(t *testing.T) {
	titles := func(typ string) []string {
		var out []string
		for _, s := range classLayout(typ).Sections {
			out = append(out, s.Title)
		}
		return out
	}
	base := []string{"Holdings", "Current balances", "Classification", "Principal", "Coupon"}
	for typ, want := range map[string][]string{
		assets.ClassCMBS:       append(slices.Clone(base), "Credit", "Investment expenses"),
		assets.ClassCLO:        append(slices.Clone(base), "Calls", "Credit", "Investment expenses"),
		assets.ClassABS:        append(slices.Clone(base), "Calls", "Credit", "Investment expenses"),
		assets.ClassStructured: append(slices.Clone(base), "Calls", "Credit", "Investment expenses"),
	} {
		if got := titles(typ); !slices.Equal(got, want) {
			t.Errorf("%s: index %v, want %v", typ, got, want)
		}
	}
	for _, c := range []struct {
		typ                         string
		reinvest, extension, collat bool
	}{{assets.ClassCMBS, false, true, false}, {assets.ClassCLO, true, false, false}, {assets.ClassABS, false, false, true}, {assets.ClassStructured, true, true, true}} {
		p := rowsOf(c.typ, asecPrincipal)
		if slices.Contains(p, "reinvestment_end_date") != c.reinvest {
			t.Errorf("%s: Reinvestment end date wrong (%v)", c.typ, p)
		}
		if slices.Contains(p, "extension.trigger") != c.extension || slices.Contains(p, "extended") != c.extension {
			t.Errorf("%s: balloon extension wrong (%v)", c.typ, p)
		}
		if slices.Contains(rowsOf(c.typ, asecClassification), "collateral") != c.collat {
			t.Errorf("%s: Collateral wrong", c.typ)
		}
		if c.reinvest {
			var dates []string
			for _, k := range p {
				if strings.HasSuffix(k, "_date") {
					dates = append(dates, k)
				}
			}
			if !slices.Equal(dates, []string{"window_start_date", "window_end_date", "reinvestment_end_date", "legal_final_date"}) {
				t.Errorf("%s: dates %v", c.typ, dates)
			}
		}
	}
	for typ, want := range map[string]string{assets.ClassCLO: "The tranche's call", assets.ClassABS: "A clean-up call", assets.ClassStructured: "The tranche's call"} {
		if got := itemOf(t, typ, asecCalls, "expected_call_date").Help; got != want {
			t.Errorf("%s: call date line %q, want %q", typ, got, want)
		}
	}
	if got := itemOf(t, assets.ClassCMBS, asecPrincipal, "extension.refinance_term_years").Help; got != "Blank: 10 years" {
		t.Errorf("CMBS refinance term line %q", got)
	}
	if got := itemOf(t, assets.ClassCML, asecPrincipal, "extension.refinance_term_years").Help; got != "" {
		t.Errorf("CML refinance term line %q", got)
	}
	for typ, wac := range map[string]bool{assets.ClassCMBS: true, assets.ClassCLO: false, assets.ClassABS: false, assets.ClassStructured: true} {
		it := itemOf(t, typ, asecCoupon, "coupon_type")
		got := false
		for _, o := range it.Options {
			got = got || o.Value == assets.CouponWAC
		}
		if got != wac || it.Label != "Rate type" {
			t.Errorf("%s: Rate type %+v, WAC want %v", typ, it, wac)
		}
	}
	if n := len(slices.DeleteFunc(rowsOf(assets.ClassStructured, asecCoupon), func(k string) bool { return k != "coupon_type" })); n != 1 {
		t.Errorf("a Structured class has %d Rate type rows", n)
	}
}

// TestStructuredWords checks the describers' words and the yellow line.
func TestStructuredWords(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	tr := func(rating, end, reinvest string) assets.Bond {
		b := assets.Bond{Rating: rating, Maturity: d(end), Structured: &assets.StructuredTerms{}}
		if reinvest != "" {
			b.Structured.ReinvestmentEnd = d(reinvest)
		}
		return b
	}
	bonds := []assets.Bond{tr("aaa", "2030-01-31", ""), tr("BBB", "2032-06-30", "2029-01-31"), tr("", "2031-01-31", "2026-01-31")}
	got := describeWindows(&classContext{typ: assets.ClassCLO, bonds: bonds}, nil).Text
	if !strings.Contains(got, "3 tranches: the window ends run from 2030-01-31 to 2032-06-30") || !strings.Contains(got, "2 have a reinvestment end, the latest 2029-01-31: no principal is paid on them before it.") {
		t.Errorf("windows: %q", got)
	}
	f := describeExtensionFormula(&classContext{typ: assets.ClassCMBS}, map[string]any{}).Text
	if !strings.HasPrefix(f, "At the window end, ") || !strings.Contains(f, "the tranche's market spread") {
		t.Errorf("extension formula %q", f)
	}
	if f := describeExtensionFormula(&classContext{typ: assets.ClassCML}, map[string]any{}).Text; !strings.HasPrefix(f, "At a balloon, ") {
		t.Errorf("loans' extension formula %q", f)
	}
	if g := yellowNoteText(bonds); !strings.HasPrefix(g, "2 tranches rated below A: ") {
		t.Errorf("note %q", g)
	}
	if g := yellowNoteText(bonds[:1]); g != "" {
		t.Errorf("note %q", g)
	}
}
