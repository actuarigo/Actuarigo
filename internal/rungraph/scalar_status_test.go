package rungraph

import (
	"bytes"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestSuccessfulNoScalarStatusCodec(t *testing.T) {
	dir := t.TempDir()
	notice := yamlx.UnvettedNote
	value := &NodeOutput{SuccessfulNoScalar: true, Notes: []string{"not computed: incidental legacy wording", notice}}
	if err := WriteOutput(dir, "empty", value); err != nil {
		t.Fatal(err)
	}
	got, err := ReadScalars(dir, "empty")
	if err != nil {
		t.Fatal(err)
	}
	if !got.SuccessfulNoScalar || got.NotComputed != "" || len(got.Scalars) != 0 || len(got.Notes) != 2 {
		t.Fatal("authoritative current status lost", got)
	}
	for _, bad := range []*NodeOutput{
		{SuccessfulNoScalar: true, Scalars: []Scalar{{Name: "zero", Value: 0}}},
		{SuccessfulNoScalar: true, NotComputed: "not computed: input unavailable"},
	} {
		if err := WriteOutput(dir, "bad", bad); err == nil {
			t.Fatal("contradictory status written", bad)
		}
	}
	for _, tail := range []string{
		"scalars: [{name: zero, value: 0}]\n",
		"scalars: []\nnot_computed: 'not computed: missing curve'\n",
	} {
		raw := []byte("format_version: 1\nnode: bad\nsuccessful_no_scalar: true\n" + tail)
		before := bytes.Clone(raw)
		if _, err := ReadScalarsWith(dir, "bad", func(string) ([]byte, error) { return raw, nil }); err == nil {
			t.Fatal("contradictory saved status accepted")
		}
		if !bytes.Equal(before, raw) {
			t.Fatal("artifact changed on read")
		}
	}
}
