package main

import (
	"encoding/json"
	"math"
	"math/rand"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jortboy3000/dawgbets/internal/betfair"
	"github.com/Jortboy3000/dawgbets/internal/pf"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// fakeWorld makes races from 2020 to May 2026 where a horse's chance depends
// on its ability, which the market knows, and its barrier, which the market
// ignores. The Betfair files don't have barriers; Punting Form's results do.
func fakeWorld(t *testing.T) (gob, pfDir string) {
	t.Helper()
	rng := rand.New(rand.NewSource(7))
	const horses = 600
	ability := make([]float64, horses)
	for i := range ability {
		ability[i] = rng.NormFloat64()
	}
	dir := t.TempDir()
	var races []store.Race
	meetingID := 0
	for day := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC); day.Before(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); day = day.AddDate(0, 0, 3) {
		date := day.Format("2006-01-02")
		meetingID++
		res := pf.Results{MeetingID: meetingID, Track: "Randwick", MeetingDate: date + "T00:00:00"}
		for no := 1; no <= 4; no++ {
			const field = 8
			ids := rng.Perm(horses)[:field]
			barriers := rng.Perm(field)
			score := make([]float64, field)
			mkt := make([]float64, field)
			for j, h := range ids {
				score[j] = ability[h] - 2*float64(barriers[j])/(field-1)
				mkt[j] = ability[h]
			}
			// Finishing order: draw the winner, then second from the rest, and so on.
			left := []int{0, 1, 2, 3, 4, 5, 6, 7}
			pos := make([]int, field)
			for p := 1; p <= field; p++ {
				sum := 0.0
				for _, j := range left {
					sum += math.Exp(score[j])
				}
				u := rng.Float64() * sum
				k := len(left) - 1
				for i, j := range left {
					if u -= math.Exp(score[j]); u <= 0 {
						k = i
						break
					}
				}
				pos[left[k]] = p
				left = append(left[:k], left[k+1:]...)
			}
			sum := 0.0
			for _, v := range mkt {
				sum += math.Exp(v)
			}
			race := store.Race{Date: date, Track: "Randwick", State: "NSW", RaceNo: no, Distance: 1200}
			pr := pf.Race{RaceNumber: no, Distance: "1200", TrackConditionNumber: 4}
			for j, h := range ids {
				price := 1 / (math.Exp(mkt[j]) / sum * 0.95)
				name := "HORSE " + strconv.Itoa(h)
				race.Runners = append(race.Runners, betfair.Runner{Date: date, Track: "Randwick", State: "NSW", RaceNo: no,
					Name: name, TabNumber: j + 1, BackAtOff: price, BSP: price, Won: pos[j] == 1, Placed: pos[j] <= 3, InMin: price})
				pr.Runners = append(pr.Runners, pf.Runner{Position: pos[j], Margin: float64(pos[j]-1) * 0.8, TabNo: j + 1,
					Name: name, RunnerID: h + 1, Barrier: barriers[j] + 1, Weight: 57, JockeyID: 1 + rng.Intn(30), TrainerID: 1 + rng.Intn(30)})
			}
			races = append(races, race)
			res.Races = append(res.Races, pr)
		}
		write := func(name string, payload any) {
			b, err := json.Marshal(map[string]any{"statusCode": 200, "payLoad": payload})
			if err != nil {
				t.Fatal(err)
			}
			if err := writeFileAtomic(filepath.Join(dir, "pf", name), b); err != nil {
				t.Fatal(err)
			}
		}
		write("meetings/"+date+".json", []pf.Meeting{{MeetingID: meetingID, MeetingDate: date, Track: pf.Track{Name: "Randwick", State: "NSW", Country: "AUS"}}})
		write("results/"+strconv.Itoa(meetingID)+".json", []pf.Results{res})
	}
	sort.SliceStable(races, func(i, j int) bool { return races[i].Date < races[j].Date })
	gob = filepath.Join(dir, "races.gob")
	if err := store.Save(gob, races); err != nil {
		t.Fatal(err)
	}
	return gob, filepath.Join(dir, "pf")
}

func lineValue(t *testing.T, out, label string) float64 {
	t.Helper()
	m := regexp.MustCompile(regexp.QuoteMeta(label) + `\s+([0-9.]+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no %q line in:\n%s", label, out)
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	return v
}

func TestTrainWithPuntingForm(t *testing.T) {
	if testing.Short() {
		t.Skip("fits several models")
	}
	gob, pfDir := fakeWorld(t)
	modelPath := filepath.Join(filepath.Dir(gob), "model.json")
	out := captureStdout(t, func() {
		if err := train([]string{"-in", gob, "-pf", pfDir, "-out", modelPath, "-states", "NSW"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "have a result for every runner (100.0%)") {
		t.Errorf("coverage line missing:\n%s", out)
	}
	base := lineValue(t, out, "blend, Betfair features only")
	with := lineValue(t, out, "blend: form + scheduled start")
	market := lineValue(t, out, "market at scheduled start")
	if !(with < base-0.01 && with < market-0.01) {
		t.Errorf("Punting Form should find the barrier effect: with %.4f, Betfair only %.4f, market %.4f\n%s", with, base, market, out)
	}
	if !regexp.MustCompile(`-\d\.\d+\s+barrier\s`).MatchString(out) {
		t.Errorf("barrier weight should be the biggest negative:\n%s", out)
	}

	// explain reads the same features back, for the first test-period race.
	races, err := store.Load(gob)
	if err != nil {
		t.Fatal(err)
	}
	date := ""
	for _, r := range races {
		if r.Date >= testFrom {
			date = r.Date
			break
		}
	}
	out = captureStdout(t, func() {
		if err := explain([]string{"-in", gob, "-model", modelPath, "-date", date, "-track", "Randwick", "-race", "1"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "barrier (share of field)") {
		t.Errorf("explain doesn't mention the barrier:\n%s", out)
	}
}
