// Levier — internal/runtime/connection
//
// Runtime daemon token registration and revocation tests.
//
// Copyright 2026 The Levier Authors.
package connection

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/fluffyTighnari/levier/internal/testing/testutil/fakedaemon"
)

func TestRuntimeRegisteredDaemonTokenPassesHello(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		// The static allowlist deliberately accepts nobody, proving the token
		// below comes from runtime registration and not from configuration.
		Authenticate: func(daemonID, token string) bool { return false },
	})

	if err := hub.RegisterDaemonToken("sandbox-1", "ephemeral-token"); err != nil {
		t.Fatalf("RegisterDaemonToken() error = %v", err)
	}

	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "sandbox-1"
	cfg.AuthToken = "ephemeral-token"
	cfg.HeartbeatInterval = 20 * time.Millisecond
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()

	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon authenticated with a runtime-registered token was not registered")
	}
	if _, ok := hub.Get("sandbox-1"); !ok {
		t.Fatal("Get(sandbox-1) = false")
	}
}

func TestRevokeDaemonTokenRejectsReconnectAndLiveStream(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool { return false },
	})

	if err := hub.RegisterDaemonToken("sandbox-1", "ephemeral-token"); err != nil {
		t.Fatalf("RegisterDaemonToken() error = %v", err)
	}

	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "sandbox-1"
	cfg.AuthToken = "ephemeral-token"
	cfg.HeartbeatInterval = 20 * time.Millisecond
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon authenticated with a runtime-registered token was not registered")
	}

	hub.RevokeDaemonToken("sandbox-1")
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 0 }) {
		t.Fatal("revocation left the live stream connected")
	}

	replay, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("replay Dial() error = %v", err)
	}
	defer replay.Close()
	err = waitDaemonError(t, replay)
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("reconnect error code = %v, want Unauthenticated; err=%v", status.Code(err), err)
	}
	if hub.Count() != 0 {
		t.Fatalf("hub count = %d, want 0", hub.Count())
	}
}

func TestRegisterDaemonTokenRejectsEmptyValues(t *testing.T) {
	hub, _ := startHub(t, Config{})

	if err := hub.RegisterDaemonToken("", "token"); !errors.Is(err, ErrInvalidDaemonToken) {
		t.Fatalf("empty daemon id error = %v, want ErrInvalidDaemonToken", err)
	}
	if err := hub.RegisterDaemonToken("daemon-1", ""); !errors.Is(err, ErrInvalidDaemonToken) {
		t.Fatalf("empty token error = %v, want ErrInvalidDaemonToken", err)
	}
}
