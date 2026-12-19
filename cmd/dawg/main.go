// Command dawg is the dawgbets horse racing model.
//
// Usage:
//
//	dawg demo       walk one made-up race through every step of the model
//	dawg fetch      download Betfair's free price files (and Kash ratings with -kash)
//	dawg load       read the Betfair price files into data/races.gob
//	dawg baseline   score the market itself (Phase 3)
//	dawg ratings    test Betfair's free Kash ratings against the market
//	dawg train      fit the form model and blend, and test them
//	dawg explain    show why the model rates each horse as it does, for one race
//	dawg moves      read Betfair historical stream files: prices before the jump
//
// More commands (load, train, backtest, explain, live) arrive with later phases.
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "demo":
		demo()
	case "fetch":
		run(fetch(os.Args[2:]))
	case "load":
		run(load(os.Args[2:]))
	case "baseline":
		run(baseline(os.Args[2:]))
	case "ratings":
		run(ratingsTest(os.Args[2:]))
	case "signals":
		run(signals(os.Args[2:]))
	case "train":
		run(train(os.Args[2:]))
	case "explain":
		run(explain(os.Args[2:]))
	case "scope":
		run(scope(os.Args[2:]))
	case "collect":
		run(collect(os.Args[2:]))
	case "collected":
		run(collected(os.Args[2:]))
	case "pf":
		run(pfCommand(os.Args[2:]))
	case "moves":
		run(moves(os.Args[2:]))
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: dawg <command>

commands:
  demo       walk one made-up race through every step of the model
  fetch      download Betfair's free price files (and Kash ratings with -kash)
  load       read the Betfair price files into data/races.gob
  baseline   score the market itself (Phase 3)
  ratings    test Betfair's free Kash ratings against the market
  signals    test Betfair's free Top 5 model ranks or Hub tipster tips against the market
  train      fit the form model and blend, and test them
  explain    show why the model rates each horse as it does, for one race
  scope      how many races there are, and how much money is matched in them
  moves      read Betfair historical stream files: prices before the jump
  collect    save runner details and prices for upcoming races from the Betfair API
  collected  turn what collect saved into data/collected.csv, one row per runner
  pf         Punting Form results: check, download, match (needs PF_API_KEY)`)
}

func run(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
