package main

import (
	"bufio"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Jortboy3000/dawgbets/internal/bfapi"
	"github.com/Jortboy3000/dawgbets/internal/logbook"
)

// fakeAPI stands in for Betfair: two races, one at a city track.
type fakeAPI struct {
	start      time.Time
	now        *time.Time
	logins     int
	expireOnce bool // the next call fails with an expired session
	bookCalls  int
}

func (f *fakeAPI) Login() error     { f.logins++; return nil }
func (f *fakeAPI) KeepAlive() error { return nil }

func (f *fakeAPI) Catalogues(filter map[string]any, max int) ([]bfapi.Catalogue, error) {
	if f.expireOnce {
		f.expireOnce = false
		return nil, bfapi.ErrSession
	}
	var city, country bfapi.Catalogue
	city.MarketID, city.MarketName, city.StartTime = "1.1", "R1", f.start
	city.Event.Venue = "Randwick"
	city.Runners = []bfapi.RunnerInfo{{SelectionID: 5, RunnerName: "1. Alpha", Metadata: map[string]string{"STALL_DRAW": "3"}}}
	country.MarketID, country.MarketName, country.StartTime = "1.2", "R1", f.start
	country.Event.Venue = "Scone"
	return []bfapi.Catalogue{city, country}, nil
}

func (f *fakeAPI) Books(ids []string) ([]bfapi.Book, error) {
	f.bookCalls++
	var out []bfapi.Book
	for _, id := range ids {
		b := bfapi.Book{MarketID: id, Status: "OPEN", IsDataDelayed: true}
		r := bfapi.RunnerBook{SelectionID: 5, Status: "ACTIVE", LastPriceTraded: 4.5}
		r.Ex.Back = []bfapi.PriceSize{{Price: 4.4, Size: 10}}
		r.SP.NearPrice = 4.6
		if f.now.After(f.start.Add(10 * time.Minute)) {
			b.Status = "CLOSED"
			r.Status, r.SP.ActualSP = "WINNER", 4.75
			r.Ex.Back = nil
		}
		b.Runners = []bfapi.RunnerBook{r}
		out = append(out, b)
	}
	return out, nil
}

func runCollector(t *testing.T, api *fakeAPI, from, to time.Time, all bool) []logbook.Record {
	t.Helper()
	var got []logbook.Record
	c := &collector{
		api: api, marks: []int{60, 30, 10, 5, 1}, all: all,
		write:   func(r logbook.Record) error { got = append(got, r); return nil },
		log:     func(string, ...any) {},
		markets: map[string]*tracked{}, skipped: map[string]bool{},
	}
	for now := from; !now.After(to); now = now.Add(20 * time.Second) {
		*api.now = now
		if err := c.step(now); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

func TestCollectorSavesEachMarkOnce(t *testing.T) {
	start := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	var now time.Time
	api := &fakeAPI{start: start, now: &now}
	got := runCollector(t, api, start.Add(-90*time.Minute), start.Add(30*time.Minute), false)

	kinds := map[string]int{}
	marks := map[int]int{}
	for _, r := range got {
		kinds[r.Kind]++
		if r.Kind == "prices" {
			marks[r.Mark]++
			if r.Book.MarketID != "1.1" {
				t.Errorf("country race should be skipped, got %s", r.Book.MarketID)
			}
			want := start.Add(-time.Duration(r.Mark) * time.Minute)
			if r.At.Before(want) || r.At.Sub(want) > 20*time.Second {
				t.Errorf("mark %d saved at %v, want just after %v", r.Mark, r.At, want)
			}
		}
	}
	if kinds["catalogue"] != 1 || kinds["prices"] != 5 || kinds["result"] != 1 {
		t.Errorf("records: %v", kinds)
	}
	for _, m := range []int{60, 30, 10, 5, 1} {
		if marks[m] != 1 {
			t.Errorf("mark %d saved %d times", m, marks[m])
		}
	}
	if got[len(got)-1].Kind != "result" || got[len(got)-1].Book.Status != "CLOSED" {
		t.Errorf("last record should be the result: %+v", got[len(got)-1])
	}
}

func TestCollectorAllAndLateStart(t *testing.T) {
	start := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	var now time.Time
	api := &fakeAPI{start: start, now: &now}
	// Started 6.5 minutes before the race: 60, 30 and 10 are over 3 minutes late.
	got := runCollector(t, api, start.Add(-390*time.Second), start.Add(-30*time.Second), true)
	marks := map[int]int{}
	markets := map[string]bool{}
	for _, r := range got {
		if r.Kind == "prices" {
			marks[r.Mark]++
			markets[r.Book.MarketID] = true
		}
	}
	if marks[60]+marks[30]+marks[10] != 0 || marks[5] != 2 || marks[1] != 2 {
		t.Errorf("marks saved: %v", marks)
	}
	if !markets["1.2"] {
		t.Error("-all should include country races")
	}
}

func TestCollectorLogsInAgain(t *testing.T) {
	start := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	var now time.Time
	api := &fakeAPI{start: start, now: &now, expireOnce: true}
	got := runCollector(t, api, start.Add(-61*time.Minute), start.Add(-59*time.Minute), false)
	if api.logins != 1 {
		t.Errorf("logins = %d, want 1", api.logins)
	}
	if len(got) == 0 || got[0].Kind != "catalogue" {
		t.Errorf("should carry on after logging in again: %+v", got)
	}
}

func TestDayWriter(t *testing.T) {
	dir := t.TempDir()
	w := &dayWriter{dir: dir}
	day1 := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	for _, at := range []time.Time{day1, day1.Add(time.Minute), day1.Add(24 * time.Hour)} {
		if err := w.write(logbook.Record{Kind: "prices", At: at, Mark: 5}); err != nil {
			t.Fatal(err)
		}
	}
	w.close()
	count := func(name string) int {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		n := 0
		for s := bufio.NewScanner(f); s.Scan(); n++ {
		}
		return n
	}
	if count("2026-12-20.jsonl") != 2 || count("2026-12-21.jsonl") != 1 {
		t.Error("records should go into one file per day")
	}
}

func TestParseMarksAndVenues(t *testing.T) {
	m, err := parseMarks("5, 60,1")
	if err != nil || len(m) != 3 || m[0] != 60 || m[2] != 1 {
		t.Errorf("parseMarks: %v %v", m, err)
	}
	if _, err := parseMarks("10,abc"); err == nil {
		t.Error("bad marks should be an error")
	}
	for v, want := range map[string]bool{"Randwick": true, "Royal Randwick": true, "Randwick-Kensington": true,
		"caulfield heath": true, "Moonee Valley": true, "Scone": false, "Rosehill Gardens": true, "Canterbury Park": true, "Ascot": false} {
		if isCityVenue(v) != want {
			t.Errorf("isCityVenue(%q) = %v", v, !want)
		}
	}
}

func TestCheckDetailsRuns(t *testing.T) {
	start := time.Now().Add(time.Hour)
	now := time.Now()
	if err := checkDetails(&fakeAPI{start: start, now: &now}, now); err != nil {
		t.Fatal(err)
	}
}

// Collect into files, then read them back as CSV.
func TestCollectedCSV(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	var now time.Time
	api := &fakeAPI{start: start, now: &now}
	w := &dayWriter{dir: dir}
	c := &collector{api: api, marks: []int{10, 1}, write: w.write, log: func(string, ...any) {},
		markets: map[string]*tracked{}, skipped: map[string]bool{}}
	for now = start.Add(-20 * time.Minute); now.Before(start.Add(20 * time.Minute)); now = now.Add(20 * time.Second) {
		if err := c.step(now); err != nil {
			t.Fatal(err)
		}
	}
	w.close()

	races, rep, err := logbook.Read(dir)
	if err != nil || rep.BadLines != 0 || len(races) != 1 {
		t.Fatalf("read: %v %+v %d races", err, rep, len(races))
	}
	out := filepath.Join(dir, "out.csv")
	f, _ := os.Create(out)
	n, err := writeCollected(f, races)
	f.Close()
	if err != nil || n != 1 {
		t.Fatalf("wrote %d rows: %v", n, err)
	}
	f, _ = os.Open(out)
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for i, h := range rows[0] {
		got[h] = rows[1][i]
	}
	want := map[string]string{"date": "2026-12-20", "start": "04:00", "venue": "Randwick", "market_id": "1.1",
		"cloth": "1", "name": "Alpha", "barrier": "3", "jockey": "", "ltp_10": "4.5", "back_10": "4.4",
		"lay_10": "", "sp_near_1": "4.6", "status": "WINNER", "won": "1", "bsp": "4.75", "prices_delayed": "true"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if _, ok := got["ltp_60"]; ok {
		t.Error("only marks that were collected should get columns")
	}
}
