package eval

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestLogLossByHand(t *testing.T) {
	preds := []Prediction{
		{Chances: []float64{0.5, 0.3, 0.2}, Winner: 0},
		{Chances: []float64{0.5, 0.3, 0.2}, Winner: 2},
	}
	want := (-math.Log(0.5) - math.Log(0.2)) / 2
	if got := LogLoss(preds); !near(got, want) {
		t.Fatalf("log-loss %v, want %v", got, want)
	}
	if got := EqualChancesLogLoss(preds); !near(got, math.Log(3)) {
		t.Fatalf("equal-chances log-loss %v, want ln 3", got)
	}
}

func TestBeatBSP(t *testing.T) {
	bets := []Bet{
		{Odds: 5.0, BSP: 4.0}, // +25%
		{Odds: 3.0, BSP: 4.0}, // −25%
		{Odds: 2.2, BSP: 2.0}, // +10%
	}
	r := BeatBSP(bets)
	if !near(r.AvgEdge, 0.10/3) || !near(r.ShareBeat, 2.0/3) {
		t.Fatalf("got %+v", r)
	}
}

func TestProfitWithCommission(t *testing.T) {
	bets := []Bet{
		{Odds: 5.0, Stake: 10, Won: true},  // +40 × 0.92 = +36.8
		{Odds: 3.0, Stake: 10, Won: false}, // −10
	}
	r := Profit(bets, 0.08)
	if !near(r.Turnover, 20) || !near(r.Profit, 26.8) || !near(r.ROI, 1.34) {
		t.Fatalf("got %+v", r)
	}
}
