package projection

import "github.com/actuarigo/actuarigo/internal/layout"

// FieldError is an error about a record's fields: the in-force catalogue's
// names (graded, graded_pcts) or declared attributes' names, in the order
// the message names them. Its message is Err's: naming the fields changes
// no text. The in-force reader passes them to Reject (Rejection.Fields).
type FieldError = layout.FieldError

// fieldErr is err about the given fields; nil for a nil err (layout.FieldErr:
// a check that passes allocates nothing, TestAllocsPerPolicy).
func fieldErr(err error, fields ...string) error { return layout.FieldErr(err, fields...) }

// fieldErrs collects a row's messages and the fields they name.
type fieldErrs = layout.FieldErrs

// Rejection is a row the in-force reader rejected (InforceReader.Reject):
// its line, the row as read, the reason, the fields the reason is about and
// their raw values (layout.Rejection).
type Rejection = layout.Rejection
