package yamlx

import (
	"fmt"
	"strings"
)

// ParseYesNo reads the engine's flag spellings, ignoring case. Callers that
// read raw cells trim them first; blank is not a flag.
func ParseYesNo(text string) (bool, error) {
	switch strings.ToUpper(text) {
	case "Y", "YES", "TRUE", "1":
		return true, nil
	case "N", "NO", "FALSE", "0":
		return false, nil
	default:
		return false, fmt.Errorf("%q must be Y or N", text)
	}
}
