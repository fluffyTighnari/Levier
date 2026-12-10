//go:build consoleembed

// Levier — embedded console assets.
//
// Build with `make console-build` first. The Makefile adds the consoleembed tag
// only when internal/console/dist/index.html exists, so a plain `go build`
// keeps working on a clean checkout.
//
// Copyright 2026 The Levier Authors.
package console

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedDist embed.FS

func embeddedStatic() fs.FS {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
