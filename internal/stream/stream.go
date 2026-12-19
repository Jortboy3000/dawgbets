// Package stream reads Betfair's historical stream files: recordings of the
// live price feed, downloaded from historicdata.betfair.com.
//
// Each market (one race's win market) is a file of JSON messages, one per
// line. Downloads come as a .tar archive full of .bz2-compressed market
// files. Two kinds of message matter here:
//
//   - marketDefinition: the race details, its scheduled start, whether it
//     has gone in-play, and each runner's status (ACTIVE, REMOVED for a
//     scratching, WINNER, LOSER). It is resent in full whenever it changes.
//   - rc (runner change): price updates. In the free BASIC files this is the
//     last traded price ("ltp"), at most once a minute.
//
// Everything here uses Go's standard library only.
package stream

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/bzip2"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Point is one traded price at one moment.
type Point struct {
	At    time.Time
	Price float64
}

// Runner is one horse in a market.
type Runner struct {
	SelectionID string
	Name        string  // e.g. "1. Sea Poem"
	Status      string  // final status: WINNER, LOSER, REMOVED, ...
	BSP         float64 // 0 if the file doesn't say
	Prices      []Point // traded prices before the race went in-play, in time order
}

// Market is one race's win market, built from all its messages.
type Market struct {
	MarketID    string
	EventTypeID string // 7 is horse racing
	Country     string // e.g. AU
	MarketType  string // e.g. WIN
	Venue       string // track
	Name        string // e.g. "R7 1100m Hcap"
	Scheduled   time.Time
	WentInPlay  time.Time // first moment it was in-play; zero if never
	Runners     []*Runner // in the order first seen
	bySelection map[string]*Runner
}

// PriceAt returns the last price traded at or before t, and false if none.
func (r *Runner) PriceAt(t time.Time) (float64, bool) {
	i := sort.Search(len(r.Prices), func(i int) bool { return r.Prices[i].At.After(t) })
	if i == 0 {
		return 0, false
	}
	return r.Prices[i-1].Price, true
}

// Last returns the last price traded before the race went in-play.
func (r *Runner) Last() (float64, bool) {
	if len(r.Prices) == 0 {
		return 0, false
	}
	return r.Prices[len(r.Prices)-1].Price, true
}

// The JSON shapes, keeping only the fields we use.
type message struct {
	Op string   `json:"op"`
	PT int64    `json:"pt"` // milliseconds since 1970, UTC
	MC []change `json:"mc"`
}

type change struct {
	ID  string      `json:"id"`
	Def *definition `json:"marketDefinition"`
	RC  []struct {
		ID  json.Number `json:"id"`
		LTP *float64    `json:"ltp"`
	} `json:"rc"`
}

type definition struct {
	EventTypeID string `json:"eventTypeId"`
	MarketType  string `json:"marketType"`
	MarketTime  string `json:"marketTime"`
	InPlay      bool   `json:"inPlay"`
	Venue       string `json:"venue"`
	CountryCode string `json:"countryCode"`
	Name        string `json:"name"`
	Runners     []struct {
		ID     json.Number `json:"id"`
		Name   string      `json:"name"`
		Status string      `json:"status"`
		BSP    *float64    `json:"bsp"`
	} `json:"runners"`
}

// ReadMarket reads one market file's messages.
func ReadMarket(r io.Reader) (*Market, error) {
	m := &Market{bySelection: map[string]*Runner{}}
	br := bufio.NewReader(r)
	lineNo := 0
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			lineNo++
			var msg message
			if jerr := json.Unmarshal(line, &msg); jerr != nil {
				return nil, fmt.Errorf("message %d: %w", lineNo, jerr)
			}
			m.apply(msg)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if m.MarketID == "" {
		return nil, fmt.Errorf("no market messages found")
	}
	return m, nil
}

func (m *Market) runner(id string) *Runner {
	r, ok := m.bySelection[id]
	if !ok {
		r = &Runner{SelectionID: id}
		m.bySelection[id] = r
		m.Runners = append(m.Runners, r)
	}
	return r
}

func (m *Market) apply(msg message) {
	at := time.UnixMilli(msg.PT).UTC()
	for _, c := range msg.MC {
		if m.MarketID == "" {
			m.MarketID = c.ID
		}
		if c.ID != m.MarketID {
			continue // one market per file; ignore anything else
		}
		if d := c.Def; d != nil {
			m.EventTypeID = d.EventTypeID
			m.MarketType = d.MarketType
			m.Venue = d.Venue
			m.Country = d.CountryCode
			m.Name = d.Name
			if t, err := time.Parse(time.RFC3339, d.MarketTime); err == nil {
				m.Scheduled = t
			}
			if d.InPlay && m.WentInPlay.IsZero() {
				m.WentInPlay = at
			}
			for _, x := range d.Runners {
				r := m.runner(x.ID.String())
				if x.Name != "" {
					r.Name = x.Name
				}
				r.Status = x.Status
				if x.BSP != nil {
					r.BSP = *x.BSP
				}
			}
		}
		// Keep prices from before the jump only.
		if !m.WentInPlay.IsZero() {
			continue
		}
		for _, rc := range c.RC {
			if rc.LTP == nil {
				continue
			}
			r := m.runner(rc.ID.String())
			r.Prices = append(r.Prices, Point{At: at, Price: *rc.LTP})
		}
	}
}

// Walk reads every market file under path and calls fn for each.
// path can be a .tar download, a single market file (.bz2 or plain), or a
// folder holding any of those. A market file that can't be read is
// reported through bad and skipped, so one damaged file doesn't stop a run.
func Walk(path string, fn func(*Market) error, bad func(name string, err error)) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		var names []string
		err := filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				names = append(names, p)
			}
			return err
		})
		if err != nil {
			return err
		}
		sort.Strings(names)
		for _, n := range names {
			if err := Walk(n, fn, bad); err != nil {
				return err
			}
		}
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if strings.EqualFold(filepath.Ext(path), ".tar") {
		return walkTar(f, fn, bad)
	}
	if !isMarketFile(path) {
		return nil
	}
	return readOne(path, f, fn, bad)
}

func walkTar(r io.Reader, fn func(*Market) error, bad func(string, error)) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading tar: %w", err)
		}
		if h.Typeflag != tar.TypeReg || !isMarketFile(h.Name) {
			continue
		}
		if err := readOne(h.Name, tr, fn, bad); err != nil {
			return err
		}
	}
}

// isMarketFile: market files are named after their market id, like 1.234567.bz2.
func isMarketFile(name string) bool {
	base := filepath.Base(name)
	base = strings.TrimSuffix(base, ".bz2")
	base = strings.TrimSuffix(base, ".json")
	parts := strings.SplitN(base, ".", 2)
	if len(parts) != 2 {
		return false
	}
	_, e1 := strconv.Atoi(parts[0])
	_, e2 := strconv.Atoi(parts[1])
	return e1 == nil && e2 == nil
}

func readOne(name string, r io.Reader, fn func(*Market) error, bad func(string, error)) error {
	if strings.HasSuffix(strings.ToLower(name), ".bz2") {
		r = bzip2.NewReader(r)
	}
	m, err := ReadMarket(r)
	if err != nil {
		if bad != nil {
			bad(name, err)
		}
		return nil
	}
	return fn(m)
}
