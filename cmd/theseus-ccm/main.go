// Command theseus-ccm is a silent scheduler worker. See docs/operation.md for exit codes.
package main

import (
	"encoding/hex"
	ccm "github.com/freecomputation/theseus-ccm"
	"os"
	"strconv"
)

func run(args []string) int {
	if len(args) > 0 && args[0] == "cluster" {
		return cluster(args[1:])
	}
	if len(args) == 1 && args[0] == "slice" {
		if ccm.ServeSlice(os.Stdin, os.Stdout) != nil {
			return 1
		}
		return 0
	}
	if len(args) == 2 && args[0] == "recover" {
		if _, e := ccm.Recover(args[1]); e != nil {
			return 1
		}
		return 0
	}
	if (len(args) == 3 || len(args) == 4) && args[0] == "run" {
		n, e := strconv.ParseUint(args[2], 10, 64)
		if e != nil {
			return 64
		}
		path := ""
		if len(args) == 4 {
			path = args[3]
			if path == "" {
				return 64
			}
		}
		return continuous(args[1], n, path)
	}
	if len(args) != 3 {
		return 64
	}
	switch args[0] {
	case "init":
		id, err := hex.DecodeString(args[2])
		if err != nil || len(id) != 16 {
			return 64
		}
		if ccm.Initialize(args[1], [16]byte(id)) != nil {
			return 1
		}
		return 0
	case "resume":
		budget, err := strconv.ParseUint(args[2], 10, 64)
		if err != nil || budget == 0 {
			return 64
		}
		state, err := ccm.Resume(args[1], budget)
		if err != nil {
			return 1
		}
		if state.Halted() {
			return 0
		}
		return 10
	default:
		return 64
	}
}
func main() { os.Exit(run(os.Args[1:])) }
