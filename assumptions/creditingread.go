package assumptions

import (
	"fmt"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ReadCrediting reads one value of a fixed account's crediting rules (an
// account_value or universal_life crediting, an ISWL accumulation_rate)
// from its YAML text through the loader, its errors named from key
// (account_value.crediting): the product page's read-back of the block.
func ReadCrediting(raw []byte, key string) (AVCrediting, error) {
	var f creditingFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return AVCrediting{}, fmt.Errorf("%s: %w", key, err)
	}
	return f.buildAt(key + ".")
}
