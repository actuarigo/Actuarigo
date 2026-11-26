package layout

import (
	"errors"
	"slices"
	"strings"
)

// FieldError is an error about a record's fields: the catalogue's names
// (graded, graded_pcts) or declared attributes' names, in the order the
// message names them. Its message is Err's: naming the fields changes no
// text. The reader passes them to Reject (Rejection.Fields).
type FieldError struct {
	Fields []string
	Err    error
}

func (e *FieldError) Error() string { return e.Err.Error() }
func (e *FieldError) Unwrap() error { return e.Err }

// FieldErr is err about the given fields; nil for a nil err. It copies
// fields, so that they do not escape: a check that passes allocates
// nothing.
func FieldErr(err error, fields ...string) error {
	if err == nil {
		return nil
	}
	return &FieldError{Fields: slices.Clone(fields), Err: err}
}

// ErrFields are the fields the first FieldError in err's chain names (nil
// for none).
func ErrFields(err error) []string {
	var fe *FieldError
	if errors.As(err, &fe) {
		return fe.Fields
	}
	return nil
}

// FieldErrs collects a row's messages, joined by "; ", and the fields they
// name, each once.
type FieldErrs struct {
	msgs, fields []string
}

// Add adds a message about fields.
func (l *FieldErrs) Add(msg string, fields ...string) {
	l.msgs = append(l.msgs, msg)
	l.Name(fields...)
}

// Name adds fields the messages are about.
func (l *FieldErrs) Name(fields ...string) {
	for _, f := range fields {
		if !slices.Contains(l.fields, f) {
			l.fields = append(l.fields, f)
		}
	}
}

// Merge adds o's messages and fields.
func (l *FieldErrs) Merge(o FieldErrs) {
	l.msgs = append(l.msgs, o.msgs...)
	l.Name(o.fields...)
}

// Empty reports whether there are no messages.
func (l *FieldErrs) Empty() bool { return len(l.msgs) == 0 }

// Joined is the messages as one, prefixed (a record's id and ": ", or
// nothing), about every field named.
func (l *FieldErrs) Joined(prefix string) error {
	return FieldErr(errors.New(prefix+strings.Join(l.msgs, "; ")), l.fields...)
}

// Rejection is a row the reader rejected (Reader.Reject): its line, the row
// as read (the delimited fields, or the fixed-width line as one item; a
// copy) and the reason. Fields are the fields the reason is about (nil when
// it names none: a row the CSV reader could not split), and Values the raw
// text of each of them in the row, as read, before any code table (a field
// or attribute the layout does not map has none).
type Rejection struct {
	Line   int
	Raw    []string
	Reason string
	Fields []string
	Values map[string]string
}

// ReadStats counts the rows a Reader has read after the header: Read is
// every row (blank and whitespace-only lines aside), Accepted those accepted,
// Rejected those passed to Reject, LeftOut those Keep left out, Filtered
// those a record filter passed over (Read is their sum).
type ReadStats struct {
	Read, Accepted, Rejected, LeftOut, Filtered int
}
