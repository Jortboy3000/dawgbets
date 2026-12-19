package model

import (
	"math"
	"math/rand"
	"testing"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func sum(xs []float64) float64 {
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return t
}

func TestWinChancesAddToOne(t *testing.T) {
	c := WinChances([]float64{1.2, 0.3, -0.5, 2.0})
	if !near(sum(c), 1, 1e-12) {
		t.Fatalf("chances add to %v, want 1", sum(c))
	}
}

func TestWinChancesOnlyGapsMatter(t *testing.T) {
	a := WinChances([]float64{1, 2, 3})
	b := WinChances([]float64{101, 102, 103})
	for i := range a {
		if !near(a[i], b[i], 1e-12) {
			t.Fatalf("shifting every score changed the chances: %v vs %v", a, b)
		}
	}
}

func TestOneGapPointIsTimesE(t *testing.T) {
	c := WinChances([]float64{1, 0})
	if !near(c[0]/c[1], math.E, 1e-12) {
		t.Fatalf("ratio %v, want e", c[0]/c[1])
	}
}

func TestFairChances(t *testing.T) {
	odds := []float64{2.0, 4.0, 5.0} // implied 50% + 25% + 20% = 95%
	if !near(Overround(odds), -0.05, 1e-12) {
		t.Fatalf("overround %v, want -0.05", Overround(odds))
	}
	odds = []float64{2.0, 3.0, 6.0, 10.0} // 50 + 33.3 + 16.7 + 10 = 110%
	if !near(Overround(odds), 0.10, 1e-12) {
		t.Fatalf("overround %v, want 0.10", Overround(odds))
	}
	fair := FairChances(odds)
	if !near(sum(fair), 1, 1e-12) || !near(fair[0], 0.5/1.1, 1e-12) {
		t.Fatalf("fair chances %v", fair)
	}
}

// Make up races where we know the true weights, then check Fit finds them.
func TestFitRecoversKnownWeights(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	truth := []float64{0.8, -0.4, 0.0}
	races := make([]Race, 4000)
	for r := range races {
		n := 6 + rng.Intn(9) // 6 to 14 runners
		feats := make([][]float64, n)
		for i := range feats {
			feats[i] = []float64{rng.NormFloat64(), rng.NormFloat64(), rng.NormFloat64()}
		}
		race := Race{Features: feats}
		// Draw a winner using the true chances.
		chances := RaceChances(truth, race)
		u, acc := rng.Float64(), 0.0
		for i, c := range chances {
			acc += c
			if u <= acc {
				race.Winner = i
				break
			}
		}
		races[r] = race
	}
	got := Fit(races, 3, FitOptions{Steps: 300, LearnRate: 1.0})
	for j := range truth {
		if !near(got[j], truth[j], 0.1) {
			t.Fatalf("weight %d: got %.3f, want about %.3f (all: %v)", j, got[j], truth[j], got)
		}
	}
	if LogLikelihood(got, races) <= LogLikelihood(make([]float64, 3), races) {
		t.Fatal("fitted weights did no better than all-zero weights")
	}
}

func TestBlendExtremes(t *testing.T) {
	m := []float64{0.6, 0.3, 0.1}
	k := []float64{0.2, 0.3, 0.5}
	onlyMarket := Blend(m, k, 0, 1)
	for i := range k {
		if !near(onlyMarket[i], k[i], 1e-12) {
			t.Fatalf("weight 0 on model should copy the market: %v", onlyMarket)
		}
	}
	half := Blend(m, k, 0.5, 0.5)
	if !near(sum(half), 1, 1e-12) || !(half[0] > k[0] && half[0] < m[0]) {
		t.Fatalf("half blend should sit between model and market: %v", half)
	}
}
