package domain

import "testing"

func TestRestore(t *testing.T) {
	r, err := NewRule("r", "42", "A", 5, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]uint64{{9, 10}, {12, 11}} {
		if _, err := r.Restore(pair[0], pair[1]); err == nil {
			t.Fatal(pair)
		}
	}
	state, err := r.Restore(9, 9)
	if err != nil {
		t.Fatal(err)
	}
	_, event, err := state.Apply(reading(10, 6))
	if err != nil || event == nil {
		t.Fatal("lost streak")
	}
}
