package model

import "math"

// Blend combines the model's win chances with the market's fair chances.
//
// Each horse gets a new score: modelWeight × ln(model chance) +
// marketWeight × ln(market chance). The scores then go through WinChances
// again so the blended chances add up to 1.
//
// The two weights are learned in Phase 6 with Fit, using ln(model chance) and
// ln(market chance) as the two features. If the model adds nothing, Fit gives
// it a weight near 0 and the blend simply copies the market.
func Blend(modelChances, marketChances []float64, modelWeight, marketWeight float64) []float64 {
	scores := make([]float64, len(modelChances))
	for i := range scores {
		scores[i] = modelWeight*math.Log(modelChances[i]) + marketWeight*math.Log(marketChances[i])
	}
	return WinChances(scores)
}
