package yamlx

import "errors"

// ErrReservesMoved is the error for a removed reserves: key (a product's,
// a run file's or a valuation file's): the reserve method is a setting of
// each product now. It is said where each file is loaded.
var ErrReservesMoved = errors.New("reserves is no longer a setting here: the reserve method is set on each product (reserve_method)")
