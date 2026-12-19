// Command mw-daemon-check is a thin compatibility wrapper around
// `levier admin daemon check`.
//
// Levier — cmd/mw-daemon-check
// Copyright 2026 The Levier Authors.
package main

import (
	"os"
	"strings"

	"github.com/fluffyTighnari/levier/internal/cli/legacy"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func translateArgs(args []string) []string {
	mapped := []string{"admin", "daemon", "check"}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--http":
			if index+1 < len(args) {
				index++
				mapped = append(mapped, "--server", args[index])
			} else {
				mapped = append(mapped, "--server")
			}
		case strings.HasPrefix(arg, "--http="):
			mapped = append(mapped, "--server="+strings.TrimPrefix(arg, "--http="))
		default:
			mapped = append(mapped, arg)
		}
	}
	return mapped
}

func run(args []string) int {
	return legacy.Forward(translateArgs(args))
}
