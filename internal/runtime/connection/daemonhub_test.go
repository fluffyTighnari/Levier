// Levier — internal/runtime/connection
//
// DaemonHub gRPC integration tests.
//
// Copyright 2026 The Levier Authors.
package connection

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/contract/protocol"
	"github.com/fluffyTighnari/levier/internal/testing/testutil/fakedaemon"
)

func startHub(t *testing.T, cfg Config) (*Hub, string) {
	t.Helper()
	hub := New(cfg)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := grpc.NewServer()
	hub.Register(server)
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		server.Stop()
		hub.Close()
		_ = listener.Close()
	})
	return hub, listener.Addr().String()
}

func waitFor(t *testing.T, timeout time.Duration, predicate func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if predicate() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func waitDaemonError(t *testing.T, daemon *fakedaemon.Daemon) error {
	t.Helper()
	var err error
	if !waitFor(t, 2*time.Second, func() bool {
		err = daemon.Err()
		return err != nil
	}) {
		t.Fatal("daemon did not receive a stream error")
	}
	return err
}

func TestHelloAuthHeartbeatAndCleanup(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout:     time.Second,
		HeartbeatTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool {
			return daemonID == "daemon-1" && token == "token-1"
		},
	})

	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-1"
	cfg.AuthToken = "token-1"
	cfg.Capabilities = map[string]string{"checkpoint": "true"}
	cfg.HeartbeatInterval = 20 * time.Millisecond
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()

	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon was not registered")
	}
	info, ok := hub.Get("daemon-1")
	if !ok {
		t.Fatal("Get() = false")
	}
	if info.RuntimeType != runtimev1.RuntimeType_NORMAL || info.MaxConcurrentRuns != 4 {
		t.Fatalf("info = %+v", info)
	}
	if info.RuntimeName != "fake1" {
		t.Fatalf("runtime_name = %q", info.RuntimeName)
	}
	if info.Capabilities["checkpoint"] != "true" {
		t.Fatalf("capabilities = %+v", info.Capabilities)
	}
	firstHeartbeat := info.LastHeartbeat
	if !waitFor(t, time.Second, func() bool {
		current, ok := hub.Get("daemon-1")
		return ok && current.LastHeartbeat.After(firstHeartbeat)
	}) {
		t.Fatal("heartbeat was not applied")
	}

	if err := daemon.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 0 }) {
		t.Fatal("daemon was not removed after disconnect")
	}
}

func TestDispatchWaitsForTaskAck(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout:     time.Second,
		HeartbeatTimeout: 5 * time.Second,
		Authenticate: func(daemonID, token string) bool {
			return daemonID == "daemon-1" && token == "token-1"
		},
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-1"
	cfg.AuthToken = "token-1"
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon was not registered")
	}

	env, err := protocol.NewRun("run-1", 1, 1, &runtimev1.TaskAssign{
		RunId:    "run-1",
		AppId:    "app-1",
		Timeouts: &runtimev1.TimeoutProfile{RunTimeoutMs: 1000, ToolTimeoutMs: 1000},
	})
	if err != nil {
		t.Fatalf("NewRun() error = %v", err)
	}
	ack, err := hub.Dispatch(context.Background(), "daemon-1", env, time.Second)
	if err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	if !ack.GetAccepted() {
		t.Fatalf("ack = %+v, want accepted", ack)
	}
}

func TestHelloTimeout(t *testing.T) {
	_, addr := startHub(t, Config{
		HelloTimeout: 50 * time.Millisecond,
		Authenticate: func(daemonID, token string) bool { return true },
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.SkipHello = true
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()

	err = waitDaemonError(t, daemon)
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("error code = %v, want DeadlineExceeded; err=%v", status.Code(err), err)
	}
}

func TestInvalidToken(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool {
			return daemonID == "daemon-1" && token == "token-1"
		},
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-1"
	cfg.AuthToken = "wrong"
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()

	err = waitDaemonError(t, daemon)
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("error code = %v, want Unauthenticated; err=%v", status.Code(err), err)
	}
	if hub.Count() != 0 {
		t.Fatalf("hub count = %d, want 0", hub.Count())
	}
}

func TestDuplicateDaemonIDIsRejected(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool { return token == "token-1" },
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-1"
	cfg.AuthToken = "token-1"
	first, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("first Dial() error = %v", err)
	}
	defer first.Close()
	received := make(chan *runtimev1.Envelope, 1)
	first.SetOnMessage(func(_ context.Context, env *runtimev1.Envelope, _ *fakedaemon.Daemon) error {
		select {
		case received <- env:
		default:
		}
		return nil
	})
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("first daemon was not registered")
	}

	second, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("second Dial() error = %v", err)
	}
	defer second.Close()
	err = waitDaemonError(t, second)
	if status.Code(err) != codes.AlreadyExists {
		t.Fatalf("error code = %v, want AlreadyExists; err=%v", status.Code(err), err)
	}
	if hub.Count() != 1 {
		t.Fatalf("hub count = %d, want 1", hub.Count())
	}

	env, err := protocol.NewRun("run-1", 1, 1, &runtimev1.Event{
		Seq: 1, Type: runtimev1.EventType_RUN_STATUS, Source: protocol.EventSourceDaemon,
	})
	if err != nil {
		t.Fatalf("NewRun() error = %v", err)
	}
	if err := hub.Send("daemon-1", env); err != nil {
		t.Fatalf("Send() after duplicate error = %v", err)
	}
	select {
	case <-received:
	case <-time.After(time.Second):
		t.Fatal("first connection did not receive the event")
	}
}

func TestSendAndOffline(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool { return true },
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-1"
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()

	received := make(chan *runtimev1.Envelope, 1)
	daemon.SetOnMessage(func(_ context.Context, env *runtimev1.Envelope, _ *fakedaemon.Daemon) error {
		select {
		case received <- env:
		default:
		}
		return nil
	})
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon was not registered")
	}

	data, err := structpb.NewStruct(map[string]any{"status": "running"})
	if err != nil {
		t.Fatalf("NewStruct() error = %v", err)
	}
	event := &runtimev1.Event{
		Seq:    1,
		Type:   runtimev1.EventType_RUN_STATUS,
		Source: protocol.EventSourceDaemon,
		Data:   data,
	}
	env, err := protocol.NewRun("run-1", 1, 1, event)
	if err != nil {
		t.Fatalf("NewRun() error = %v", err)
	}
	if err := hub.Send("daemon-1", env); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	select {
	case got := <-received:
		if got.GetEvent().GetType() != runtimev1.EventType_RUN_STATUS {
			t.Fatalf("received payload = %T", got.GetPayload())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("daemon did not receive event")
	}

	if err := hub.Send("missing", env); err != ErrDaemonOffline {
		t.Fatalf("Send(missing) error = %v, want ErrDaemonOffline", err)
	}
}

func TestClassifyAndEphemeralDrop(t *testing.T) {
	hub := New(Config{})
	conn := &daemonConn{
		sendCh: make(chan *runtimev1.Envelope, 1),
		done:   make(chan struct{}),
	}
	hub.daemons["daemon-drop"] = conn

	ephemeral, err := protocol.NewRun("run-1", 1, 1, &runtimev1.Event{
		Seq:       0,
		Type:      runtimev1.EventType_MESSAGE_DELTA,
		Ephemeral: true,
		Source:    protocol.EventSourceDaemon,
	})
	if err != nil {
		t.Fatalf("NewRun(ephemeral) error = %v", err)
	}
	if ClassifyEnvelope(ephemeral) != SendEphemeral {
		t.Fatal("ephemeral envelope classified incorrectly")
	}
	if err := hub.Send("daemon-drop", ephemeral); err != nil {
		t.Fatalf("first ephemeral Send() error = %v", err)
	}
	if err := hub.Send("daemon-drop", ephemeral); err != nil {
		t.Fatalf("dropped ephemeral Send() error = %v", err)
	}
	if dropped := hub.DroppedEphemeral("daemon-drop"); dropped != 1 {
		t.Fatalf("dropped = %d, want 1", dropped)
	}

	control, err := protocol.NewRun("run-1", 1, 1, &runtimev1.Cancel{Reason: "test"})
	if err != nil {
		t.Fatalf("NewRun(control) error = %v", err)
	}
	if ClassifyEnvelope(control) != SendControl {
		t.Fatal("control envelope classified incorrectly")
	}
}

func TestControlBackpressureMarksSlowAndCloses(t *testing.T) {
	hub := New(Config{
		SendTimeout:         10 * time.Millisecond,
		SlowConsumerTimeout: 30 * time.Millisecond,
	})
	conn := &daemonConn{
		sendCh: make(chan *runtimev1.Envelope, 1),
		done:   make(chan struct{}),
	}
	hub.daemons["daemon-slow"] = conn
	control, err := protocol.NewRun("run-1", 1, 1, &runtimev1.Cancel{Reason: "test"})
	if err != nil {
		t.Fatalf("NewRun() error = %v", err)
	}
	conn.sendCh <- control
	if err := hub.Send("daemon-slow", control); err != ErrBackpressure {
		t.Fatalf("Send() error = %v, want ErrBackpressure", err)
	}
	select {
	case <-conn.done:
	case <-time.After(time.Second):
		t.Fatal("slow consumer connection was not closed")
	}
}

func TestHeartbeatCapacityCalibrationAndOfflineSweep(t *testing.T) {
	base := time.Now().UTC()
	now := base
	offline := make(chan string, 1)
	heartbeat := make(chan int32, 1)
	hub, addr := startHub(t, Config{
		HelloTimeout:         time.Second,
		HeartbeatTimeout:     30 * time.Second,
		HeartbeatCheckPeriod: time.Hour,
		Now:                  func() time.Time { return now },
		Authenticate:         func(daemonID, token string) bool { return true },
		OnHeartbeat: func(_ string, count int32) {
			select {
			case heartbeat <- count:
			default:
			}
		},
		OnOffline: func(id string) {
			select {
			case offline <- id:
			default:
			}
		},
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-heartbeat"
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon was not registered")
	}

	hb, err := protocol.New(&runtimev1.Heartbeat{RunningCount: 3})
	if err != nil {
		t.Fatalf("New(heartbeat) error = %v", err)
	}
	if err := daemon.Send(hb); err != nil {
		t.Fatalf("Send(heartbeat) error = %v", err)
	}
	if !waitFor(t, time.Second, func() bool {
		info, ok := hub.Get("daemon-heartbeat")
		return ok && info.RunningCount == 3
	}) {
		t.Fatal("running count was not calibrated")
	}
	select {
	case count := <-heartbeat:
		if count != 3 {
			t.Fatalf("OnHeartbeat count = %d", count)
		}
	case <-time.After(time.Second):
		t.Fatal("OnHeartbeat was not called")
	}

	now = base.Add(31 * time.Second)
	hub.Sweep(now)
	if hub.Count() != 0 {
		t.Fatalf("hub count after sweep = %d", hub.Count())
	}
	select {
	case id := <-offline:
		if id != "daemon-heartbeat" {
			t.Fatalf("offline id = %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("OnOffline was not called")
	}
}

func TestInboundPanicIsIsolated(t *testing.T) {
	errCh := make(chan error, 1)
	hub, addr := startHub(t, Config{
		HelloTimeout:         time.Second,
		HeartbeatCheckPeriod: time.Hour,
		Authenticate:         func(daemonID, token string) bool { return true },
		OnEnvelope: func(string, *runtimev1.Envelope) {
			panic("handler boom")
		},
		OnError: func(err error) {
			select {
			case errCh <- err:
			default:
			}
		},
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-panic"
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon was not registered")
	}
	if err := daemon.SendEvent("run-1", 1, 1, runtimev1.EventType_RUN_STATUS, map[string]any{"status": "running"}); err != nil {
		t.Fatalf("SendEvent() error = %v", err)
	}
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("panic error is nil")
		}
	case <-time.After(time.Second):
		t.Fatal("panic was not isolated")
	}
	if hub.Count() != 1 {
		t.Fatalf("connection was closed after callback panic: count=%d", hub.Count())
	}
}

func TestReserveAndReleaseCapacity(t *testing.T) {
	hub := New(Config{})
	conn := &daemonConn{
		info:   DaemonInfo{DaemonID: "d1", MaxConcurrentRuns: 2},
		sendCh: make(chan *runtimev1.Envelope, 1),
		done:   make(chan struct{}),
	}
	hub.daemons["d1"] = conn

	if !hub.Reserve("d1") || !hub.Reserve("d1") {
		t.Fatal("first two reservations failed")
	}
	if hub.Reserve("d1") {
		t.Fatal("third reservation succeeded past capacity")
	}
	info, _ := hub.Get("d1")
	if info.Reserved != 2 {
		t.Fatalf("reserved = %d, want 2", info.Reserved)
	}
	hub.Release("d1")
	if !hub.Reserve("d1") {
		t.Fatal("reservation after release failed")
	}
	hub.Release("d1")
	hub.Release("d1")
	info, _ = hub.Get("d1")
	if info.Reserved != 0 {
		t.Fatalf("reserved after release = %d, want 0", info.Reserved)
	}
}

func TestHubCloseStopsConnections(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		CloseTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool { return true },
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-close"
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon was not registered")
	}

	hub.Close()
	if hub.Count() != 0 {
		t.Fatalf("hub count after Close = %d", hub.Count())
	}
	env, err := protocol.NewRun("run-1", 1, 1, &runtimev1.Event{
		Seq: 1, Type: runtimev1.EventType_RUN_STATUS, Source: protocol.EventSourceDaemon,
	})
	if err != nil {
		t.Fatalf("NewRun() error = %v", err)
	}
	if err := hub.Send("daemon-close", env); err != ErrHubClosed {
		t.Fatalf("Send() after Close = %v, want ErrHubClosed", err)
	}
}

func TestPickHealthyLabelsAndRuntimes(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool { return true },
	})
	firstCfg := fakedaemon.DefaultConfig()
	firstCfg.DaemonID = "daemon-a"
	firstCfg.RuntimeName = "echo1"
	firstCfg.Labels = map[string]string{"pool": "a", "region": "cn"}
	first, err := fakedaemon.Dial(context.Background(), addr, firstCfg)
	if err != nil {
		t.Fatalf("first Dial() error = %v", err)
	}
	defer first.Close()
	secondCfg := fakedaemon.DefaultConfig()
	secondCfg.DaemonID = "daemon-b"
	secondCfg.RuntimeName = "echo1"
	secondCfg.Labels = map[string]string{"pool": "b", "region": "cn"}
	second, err := fakedaemon.Dial(context.Background(), addr, secondCfg)
	if err != nil {
		t.Fatalf("second Dial() error = %v", err)
	}
	defer second.Close()
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 2 }) {
		t.Fatal("daemons were not registered")
	}

	if id, ok := hub.PickHealthy(runtimev1.RuntimeType_NORMAL, "echo1", map[string]string{"pool": "a"}, nil); !ok || id != "daemon-a" {
		t.Fatalf("pool a = %q, %v", id, ok)
	}
	if id, ok := hub.PickHealthy(runtimev1.RuntimeType_NORMAL, "echo1", map[string]string{"pool": "b"}, nil); !ok || id != "daemon-b" {
		t.Fatalf("pool b = %q, %v", id, ok)
	}
	if _, ok := hub.PickHealthy(runtimev1.RuntimeType_NORMAL, "react1", nil, nil); ok {
		t.Fatal("unknown runtime name matched")
	}
	if _, ok := hub.PickHealthy(runtimev1.RuntimeType_NORMAL, "echo1", map[string]string{"pool": "missing"}, nil); ok {
		t.Fatal("missing label matched")
	}
}

func TestPickHealthy(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool { return true },
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-1"
	cfg.AuthToken = "token-1"
	cfg.Labels = map[string]string{"pool": "a"}
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon was not registered")
	}

	if id, ok := hub.PickHealthy(runtimev1.RuntimeType_NORMAL, "fake1", map[string]string{"pool": "a"}, nil); !ok || id != "daemon-1" {
		t.Fatalf("PickHealthy() = %q, %v", id, ok)
	}
	if _, ok := hub.PickHealthy(runtimev1.RuntimeType_LONGTERM, "fake1", nil, nil); ok {
		t.Fatal("PickHealthy() matched wrong runtime type")
	}
	if _, ok := hub.PickHealthy(runtimev1.RuntimeType_NORMAL, "unknown", nil, nil); ok {
		t.Fatal("PickHealthy() matched unknown runtime name")
	}
}

func TestPickHealthyRequiresEveryCapability(t *testing.T) {
	hub, addr := startHub(t, Config{
		HelloTimeout: time.Second,
		Authenticate: func(daemonID, token string) bool { return true },
	})
	plain := fakedaemon.DefaultConfig()
	plain.DaemonID = "daemon-plain"
	plain.AuthToken = "token"
	plain.RuntimeName = "cap1"
	first, err := fakedaemon.Dial(context.Background(), addr, plain)
	if err != nil {
		t.Fatalf("Dial(plain) error = %v", err)
	}
	defer first.Close()

	// session and sandbox used to be mutually exclusive placement types.
	full := fakedaemon.DefaultConfig()
	full.DaemonID = "daemon-full"
	full.AuthToken = "token"
	full.RuntimeName = "cap1"
	full.Capabilities = map[string]string{"session": "true", "sandbox": "true"}
	second, err := fakedaemon.Dial(context.Background(), addr, full)
	if err != nil {
		t.Fatalf("Dial(full) error = %v", err)
	}
	defer second.Close()

	if !waitFor(t, time.Second, func() bool { return hub.Count() == 2 }) {
		t.Fatal("daemons were not registered")
	}

	if _, ok := hub.PickHealthy(0, "cap1", nil, []string{"session", "sandbox"}); !ok {
		t.Fatal("combined session+sandbox request matched no daemon")
	}
	id, ok := hub.PickHealthy(0, "cap1", nil, []string{"session", "sandbox"})
	if !ok || id != "daemon-full" {
		t.Fatalf("combined request = %q, %v, want daemon-full", id, ok)
	}
	if _, ok := hub.PickHealthy(0, "cap1", nil, []string{"session", "providers"}); ok {
		t.Fatal("missing capability still matched")
	}
	if _, ok := hub.PickHealthy(0, "cap1", nil, []string{"session"}); !ok {
		t.Fatal("single capability request matched no daemon")
	}
}

func TestDisconnectClosesStreamAndFiresOffline(t *testing.T) {
	offline := make(chan string, 1)
	hub, addr := startHub(t, Config{
		HelloTimeout:         time.Second,
		HeartbeatCheckPeriod: time.Hour,
		Authenticate:         func(daemonID, token string) bool { return true },
		OnOffline: func(id string) {
			select {
			case offline <- id:
			default:
			}
		},
	})
	cfg := fakedaemon.DefaultConfig()
	cfg.DaemonID = "daemon-disconnect"
	daemon, err := fakedaemon.Dial(context.Background(), addr, cfg)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer daemon.Close()
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 1 }) {
		t.Fatal("daemon was not registered")
	}

	hub.Disconnect("daemon-disconnect")
	if !waitFor(t, time.Second, func() bool { return hub.Count() == 0 }) {
		t.Fatal("disconnect did not remove the daemon")
	}
	select {
	case id := <-offline:
		if id != "daemon-disconnect" {
			t.Fatalf("offline id = %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("OnOffline was not called")
	}
}
