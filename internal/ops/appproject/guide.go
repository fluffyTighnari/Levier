// Package appproject contains the editable App scaffold guide.
//
// `levier init`, `levier app init`, and the Console App initialization task
// generate the same starter guide so App projects get a self-contained tutorial
// without colliding with README.md.
//
// Copyright 2026 The Levier Authors.
package appproject

import (
	_ "embed"
	"strings"
)

// GuideFilename is the guide generated for a new App project. It uses a
// Levier-specific name so it never collides with the project README.md.
const GuideFilename = "APP_GUIDE.md"

//go:embed app_guide.md
var GuideTemplate string

// GuideFor renders the starter guide for one App.
func GuideFor(appName, credentials string) string {
	name := strings.TrimSpace(appName)
	if name == "" {
		name = "my-app"
	}
	cred := strings.TrimSpace(credentials)
	if cred == "" {
		cred = ".levier/credentials.json"
	}
	rendered := strings.ReplaceAll(GuideTemplate, "{{APP_NAME}}", name)
	return strings.ReplaceAll(rendered, "{{CREDENTIALS}}", cred)
}
