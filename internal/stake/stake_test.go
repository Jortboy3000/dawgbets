package stake

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestNetOdds(t *testing.T) {
	if got := NetOdds(5.0, 0.08); !near(got, 4.68) {
		t.Fatalf("net odds %v, want 4.68", got)
	}
}

func TestEdgeAndValue(t *testing.T) {
	// 25% chance at 5.0 with no commission: 0.25 × 5 − 1 = +25%.
	if got := Edge(0.25, 5.0, 0); !near(got, 0.25) {
		t.Fatalf("edge %v, want 0.25", got)
	}
	// 20% chance at 5.0 with 8% commission: 0.2 × 4.68 − 1 = −6.4%, not value.
	if IsValue(0.20, 5.0, 0.08, 0) {
		t.Fatal("a negative edge was called value")
	}
}

func TestKelly(t *testing.T) {
	// Even money (2.0), 60% chance, no commission: Kelly = (0.6 − 0.4) / 1 = 20%.
	if got := Kelly(0.6, 2.0, 0); !near(got, 0.2) {
		t.Fatalf("kelly %v, want 0.2", got)
	}
	if got := Kelly(0.4, 2.0, 0); got != 0 {
		t.Fatalf("no edge should give 0, got %v", got)
	}
}

func TestStakeCapsAndShares(t *testing.T) {
	opt := Options{Commission: 0, MinEdge: 0, KellyShare: 0.25, MaxFraction: 0.02}
	// Full Kelly 20%, quarter Kelly 5%, capped at 2% of $1000 = $20.
	if got := Stake(1000, 0.6, 2.0, opt); !near(got, 20) {
		t.Fatalf("stake %v, want 20", got)
	}
	opt.MaxFraction = 1
	if got := Stake(1000, 0.6, 2.0, opt); !near(got, 50) {
		t.Fatalf("stake %v, want 50", got)
	}
}
