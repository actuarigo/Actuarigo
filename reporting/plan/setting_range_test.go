package plan

import (
	"strings"
	"testing"
)

// IV1b: min: and max: belong to a rate, number or integer setting and read
// into its declaration; on any other kind, or reversed, a load error.
func TestSettingRangeLoad(t *testing.T) {
	head := "regime: r\nsettings:\n  - "
	tail := "\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n"
	p, err := Load(writePlan(t, t.TempDir(), head+"{name: z, kind: rate, min: 0, max: 1}"+tail))
	if err != nil {
		t.Fatal(err)
	}
	if d := p.Settings[0]; d.Min == nil || *d.Min != 0 || d.Max == nil || *d.Max != 1 {
		t.Errorf("range %v %v", d.Min, d.Max)
	}
	for kind, ok := range map[string]bool{"rate": true, "number": true, "integer": true, "text": false, "bool": false, "date": false, "choice": false} {
		extra := ""
		if kind == "choice" {
			extra = ", values: [a]"
		}
		_, err := Load(writePlan(t, t.TempDir(), head+"{name: z, kind: "+kind+", min: 0"+extra+"}"+tail))
		if ok != (err == nil) {
			t.Errorf("min on %s: %v", kind, err)
		}
		if !ok && (err == nil || !strings.Contains(err.Error(), "min and max belong to a rate, number or integer setting")) {
			t.Errorf("min on %s: %v", kind, err)
		}
	}
	if _, err := Load(writePlan(t, t.TempDir(), head+"{name: z, kind: text, max: 3}"+tail)); err == nil {
		t.Error("max on a text setting")
	}
	if _, err := Load(writePlan(t, t.TempDir(), head+"{name: z, kind: number, min: 2, max: 1}"+tail)); err == nil || !strings.Contains(err.Error(), "min 2 is above max 1") {
		t.Errorf("reversed: %v", err)
	}
}

func TestSettingRangeNotANumber(t *testing.T) {
	body := "regime: r\nsettings:\n  - {name: z, kind: rate, max: high}\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n"
	if _, err := Load(writePlan(t, t.TempDir(), body)); err == nil || !strings.Contains(err.Error(), "max high is not a number") {
		t.Errorf("%v", err)
	}
}
