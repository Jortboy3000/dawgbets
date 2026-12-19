package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Jortboy3000/dawgbets/internal/pf"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// pfCommand is Phase 4 step B: Punting Form's results, downloaded once and
// kept on disk, then matched to the Betfair runners.
//
//	dawg pf check     one call each to see whether past dates work
//	dawg pf download  every meeting's results between two dates
//	dawg pf match     how many Betfair runners the results match
func pfCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: dawg pf check | download | match  (add -h after one for its options)")
	}
	switch args[0] {
	case "check":
		return pfCheck(args[1:])
	case "download":
		return pfDownload(args[1:])
	case "match":
		return pfMatch(args[1:])
	}
	return fmt.Errorf("unknown pf command %q: use check, download or match", args[0])
}

func pfClient() (*pf.Client, error) {
	key := strings.TrimSpace(os.Getenv("PF_API_KEY"))
	if key == "" {
		return nil, errors.New("set PF_API_KEY first (see README: Punting Form)")
	}
	return pf.New(key), nil
}

// pfCheck answers the day-one question: does the meetings list return a past
// day's meetings, and do they have results?
func pfCheck(args []string) error {
	fs := flag.NewFlagSet("pf check", flag.ExitOnError)
	date := fs.String("date", "2021-03-06", "a past race day to ask for (YYYY-MM-DD)")
	fs.Parse(args)
	c, err := pfClient()
	if err != nil {
		return err
	}
	return runPFCheck(c, *date)
}

func runPFCheck(c *pf.Client, date string) error {
	body, err := c.MeetingsList(date)
	if err != nil {
		return err
	}
	meetings, err := pf.ParseMeetings(body)
	if err != nil {
		return fmt.Errorf("meetings list not understood: %v", err)
	}
	var au []pf.Meeting
	for _, m := range meetings {
		if m.Australian() && !m.IsBarrierTrial {
			au = append(au, m)
		}
	}
	fmt.Printf("meetings list for %s: %d meetings, %d in Australia or NZ\n", date, len(meetings), len(au))
	for i, m := range au {
		if i == 8 {
			fmt.Printf("  ... and %d more\n", len(au)-8)
			break
		}
		fmt.Printf("  %d  %-20s %-4s %s\n", m.MeetingID, m.Track.Name, m.Track.State, pf.Day(m.MeetingDate))
	}
	if len(au) == 0 {
		fmt.Println("\nRESULT: no Australian meetings for that date. If it's a past date, the")
		fmt.Println("meetings list probably only covers upcoming days: cancel the subscription.")
		return nil
	}
	m := au[0]
	for _, x := range au {
		if x.Track.Location == "M" {
			m = x // prefer a city meeting
			break
		}
	}
	body, err = c.Results(m.MeetingID)
	if err != nil {
		return err
	}
	res, err := pf.ParseResults(body)
	if err != nil {
		return fmt.Errorf("results not understood: %v", err)
	}
	races, runners, placed := 0, 0, 0
	for _, r := range res {
		for _, race := range r.Races {
			races++
			for _, x := range race.Runners {
				runners++
				if x.Position > 0 {
					placed++
				}
			}
		}
	}
	fmt.Printf("\nresults for %s (meeting %d): %d races, %d runners, %d with a finishing position\n",
		m.Track.Name, m.MeetingID, races, runners, placed)
	if placed == 0 {
		fmt.Println("\nRESULT: the meeting is listed but has no results. Past results may not be")
		fmt.Println("available on this subscription: ask Punting Form before going further.")
		return nil
	}
	race := res[0].Races[0]
	fmt.Printf("\nrace %d: %dm, class %q, track %s, wind %.0f km/h\n", race.RaceNumber, race.Distance.Int(),
		race.ClassName(), race.TrackConditionLabel, race.WindSpeed)
	fmt.Println("  pos  no  horse                    barrier  weight  margin  in run     SP")
	sorted := append([]pf.Runner(nil), race.Runners...)
	sort.Slice(sorted, func(i, j int) bool { return posOrder(sorted[i]) < posOrder(sorted[j]) })
	for _, x := range sorted {
		fmt.Printf("  %3d  %2d  %-24s %7d  %6.1f  %6.2f  %-9s %5.2f\n", x.Position, x.TabNo, trim(x.Name, 24),
			x.Barrier, x.Weight, x.Margin, x.InRun, x.Price)
	}
	fmt.Println("\nRESULT: past results are available. Next: dawg pf download")
	return nil
}

func posOrder(x pf.Runner) int {
	if x.Position <= 0 {
		return 1000 + x.TabNo
	}
	return x.Position
}

// writeFileAtomic writes via a temporary file, so a crash never leaves half
// a file that looks complete.
func writeFileAtomic(name string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	tmp := name + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// pfDownload saves the meetings list for every day, and the results of every
// Australian and NZ meeting, under dir. Files already there are skipped, so
// it can be stopped and started again.
func pfDownload(args []string) error {
	fs := flag.NewFlagSet("pf download", flag.ExitOnError)
	dir := fs.String("dir", "data/pf", "folder for the saved replies")
	from := fs.String("from", "2020-01-01", "first day (YYYY-MM-DD)")
	to := fs.String("to", time.Now().AddDate(0, 0, -2).Format("2006-01-02"), "last day")
	pause := fs.Duration("pause", time.Second, "wait between requests, to be polite")
	fs.Parse(args)
	c, err := pfClient()
	if err != nil {
		return err
	}
	return runPFDownload(c, *dir, *from, *to, *pause, func(f string, a ...any) { fmt.Printf(f, a...) })
}

func runPFDownload(c *pf.Client, dir, from, to string, pause time.Duration, logf func(string, ...any)) error {
	start, err1 := time.Parse("2006-01-02", from)
	end, err2 := time.Parse("2006-01-02", to)
	if err1 != nil || err2 != nil || end.Before(start) {
		return fmt.Errorf("bad dates: -from %s -to %s", from, to)
	}
	recent := time.Now().AddDate(0, 0, -3).Format("2006-01-02")
	calls, saved, skipped, failures := 0, 0, 0, 0
	wait := func() {
		if calls > 0 {
			time.Sleep(pause)
		}
		calls++
	}
	fail := func(what string, err error) error {
		if errors.Is(err, pf.ErrDenied) {
			return err
		}
		failures++
		logf("  %s: %v\n", what, err)
		if failures >= 20 {
			return fmt.Errorf("stopping after 20 failed requests; run again later to carry on")
		}
		return nil
	}

	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		date := day.Format("2006-01-02")
		listFile := filepath.Join(dir, "meetings", date+".json")
		body, err := os.ReadFile(listFile)
		if err != nil || date >= recent { // recent days may still change
			wait()
			body, err = c.MeetingsList(date)
			if err != nil {
				if e := fail("meetings "+date, err); e != nil {
					return e
				}
				continue
			}
			if err := writeFileAtomic(listFile, body); err != nil {
				return err
			}
		}
		meetings, err := pf.ParseMeetings(body)
		if err != nil {
			return fmt.Errorf("%s: meetings list not understood: %v", listFile, err)
		}
		got := 0
		for _, m := range meetings {
			if !m.Australian() || m.IsBarrierTrial {
				continue
			}
			resFile := filepath.Join(dir, "results", strconv.Itoa(m.MeetingID)+".json")
			if _, err := os.Stat(resFile); err == nil {
				skipped++
				continue
			}
			wait()
			body, err := c.Results(m.MeetingID)
			if err != nil {
				if e := fail(fmt.Sprintf("results %s %s", date, m.Track.Name), err); e != nil {
					return e
				}
				continue
			}
			res, err := pf.ParseResults(body)
			if err != nil {
				if e := fail(fmt.Sprintf("results %s %s", date, m.Track.Name), fmt.Errorf("not understood: %v", err)); e != nil {
					return e
				}
				continue
			}
			if !hasPositions(res) {
				continue // not resulted yet (or abandoned): try again next time
			}
			if err := writeFileAtomic(resFile, body); err != nil {
				return err
			}
			saved++
			got++
		}
		failures = 0
		logf("%s  %2d meetings  %2d new results\n", date, len(meetings), got)
	}
	logf("done: %d requests, %d results saved, %d already there\n", calls, saved, skipped)
	return nil
}

func hasPositions(res []pf.Results) bool {
	for _, r := range res {
		for _, race := range r.Races {
			for _, x := range race.Runners {
				if x.Position > 0 {
					return true
				}
			}
		}
	}
	return false
}

// pfName makes a horse name comparable between Punting Form and Betfair:
// capitals and digits only, with any "(NZ)" style suffix dropped.
func pfName(s string) string {
	if i := strings.Index(s, "("); i > 0 {
		s = s[:i]
	}
	var b strings.Builder
	for _, c := range strings.ToUpper(s) {
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// pfRun is one runner's result with its meeting's details.
type pfRun struct {
	Date, Track, State string
	Race               pf.Race
	Runner             pf.Runner
}

// loadPF reads every saved results file, with the track's state from the
// saved meetings lists.
func loadPF(dir string) ([]pfRun, error) {
	state := map[int]string{}
	lists, _ := filepath.Glob(filepath.Join(dir, "meetings", "*.json"))
	for _, name := range lists {
		body, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		ms, err := pf.ParseMeetings(body)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		for _, m := range ms {
			st := m.Track.State
			if st == "" && strings.HasPrefix(strings.ToUpper(m.Track.Country), "N") {
				st = "NZ"
			}
			state[m.MeetingID] = st
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "results", "*.json"))
	sort.Strings(files)
	var runs []pfRun
	for _, name := range files {
		body, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		res, err := pf.ParseResults(body)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		for _, r := range res {
			for _, race := range r.Races {
				for _, x := range race.Runners {
					runs = append(runs, pfRun{Date: pf.Day(r.MeetingDate), Track: r.Track, State: state[r.MeetingID], Race: race, Runner: x})
				}
			}
		}
	}
	return runs, nil
}

func pfKey(date string, race int, name string) string {
	return date + "|" + strconv.Itoa(race) + "|" + pfName(name)
}

// pfMatch reports how many Betfair runners have a Punting Form result.
// They're matched by date, race number and horse name: track names differ
// between the two ("Royal Randwick" and "Randwick"), horse names don't.
func pfMatch(args []string) error {
	fs := flag.NewFlagSet("pf match", flag.ExitOnError)
	dir := fs.String("dir", "data/pf", "folder dawg pf download saved to")
	in := fs.String("in", "data/races.gob", "races saved by dawg load")
	fs.Parse(args)
	runs, err := loadPF(*dir)
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		return fmt.Errorf("no results in %s: run dawg pf download first", *dir)
	}
	races, err := store.Load(*in)
	if err != nil {
		return err
	}
	reportPFMatch(runs, races)
	return nil
}

func reportPFMatch(runs []pfRun, races []store.Race) {
	byKey := map[string]int{}
	first, last := runs[0].Date, runs[0].Date
	for i, r := range runs {
		k := pfKey(r.Date, r.Race.RaceNumber, r.Runner.Name)
		if _, dup := byKey[k]; dup {
			byKey[k] = -1 // two horses of one name in race N that day: don't guess
		} else {
			byKey[k] = i
		}
		first, last = min(first, r.Date), max(last, r.Date)
	}
	type tally struct{ all, matched int }
	byState := map[string]*tally{}
	unmatchedTrack := map[string]int{}
	used := map[int]bool{}
	ambiguous := 0
	var examples []string
	for _, r := range races {
		if r.Date < first || r.Date > last {
			continue
		}
		t := byState[r.State]
		if t == nil {
			t = &tally{}
			byState[r.State] = t
		}
		for _, x := range r.Runners {
			t.all++
			i, ok := byKey[pfKey(r.Date, r.RaceNo, x.Name)]
			switch {
			case ok && i >= 0:
				t.matched++
				used[i] = true
			case ok:
				ambiguous++
				fallthrough
			default:
				unmatchedTrack[r.State+" "+r.Track]++
				if len(examples) < 10 {
					examples = append(examples, fmt.Sprintf("%s %s R%d %s", r.Date, r.Track, r.RaceNo, x.Name))
				}
			}
		}
	}
	fmt.Printf("Punting Form: %d runners from %s to %s\n\n", len(runs), first, last)
	fmt.Println("Betfair runners in those dates with a Punting Form result:")
	var states []string
	all, matched := 0, 0
	for s, t := range byState {
		states = append(states, s)
		all += t.all
		matched += t.matched
	}
	sort.Strings(states)
	for _, s := range states {
		t := byState[s]
		fmt.Printf("  %-4s %8d of %8d  %5.1f%%\n", s, t.matched, t.all, pct100(t.matched, t.all))
	}
	fmt.Printf("  all  %8d of %8d  %5.1f%%   (go/stop check: 97%% or more)\n", matched, all, pct100(matched, all))
	if ambiguous > 0 {
		fmt.Printf("  %d left unmatched because two horses shared a name, race number and date\n", ambiguous)
	}
	if len(unmatchedTrack) > 0 {
		type tc struct {
			track string
			n     int
		}
		var list []tc
		for k, n := range unmatchedTrack {
			list = append(list, tc{k, n})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })
		fmt.Println("\nTracks with the most unmatched Betfair runners:")
		for i, x := range list {
			if i == 10 {
				break
			}
			fmt.Printf("  %-28s %6d\n", x.track, x.n)
		}
		fmt.Println("\nExamples:")
		for _, e := range examples {
			fmt.Println("  " + e)
		}
	}
	notOnBetfair := 0
	for i := range runs {
		if !used[i] && runs[i].Runner.Position > 0 {
			notOnBetfair++
		}
	}
	fmt.Printf("\n%d Punting Form finishers have no Betfair runner (races Betfair didn't list, or name differences)\n", notOnBetfair)
}

func pct100(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}
