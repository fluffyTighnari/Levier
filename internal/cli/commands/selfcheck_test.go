// Levier — selfcheck CLI tests.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestRunSelfcheckJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runSelfcheck([]string{
		"--config", filepath.Join(t.TempDir(), "missing.yaml"),
		"--server", "http://127.0.0.1:1",
		"--timeout", "50ms",
		"--json",
	}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("selfcheck = %d, want 2, stderr = %s", code, stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CONFIG_ERROR" {
		t.Fatalf("envelope = %#v", decoded)
	}
}
