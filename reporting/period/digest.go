package period

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// lineOutput is what an LCF or run node writes of its line values (finding
// 2 of 6a's QA): a few scalars from each projected line (its PV of net cash
// flow, PV of premiums, policies and policies in force at the end) and a
// note with the SHA-256 digest of the whole line result (every aggregate of
// every group, bit for bit), so Verify, which compares the results files to
// the byte, proves the projected numbers reproduce and not only the nodes
// derived from them.
//
// alterLine, set by a test, changes each line value before it is written
// (a result altered in a re-run, its node key unchanged).
var alterLine func(*runner.LineValue)

func lineOutput(r *compile.Result) (scalars []rungraph.Scalar, notes []string) {
	var values []*runner.LineValue
	if r.Line != nil {
		values = append(values, r.Line)
	}
	lines := make([]string, 0, len(r.Lines))
	for l := range r.Lines {
		lines = append(lines, l)
	}
	sort.Strings(lines)
	for _, l := range lines {
		for _, v := range r.Lines[l] {
			if v != nil {
				values = append(values, v)
			}
		}
	}
	for _, v := range values {
		if alterLine != nil {
			alterLine(v)
		}
		owner := v.Line
		if t := v.Total(); t != nil {
			for _, s := range []struct {
				name  string
				value float64
			}{
				{"pv_net_cash_flow", t.PV.OutgoLessPremiums()},
				{"pv_premiums", t.PV.Premiums},
				{"policies", t.Policies},
				{"end_in_force", t.EndInForce},
			} {
				scalars = append(scalars, rungraph.Scalar{Name: s.name, Level: "line", Owner: owner, Value: s.value, Scenario: v.Scenario})
			}
		}
		notes = append(notes, fmt.Sprintf("line %s scenario %d: result digest sha256 %s", owner, v.Scenario, lineDigest(v)))
	}
	return scalars, notes
}

// lineDigest is the SHA-256 of a line value's groups (by group, sorted)
// and its rejected records by reason: every number bit for bit.
func lineDigest(v *runner.LineValue) string {
	h := sha256.New()
	groups := v.Groups()
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		io.WriteString(h, "group "+strconv.Quote(k)+"\n")
		digestValue(h, reflect.ValueOf(groups[k]), 0)
	}
	io.WriteString(h, "rejected\n")
	digestValue(h, reflect.ValueOf(v.Rejected()), 0)
	return hex.EncodeToString(h.Sum(nil))
}

// digestValue writes a value into h, deterministically: floats by their
// bits, maps by sorted key, structs by exported field. What gob (the LCF
// store's codec) does not keep is not digested: a nil and an empty slice or
// map read alike, a nil pointer as its zero value, unexported fields not at
// all, so a line served from the store digests as the line projected.
func digestValue(h hash.Hash, v reflect.Value, depth int) {
	if depth > 32 {
		io.WriteString(h, "deep;")
		return
	}
	var b [8]byte
	switch v.Kind() {
	case reflect.Invalid:
		io.WriteString(h, "nil;")
	case reflect.Float32, reflect.Float64:
		binary.LittleEndian.PutUint64(b[:], math.Float64bits(v.Float()))
		h.Write(b[:])
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		binary.LittleEndian.PutUint64(b[:], uint64(v.Int()))
		h.Write(b[:])
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		binary.LittleEndian.PutUint64(b[:], v.Uint())
		h.Write(b[:])
	case reflect.Bool:
		if v.Bool() {
			io.WriteString(h, "t;")
		} else {
			io.WriteString(h, "f;")
		}
	case reflect.String:
		io.WriteString(h, strconv.Quote(v.String())+";")
	case reflect.Pointer:
		if v.IsNil() { // as the zero value: gob, the LCF store's codec, does not tell them apart
			digestValue(h, reflect.Zero(v.Type().Elem()), depth+1)
			return
		}
		digestValue(h, v.Elem(), depth+1)
	case reflect.Interface:
		if v.IsNil() {
			io.WriteString(h, "nil;")
			return
		}
		digestValue(h, v.Elem(), depth+1)
	case reflect.Slice, reflect.Array:
		io.WriteString(h, "["+strconv.Itoa(v.Len())+";")
		for i := 0; i < v.Len(); i++ {
			digestValue(h, v.Index(i), depth+1)
		}
		io.WriteString(h, "]")
	case reflect.Map:
		keys := v.MapKeys() // nil and empty alike, as gob decodes them
		sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
		io.WriteString(h, "{"+strconv.Itoa(len(keys))+";")
		for _, k := range keys {
			digestValue(h, k, depth+1)
			digestValue(h, v.MapIndex(k), depth+1)
		}
		io.WriteString(h, "}")
	case reflect.Struct:
		t := v.Type()
		io.WriteString(h, "("+t.Name()+";")
		for i := 0; i < v.NumField(); i++ {
			if !t.Field(i).IsExported() {
				continue // not in the LCF store's encoding either
			}
			io.WriteString(h, t.Field(i).Name+"=")
			digestValue(h, v.Field(i), depth+1)
		}
		io.WriteString(h, ")")
	default: // funcs, channels: their presence only
		io.WriteString(h, v.Kind().String()+";")
	}
}
