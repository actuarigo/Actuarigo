package runner

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// withSize is an encoded entry with its header's decoded size replaced by n.
func withSize(t *testing.T, data []byte, n int64) []byte {
	t.Helper()
	i := bytes.IndexByte(data, '\n')
	build, _, ok := splitHeader(string(data[:i+1]))
	if !ok {
		t.Fatalf("header %q", data[:i+1])
	}
	return append([]byte(build+lcfSizeField+strconv.FormatInt(n, 10)+"\n"), data[i+1:]...)
}

// A stored result whose decoded size is over yamlx.MaxLCFBytes is refused
// before anything is decoded (VB01_13a, Q5; the overflow 2a's QA asked
// for): the body behind the header is not even gzip. A size over the
// in-flight limit is refused the same way, and a header that understates
// or overstates the stream is an error, never a result.
func TestLCFDecodedSizeLimit(t *testing.T) {
	// The in-flight limit raised above MaxLCFBytes: only MaxLCFBytes can
	// refuse the size.
	restore := projection.SetInFlightLimitForTest(yamlx.MaxLCFBytes + 1000)
	_, err := decodeLineResult(bytes.NewReader([]byte(lcfHeader() + lcfSizeField + strconv.FormatInt(yamlx.MaxLCFBytes+1, 10) + "\nnot gzip at all")))
	restore()
	if err == nil || !strings.Contains(err.Error(), "decoded size = "+strconv.FormatInt(yamlx.MaxLCFBytes+1, 10)+" is over the limit of "+strconv.FormatInt(yamlx.MaxLCFBytes, 10)+" (MaxLCFBytes") {
		t.Fatalf("over MaxLCFBytes: %v", err)
	}

	var b bytes.Buffer
	lr := &lineResult{res: projection.RunResult{Groups: map[string]*projection.Aggregate{}}, inforceSHA: "abc", readWarnings: []string{"w"}}
	if err := encodeLineResult(&b, lr); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	if got, err := decodeLineResult(bytes.NewReader(data)); err != nil || got == nil || got.inforceSHA != "abc" {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if line := string(data[:bytes.IndexByte(data, '\n')]); len(line) != len(lcfHeader()+lcfSizeField)+sizeDigits {
		t.Errorf("header %q: the size field is not %d digits", line, sizeDigits)
	}
	_, size, _ := splitHeader(string(data[:bytes.IndexByte(data, '\n')+1]))
	restore = projection.SetInFlightLimitForTest(size - 1)
	_, err = decodeLineResult(bytes.NewReader(data))
	restore()
	if err == nil || !strings.Contains(err.Error(), "held in flight = "+strconv.FormatInt(size, 10)) || strings.Contains(err.Error(), "MaxLCFBytes") {
		t.Errorf("over the in-flight limit: %v", err)
	}
	for _, n := range []int64{size - 1, size + 1} {
		if got, err := decodeLineResult(bytes.NewReader(withSize(t, data, n))); err == nil || got != nil {
			t.Errorf("header size %d for a %d-byte stream: %+v %v", n, size, got, err)
		}
	}
}

// Development builds can share a build identity. A stream with a prior
// format must still miss even when the rest of its header matches.
func TestLCFPriorFormatIsAMiss(t *testing.T) {
	var b bytes.Buffer
	if err := encodeLineResult(&b, &lineResult{inforceSHA: "abc"}); err != nil {
		t.Fatal(err)
	}
	prior := append([]byte("actuarigo-lcf 6"), b.Bytes()[len(lcfFormat):]...)
	if got, err := decodeLineResult(bytes.NewReader(prior)); err != nil || got != nil {
		t.Fatalf("prior format: got %+v, err %v; want a cache miss", got, err)
	}
}

// Through the store: entries over the limit are misses, each logged, and
// the lines are projected again; never a failed run.
func TestLCFStoreOversizeIsAMiss(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	root := t.TempDir()
	st := filepath.Join(root, "store")
	all, _ := storeRun(t, o, filepath.Join(root, "a"), st, true)
	entries := 0
	filepath.WalkDir(filepath.Join(st, "lcf"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(p, ".gob.gz") {
			return err
		}
		data, _ := os.ReadFile(p)
		entries++
		return os.WriteFile(p, withSize(t, data, yamlx.MaxLCFBytes+1), 0o644)
	})
	if entries == 0 {
		t.Fatal("no entries stored")
	}
	got, log := storeRun(t, o, filepath.Join(root, "b"), st, true)
	if !slices.Equal(got, all) {
		t.Errorf("re-projected %v, want every line %v", got, all)
	}
	if n := strings.Count(log, "is over the limit of "+strconv.FormatInt(yamlx.MaxLCFBytes, 10)); n != entries {
		t.Errorf("%d run log lines on the oversize entries, want %d:\n%s", n, entries, log)
	}
}
