// Package logbook defines the files dawg collect writes and reads them back.
//
// Each file, data/collect/<date>.jsonl, has one JSON record per line:
//   - "catalogue": a race and its runners' details, saved when first seen;
//   - "prices": the market's prices a set number of minutes ("mark") before
//     the scheduled start;
//   - "result": the closed market, with winners and BSP.
//
// Read gathers the records back into races.
package logbook

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/Jortboy3000/dawgbets/internal/bfapi"
)

// Record is one line of a collect file.
type Record struct {
	Kind   string           `json:"kind"` // catalogue, prices or result
	At     time.Time        `json:"at"`
	Mark   int              `json:"mark,omitempty"` // minutes before the scheduled start
	Market *bfapi.Catalogue `json:"market,omitempty"`
	Book   *bfapi.Book      `json:"book,omitempty"`
}

// Snapshot is a market's prices at one mark.
type Snapshot struct {
	At   time.Time
	Book bfapi.Book
}

// Race is everything collected for one market.
type Race struct {
	Market bfapi.Catalogue
	Prices map[int]Snapshot // by mark
	Result *bfapi.Book      // nil if the result wasn't collected
}

// Report counts what Read found, including problems.
type Report struct {
	Files, Records, BadLines int
	Orphans                  int // prices or results for a race with no catalogue
	Repeats                  int // a mark saved twice (collect restarted); the first is kept
}

// Read reads every .jsonl file in dir and returns the races in start order.
// Lines that can't be read (say, the last line of a file when the PC shut
// down mid-write) are counted and skipped.
func Read(dir string) ([]Race, Report, error) {
	var rep Report
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return nil, rep, err
	}
	sort.Strings(files)
	races := map[string]*Race{}
	var prices, results []Record
	for _, name := range files {
		rep.Files++
		f, err := os.Open(name)
		if err != nil {
			return nil, rep, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			if len(sc.Bytes()) == 0 {
				continue
			}
			var r Record
			if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
				rep.BadLines++
				continue
			}
			rep.Records++
			switch {
			case r.Kind == "catalogue" && r.Market != nil:
				// A later catalogue (collect restarted) replaces the earlier one:
				// it has any late jockey changes.
				id := r.Market.MarketID
				if races[id] == nil {
					races[id] = &Race{Prices: map[int]Snapshot{}}
				}
				races[id].Market = *r.Market
			case r.Kind == "prices" && r.Book != nil:
				prices = append(prices, r)
			case r.Kind == "result" && r.Book != nil:
				results = append(results, r)
			default:
				rep.BadLines++
				rep.Records--
			}
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return nil, rep, err
		}
	}
	for _, r := range prices {
		race := races[r.Book.MarketID]
		if race == nil {
			rep.Orphans++
			continue
		}
		if _, seen := race.Prices[r.Mark]; seen {
			rep.Repeats++
			continue
		}
		race.Prices[r.Mark] = Snapshot{At: r.At, Book: *r.Book}
	}
	for _, r := range results {
		race := races[r.Book.MarketID]
		if race == nil {
			rep.Orphans++
			continue
		}
		b := *r.Book
		race.Result = &b
	}
	out := make([]Race, 0, len(races))
	for _, r := range races {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Market.StartTime.Equal(out[j].Market.StartTime) {
			return out[i].Market.StartTime.Before(out[j].Market.StartTime)
		}
		return out[i].Market.MarketID < out[j].Market.MarketID
	})
	return out, rep, nil
}

// Runner finds a runner in a book by selection id.
func Runner(b *bfapi.Book, id int64) *bfapi.RunnerBook {
	if b == nil {
		return nil
	}
	for i := range b.Runners {
		if b.Runners[i].SelectionID == id {
			return &b.Runners[i]
		}
	}
	return nil
}
