package rungraph

import (
	"bytes"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestLegacyScalarlessUnavailableSentinel(t *testing.T) {
	notice := yamlx.UnvettedNote
	for _, test := range []struct {
		name, scalars, note string
		unavailable         bool
	}{
		{"explicit scalarless", "[]", "not computed: missing curve", true},
		{"real zero", "[{name: value, level: block, owner: account, value: 0}]", "not computed: legacy note does not override a number", false},
		{"actual old placeholder", "[{name: basis/value, level: line, owner: '', value: 0}]", "not computed: missing curve", true},
		{"owner-qualified full-name zero", "[{name: basis/value, level: block, owner: account, value: 0}]", "not computed: incidental note", false},
		{"otherwise named zero", "[{name: value, level: line, owner: '', value: 0}]", "not computed: incidental note", false},
		{"wrong level zero", "[{name: basis/value, level: entity, owner: '', value: 0}]", "not computed: incidental note", false},
		{"scenario zero", "[{name: basis/value, level: line, owner: '', value: 0, scenario: 1}]", "not computed: incidental note", false},
		{"provenance zero", "[{name: basis/value, level: line, owner: '', value: 0, provenance: [actual]}]", "not computed: incidental note", false},
		{"no explicit sentinel", "[{name: basis/value, level: line, owner: '', value: 0}]", "No numerical output was retained", false},
		{"multiple retained scalars", "[{name: basis/value, level: line, owner: '', value: 0}, {name: other, level: line, owner: '', value: 0}]", "not computed: incidental note", false},
		{"ordinary scalarless", "[]", "No numerical output was retained", false},
		{"non-sentinel wording", "[]", "not computed elsewhere", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := []byte("format_version: 1\nnode: basis/value\nscalars: " + test.scalars + "\nnotes:\n- \"" + test.note + "\"\n- \"" + notice + "\"\n")
			before := bytes.Clone(raw)
			got, err := ReadScalarsWith("saved", "basis/value", func(string) ([]byte, error) { return raw, nil })
			if err != nil {
				t.Fatal(err)
			}
			if (got.NotComputed != "") != test.unavailable {
				t.Fatal(got.NotComputed)
			}
			if !strings.Contains(strings.Join(got.Notes, " "), notice) || !bytes.Equal(raw, before) {
				t.Fatal("notice lost or artifact rewritten")
			}
			if test.name == "actual old placeholder" && len(got.Scalars) != 0 {
				t.Fatal("legacy placeholder exposed as a number")
			}
			if !test.unavailable && test.scalars != "[]" && (len(got.Scalars) == 0 || got.Scalars[0].Value != 0) {
				t.Fatal("zero lost")
			}
		})
	}
}

func TestReservedPlaceholderWithTypedUnavailableStatus(t *testing.T) {
	raw := []byte("format_version: 1\nnode: basis/value\nnot_computed: 'not computed: missing curve'\nscalars: [{name: basis/value, level: line, owner: '', value: 0}]\nnotes: ['not computed: missing curve']\n")
	before := bytes.Clone(raw)
	got, err := ReadScalarsWith("saved", "basis/value", func(string) ([]byte, error) { return raw, nil })
	if err != nil {
		t.Fatal(err)
	}
	if got.NotComputed != "not computed: missing curve" || len(got.Scalars) != 0 || !bytes.Equal(before, raw) {
		t.Fatal("reserved placeholder leaked through typed readback", got)
	}
}
