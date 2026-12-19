// Package betfair reads Betfair's free monthly price files for Australian and
// New Zealand thoroughbred racing.
//
// Each file is a CSV with one row per runner. Yearly downloads are zip files
// holding one CSV per month; the current year comes as one CSV per month.
package betfair

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Runner is one horse in one race, as Betfair recorded it.
type Runner struct {
	Date        string  // local meeting date, e.g. 2026-11-01
	RaceTime    string  // scheduled local start time, e.g. 17:28
	Track       string  // e.g. Flemington
	State       string  // NSW, VIC, QLD, ..., or NZ
	RaceNo      int     // race number at the meeting
	MarketID    string  // Betfair win market id: one per race
	MarketName  string  // e.g. "R1 1000m Mdn"
	Distance    int     // metres
	RaceType    string  // e.g. Mdn, Hcap, Grp1
	SelectionID string  // Betfair's id for the horse
	TabNumber   int     // saddlecloth number
	Name        string  // horse name
	Won         bool    // WIN_RESULT == WINNER (dead heats give 2+ winners)
	Placed      bool    // PLACE_RESULT == WINNER: finished in the place-paying positions
	BSP         float64 // Betfair Starting Price, win market
	BSPVolume   float64 // dollars matched at BSP
	// Prices matched before the jump.
	PreMax, PreMin, PreLast, PreWAP, PreVolume float64
	// Best back and lay prices on offer at the scheduled start time,
	// and the whole market's back and lay percentages at that moment.
	BackAtOff, LayAtOff, BackBookAtOff, LayBookAtOff float64
	// Lowest and highest prices matched during the race (0 if none).
	// A loser that traded very short in-running came close to winning.
	InMin, InMax float64
}

// columns the reader needs, by header name. Reading by name, not position,
// keeps working if Betfair reorders or adds columns.
var columns = []string{
	"LOCAL_MEETING_DATE", "SCHEDULED_RACE_TIME", "TRACK", "STATE_CODE", "RACE_NO",
	"WIN_MARKET_ID", "WIN_MARKET_NAME", "DISTANCE", "RACE_TYPE", "SELECTION_ID",
	"TAB_NUMBER", "SELECTION_NAME", "WIN_RESULT", "WIN_BSP", "WIN_BSP_VOLUME",
	"WIN_PREPLAY_MAX_PRICE_TAKEN", "WIN_PREPLAY_MIN_PRICE_TAKEN",
	"WIN_PREPLAY_LAST_PRICE_TAKEN", "WIN_PREPLAY_WEIGHTED_AVERAGE_PRICE_TAKEN",
	"WIN_PREPLAY_VOLUME", "BEST_AVAIL_BACK_AT_SCHEDULED_OFF",
	"BEST_AVAIL_LAY_AT_SCHEDULED_OFF", "BACK_MARKET_PERCENTAGE_AT_SCHEDULED_OFF",
	"LAY_MARKET_PERCENTAGE_AT_SCHEDULED_OFF", "PLACE_RESULT",
	"WIN_INPLAY_MIN_PRICE_TAKEN", "WIN_INPLAY_MAX_PRICE_TAKEN",
}

// ReadCSV reads one monthly price file.
func ReadCSV(r io.Reader) ([]Runner, error) {
	cr := csv.NewReader(r)
	cr.ReuseRecord = true
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("reading header: %w", err)
	}
	pos := map[string]int{}
	for i, h := range header {
		// The 2023 files start with an invisible byte-order mark; drop it.
		h = strings.TrimPrefix(h, "\ufeff")
		pos[strings.TrimSpace(h)] = i
	}
	for _, c := range columns {
		if _, ok := pos[c]; !ok {
			return nil, fmt.Errorf("missing column %s", c)
		}
	}

	var out []Runner
	line := 1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		line++
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		get := func(c string) string { return strings.TrimSpace(rec[pos[c]]) }
		num := func(c string) float64 {
			v, _ := strconv.ParseFloat(get(c), 64) // blank → 0
			return v
		}
		whole := func(c string) int { return int(num(c)) }

		date, err := normDate(get("LOCAL_MEETING_DATE"))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		raceTime, err := normTime(get("SCHEDULED_RACE_TIME"))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		out = append(out, Runner{
			Date:          date,
			RaceTime:      raceTime,
			Track:         get("TRACK"),
			State:         get("STATE_CODE"),
			RaceNo:        whole("RACE_NO"),
			MarketID:      get("WIN_MARKET_ID"),
			MarketName:    get("WIN_MARKET_NAME"),
			Distance:      whole("DISTANCE"),
			RaceType:      get("RACE_TYPE"),
			SelectionID:   get("SELECTION_ID"),
			TabNumber:     whole("TAB_NUMBER"),
			Name:          get("SELECTION_NAME"),
			Won:           get("WIN_RESULT") == "WINNER",
			Placed:        get("PLACE_RESULT") == "WINNER",
			BSP:           num("WIN_BSP"),
			BSPVolume:     num("WIN_BSP_VOLUME"),
			PreMax:        num("WIN_PREPLAY_MAX_PRICE_TAKEN"),
			PreMin:        num("WIN_PREPLAY_MIN_PRICE_TAKEN"),
			PreLast:       num("WIN_PREPLAY_LAST_PRICE_TAKEN"),
			PreWAP:        num("WIN_PREPLAY_WEIGHTED_AVERAGE_PRICE_TAKEN"),
			PreVolume:     num("WIN_PREPLAY_VOLUME"),
			BackAtOff:     num("BEST_AVAIL_BACK_AT_SCHEDULED_OFF"),
			LayAtOff:      num("BEST_AVAIL_LAY_AT_SCHEDULED_OFF"),
			BackBookAtOff: num("BACK_MARKET_PERCENTAGE_AT_SCHEDULED_OFF"),
			LayBookAtOff:  num("LAY_MARKET_PERCENTAGE_AT_SCHEDULED_OFF"),
			InMin:         num("WIN_INPLAY_MIN_PRICE_TAKEN"),
			InMax:         num("WIN_INPLAY_MAX_PRICE_TAKEN"),
		})
	}
	return out, nil
}

// normDate returns a date as YYYY-MM-DD. Most files already use that form;
// April 2025 uses D/MM/YYYY.
func normDate(s string) (string, error) {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("2006-01-02"), nil
	}
	if t, err := time.Parse("2/1/2006", s); err == nil {
		return t.Format("2006-01-02"), nil
	}
	return "", fmt.Errorf("unrecognised date %q", s)
}

// normTime returns a time as 24-hour HH:MM. Most files use 17:28:00.000;
// April 2025 uses 5:28:00 PM.
func normTime(s string) (string, error) {
	for _, layout := range []string{"15:04:05.000", "15:04:05", "15:04", "3:04:05 PM", "3:04 PM"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("15:04"), nil
		}
	}
	return "", fmt.Errorf("unrecognised time %q", s)
}

// LoadDir reads every .csv file, and every .csv inside every .zip file, in a
// folder. Files are read in name order so results are repeatable.
func LoadDir(dir string) ([]Runner, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var all []Runner
	for _, name := range names {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".csv":
			f, err := os.Open(name)
			if err != nil {
				return nil, err
			}
			rs, err := ReadCSV(f)
			f.Close()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
			}
			all = append(all, rs...)
		case ".zip":
			rs, err := readZip(name)
			if err != nil {
				return nil, err
			}
			all = append(all, rs...)
		}
	}
	return all, nil
}

func readZip(name string) ([]Runner, error) {
	zr, err := zip.OpenReader(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	defer zr.Close()
	files := append([]*zip.File(nil), zr.File...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	var all []Runner
	for _, f := range files {
		if !strings.EqualFold(filepath.Ext(f.Name), ".csv") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", filepath.Base(name), f.Name, err)
		}
		rs, err := ReadCSV(rc)
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", filepath.Base(name), f.Name, err)
		}
		all = append(all, rs...)
	}
	return all, nil
}
