package main

import (
	"flag"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Jortboy3000/dawgbets/internal/store"
)

// cityTracks are the metropolitan tracks in NSW and VIC: the races the plan
// says to bet on. Everything else in those states counts as country.
var cityTracks = map[string]bool{
	"NSW|Randwick": true, "NSW|Rosehill": true, "NSW|Warwick Farm": true, "NSW|Canterbury": true,
	"VIC|Flemington": true, "VIC|Caulfield": true, "VIC|Moonee Valley": true, "VIC|Sandown": true,
}

func isCity(r store.Race) bool { return cityTracks[r.State+"|"+r.Track] }

// scope answers "how much is there to bet on?": how many races, and how
// much money is matched in them, so stakes can be sized to the market.
func scope(args []string) error {
	fs := flag.NewFlagSet("scope", flag.ExitOnError)
	in := fs.String("in", "data/races.gob", "races saved by dawg load")
	from := fs.String("from", "2025-06-01", "first date (YYYY-MM-DD)")
	to := fs.String("to", store.LockedFrom, "day after the last date; the locked period is never read")
	share := fs.Float64("share", 0.05, "largest share of a horse's matched BSP money one bet should be")
	fs.Parse(args)
	if *to > store.LockedFrom {
		*to = store.LockedFrom
	}

	races, err := store.Load(*in)
	if err != nil {
		return err
	}
	start, err1 := time.Parse("2006-01-02", *from)
	end, err2 := time.Parse("2006-01-02", *to)
	if err1 != nil || err2 != nil || !end.After(start) {
		return fmt.Errorf("bad dates: -from %s -to %s", *from, *to)
	}
	weeks := end.Sub(start).Hours() / 24 / 7

	type group struct {
		races      int
		pre, atBSP []float64
	}
	groups := map[string]*group{}
	order := []string{"NSW city", "VIC city", "NSW country", "VIC country", "rest of AU", "NZ"}
	for _, k := range order {
		groups[k] = &group{}
	}
	sat := &group{}
	other := &group{}
	bands := []priceBand{{1, 3, nil}, {3, 6, nil}, {6, 11, nil}, {11, 21, nil}, {21, 1001, nil}}

	for _, r := range races {
		if r.Date < *from || r.Date >= *to {
			continue
		}
		var k string
		switch {
		case r.State == "NZ":
			k = "NZ"
		case r.State != "NSW" && r.State != "VIC":
			k = "rest of AU"
		case isCity(r):
			k = r.State + " city"
		default:
			k = r.State + " country"
		}
		pre, bsp := 0.0, 0.0
		for _, x := range r.Runners {
			pre += x.PreVolume
			bsp += x.BSPVolume
		}
		g := groups[k]
		g.races++
		g.pre = append(g.pre, pre)
		g.atBSP = append(g.atBSP, bsp)
		if !isCity(r) {
			continue
		}
		day, err := time.Parse("2006-01-02", r.Date)
		if err == nil && day.Weekday() == time.Saturday {
			sat.races++
			sat.pre = append(sat.pre, pre)
		} else {
			other.races++
			other.pre = append(other.pre, pre)
		}
		for _, x := range r.Runners {
			for i := range bands {
				if x.BSP >= bands[i].lo && x.BSP < bands[i].hi {
					bands[i].vol = append(bands[i].vol, x.BSPVolume)
				}
			}
		}
	}

	fmt.Printf("Races from %s to before %s (%.0f weeks); money in dollars, as Betfair reports it\n\n", *from, *to, weeks)
	fmt.Println("  group         races  a week   matched before the jump, per race   matched at BSP")
	fmt.Println("                                 typical (median)   quiet (1 in 4)   typical")
	for _, k := range order {
		g := groups[k]
		if g.races == 0 {
			continue
		}
		fmt.Printf("  %-12s %6d  %6.1f   %16s   %14s   %14s\n", k, g.races, float64(g.races)/weeks,
			money(percentile(g.pre, 0.5)), money(percentile(g.pre, 0.25)), money(percentile(g.atBSP, 0.5)))
	}
	if sat.races+other.races == 0 {
		return nil
	}
	fmt.Println("\nNSW and VIC city races by day:")
	fmt.Printf("  Saturday    %5d races  %4.1f a week  typical %s matched before the jump\n",
		sat.races, float64(sat.races)/weeks, money(percentile(sat.pre, 0.5)))
	fmt.Printf("  other days  %5d races  %4.1f a week  typical %s\n",
		other.races, float64(other.races)/weeks, money(percentile(other.pre, 0.5)))

	fmt.Printf("\nOne horse in a city race: money matched at BSP, and a bet of %.0f%% of it\n", *share*100)
	fmt.Println("  BSP          horses   typical  (bet)        quiet, 1 in 10  (bet)")
	for _, b := range bands {
		if len(b.vol) == 0 {
			continue
		}
		mid, low := percentile(b.vol, 0.5), percentile(b.vol, 0.1)
		fmt.Printf("  %-11s %7d  %8s  (%6s)    %8s       (%6s)\n", b.label(), len(b.vol),
			money(mid), money(mid**share), money(low), money(low**share))
	}
	fmt.Println("\n  Matched before the jump counts every bet matched on the race while it was open.")
	fmt.Println("  Matched at BSP is the money settled at the starting price. A bet that is a")
	fmt.Printf("  small share of it (%.0f%% here, a rule of thumb, not a measured limit) should\n", *share*100)
	fmt.Println("  barely move the price. The real limit shows up later, in live testing.")
	return nil
}

type priceBand struct {
	lo, hi float64
	vol    []float64
}

func (b priceBand) label() string {
	if b.hi > 1000 {
		return fmt.Sprintf("%g or more", b.lo)
	}
	return fmt.Sprintf("%g to %g", b.lo, b.hi)
}

// percentile returns the value p of the way through the sorted values
// (0.5 is the median), or 0 for no values.
func percentile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	i := int(p * float64(len(s)-1))
	return s[i]
}

// money writes 1234567 as $1,234,567.
func money(x float64) string {
	s := fmt.Sprintf("%.0f", x)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return "$" + b.String()
}
