package reinsurance

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A policy a table of shares has no row for is not ceded, on a layered
// treaty too, whose share left out (or a rule with no value) is all of the
// layer: quota_share declares it on the key.
func TestQuotaShareTableMissIsNotCeded(t *testing.T) {
	f, ok := reflect.TypeFor[treatyFile]().FieldByName("QuotaShare")
	if !ok || yamlx.BlankOf(f).NoRow != "not ceded" {
		t.Errorf("quota_share does not declare a table's missing row as not ceded: %+v", yamlx.BlankOf(f))
	}
	shares := filepath.Join(t.TempDir(), "shares.csv")
	if err := os.WriteFile(shares, []byte("plan_code,value\nA,0.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, layered := range []bool{true, false} {
		edge := ""
		if layered {
			edge = "excess_of_retention: 1000, "
		}
		for read, other := range map[string]float64{
			"{from_table: shares.csv}":                     0,
			"[{from_table: shares.csv}]":                   0,
			"[{plan: A, value: 0.4}, {value: ~}]":          1,
			"[{plan: A, value: 0.4}, {plan: B, value: 0}]": 0,
		} {
			if !layered {
				other = 0
			}
			ts := mustLoad(t, "treaties:\n"+yrtLine("pool", edge+"quota_share: "+strings.ReplaceAll(read, "shares.csv", shares)))
			for plan, want := range map[string]float64{"A": 0.4, "B": other} {
				if got, err := ts.Treaties[0].layerShare(assumptions.Policy{PlanCode: plan}); err != nil || got != want {
					t.Errorf("layered %v, %s, plan %s: share %v %v, want %v", layered, read, plan, got, err, want)
				}
			}
		}
	}
}
