package runner

import (
	"errors"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// Two lines whose guarantees would share a company column, keyed
// <line>_<guarantee> (x with y_z, x_y with z), are refused, naming both;
// lines whose keys differ, or whose names no other line's starts with,
// pass, and a basis that fails to load is left to its own load.
func TestCheckGuaranteeKeys(t *testing.T) {
	ul := func(names ...string) *assumptions.Basis {
		u := &assumptions.UniversalLife{}
		for _, n := range names {
			u.SecondaryGuarantees = append(u.SecondaryGuarantees, assumptions.SecondaryGuarantee{Name: n})
		}
		return &assumptions.Basis{UniversalLife: u}
	}
	iul := func(names ...string) *assumptions.Basis {
		return &assumptions.Basis{IndexedUniversalLife: &assumptions.IndexedUniversalLife{UL: ul(names...).UniversalLife}}
	}
	line := func(name, product string) projection.Line { return projection.Line{Name: name, Product: product} }
	for _, c := range []struct {
		name  string
		lines []projection.Line
		bases map[string]*assumptions.Basis
		want  string // "" for none
	}{
		{"colliding", []projection.Line{line("x", projection.ProductUL), line("x_y", projection.ProductUL)},
			map[string]*assumptions.Basis{"x": ul("y_z", "nlg"), "x_y": ul("z")},
			"lines x (guarantee y_z) and x_y (guarantee z) would share the company results' guarantee columns, keyed x_y_z"},
		{"colliding, UL and IUL", []projection.Line{line("x_y", projection.ProductIUL), line("x", projection.ProductUL)},
			map[string]*assumptions.Basis{"x": ul("y_z"), "x_y": iul("z")}, "keyed x_y_z"},
		{"distinct keys", []projection.Line{line("iul", projection.ProductIUL), line("iul_fixed_first", projection.ProductIUL)},
			map[string]*assumptions.Basis{"iul": iul("nlg"), "iul_fixed_first": iul("nlg")}, ""},
		{"no prefix", []projection.Line{line("a", projection.ProductUL), line("b", projection.ProductUL)},
			map[string]*assumptions.Basis{"a": ul("x"), "b": ul("x")}, ""},
		{"a basis that fails", []projection.Line{line("x", projection.ProductUL), line("x_y", projection.ProductUL)},
			map[string]*assumptions.Basis{"x_y": ul("z")}, ""},
	} {
		read := map[string]bool{}
		err := checkGuaranteeKeys(c.lines, func(l projection.Line) (*assumptions.Basis, error) {
			read[l.Name] = true
			if b, ok := c.bases[l.Name]; ok {
				return b, nil
			}
			return nil, errors.New("no basis")
		})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
		if c.name == "no prefix" && len(read) != 0 {
			t.Errorf("no prefix: read the bases of %v, want none", read)
		}
	}
}
