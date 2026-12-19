package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/Jortboy3000/dawgbets/internal/eval"
	"github.com/Jortboy3000/dawgbets/internal/model"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// baseline is Phase 3: score the market itself with the Phase 2 tools.
// It proves the tools work and shows the bar any model has to clear.
// Races in the locked final period are left out.
func baseline(args []string) error {
	fs := flag.NewFlagSet("baseline", flag.ExitOnError)
	in := fs.String("in", "data/races.gob", "races saved by dawg load")
	states := fs.String("states", "", "only these states, comma separated, e.g. NSW,VIC (default: all)")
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

	var bspPreds, offPreds, equalPreds []eval.Prediction
	var offVsBSP []eval.Bet
	type band struct {
		lo, hi          float64
		n               int
		chanceSum, wins float64
	}
	bands := []band{{1, 2, 0, 0, 0}, {2, 3, 0, 0, 0}, {3, 5, 0, 0, 0}, {5, 8, 0, 0, 0},
		{8, 13, 0, 0, 0}, {13, 21, 0, 0, 0}, {21, 51, 0, 0, 0}, {51, 1001, 0, 0, 0}}
	skipped := 0

	for _, r := range races {
		if r.Locked() || (len(want) > 0 && !want[r.State]) {
			continue
		}
		w := r.Winner()
		if w < 0 || len(r.Runners) < 2 {
			skipped++
			continue
		}
		bsp := make([]float64, len(r.Runners))
		off := make([]float64, len(r.Runners))
		offOK := true
		ok := true
		for i, x := range r.Runners {
			bsp[i] = x.BSP
			off[i] = x.BackAtOff
			if x.BSP <= 1 {
				ok = false
			}
			if x.BackAtOff <= 1 {
				offOK = false
			}
		}
		if !ok {
			skipped++
			continue
		}
		fair := model.FairChances(bsp)
		bspPreds = append(bspPreds, eval.Prediction{Chances: fair, Winner: w})
		eq := make([]float64, len(bsp))
		for i := range eq {
			eq[i] = 1 / float64(len(eq))
		}
		equalPreds = append(equalPreds, eval.Prediction{Chances: eq, Winner: w})
		if offOK {
			offPreds = append(offPreds, eval.Prediction{Chances: model.FairChances(off), Winner: w})
		}
		for i, x := range r.Runners {
			if x.BackAtOff > 1 {
				offVsBSP = append(offVsBSP, eval.Bet{Odds: x.BackAtOff, BSP: x.BSP})
			}
			for b := range bands {
				if x.BSP >= bands[b].lo && x.BSP < bands[b].hi {
					bands[b].n++
					bands[b].chanceSum += fair[i]
					if x.Won {
						bands[b].wins++
					}
				}
			}
		}
	}
	if len(bspPreds) == 0 {
		return fmt.Errorf("no usable races")
	}

	scope := "all states"
	if len(want) > 0 {
		scope = *states
	}
	fmt.Printf("PHASE 3 BASELINE: %s, before %s (locked period left out)\n", scope, store.LockedFrom)
	fmt.Printf("races used: %d   skipped (dead heat, no winner, missing price): %d\n\n", len(bspPreds), skipped)

	fmt.Println("How well each set of chances predicted the winners (log-loss, lower is better):")
	fmt.Printf("  every horse equal chance        %.4f\n", eval.LogLoss(equalPreds))
	fmt.Printf("  best back price at sched. off   %.4f  (%d races with a price for every runner)\n", eval.LogLoss(offPreds), len(offPreds))
	fmt.Printf("  Betfair Starting Price          %.4f\n", eval.LogLoss(bspPreds))
	fmt.Println("  Any model must beat the BSP line to be adding anything.")

	fmt.Println("\nDoes the market's chance match how often horses actually win? (by BSP)")
	fmt.Printf("  %-10s %9s %10s %10s %8s\n", "BSP", "runners", "BSP says", "actual", "gap")
	for _, b := range bands {
		if b.n == 0 {
			continue
		}
		said := 100 * b.chanceSum / float64(b.n)
		got := 100 * b.wins / float64(b.n)
		hi := fmt.Sprintf("%g", b.hi)
		if b.hi > 1000 {
			hi = "+"
		}
		fmt.Printf("  %-10s %9d %9.2f%% %9.2f%% %+7.2f\n", fmt.Sprintf("%g-%s", b.lo, hi), b.n, said, got, got-said)
	}
	fmt.Println("  A negative gap at long odds is the favourite-longshot bias: long shots win")
	fmt.Println("  less often than their price says.")

	r := eval.BeatBSP(offVsBSP)
	fmt.Println("\nBest back price at the scheduled start compared with the final BSP:")
	fmt.Printf("  runners %d   average price vs BSP %+.2f%%   longer than BSP %.1f%% of the time\n",
		r.Bets, 100*r.AvgEdge, 100*r.ShareBeat)
	fmt.Println("  This is the only price before the jump in these files, so it's our stand-in")
	fmt.Println("  for an early price in beat-BSP checks.")
	return nil
}
