package main

import "testing"

func TestCheckSchema(t *testing.T) {
	for _, tc := range []struct {
		version      int
		dirty, ready bool
	}{
		{0, false, false}, {27, false, false}, {28, true, false}, {28, false, false}, {29, true, false}, {29, false, true},
	} {
		if (checkSchema(tc.version, tc.dirty) == nil) != tc.ready {
			t.Errorf("schema %+v", tc)
		}
	}
}
