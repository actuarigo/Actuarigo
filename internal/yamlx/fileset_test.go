package yamlx

import (
	"errors"
	"reflect"
	"testing"
)

type setFiles struct {
	data        map[string][]byte
	calls, fail int
}

func (f *setFiles) Exists(p string) bool          { _, ok := f.data[p]; return ok }
func (f *setFiles) Read(p string) ([]byte, error) { return append([]byte(nil), f.data[p]...), nil }
func (f *setFiles) Remove(p string) error         { delete(f.data, p); return nil }
func (f *setFiles) Write(p string, b []byte) error {
	f.calls++
	if f.calls == f.fail {
		return errors.New("injected")
	}
	f.data[p] = append([]byte(nil), b...)
	return nil
}
func TestWriteFileSetRollback(t *testing.T) {
	changes := []FileChange{{"entities", []byte("new entities")}, {"blocks", []byte("new blocks")}, {"segments", []byte("new segments")}, {"projection", []byte("new projection")}}
	for fail := 1; fail <= len(changes); fail++ {
		t.Run(string(rune('0'+fail)), func(t *testing.T) {
			initial := map[string][]byte{"entities": []byte("old entities"), "segments": []byte("old segments"), "projection": []byte("old projection")}
			files := &setFiles{data: map[string][]byte{}, fail: fail}
			for k, v := range initial {
				files.data[k] = v
			}
			if err := WriteFileSet(files, changes); err == nil {
				t.Fatal("failure missing")
			}
			if !reflect.DeepEqual(initial, files.data) {
				t.Fatalf("partial save: %q", files.data)
			}
		})
	}
}
func TestWriteFileSetNoOp(t *testing.T) {
	f := &setFiles{data: map[string][]byte{"a": []byte("same")}}
	if err := WriteFileSet(f, []FileChange{{"a", []byte("same")}}); err != nil || f.calls != 0 {
		t.Fatalf("%v calls %d", err, f.calls)
	}
}
