// Package ratings reads outside model ratings so we can test them against
// the market. The first source is Betfair's free "Kash" model for
// Australian thoroughbreds, published on the Betfair data site.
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

// Key identifies one horse in one race: Betfair's win market id and the
// horse's selection id. The same ids are in the Betfair price files.
type Key struct{ MarketID, SelectionID string }

// Kash holds each horse's rated price: the odds the Kash model thinks are
// fair (a rated price of 4.0 means the model gives it a 25% chance).
type Kash struct {
	Price     map[Key]float64
	Rows      int // rows read
	Skipped   int // blank or unreadable rows
	Repeats   int // repeated horse+race rows (first one kept)
	Conflicts int // repeats with a different rated price
}

// LoadKashDir reads every .csv in a folder.
func LoadKashDir(dir string) (*Kash, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.csv"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	k := &Kash{Price: map[Key]float64{}}
	for _, name := range names {
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		err = k.read(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
		}
	}
	return k, nil
}

func (k *Kash) read(r io.Reader) error {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1 // some years have extra empty columns
	header, err := cr.Read()
	if err != nil {
		return fmt.Errorf("reading header: %w", err)
	}
	pos := map[string]int{}
	for i, h := range header {
		pos[strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))] = i
	}
	for _, c := range []string{"Market", "Selection", "RP"} {
		if _, ok := pos[c]; !ok {
			return fmt.Errorf("missing column %s", c)
		}
	}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			k.Skipped++
			continue
		}
		k.Rows++
		get := func(c string) string {
			if pos[c] >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[pos[c]])
		}
		key := Key{get("Market"), get("Selection")}
		rp, err := strconv.ParseFloat(get("RP"), 64)
		if key.MarketID == "" || key.SelectionID == "" || err != nil || rp <= 1 {
			k.Skipped++
			continue
		}
		if old, ok := k.Price[key]; ok {
			k.Repeats++
			if old != rp {
				k.Conflicts++
			}
			continue
		}
		k.Price[key] = rp
	}
}
