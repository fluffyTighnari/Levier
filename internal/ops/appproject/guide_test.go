// Levier — appproject tests.
//
// Copyright 2026 The Levier Authors.
package appproject

import (
	"strings"
	"testing"
)

func TestGuideFor(t *testing.T) {
	guide := GuideFor("counter-agent", ".levier/credentials.json")
	if strings.Contains(guide, "{{APP_NAME}}") || strings.Contains(guide, "{{CREDENTIALS}}") {
		t.Fatal("guide still contains placeholders")
	}
	for _, want := range []string{
		"counter-agent",
		".levier/credentials.json",
		"from levier import App, tool",
		"@tool",
		"## 工具（Tools）",
		"## App 接口",
		"## MCP 引用",
		"## Run 与模型",
		"session_id",
		"## 凭据与安全",
		"levier app check",
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("guide missing %q", want)
		}
	}
	if GuideFilename != "APP_GUIDE.md" {
		t.Fatalf("GuideFilename = %q", GuideFilename)
	}
}

func TestGuideForDefaults(t *testing.T) {
	guide := GuideFor("", "")
	if !strings.Contains(guide, "`my-app`") {
		t.Fatal("default guide should name my-app")
	}
	if !strings.Contains(guide, "`.levier/credentials.json`") {
		t.Fatal("default guide should reference .levier/credentials.json")
	}
}
