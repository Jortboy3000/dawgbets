package main

import (
	"flag"
	"fmt"
	"math"
	"strings"

	"github.com/Jortboy3000/dawgbets/internal/eval"
	"github.com/Jortboy3000/dawgbets/internal/model"
	"github.com/Jortboy3000/dawgbets/internal/ratings"
	"github.com/Jortboy3000/dawgbets/internal/stake"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// ratingsTest asks: do Betfair's free Kash ratings add anything to the market?
//
// It fits a blend of Kash chances and the market's chances on older races,
// then scores it on newer races it has never seen. The locked final period
// is left out entirely.
//
// The market input is the best back price at the scheduled start, not BSP,
// because BSP isn't known until after the jump: a real bet can't use it.
func ratingsTest(args []string) error {
	fs := flag.NewFlagSet("ratings", flag.ExitOnError)
	in := fs.String("in", "data/races.gob", "races saved by dawg load")
	dir := fs.String("kash", "data/kash", "folder of Kash model .csv files")
	states := fs.String("states", "", "only these states, comma separated, e.g. NSW,VIC (default: all)")
	testFrom := fs.String("test-from", "2025-06-01", "first date of the test period; earlier races are for fitting")
	commission := fs.Float64("commission", 0.08, "Betfair commission on winnings (check your account's rate)")
	minEdge := fs.Float64("min-edge", 0.05, "smallest edge, after commission, worth betting")
	fs.Parse(args)

	races, err := store.Load(*in)
	if err != nil {
		return err
	}
	kash, err := ratings.LoadKashDir(*dir)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, s := range strings.Split(*states, ",") {
		if s = strings.TrimSpace(s); s != "" {
			want[strings.ToUpper(s)] = true
		}
	}

	// One prepared race: chances from each source, plus prices for betting.
	type prepared struct {
		date               string
		winner             int
		kash, off, bsp     []float64 // fair chances
		offPrice, bspPrice []float64
	}
	var train, test []prepared
	covered, partial := 0, 0
	for _, r := range races {
		if r.Locked() || (len(want) > 0 && !want[r.State]) {
			continue
		}
		w := r.Winner()
		if w < 0 {
			continue
		}
		n := len(r.Runners)
		rp := make([]float64, n)
		off := make([]float64, n)
		bsp := make([]float64, n)
		ok, any := true, false
		for i, x := range r.Runners {
			p, has := kash.Price[ratings.Key{MarketID: r.MarketID, SelectionID: x.SelectionID}]
			if has {
				any = true
			}
			if !has || x.BackAtOff <= 1 || x.BSP <= 1 {
				ok = false
			}
			rp[i], off[i], bsp[i] = p, x.BackAtOff, x.BSP
		}
		if !ok {
			if any {
				partial++
			}
			continue
		}
		covered++
		p := prepared{
			date: r.Date, winner: w,
			kash: model.FairChances(rp), off: model.FairChances(off), bsp: model.FairChances(bsp),
			offPrice: off, bspPrice: bsp,
		}
		if r.Date < *testFrom {
			train = append(train, p)
		} else {
			test = append(test, p)
		}
	}
	if len(train) == 0 || len(test) == 0 {
		return fmt.Errorf("not enough races with Kash ratings (train %d, test %d)", len(train), len(test))
	}

	// Blend features: ln(Kash chance) and ln(market chance).
	toRaces := func(ps []prepared, market func(prepared) []float64) []model.Race {
		out := make([]model.Race, len(ps))
		for i, p := range ps {
			m := market(p)
			f := make([][]float64, len(p.kash))
			for j := range f {
				f[j] = []float64{math.Log(p.kash[j]), math.Log(m[j])}
			}
			out[i] = model.Race{Features: f, Winner: p.winner}
		}
		return out
	}
	offOf := func(p prepared) []float64 { return p.off }
	bspOf := func(p prepared) []float64 { return p.bsp }
	opt := model.FitOptions{Steps: 400, LearnRate: 1.0}
	wOff := model.Fit(toRaces(train, offOf), 2, opt)
	wBSP := model.Fit(toRaces(train, bspOf), 2, opt)

	score := func(get func(prepared) []float64) float64 {
		preds := make([]eval.Prediction, len(test))
		for i, p := range test {
			preds[i] = eval.Prediction{Chances: get(p), Winner: p.winner}
		}
		return eval.LogLoss(preds)
	}
	equal := func(p prepared) []float64 {
		c := make([]float64, len(p.kash))
		for i := range c {
			c[i] = 1 / float64(len(c))
		}
		return c
	}
	blendOff := func(p prepared) []float64 { return model.Blend(p.kash, p.off, wOff[0], wOff[1]) }
	blendBSP := func(p prepared) []float64 { return model.Blend(p.kash, p.bsp, wBSP[0], wBSP[1]) }

	scope := "all states"
	if len(want) > 0 {
		scope = *states
	}
	fmt.Printf("KASH RATINGS TEST: %s, locked period (from %s) left out\n", scope, store.LockedFrom)
	fmt.Printf("ratings read: %d rows, %d horses kept, %d repeats (%d with a different price), %d blank\n",
		kash.Rows, len(kash.Price), kash.Repeats, kash.Conflicts, kash.Skipped)
	fmt.Printf("races with a rating for every runner: %d (%d more had only some runners rated)\n", covered, partial)
	fmt.Printf("fitted on %d races before %s, tested on %d races from %s\n\n", len(train), *testFrom, len(test), *testFrom)

	fmt.Println("Log-loss on the test races (lower is better):")
	fmt.Printf("  every horse equal chance          %.4f\n", score(equal))
	fmt.Printf("  Kash ratings alone                %.4f\n", score(func(p prepared) []float64 { return p.kash }))
	fmt.Printf("  market at scheduled start         %.4f\n", score(offOf))
	fmt.Printf("  blend: Kash + scheduled start     %.4f   weights Kash %.2f, market %.2f\n", score(blendOff), wOff[0], wOff[1])
	fmt.Printf("  BSP                               %.4f\n", score(bspOf))
	fmt.Printf("  blend: Kash + BSP (info check)    %.4f   weights Kash %.2f, market %.2f\n", score(blendBSP), wBSP[0], wBSP[1])
	fmt.Println("  The last line can't be bet (BSP comes after the jump). It only asks whether")
	fmt.Println("  Kash knows anything the final market doesn't.")

	// Betting simulation on the test races, $1 flat stakes.
	type result struct {
		name string
		bets []eval.Bet
	}
	atOff := result{name: "take best price at scheduled start"}
	atBSP := result{name: "take BSP"}
	for _, p := range test {
		chances := blendOff(p)
		for i := range chances {
			if !stake.IsValue(chances[i], p.offPrice[i], *commission, *minEdge) {
				continue
			}
			won := i == p.winner
			atOff.bets = append(atOff.bets, eval.Bet{Odds: p.offPrice[i], BSP: p.bspPrice[i], Stake: 1, Won: won})
			atBSP.bets = append(atBSP.bets, eval.Bet{Odds: p.bspPrice[i], BSP: p.bspPrice[i], Stake: 1, Won: won})
		}
	}
	fmt.Printf("\nBetting the blend on the test races: $1 a bet when the edge at the scheduled-start\n")
	fmt.Printf("price is above %.0f%% after %.0f%% commission\n", 100**minEdge, 100**commission)
	for _, r := range []result{atOff, atBSP} {
		pr := eval.Profit(r.bets, *commission)
		se := roiSpread(r.bets, *commission)
		fmt.Printf("  %-36s bets %6d   profit $%8.2f   return %+6.2f%% (± %.2f%%)\n",
			r.name, len(r.bets), pr.Profit, 100*pr.ROI, 100*se)
	}
	b := eval.BeatBSP(atOff.bets)
	fmt.Printf("  scheduled-start price vs BSP on these bets: %+.2f%% on average, longer %.0f%% of the time\n",
		100*b.AvgEdge, 100*b.ShareBeat)
	fmt.Println("  ± is one standard error: a return within about two of these of 0% could be luck.")
	return nil
}

// roiSpread is the standard error of the return per $1 bet.
func roiSpread(bets []eval.Bet, commission float64) float64 {
	n := float64(len(bets))
	if n < 2 {
		return 0
	}
	var sum, sq float64
	for _, b := range bets {
		x := -1.0
		if b.Won {
			x = (b.Odds - 1) * (1 - commission)
		}
		sum += x
		sq += x * x
	}
	mean := sum / n
	return math.Sqrt((sq/n-mean*mean)/(n-1)) * 1
}
