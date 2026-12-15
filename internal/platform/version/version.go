// Package version carries build metadata injected at link time.
//
// Levier — internal/platform/version
// Copyright 2026 The Levier Authors.
package version

import (
	"runtime/debug"
	"strings"
)

const DefaultVersion = "v1.0.0"

var (
	// Version is the release version, for example v1.0.0. It stays empty until
	// link-time metadata or Go build info supplies a value, so an explicit
	// ldflags version can never be overwritten.
	Version = ""
	// Commit is the short git commit.
	Commit = "unknown"
	// Built is the UTC build timestamp.
	Built = "unknown"
)

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		applyBuildInfo(info)
	}
	if Version == "" {
		Version = DefaultVersion
	}
}

// applyBuildInfo fills version metadata when a binary was installed with
// `go install module@version` and therefore has no ldflags injection.
func applyBuildInfo(info *debug.BuildInfo) {
	if info == nil {
		if Version == "" {
			Version = DefaultVersion
		}
		return
	}
	if Version == "" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		Version = info.Main.Version
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			if Commit == "unknown" && setting.Value != "" {
				Commit = shortCommit(setting.Value)
			}
		case "vcs.time":
			if Built == "unknown" && setting.Value != "" {
				Built = setting.Value
			}
		}
	}
	if Version == "" {
		Version = DefaultVersion
	}
}

func shortCommit(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 7 {
		return value[:7]
	}
	return value
}
