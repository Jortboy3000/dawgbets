package main

import (
	"fmt"
	"strings"

	"github.com/Jortboy3000/dawgbets/internal/model"
	"github.com/Jortboy3000/dawgbets/internal/stake"
)

// demo walks one made-up race through the five steps of the model.
// Every number here is invented to show how the pieces fit; none of it is
// real data or a real prediction.
func demo() {
	horses := []string{"Red Kelpie", "Blue Heeler", "Dingo Dash", "Bush Tucker", "Coastal Gale", "Late Mail"}
	featureNames := []string{"speed", "class", "barrier"}
	// Feature values, standardised: 0 is an average runner, +1 is well above.
	features := [][]float64{
		{1.2, 0.5, -0.3},
		{0.8, 0.9, 0.4},
		{0.1, -0.2, 0.8},
		{-0.4, 0.3, 0.1},
		{0.6, -0.6, -0.9},
		{-1.0, -0.8, 0.5},
	}
	// Weights the model would learn in Phase 5 (made up here).
	weights := []float64{0.9, 0.5, 0.2}
	// Betfair odds five minutes before the jump (made up).
	odds := []float64{3.2, 4.6, 7.5, 9.0, 5.0, 21.0}

	const commission = 0.08
	opt := stake.Options{Commission: commission, MinEdge: 0.03, KellyShare: 0.25, MaxFraction: 0.02}
	const bankroll = 1000.0

	line := strings.Repeat("─", 78)
	fmt.Println("DEMO RACE: every number below is made up to show the steps.")
	fmt.Println(line)

	fmt.Println("STEP 1: score each horse = sum of (feature value × weight)")
	fmt.Printf("weights: %s %.1f, %s %.1f, %s %.1f\n\n",
		featureNames[0], weights[0], featureNames[1], weights[1], featureNames[2], weights[2])
	scores := make([]float64, len(horses))
	for i, h := range horses {
		scores[i] = model.Score(weights, features[i])
		fmt.Printf("  %-13s %5.1f×%.1f + %5.1f×%.1f + %5.1f×%.1f = %6.2f\n", h,
			features[i][0], weights[0], features[i][1], weights[1], features[i][2], weights[2], scores[i])
	}

	fmt.Println(line)
	fmt.Println("STEP 2: turn scores into win chances that add up to 100%")
	modelChances := model.WinChances(scores)
	for i, h := range horses {
		fmt.Printf("  %-13s score %6.2f → %5.1f%%\n", h, scores[i], 100*modelChances[i])
	}

	fmt.Println(line)
	fmt.Println("STEP 3: blend with the market")
	fmt.Printf("market overround: %.1f%% (implied chances add up to %.1f%%)\n",
		100*model.Overround(odds), 100*(1+model.Overround(odds)))
	marketChances := model.FairChances(odds)
	// Blend weights would be learned in Phase 6; made up here.
	blended := model.Blend(modelChances, marketChances, 0.4, 0.6)
	fmt.Println("blend weights: model 0.4, market 0.6")
	fmt.Println()
	fmt.Printf("  %-13s %6s %8s %8s %8s\n", "horse", "odds", "model", "market", "blend")
	for i, h := range horses {
		fmt.Printf("  %-13s %6.1f %7.1f%% %7.1f%% %7.1f%%\n",
			h, odds[i], 100*modelChances[i], 100*marketChances[i], 100*blended[i])
	}

	fmt.Println(line)
	fmt.Println("STEP 4: value check and stake")
	fmt.Printf("edge = blend chance × odds after %.0f%% commission − 1; bet only if edge > %.0f%%\n",
		100*commission, 100*opt.MinEdge)
	fmt.Printf("stake = %.0f%% of Kelly, capped at %.0f%% of a $%.0f bankroll\n\n",
		100*opt.KellyShare, 100*opt.MaxFraction, bankroll)
	for i, h := range horses {
		edge := stake.Edge(blended[i], odds[i], commission)
		amount := stake.Stake(bankroll, blended[i], odds[i], opt)
		verdict := "no bet"
		if amount > 0 {
			verdict = fmt.Sprintf("BET $%.2f", amount)
		}
		fmt.Printf("  %-13s edge %+6.1f%%  %s\n", h, 100*edge, verdict)
	}

	fmt.Println(line)
	fmt.Println("STEP 5: after the race, compare the odds we took with the Betfair")
	fmt.Println("Starting Price. Taking 6.0 when BSP ends at 5.5 is a 9% better price.")
	fmt.Println("Doing that on average, over many bets, is the sign of a real edge.")
}
