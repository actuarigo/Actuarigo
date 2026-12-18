package gui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The file caches are shared by every server in the process, so they are
// bounded: the browser suite starts hundreds of servers, each on its own
// copy of the files, and an unbounded cache held every copy's reads (the
// suite's test process grew past 12 GB and was killed).
func TestLRUBounded(t *testing.T) {
	c := newLRU[int, int](3)
	for i := range 10 {
		c.put(i, i)
	}
	if c.len() != 3 {
		t.Fatalf("holds %d entries, want 3", c.len())
	}
	c.get(7) // 7 the most recently used: 8 is dropped next
	c.put(10, 10)
	for _, k := range []int{7, 9, 10} {
		if _, ok := c.get(k); !ok {
			t.Errorf("%d dropped", k)
		}
	}
	if _, ok := c.get(8); ok {
		t.Error("8, the least recently used, kept")
	}
}

// stampsSettleAtOnce treats every file as settled (stampSettled 0) for
// the test, so a file just copied is kept.
func stampsSettleAtOnce(t *testing.T) {
	old := stampSettled
	stampSettled = 0
	t.Cleanup(func() { stampSettled = old })
}

// swapOnOpen is the disk, but its first Open of path writes with over the
// file first: a save between the summary's stat and its read.
type swapOnOpen struct {
	Files
	path string
	with []byte
	done bool
}

func (s *swapOnOpen) Open(p string) (io.ReadCloser, error) {
	if p == s.path && !s.done {
		s.done = true
		if err := os.WriteFile(p, s.with, 0o644); err != nil {
			return nil, err
		}
	}
	return s.Files.Open(p)
}

// countOpens is the disk, counting the Opens of path.
type countOpens struct {
	Files
	path string
	n    int
}

func (c *countOpens) Open(p string) (io.ReadCloser, error) {
	if p == c.path {
		c.n++
	}
	return c.Files.Open(p)
}

// A summary read while its file was written is not kept: the file
// replaced during the read, then put back, is read again (the warm cache
// once kept the replacement's 1 record against the original's stamp).
func TestSummaryWrittenDuringReadNotKept(t *testing.T) {
	stampsSettleAtOnce(t)
	td := copyTree(t)
	inforce := filepath.Join(td, "modelpoints_term.csv")
	layout := filepath.Join(td, "inforce", "actuarigo_standard.yaml")
	disk := (&Server{}).files()
	original, err := os.ReadFile(inforce)
	if err != nil {
		t.Fatal(err)
	}
	header, rest, _ := bytes.Cut(original, []byte("\n"))
	first, _, _ := bytes.Cut(rest, []byte("\n"))
	one := append(append(append([]byte{}, header...), '\n'), append(first, '\n')...)
	want := summarize(disk, inforce, layout, "").Records
	if want < 2 {
		t.Fatalf("the fixture has %d records", want)
	}
	summaryCache.drop(func(summaryKey) bool { return true })

	during := summarize(&swapOnOpen{Files: disk, path: inforce, with: one}, inforce, layout, "")
	if during.Records != 1 {
		t.Fatalf("read during the save: %d records, want the replacement's 1", during.Records)
	}
	if err := os.WriteFile(inforce, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := summarize(disk, inforce, layout, "").Records; got != want {
		t.Fatalf("the original put back: %d records, want %d", got, want)
	}
}

// A cache hit stats the in-force file and never reads it: a large file is
// not read again on every page open.
func TestSummaryHitDoesNotRead(t *testing.T) {
	stampsSettleAtOnce(t)
	td := copyTree(t)
	inforce := filepath.Join(td, "modelpoints_term.csv")
	layout := filepath.Join(td, "inforce", "actuarigo_standard.yaml")
	files := &countOpens{Files: (&Server{}).files(), path: inforce}
	first := summarize(files, inforce, layout, "")
	if first.Error != "" {
		t.Fatal(first.Error)
	}
	opened := files.n
	if summarize(files, inforce, layout, "") != first {
		t.Fatal("the second summary was read again, not taken from the cache")
	}
	if files.n != opened {
		t.Fatalf("a cache hit opened the in-force file %d times", files.n-opened)
	}
}

// A file changed within one tick of the clock, its size and modification
// time kept, is read again: its status change time moves (Linux and Mac;
// Windows gives none). The index's file reads compare the contents.
func TestFileCachesSeeAnEditInOneTick(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no status change time on " + runtime.GOOS)
	}
	stampsSettleAtOnce(t)
	td := copyTree(t)
	inforce := filepath.Join(td, "modelpoints_term.csv")
	layout := filepath.Join(td, "inforce", "actuarigo_standard.yaml")
	files := (&Server{}).files()

	first := summarize(files, inforce, layout, "")
	if first.Error != "" {
		t.Fatal(first.Error)
	}
	raw, err := os.ReadFile(inforce)
	if err != nil {
		t.Fatal(err)
	}
	line := raw[bytes.IndexByte(raw, '\n')+1:]
	line = line[:bytes.IndexByte(line, '\n')]
	if !bytes.Contains(line, []byte("M")) {
		t.Fatalf("%s: the first record has no M to change: %s", inforce, line)
	}
	rewrite(t, inforce, string(line), string(bytes.Replace(line, []byte("M"), []byte("F"), 1)))
	if summarize(files, inforce, layout, "") == first {
		t.Fatal("the file changed within one modification time and the old summary was given")
	}

	doc, ok := tableDoc(files, layout)
	if !ok {
		t.Fatal("layout not read")
	}
	lraw, err := os.ReadFile(layout)
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(lraw, []byte("{column: "))
	if i < 0 {
		t.Fatalf("%s: no column", layout)
	}
	col := string(lraw[i : i+len("{column: ")+3])
	rewrite(t, layout, col, col[:len(col)-3]+"ZZZ")
	again, ok := tableDoc(files, layout)
	if !ok {
		t.Fatal("layout not read after the change")
	}
	if !strings.Contains(fmt.Sprint(again), "ZZZ") || strings.Contains(fmt.Sprint(doc), "ZZZ") {
		t.Fatal("the layout changed within one modification time and the old read was given")
	}
}
