package pfform

import (
	"math"
	"testing"

	"github.com/Jortboy3000/dawgbets/internal/betfair"
	"github.com/Jortboy3000/dawgbets/internal/pf"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

func idx(name string) int {
	for i, n := range Names {
		if n == name {
			return i
		}
	}
	panic(name)
}

func runner(name string, id, pos, barrier, jockey int, margin, weight float64, inRun string) pf.Runner {
	return pf.Runner{Name: name, RunnerID: id, Position: pos, Barrier: barrier, JockeyID: jockey, TrainerID: 100 + jockey,
		Margin: margin, Weight: weight, InRun: inRun}
}

// Day 1: Alpha wins R1 (jockey 1), then jockey 1 rides Charlie in R2.
// Day 2: Alpha runs again, wet track, up in class.
func sample() pf.Saved {
	d1 := pf.Results{MeetingID: 1, MeetingDate: "2024-01-06T00:00:00", Races: []pf.Race{
		{RaceNumber: 1, Distance: "1200", Class: "BM64", TrackConditionNumber: 4, Runners: []pf.Runner{
			runner("Alpha (NZ)", 11, 1, 1, 1, 0, 58, "1,1,1"),
			runner("Bravo", 12, 2, 4, 2, 2.5, 56, "4,4,2"),
			runner("Scratched", 13, 0, 0, 0, 0, 0, ""),
		}},
		{RaceNumber: 2, Distance: "1600", Class: "Maiden", TrackConditionNumber: 4, Runners: []pf.Runner{
			runner("Charlie", 14, 1, 2, 1, 0, 57, ""),
			runner("Delta", 15, 2, 1, 3, 1, 57, ""),
		}},
	}}
	d2 := pf.Results{MeetingID: 2, MeetingDate: "2024-03-20T00:00:00", Races: []pf.Race{
		{RaceNumber: 3, Distance: "1400", Class: "Benchmark 78", TrackConditionNumber: 8, Runners: []pf.Runner{
			runner("Alpha", 11, 2, 3, 1, 0.5, 59, "2,2,2"),
			runner("Echo", 16, 1, 1, 2, 0, 55, "1,1,1"),
		}},
	}}
	return pf.Saved{Meetings: []pf.Results{d2, d1}, State: map[int]string{1: "NSW", 2: "VIC"}}
}

func betfairRaces() []store.Race {
	mk := func(date string, no int, names ...string) store.Race {
		r := store.Race{Date: date, RaceNo: no}
		for _, n := range names {
			r.Runners = append(r.Runners, betfair.Runner{Name: n})
		}
		return r
	}
	return []store.Race{
		mk("2024-01-06", 1, "ALPHA", "BRAVO"),
		mk("2024-01-06", 2, "CHARLIE", "DELTA"),
		mk("2024-03-20", 3, "ALPHA", "ECHO"),
		mk("2024-03-20", 4, "GHOST"),
	}
}

func TestBuild(t *testing.T) {
	res := Build(betfairRaces(), sample())
	if !res.Matched[0] || !res.Matched[1] || !res.Matched[2] || res.Matched[3] {
		t.Fatalf("matched %v", res.Matched)
	}
	if res.Runners != 7 || res.MatchedRunners != 6 {
		t.Errorf("runners %d matched %d", res.Runners, res.MatchedRunners)
	}
	first := res.Feats[0][0] // Alpha, first start
	if first[idx("pf_no_history")] != 1 || first[idx("last_margin")] != 0 {
		t.Errorf("first start %v", first)
	}
	// Field of 2 starters (the scratched runner doesn't count): barrier 1 is 0, 4 is 1.
	if first[idx("barrier")] != 0 || res.Feats[0][1][idx("barrier")] != 1 {
		t.Errorf("barriers %v %v", first[idx("barrier")], res.Feats[0][1][idx("barrier")])
	}
	if first[idx("barrier_sprint")] != 0 || res.Feats[0][1][idx("barrier_sprint")] != 1 {
		t.Error("barrier_sprint should copy barrier in a 1200 m race")
	}
	if first[idx("weight")] != 1 {
		t.Errorf("weight above average %v", first[idx("weight")])
	}

	// No same-day leak: jockey 1 won R1, but in R2 his rate is still the prior.
	prior := math.Log(priorRate)
	if got := res.Feats[1][0][idx("jockey_rate")]; math.Abs(got-prior) > 1e-12 {
		t.Errorf("jockey rate in R2 %v, want prior %v", got, prior)
	}

	again := res.Feats[2][0] // Alpha, second start
	if again[idx("pf_no_history")] != 0 || again[idx("last_position")] != 0 || again[idx("last_margin")] != 0 {
		t.Errorf("second start %v", again)
	}
	if again[idx("settled")] != 0 || again[idx("first_up")] != 1 {
		t.Errorf("settled %v first_up %v", again[idx("settled")], again[idx("first_up")])
	}
	if again[idx("class_change")] != 1.4 || again[idx("wet_today")] != 1 {
		t.Errorf("class change %v wet %v", again[idx("class_change")], again[idx("wet_today")])
	}
	// Jockey 1 now has 2 rides and 2 wins.
	want := math.Log((2 + priorRate*priorRides) / (2 + priorRides))
	if got := again[idx("jockey_rate")]; math.Abs(got-want) > 1e-12 {
		t.Errorf("jockey rate %v want %v", got, want)
	}
	// Bravo was beaten 2.5 lengths; check through a fresh run on day 2.
	s := sample()
	s.Meetings[0].Races[0].Runners = append(s.Meetings[0].Races[0].Runners, runner("Bravo", 12, 3, 2, 2, 4, 56, ""))
	bf := betfairRaces()
	bf[2].Runners = append(bf[2].Runners, betfair.Runner{Name: "BRAVO"})
	b := Build(bf, s).Feats[2][2]
	if math.Abs(b[idx("last_margin")]-math.Log(3.5)) > 1e-12 || b[idx("last_position")] != 1 {
		t.Errorf("Bravo %v", b)
	}
}

// Changing what happens later must not change earlier features.
func TestNoLookAhead(t *testing.T) {
	a := Build(betfairRaces(), sample())
	s := sample()
	s.Meetings[0].Races[0].Runners[0].Position = 2 // Alpha loses on day 2
	s.Meetings[0].Races[0].Runners[1].Position = 1
	b := Build(betfairRaces(), s)
	for i := 0; i < 3; i++ {
		for j := range a.Feats[i] {
			for k := range a.Feats[i][j] {
				if a.Feats[i][j][k] != b.Feats[i][j][k] {
					t.Errorf("race %d runner %d feature %s changed", i, j, Names[k])
				}
			}
		}
	}
}

func TestDuplicateNamesNotGuessed(t *testing.T) {
	s := sample()
	// A second meeting the same day with a race 1 that also has an Alpha.
	s.Meetings = append(s.Meetings, pf.Results{MeetingID: 3, MeetingDate: "2024-01-06", Races: []pf.Race{
		{RaceNumber: 1, Runners: []pf.Runner{runner("Alpha", 99, 1, 1, 5, 0, 57, "")}}}})
	res := Build(betfairRaces(), s)
	if res.Matched[0] || res.Feats[0][0] != nil || res.Feats[0][1] == nil {
		t.Errorf("Alpha should be unmatched, Bravo matched: %v", res.Feats[0])
	}
}

func TestClassLevel(t *testing.T) {
	for in, want := range map[string]float64{
		"BM64": 64, "Benchmark 78": 78, "Maiden": 40, "MDN": 40, "Class 1": 45, "CL3": 55,
		"Group 1": 110, "G3": 100, "Listed": 95, "LR": 95, "Open": 0, "": 0, "RST 64": 64,
	} {
		if got := ClassLevel(in); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestSettledAt(t *testing.T) {
	for in, want := range map[string]int{"2,2,1": 2, "6/5/3": 6, " 10 ": 10, "": 0, "x": 0} {
		got, ok := settledAt(in)
		if got != want || ok != (want > 0) {
			t.Errorf("%q: %d %v", in, got, ok)
		}
	}
}

func TestDayNumber(t *testing.T) {
	if d := dayNumber("2024-03-01") - dayNumber("2024-02-28"); d != 2 {
		t.Errorf("leap year gap %d", d)
	}
	if d := dayNumber("2025-01-01") - dayNumber("2024-01-01"); d != 366 {
		t.Errorf("year %d", d)
	}
}
