package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Jortboy3000/dawgbets/internal/bfapi"
)

// cityVenues are the NSW and VIC city tracks as Betfair might name them.
// A venue counts as city if its name starts with one of these.
var cityVenues = []string{
	"Randwick", "Royal Randwick", "Rosehill", "Warwick Farm", "Canterbury",
	"Flemington", "Caulfield", "Moonee Valley", "The Valley", "Sandown",
}

func isCityVenue(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, c := range cityVenues {
		if strings.HasPrefix(v, strings.ToLower(c)) {
			return true
		}
	}
	return false
}

// marketAPI is the part of the Betfair client collect uses, so tests can
// stand in for Betfair.
type marketAPI interface {
	Login() error
	KeepAlive() error
	Catalogues(filter map[string]any, max int) ([]bfapi.Catalogue, error)
	Books(ids []string) ([]bfapi.Book, error)
}

// record is one line of a collect file.
type record struct {
	Kind   string           `json:"kind"` // catalogue, prices or result
	At     time.Time        `json:"at"`
	Mark   int              `json:"mark,omitempty"` // minutes before the scheduled start
	Market *bfapi.Catalogue `json:"market,omitempty"`
	Book   *bfapi.Book      `json:"book,omitempty"`
}

type tracked struct {
	cat  bfapi.Catalogue
	done map[int]bool
}

type collector struct {
	api      marketAPI
	marks    []int // minutes before the start, largest first
	all      bool  // every Australian race, not just city races
	write    func(record) error
	log      func(format string, args ...any)
	markets  map[string]*tracked
	lastList time.Time
	lastKeep time.Time
	skipped  map[string]bool
}

const (
	listEvery  = 5 * time.Minute
	keepEvery  = 3 * time.Hour
	lookAhead  = 2 * time.Hour
	lateLimit  = 3 * time.Minute  // a mark missed by more than this is skipped
	resultWait = 15 * time.Minute // ask for the result this long after the start
	giveUp     = 3 * time.Hour    // stop asking for a result after this long
)

// call runs f, logging in again once if the session has expired.
func (c *collector) call(f func() error) error {
	err := f()
	if errors.Is(err, bfapi.ErrSession) {
		if err := c.api.Login(); err != nil {
			return err
		}
		err = f()
	}
	return err
}

// step does whatever is due at time now: list new races, save prices at
// each mark, and save results. Run it every 20 seconds or so.
func (c *collector) step(now time.Time) error {
	if now.Sub(c.lastKeep) >= keepEvery {
		if err := c.call(c.api.KeepAlive); err != nil {
			return err
		}
		c.lastKeep = now
	}
	if now.Sub(c.lastList) >= listEvery {
		if err := c.list(now); err != nil {
			return err
		}
		c.lastList = now
	}

	due := map[string]int{}
	var resultIDs []string
	for id, t := range c.markets {
		for _, m := range c.marks {
			at := t.cat.StartTime.Add(-time.Duration(m) * time.Minute)
			if t.done[m] || now.Before(at) {
				continue
			}
			t.done[m] = true
			if now.Sub(at) > lateLimit {
				c.log("skipped %s %s at %d min: started collecting too late", t.cat.Event.Venue, t.cat.MarketName, m)
				continue
			}
			due[id] = m // if several marks are due at once, the latest wins
		}
		if now.Sub(t.cat.StartTime) >= resultWait {
			resultIDs = append(resultIDs, id)
		}
	}

	var priceIDs []string
	for id := range due {
		priceIDs = append(priceIDs, id)
	}
	sort.Strings(priceIDs)
	books, err := c.books(priceIDs)
	if err != nil {
		return err
	}
	for i := range books {
		b := &books[i]
		t := c.markets[b.MarketID]
		if t == nil {
			continue
		}
		if err := c.write(record{Kind: "prices", At: now, Mark: due[b.MarketID], Book: b}); err != nil {
			return err
		}
		c.log("%s %s: prices %d min out", t.cat.Event.Venue, t.cat.MarketName, due[b.MarketID])
	}

	sort.Strings(resultIDs)
	books, err = c.books(resultIDs)
	if err != nil {
		return err
	}
	for i := range books {
		b := &books[i]
		t := c.markets[b.MarketID]
		if t == nil {
			continue
		}
		if b.Status == "CLOSED" {
			if err := c.write(record{Kind: "result", At: now, Book: b}); err != nil {
				return err
			}
			c.log("%s %s: result saved", t.cat.Event.Venue, t.cat.MarketName)
			delete(c.markets, b.MarketID)
		} else if now.Sub(t.cat.StartTime) > giveUp {
			c.log("%s %s: no result after %v, giving up", t.cat.Event.Venue, t.cat.MarketName, giveUp)
			delete(c.markets, b.MarketID)
		}
	}
	return nil
}

// list asks Betfair for races starting soon and saves any new ones.
func (c *collector) list(now time.Time) error {
	var cats []bfapi.Catalogue
	err := c.call(func() error {
		var err error
		cats, err = c.api.Catalogues(bfapi.RaceFilter(now, now.Add(lookAhead), nil), 100)
		return err
	})
	if err != nil {
		return err
	}
	if len(cats) == 100 {
		c.log("warning: Betfair returned the most races one request allows; some may be missed")
	}
	for i := range cats {
		cat := cats[i]
		if c.markets[cat.MarketID] != nil {
			continue
		}
		if !c.all && !isCityVenue(cat.Event.Venue) {
			if !c.skipped[cat.Event.Venue] {
				c.skipped[cat.Event.Venue] = true
				c.log("not a city track, skipping: %s", cat.Event.Venue)
			}
			continue
		}
		if now.After(cat.StartTime) {
			continue // already started: the prices before it are gone
		}
		c.markets[cat.MarketID] = &tracked{cat: cat, done: map[int]bool{}}
		if err := c.write(record{Kind: "catalogue", At: now, Market: &cat}); err != nil {
			return err
		}
		c.log("%s %s %s: %d runners, starts %s", cat.Event.Venue, cat.MarketName, cat.MarketID,
			len(cat.Runners), cat.StartTime.Local().Format("15:04"))
	}
	return nil
}

func (c *collector) books(ids []string) ([]bfapi.Book, error) {
	var out []bfapi.Book
	for len(ids) > 0 {
		n := min(len(ids), bfapi.BooksPerCall)
		var part []bfapi.Book
		err := c.call(func() error {
			var err error
			part, err = c.api.Books(ids[:n])
			return err
		})
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
		ids = ids[n:]
	}
	return out, nil
}

// dayWriter appends records to one file per day: dir/2026-12-20.jsonl.
type dayWriter struct {
	dir  string
	day  string
	file *os.File
}

func (w *dayWriter) write(r record) error {
	day := r.At.Local().Format("2006-01-02")
	if w.file == nil || day != w.day {
		if w.file != nil {
			w.file.Close()
		}
		if err := os.MkdirAll(w.dir, 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(w.dir, day+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		w.file, w.day = f, day
	}
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if _, err := w.file.Write(append(line, '\n')); err != nil {
		return err
	}
	return w.file.Sync() // so nothing is lost if the PC shuts down
}

func (w *dayWriter) close() {
	if w.file != nil {
		w.file.Close()
	}
}

func parseMarks(s string) ([]int, error) {
	var marks []int
	for _, p := range strings.Split(s, ",") {
		m, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || m < 0 || m > 240 {
			return nil, fmt.Errorf("bad -marks value %q: use minutes from 0 to 240, e.g. 60,30,10,5,1", p)
		}
		marks = append(marks, m)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(marks)))
	return marks, nil
}

func credentials() (appKey, user, pass string, err error) {
	appKey, user, pass = os.Getenv("BF_APP_KEY"), os.Getenv("BF_USERNAME"), os.Getenv("BF_PASSWORD")
	var missing []string
	for name, v := range map[string]string{"BF_APP_KEY": appKey, "BF_USERNAME": user, "BF_PASSWORD": pass} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return "", "", "", fmt.Errorf("set %s first (see README: Collecting live data)", strings.Join(missing, ", "))
	}
	return appKey, user, pass, nil
}

// collect is Phase 4 step A: log Betfair's runner details and prices for
// upcoming races, every day, so we build our own record going forward.
func collect(args []string) error {
	fs := flag.NewFlagSet("collect", flag.ExitOnError)
	out := fs.String("out", "data/collect", "folder for the daily files")
	marksFlag := fs.String("marks", "60,30,10,5,1", "minutes before the scheduled start to save prices")
	all := fs.Bool("all", false, "every Australian race, not just NSW and VIC city races")
	check := fs.Bool("check", false, "log in, show which runner details Betfair fills in for today's races, and stop")
	fs.Parse(args)

	marks, err := parseMarks(*marksFlag)
	if err != nil {
		return err
	}
	appKey, user, pass, err := credentials()
	if err != nil {
		return err
	}
	client := bfapi.New(appKey, user, pass)
	if err := client.Login(); err != nil {
		return err
	}
	fmt.Println("logged in to Betfair")
	if *check {
		return checkDetails(client, time.Now())
	}

	w := &dayWriter{dir: *out}
	defer w.close()
	c := &collector{
		api: client, marks: marks, all: *all, write: w.write,
		log: func(f string, a ...any) {
			fmt.Printf("%s  %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
		},
		markets: map[string]*tracked{}, skipped: map[string]bool{}, lastKeep: time.Now(),
	}
	fmt.Printf("saving to %s; prices at %s minutes before each start. Press Ctrl+C to stop.\n", *out, *marksFlag)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	failures := 0
	for {
		if err := c.step(time.Now()); err != nil {
			failures++
			c.log("error: %v", err)
			if failures >= 10 {
				return fmt.Errorf("stopping after 10 errors in a row: %w", err)
			}
		} else {
			failures = 0
		}
		select {
		case <-stop:
			fmt.Println("stopped")
			return nil
		case <-tick.C:
		}
	}
}

// checkDetails lists today's Australian races and shows how often each
// runner detail is filled in.
func checkDetails(api marketAPI, now time.Time) error {
	cats, err := api.Catalogues(bfapi.RaceFilter(now, now.Add(24*time.Hour), nil), 100)
	if err != nil {
		return err
	}
	if len(cats) == 0 {
		fmt.Println("no Australian win markets in the next 24 hours")
		return nil
	}
	filled := map[string]int{}
	runners, city := 0, 0
	for _, c := range cats {
		if isCityVenue(c.Event.Venue) {
			city++
		}
		for _, r := range c.Runners {
			runners++
			for k, v := range r.Metadata {
				if v = strings.TrimSpace(v); v != "" && v != "None" {
					filled[k]++
				}
			}
		}
	}
	fmt.Printf("%d races in the next 24 hours (%d at city tracks), %d runners\n\n", len(cats), city, runners)
	fmt.Println("runner details Betfair fills in, and for what share of runners:")
	var keys []string
	for k := range filled {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if filled[keys[i]] != filled[keys[j]] {
			return filled[keys[i]] > filled[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		fmt.Printf("  %-26s %5.1f%%\n", k, 100*float64(filled[k])/float64(runners))
	}

	c := cats[0]
	for _, x := range cats {
		if isCityVenue(x.Event.Venue) {
			c = x
			break
		}
	}
	fmt.Printf("\nexample: %s %s, %s\n", c.Event.Venue, c.MarketName, c.StartTime.Local().Format("Mon 2 Jan 15:04"))
	fmt.Println("  horse                    barrier  jockey                trainer               weight  form")
	for _, r := range c.Runners {
		m := r.Metadata
		fmt.Printf("  %-24s %7s  %-20s  %-20s  %6s  %s\n", trim(r.Name(), 24), m["STALL_DRAW"],
			trim(m["JOCKEY_NAME"], 20), trim(m["TRAINER_NAME"], 20), m["WEIGHT_VALUE"], m["FORM"])
	}
	return nil
}
