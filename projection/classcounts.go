package projection

// The in-force file's (sex, smoker, class) combinations, for the class
// check (EM_2b, assumptions.ClassGaps): a pass over the file reading only
// those three columns, through the layout's code tables and blanks, before
// any record is built or projected.

import (
	"errors"
	"io"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
)

// classFields are the in-force fields a policy's key into a keyed table
// is read from.
var classFields = []string{"sex", "smoker", "uw_class"}

// errNoKey rejects a row whose key does not read: the record's own read
// reports it.
var errNoKey = errors.New("no table key")

// ClassKey is a record's key into a keyed table from its sex, smoker and
// uw_class as the layout reads them (code tables and blanks applied): a
// blank smoker or class is the composite. ok is false when one does not
// read: the record's own read rejects it.
func ClassKey(sex, smoker, class string) (k assumptions.TableKey, ok bool) {
	var err error
	if k.Sex, err = assumptions.ParseSex(sex); err != nil {
		return k, false
	}
	if smoker != "" {
		if k.Smoker, err = assumptions.ParseSmokerStatus(smoker); err != nil {
			return k, false
		}
	}
	if class != "" {
		if k.UWClass, err = assumptions.ParseUWClass(class); err != nil {
			return k, false
		}
	}
	return k, true
}

// ClassCounts counts the records of an in-force file in layout l by key
// (ClassKey), reading only the key columns and the columns the line's
// keep_records test (a row they leave out is not counted). A row whose
// key does not read is not counted. ok is false, with nothing read, when
// the layout gives a key field by rules or a table (UI03): that is read
// per record, from fields this pass does not read.
func ClassCounts(in io.Reader, l *InforceLayout, line string, keep []KeepRule) (counts map[assumptions.TableKey]int, ok bool, err error) {
	for _, d := range l.Derived() {
		if slices.Contains(classFields, d.Field) {
			return nil, false, nil
		}
	}
	names := slices.Clone(classFields)
	for _, r := range keep {
		names = append(names, r.Field)
	}
	only := &InforceLayout{l.Only(names...)}
	r, err := layout.NewReader(in, only.Layout)
	if err != nil {
		return nil, false, err
	}
	if len(keep) > 0 {
		k, err := newKeeper(line, keep, only)
		if err != nil {
			return nil, false, err
		}
		r.Keep = k.keep
	}
	counts = map[assumptions.TableKey]int{}
	r.Accept = func(row *layout.Row) error {
		k, ok := ClassKey(row.Fields[fSex], row.Fields[fSmoker], row.Fields[fClass])
		if !ok {
			return errNoKey
		}
		counts[k]++
		return nil
	}
	r.Reject = func(layout.Rejection) {}
	for {
		if err := r.Next(); err == io.EOF {
			return counts, true, nil
		} else if err != nil {
			return nil, false, err
		}
	}
}
