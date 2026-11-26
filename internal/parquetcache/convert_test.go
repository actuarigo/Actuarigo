package parquetcache

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/parquet-go/parquet-go"
)

func writeSource(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func testLayout(t *testing.T, body string) *layout.Layout {
	t.Helper()
	cat := &layout.Catalogue{Records: "test", Name: "test field", Fields: []layout.Field{
		{Name: "id", Kind: layout.Text}, {Name: "amount", Kind: layout.Number},
		{Name: "count", Kind: layout.Integer}, {Name: "date", Kind: layout.Date},
		{Name: "flag", Kind: layout.Switch}, {Name: "items", Kind: layout.List},
		{Name: "defaulted", Kind: layout.Integer, Default: "7"},
	}}
	l, err := layout.Parse([]byte(body), "test layout", cat)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

const mappedLayout = `name: test
file: {type: delimited, header: true}
fields:
  id: {column: policy}
  amount: {column: value, scale: 1000, blank: 4}
  count: {column: n}
  date: {column: issued, date_format: DD/MM/YYYY}
  flag: {column: active, values: {yes: Y, no: N}}
  items: {column: tags, separator: ";"}
attributes:
  region: {column: region}
  score: {column: score, kind: number}
`

func request(t *testing.T, source string, l *layout.Layout, fields []string) Request {
	t.Helper()
	r, err := FromLayout(source, l, fields)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func build(t *testing.T, root string, r Request) Result {
	t.Helper()
	out, err := Build(context.Background(), root, r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func readParquet(t *testing.T, path string) (*parquet.File, []parquet.Row) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	st, _ := f.Stat()
	p, err := parquet.OpenFile(f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	r := parquet.NewReader(p)
	defer r.Close()
	var rows []parquet.Row
	buf := make([]parquet.Row, 32)
	for {
		n, err := r.ReadRows(buf)
		for _, row := range buf[:n] {
			rows = append(rows, row.Clone())
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return p, rows
}

func TestTypedMappedRoundTrip(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.csv")
	writeSource(t, source, "\ufeffpolicy,value,n,issued,active,tags,region,score\n00123,1.5,2,05/11/2026,yes,a;b,North,3.5\n00004,,,,no,,,\n")
	l := testLayout(t, mappedLayout)
	fields := append(l.FieldNames(), l.Attributes()...)
	fields = append(fields, "defaulted")
	r := build(t, filepath.Join(dir, "cache"), request(t, source, l, fields))
	if r.Rows != 2 || r.Cached {
		t.Fatalf("result: %+v", r)
	}
	p, rows := readParquet(t, r.Path)
	wantCols := "amount,count,date,defaulted,flag,id,items.list.element,region,score"
	var names []string
	for _, c := range p.Schema().Columns() {
		names = append(names, strings.Join(c, "."))
	}
	if strings.Join(names, ",") != wantCols {
		t.Fatalf("columns %v", names)
	}
	first := rows[0]
	if first[0].Double() != 1500 || first[1].Int64() != 2 || first[2].Int32() != 20762 || first[3].Int64() != 7 || !first[4].Boolean() || string(first[5].ByteArray()) != "00123" {
		t.Fatalf("typed values: %v", first)
	}
	if string(first[6].ByteArray()) != "a" || string(first[7].ByteArray()) != "b" || first[7].RepetitionLevel() != 1 || first[8].String() != "North" || first[9].Double() != 3.5 {
		t.Fatalf("list/attributes: %v", first)
	}
	second := rows[1]
	if second[0].Double() != 4 || !second[1].IsNull() || !second[2].IsNull() || second[4].Boolean() || !second[6].IsNull() || !second[8].IsNull() {
		t.Fatalf("blanks/defaults: %v", second)
	}
	if got, _ := p.Lookup("actuarigo.source.sha256"); got != r.SourceSHA256 {
		t.Fatal("missing source provenance")
	}
	if !strings.Contains(p.Schema().String(), "DATE") || !strings.Contains(p.Schema().String(), "LIST") {
		t.Fatal(p.Schema())
	}
}

func TestContentAndRecipeInvalidation(t *testing.T) {
	dir := t.TempDir()
	source, root := filepath.Join(dir, "source.csv"), filepath.Join(dir, "cache")
	writeSource(t, source, "policy,value,n,issued,active,tags,region,score\nA,1,2,05/11/2026,yes,a,N,1\n")
	l := testLayout(t, mappedLayout)
	req := request(t, source, l, []string{"id", "amount"})
	first := build(t, root, req)
	second := build(t, root, req)
	if !second.Cached || first.Key != second.Key {
		t.Fatal("unchanged source did not reuse cache")
	}
	st, _ := os.Stat(source)
	body, _ := os.ReadFile(source)
	writeSource(t, source, strings.Replace(string(body), "A,1,", "B,1,", 1))
	if err := os.Chtimes(source, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	changed := build(t, root, req)
	if changed.Key == first.Key || changed.Cached {
		t.Fatal("same size/mtime hid a content change")
	}
	selected := build(t, root, request(t, source, l, []string{"id"}))
	if selected.Key == changed.Key {
		t.Fatal("field selection was not hashed")
	}
	l.SetConstant("amount", "99")
	mutated := build(t, root, request(t, source, l, []string{"id", "amount"}))
	if mutated.Key == changed.Key {
		t.Fatal("effective layout was not hashed")
	}
	// Previously prepared requests keep their mappings after public mutators.
	if got := build(t, root, req); got.Key != changed.Key || !got.Cached {
		t.Fatal("request changed after construction")
	}
	copyPath := filepath.Join(dir, "renamed.csv")
	body, _ = os.ReadFile(source)
	writeSource(t, copyPath, string(body))
	copyResult := build(t, root, request(t, copyPath, req.layout, []string{"amount", "id"}))
	if copyResult.Key != changed.Key || !copyResult.Cached {
		t.Fatal("identical content at another path should share cache")
	}
	writeSource(t, changed.Path, "PAR1broken")
	rebuilt := build(t, root, req)
	if rebuilt.Cached || rebuilt.Key != changed.Key {
		t.Fatal("corrupt footer did not trigger rebuild")
	}
	readParquet(t, rebuilt.Path)
}

func TestRequestFreezesLayoutBeforeBackgroundWork(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.csv")
	writeSource(t, source, "policy,value,n,issued,active,tags,region,score\nA,1,2,05/11/2026,yes,a,N,1\n")
	l := testLayout(t, mappedLayout)
	fields := []string{"defaulted", "flag"}
	frozen := request(t, source, l, fields)
	// Both are exposed by the layout API and can be edited by a future caller
	// after scheduling. Neither may change bytes written under the old key.
	l.Catalogue().Fields[6].Default = "99"
	for _, m := range l.Mappings() {
		if m.Field == "flag" {
			m.Values["yes"] = "N"
		}
	}
	root := filepath.Join(dir, "cache")
	old := build(t, root, frozen)
	_, rows := readParquet(t, old.Path)
	if rows[0][0].Int64() != 7 || !rows[0][1].Boolean() {
		t.Fatal("queued recipe changed", rows)
	}
	updated := build(t, root, request(t, source, l, fields))
	_, rows = readParquet(t, updated.Path)
	if updated.Key == old.Key || rows[0][0].Int64() != 99 || rows[0][1].Boolean() {
		t.Fatal("new recipe did not reflect edits", rows)
	}
}

func TestFixedWidthAndCSVAdapters(t *testing.T) {
	dir := t.TempDir()
	fixed := filepath.Join(dir, "fixed.txt")
	writeSource(t, fixed, "HEADER\nA   0010\nB   0020\n")
	l := testLayout(t, `name: fixed
file: {type: fixed_width, skip_rows: 1}
fields:
  id: {start: 1, length: 4}
  amount: {start: 5, length: 4, scale: 0.1}
`)
	f := build(t, filepath.Join(dir, "cache"), request(t, fixed, l, nil))
	_, rows := readParquet(t, f.Path)
	if len(rows) != 2 || rows[0][0].Double() != 1 || rows[1][1].String() != "B" {
		t.Fatal(rows)
	}
	source := filepath.Join(dir, "scenarios.csv")
	writeSource(t, source, "preamble\nworld;time;5y\n1;0;  \"5\"\n1;1;6\n")
	scale := 0.01
	r, err := FromCSV(source, layout.CSVSpec{Delimiter: ';', Header: true, SkipRows: 1, TrimLeadingSpace: true}, []CSVColumn{
		{Name: "scenario", Column: "world", Kind: layout.Integer},
		{Name: "month", Column: "time", Kind: layout.Integer},
		{Name: "5y", Kind: layout.Number, Scale: &scale},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := build(t, filepath.Join(dir, "cache"), r)
	_, rows = readParquet(t, out.Path)
	if len(rows) != 2 || rows[0][0].Double() != 0.05 || rows[1][1].Int64() != 1 || rows[1][2].Int64() != 1 {
		t.Fatal(rows)
	}
}

func TestBoundedRowGroups(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "flows.csv")
	var b strings.Builder
	b.WriteString("asset_id,month,principal\n")
	for i := 0; i < 17000; i++ {
		fmt.Fprintf(&b, "A,%d,12.5\n", i)
	}
	writeSource(t, source, b.String())
	r, err := FromCSV(source, layout.CSVSpec{Header: true}, []CSVColumn{
		{Name: "asset_id", Kind: layout.Text}, {Name: "month", Kind: layout.Integer}, {Name: "principal", Kind: layout.Number},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := build(t, filepath.Join(dir, "cache"), r)
	p, rows := readParquet(t, out.Path)
	if out.Rows != 17000 || len(rows) != 17000 || len(p.RowGroups()) != 3 {
		t.Fatalf("rows %d, groups %d", out.Rows, len(p.RowGroups()))
	}
	for _, g := range p.RowGroups() {
		if g.NumRows() > 8192 {
			t.Fatal("unbounded row group")
		}
	}
}

func TestFailuresDoNotPublish(t *testing.T) {
	for _, bad := range []string{"NaN", "Inf", "not-a-number"} {
		t.Run(bad, func(t *testing.T) {
			dir := t.TempDir()
			source, root := filepath.Join(dir, "bad.csv"), filepath.Join(dir, "cache")
			writeSource(t, source, "value\n"+bad+"\n")
			r, err := FromCSV(source, layout.CSVSpec{Header: true}, []CSVColumn{{Name: "value", Kind: layout.Number}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Build(context.Background(), root, r); err == nil {
				t.Fatal("bad number accepted")
			}
			markers, err := filepath.Glob(filepath.Join(root, "*", "*.failure.json"))
			if err != nil || len(markers) != 1 {
				t.Fatalf("failure records %v: %v", markers, err)
			}
			if err := os.Remove(markers[0]); err != nil {
				t.Fatal(err)
			}
			assertNoArtifacts(t, root)
		})
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.csv")
	writeSource(t, source, "id\nA\n")
	r, err := FromCSV(source, layout.CSVSpec{Header: true}, []CSVColumn{{Name: "id"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Build(ctx, filepath.Join(dir, "cache"), r); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), filepath.Join(dir, "cache"), Request{}); err == nil {
		t.Fatal("zero request accepted")
	}
	if _, err := FromLayout(source, r.layout, []string{"missing"}); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func assertNoArtifacts(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			t.Errorf("partial artifact left behind: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
