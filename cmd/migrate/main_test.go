// Levier — cmd/migrate tests.
// Copyright 2026 The Levier Authors.
package main

import (
	"reflect"
	"testing"
)

func TestTranslateArgs(t *testing.T) {
	got := translateArgs([]string{"-config", "levier.yaml", "--json"})
	want := []string{"admin", "migrate", "up", "--config", "levier.yaml", "--json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("translateArgs = %#v, want %#v", got, want)
	}
}
