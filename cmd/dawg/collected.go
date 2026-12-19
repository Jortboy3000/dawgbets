package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // race times in Australian time, even on Windows

	"github.com/Jortboy3000/dawgbets/internal/logbook"
)

// Runner details from Betfair's metadata, as CSV columns.
var detailColumns = []struct{ col, key string }{
	{"barrier", "STALL_DRAW"},
	{"jockey", "JOCKEY_NAME"},
	{"jockey_claim", "JOCKEY_CLAIM"},
	{"trainer", "TRAINER_NAME"},
	{"weight", "WEIGHT_VALUE"},
	{"age", "AGE"},
	{"sex", "SEX_TYPE"},
	{"form", "FORM"},
	{"days_since_last_run", "DAYS_SINCE_LAST_RUN"},
	{"sire", "SIRE_NAME"},
	{"dam", "DAM_NAME"},
	{"gear", "WEARING"},
}

// collected reads what dawg collect saved and writes one CSV row per runner.
func collected(args []string) error {
	fs := flag.NewFlagSet("collected", flag.ExitOnError)
	in := fs.String("in", "data/collect", "folder dawg collect saved to")
	out := fs.String("out", "data/collected.csv", "CSV file to write")
	fs.Parse(args)

	races, rep, err := logbook.Read(*in)
	if err != nil {
		return err
	}
	if rep.Files == 0 {
		return fmt.Errorf("no .jsonl files in %s: run dawg collect first", *in)
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	rows, err := writeCollected(f, races)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	fmt.Printf("read %d files, %d records", rep.Files, rep.Records)
	if rep.BadLines > 0 {
		fmt.Printf(", %d lines unreadable (skipped)", rep.BadLines)
	}
	if rep.Repeats > 0 {
		fmt.Printf(", %d repeated price records (first kept)", rep.Repeats)
	}
	if rep.Orphans > 0 {
		fmt.Printf(", %d records for races with no details (skipped)", rep.Orphans)
	}
	fmt.Printf("\nwrote %d runners in %d races to %s\n\n", rows, len(races), *out)
	summarizeCollected(races)
	return nil
}

// collectedMarks lists every mark found, largest first.
func collectedMarks(races []logbook.Race) []int {
	seen := map[int]bool{}
	for _, r := range races {
		for m := range r.Prices {
			seen[m] = true
		}
	}
	var marks []int
	for m := range seen {
		marks = append(marks, m)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(marks)))
	return marks
}

func writeCollected(f *os.File, races []logbook.Race) (int, error) {
	marks := collectedMarks(races)
	w := csv.NewWriter(f)
	head := []string{"date", "start", "venue", "market_id", "race", "race_type", "selection_id", "cloth", "name"}
	for _, d := range detailColumns {
		head = append(head, d.col)
	}
	for _, m := range marks {
		p := strconv.Itoa(m)
		head = append(head, "ltp_"+p, "back_"+p, "lay_"+p, "sp_near_"+p)
	}
	head = append(head, "status", "won", "bsp", "prices_delayed")
	if err := w.Write(head); err != nil {
		return 0, err
	}

	rows := 0
	for _, r := range races {
		m := r.Market
		start := m.StartTime
		if loc, err := time.LoadLocation(m.Event.Timezone); err == nil && m.Event.Timezone != "" {
			start = start.In(loc)
		}
		delayed := false
		for _, s := range r.Prices {
			delayed = delayed || s.Book.IsDataDelayed
		}
		for _, x := range m.Runners {
			cloth := x.Metadata["CLOTH_NUMBER"]
			if cloth == "" {
				if i := strings.Index(x.RunnerName, ". "); i > 0 {
					cloth = x.RunnerName[:i]
				}
			}
			row := []string{start.Format("2006-01-02"), start.Format("15:04"), m.Event.Venue, m.MarketID,
				m.MarketName, m.Description.RaceType, strconv.FormatInt(x.SelectionID, 10), cloth, x.Name()}
			for _, d := range detailColumns {
				v := strings.TrimSpace(x.Metadata[d.key])
				if v == "None" {
					v = ""
				}
				row = append(row, v)
			}
			for _, mk := range marks {
				s, ok := r.Prices[mk]
				var rb = logbook.Runner(&s.Book, x.SelectionID)
				if !ok || rb == nil {
					row = append(row, "", "", "", "")
					continue
				}
				var back, lay float64
				if len(rb.Ex.Back) > 0 {
					back = rb.Ex.Back[0].Price
				}
				if len(rb.Ex.Lay) > 0 {
					lay = rb.Ex.Lay[0].Price
				}
				row = append(row, num(rb.LastPriceTraded), num(back), num(lay), num(rb.SP.NearPrice))
			}
			status, won, bsp := "", "", ""
			if rb := logbook.Runner(r.Result, x.SelectionID); rb != nil {
				status, bsp = rb.Status, num(rb.SP.ActualSP)
				switch rb.Status {
				case "WINNER":
					won = "1"
				case "LOSER", "PLACED":
					won = "0"
				}
			}
			row = append(row, status, won, bsp, strconv.FormatBool(delayed))
			if err := w.Write(row); err != nil {
				return rows, err
			}
			rows++
		}
	}
	w.Flush()
	return rows, w.Error()
}

// num writes a price, or nothing for 0 (no price).
func num(x float64) string {
	if x == 0 {
		return ""
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}

func summarizeCollected(races []logbook.Race) {
	if len(races) == 0 {
		return
	}
	marks := collectedMarks(races)
	withResult, runners, scratched := 0, 0, 0
	markCount := map[int]int{}
	filled := map[string]int{}
	for _, r := range races {
		if r.Result != nil {
			withResult++
		}
		for m := range r.Prices {
			markCount[m]++
		}
		for _, x := range r.Market.Runners {
			runners++
			if rb := logbook.Runner(r.Result, x.SelectionID); rb != nil && rb.Status == "REMOVED" {
				scratched++
			}
			for _, d := range detailColumns {
				if v := strings.TrimSpace(x.Metadata[d.key]); v != "" && v != "None" {
					filled[d.col]++
				}
			}
		}
	}
	first, last := races[0].Market.StartTime, races[len(races)-1].Market.StartTime
	fmt.Printf("races from %s to %s\n", first.Local().Format("2 Jan 2006"), last.Local().Format("2 Jan 2006"))
	fmt.Printf("  with a result     %4d of %d\n", withResult, len(races))
	for _, m := range marks {
		fmt.Printf("  prices %2d min out %4d of %d\n", m, markCount[m], len(races))
	}
	fmt.Printf("\n%d runners, %d scratched. Details filled in:\n", runners, scratched)
	for _, d := range detailColumns {
		fmt.Printf("  %-20s %5.1f%%\n", d.col, 100*float64(filled[d.col])/float64(runners))
	}
}
