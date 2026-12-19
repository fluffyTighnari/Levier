// Command migrate is a thin compatibility wrapper around `levier admin migrate up`.
//
// Levier — cmd/migrate
// Copyright 2026 The Levier Authors.
package main

import (
	"os"

	"github.com/fluffyTighnari/levier/internal/cli/legacy"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func translateArgs(args []string) []string {
	mapped := []string{"admin", "migrate", "up"}
	for _, arg := range args {
		if arg == "-config" {
			mapped = append(mapped, "--config")
			continue
		}
		mapped = append(mapped, arg)
	}
	return mapped
}

func run(args []string) int {
	return legacy.Forward(translateArgs(args))
}
