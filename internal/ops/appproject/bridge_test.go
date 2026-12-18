package appproject

import (
	"strings"
	"testing"
)

func TestBridgeTemplate(t *testing.T) {
	if BridgeFilename != "levier_bridge.py" {
		t.Fatalf("BridgeFilename = %q", BridgeFilename)
	}
	for _, want := range []string{
		"class LevierBridge",
		"def chat(",
		"self.app.start(",
		"self.app.submit_run(",
		"MESSAGE_COMPLETED",
		"CUSTOM",
		"intent_type",
	} {
		if !strings.Contains(BridgeTemplate, want) {
			t.Errorf("BridgeTemplate missing %q", want)
		}
	}
}
