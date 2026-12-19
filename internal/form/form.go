// Package form builds each horse's form from its earlier runs in the Betfair
// price files, and turns it into the numbers ("features") the model uses.
//
// Horses are matched by name, not by Betfair's selection id: in these files
// the same horse usually gets a different selection id in each race.
// Racing Australia keeps registered names unique, so a name names one horse
// at a time. Australian and NZ horses are kept apart (a name can exist in
// both), and a horse's history starts over after more than two years without
// a run, since names can be reused once a horse retires.
//
// Every feature for a race is worked out only from races before it: the
// model never sees the future.
//
// What's missing compared with full form data: barrier, jockey, trainer,
// track condition, finishing position beyond the placings, sectional times,
// and any runs before January 2020.
package form

import (
	"math"
	"strings"
	"time"

	"github.com/Jortboy3000/dawgbets/internal/model"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// Names lists the features in order, with a plain-English meaning.
var Names = []string{
	"first_start",     // 1 if we have no earlier run for this horse
	"days_since",      // ln(days since its last run)
	"long_break",      // 1 if that was more than 90 days ago
	"runs",            // ln(1 + earlier runs we know about)
	"last_won",        // won its last run
	"last_placed",     // placed at its last run
	"close_call",      // lost its last run but traded at 2.0 or shorter during it
	"last_low_price",  // ln(lowest price it traded at during its last run, if it lost)
	"last_mkt_chance", // ln(market's fair chance for it last time, from BSP)
	"avg_mkt_chance",  // average of that over its last 3 runs
	"beat_market",     // how much more often it has won than the market expected
	"place_rate",      // share of runs placed, pulled towards average when few runs
	"distance_change", // ln(today's distance ÷ last run's distance)
	"track_before",    // has run at this track before
	"track_won",       // has won at this track before
	"saddlecloth",     // ln(saddlecloth number): low numbers carry more weight in handicaps
}

// YesNo gives plain wording for the features that are either 0 or 1:
// [0] when the horse doesn't have it, [1] when it does.
var YesNo = map[string][2]string{
	"first_start":  {"has earlier runs in our data", "no earlier run in our data"},
	"long_break":   {"not coming off a long break", "more than 90 days since last run"},
	"last_won":     {"didn't win last start", "won last start"},
	"last_placed":  {"didn't place last start", "placed last start"},
	"close_call":   {"no near-miss last start", "lost last start after trading 2.0 or shorter in the race"},
	"track_before": {"hasn't run at this track", "has run at this track"},
	"track_won":    {"hasn't won at this track", "has won at this track"},
}

// HistoryFeatures are the features that come from earlier runs: for a first
// starter they're placeholders, and only their combined effect means anything.
var HistoryFeatures = map[string]bool{
	"first_start": true, "days_since": true, "long_break": true, "runs": true,
	"last_won": true, "last_placed": true, "close_call": true, "last_low_price": true,
	"last_mkt_chance": true, "avg_mkt_chance": true, "beat_market": true,
	"place_rate": true, "distance_change": true, "track_before": true, "track_won": true,
}

// Describe gives the meaning of each feature, for explain output.
var Describe = map[string]string{
	"first_start":     "no earlier run in our data",
	"days_since":      "days since last run (log)",
	"long_break":      "more than 90 days since last run",
	"runs":            "number of earlier runs (log)",
	"last_won":        "won last start",
	"last_placed":     "placed last start",
	"close_call":      "lost last start after trading 2.0 or shorter in the race",
	"last_low_price":  "lowest price traded in last race, if it lost (log)",
	"last_mkt_chance": "market's chance for it last start (log)",
	"avg_mkt_chance":  "market's average chance for it, last 3 starts (log)",
	"beat_market":     "won more often than the market expected",
	"place_rate":      "share of starts placed",
	"distance_change": "distance change from last start",
	"track_before":    "has run at this track",
	"track_won":       "has won at this track",
	"saddlecloth":     "saddlecloth number (log)",
}

type horse struct {
	runs, wins, places int
	lastDate           time.Time
	lastWon            bool
	lastPlaced         bool
	lastInMin          float64
	lastDistance       int
	recentMkt          []float64 // ln(fair chance), most recent last, up to 3
	sumEdge            float64   // Σ (won − market fair chance)
	trackRuns          map[string]int
	trackWins          map[string]int
}

// Build returns features[race][runner][feature] for every race, in the same
// order as races. Races must be in date order, as store.Group returns them.
func Build(races []store.Race) [][][]float64 {
	horses := map[string]*horse{}
	out := make([][][]float64, len(races))
	const resetDays = 730
	for ri, r := range races {
		day, _ := time.Parse("2006-01-02", r.Date)

		// 1. Features from history only.
		feats := make([][]float64, len(r.Runners))
		for i, x := range r.Runners {
			f := make([]float64, len(Names))
			h := horses[Key(r, x.Name)]
			if h != nil && day.Sub(h.lastDate).Hours()/24 > resetDays {
				h = nil // probably a different horse with a reused name
			}
			if h == nil || h.runs == 0 {
				f[0] = 1
			} else {
				days := day.Sub(h.lastDate).Hours() / 24
				if days < 1 {
					days = 1
				}
				f[1] = math.Log(days)
				if days > 90 {
					f[2] = 1
				}
				f[3] = math.Log(1 + float64(h.runs))
				f[4] = b2f(h.lastWon)
				f[5] = b2f(h.lastPlaced)
				if !h.lastWon && h.lastInMin > 1 {
					f[7] = math.Log(h.lastInMin)
					if h.lastInMin <= 2.0 {
						f[6] = 1
					}
				}
				if n := len(h.recentMkt); n > 0 {
					f[8] = h.recentMkt[n-1]
					s := 0.0
					for _, v := range h.recentMkt {
						s += v
					}
					f[9] = s / float64(n)
				}
				f[10] = h.sumEdge / float64(h.runs+5)
				f[11] = (float64(h.places) + 1) / (float64(h.runs) + 3)
				if h.lastDistance > 0 && r.Distance > 0 {
					f[12] = math.Log(float64(r.Distance) / float64(h.lastDistance))
				}
				f[13] = b2f(h.trackRuns[r.Track] > 0)
				f[14] = b2f(h.trackWins[r.Track] > 0)
			}
			if x.TabNumber > 0 {
				f[15] = math.Log(float64(x.TabNumber))
			}
			feats[i] = f
		}
		out[ri] = feats

		// 2. Then add this race to each horse's history.
		var fair []float64
		ok := true
		bsp := make([]float64, len(r.Runners))
		for i, x := range r.Runners {
			bsp[i] = x.BSP
			if x.BSP <= 1 {
				ok = false
			}
		}
		if ok {
			fair = model.FairChances(bsp)
		}
		for i, x := range r.Runners {
			key := Key(r, x.Name)
			h := horses[key]
			if h == nil || day.Sub(h.lastDate).Hours()/24 > resetDays {
				h = &horse{trackRuns: map[string]int{}, trackWins: map[string]int{}}
				horses[key] = h
			}
			h.runs++
			if x.Won {
				h.wins++
			}
			if x.Placed {
				h.places++
			}
			h.lastDate = day
			h.lastWon = x.Won
			h.lastPlaced = x.Placed
			h.lastInMin = x.InMin
			h.lastDistance = r.Distance
			h.trackRuns[r.Track]++
			if x.Won {
				h.trackWins[r.Track]++
			}
			if fair != nil {
				h.recentMkt = append(h.recentMkt, math.Log(fair[i]))
				if len(h.recentMkt) > 3 {
					h.recentMkt = h.recentMkt[1:]
				}
				h.sumEdge += b2f(x.Won) - fair[i]
			}
		}
	}
	return out
}

// Key identifies a horse across races: its name in capitals with spaces
// tidied, plus NZ for New Zealand races and AU for the rest.
func Key(r store.Race, name string) string {
	region := "AU"
	if r.State == "NZ" {
		region = "NZ"
	}
	return region + "|" + strings.Join(strings.Fields(strings.ToUpper(name)), " ")
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// Scaler rescales each feature to average 0 and spread 1, using numbers
// from the fitting races only. That puts all features on the same scale,
// so the learned weights can be compared with each other.
type Scaler struct {
	Mean, SD []float64
}

// FitScaler works out each feature's average and spread.
func FitScaler(rows [][]float64) Scaler {
	n := len(Names)
	if len(rows) > 0 {
		n = len(rows[0])
	}
	s := Scaler{Mean: make([]float64, n), SD: make([]float64, n)}
	for _, r := range rows {
		for j, v := range r {
			s.Mean[j] += v
		}
	}
	for j := range s.Mean {
		s.Mean[j] /= float64(len(rows))
	}
	for _, r := range rows {
		for j, v := range r {
			d := v - s.Mean[j]
			s.SD[j] += d * d
		}
	}
	for j := range s.SD {
		s.SD[j] = math.Sqrt(s.SD[j] / float64(len(rows)))
		if s.SD[j] == 0 {
			s.SD[j] = 1
		}
	}
	return s
}

// Apply returns a rescaled copy of one row.
func (s Scaler) Apply(row []float64) []float64 {
	out := make([]float64, len(row))
	for j, v := range row {
		out[j] = (v - s.Mean[j]) / s.SD[j]
	}
	return out
}
