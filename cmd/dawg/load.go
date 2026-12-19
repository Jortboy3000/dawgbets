package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/Jortboy3000/dawgbets/internal/betfair"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// load reads every Betfair price file, groups runners into races, reports
// anything odd, and saves the races to one file for later steps.
func load(args []string) error {
	fs := flag.NewFlagSet("load", flag.ExitOnError)
	raw := fs.String("raw", "data/raw", "folder holding the Betfair .csv and .zip files")
	out := fs.String("out", "data/races.gob", "file to save the races to")
	fs.Parse(args)

	runners, err := betfair.LoadDir(*raw)
	if err != nil {
		return err
	}
	if len(runners) == 0 {
		return fmt.Errorf("no runners found in %s", *raw)
	}
	races := store.Group(runners)

	type month struct {
		races, runners, deadHeats, noWinner, noBSP, oddBook int
	}
	months := map[string]*month{}
	var keys []string
	total := month{}
	for _, r := range races {
		key := r.Date[:7]
		m, ok := months[key]
		if !ok {
			m = &month{}
			months[key] = m
			keys = append(keys, key)
		}
		var c month
		c.races = 1
		c.runners = len(r.Runners)
		switch w := r.Winners(); {
		case w == 0:
			c.noWinner = 1
		case w > 1:
			c.deadHeats = 1
		}
		book := 0.0
		for _, x := range r.Runners {
			if x.BSP <= 0 {
				c.noBSP++
				continue
			}
			book += 1 / x.BSP
		}
		// BSP chances should add up close to 100%.
		if c.noBSP == 0 && (book < 0.95 || book > 1.10) {
			c.oddBook = 1
		}
		for _, t := range []*month{m, &total} {
			t.races += c.races
			t.runners += c.runners
			t.deadHeats += c.deadHeats
			t.noWinner += c.noWinner
			t.noBSP += c.noBSP
			t.oddBook += c.oddBook
		}
	}

	fmt.Printf("%-8s %7s %8s %6s %9s %9s %9s\n", "month", "races", "runners", "dead", "no-winner", "no-BSP", "odd-book")
	for _, k := range keys {
		m := months[k]
		lock := ""
		if k+"-01" >= store.LockedFrom {
			lock = "  locked"
		}
		fmt.Printf("%-8s %7d %8d %6d %9d %9d %9d%s\n", k, m.races, m.runners, m.deadHeats, m.noWinner, m.noBSP, m.oddBook, lock)
	}
	fmt.Printf("%-8s %7d %8d %6d %9d %9d %9d\n", "TOTAL", total.races, total.runners, total.deadHeats, total.noWinner, total.noBSP, total.oddBook)
	fmt.Println(`
dead       races with a dead heat (2+ winners)
no-winner  races with no winner recorded (often abandoned)
no-BSP     runners with no starting price
odd-book   races whose BSP chances add up outside 95% to 110%
locked     kept unseen until the Phase 6 check`)

	if err := os.MkdirAll(dirOf(*out), 0o755); err != nil {
		return err
	}
	if err := store.Save(*out, races); err != nil {
		return err
	}
	fmt.Printf("\nsaved %d races to %s\n", len(races), *out)
	return nil
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[:i]
		}
	}
	return "."
}
