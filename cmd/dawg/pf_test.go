package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jortboy3000/dawgbets/internal/betfair"
	"github.com/Jortboy3000/dawgbets/internal/pf"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// fakePF serves two days: Randwick on the 6th (resulted), and on the 7th
// Hong Kong plus a Scone meeting with no results yet.
func fakePF(t *testing.T) (*pf.Client, *map[string]int) {
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		calls[r.URL.Path]++
		switch r.URL.Path {
		case "/v2/form/meetingslist":
			switch q.Get("meetingDate") {
			case "2021-03-06":
				fmt.Fprint(w, `{"statusCode":200,"payLoad":[{"meetingId":11,"meetingDate":"2021-03-06T00:00:00","track":{"name":"Randwick","location":"M","state":"NSW","country":"AUS"}},
					{"meetingId":12,"meetingDate":"2021-03-06T00:00:00","isBarrierTrial":true,"track":{"name":"Randwick","state":"NSW","country":"AUS"}}]}`)
			case "2021-03-07":
				fmt.Fprint(w, `{"statusCode":200,"payLoad":[{"meetingId":21,"track":{"name":"Sha Tin","country":"HK"}},
					{"meetingId":22,"meetingDate":"2021-03-07T00:00:00","track":{"name":"Scone","state":"NSW","country":"AUS"}}]}`)
			default:
				fmt.Fprint(w, `{"statusCode":200,"payLoad":[]}`)
			}
		case "/v2/form/results":
			switch q.Get("meetingId") {
			case "11":
				fmt.Fprint(w, `{"statusCode":200,"payLoad":[{"meetingId":11,"track":"Royal Randwick","meetingDate":"2021-03-06T00:00:00","raceResults":[
					{"raceNumber":1,"distance":1200,"runners":[
					 {"position":1,"tabNo":3,"runner":"Alpha (NZ)","price":4.2},
					 {"position":2,"tabNo":1,"runner":"O'Bravo","price":3.1},
					 {"position":3,"tabNo":2,"runner":"Charlie","price":9}]}]}]}`)
			case "22":
				fmt.Fprint(w, `{"statusCode":200,"payLoad":[{"meetingId":22,"raceResults":[{"raceNumber":1,"runners":[{"position":0,"runner":"Delta"}]}]}]}`)
			default:
				t.Errorf("results asked for meeting %s", q.Get("meetingId"))
			}
		}
	}))
	t.Cleanup(srv.Close)
	return &pf.Client{Key: "k", Base: srv.URL, HTTP: srv.Client()}, &calls
}

func TestPFDownloadResumes(t *testing.T) {
	c, calls := fakePF(t)
	dir := t.TempDir()
	quiet := func(string, ...any) {}
	if err := runPFDownload(c, dir, "2021-03-06", "2021-03-07", 0, quiet); err != nil {
		t.Fatal(err)
	}
	if (*calls)["/v2/form/meetingslist"] != 2 || (*calls)["/v2/form/results"] != 2 {
		t.Fatalf("first run calls %v", *calls)
	}
	for _, f := range []string{"meetings/2021-03-06.json", "meetings/2021-03-07.json", "results/11.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "results", "22.json")); err == nil {
		t.Error("saved a meeting with no results")
	}
	// Second run: lists and Randwick come from disk; only Scone is asked again.
	if err := runPFDownload(c, dir, "2021-03-06", "2021-03-07", 0, quiet); err != nil {
		t.Fatal(err)
	}
	if (*calls)["/v2/form/meetingslist"] != 2 || (*calls)["/v2/form/results"] != 3 {
		t.Errorf("second run calls %v", *calls)
	}
}

func TestPFCheck(t *testing.T) {
	c, _ := fakePF(t)
	out := captureStdout(t, func() {
		if err := runPFCheck(c, "2021-03-06"); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"1 in Australia", "1 races, 3 runners, 3 with", "past results are available", "Alpha (NZ)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestPFName(t *testing.T) {
	for in, want := range map[string]string{"Alpha (NZ)": "ALPHA", "O'Bravo": "OBRAVO", "  st. kilda  ": "STKILDA", "Gr8 One": "GR8ONE"} {
		if got := pf.Name(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestPFMatch(t *testing.T) {
	c, _ := fakePF(t)
	dir := t.TempDir()
	if err := runPFDownload(c, dir, "2021-03-06", "2021-03-07", 0, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	runs, err := loadPF(dir)
	if err != nil || len(runs) != 3 || runs[0].State != "NSW" || runs[0].Date != "2021-03-06" {
		t.Fatalf("loadPF: %v %+v", err, runs)
	}
	mk := func(names ...string) []betfair.Runner {
		var rs []betfair.Runner
		for _, n := range names {
			rs = append(rs, betfair.Runner{Name: n})
		}
		return rs
	}
	races := []store.Race{
		{Date: "2021-03-06", Track: "Randwick", State: "NSW", RaceNo: 1, Runners: mk("ALPHA", "O BRAVO", "Echo")},
		{Date: "2025-01-01", Track: "Flemington", State: "VIC", RaceNo: 1, Runners: mk("ZULU")}, // outside the dates
	}
	out := captureStdout(t, func() { reportPFMatch(runs, races) })
	for _, want := range []string{"NSW         2 of        3   66.7%", "NSW Randwick", "Echo", "1 Punting Form finishers have no Betfair runner"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "VIC") {
		t.Errorf("counted a race outside the dates:\n%s", out)
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	f()
	w.Close()
	os.Stdout = old
	return <-done
}
