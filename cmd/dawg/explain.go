package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/Jortboy3000/dawgbets/internal/form"
	"github.com/Jortboy3000/dawgbets/internal/model"
	"github.com/Jortboy3000/dawgbets/internal/stake"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// explain shows, for one race, each horse's form in plain terms, which
// factors pushed its form chance up or down, and how the form model, the
// market and the blend compare. With only -date (and -track) it lists races.
func explain(args []string) error {
	fs := flag.NewFlagSet("explain", flag.ExitOnError)
	in := fs.String("in", "data/races.gob", "races saved by dawg load")
	modelPath := fs.String("model", "data/model.json", "model saved by dawg train")
	date := fs.String("date", "", "meeting date, e.g. 2026-05-02")
	track := fs.String("track", "", "track name, e.g. Randwick (part of the name is enough)")
	raceNo := fs.Int("race", 0, "race number to explain; leave out to list the races")
	commission := fs.Float64("commission", 0.08, "Betfair commission on winnings")
	fs.Parse(args)
	if *date == "" {
		return fmt.Errorf("give a -date, e.g. dawg explain -date 2026-05-02 -track Randwick -race 7")
	}
	if *date >= store.LockedFrom {
		return fmt.Errorf("%s is in the locked test period (from %s), which stays unseen until the Phase 6 check", *date, store.LockedFrom)
	}

	races, err := store.Load(*in)
	if err != nil {
		return err
	}
	var matches []int
	for i, r := range races {
		if r.Date == *date && (*track == "" || strings.Contains(strings.ToLower(r.Track), strings.ToLower(*track))) {
			matches = append(matches, i)
		}
	}
	if len(matches) == 0 {
		return fmt.Errorf("no races found on %s at %q", *date, *track)
	}
	if *raceNo == 0 {
		fmt.Printf("Races on %s:\n", *date)
		for _, i := range matches {
			r := races[i]
			fmt.Printf("  %-18s %-4s race %2d  %s  %4dm  %-6s %2d runners\n",
				r.Track, r.State, r.RaceNo, r.RaceTime, r.Distance, r.RaceType, len(r.Runners))
		}
		fmt.Println("\nAdd -track and -race to explain one, e.g. -track Randwick -race 7")
		return nil
	}
	target := -1
	for _, i := range matches {
		if races[i].RaceNo == *raceNo {
			if target >= 0 {
				return fmt.Errorf("more than one track matches %q on %s: use more of the name", *track, *date)
			}
			target = i
		}
	}
	if target < 0 {
		return fmt.Errorf("no race %d on %s at %q", *raceNo, *date, *track)
	}

	data, err := os.ReadFile(*modelPath)
	if err != nil {
		return fmt.Errorf("reading %s (run dawg train first): %w", *modelPath, err)
	}
	var m savedModel
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	built, err := buildFeatures(races, m.PFData)
	if err != nil {
		return err
	}
	if strings.Join(m.Features, ",") != strings.Join(built.set.Names, ",") {
		return fmt.Errorf("%s was saved with different features: run dawg train again", *modelPath)
	}
	if !built.usable[target] {
		return fmt.Errorf("this race doesn't have a Punting Form result for every runner, so the model can't rate it")
	}
	set := built.set
	feats := built.feats[target]
	r := races[target]
	off := make([]float64, len(r.Runners))
	haveOff := true
	for i, x := range r.Runners {
		off[i] = x.BackAtOff
		if x.BackAtOff <= 1 {
			haveOff = false
		}
	}
	formCh := m.formChances(feats)
	var mktCh, blendCh []float64
	if haveOff {
		mktCh = model.FairChances(off)
		blendCh = m.blendChances(feats, off)
	}

	fmt.Printf("%s %s race %d, %s, %dm %s, %d runners\n", r.Track, r.State, r.RaceNo, r.Date, r.Distance, r.RaceType, len(r.Runners))
	if r.Date >= testFrom {
		fmt.Println("(a test-period race: the model was not fitted on it)")
	} else {
		fmt.Println("(note: the model or blend was fitted on races from this period, so it has seen this result)")
	}
	fmt.Println()
	fmt.Printf("  %-3s %-22s %7s %7s  %6s %7s %7s %7s  %s\n", "no", "horse", "price", "BSP", "result", "form", "market", "blend", "edge")
	for i, x := range r.Runners {
		res := ""
		switch {
		case x.Won:
			res = "WON"
		case x.Placed:
			res = "placed"
		}
		mk, bl, edge := "-", "-", "-"
		if haveOff {
			mk = pct(mktCh[i])
			bl = pct(blendCh[i])
			e := stake.Edge(blendCh[i], off[i], *commission)
			edge = fmt.Sprintf("%+.1f%%", 100*e)
		}
		fmt.Printf("  %-3d %-22s %7.2f %7.2f  %6s %7s %7s %7s  %s\n",
			x.TabNumber, trim(x.Name, 22), x.BackAtOff, x.BSP, res, pct(formCh[i]), mk, bl, edge)
	}
	fmt.Println("\n  price  = best back price at the scheduled start")
	fmt.Println("  form   = form model's chance; market = price's chance with the margin removed")
	fmt.Println("  blend  = the two combined; edge = expected profit per $1 at that price after commission")

	fmt.Println("\nEach horse's form, and what moved its form chance most:")
	for i, x := range r.Runners {
		f := feats[i]
		fmt.Printf("\n  %d. %s: %s\n", x.TabNumber, x.Name, describeForm(f))
		scaled := m.Scaler.Apply(f)
		type contrib struct {
			text string
			v    float64
		}
		var cs []contrib
		// A horse with no history has placeholders for its history
		// features: report those together, one total per group.
		grouped := map[string]float64{}
		inGroup := func(name string) (string, bool) {
			for flag, members := range set.History {
				if k := set.index(flag); k >= 0 && f[k] == 1 && members[name] {
					return flag, true
				}
			}
			return "", false
		}
		for j, w := range m.Weights {
			name := set.Names[j]
			v := w * scaled[j]
			if g, ok := inGroup(name); ok {
				grouped[g] += v
				continue
			}
			text := set.Describe[name]
			if yn, ok := set.YesNo[name]; ok {
				text = yn[int(f[j])]
			}
			cs = append(cs, contrib{text, v})
		}
		for g, v := range grouped {
			cs = append(cs, contrib{set.YesNo[g][1] + " (all its history factors together)", v})
		}
		sort.Slice(cs, func(a, b int) bool { return math.Abs(cs[a].v) > math.Abs(cs[b].v) })
		for _, c := range cs[:min(3, len(cs))] {
			dir := "raises"
			if c.v < 0 {
				dir = "lowers"
			}
			fmt.Printf("     %+.2f  %s its chance: %s\n", c.v, dir, c.text)
		}
	}
	fmt.Println("\n  Numbers are score points compared with an average runner: +1 makes a horse")
	fmt.Println("  about 2.7 times as likely to win, −1 about 2.7 times less likely.")
	fmt.Println("  Limits: history only covers Betfair's Australian and NZ races since 2020, so")
	fmt.Println("  imported horses look like first starters; and horses are matched by name, so")
	fmt.Println("  in rare cases two horses with the same name could share a history.")
	return nil
}

func describeForm(f []float64) string {
	at := func(name string) float64 {
		for i, n := range form.Names {
			if n == name {
				return f[i]
			}
		}
		return 0
	}
	if at("first_start") == 1 {
		return "no earlier run in our data (first starter, or first run since 2020)"
	}
	var parts []string
	parts = append(parts, fmt.Sprintf("%d earlier runs", int(math.Round(math.Exp(at("runs"))-1))))
	parts = append(parts, fmt.Sprintf("%d days since last run", int(math.Round(math.Exp(at("days_since"))))))
	last := "unplaced"
	switch {
	case at("last_won") == 1:
		last = "won"
	case at("last_placed") == 1:
		last = "placed"
	}
	if at("close_call") == 1 {
		last += " after trading 2.0 or shorter in the race"
	}
	parts = append(parts, "last start "+last)
	parts = append(parts, fmt.Sprintf("market gave it %s last time", pct(math.Exp(at("last_mkt_chance")))))
	parts = append(parts, fmt.Sprintf("placed in %s of runs (adjusted)", pct(at("place_rate"))))
	if d := at("distance_change"); math.Abs(d) > 0.01 {
		change := "up"
		if d < 0 {
			change = "down"
		}
		parts = append(parts, fmt.Sprintf("stepping %s %.0f%% in distance", change, 100*math.Abs(math.Exp(d)-1)))
	}
	if at("track_won") == 1 {
		parts = append(parts, "has won here")
	} else if at("track_before") == 1 {
		parts = append(parts, "has run here")
	}
	return strings.Join(parts, ", ")
}

func pct(p float64) string { return fmt.Sprintf("%.1f%%", 100*p) }

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}
