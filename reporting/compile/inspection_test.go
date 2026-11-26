package compile

import "testing"

func TestInactiveInspectionOnlyProvenGates(t *testing.T) {
	for _, method := range []any{"standard", map[string]any{"default": "standard", "blocks": map[string]any{"trad": "sba"}}} {
		g, req, err := memberGraph(t, memberWhenPlan, map[string]any{"method": method})
		if err != nil || !req.Empty() {
			t.Fatalf("inspection became a requirement: %v %v", err, req.Sentences())
		}
		closed := map[string]bool{}
		for _, value := range req.Inactive {
			if value.Basis != "members" || value.Node == "" || value.Reason == "" {
				t.Fatalf("incomplete inactive identity: %+v", value)
			}
			closed[value.Step+"/"+value.Member] = true
			for _, node := range g.Nodes() {
				if node.ID == value.Node {
					t.Fatalf("closed gate emitted executable node: %+v", value)
				}
			}
		}
		if !closed["sba/block=wl"] {
			t.Fatalf("closed SBA member not identified: %+v", req.Inactive)
		}
	}
	_, req, err := memberGraph(t, memberWhenPlan, nil)
	if err != nil || req.Empty() || len(req.Inactive) != 0 {
		t.Fatalf("unresolved gate described as inactive: %v %+v", err, req)
	}
}
