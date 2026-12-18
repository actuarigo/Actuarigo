package reporting

import _ "embed"

// ActualsTemplate is the blank actuals file a close is given (IF1c): its
// columns and, in its header comment, each item's meaning. The pages offer
// it; the reader is compile.ReadActuals.
//
//go:embed templates/actuals.csv
var ActualsTemplate []byte
