package assumptions

import (
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A flat rate in place of a table file (UI03): a table key may give a
// number instead of a file name (mortality.table: 0.002, coi.table: 1.2),
// one rate used in place of the whole table, in the table's own unit (a
// rate per 1,000 for a COI, surrender charge, dividend scale or cash value
// table). It is the table holding that rate everywhere: every age 0 to
// flatLastAge (the no-deaths table's ages), every select year and policy
// year, every sex, smoker status and class. The table is built as the
// records of such a CSV file and read by the table's own reader, so a flat
// rate loads exactly as that file would, its bounds checked alike.
//
// A number is never a file name: a table key whose value reads as a
// finite number (yamlx.ParseFinite) is a flat rate.

// flatLastAge is a flat table's last age (its ages are 0 to flatLastAge).
const flatLastAge = 120

// FlatRate is the rate a table key's value gives when it is a number (a
// flat rate in place of the table), and whether it is one.
func FlatRate(value string) (float64, bool) {
	x, err := yamlx.ParseFinite(strings.TrimSpace(value))
	return x, err == nil
}

// TablePath is a table key's value resolved against the file at base
// (yamlx.Rel), a flat rate kept as written.
func TablePath(base, value string) string {
	if _, ok := FlatRate(value); ok {
		return strings.TrimSpace(value)
	}
	file, between := splitTableRef(value) // {file, between} (standardtable.go)
	return encodeTableRef(yamlx.Rel(base, file), between)
}

// flatRecords are the records of a table file holding rate everywhere: a
// header, then ages 0 to flatLastAge, each with cols rates (1 for a table
// by age; flatLastAge+1, every policy year an age can reach, for a table
// by issue age and policy year).
func flatRecords(rate float64, cols int) [][]string {
	x := strconv.FormatFloat(rate, 'g', -1, 64)
	head := make([]string, cols+1)
	head[0] = "age"
	for j := 1; j <= cols; j++ {
		head[j] = strconv.Itoa(j)
	}
	if cols == 1 {
		head[1] = "rate"
	}
	recs := [][]string{head}
	for age := 0; age <= flatLastAge; age++ {
		row := make([]string, cols+1)
		row[0] = strconv.Itoa(age)
		for j := 1; j <= cols; j++ {
			row[j] = x
		}
		recs = append(recs, row)
	}
	return recs
}
