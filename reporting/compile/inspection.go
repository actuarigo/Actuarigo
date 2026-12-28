package compile

import "fmt"

// InactiveStep is an already-proven false gate, recorded for presentation.
// Unknown gates and unset inputs remain ordinary requirements. This metadata
// does not add nodes, change keys, or invent a scalar for an inactive member.
type InactiveStep struct {
	Basis  string `yaml:"basis" json:"basis"`
	Step   string `yaml:"step" json:"step"`
	Member string `yaml:"member,omitempty" json:"member,omitempty"`
	Node   string `yaml:"node" json:"node"`
	Reason string `yaml:"reason" json:"reason"`
}

func (c *compiler) recordInactive(fs *fstep, member string) {
	if c.built {
		return
	}
	for _, value := range c.req.Inactive {
		if value.Basis == fs.b.name && value.Step == fs.id && value.Member == member {
			return
		}
	}
	reason := fmt.Sprintf("Not applicable: when %s is false", fs.s.When)
	if member != "" {
		reason += " for " + member
	}
	c.req.Inactive = append(c.req.Inactive, InactiveStep{Basis: fs.b.name, Step: fs.id, Member: member, Node: nodeID(fs, member), Reason: reason})
}
