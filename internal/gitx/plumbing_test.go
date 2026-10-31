package gitx

import "testing"

func TestParseFixedTimeIsLabelDriven(t *testing.T) {
	if FixedTime("t000001") != FixedTime("t000001") {
		t.Fatal("not deterministic")
	}
	if FixedTime("t000001") == FixedTime("t000002") {
		t.Fatal("different labels should differ")
	}
}
