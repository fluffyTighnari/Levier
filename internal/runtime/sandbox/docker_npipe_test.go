// Levier — internal/runtime/sandbox
//
// Tests for Windows named-pipe endpoint parsing.
//
// Copyright 2026 The Levier Authors.
package sandbox

import "testing"

func TestNamedPipePath(t *testing.T) {
	cases := []struct {
		name    string
		host    string
		want    string
		wantErr bool
	}{
		{
			name: "docker desktop url",
			host: "npipe:////./pipe/dockerDesktopLinuxEngine",
			want: `\\.\pipe\dockerDesktopLinuxEngine`,
		},
		{
			name: "short url form",
			host: "npipe://./pipe/docker_engine",
			want: `\\.\pipe\docker_engine`,
		},
		{
			name: "backslash form",
			host: `npipe://\\.\pipe\docker_engine`,
			want: `\\.\pipe\docker_engine`,
		},
		{
			name: "case insensitive scheme",
			host: "NPIPE:////./pipe/docker_engine",
			want: `\\.\pipe\docker_engine`,
		},
		{
			name:    "no pipe path",
			host:    "npipe://",
			wantErr: true,
		},
		{
			name:    "path outside the pipe namespace",
			host:    "npipe:////./notapipe",
			wantErr: true,
		},
		{
			name:    "not an npipe endpoint",
			host:    "unix:///var/run/docker.sock",
			wantErr: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := namedPipePath(testCase.host)
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("namedPipePath(%q) = %q, want error", testCase.host, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("namedPipePath(%q) error = %v", testCase.host, err)
			}
			if got != testCase.want {
				t.Fatalf("namedPipePath(%q) = %q, want %q", testCase.host, got, testCase.want)
			}
		})
	}
}
