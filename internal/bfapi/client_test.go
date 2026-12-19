package bfapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeBetfair answers like Betfair does, from the formats in its docs.
func fakeBetfair(t *testing.T, apiReply string) (*Client, *httptest.Server) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Application") != "KEY" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("login headers wrong: %v", r.Header)
		}
		r.ParseForm()
		if r.Form.Get("username") == "me" && r.Form.Get("password") == "pw" {
			io.WriteString(w, `{"token":"TOKEN","product":"KEY","status":"SUCCESS","error":""}`)
			return
		}
		io.WriteString(w, `{"token":"","product":"KEY","status":"FAIL","error":"INVALID_USERNAME_OR_PASSWORD"}`)
	})
	mux.HandleFunc("/api/keepAlive", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Authentication") != "TOKEN" {
			io.WriteString(w, `{"token":"","status":"FAIL","error":"NO_SESSION"}`)
			return
		}
		io.WriteString(w, `{"token":"TOKEN","status":"SUCCESS","error":""}`)
	})
	mux.HandleFunc("/rpc", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Application") != "KEY" || r.Header.Get("X-Authentication") != "TOKEN" {
			t.Errorf("api headers wrong: %v", r.Header)
		}
		var req struct {
			JSONRPC string         `json:"jsonrpc"`
			Method  string         `json:"method"`
			Params  map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.JSONRPC != "2.0" || !strings.HasPrefix(req.Method, "SportsAPING/v1.0/") {
			t.Errorf("bad request: %+v %v", req, err)
		}
		io.WriteString(w, apiReply)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := New("KEY", "me", "pw")
	c.LoginURL = srv.URL + "/api/"
	c.APIURL = srv.URL + "/rpc"
	return c, srv
}

func TestLogin(t *testing.T) {
	c, _ := fakeBetfair(t, `{}`)
	if err := c.KeepAlive(); !errors.Is(err, ErrSession) {
		t.Errorf("keepAlive before login: %v", err)
	}
	if err := c.Login(); err != nil {
		t.Fatal(err)
	}
	if err := c.KeepAlive(); err != nil {
		t.Errorf("keepAlive: %v", err)
	}

	c.Password = "wrong"
	err := c.Login()
	if err == nil || !strings.Contains(err.Error(), "INVALID_USERNAME_OR_PASSWORD") || !strings.Contains(err.Error(), "BF_PASSWORD") {
		t.Errorf("want a clear login error, got %v", err)
	}
	if strings.Contains(err.Error(), "TOKEN") {
		t.Error("error must not show the session token")
	}
}

const catalogueReply = `{"jsonrpc":"2.0","result":[{"marketId":"1.250000001","marketName":"R7 1600m Hcap",
"marketStartTime":"2026-12-20T04:15:00.000Z","totalMatched":1234.5,
"description":{"marketType":"WIN","raceType":"Flat"},
"event":{"id":"35000001","name":"Rand (AUS) 20th Dec","countryCode":"AU","timezone":"Australia/Sydney","venue":"Randwick"},
"runners":[{"selectionId":111,"runnerName":"1. Fast Horse","handicap":0,"sortPriority":1,
 "metadata":{"STALL_DRAW":"7","JOCKEY_NAME":"J Smith","TRAINER_NAME":"T Jones","WEIGHT_VALUE":"58.5","FORM":"x123"}},
 {"selectionId":222,"runnerName":"12. Slow Horse","handicap":0,"sortPriority":2,"metadata":{"STALL_DRAW":"1"}}]}],"id":1}`

func TestCatalogues(t *testing.T) {
	c, _ := fakeBetfair(t, catalogueReply)
	if _, err := c.Catalogues(nil, 10); !errors.Is(err, ErrSession) {
		t.Errorf("call before login should be ErrSession, got %v", err)
	}
	c.Login()
	cats, err := c.Catalogues(RaceFilter(time.Now(), time.Now().Add(time.Hour), nil), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cats) != 1 {
		t.Fatalf("got %d markets", len(cats))
	}
	m := cats[0]
	if m.Event.Venue != "Randwick" || m.Description.MarketType != "WIN" || m.StartTime.Hour() != 4 || m.StartTime.Minute() != 15 {
		t.Errorf("market read wrong: %+v", m)
	}
	r := m.Runners[0]
	if r.Name() != "Fast Horse" || m.Runners[1].Name() != "Slow Horse" {
		t.Errorf("names: %q %q", r.Name(), m.Runners[1].Name())
	}
	if r.Metadata["STALL_DRAW"] != "7" || r.Metadata["JOCKEY_NAME"] != "J Smith" || r.Metadata["WEIGHT_VALUE"] != "58.5" {
		t.Errorf("metadata: %v", r.Metadata)
	}
}

func TestBooks(t *testing.T) {
	c, _ := fakeBetfair(t, `{"jsonrpc":"2.0","result":[{"marketId":"1.250000001","isMarketDataDelayed":true,
"status":"CLOSED","inplay":false,"totalMatched":0,"runners":[
{"selectionId":111,"status":"WINNER","lastPriceTraded":4.2,"sp":{"actualSP":4.35},"ex":{"availableToBack":[{"price":4.1,"size":20}],"availableToLay":[]}},
{"selectionId":222,"status":"LOSER","lastPriceTraded":10,"sp":{"actualSP":11.2}}]}],"id":1}`)
	c.Login()
	books, err := c.Books([]string{"1.250000001"})
	if err != nil {
		t.Fatal(err)
	}
	b := books[0]
	if !b.IsDataDelayed || b.Status != "CLOSED" || b.Runners[0].Status != "WINNER" || b.Runners[0].SP.ActualSP != 4.35 || b.Runners[0].Ex.Back[0].Price != 4.1 {
		t.Errorf("book read wrong: %+v", b)
	}
}

func TestAPIErrors(t *testing.T) {
	c, _ := fakeBetfair(t, `{"jsonrpc":"2.0","error":{"code":-32099,"message":"ANGX-0003",
"data":{"APINGException":{"errorCode":"INVALID_SESSION_INFORMATION","errorDetails":"","requestUUID":"x"},"exceptionname":"APINGException"}},"id":1}`)
	c.Login()
	if _, err := c.Books([]string{"1.1"}); !errors.Is(err, ErrSession) {
		t.Errorf("want ErrSession, got %v", err)
	}

	c, _ = fakeBetfair(t, `{"jsonrpc":"2.0","error":{"code":-32099,"message":"ANGX-0001",
"data":{"APINGException":{"errorCode":"TOO_MUCH_DATA","errorDetails":"too big"},"exceptionname":"APINGException"}},"id":1}`)
	c.Login()
	_, err := c.Books([]string{"1.1"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "TOO_MUCH_DATA" {
		t.Errorf("want TOO_MUCH_DATA, got %v", err)
	}
}

func TestRaceFilter(t *testing.T) {
	from := time.Date(2026, 12, 20, 10, 0, 0, 0, time.FixedZone("AEDT", 11*3600))
	f := RaceFilter(from, from.Add(time.Hour), []string{"Randwick"})
	times := f["marketStartTime"].(map[string]string)
	if times["from"] != "2026-12-19T23:00:00Z" {
		t.Errorf("times should be sent in UTC: %v", times)
	}
	if f["venues"] == nil || f["eventTypeIds"].([]string)[0] != "7" {
		t.Errorf("filter: %v", f)
	}
	if _, ok := RaceFilter(from, from, nil)["venues"]; ok {
		t.Error("no venues given should mean no venue filter")
	}
}
