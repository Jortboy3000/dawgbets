// Package eval scores how good a set of predictions or bets was.
package eval

import "math"

// Prediction is one race's predicted win chances and the actual winner.
type Prediction struct {
	Chances []float64
	Winner  int
}

// LogLoss is the average of −ln(chance given to the winner). Lower is better.
//
// It rewards giving the winner a high chance and punishes confident misses
// hard: giving the winner 1% costs far more than giving it 10%.
func LogLoss(preds []Prediction) float64 {
	total := 0.0
	for _, p := range preds {
		total -= math.Log(p.Chances[p.Winner])
	}
	return total / float64(len(preds))
}

// EqualChancesLogLoss is the log-loss of guessing every horse has the same
// chance. Any useful model must beat this.
func EqualChancesLogLoss(preds []Prediction) float64 {
	total := 0.0
	for _, p := range preds {
		total += math.Log(float64(len(p.Chances)))
	}
	return total / float64(len(preds))
}

// Bet is one bet placed (or one we would have placed) and how it went.
type Bet struct {
	Odds  float64 // the price we took
	BSP   float64 // Betfair Starting Price for the same horse
	Stake float64
	Won   bool
}

// BSPResult summarises how our prices compared with BSP.
type BSPResult struct {
	Bets      int
	AvgEdge   float64 // average of (our odds ÷ BSP − 1); above 0 means we beat BSP
	ShareBeat float64 // share of bets where our odds were longer than BSP
}

// BeatBSP compares the price taken on each bet with the final BSP.
// Taking 5.0 when BSP ends at 4.5 is an 11% better price.
func BeatBSP(bets []Bet) BSPResult {
	var r BSPResult
	for _, b := range bets {
		r.Bets++
		r.AvgEdge += b.Odds/b.BSP - 1
		if b.Odds > b.BSP {
			r.ShareBeat++
		}
	}
	if r.Bets > 0 {
		r.AvgEdge /= float64(r.Bets)
		r.ShareBeat /= float64(r.Bets)
	}
	return r
}

// ProfitResult summarises money in and out.
type ProfitResult struct {
	Turnover float64 // total staked
	Profit   float64 // after commission
	ROI      float64 // profit ÷ turnover
}

// Profit adds up winnings and losses, taking commission from each winning
// bet. Betfair charges commission on net winnings per market; with one bet
// per race, that is the same thing.
func Profit(bets []Bet, commission float64) ProfitResult {
	var r ProfitResult
	for _, b := range bets {
		r.Turnover += b.Stake
		if b.Won {
			r.Profit += b.Stake * (b.Odds - 1) * (1 - commission)
		} else {
			r.Profit -= b.Stake
		}
	}
	if r.Turnover > 0 {
		r.ROI = r.Profit / r.Turnover
	}
	return r
}
