package main

import "testing"

func TestMoney(t *testing.T) {
	for x, want := range map[float64]string{0: "$0", 999: "$999", 1000: "$1,000", 1234567: "$1,234,567", 12.6: "$13"} {
		if got := money(x); got != want {
			t.Errorf("money(%v) = %s, want %s", x, got, want)
		}
	}
}

func TestPercentile(t *testing.T) {
	v := []float64{5, 1, 4, 2, 3}
	if got := percentile(v, 0.5); got != 3 {
		t.Errorf("median = %v, want 3", got)
	}
	if got := percentile(v, 0); got != 1 {
		t.Errorf("lowest = %v, want 1", got)
	}
	if v[0] != 5 {
		t.Error("percentile must not reorder its input")
	}
	if percentile(nil, 0.5) != 0 {
		t.Error("no values should give 0")
	}
}
