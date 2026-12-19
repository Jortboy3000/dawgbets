package stream

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testdata/1.100000001 is a made-up race in Betfair's stream format:
// three runners, Late Mail scratched 20 minutes out, the race jumping 30
// seconds late, one price update after the jump (which must be ignored),
// and Red Kelpie winning. The .bz2 file is the same, compressed.

var scheduled = time.Date(2025, 12, 31, 8, 0, 0, 0, time.UTC)

func checkMarket(t *testing.T, m *Market) {
	t.Helper()
	if m.MarketID != "1.100000001" || m.Venue != "Flemington" || m.Country != "AU" ||
		m.MarketType != "WIN" || m.EventTypeID != "7" || m.Name != "R7 1100m Hcap" {
		t.Fatalf("market details wrong: %+v", m)
	}
	if !m.Scheduled.Equal(scheduled) {
		t.Fatalf("scheduled %v, want %v", m.Scheduled, scheduled)
	}
	if want := scheduled.Add(30 * time.Second); !m.WentInPlay.Equal(want) {
		t.Fatalf("went in-play %v, want %v", m.WentInPlay, want)
	}
	if len(m.Runners) != 3 {
		t.Fatalf("got %d runners, want 3", len(m.Runners))
	}
	kelpie, heeler, mail := m.Runners[0], m.Runners[1], m.Runners[2]
	if kelpie.Name != "1. Red Kelpie" || kelpie.Status != "WINNER" || kelpie.BSP != 2.5 {
		t.Fatalf("Red Kelpie wrong: %+v", kelpie)
	}
	if heeler.Status != "LOSER" || heeler.BSP != 3.9 {
		t.Fatalf("Blue Heeler wrong: %+v", heeler)
	}
	if mail.Status != "REMOVED" {
		t.Fatalf("Late Mail should be scratched: %+v", mail)
	}

	// Prices at set times before the scheduled start.
	cases := []struct {
		r       *Runner
		minutes int
		want    float64
		ok      bool
	}{
		{kelpie, 90, 0, false}, // nothing traded yet
		{kelpie, 60, 3.0, true},
		{kelpie, 30, 2.8, true},
		{kelpie, 10, 2.6, true},
		{kelpie, 1, 2.5, true},
		{heeler, 30, 3.5, true}, // no trade since 61 minutes out
		{heeler, 5, 4.0, true},
	}
	for _, c := range cases {
		got, ok := c.r.PriceAt(scheduled.Add(-time.Duration(c.minutes) * time.Minute))
		if ok != c.ok || got != c.want {
			t.Errorf("%s at %d min: got %v %v, want %v %v", c.r.Name, c.minutes, got, ok, c.want, c.ok)
		}
	}
	// The in-play trade at 1.2 must not count.
	if last, _ := kelpie.Last(); last != 2.5 {
		t.Errorf("last price before the jump %v, want 2.5 (in-play prices must be ignored)", last)
	}
}

func TestReadPlainFile(t *testing.T) {
	var got []*Market
	err := Walk("testdata/1.100000001", func(m *Market) error { got = append(got, m); return nil }, nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d markets, err %v", len(got), err)
	}
	checkMarket(t, got[0])
}

func TestReadBz2File(t *testing.T) {
	var got []*Market
	err := Walk("testdata/1.100000001.bz2", func(m *Market) error { got = append(got, m); return nil }, nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d markets, err %v", len(got), err)
	}
	checkMarket(t, got[0])
}

// A .tar download laid out like Betfair's, with a damaged file and a file
// that isn't a market mixed in.
func TestReadTar(t *testing.T) {
	plain, _ := os.ReadFile("testdata/1.100000001")
	packed, _ := os.ReadFile("testdata/1.100000001.bz2")
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(name string, data []byte) {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg})
		tw.Write(data)
	}
	add("BASIC/2025/Dec/31/35097807/1.100000001.bz2", packed)
	add("BASIC/2025/Dec/31/35097807/1.100000002", []byte("{not json\n"))
	add("BASIC/readme.txt", []byte("hello"))
	add("BASIC/2025/Dec/31/35097807/1.100000003", plain)
	tw.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "data.tar")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []*Market
	var bad []string
	err := Walk(dir, func(m *Market) error { got = append(got, m); return nil },
		func(name string, err error) { bad = append(bad, name) })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d markets, want 2", len(got))
	}
	for _, m := range got {
		checkMarket(t, m)
	}
	if len(bad) != 1 || filepath.Base(bad[0]) != "1.100000002" {
		t.Fatalf("damaged files reported: %v", bad)
	}
}
