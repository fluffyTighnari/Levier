// Levier — runtimeproject tests.
//
// Copyright 2026 The Levier Authors.
package runtimeproject

import (
	"strings"
	"testing"
)

func TestGuideFor(t *testing.T) {
	guide := GuideFor("entry.py")
	if strings.Contains(guide, "{{ENTRYPOINT}}") {
		t.Fatal("guide still contains the entrypoint placeholder")
	}
	for _, want := range []string{
		"entry.py",
		"## 能力（Capabilities）",
		"`checkpoint`",
		"`waiting`",
		"## 通用接口（核心 SDK）",
		"`Runtime.start(",
		"## 专有包接口（可选模块）",
		"`levier_runtime.human`",
		"`levier_runtime.session`",
		"`levier_runtime.llm`",
		"`levier_runtime.react`",
		"`levier_runtime.mcp`",
		"`levier_runtime.tools`",
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("guide missing %q", want)
		}
	}
	if !strings.Contains(GuideFor(""), "`runtime.py`") {
		t.Fatal("default guide should reference runtime.py")
	}
	if GuideFilename != "RUNTIME_GUIDE.md" {
		t.Fatalf("GuideFilename = %q", GuideFilename)
	}
}

func TestPythonTemplateMentionsCapabilities(t *testing.T) {
	if !strings.Contains(PythonTemplate, "capabilities") {
		t.Fatal("PythonTemplate should show a capability declaration hint")
	}
	if !strings.Contains(PythonTemplate, "RUNTIME_GUIDE.md") {
		t.Fatal("PythonTemplate should point at RUNTIME_GUIDE.md")
	}
	if !strings.Contains(PythonTemplate, "--config") {
		t.Fatal("PythonTemplate should accept --config")
	}
}

func TestPythonForTemplates(t *testing.T) {
	def, err := PythonFor("")
	if err != nil || def != PythonTemplate {
		t.Fatalf("default template = %v, %v", def == PythonTemplate, err)
	}
	echo, err := PythonFor("echo")
	if err != nil || echo != PythonTemplate {
		t.Fatalf("echo template err = %v", err)
	}
	session, err := PythonFor("session-chat")
	if err != nil {
		t.Fatalf("session-chat template err = %v", err)
	}
	for _, want := range []string{
		"ctx.session.load",
		"ctx.session.save",
		"ctx.call_json",
		"ctx.finish",
		"capabilities=CAPABILITIES",
		"RuntimeCapabilities(custom_events=True, session=True)",
	} {
		if !strings.Contains(session, want) {
			t.Errorf("session-chat template missing %q", want)
		}
	}
	if _, err := PythonFor("unknown"); err == nil {
		t.Fatal("unknown template should fail")
	}
}
