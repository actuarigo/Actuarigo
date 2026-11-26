package assets

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// withRolledCategories retains optional eligibility tags in the next period's
// ordinary holdings files. Files with no tags retain their original bytes.
func withRolledCategories(files []RolledFile, categories map[string][]SBACategory, month int) ([]RolledFile, error) {
	if len(categories) == 0 {
		return files, nil
	}
	h, l, _ := RolledHoldingsFiles(month)
	pairs := [][2]string{{h, l}}
	eh, el, _, _ := RolledExternalFiles(month)
	pairs = append(pairs, [2]string{eh, el})
	for _, file := range RolledRecordFiles(month) {
		if file.Record == RecordMortgageHoldings || file.Record == RecordStructuredHoldings {
			pairs = append(pairs, [2]string{file.File, file.Layout})
		}
	}
	for _, pair := range pairs {
		hi, li := -1, -1
		for i, file := range files {
			if file.Name == pair[0] {
				hi = i
			}
			if file.Name == pair[1] {
				li = i
			}
		}
		if hi < 0 || li < 0 {
			continue
		}
		rows, err := yamlx.NewCSVReader(bytes.NewReader(files[hi].Body)).ReadAll()
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			continue
		}
		tags := categories[pair[0]]
		if len(tags) == 0 {
			continue
		}
		if len(tags) != len(rows)-1 {
			return nil, fmt.Errorf("rolled holdings %s category row count differs", pair[0])
		}
		tagged := slices.ContainsFunc(tags, func(c SBACategory) bool { return c != SBAUncategorised })
		if !tagged {
			continue
		}
		rows[0] = append(rows[0], "sba_category")
		for i := 1; i < len(rows); i++ {
			rows[i] = append(rows[i], tags[i-1].String())
		}
		var body bytes.Buffer
		writer := csv.NewWriter(&body)
		writer.WriteAll(rows)
		if err := writer.Error(); err != nil {
			return nil, err
		}
		files[hi].Body = body.Bytes()
		files[li].Body = []byte(strings.TrimSuffix(string(files[li].Body), "\n") + "\n  sba_category: {column: sba_category}\n")
	}
	return files, nil
}
