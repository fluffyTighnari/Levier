// Levier - internal/app/httpapi
//
// App Bridge hello tool registration.
//
// Copyright 2026 The Levier Authors.
package httpapi

import "testing"

func TestHelloToolInputs(t *testing.T) {
	// A connection that declares no tools must leave the catalog alone: clients
	// (event readers, resumers) connect without tools, and treating that as
	// "this app has none" would wipe the serving process's list.
	inputs, err := helloToolInputs(nil)
	if err != nil || inputs != nil {
		t.Fatalf("empty manifest = %v, %v; want nil, nil", inputs, err)
	}

	inputs, err = helloToolInputs([]ToolDefinition{
		{Name: " search_places ", Description: "search", Schema: []byte(`{"type":"object"}`), TimeoutMS: 5000},
		{Name: "place_info"},
	})
	if err != nil {
		t.Fatalf("helloToolInputs() error = %v", err)
	}
	if len(inputs) != 2 {
		t.Fatalf("inputs = %d, want 2", len(inputs))
	}
	if inputs[0].Name != "search_places" || inputs[0].TimeoutMS != 5000 {
		t.Fatalf("first tool = %+v", inputs[0])
	}
	// A tool without a schema still has to be callable.
	if inputs[1].SchemaJSON != "{}" {
		t.Fatalf("missing schema became %q, want {}", inputs[1].SchemaJSON)
	}

	if _, err := helloToolInputs([]ToolDefinition{{Name: "  "}}); err == nil {
		t.Fatal("a tool without a name was accepted")
	}
}
