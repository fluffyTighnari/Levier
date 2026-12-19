// Command levier is the thin process entry point for the Levier CLI.
//
// Levier — cmd/levier
// Copyright 2026 The Levier Authors.
package main

import (
	"os"

	"github.com/fluffyTighnari/levier/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.Stdio{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}, os.Environ()))
}
