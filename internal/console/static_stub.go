//go:build !consoleembed

// Levier — placeholder console assets.
//
// Copyright 2026 The Levier Authors.
package console

import (
	"embed"
	"io/fs"
)

//go:embed placeholder
var placeholderAssets embed.FS

func embeddedStatic() fs.FS {
	sub, err := fs.Sub(placeholderAssets, "placeholder")
	if err != nil {
		panic(err)
	}
	return sub
}
