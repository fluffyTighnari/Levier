// Levier — cmd/mw-daemon-check tests.
// Copyright 2026 The Levier Authors.
package main

import (
	"reflect"
	"testing"
)

func TestTranslateArgs(t *testing.T) {
	got := translateArgs([]string{
		"--http", "http://127.0.0.1:3520",
		"--http=http://example.test:3520",
		"--token", "secret",
		"--json",
	})
	want := []string{
		"admin", "daemon", "check",
		"--server", "http://127.0.0.1:3520",
		"--server=http://example.test:3520",
		"--token", "secret",
		"--json",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("translateArgs = %#v, want %#v", got, want)
	}
}
