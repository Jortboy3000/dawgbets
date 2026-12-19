package pf

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const meetingsJSON = `{"statusCode":200,"status":0,"error":null,"payLoad":[
 {"meetingId":1001,"meetingDate":"2021-03-06T00:00:00","track":{"name":"Randwick","trackId":5,"location":"M","state":"NSW","country":"AUS"},"isBarrierTrial":false},
 {"meetingId":1002,"meetingDate":"2021-03-06T00:00:00","track":{"name":"Happy Valley","trackId":9,"location":"M","state":"","country":"HK"}}
]}`

const resultsJSON = `{"statusCode":200,"error":null,"payLoad":[{"meetingId":1001,"track":"Randwick","meetingDate":"2021-03-06T00:00:00","raceResults":[
 {"raceId":7,"raceNumber":1,"distance":"1200m","raceClass":"Maiden","trackConditionLabel":"Good 4","windSpeed":12,
  "runners":[{"position":1,"margin":0,"tabNo":3,"runner":"Alpha (NZ)","barrier":4,"weight":57.5,"inRun":"2,2,1","price":4.2},
             {"position":2,"margin":1.25,"tabNo":1,"runner":"Bravo","barrier":1,"weight":59,"price":3.1}]}]}]}`

func TestParse(t *testing.T) {
	ms, err := ParseMeetings([]byte(meetingsJSON))
	if err != nil || len(ms) != 2 {
		t.Fatalf("meetings: %v %d", err, len(ms))
	}
	if !ms[0].Australian() || ms[1].Australian() {
		t.Errorf("Australian: %v %v", ms[0].Australian(), ms[1].Australian())
	}
	if Day(ms[0].MeetingDate) != "2021-03-06" {
		t.Errorf("day %q", Day(ms[0].MeetingDate))
	}
	rs, err := ParseResults([]byte(resultsJSON))
	if err != nil || len(rs) != 1 || len(rs[0].Races) != 1 {
		t.Fatalf("results: %v %+v", err, rs)
	}
	race := rs[0].Races[0]
	if race.Distance.Int() != 1200 || race.ClassName() != "Maiden" || len(race.Runners) != 2 {
		t.Errorf("race %+v", race)
	}
	if x := race.Runners[0]; x.Name != "Alpha (NZ)" || x.Price != 4.2 || x.Barrier != 4 {
		t.Errorf("runner %+v", x)
	}
}

func TestFlex(t *testing.T) {
	for in, want := range map[string]int{`1200`: 1200, `"1600m"`: 1600, `null`: 0, `""`: 0} {
		var f Flex
		if err := json.Unmarshal([]byte(in), &f); err != nil {
			t.Fatal(err)
		}
		if f.Int() != want {
			t.Errorf("%s: %d, want %d", in, f.Int(), want)
		}
	}
}

func TestGetRetriesAndErrors(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("apiKey") != "secret" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v2/form/meetingslist":
			if calls == 1 {
				w.WriteHeader(500) // first try fails
				return
			}
			if r.URL.Query().Get("meetingDate") != "2021-03-06" {
				t.Errorf("date %q", r.URL.Query().Get("meetingDate"))
			}
			w.Write([]byte(meetingsJSON))
		case "/v2/form/results":
			w.Write([]byte(`{"statusCode":400,"error":"Invalid meeting","payLoad":null}`))
		}
	}))
	defer srv.Close()
	c := &Client{Key: "secret", Base: srv.URL, HTTP: srv.Client(), Retry: 0}

	body, err := c.MeetingsList("2021-03-06")
	if err != nil || calls != 2 || !strings.Contains(string(body), "Randwick") {
		t.Fatalf("meetings: %v after %d calls", err, calls)
	}
	if _, err := c.Results(1); err == nil || !strings.Contains(err.Error(), "Invalid meeting") {
		t.Errorf("envelope error: %v", err)
	}
	c.Key = "wrong"
	_, err = c.MeetingsList("2021-03-06")
	if !errors.Is(err, ErrDenied) {
		t.Errorf("want ErrDenied, got %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "wrong") {
		t.Error("error shows the key")
	}
}

func TestNetworkErrorHidesKey(t *testing.T) {
	c := &Client{Key: "topsecret", Base: "http://127.0.0.1:1", HTTP: http.DefaultClient, Retry: 0}
	_, err := c.MeetingsList("2021-03-06")
	if err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Errorf("got %v", err)
	}
}
