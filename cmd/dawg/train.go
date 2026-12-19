package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/Jortboy3000/dawgbets/internal/eval"
	"github.com/Jortboy3000/dawgbets/internal/form"
	"github.com/Jortboy3000/dawgbets/internal/model"
	"github.com/Jortboy3000/dawgbets/internal/stake"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// The periods. Each step is judged only on races it was not fitted on.
const (
	warmupEnd = "2021-01-01" // 2020 only builds up form history
	blendFrom = "2024-06-01" // form model fitted on 2021-01 to 2024-05
	testFrom  = "2025-06-01" // blend fitted on 2024-06 to 2025-05
	// Test: 2025-06 to 2026-05. Locked: from store.LockedFrom.
)

// savedModel is what dawg train writes and dawg explain reads.
type savedModel struct {
	Features     []string
	PFData       string // Punting Form folder the features came from, "" if none
	Scaler       form.Scaler
	Weights      []float64 // form model, one per feature
	BlendForm    float64   // blend weight on ln(form chance)
	BlendMarket  float64   // blend weight on ln(market chance at scheduled start)
	FittedBefore string    // form model fitted on races before this date
}

// usableRace is a race with one winner and a price for every runner.
type usableRace struct {
	index  int // position in the races slice
	race   store.Race
	winner int
	feats  [][]float64 // raw features
	off    []float64   // best back price at scheduled start
	bsp    []float64
}

func prepare(races []store.Race, feats [][][]float64, usable []bool) []usableRace {
	var out []usableRace
	for i, r := range races {
		if r.Date < warmupEnd || r.Locked() || len(r.Runners) < 2 || !usable[i] {
			continue
		}
		w := r.Winner()
		if w < 0 {
			continue
		}
		off := make([]float64, len(r.Runners))
		bsp := make([]float64, len(r.Runners))
		ok := true
		for j, x := range r.Runners {
			off[j], bsp[j] = x.BackAtOff, x.BSP
			if x.BackAtOff <= 1 || x.BSP <= 1 {
				ok = false
			}
		}
		if ok {
			out = append(out, usableRace{index: i, race: r, winner: w, feats: feats[i], off: off, bsp: bsp})
		}
	}
	return out
}

func (m savedModel) formChances(feats [][]float64) []float64 {
	scores := make([]float64, len(feats))
	for i, f := range feats {
		scores[i] = model.Score(m.Weights, m.Scaler.Apply(f))
	}
	return model.WinChances(scores)
}

func (m savedModel) blendChances(feats [][]float64, off []float64) []float64 {
	return model.Blend(m.formChances(feats), model.FairChances(off), m.BlendForm, m.BlendMarket)
}

// fitted is a form model and its blends, fitted on periods A and B.
type fitted struct {
	m     savedModel
	bwBSP []float64 // blend weights with BSP in place of the scheduled-start price
}

// fitForm fits the form model on fitA and the blends on fitB.
func fitForm(fitA, fitB []usableRace, names []string) fitted {
	var rows [][]float64
	for _, u := range fitA {
		rows = append(rows, u.feats...)
	}
	m := savedModel{Features: names, Scaler: form.FitScaler(rows), FittedBefore: blendFrom}
	toModel := func(us []usableRace) []model.Race {
		out := make([]model.Race, len(us))
		for i, u := range us {
			f := make([][]float64, len(u.feats))
			for j := range f {
				f[j] = m.Scaler.Apply(u.feats[j])
			}
			out[i] = model.Race{Features: f, Winner: u.winner}
		}
		return out
	}
	m.Weights = model.Fit(toModel(fitA), len(names), model.FitOptions{Steps: 50})

	blendRaces := func(us []usableRace, market func(usableRace) []float64) []model.Race {
		out := make([]model.Race, len(us))
		for i, u := range us {
			fc := m.formChances(u.feats)
			mc := market(u)
			f := make([][]float64, len(fc))
			for j := range f {
				f[j] = []float64{math.Log(fc[j]), math.Log(mc[j])}
			}
			out[i] = model.Race{Features: f, Winner: u.winner}
		}
		return out
	}
	bw := model.Fit(blendRaces(fitB, offOf), 2, model.FitOptions{Steps: 50})
	m.BlendForm, m.BlendMarket = bw[0], bw[1]
	return fitted{m: m, bwBSP: model.Fit(blendRaces(fitB, bspOf), 2, model.FitOptions{Steps: 50})}
}

func offOf(u usableRace) []float64 { return model.FairChances(u.off) }
func bspOf(u usableRace) []float64 { return model.FairChances(u.bsp) }

// firstFeatures keeps only the first n features of every runner.
func firstFeatures(us []usableRace, n int) []usableRace {
	out := make([]usableRace, len(us))
	for i, u := range us {
		u.feats = make([][]float64, len(us[i].feats))
		for j, f := range us[i].feats {
			u.feats[j] = f[:n]
		}
		out[i] = u
	}
	return out
}

func train(args []string) error {
	fs := flag.NewFlagSet("train", flag.ExitOnError)
	in := fs.String("in", "data/races.gob", "races saved by dawg load")
	out := fs.String("out", "data/model.json", "where to save the fitted model")
	pfDir := fs.String("pf", "", "also use Punting Form results saved here (e.g. data/pf); only races with a result for every runner are used")
	states := fs.String("states", "NSW,VIC", "states to test and bet on (the model is fitted on all states)")
	commission := fs.Float64("commission", 0.08, "Betfair commission on winnings (check your account's rate)")
	minEdge := fs.Float64("min-edge", 0.05, "smallest edge, after commission, worth betting")
	fs.Parse(args)

	races, err := store.Load(*in)
	if err != nil {
		return err
	}
	built, err := buildFeatures(races, *pfDir)
	if err != nil {
		return err
	}
	all := prepare(races, built.feats, built.usable)

	var fitA, fitB, test []usableRace
	for _, u := range all {
		switch {
		case u.race.Date < blendFrom:
			fitA = append(fitA, u)
		case u.race.Date < testFrom:
			fitB = append(fitB, u)
		default:
			test = append(test, u)
		}
	}
	if len(fitA) == 0 || len(fitB) == 0 {
		return fmt.Errorf("not enough races to fit: %d in 2021-01 to 2024-05, %d in 2024-06 to 2025-05", len(fitA), len(fitB))
	}

	// Steps 1 and 2: fit the form model on period A and the blend on B.
	fit := fitForm(fitA, fitB, built.set.Names)
	m, bwBSP := fit.m, fit.bwBSP
	m.PFData = *pfDir
	var base *fitted // Betfair features only, on the same races
	if *pfDir != "" {
		n := len(form.Names)
		b := fitForm(firstFeatures(fitA, n), firstFeatures(fitB, n), form.Names)
		base = &b
	}
	// Step 3: score on the test period, in the chosen states.
	want := map[string]bool{}
	for _, s := range strings.Split(*states, ",") {
		if s = strings.TrimSpace(s); s != "" {
			want[strings.ToUpper(s)] = true
		}
	}
	var scored []usableRace
	for _, u := range test {
		if len(want) == 0 || want[u.race.State] {
			scored = append(scored, u)
		}
	}
	if len(scored) == 0 {
		return fmt.Errorf("no test races in %s", *states)
	}
	llOf := func(us []usableRace, get func(usableRace) []float64) float64 {
		p := make([]eval.Prediction, len(us))
		for i, u := range us {
			p[i] = eval.Prediction{Chances: get(u), Winner: u.winner}
		}
		return eval.LogLoss(p)
	}
	ll := func(get func(usableRace) []float64) float64 { return llOf(scored, get) }
	var baseScored []usableRace
	if base != nil {
		baseScored = firstFeatures(scored, len(form.Names))
	}

	if *pfDir == "" {
		fmt.Println("FORM MODEL FROM BETFAIR DATA")
	} else {
		fmt.Println("FORM MODEL FROM BETFAIR DATA + PUNTING FORM RESULTS")
		fmt.Println(built.summary)
	}
	fmt.Printf("form model fitted on %d races (2021-01 to 2024-05, all states)\n", len(fitA))
	fmt.Printf("blend fitted on %d races (2024-06 to 2025-05, all states)\n", len(fitB))
	fmt.Printf("tested on %d races (2025-06 to 2026-05, %s); locked period untouched\n\n", len(scored), *states)

	fmt.Println("Log-loss on the test races (lower is better):")
	fmt.Printf("  every horse equal chance           %.4f\n", ll(func(u usableRace) []float64 {
		c := make([]float64, len(u.off))
		for i := range c {
			c[i] = 1 / float64(len(c))
		}
		return c
	}))
	if base != nil {
		fmt.Printf("  form, Betfair features only        %.4f\n", llOf(baseScored, func(u usableRace) []float64 { return base.m.formChances(u.feats) }))
		fmt.Printf("  form, with Punting Form            %.4f\n", ll(func(u usableRace) []float64 { return m.formChances(u.feats) }))
	} else {
		fmt.Printf("  form model alone                   %.4f\n", ll(func(u usableRace) []float64 { return m.formChances(u.feats) }))
	}
	fmt.Printf("  market at scheduled start          %.4f\n", ll(offOf))
	if base != nil {
		fmt.Printf("  blend, Betfair features only       %.4f   weights form %.3f, market %.3f\n",
			llOf(baseScored, func(u usableRace) []float64 { return base.m.blendChances(u.feats, u.off) }), base.m.BlendForm, base.m.BlendMarket)
	}
	fmt.Printf("  blend: form + scheduled start      %.4f   weights form %.3f, market %.3f\n",
		ll(func(u usableRace) []float64 { return m.blendChances(u.feats, u.off) }), m.BlendForm, m.BlendMarket)
	fmt.Printf("  BSP                                %.4f\n", ll(bspOf))
	fmt.Printf("  blend: form + BSP (info check)     %.4f   weights form %.3f, market %.3f\n",
		ll(func(u usableRace) []float64 {
			return model.Blend(m.formChances(u.feats), model.FairChances(u.bsp), bwBSP[0], bwBSP[1])
		}), bwBSP[0], bwBSP[1])
	if base != nil {
		fmt.Println("  Go/stop: the blend with Punting Form must beat BSP, or its BSP return below")
		fmt.Println("  must be above 0% by more than two ± margins. If neither, don't pay for more.")
	}

	fmt.Println("\nWhat the form model learned (features rescaled, so weights compare directly):")
	order := make([]int, len(m.Features))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return math.Abs(m.Weights[order[a]]) > math.Abs(m.Weights[order[b]]) })
	for _, j := range order {
		fmt.Printf("  %+.3f  %-16s %s\n", m.Weights[j], m.Features[j], built.set.Describe[m.Features[j]])
	}
	fmt.Println("  + means more of it raises the chance of winning; − lowers it.")

	// Step 4: betting simulation, $1 flat stakes.
	fmt.Printf("\nBetting the blend on the test races: $1 a bet when the edge at the scheduled-start\n")
	fmt.Printf("price is above %.0f%% after %.0f%% commission\n", 100**minEdge, 100**commission)
	if base != nil {
		fmt.Println("Betfair features only:")
		printBets(base.m, baseScored, *commission, *minEdge)
		fmt.Println("With Punting Form:")
	}
	printBets(m, scored, *commission, *minEdge)
	fmt.Println("  ± is one standard error: a return within about two of these of 0% could be luck.")

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("\nsaved the model to %s\n", *out)
	return nil
}

// printBets bets the blend at $1 whenever it sees value at the scheduled-start
// price, and prints the return at that price and at BSP.
func printBets(m savedModel, us []usableRace, commission, minEdge float64) {
	var atOff, atBSP []eval.Bet
	for _, u := range us {
		c := m.blendChances(u.feats, u.off)
		for i := range c {
			if !stake.IsValue(c[i], u.off[i], commission, minEdge) {
				continue
			}
			won := i == u.winner
			atOff = append(atOff, eval.Bet{Odds: u.off[i], BSP: u.bsp[i], Stake: 1, Won: won})
			atBSP = append(atBSP, eval.Bet{Odds: u.bsp[i], BSP: u.bsp[i], Stake: 1, Won: won})
		}
	}
	for _, r := range []struct {
		name string
		bets []eval.Bet
	}{{"take best price at scheduled start", atOff}, {"take BSP (the honest check)", atBSP}} {
		pr := eval.Profit(r.bets, commission)
		fmt.Printf("  %-36s bets %6d   profit $%8.2f   return %+6.2f%% (± %.2f%%)\n",
			r.name, len(r.bets), pr.Profit, 100*pr.ROI, 100*roiSpread(r.bets, commission))
	}
	b := eval.BeatBSP(atOff)
	fmt.Printf("  scheduled-start price vs BSP on these bets: %+.2f%% on average, longer %.0f%% of the time\n",
		100*b.AvgEdge, 100*b.ShareBeat)
}
