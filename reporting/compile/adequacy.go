package compile

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/adequacy"
)

// Adequacy is supplied by the current period only. Dependencies are ordered
// snapshot hashes, never absolute materialization paths.
type Adequacy struct {
	Entity, Date string
	Election     adequacy.Election
	Plan         adequacy.Plan
	Dependencies []string
	Hashes       map[string]string
}

// AdequacyUnavailable is an optional diagnostic. It must survive replay
// without opening a mandatory reserve requirement or caching a success.
type AdequacyUnavailable string

func (c *compiler) addAdequacy() error {
	var x rungraph.Expansion
	for _, a := range c.in.Adequacy {
		data, err := json.Marshal(a)
		if err != nil {
			return err
		}
		why := "Asset adequacy calculations are unavailable."
		if len(a.Election.Sets) == 0 {
			why = "No scenario sets were selected for asset adequacy."
		}
		x.Nodes = append(x.Nodes, rungraph.Node{
			ID:   fmt.Sprintf("us_stat/asset_adequacy/entity=%s", a.Entity),
			Key:  hashText("asset_adequacy", string(data)),
			Deps: []string{"us_stat/" + a.Plan.After},
			Run: func(ctx context.Context, _ rungraph.Inputs) (rungraph.Output, error) {
				return AdequacyUnavailable(why), ctx.Err()
			},
		})
	}
	_, err := c.g.Expand(x)
	return err
}
