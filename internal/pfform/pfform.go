// Package pfform turns Punting Form's race results into features for the
// Betfair races: what the Betfair files don't have, such as barrier, weight,
// jockey, trainer, margins, class and track condition.
//
// No feature looks ahead. Each day's features are worked out from the
// results of earlier days only, and the day's results are added to the
// history after every race that day has its features. Today's own details
// (barrier, weight, jockey, distance, class, track condition) are known
// before the race. One caveat: the track condition is the one recorded with
// the result, which is usually, but not always, the one announced before
// the race.
//
// Horses are followed by Punting Form's runner id, which stays with a horse
// for life; jockeys and trainers by their ids.
package pfform

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Jortboy3000/dawgbets/internal/pf"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// Names lists the features in order. They are added after the Betfair form
// features.
var Names = []string{
	"pf_no_history",  // 1 if Punting Form has no earlier run for this horse
	"last_margin",    // ln(1 + lengths beaten last start), 0 if it won
	"avg_margin",     // the same, averaged over its last 3 starts
	"last_position",  // last start's finishing place as a share of the field: 0 won, 1 last
	"settled",        // where it settled in running, last 3 starts: 0 leading, 1 last
	"barrier",        // barrier as a share of the field: 0 inside, 1 outside
	"barrier_sprint", // the same, but only in races of 1,300 m or less (else 0)
	"weight",         // kg above the race's average weight
	"claim",          // apprentice's claim, kg
	"jockey_rate",    // ln(jockey's win rate before today, pulled towards 10%)
	"trainer_rate",   // ln(trainer's win rate before today, pulled towards 10%)
	"class_change",   // today's class minus last start's (rough scale, + is harder)
	"wet_today",      // 1 if the track is soft or heavy (rating 5 or more)
	"wet_edge",       // on a wet track: how much better it finishes on wet than dry
	"first_up",       // 1 if its first start in 60 days or more
}

// Describe gives the meaning of each feature, for explain output.
var Describe = map[string]string{
	"pf_no_history":  "no earlier run in Punting Form's data",
	"last_margin":    "lengths beaten last start (log)",
	"avg_margin":     "lengths beaten, last 3 starts (log)",
	"last_position":  "finishing place last start (share of field)",
	"settled":        "settling position in running, last 3 starts",
	"barrier":        "barrier (share of field)",
	"barrier_sprint": "barrier in a sprint (1,300 m or less)",
	"weight":         "weight above the race average (kg)",
	"claim":          "apprentice claim (kg)",
	"jockey_rate":    "jockey's win rate (log)",
	"trainer_rate":   "trainer's win rate (log)",
	"class_change":   "step up in class from last start",
	"wet_today":      "soft or heavy track",
	"wet_edge":       "finishes better on wet tracks than dry",
	"first_up":       "first start in 60 days or more",
}

// YesNo gives plain wording for the features that are either 0 or 1.
var YesNo = map[string][2]string{
	"pf_no_history": {"has earlier runs in Punting Form's data", "no earlier run in Punting Form's data"},
	"wet_today":     {"track good or firm", "track soft or heavy"},
	"first_up":      {"raced in the last 60 days", "first start in 60 days or more"},
}

// HistoryFeatures come from earlier runs: for a horse with no history
// they're placeholders.
var HistoryFeatures = map[string]bool{
	"pf_no_history": true, "last_margin": true, "avg_margin": true, "last_position": true,
	"settled": true, "class_change": true, "wet_edge": true, "first_up": true,
}

const (
	recent     = 3    // starts averaged in avg_margin and settled
	priorRate  = 0.10 // jockey and trainer win rates are pulled towards this
	priorRides = 50   // ... as if they had this many rides at it
	wetFrom    = 5    // track rating: 5 and 6 soft, 8 to 10 heavy
)

type horse struct {
	day        int // days since 2000 of last start
	margins    []float64
	settled    []float64
	lastPos    float64
	lastClass  float64
	wetN, dryN float64
	wetS, dryS float64 // sums of position share
}

type rate struct{ rides, wins float64 }

func (r rate) value() float64 {
	return math.Log((r.wins + priorRate*priorRides) / (r.rides + priorRides))
}

// race is one Punting Form race with what's needed from its meeting.
type race struct {
	date    string
	nz      bool
	r       pf.Race
	feats   map[string][]float64 // by runner name (pf.Name)
	dupName map[string]bool
}

// Result is what Build returns.
type Result struct {
	// Feats[i][j] are the features of runner j of race i, or nil if that
	// runner had no Punting Form result.
	Feats [][][]float64
	// Matched[i] is true when every runner of race i was found.
	Matched []bool
	// Runners and MatchedRunners count Betfair runners and those found.
	Runners, MatchedRunners int
}

// Build works out the features for every Betfair race from Punting Form's
// saved results. Betfair runners are found by date, race number and name.
func Build(races []store.Race, saved pf.Saved) Result {
	var all []*race
	for _, m := range saved.Meetings {
		nz := saved.State[m.MeetingID] == "NZ"
		for _, r := range m.Races {
			all = append(all, &race{date: pf.Day(m.MeetingDate), nz: nz, r: r})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].date < all[j].date })

	horses := map[string]*horse{}
	jockeys := map[int]*rate{}
	trainers := map[int]*rate{}
	for start := 0; start < len(all); {
		end := start
		for end < len(all) && all[end].date == all[start].date {
			end++
		}
		day := all[start].date
		for _, rc := range all[start:end] {
			features(rc, day, horses, jockeys, trainers)
		}
		for _, rc := range all[start:end] {
			update(rc, day, horses, jockeys, trainers)
		}
		start = end
	}

	byRunner := map[string][]float64{}
	ambiguous := map[string]bool{}
	for _, rc := range all {
		for name, f := range rc.feats {
			k := rc.date + "|" + strconv.Itoa(rc.r.RaceNumber) + "|" + name
			if _, ok := byRunner[k]; ok || rc.dupName[name] {
				ambiguous[k] = true
			}
			byRunner[k] = f
		}
	}

	res := Result{Feats: make([][][]float64, len(races)), Matched: make([]bool, len(races))}
	for i, r := range races {
		res.Feats[i] = make([][]float64, len(r.Runners))
		ok := len(r.Runners) > 0
		for j, x := range r.Runners {
			res.Runners++
			k := r.Date + "|" + strconv.Itoa(r.RaceNo) + "|" + pf.Name(x.Name)
			if f, found := byRunner[k]; found && !ambiguous[k] {
				res.Feats[i][j] = f
				res.MatchedRunners++
			} else {
				ok = false
			}
		}
		res.Matched[i] = ok
	}
	return res
}

func dayNumber(date string) int {
	y, _ := strconv.Atoi(date[0:4])
	m, _ := strconv.Atoi(date[5:7])
	d, _ := strconv.Atoi(date[8:10])
	// A running day count (only differences matter), by the usual
	// civil-calendar formula.
	if m <= 2 {
		y--
		m += 12
	}
	return 365*y + y/4 - y/100 + y/400 + (153*(m-3)+2)/5 + d
}

func horseKey(rc *race, x pf.Runner) string {
	if x.RunnerID > 0 {
		return "id" + strconv.Itoa(x.RunnerID)
	}
	region := "AU|"
	if rc.nz {
		region = "NZ|"
	}
	return region + pf.Name(x.Name)
}

// runners are the race's runners that took part (scratched ones have no
// barrier and no position).
func starters(r pf.Race) []pf.Runner {
	var out []pf.Runner
	for _, x := range r.Runners {
		if x.Position > 0 || x.Barrier > 0 {
			out = append(out, x)
		}
	}
	return out
}

func share(pos, field int) float64 {
	if field <= 1 || pos <= 0 {
		return 0.5
	}
	s := float64(pos-1) / float64(field-1)
	return math.Min(1, math.Max(0, s))
}

func features(rc *race, date string, horses map[string]*horse, jockeys, trainers map[int]*rate) {
	run := starters(rc.r)
	field := len(run)
	today := dayNumber(date)
	dist := rc.r.Distance.Int()
	class := ClassLevel(rc.r.ClassName())
	wet := rc.r.TrackConditionNumber >= wetFrom
	avgWeight := 0.0
	for _, x := range run {
		avgWeight += x.Weight
	}
	if field > 0 {
		avgWeight /= float64(field)
	}
	rc.feats = map[string][]float64{}
	rc.dupName = map[string]bool{}
	for _, x := range run {
		f := make([]float64, len(Names))
		h := horses[horseKey(rc, x)]
		if h == nil {
			f[0] = 1
		} else {
			f[1] = h.margins[len(h.margins)-1]
			f[2] = mean(h.margins)
			f[3] = h.lastPos
			if len(h.settled) > 0 {
				f[4] = mean(h.settled)
			} else {
				f[4] = 0.5
			}
			if class > 0 && h.lastClass > 0 {
				f[11] = (class - h.lastClass) / 10
			}
			if wet && h.wetN > 0 && h.dryN > 0 {
				// Pulled towards no difference when there are few wet runs.
				f[13] = (h.dryS/h.dryN - h.wetS/h.wetN) * h.wetN / (h.wetN + 3)
			}
			if today-h.day >= 60 {
				f[14] = 1
			}
		}
		f[5] = share(x.Barrier, field)
		if dist > 0 && dist <= 1300 {
			f[6] = f[5]
		}
		if x.Weight > 0 && avgWeight > 0 {
			f[7] = x.Weight - avgWeight
		}
		f[8] = x.JockeyClaim
		f[9] = getRate(jockeys, x.JockeyID).value()
		f[10] = getRate(trainers, x.TrainerID).value()
		f[12] = b2f(wet)
		name := pf.Name(x.Name)
		if _, dup := rc.feats[name]; dup {
			rc.dupName[name] = true
		}
		rc.feats[name] = f
	}
}

func update(rc *race, date string, horses map[string]*horse, jockeys, trainers map[int]*rate) {
	run := starters(rc.r)
	field := len(run)
	today := dayNumber(date)
	class := ClassLevel(rc.r.ClassName())
	wet := rc.r.TrackConditionNumber >= wetFrom
	known := rc.r.TrackConditionNumber > 0
	for _, x := range run {
		if x.Position <= 0 {
			continue // didn't finish, or no result recorded
		}
		won := x.Position == 1
		if x.JockeyID > 0 {
			r := getRate(jockeys, x.JockeyID)
			r.rides++
			r.wins += b2f(won)
			jockeys[x.JockeyID] = r
		}
		if x.TrainerID > 0 {
			r := getRate(trainers, x.TrainerID)
			r.rides++
			r.wins += b2f(won)
			trainers[x.TrainerID] = r
		}
		k := horseKey(rc, x)
		h := horses[k]
		if h == nil {
			h = &horse{}
			horses[k] = h
		}
		h.day = today
		margin := 0.0
		if !won {
			margin = math.Log(1 + math.Min(math.Max(x.Margin, 0), 30))
		}
		h.margins = keepLast(append(h.margins, margin))
		pos := share(x.Position, field)
		h.lastPos = pos
		if s, ok := settledAt(x.InRun); ok {
			h.settled = keepLast(append(h.settled, share(s, field)))
		}
		if class > 0 {
			h.lastClass = class
		}
		if known {
			if wet {
				h.wetN++
				h.wetS += pos
			} else {
				h.dryN++
				h.dryS += pos
			}
		}
	}
}

func getRate(m map[int]*rate, id int) *rate {
	if id <= 0 {
		return &rate{}
	}
	r := m[id]
	if r == nil {
		r = &rate{}
		m[id] = r
	}
	return r
}

// settledAt reads the first position from an in-running string such as
// "2,2,1" or "6/5/3".
func settledAt(s string) (int, bool) {
	s = strings.TrimSpace(s)
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, err := strconv.Atoi(s[:end])
	return n, err == nil && n > 0
}

// ClassLevel puts a race class on a rough scale, so a step up or down can be
// measured: maidens 40, Class 1 to 6 at 45 to 70, benchmarks at their number,
// Listed 95, Group 3 to 1 at 100 to 110. Unknown classes give 0.
func ClassLevel(c string) float64 {
	// Split into words of letters and words of digits: "BM64" gives BM 64.
	var words []string
	cur, kind := "", 0
	for _, r := range strings.ToUpper(c) {
		k := 0
		switch {
		case r >= 'A' && r <= 'Z':
			k = 1
		case r >= '0' && r <= '9':
			k = 2
		}
		if k != kind && cur != "" {
			words = append(words, cur)
			cur = ""
		}
		if k != 0 {
			cur += string(r)
		}
		kind = k
	}
	if cur != "" {
		words = append(words, cur)
	}
	next := func(i int) int {
		if i+1 < len(words) {
			n, err := strconv.Atoi(words[i+1])
			if err == nil {
				return n
			}
		}
		return -1
	}
	level := 0.0
	for i, w := range words {
		n := next(i)
		switch w {
		case "GROUP", "GRP", "G":
			if n >= 1 && n <= 3 {
				return float64(115 - 5*n)
			}
		case "LISTED", "LR", "L":
			if w != "L" || n < 0 {
				return 95
			}
		case "MAIDEN", "MDN":
			return 40
		case "BENCHMARK", "BM", "RATING", "RST", "RS":
			if n > 0 && level == 0 {
				level = float64(n)
			}
		case "CLASS", "CL", "C":
			if n >= 1 && n <= 6 && level == 0 {
				level = float64(40 + 5*n)
			}
		}
	}
	return level
}

func keepLast(v []float64) []float64 {
	if len(v) > recent {
		return v[len(v)-recent:]
	}
	return v
}

func mean(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
