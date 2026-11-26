package yamlx

import (
	"bytes"
	"strings"
	"testing"
)

func TestExpandFlowParents(t *testing.T) {
	raw := []byte("# keep header\nsettings:\n  test:\n    # user explanation\n    ecr: {default: 20, entities: {re: 125}} # keep user inline\n    untouched: {one: 1, two: 2}\n")
	next, err := ExpandFlowParents(raw, []string{"settings.test.ecr.entities.re"})
	if err != nil {
		t.Fatal(err)
	}
	for _, comment := range []string{"keep header", "user explanation", "keep user inline"} {
		if !strings.Contains(string(next), comment) {
			t.Fatalf("lost %s: %s", comment, next)
		}
	}
	patch, err := NewPatch(next)
	if err != nil {
		t.Fatal(err)
	}
	if err := patch.Set("settings.test.ecr.entities.re", func(string) string { return " 150" }, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patch.Bytes()), "re: 150") {
		t.Fatal(string(patch.Bytes()))
	}
	if !strings.Contains(string(next), "untouched: {one: 1, two: 2}") {
		t.Fatal("unrelated inline map changed", string(next))
	}
	noop, err := ExpandFlowParents(raw, []string{"settings.test.untouched"})
	if err != nil || !bytes.Equal(raw, noop) {
		t.Fatalf("unneeded expansion was not byte exact: %v %s", err, noop)
	}
}
