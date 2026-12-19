package model

import "math"

// Race is one race prepared for fitting: a row of feature values for every
// runner, and which runner won.
type Race struct {
	Features [][]float64 // Features[runner][feature]
	Winner   int         // index of the winning runner
}

// Score is one horse's score: each feature value times its weight, added up.
func Score(weights, features []float64) float64 {
	s := 0.0
	for j, w := range weights {
		s += w * features[j]
	}
	return s
}

// RaceChances scores every runner in a race and turns the scores into win
// chances that add up to 1.
func RaceChances(weights []float64, race Race) []float64 {
	scores := make([]float64, len(race.Features))
	for i, f := range race.Features {
		scores[i] = Score(weights, f)
	}
	return WinChances(scores)
}

// FitOptions controls how weights are learned.
type FitOptions struct {
	Steps     int     // passes over all races
	LearnRate float64 // how far weights move on each pass
	Ridge     float64 // pull towards zero to avoid overreacting to noise; 0 turns it off
}

// Fit learns one weight per feature so that, across all races, the chances
// given to the actual winners are as high as possible. This is the
// "conditional logit" model: horses only compete against the others in the
// same race.
//
// How it learns, in plain terms: on every pass it looks at each race and
// compares the winner's feature values with the field's chance-weighted
// average. Features where winners tend to sit above that average get their
// weight nudged up; features where they sit below get nudged down.
//
// Features should be on similar scales (for example, standardised to mean 0
// and spread 1) or the learning will be slow and uneven.
func Fit(races []Race, nFeatures int, opt FitOptions) []float64 {
	weights := make([]float64, nFeatures)
	grad := make([]float64, nFeatures)
	for step := 0; step < opt.Steps; step++ {
		for j := range grad {
			grad[j] = -opt.Ridge * weights[j] * float64(len(races))
		}
		for _, r := range races {
			chances := RaceChances(weights, r)
			for j := 0; j < nFeatures; j++ {
				expected := 0.0
				for i, f := range r.Features {
					expected += chances[i] * f[j]
				}
				grad[j] += r.Features[r.Winner][j] - expected
			}
		}
		for j := range weights {
			weights[j] += opt.LearnRate * grad[j] / float64(len(races))
		}
	}
	return weights
}

// LogLikelihood is the average natural log of the chance given to each
// race's winner. Closer to 0 is better. It is the negative of log-loss.
func LogLikelihood(weights []float64, races []Race) float64 {
	total := 0.0
	for _, r := range races {
		total += math.Log(RaceChances(weights, r)[r.Winner])
	}
	return total / float64(len(races))
}
