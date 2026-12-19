package ratings

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// csvRows calls row for every data row of every .csv file in dir, with a
// function to read a column by name. Column names vary a little between
// years, so get takes several names and uses the first one present.
func csvRows(dir string, row func(get func(names ...string) string)) error {
	names, err := filepath.Glob(filepath.Join(dir, "*.csv"))
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return fmt.Errorf("no .csv files in %s", dir)
	}
	sort.Strings(names)
	for _, name := range names {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		cr := csv.NewReader(f)
		cr.FieldsPerRecord = -1
		header, err := cr.Read()
		if err != nil {
			f.Close()
			return fmt.Errorf("%s: reading header: %w", filepath.Base(name), err)
		}
		pos := map[string]int{}
		for i, h := range header {
			pos[strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))] = i
		}
		for {
			rec, err := cr.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				continue
			}
			row(func(cols ...string) string {
				for _, c := range cols {
					if i, ok := pos[c]; ok && i < len(rec) {
						return strings.TrimSpace(rec[i])
					}
				}
				return ""
			})
		}
		f.Close()
	}
	return nil
}

// marketKey makes a Key, dropping the "1." some files put before market ids.
func marketKey(market, selection string) Key {
	return Key{MarketID: strings.TrimPrefix(market, "1."), SelectionID: selection}
}

// Top5 holds the Betfair Hub "Top 5" model's ranks: 1 is its top pick in a
// race, 5 its fifth. Horses it didn't rank aren't in the map.
type Top5 struct {
	Rank    map[Key]int
	Races   map[string]bool // market ids the model rated
	Rows    int
	Skipped int
}

// LoadTop5Dir reads every .csv of Top 5 results in a folder. If a horse
// appears twice in a race, its best rank is kept.
func LoadTop5Dir(dir string) (*Top5, error) {
	t := &Top5{Rank: map[Key]int{}, Races: map[string]bool{}}
	err := csvRows(dir, func(get func(...string) string) {
		t.Rows++
		k := marketKey(get("Market", "MarketID"), get("Selection", "SelectionID"))
		rank, err := strconv.Atoi(get("Rank"))
		if k.MarketID == "" || k.SelectionID == "" || err != nil || rank < 1 {
			t.Skipped++
			return
		}
		t.Races[k.MarketID] = true
		if old, ok := t.Rank[k]; !ok || rank < old {
			t.Rank[k] = rank
		}
	})
	return t, err
}

// Tip is one tip from a Betfair Hub tipster.
type Tip struct {
	Key
	Tipster  string
	Date     string // as written in the file
	Code     string // Thoroughbred, Harness, Greyhounds
	Back     bool   // false for a lay tip
	Win      bool   // false for a place-market tip
	BestBet  bool
	Overseas bool
	Stake    float64 // units the tipster suggested
	RP       float64 // the tipster's rated price, 0 if none
}

// LoadTipsDir reads every .csv of Hub tipster results in a folder.
func LoadTipsDir(dir string) ([]Tip, error) {
	var tips []Tip
	err := csvRows(dir, func(get func(...string) string) {
		k := marketKey(get("Market_ID"), get("Selection_ID"))
		if k.MarketID == "" || k.SelectionID == "" {
			return
		}
		t := Tip{
			Key:      k,
			Tipster:  strings.Join(strings.Fields(get("Tipster_Name")), " "),
			Date:     get("MeetingDate"),
			Code:     get("Racing_Code"),
			Back:     strings.EqualFold(get("BettingStrategy"), "BACK"),
			Win:      strings.EqualFold(get("MarketType"), "WIN"),
			BestBet:  get("BestBet") != "",
			Overseas: strings.EqualFold(get("International_Meeting"), "TRUE"),
		}
		t.Stake, _ = strconv.ParseFloat(get("Stake"), 64)
		t.RP, _ = strconv.ParseFloat(strings.TrimPrefix(get("RP"), "$"), 64)
		tips = append(tips, t)
	})
	return tips, err
}
