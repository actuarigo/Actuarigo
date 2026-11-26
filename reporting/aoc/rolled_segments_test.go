package aoc

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestRolledStandaloneCash(t *testing.T) {
	body := []byte("format_version: 1\nsegments:\n  - {name: pooled, entity: company, portfolios: [general]}\n  - {name: trust, entity: company, portfolios: [fw_7], where: {segment: tr07}, opening_cash: 0}\n  - {name: other, entity: company, portfolios: [other]}\n")
	got, names, err := rolledSegmentCash(body, map[string]float64{"trust": 123.45678901234567, "other": -8.5})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names, []string{"trust", "other"}) {
		t.Fatal(names)
	}
	var doc struct {
		Segments []struct {
			Name       string
			Entity     string
			Portfolios []string
			Where      map[string]string
			Cash       *float64 `yaml:"opening_cash"`
		}
	}
	if err := yaml.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Segments[0].Cash != nil || *doc.Segments[1].Cash != 123.45678901234567 || *doc.Segments[2].Cash != -8.5 {
		t.Fatalf("cash not preserved: %s", got)
	}
	if doc.Segments[1].Where["segment"] != "tr07" || !reflect.DeepEqual(doc.Segments[1].Portfolios, []string{"fw_7"}) || doc.Segments[1].Entity != "company" {
		t.Fatalf("lost original role/partition: %s", got)
	}
	same, names, err := rolledSegmentCash(body, map[string]float64{"not_present": 9})
	if err != nil || len(names) != 0 || !bytes.Equal(same, body) {
		t.Fatal("unmatched/pooled structure bytes changed")
	}
}

func TestRolledSegmentCashRejectsMalformedStructure(t *testing.T) {
	for _, body := range []string{"segments: invalid\n", "segments: [invalid]\n"} {
		if _, _, err := rolledSegmentCash([]byte(body), map[string]float64{"trust": 1}); err == nil {
			t.Fatalf("accepted malformed segment declaration %q", body)
		}
	}
}
