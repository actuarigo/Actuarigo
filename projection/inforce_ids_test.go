package projection

import (
	"slices"
	"strings"
	"testing"
)

// A layout that does not map id names each policy R and its data row
// number, in its model point and in a bad row's message; one that maps it
// still rejects a duplicate (TestReaderErrorsNameLineAndField).
func TestInforceWithoutID(t *testing.T) {
	fields := strings.Replace(minimalFields, "  id:            {position: 1}\n", "", 1)
	fields = strings.ReplaceAll(fields, "position: 6", "position: 7")
	l := parseLayout(t, "name: t\nfile: {type: delimited, header: true}\n"+fields+"attributes:\n  qnq: {position: 6, kind: number}\n")
	data := "x,sex,age,date,face,qnq,prem\nP1,1,55,20200315,1,3,900\nP1,2,56,20200315,1,4.0,900\n"
	mps, err := ReadInforce(strings.NewReader(data), l, ProductPreneed)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, mp := range mps {
		ids = append(ids, mp.ID)
	}
	if !slices.Equal(ids, []string{"R1", "R2"}) {
		t.Errorf("ids %v, want R1, R2", ids)
	}
	if p := mps[1].Policy(); !slices.Equal(p.Numbers, []string{"qnq"}) || p.Attrs["qnq"] != "4.0" {
		t.Errorf("policy %+v", p)
	}
	_, err = ReadInforce(strings.NewReader(data+"P3,1,abc,20200315,1,5,900\n"), l, ProductPreneed)
	if err == nil || !strings.Contains(err.Error(), "R3: ") {
		t.Errorf("error %v, want the row named R3", err)
	}
}
