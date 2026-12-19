// Package store groups runners into races and saves them in one compact file
// so later steps don't have to re-read hundreds of CSVs.
package store

import (
	"encoding/gob"
	"os"
	"sort"

	"github.com/Jortboy3000/dawgbets/internal/betfair"
)

// LockedFrom is the first date of the locked final test period (see PLAN.md).
// Nothing on or after this date is used until the Phase 6 go/stop check.
const LockedFrom = "2026-06-01"

// Race is one race and its runners, sorted by saddlecloth number.
type Race struct {
	MarketID string
	Date     string
	RaceTime string
	Track    string
	State    string
	RaceNo   int
	Distance int
	RaceType string
	Runners  []betfair.Runner
}

// Winners counts the winners: 1 normally, 2 or more for a dead heat.
func (r Race) Winners() int {
	n := 0
	for _, x := range r.Runners {
		if x.Won {
			n++
		}
	}
	return n
}

// Winner returns the index of the only winner, or -1 if there isn't exactly one.
func (r Race) Winner() int {
	w := -1
	for i, x := range r.Runners {
		if x.Won {
			if w >= 0 {
				return -1
			}
			w = i
		}
	}
	return w
}

// Locked reports whether the race is in the locked final test period.
func (r Race) Locked() bool { return r.Date >= LockedFrom }

// Group turns a flat list of runners into races, in date and time order.
func Group(runners []betfair.Runner) []Race {
	byID := map[string]*Race{}
	var order []string
	for _, x := range runners {
		r, ok := byID[x.MarketID]
		if !ok {
			r = &Race{
				MarketID: x.MarketID, Date: x.Date, RaceTime: x.RaceTime,
				Track: x.Track, State: x.State, RaceNo: x.RaceNo,
				Distance: x.Distance, RaceType: x.RaceType,
			}
			byID[x.MarketID] = r
			order = append(order, x.MarketID)
		}
		r.Runners = append(r.Runners, x)
	}
	races := make([]Race, 0, len(order))
	for _, id := range order {
		r := byID[id]
		sort.Slice(r.Runners, func(i, j int) bool { return r.Runners[i].TabNumber < r.Runners[j].TabNumber })
		races = append(races, *r)
	}
	sort.SliceStable(races, func(i, j int) bool {
		a, b := races[i], races[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if a.RaceTime != b.RaceTime {
			return a.RaceTime < b.RaceTime
		}
		return a.MarketID < b.MarketID
	})
	return races
}

// Save writes races to one file.
func Save(path string, races []Race) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(f).Encode(races); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Load reads races saved by Save.
func Load(path string) ([]Race, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var races []Race
	err = gob.NewDecoder(f).Decode(&races)
	return races, err
}
