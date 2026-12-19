// Command dawg is the dawgbets horse racing model.
//
// Usage:
//
//	dawg demo     walk one made-up race through every step of the model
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
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: dawg <command>

commands:
  demo    walk one made-up race through every step of the model`)
}
