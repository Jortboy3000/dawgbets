package main

import (
	"flag"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Jortboy3000/dawgbets/internal/eval"
	"github.com/Jortboy3000/dawgbets/internal/model"
	"github.com/Jortboy3000/dawgbets/internal/ratings"
	"github.com/Jortboy3000/dawgbets/internal/stake"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// sigRace is one race prepared for a signal test.
type sigRace struct {
	date               string
	winner             int
	off, bsp           []float64   // the market's fair chances
	offPrice, bspPrice []float64   // prices, for betting
	extra              [][]float64 // the signal's features, per runner
	flags              []int       // a label per runner for flat-bet tables (-1 none)
}

// signals tests Betfair Hub's free Top 5 model ranks or tipster tips the
// same way as the Kash test: does adding them to the market improve its
// chances on races the fit never saw, and do the tips make money at BSP?
func signals(args []string) error {
	fs := flag.NewFlagSet("signals", flag.ExitOnError)
	in := fs.String("in", "data/races.gob", "races saved by dawg load")
	source := fs.String("source", "top5", "what to test: top5 or tipsters")
	top5Dir := fs.String("top5", "data/top5", "folder of Top 5 model .csv files")
	tipsDir := fs.String("tipsters", "data/tipsters", "folder of Hub tipster .csv files")
	states := fs.String("states", "", "only these states, comma separated, e.g. NSW,VIC (default: all)")
	testFrom := fs.String("test-from", "2025-06-01", "first date of the test period; earlier races are for fitting")
	commission := fs.Float64("commission", 0.08, "Betfair commission on winnings (check your account's rate)")
	minEdge := fs.Float64("min-edge", 0.05, "smallest edge, after commission, worth betting")
	fs.Parse(args)

	races, err := store.Load(*in)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, s := range strings.Split(*states, ",") {
		if s = strings.TrimSpace(s); s != "" {
			want[strings.ToUpper(s)] = true
		}
	}
	scope := "all states"
	if len(want) > 0 {
		scope = *states
	}

	// For each source: which races to use, and each runner's features.
	var names []string
	var features func(r store.Race, i int) ([]float64, int)
	var useRace func(r store.Race) bool
	var flagNames []string
	var tipsterTable func()

	switch *source {
	case "top5":
		top, err := ratings.LoadTop5Dir(*top5Dir)
		if err != nil {
			return err
		}
		fmt.Printf("TOP 5 MODEL TEST: %s, locked period (from %s) left out\n", scope, store.LockedFrom)
		fmt.Printf("ranks read: %d rows, %d horses ranked in %d races, %d rows skipped\n",
			top.Rows, len(top.Rank), len(top.Races), top.Skipped)
		names = []string{"rank 1", "rank 2", "rank 3", "rank 4", "rank 5"}
		flagNames = names
		useRace = func(r store.Race) bool { return top.Races[r.MarketID] }
		features = func(r store.Race, i int) ([]float64, int) {
			f := make([]float64, 5)
			rank := top.Rank[ratings.Key{MarketID: r.MarketID, SelectionID: r.Runners[i].SelectionID}]
			if rank >= 1 && rank <= 5 {
				f[rank-1] = 1
				return f, rank - 1
			}
			return f, -1
		}

	case "tipsters":
		tips, err := ratings.LoadTipsDir(*tipsDir)
		if err != nil {
			return err
		}
		// Only Australian/NZ thoroughbred tips to back a horse to win.
		type horseTips struct {
			n, best int
			who     []string
		}
		byHorse := map[ratings.Key]*horseTips{}
		tippedRace := map[string]bool{}
		used, other := 0, 0
		for _, t := range tips {
			if t.Code != "Thoroughbred" || !t.Back || !t.Win || t.Overseas {
				other++
				continue
			}
			used++
			h := byHorse[t.Key]
			if h == nil {
				h = &horseTips{}
				byHorse[t.Key] = h
			}
			h.n++
			if t.BestBet {
				h.best = 1
			}
			h.who = append(h.who, strings.ToUpper(t.Tipster)) // "2 Units" and "2 UNITS" are one tipster
			tippedRace[t.MarketID] = true
		}
		fmt.Printf("HUB TIPSTER TEST: %s, locked period (from %s) left out\n", scope, store.LockedFrom)
		fmt.Printf("tips read: %d; %d are AU/NZ thoroughbred back-to-win tips, %d others left out\n", len(tips), used, other)
		names = []string{"tips (log of 1 + count)", "best bet"}
		flagNames = []string{"tipped", "best bet"}
		useRace = func(r store.Race) bool { return tippedRace[r.MarketID] }
		features = func(r store.Race, i int) ([]float64, int) {
			h := byHorse[ratings.Key{MarketID: r.MarketID, SelectionID: r.Runners[i].SelectionID}]
			if h == nil {
				return []float64{0, 0}, -1
			}
			if h.best == 1 {
				return []float64{math.Log1p(float64(h.n)), 1}, 1
			}
			return []float64{math.Log1p(float64(h.n)), 0}, 0
		}
		tipsterTable = func() {
			type tally struct{ bets []eval.Bet }
			per := map[string]*tally{}
			for _, r := range races {
				if r.Locked() || (len(want) > 0 && !want[r.State]) || !tippedRace[r.MarketID] || r.Winner() < 0 {
					continue
				}
				for i, x := range r.Runners {
					h := byHorse[ratings.Key{MarketID: r.MarketID, SelectionID: x.SelectionID}]
					if h == nil || x.BSP <= 1 {
						continue
					}
					for _, who := range h.who {
						if per[who] == nil {
							per[who] = &tally{}
						}
						per[who].bets = append(per[who].bets, eval.Bet{Odds: x.BSP, BSP: x.BSP, Stake: 1, Won: i == r.Winner()})
					}
				}
			}
			var who []string
			for w, t := range per {
				if len(t.bets) >= 100 {
					who = append(who, w)
				}
			}
			sort.Slice(who, func(i, j int) bool { return len(per[who[i]].bets) > len(per[who[j]].bets) })
			fmt.Println("\nEach tipster with 100 or more tips, $1 on every tip at BSP (all dates before the lock):")
			for _, w := range who {
				b := per[w].bets
				pr := eval.Profit(b, *commission)
				fmt.Printf("  %-26s tips %5d   return %+6.2f%% (± %5.2f%%)\n", w, len(b), 100*pr.ROI, 100*roiSpread(b, *commission))
			}
			fmt.Println("  With this many tipsters, one or two returns beyond two standard errors would")
			fmt.Println("  happen by luck alone.")
		}

	default:
		return fmt.Errorf("unknown -source %q: use top5 or tipsters", *source)
	}

	// Prepare races: every runner needs a scheduled-start price and a BSP.
	var train, test []sigRace
	for _, r := range races {
		if r.Locked() || (len(want) > 0 && !want[r.State]) || !useRace(r) {
			continue
		}
		w := r.Winner()
		if w < 0 {
			continue
		}
		n := len(r.Runners)
		p := sigRace{date: r.Date, winner: w, offPrice: make([]float64, n), bspPrice: make([]float64, n),
			extra: make([][]float64, n), flags: make([]int, n)}
		ok := true
		for i, x := range r.Runners {
			if x.BackAtOff <= 1 || x.BSP <= 1 {
				ok = false
				break
			}
			p.offPrice[i], p.bspPrice[i] = x.BackAtOff, x.BSP
			p.extra[i], p.flags[i] = features(r, i)
		}
		if !ok {
			continue
		}
		p.off, p.bsp = model.FairChances(p.offPrice), model.FairChances(p.bspPrice)
		if r.Date < *testFrom {
			train = append(train, p)
		} else {
			test = append(test, p)
		}
	}
	if len(train) == 0 || len(test) == 0 {
		return fmt.Errorf("not enough races (fit %d, test %d)", len(train), len(test))
	}
	fmt.Printf("fitted on %d races before %s, tested on %d races from %s\n\n", len(train), *testFrom, len(test), *testFrom)

	// Features: ln(market chance), then the signal's features.
	k := 1 + len(names)
	toRaces := func(ps []sigRace, market func(sigRace) []float64) []model.Race {
		out := make([]model.Race, len(ps))
		for i, p := range ps {
			m := market(p)
			f := make([][]float64, len(m))
			for j := range f {
				f[j] = append([]float64{math.Log(m[j])}, p.extra[j]...)
			}
			out[i] = model.Race{Features: f, Winner: p.winner}
		}
		return out
	}
	offOf := func(p sigRace) []float64 { return p.off }
	bspOf := func(p sigRace) []float64 { return p.bsp }
	opt := model.FitOptions{Steps: 50, Ridge: 1e-6}
	wOff := model.Fit(toRaces(train, offOf), k, opt)
	wBSP := model.Fit(toRaces(train, bspOf), k, opt)
	blendWith := func(w []float64, market func(sigRace) []float64) func(sigRace) []float64 {
		return func(p sigRace) []float64 {
			return model.RaceChances(w, toRaces([]sigRace{p}, market)[0])
		}
	}
	blendOff, blendBSP := blendWith(wOff, offOf), blendWith(wBSP, bspOf)
	score := func(get func(sigRace) []float64) float64 {
		preds := make([]eval.Prediction, len(test))
		for i, p := range test {
			preds[i] = eval.Prediction{Chances: get(p), Winner: p.winner}
		}
		return eval.LogLoss(preds)
	}
	weights := func(w []float64) string {
		parts := []string{fmt.Sprintf("market %.3f", w[0])}
		for i, n := range names {
			parts = append(parts, fmt.Sprintf("%s %+.3f", n, w[i+1]))
		}
		return strings.Join(parts, ", ")
	}

	fmt.Println("Log-loss on the test races (lower is better):")
	fmt.Printf("  market at scheduled start           %.4f\n", score(offOf))
	fmt.Printf("  market + signal                     %.4f\n", score(blendOff))
	fmt.Printf("      weights: %s\n", weights(wOff))
	fmt.Printf("  BSP                                 %.4f\n", score(bspOf))
	fmt.Printf("  BSP + signal (info check)           %.4f\n", score(blendBSP))
	fmt.Printf("      weights: %s\n", weights(wBSP))
	fmt.Println("  A signal weight near 0, or a log-loss no lower than the market's, means the")
	fmt.Println("  market already knows it. The BSP lines can't be bet; they ask whether the")
	fmt.Println("  signal knows anything the final market doesn't.")

	// Flat bets: back every horse with each label at BSP, on the test races.
	fmt.Printf("\n$1 on every horse at BSP, test races only, after %.0f%% commission:\n", 100**commission)
	for li, label := range flagNames {
		var bets []eval.Bet
		for _, p := range test {
			for i, f := range p.flags {
				if f == li || (*source == "tipsters" && li == 0 && f >= 0) {
					bets = append(bets, eval.Bet{Odds: p.bspPrice[i], BSP: p.bspPrice[i], Stake: 1, Won: i == p.winner})
				}
			}
		}
		if len(bets) == 0 {
			continue
		}
		pr := eval.Profit(bets, *commission)
		fmt.Printf("  %-10s bets %6d   return %+6.2f%% (± %.2f%%)\n", label, len(bets), 100*pr.ROI, 100*roiSpread(bets, *commission))
	}

	// Value bets with the blend, as in the Kash test.
	var atOff, atBSP []eval.Bet
	for _, p := range test {
		ch := blendOff(p)
		for i := range ch {
			if !stake.IsValue(ch[i], p.offPrice[i], *commission, *minEdge) {
				continue
			}
			won := i == p.winner
			atOff = append(atOff, eval.Bet{Odds: p.offPrice[i], BSP: p.bspPrice[i], Stake: 1, Won: won})
			atBSP = append(atBSP, eval.Bet{Odds: p.bspPrice[i], BSP: p.bspPrice[i], Stake: 1, Won: won})
		}
	}
	fmt.Printf("\nBetting the market + signal blend: $1 when the edge at the scheduled-start price\n")
	fmt.Printf("is above %.0f%% after commission\n", 100**minEdge)
	for _, r := range []struct {
		name string
		bets []eval.Bet
	}{{"take best price at scheduled start", atOff}, {"take BSP (the honest check)", atBSP}} {
		pr := eval.Profit(r.bets, *commission)
		fmt.Printf("  %-36s bets %6d   return %+6.2f%% (± %.2f%%)\n", r.name, len(r.bets), 100*pr.ROI, 100*roiSpread(r.bets, *commission))
	}
	if len(atOff) > 0 {
		b := eval.BeatBSP(atOff)
		fmt.Printf("  scheduled-start price vs BSP on these bets: %+.2f%% on average, longer %.0f%% of the time\n",
			100*b.AvgEdge, 100*b.ShareBeat)
	}
	fmt.Println("  ± is one standard error: a return within about two of these of 0% could be luck.")

	if tipsterTable != nil {
		tipsterTable()
	}
	return nil
}
