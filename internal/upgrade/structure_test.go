package upgrade

import "testing"

func TestStructureKinds(t *testing.T) {
	for text, want := range map[string]string{
		"entities:\n  - {name: a}\n":                  KindEntities,
		"format_version: 1\nblocks:\n  - {name: a}\n": KindBlocks,
		"segments:\n  - {name: a, portfolios: [p]}\n": KindSegments,
		"extends: x.yaml\nformat_version: 1\n":        "",
	} {
		if got := Kind([]byte(text)); got != want {
			t.Errorf("Kind(%q) = %q, want %q", text, got, want)
		}
	}
	for _, k := range []string{KindEntities, KindBlocks, KindSegments} {
		if Current(k) != 1 {
			t.Errorf("Current(%s) = %d, want 1", k, Current(k))
		}
		// A file without format_version gets the line; a file with it is current.
		out, made, err := Text([]byte("entities: []\n"), k)
		if err != nil || len(made) != 1 || made[0] != "format_version: 1" {
			t.Errorf("%s: got %q %v %v", k, out, made, err)
		}
		again, made, err := Text(out, k)
		if err != nil || len(made) != 0 || string(again) != string(out) {
			t.Errorf("%s: a version 1 file is current: got %q %v %v", k, again, made, err)
		}
	}
}
