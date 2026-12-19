package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Jortboy3000/dawgbets/internal/eval"
	"github.com/Jortboy3000/dawgbets/internal/model"
	"github.com/Jortboy3000/dawgbets/internal/store"
	"github.com/Jortboy3000/dawgbets/internal/stream"
)

// Minutes before the scheduled start at which we record each horse's price.
var moveMinutes = []int{60, 30, 10, 5, 1}

// moves reads Betfair historical stream files (free BASIC tier) and writes
// each horse's last traded price at set times before the scheduled start.
// If races from dawg load are available, it also checks how those prices
// compare with BSP and how well they predict winners.
func moves(args []string) error {
	fs := flag.NewFlagSet("moves", flag.ExitOnError)
	in := fs.String("stream", "data/stream", "a .tar download, a market file, or a folder of them")
	out := fs.String("out", "data/moves.csv", "CSV file to write")
	racesPath := fs.String("races", "data/races.gob", "races saved by dawg load, for the comparison (skipped if missing)")
	countries := fs.String("countries", "AU", "country codes to keep, comma separated")
	fs.Parse(args)

	keep := map[string]bool{}
	for _, c := range strings.Split(*countries, ",") {
		keep[strings.ToUpper(strings.TrimSpace(c))] = true
	}

	if err := os.MkdirAll(dirOf(*out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	header := []string{"market_id", "date_utc", "scheduled_utc", "jump_delay_s", "venue", "market_name",
		"selection_id", "runner", "status"}
	for _, m := range moveMinutes {
		header = append(header, fmt.Sprintf("ltp_%dm", m))
	}
	header = append(header, "ltp_last", "bsp_in_file")
	w.Write(header)

	read, kept, other, badFiles := 0, 0, 0, 0
	var markets []*stream.Market
	price := func(p float64, ok bool) string {
		if !ok {
			return ""
		}
		return strconv.FormatFloat(p, 'f', -1, 64)
	}
	err = stream.Walk(*in, func(m *stream.Market) error {
		read++
		if m.EventTypeID != "7" || m.MarketType != "WIN" || !keep[m.Country] {
			other++
			return nil
		}
		kept++
		markets = append(markets, m)
		delay := ""
		if !m.WentInPlay.IsZero() {
			delay = strconv.Itoa(int(m.WentInPlay.Sub(m.Scheduled).Seconds()))
		}
		for _, r := range m.Runners {
			row := []string{m.MarketID, m.Scheduled.Format("2006-01-02"), m.Scheduled.Format(time.RFC3339),
				delay, m.Venue, m.Name, r.SelectionID, r.Name, r.Status}
			for _, min := range moveMinutes {
				row = append(row, price(r.PriceAt(m.Scheduled.Add(-time.Duration(min)*time.Minute))))
			}
			row = append(row, price(r.Last()), price(r.BSP, r.BSP > 0))
			w.Write(row)
		}
		return nil
	}, func(name string, err error) {
		badFiles++
		if badFiles <= 5 {
			fmt.Fprintf(os.Stderr, "skipped %s: %v\n", name, err)
		}
	})
	if err != nil {
		return err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	fmt.Printf("market files read: %d   horse win markets kept (%s): %d   other markets: %d   unreadable: %d\n",
		read, *countries, kept, other, badFiles)
	fmt.Printf("wrote %s\n", *out)

	races, err := store.Load(*racesPath)
	if err != nil {
		fmt.Printf("\n(no comparison: couldn't read %s: %v)\n", *racesPath, err)
		return nil
	}
	compareMoves(markets, races)
	return nil
}

// compareMoves joins the stream prices to the races from the CSV files (same
// Betfair market and selection ids) and asks, for each time before the jump:
// how far is the traded price from BSP, and how well does it predict winners?
// Races in the locked final period are left out.
func compareMoves(markets []*stream.Market, races []store.Race) {
	byID := map[string]store.Race{}
	for _, r := range races {
		byID[r.MarketID] = r
	}
	times := append(append([]int(nil), moveMinutes...), 0) // 0 = last price before the jump
	label := func(min int) string {
		if min == 0 {
			return "last before jump"
		}
		return fmt.Sprintf("%d min before", min)
	}
	type tally struct {
		preds  []eval.Prediction
		gapSum float64
		gapN   int
	}
	tallies := make([]tally, len(times))
	var bspPreds []eval.Prediction
	matched, locked := 0, 0

	for _, m := range markets {
		r, ok := byID[m.MarketID]
		if !ok {
			continue
		}
		if r.Locked() {
			locked++
			continue
		}
		matched++
		w := r.Winner()
		if w < 0 {
			continue
		}
		bySel := map[string]*stream.Runner{}
		for _, x := range m.Runners {
			bySel[x.SelectionID] = x
		}
		bsp := make([]float64, len(r.Runners))
		okBSP := true
		for i, x := range r.Runners {
			bsp[i] = x.BSP
			if x.BSP <= 1 {
				okBSP = false
			}
		}
		if !okBSP {
			continue
		}
		bspFair := model.FairChances(bsp)
		for ti, min := range times {
			prices := make([]float64, len(r.Runners))
			all := true
			for i, x := range r.Runners {
				sr := bySel[x.SelectionID]
				var p float64
				var has bool
				if sr != nil {
					if min == 0 {
						p, has = sr.Last()
					} else {
						p, has = sr.PriceAt(m.Scheduled.Add(-time.Duration(min) * time.Minute))
					}
				}
				if !has || p <= 1 {
					all = false
					continue
				}
				prices[i] = p
				tallies[ti].gapSum += math.Log(p / x.BSP)
				tallies[ti].gapN++
			}
			if all {
				tallies[ti].preds = append(tallies[ti].preds, eval.Prediction{Chances: model.FairChances(prices), Winner: w})
			}
		}
		bspPreds = append(bspPreds, eval.Prediction{Chances: bspFair, Winner: w})
	}

	fmt.Printf("\nmatched to races from dawg load: %d (plus %d in the locked period, left out)\n", matched, locked)
	if matched == 0 {
		fmt.Println("nothing to compare: are the stream files and the price CSVs for the same months?")
		return
	}
	fmt.Println("\nTraded prices before the jump compared with BSP:")
	fmt.Printf("  %-18s %8s %16s %16s\n", "when", "races", "log-loss", "price vs BSP")
	for ti, min := range times {
		t := tallies[ti]
		ll := "-"
		if len(t.preds) > 0 {
			ll = fmt.Sprintf("%.4f", eval.LogLoss(t.preds))
		}
		gap := "-"
		if t.gapN > 0 {
			gap = fmt.Sprintf("%+.2f%%", 100*(math.Exp(t.gapSum/float64(t.gapN))-1))
		}
		fmt.Printf("  %-18s %8d %16s %16s\n", label(min), len(t.preds), ll, gap)
	}
	fmt.Printf("  %-18s %8d %16.4f\n", "BSP", len(bspPreds), eval.LogLoss(bspPreds))
	fmt.Println("  Log-loss counts only races where every runner had traded by then.")
	fmt.Println("  \"price vs BSP\" is the typical gap: negative means shorter than BSP.")
}
