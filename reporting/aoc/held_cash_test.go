package aoc

import (
	"bytes"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/goccy/go-yaml"
)

func TestRestoreHeldCashOnly(t *testing.T) {
	held := []byte("format_version: 1\nsegments:\n  - {name: trust, entity: company, portfolios: [fw_7], opening_cash: 123.45678901234567}\n  - {name: pooled, entity: old_entity, portfolios: [general]}\n")
	current := []byte("format_version: 1\nsegments:\n  - {name: trust, entity: company, portfolios: [fw_7]}\n  - {name: pooled, entity: new_entity, portfolios: [new_portfolio]}\n")
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "absent", true: "explicit"}[explicit], func(t *testing.T) {
			body := current
			if explicit {
				body = bytes.Replace(body, []byte("portfolios: [fw_7]}"), []byte("portfolios: [fw_7], opening_cash: -12.345678901234567}"), 1)
			}
			got, e := restoreCashFields(held, body, []string{"trust"})
			if e != nil {
				t.Fatal(e)
			}
			var doc struct {
				Segments []struct {
					Name, Entity string
					Portfolios   []string
					OpeningCash  *float64 `yaml:"opening_cash"`
				}
			}
			if e := yaml.Unmarshal(got, &doc); e != nil {
				t.Fatal(e)
			}
			if explicit {
				if doc.Segments[0].OpeningCash == nil || *doc.Segments[0].OpeningCash != -12.345678901234567 {
					t.Fatal("current explicit cash not exact")
				}
			} else if doc.Segments[0].OpeningCash != nil {
				t.Fatal("absent current field became assumed numeric zero")
			}
			if doc.Segments[1].Entity != "old_entity" || doc.Segments[1].Portfolios[0] != "general" {
				t.Fatalf("unrelated current structure moved early: %s", got)
			}
		})
	}
	same, e := restoreCashFields(held, current, nil)
	if e != nil || !bytes.Equal(same, held) {
		t.Fatal("no rolled cash changed bytes")
	}
}
func TestRestoreHeldCashAmbiguousOrChangedMembership(t *testing.T) {
	held := []byte("segments:\n  - {name: trust, entity: company, portfolios: [fw_7], opening_cash: 1}\n")
	for _, body := range []string{"segments: []\n", "segments:\n  - {name: renamed, entity: company, portfolios: [fw_7]}\n", "segments:\n  - {name: trust, entity: company, portfolios: [other]}\n", "segments:\n  - {name: trust, entity: company, portfolios: [fw_7]}\n  - {name: trust, entity: company, portfolios: [fw_7]}\n"} {
		if _, e := restoreCashFields(held, []byte(body), []string{"trust"}); e == nil {
			t.Fatalf("ambiguous mapping accepted: %s", body)
		}
	}
}
func TestRestoreHeldCashInputRoleAndBlob(t *testing.T) {
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	heldBody := []byte("segments:\n  - {name: trust, entity: company, portfolios: [fw_7], opening_cash: 12}\n")
	ownBody := []byte("segments:\n  - {name: trust, entity: company, portfolios: [fw_7], opening_cash: 3}\n")
	h, e := put(st, heldBody)
	if e != nil {
		t.Fatal(e)
	}
	own, e := put(st, ownBody)
	if e != nil {
		t.Fatal(e)
	}
	r := &rolled{cashFields: map[string][]string{"segments.yaml": {"trust"}}}
	held := InputSet{files: map[string]entry{"segments.yaml": {hash: h, roles: []string{"structure"}}}}
	current := InputSet{files: map[string]entry{"segments.yaml": {hash: own, roles: []string{"structure"}}}}
	got, notes, e := r.restoreHeldCash(st, held, current)
	if e != nil {
		t.Fatal(e)
	}
	if got.files["segments.yaml"].hash != own || got.files["segments.yaml"].roles[0] != "structure" || len(notes) != 1 || !strings.Contains(notes[0], "presence/value restored") {
		t.Fatalf("wrong field/role/blob %+v notes %v", got, notes)
	}
	if held.files["segments.yaml"].hash != h {
		t.Fatal("previous rung mutated")
	}
}
