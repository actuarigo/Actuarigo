package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func blobFiles(t *testing.T, s *Store) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(s.blobs(), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestPutTwiceStoresOnce(t *testing.T) {
	s := open(t)
	h1, n1, err := s.Put(strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	h2, n2, err := s.Put(strings.NewReader("hello"))
	if err != nil || h1 != h2 || n1 != 5 || n2 != 5 {
		t.Fatalf("got %v %v %v %v %v", h1, h2, n1, n2, err)
	}
	if f := blobFiles(t, s); len(f) != 1 || f[0] != s.Path(h1) {
		t.Fatalf("files %v", f)
	}
	if tmp, _ := os.ReadDir(filepath.Join(s.root, "blobs", "tmp")); len(tmp) != 0 {
		t.Fatalf("leftover temp files: %v", tmp)
	}
	if !s.Has(h1) || s.Has(Hash(strings.Repeat("0", 64))) {
		t.Fatal("Has")
	}
	r, err := s.Open(h1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	r.Close()
	if err != nil || string(b) != "hello" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestHashMatchesSHA256OfFile(t *testing.T) {
	s := open(t)
	p := filepath.Join(t.TempDir(), "f.csv")
	data := []byte("a,b\n1,2\n")
	os.WriteFile(p, data, 0o644)
	sum := sha256.Sum256(data)
	h, err := s.PutFile(p)
	if err != nil || string(h) != hex.EncodeToString(sum[:]) {
		t.Fatalf("%v %v", h, err)
	}
}

func TestCorruptedBlobFailsAtEOF(t *testing.T) {
	s := open(t)
	h, _, _ := s.Put(bytes.NewReader([]byte("original bytes")))
	os.WriteFile(s.Path(h), []byte("altered bytes!"), 0o644)
	r, err := s.Open(h)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, err = io.ReadAll(r)
	if err == nil || !strings.Contains(err.Error(), string(h)) {
		t.Fatalf("want error naming the hash, got %v", err)
	}
}

func TestSweepRemovesExactlyUnreferenced(t *testing.T) {
	s := open(t)
	a, _, _ := s.Put(strings.NewReader("aaa"))
	b, _, _ := s.Put(strings.NewReader("bbbb"))
	c, _, _ := s.Put(strings.NewReader("ccccc"))
	n, size, err := s.Sweep(func(h Hash) bool { return h == b })
	if err != nil || n != 2 || size != 8 {
		t.Fatalf("%d %d %v", n, size, err)
	}
	if s.Has(a) || !s.Has(b) || s.Has(c) {
		t.Fatal("wrong blobs left")
	}
}

type gen struct{ left int64 }

func (g *gen) Read(p []byte) (int, error) {
	if g.left <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > g.left {
		n = g.left
	}
	for i := int64(0); i < n; i++ {
		p[i] = byte(i * 7)
	}
	g.left -= n
	return int(n), nil
}

func TestPutLargeStreamBoundedHeap(t *testing.T) {
	if testing.Short() {
		t.Skip("200 MB stream")
	}
	s := open(t)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, n, err := s.Put(&gen{left: 200 << 20})
	runtime.ReadMemStats(&after)
	if err != nil || n != 200<<20 {
		t.Fatalf("%d %v", n, err)
	}
	if grew := int64(after.HeapInuse) - int64(before.HeapInuse); grew > 16<<20 {
		t.Fatalf("heap grew %d bytes", grew)
	}
}
