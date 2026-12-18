package period

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// On the EBS fixture, two closes made (not run) with the model edited
// between them: a product's assumptions and the mortality table changed,
// the treaty file swapped for a copy under another name (and the
// valuation's file takes the second close's market data). The read-back
// lists exactly those, by the path the model names them by, with the
// projection file whose lines name the new treaty; the built-in basis's
// files are no difference; each close's bytes read back from the store;
// an earlier close's bytes gone are not kept and do not open; no close's
// folder is written.
func TestDifferencesFrom(t *testing.T) {
	model, setup, dir := ebsFixture(t)
	folder := open(t, setup, model)
	first, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	edit := func(path, from, to string) {
		t.Helper()
		raw := readText(t, path)
		if !strings.Contains(raw, from) {
			t.Fatalf("%s: no %q", path, from)
		}
		write(t, path, strings.Replace(raw, from, to, 1))
	}
	edit(filepath.Join(dir, "term.yaml"), "rate: 60.00", "rate: 65.00")
	table := filepath.Join(dir, "../../../tables/USA_Mortality/2015_preneed_basic_alb.csv")
	write(t, table, readText(t, table)+"\n")
	copyFile(t, filepath.Join(dir, "deal_7.yaml"), filepath.Join(dir, "deal_8.yaml"))
	proj := readText(t, model.Projection)
	write(t, model.Projection, strings.ReplaceAll(proj, "reinsurance: deal_7.yaml", "reinsurance: deal_8.yaml"))
	second, err := folder.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	hashes := func() []string {
		var out []string
		for _, p := range []*Period{first, second} {
			h, err := Hash(p.Dir)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, h)
		}
		return out
	}
	before := hashes()

	d, err := second.DifferencesFrom(first)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range d.Inputs {
		got = append(got, x.Role+" "+x.Path+" "+x.Change)
	}
	want := []string{
		"table ../../../tables/USA_Mortality/2015_preneed_basic_alb.csv changed",
		"reinsurance deal_7.yaml removed",
		"reinsurance deal_8.yaml added",
		"model projection.yaml changed",
		// New writes the close's market data into the valuation's file.
		"setup reporting/setup.yaml changed",
		"assumptions term.yaml changed",
	}
	if !slices.Equal(got, want) || d.Earlier != "2026-01-31" || d.Later != "2026-04-30" {
		t.Fatalf("the differences %q, want %q", got, want)
	}
	for _, x := range d.Inputs {
		switch x.Change {
		case DiffChanged:
			if x.Earlier == nil || x.Later == nil || x.Earlier.Hash == x.Later.Hash {
				t.Errorf("%s: %+v", x.Path, x)
			}
		case DiffAdded:
			if x.Earlier != nil || x.Later == nil {
				t.Errorf("%s: %+v", x.Path, x)
			}
		case DiffRemoved:
			if x.Earlier == nil || x.Later != nil {
				t.Errorf("%s: %+v", x.Path, x)
			}
		}
	}
	// The bytes of each close's term.yaml, as each close snapshotted them.
	term := d.Inputs[len(d.Inputs)-1]
	read := func(in *Input) string {
		t.Helper()
		r, err := d.Open(in)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		raw, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if !strings.Contains(read(term.Earlier), "rate: 60.00") || !strings.Contains(read(term.Later), "rate: 65.00") {
		t.Error("the two closes' term.yaml read back")
	}
	// The earlier close's copy gone from the store: not kept, and it does
	// not open; the later one's still does.
	if err := os.Remove(folder.st.Path(term.Earlier.Hash)); err != nil {
		t.Fatal(err)
	}
	if d.Kept(term.Earlier) || !d.Kept(term.Later) {
		t.Errorf("kept: %v %v", d.Kept(term.Earlier), d.Kept(term.Later))
	}
	if _, err := d.Open(term.Earlier); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a gone blob opened: %v", err)
	}
	if after := hashes(); !slices.Equal(before, after) {
		t.Errorf("a close's folder was written: %v, then %v", before, after)
	}
	// A close against itself: nothing differs.
	if same, err := second.DifferencesFrom(second); err != nil || len(same.Inputs) != 0 {
		t.Errorf("a close against itself: %+v %v", same, err)
	}
}
