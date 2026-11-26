package projection

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// ParseInforceLayout on a layout's bytes is LoadInforceLayout: every
// layout in testdata/inforce/ parses to the same layout (mappings,
// attributes and all), and reads the first 100 records of the lines' files
// the same.
func TestParseInforceLayoutIsLoad(t *testing.T) {
	paths, _ := filepath.Glob("../testdata/inforce/*.yaml")
	paths = append(paths, "../testdata/inforce_attributes_layout.yaml")
	if len(paths) < 20 {
		t.Fatalf("only %d layouts", len(paths))
	}
	for _, p := range paths {
		loaded, err := LoadInforceLayout(p)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := ParseInforceLayout(raw, p)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(parsed.Mappings(), loaded.Mappings()) || !reflect.DeepEqual(parsed.Attributes(), loaded.Attributes()) || !reflect.DeepEqual(parsed, loaded) {
			t.Errorf("%s: parsed from bytes differs from loaded", p)
		}
	}
	read := func(l *InforceLayout, product, data string) []ModelPoint {
		f, err := os.Open(data)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		ir, err := NewInforceReader(f, l)
		if err != nil {
			t.Fatal(err)
		}
		if err := ir.SetProduct(product); err != nil {
			t.Fatal(err)
		}
		var mps []ModelPoint
		for len(mps) < 100 {
			mp, err := ir.Next()
			if err != nil {
				break
			}
			mps = append(mps, mp)
		}
		return mps
	}
	pairs := [][3]string{{ProductPreneed, "admin_fixed_width_example.yaml", "admin_extract_example.txt"}}
	for _, l := range reuseLines {
		pairs = append(pairs, [3]string{l.product, l.layout, l.data})
	}
	for _, pr := range pairs {
		p := "../testdata/inforce/" + pr[1]
		loaded, err := LoadInforceLayout(p)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(p)
		parsed, err := ParseInforceLayout(raw, p)
		if err != nil {
			t.Fatal(err)
		}
		a, b := read(loaded, pr[0], "../testdata/"+pr[2]), read(parsed, pr[0], "../testdata/"+pr[2])
		if len(a) == 0 || !reflect.DeepEqual(a, b) {
			t.Errorf("%s on %s: %d records loaded, %d parsed, or they differ", pr[1], pr[2], len(a), len(b))
		}
	}
}
