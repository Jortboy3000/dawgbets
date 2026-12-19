// Package model turns horse scores and market odds into win chances.
package model

import "math"

// WinChances turns each horse's score into a win chance.
// The chances always add up to 1 (100%).
//
// A higher score means a bigger chance. Only the gaps between scores matter:
// adding the same number to every score changes nothing. A gap of 1 point
// makes one horse about 2.7 times (e, the base of natural logs) as likely to
// win as the other.
func WinChances(scores []float64) []float64 {
	if len(scores) == 0 {
		return nil
	}
	// Subtract the top score first so math.Exp never overflows.
	top := scores[0]
	for _, s := range scores {
		if s > top {
			top = s
		}
	}
	chances := make([]float64, len(scores))
	total := 0.0
	for i, s := range scores {
		chances[i] = math.Exp(s - top)
		total += chances[i]
	}
	for i := range chances {
		chances[i] /= total
	}
	return chances
}

// ImpliedChances turns decimal odds into the chances the market implies:
// odds of 4.0 imply a 25% chance. In a whole race these usually add up to a
// little more than 1; the extra is the overround.
func ImpliedChances(odds []float64) []float64 {
	chances := make([]float64, len(odds))
	for i, o := range odds {
		chances[i] = 1 / o
	}
	return chances
}

// Overround returns how far a race's implied chances add up past 100%.
// 0.05 means the market adds up to 105%.
func Overround(odds []float64) float64 {
	total := 0.0
	for _, c := range ImpliedChances(odds) {
		total += c
	}
	return total - 1
}

// FairChances removes the overround by scaling every implied chance down by
// the same proportion, so they add up to exactly 1.
//
// This simple method ignores the favourite-longshot bias (long shots tend to
// be overbet). Phase 3 checks whether a better method is worth it.
func FairChances(odds []float64) []float64 {
	chances := ImpliedChances(odds)
	total := 0.0
	for _, c := range chances {
		total += c
	}
	for i := range chances {
		chances[i] /= total
	}
	return chances
}
