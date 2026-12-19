// Package stake decides whether a bet is value and how much to put on it.
package stake

// NetOdds is the decimal odds after Betfair's commission is taken from the
// winnings. With odds of 5.0 and 8% commission, a $1 winning bet returns
// $4 × 0.92 = $3.68 profit, so the net odds are 4.68.
func NetOdds(odds, commission float64) float64 {
	return 1 + (odds-1)*(1-commission)
}

// Edge is the expected profit per $1 staked, after commission.
// 0.05 means we expect to make 5 cents per dollar over the long run.
func Edge(chance, odds, commission float64) float64 {
	return chance*NetOdds(odds, commission) - 1
}

// IsValue reports whether a bet's edge clears the minimum we demand.
// The minimum is a safety buffer for errors in our own chances.
func IsValue(chance, odds, commission, minEdge float64) bool {
	return Edge(chance, odds, commission) > minEdge
}

// Kelly is the share of the bankroll that grows it fastest in the long run,
// if our chance is exactly right. It is 0 when the bet has no edge.
func Kelly(chance, odds, commission float64) float64 {
	b := NetOdds(odds, commission) - 1 // profit per $1 if it wins
	f := (chance*b - (1 - chance)) / b
	if f < 0 {
		return 0
	}
	return f
}

// Options are the staking settings.
type Options struct {
	Commission  float64 // Betfair's cut of winnings, e.g. 0.08
	MinEdge     float64 // smallest edge worth betting, e.g. 0.03
	KellyShare  float64 // share of full Kelly to bet, e.g. 0.25
	MaxFraction float64 // never stake more than this share of the bankroll
}

// Stake returns the dollar amount to bet, or 0 for no bet.
//
// We bet only a share of Kelly because our chances will never be exactly
// right, and full Kelly swings the bankroll very hard when they're wrong.
func Stake(bankroll, chance, odds float64, opt Options) float64 {
	if !IsValue(chance, odds, opt.Commission, opt.MinEdge) {
		return 0
	}
	f := Kelly(chance, odds, opt.Commission) * opt.KellyShare
	if f > opt.MaxFraction {
		f = opt.MaxFraction
	}
	return bankroll * f
}
