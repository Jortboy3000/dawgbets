package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jortboy3000/dawgbets/internal/betfair"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// Runs dawg moves on the made-up stream race, with a matching race from
// the price CSVs, and checks the comparison table.
func TestMovesComparesWithRaces(t *testing.T) {
	dir := t.TempDir()
	racesPath := filepath.Join(dir, "races.gob")
	races := []store.Race{{
		MarketID: "1.100000001", Date: "2025-12-31", Track: "Flemington",
		Runners: []betfair.Runner{
			{SelectionID: "11", Name: "Red Kelpie", BSP: 2.5, Won: true},
			{SelectionID: "22", Name: "Blue Heeler", BSP: 3.9},
		},
	}}
	if err := store.Save(racesPath, races); err != nil {
		t.Fatal(err)
	}

	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	err := moves([]string{
		"-stream", "../../internal/stream/testdata/1.100000001",
		"-out", filepath.Join(dir, "moves.csv"),
		"-races", racesPath,
	})
	w.Close()
	os.Stdout = stdout
	out, _ := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, "matched to races from dawg load: 1 ") {
		t.Fatalf("race not matched:\n%s", text)
	}
	// Expected values, worked out by hand:
	// 60 min out, prices 3.0 and 3.5: Red Kelpie's fair chance is
	// (1/3)/(1/3+1/3.5) = 0.5385, so log-loss −ln 0.5385 = 0.6190; the gap to
	// BSP is √(3.0/2.5 × 3.5/3.9) − 1 = +3.77%.
	// Last before the jump, 2.5 and 4.0: chance 0.6154, log-loss 0.4855;
	// gap √(2.5/2.5 × 4.0/3.9) − 1 = +1.27%.
	want := map[string][]string{
		"60 min before":    {"1", "0.6190", "+3.77%"},
		"last before jump": {"1", "0.4855", "+1.27%"},
		"BSP":              {"1"},
	}
	for label, fields := range want {
		found := false
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, label+" ") {
				continue
			}
			found = true
			got := strings.Fields(strings.TrimPrefix(line, label))
			for i, f := range fields {
				if i >= len(got) || got[i] != f {
					t.Errorf("%s: got %v, want %v", label, got, fields)
					break
				}
			}
		}
		if !found {
			t.Errorf("no line for %q:\n%s", label, text)
		}
	}
}
