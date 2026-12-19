package form

import (
	"math"
	"testing"

	"github.com/Jortboy3000/dawgbets/internal/betfair"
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

// Two races for the same horse: the second race's features must come only
// from the first, and the first race must know nothing.
func TestBuildUsesOnlyEarlierRaces(t *testing.T) {
	races := []store.Race{
		{Date: "2025-01-01", Track: "Randwick", Distance: 1200, Runners: []betfair.Runner{
			{SelectionID: "A1", Name: "Alpha", TabNumber: 1, BSP: 2.0, Won: false, Placed: true, InMin: 1.5},
			{SelectionID: "B1", Name: "Bravo", TabNumber: 2, BSP: 2.0, Won: true, Placed: true, InMin: 1.01},
		}},
		{Date: "2025-01-31", Track: "Randwick", Distance: 1400, Runners: []betfair.Runner{
			// Same horse, new selection id (as Betfair does), name in other case.
			{SelectionID: "A2", Name: "ALPHA ", TabNumber: 4, BSP: 3.0, Won: true},
			{SelectionID: "C1", Name: "Charlie", TabNumber: 2, BSP: 1.5},
		}},
	}
	f := Build(races)

	first := f[0][0]
	if first[idx("first_start")] != 1 || first[idx("runs")] != 0 {
		t.Fatalf("first race should have no history: %v", first)
	}
	a := f[1][0]
	checks := map[string]float64{
		"first_start":     0,
		"days_since":      math.Log(30),
		"runs":            math.Log(2),
		"last_won":        0,
		"last_placed":     1,
		"close_call":      1,             // lost after trading 1.5
		"last_mkt_chance": math.Log(0.5), // BSP 2.0 in a two-horse 100% book
		"beat_market":     (0 - 0.5) / 6,
		"place_rate":      2.0 / 4,
		"distance_change": math.Log(1400.0 / 1200),
		"track_before":    1,
		"track_won":       0,
		"saddlecloth":     math.Log(4),
	}
	for name, want := range checks {
		if got := a[idx(name)]; math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	if f[1][1][idx("first_start")] != 1 {
		t.Error("horse C has no history and should be a first starter")
	}
}

// An NZ horse with the same name is a different horse, and a gap of more
// than two years starts the history over.
func TestKeyAndReset(t *testing.T) {
	runner := func(name string) []betfair.Runner {
		return []betfair.Runner{{Name: name, TabNumber: 1, BSP: 2.0}, {Name: "Other", TabNumber: 2, BSP: 2.0}}
	}
	races := []store.Race{
		{Date: "2021-01-01", State: "NSW", Runners: runner("Alpha")},
		{Date: "2021-02-01", State: "NZ", Runners: runner("Alpha")},  // NZ Alpha: new horse
		{Date: "2021-03-01", State: "VIC", Runners: runner("Alpha")}, // AU Alpha's second run
		{Date: "2024-01-01", State: "NSW", Runners: runner("Alpha")}, // 3 years later: start over
	}
	f := Build(races)
	first := idx("first_start")
	if f[1][0][first] != 1 {
		t.Error("NZ horse should not share the Australian horse's history")
	}
	if f[2][0][first] != 0 || f[2][0][idx("runs")] != math.Log(2) {
		t.Errorf("Australian horse's second run should see 1 earlier run: %v", f[2][0])
	}
	if f[3][0][first] != 1 {
		t.Error("history should start over after more than two years")
	}
}

func TestScaler(t *testing.T) {
	rows := make([][]float64, 4)
	for i := range rows {
		rows[i] = make([]float64, len(Names))
		rows[i][0] = float64(i) // 0,1,2,3: mean 1.5
	}
	s := FitScaler(rows)
	if math.Abs(s.Mean[0]-1.5) > 1e-12 {
		t.Fatalf("mean %v", s.Mean[0])
	}
	if got := s.Apply(rows[3])[0]; math.Abs(got-1.5/math.Sqrt(1.25)) > 1e-12 {
		t.Fatalf("scaled %v", got)
	}
}
