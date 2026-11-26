package projection

import "testing"

func TestPUAReserveAggregationAndClone(t *testing.T) {
	p := &PUAReserveFlows{Reserve: []float64{10, 20}, Opening: 5}
	clone := p.clone()
	p.Reserve[0] = 30
	if clone.Reserve[0] != 10 {
		t.Fatal("PUA clone shares backing array")
	}
	a := NewAggregate(2)
	a.addPUAReserve(p)
	b := NewAggregate(2)
	b.addPUAReserve(clone)
	a.Merge(b)
	if a.PUAReserve.Reserve[0] != 40 || a.PUAReserve.Reserve[1] != 40 || a.PUAReserve.Opening != 10 {
		t.Fatal("PUA aggregation lost component")
	}
}
