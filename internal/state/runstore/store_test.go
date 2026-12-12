// Levier — internal/state/runstore
//
// PostgreSQL RunStore integration tests.
//
// Copyright 2026 The Levier Authors.
package runstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/platform/db"
	"github.com/fluffyTighnari/levier/internal/platform/id"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if os.Getenv("MIDDLEWARE_TEST_POSTGRES") != "1" {
		t.Skip("MIDDLEWARE_TEST_POSTGRES is not set to 1")
	}
	dsn := os.Getenv("MIDDLEWARE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("MIDDLEWARE_TEST_DATABASE_URL is not set")
	}

	ctx := context.Background()
	schema := strings.ToLower("mw_test_" + id.New())
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("NewWithConfig() error = %v", err)
	}
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		pool.Close()
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE")
		pool.Close()
	})
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
	return pool
}

func createApp(t *testing.T, store *Store) App {
	t.Helper()
	app, err := store.CreateApp(context.Background(), App{
		AppID:      "app-" + id.New(),
		Name:       "app-" + id.New(),
		APIKeyHash: "hash-" + id.New(),
	})
	if err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	return app
}

func TestCreateRunAndGetRun(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)

	params := json.RawMessage(`{"max_steps":8}`)
	run, err := store.CreateRun(ctx, Run{
		RunID:          "run-" + id.New(),
		AppID:          app.AppID,
		IdempotencyKey: "idem-1",
		RequestHash:    "hash-1",
		Runtime:        "normal",
		RuntimeName:    "echo1",
		Params:         params,
		Model:          json.RawMessage(`{"provider":"anthropic","model":"claude-test"}`),
		TraceID:        "trace-1",
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	if run.Status != "queued" {
		t.Fatalf("status = %q, want queued", run.Status)
	}
	if run.RunTimeoutMS != 1_800_000 {
		t.Fatalf("timeout = %d", run.RunTimeoutMS)
	}

	got, err := store.GetRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got.AppID != app.AppID || got.RuntimeName != "echo1" || got.TraceID != "trace-1" {
		t.Fatalf("run = %+v", got)
	}
	var gotParams, wantParams any
	if err := json.Unmarshal(got.Params, &gotParams); err != nil {
		t.Fatalf("decode params: %v", err)
	}
	if err := json.Unmarshal(params, &wantParams); err != nil {
		t.Fatalf("decode want params: %v", err)
	}
	if !reflect.DeepEqual(gotParams, wantParams) {
		t.Fatalf("params = %s, want %s", got.Params, params)
	}

	if _, err := store.GetRun(ctx, "missing"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("GetRun(missing) error = %v, want ErrRunNotFound", err)
	}
}

func TestCreateRunStoresRequiredCapabilities(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)

	run, err := store.CreateRun(ctx, Run{
		RunID:        "run-" + id.New(),
		AppID:        app.AppID,
		Runtime:      "sandbox",
		RuntimeName:  "echo1",
		RequiredCaps: []string{"sandbox", "session"},
		Model:        json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}

	got, err := store.GetRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if !reflect.DeepEqual(got.RequiredCaps, []string{"sandbox", "session"}) {
		t.Fatalf("required caps = %v, want [sandbox session]", got.RequiredCaps)
	}

	// A run without requirements reads back as empty, not as a NULL error.
	plain, err := store.CreateRun(ctx, Run{
		RunID:       "run-" + id.New(),
		AppID:       app.AppID,
		Runtime:     "normal",
		RuntimeName: "echo1",
		Model:       json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateRun(plain) error = %v", err)
	}
	gotPlain, err := store.GetRun(ctx, plain.RunID)
	if err != nil {
		t.Fatalf("GetRun(plain) error = %v", err)
	}
	if len(gotPlain.RequiredCaps) != 0 {
		t.Fatalf("required caps = %v, want empty", gotPlain.RequiredCaps)
	}
}

func TestCreateRunIdempotency(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)

	first, err := store.CreateRun(ctx, Run{
		RunID:          "run-" + id.New(),
		AppID:          app.AppID,
		RuntimeName:    "react1",
		IdempotencyKey: "same-key",
		RequestHash:    "hash-a",
	})
	if err != nil {
		t.Fatalf("first CreateRun() error = %v", err)
	}

	second, err := store.CreateRun(ctx, Run{
		RunID:          "run-" + id.New(),
		AppID:          app.AppID,
		RuntimeName:    "react1",
		IdempotencyKey: "same-key",
		RequestHash:    "hash-a",
	})
	if err != nil {
		t.Fatalf("second CreateRun() error = %v", err)
	}
	if second.RunID != first.RunID {
		t.Fatalf("second run ID = %q, want %q", second.RunID, first.RunID)
	}

	_, err = store.CreateRun(ctx, Run{
		RunID:          "run-" + id.New(),
		AppID:          app.AppID,
		RuntimeName:    "react1",
		IdempotencyKey: "same-key",
		RequestHash:    "hash-b",
	})
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflicting CreateRun() error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestAppendEventIsIdempotentAndAdvancesProjection(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, err := store.CreateRun(ctx, Run{
		RunID:       "run-" + id.New(),
		AppID:       app.AppID,
		RuntimeName: "react1",
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}

	event := Event{
		RunID:   run.RunID,
		Attempt: 1,
		Seq:     1,
		Source:  "daemon",
		Type:    "RUN_STATUS",
		Payload: json.RawMessage(`{"status":"running"}`),
	}
	result, err := store.AppendEvent(ctx, event)
	if err != nil || !result.Inserted {
		t.Fatalf("first AppendEvent() result=%+v error=%v", result, err)
	}
	result, err = store.AppendEvent(ctx, event)
	if err != nil {
		t.Fatalf("duplicate AppendEvent() error = %v", err)
	}
	if result.Inserted {
		t.Fatal("duplicate AppendEvent() inserted = true, want false")
	}

	var count int
	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM run_events WHERE run_id = $1", run.RunID,
	).Scan(&count); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if count != 1 {
		t.Fatalf("event count = %d, want 1", count)
	}

	events, err := store.ListEvents(ctx, run.RunID, 0, 0, 10)
	if err != nil || len(events) != 1 || events[0].Type != "RUN_STATUS" {
		t.Fatalf("ListEvents() = %+v, %v", events, err)
	}

	got, err := store.GetRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got.LastEventAttempt != 1 || got.LastEventSeq != 1 {
		t.Fatalf("projection = (%d,%d), want (1,1)", got.LastEventAttempt, got.LastEventSeq)
	}

	// A newer attempt advances the projection.
	if _, err := store.AppendEvent(ctx, Event{
		RunID: run.RunID, Attempt: 2, Seq: 1, Source: "daemon", Type: "RUN_STATUS",
	}); err != nil {
		t.Fatalf("append attempt 2: %v", err)
	}
	got, _ = store.GetRun(ctx, run.RunID)
	if got.LastEventAttempt != 2 || got.LastEventSeq != 1 {
		t.Fatalf("projection = (%d,%d), want (2,1)", got.LastEventAttempt, got.LastEventSeq)
	}

	// An older attempt must not move the watermark backwards.
	if _, err := store.AppendEvent(ctx, Event{
		RunID: run.RunID, Attempt: 1, Seq: 9, Source: "daemon", Type: "RUN_STATUS",
	}); err != nil {
		t.Fatalf("append old attempt: %v", err)
	}
	got, _ = store.GetRun(ctx, run.RunID)
	if got.LastEventAttempt != 2 || got.LastEventSeq != 1 {
		t.Fatalf("projection moved backwards: (%d,%d)", got.LastEventAttempt, got.LastEventSeq)
	}
}

func TestAssignRunAndUpdateStatus(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, err := store.CreateRun(ctx, Run{
		RunID:       "run-" + id.New(),
		AppID:       app.AppID,
		RuntimeName: "react1",
		Input:       json.RawMessage(`[{"role":"user","content":"hello"}]`),
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	if string(run.Input) != `[{"role": "user", "content": "hello"}]` &&
		string(run.Input) != `[{"role":"user","content":"hello"}]` {
		t.Fatalf("input = %s", run.Input)
	}

	assigned, err := store.AssignRun(ctx, Assignment{
		RunID:              run.RunID,
		ExpectedStatus:     StatusQueued,
		ExpectedAttempt:    0,
		ExpectedLeaseEpoch: 0,
		Attempt:            1,
		LeaseEpoch:         1,
		DaemonID:           "daemon-1",
	})
	if err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}
	if assigned.Status != "assigned" || assigned.Attempt != 1 || assigned.LeaseEpoch != 1 {
		t.Fatalf("assigned = %+v", assigned)
	}
	if assigned.AssignedDaemonID != "daemon-1" || assigned.AssignedAt == nil {
		t.Fatalf("assigned daemon/time = %+v", assigned)
	}

	if _, err := store.Transition(ctx, Transition{
		RunID:              run.RunID,
		ExpectedStatus:     StatusAssigned,
		ToStatus:           StatusRunning,
		ExpectedAttempt:    1,
		ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("Transition(running) error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID:              run.RunID,
		ExpectedStatus:     StatusRunning,
		ToStatus:           StatusCompleted,
		ExpectedAttempt:    1,
		ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("Transition(completed) error = %v", err)
	}
	current, _ := store.GetRun(ctx, run.RunID)
	if current.Status != "completed" {
		t.Fatalf("status = %q", current.Status)
	}

	if _, err := store.Transition(ctx, Transition{
		RunID:              run.RunID,
		ExpectedStatus:     StatusRunning,
		ToStatus:           StatusFailed,
		ExpectedAttempt:    2,
		ExpectedLeaseEpoch: 2,
	}); !errors.Is(err, ErrRunNotAssignable) {
		t.Fatalf("stale Transition() error = %v, want ErrRunNotAssignable", err)
	}
}

func TestAppendEventOutOfOrderAndGap(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}

	makeEvent := func(seq int64) Event {
		return Event{
			RunID: run.RunID, Attempt: 1, Seq: seq, Source: "daemon",
			Type: "RUN_STATUS", Payload: json.RawMessage(`{"status":"running"}`),
			LeaseEpoch: 1,
		}
	}
	result, err := store.AppendEvent(ctx, makeEvent(2))
	if err != nil || !result.Inserted || result.Gap {
		t.Fatalf("seq2 result = %+v, %v", result, err)
	}
	result, err = store.AppendEvent(ctx, makeEvent(1))
	if err != nil || !result.Inserted {
		t.Fatalf("seq1 result = %+v, %v", result, err)
	}
	result, err = store.AppendEvent(ctx, makeEvent(20))
	if err != nil || !result.Inserted || !result.Gap || result.GapSize != 17 {
		t.Fatalf("seq20 result = %+v, %v", result, err)
	}
	result, err = store.AppendEvent(ctx, makeEvent(2))
	if err != nil || result.Inserted {
		t.Fatalf("duplicate result = %+v, %v", result, err)
	}

	current, _ := store.GetRun(ctx, run.RunID)
	if current.LastEventAttempt != 1 || current.LastEventSeq != 20 {
		t.Fatalf("projection = (%d,%d), want (1,20)", current.LastEventAttempt, current.LastEventSeq)
	}

	var count int
	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM run_events WHERE run_id = $1", run.RunID,
	).Scan(&count); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if count != 3 {
		t.Fatalf("event count = %d, want 3", count)
	}
}

func TestAppendEventStaleAndEphemeral(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 2, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}

	result, err := store.AppendEvent(ctx, Event{
		RunID: run.RunID, Attempt: 1, Seq: 1, Source: "daemon",
		Type: "RUN_STATUS", LeaseEpoch: 1,
	})
	if err != nil || !result.Stale || result.Inserted {
		t.Fatalf("stale result = %+v, %v", result, err)
	}
	if _, err := store.AppendEvent(ctx, Event{
		RunID: run.RunID, Attempt: 1, Seq: 1, Source: "daemon",
		Type: "RUN_STATUS", LeaseEpoch: 2, Ephemeral: true,
	}); !errors.Is(err, ErrEphemeralEvent) {
		t.Fatalf("ephemeral error = %v", err)
	}
	if _, err := store.AppendEvent(ctx, Event{
		RunID: run.RunID, Attempt: 1, Seq: 1, Source: "mw",
		Type: "RUN_STATUS", LeaseEpoch: 2,
	}); !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("mw seq error = %v", err)
	}
	if _, err := store.AppendEvent(ctx, Event{
		RunID: run.RunID, Attempt: 1, Seq: MWSeqBase, Source: "daemon",
		Type: "RUN_STATUS", LeaseEpoch: 2,
	}); !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("daemon reserved seq error = %v", err)
	}
}

func TestListEventsPaginationNoDuplicatesOrMisses(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	for attempt := 1; attempt <= 2; attempt++ {
		maxSeq := 5
		if attempt == 2 {
			maxSeq = 3
		}
		for seq := 1; seq <= maxSeq; seq++ {
			if _, err := store.AppendEvent(ctx, Event{
				RunID: run.RunID, Attempt: attempt, Seq: int64(seq), Source: "daemon",
				Type: "MESSAGE_COMPLETED", Payload: json.RawMessage(`{"ok":true}`),
			}); err != nil {
				t.Fatalf("append (%d,%d): %v", attempt, seq, err)
			}
		}
	}

	var afterAttempt int32
	var afterSeq int64
	var collected []Event
	for {
		page, err := store.ListEvents(ctx, run.RunID, afterAttempt, afterSeq, 2)
		if err != nil {
			t.Fatalf("ListEvents() error = %v", err)
		}
		if len(page) == 0 {
			break
		}
		collected = append(collected, page...)
		last := page[len(page)-1]
		afterAttempt = int32(last.Attempt)
		afterSeq = last.Seq
	}
	if len(collected) != 8 {
		t.Fatalf("collected %d events, want 8", len(collected))
	}
	seen := make(map[string]bool)
	wantAttempt, wantSeq := 1, int64(1)
	for _, event := range collected {
		key := fmt.Sprintf("%d/%d", event.Attempt, event.Seq)
		if seen[key] {
			t.Fatalf("duplicate event %s", key)
		}
		seen[key] = true
		if event.Attempt != wantAttempt || event.Seq != wantSeq {
			t.Fatalf("event = (%d,%d), want (%d,%d)", event.Attempt, event.Seq, wantAttempt, wantSeq)
		}
		wantSeq++
		if wantSeq > 5 && wantAttempt == 1 {
			wantAttempt = 2
			wantSeq = 1
		}
	}

	capped, err := store.ListEvents(ctx, run.RunID, 0, 0, 5000)
	if err != nil || len(capped) != 8 {
		t.Fatalf("capped ListEvents() = %d, %v; want 8", len(capped), err)
	}
}

func TestListSessionEventsAcrossRuns(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	first, _ := store.CreateRun(ctx, Run{
		RunID: "run-" + id.New(), AppID: app.AppID,
		Runtime: "longterm", RuntimeName: "longterm1", SessionID: "session-1",
	})
	time.Sleep(2 * time.Millisecond)
	second, _ := store.CreateRun(ctx, Run{
		RunID: "run-" + id.New(), AppID: app.AppID,
		Runtime: "longterm", RuntimeName: "longterm1", SessionID: "session-1",
	})
	for _, run := range []Run{first, second} {
		for seq := int64(1); seq <= 2; seq++ {
			if _, err := store.AppendEvent(ctx, Event{
				RunID: run.RunID, Attempt: 1, Seq: seq, Source: "daemon",
				Type: "MESSAGE_COMPLETED", Payload: json.RawMessage(`{"ok":true}`),
			}); err != nil {
				t.Fatalf("append session event: %v", err)
			}
		}
	}

	events, err := store.ListSessionEvents(ctx, "session-1", 0, 0, 10)
	if err != nil {
		t.Fatalf("ListSessionEvents() error = %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("session events = %d, want 4", len(events))
	}
	if events[0].RunID != first.RunID || events[2].RunID != second.RunID {
		t.Fatalf("session order = %+v", events)
	}
	if events[0].Seq != 1 || events[1].Seq != 2 || events[2].Seq != 1 || events[3].Seq != 2 {
		t.Fatalf("session seq order = %+v", events)
	}

	page, err := store.ListSessionEvents(ctx, "session-1", 1, 1, 10)
	if err != nil || len(page) != 2 {
		t.Fatalf("session page = %+v, %v; want 2", page, err)
	}
}

func TestConcurrentTransitionOnlyOneSucceeds(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.Transition(ctx, Transition{
				RunID: run.RunID, ExpectedStatus: StatusAssigned,
				ToStatus: StatusRunning, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
			})
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	successes := 0
	failures := 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrRunNotAssignable) {
			failures++
		} else {
			t.Fatalf("Transition() error = %v", err)
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("successes=%d failures=%d", successes, failures)
	}
}

func TestIllegalTransitionAndTerminalGuard(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})

	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ToStatus: StatusRunning, ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
	}); !errors.Is(err, ErrRunNotAssignable) && !errors.Is(err, ErrInvalidRun) {
		t.Fatalf("illegal queued->running error = %v", err)
	}

	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusAssigned,
		ToStatus: StatusRunning, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("assigned->running error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusRunning,
		ToStatus: StatusCompleted, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("running->completed error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusCompleted,
		ToStatus: StatusRunning, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
	}); !errors.Is(err, ErrRunNotAssignable) {
		t.Fatalf("terminal transition error = %v", err)
	}
}

func TestEventDoesNotChangeRunStatus(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})

	if _, err := store.AppendEvent(ctx, Event{
		RunID: run.RunID, Attempt: 1, Seq: 1, Source: "daemon",
		Type: "RUN_STATUS", Payload: json.RawMessage(`{"status":"running"}`),
	}); err != nil {
		t.Fatalf("AppendEvent() error = %v", err)
	}
	current, _ := store.GetRun(ctx, run.RunID)
	if current.Status != StatusQueued {
		t.Fatalf("status = %q, want queued; events must not write status", current.Status)
	}
}

func TestListActiveRunsAndRequeue(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}
	active, err := store.ListActiveRunsForDaemon(ctx, "daemon-1")
	if err != nil || len(active) != 1 || active[0].RunID != run.RunID {
		t.Fatalf("active = %+v, %v", active, err)
	}
	requeued, err := store.RequeueRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("RequeueRun() error = %v", err)
	}
	if requeued.Status != StatusQueued || requeued.Attempt != 1 || requeued.LeaseEpoch != 2 {
		t.Fatalf("requeued = %+v", requeued)
	}
	if requeued.AssignedDaemonID != "" || requeued.AssignedAt != nil {
		t.Fatalf("assignment was not cleared: %+v", requeued)
	}
	active, err = store.ListActiveRunsForDaemon(ctx, "daemon-1")
	if err != nil || len(active) != 0 {
		t.Fatalf("active after requeue = %+v, %v", active, err)
	}
}

func TestWaitingRunCanBeRequeued(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusAssigned,
		ToStatus: StatusRunning, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("Transition(running) error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusRunning,
		ToStatus: StatusWaiting, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("Transition(waiting) error = %v", err)
	}
	active, err := store.ListActiveRunsForDaemon(ctx, "daemon-1")
	if err != nil || len(active) != 0 {
		t.Fatalf("waiting run appeared active: %+v, %v", active, err)
	}
	requeued, err := store.RequeueRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("RequeueRun(waiting) error = %v", err)
	}
	if requeued.Status != StatusQueued || requeued.Attempt != 1 || requeued.LeaseEpoch != 2 {
		t.Fatalf("requeued = %+v", requeued)
	}
	if requeued.AssignedDaemonID != "" || requeued.AssignedAt != nil {
		t.Fatalf("assignment was not cleared: %+v", requeued)
	}
}

func TestRequeueRunWithResumePayloadIsOneShot(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusAssigned,
		ToStatus: StatusRunning, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("Transition(running) error = %v", err)
	}
	requeued, err := store.RequeueRunWithResume(ctx, run.RunID, json.RawMessage(`{"approved":true}`))
	if err != nil {
		t.Fatalf("RequeueRunWithResume() error = %v", err)
	}
	var resumePayload map[string]bool
	if err := json.Unmarshal(requeued.ResumeJSON, &resumePayload); err != nil || !resumePayload["approved"] {
		t.Fatalf("resume payload = %s, %v", requeued.ResumeJSON, err)
	}
	assigned, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: requeued.Attempt, ExpectedLeaseEpoch: requeued.LeaseEpoch,
		Attempt: 2, LeaseEpoch: 3, DaemonID: "daemon-1",
	})
	if err != nil {
		t.Fatalf("AssignRun(resumed) error = %v", err)
	}
	if string(assigned.ResumeJSON) == "" {
		t.Fatal("resume payload was cleared before the run started")
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusAssigned,
		ToStatus: StatusRunning, ExpectedAttempt: assigned.Attempt, ExpectedLeaseEpoch: assigned.LeaseEpoch,
	}); err != nil {
		t.Fatalf("Transition(running) error = %v", err)
	}
	current, err := store.GetRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if len(current.ResumeJSON) != 0 {
		t.Fatalf("stored resume payload was not cleared after start: %s", current.ResumeJSON)
	}
}

func TestListActiveRuns(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusAssigned,
		ToStatus: StatusRunning, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("Transition(running) error = %v", err)
	}
	runs, err := store.ListActiveRuns(ctx)
	if err != nil {
		t.Fatalf("ListActiveRuns() error = %v", err)
	}
	found := false
	for _, active := range runs {
		if active.RunID == run.RunID {
			found = true
		}
		if active.Status != StatusAssigned && active.Status != StatusRunning {
			t.Fatalf("unexpected active status %q", active.Status)
		}
	}
	if !found {
		t.Fatalf("running run missing from %+v", runs)
	}
}

func TestRequeueRunKeepsTerminalAttempt(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}
	if _, err := store.Transition(ctx, Transition{
		RunID: run.RunID, ExpectedStatus: StatusAssigned,
		ToStatus: StatusRunning, ExpectedAttempt: 1, ExpectedLeaseEpoch: 1,
	}); err != nil {
		t.Fatalf("Transition(running) error = %v", err)
	}
	if _, err := store.AppendEvent(ctx, Event{
		RunID: run.RunID, Attempt: 1, Seq: 1, Source: "daemon",
		Type: "RUN_STATUS", LeaseEpoch: 1,
		Payload: []byte(`{"status":"cancelled"}`),
	}); err != nil {
		t.Fatalf("AppendEvent() error = %v", err)
	}
	if _, err := store.RequeueRun(ctx, run.RunID); !errors.Is(err, ErrRunNotAssignable) {
		t.Fatalf("RequeueRun() error = %v, want ErrRunNotAssignable", err)
	}
	current, err := store.GetRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if current.Status != StatusRunning || current.LeaseEpoch != 1 {
		t.Fatalf("run was requeued after terminal event: %+v", current)
	}
}

func TestListQueuedRuns(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	queued, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	assigned, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: assigned.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}
	runs, err := store.ListQueuedRuns(ctx)
	if err != nil {
		t.Fatalf("ListQueuedRuns() error = %v", err)
	}
	found := false
	for _, run := range runs {
		if run.RunID == assigned.RunID {
			t.Fatalf("assigned run listed as queued")
		}
		if run.RunID == queued.RunID {
			found = true
		}
	}
	if !found {
		t.Fatalf("queued run missing from %+v", runs)
	}
}

func TestRunPersistsAcrossStoreInstances(t *testing.T) {
	pool := testPool(t)
	store := New(pool)
	ctx := context.Background()
	app := createApp(t, store)
	run, err := store.CreateRun(ctx, Run{
		RunID:       "run-" + id.New(),
		AppID:       app.AppID,
		RuntimeName: "react1",
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}

	other := New(pool)
	got, err := other.GetRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("second Store GetRun() error = %v", err)
	}
	if got.RunID != run.RunID {
		t.Fatalf("run ID = %q, want %q", got.RunID, run.RunID)
	}
}

func TestInvalidEventRejected(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})

	for _, event := range []Event{
		{RunID: run.RunID, Attempt: 0, Seq: 1, Source: "daemon", Type: "RUN_STATUS"},
		{RunID: run.RunID, Attempt: 1, Seq: 0, Source: "daemon", Type: "RUN_STATUS"},
		{RunID: run.RunID, Attempt: 1, Seq: 1, Source: "bad", Type: "RUN_STATUS"},
		{RunID: run.RunID, Attempt: 1, Seq: 1, Source: "daemon", Type: ""},
		{RunID: run.RunID, Attempt: 1, Seq: 1, Source: "daemon", Type: "RUN_STATUS", Payload: json.RawMessage(`{bad`)},
	} {
		if _, err := store.AppendEvent(ctx, event); !errors.Is(err, ErrInvalidEvent) {
			t.Fatalf("AppendEvent(%+v) error = %v, want ErrInvalidEvent", event, err)
		}
	}
}

func TestGetSession(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)

	if _, err := store.pool.Exec(ctx, `
		INSERT INTO sessions (
			session_id, app_id, status, current_run_id, last_daemon_id, expires_at
		) VALUES ('session-1', $1, 'active', 'run-9', 'daemon-9', now() + interval '1 hour')
	`, app.AppID); err != nil {
		t.Fatalf("insert session: %v", err)
	}

	session, err := store.GetSession(ctx, "session-1")
	if err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
	if session.SessionID != "session-1" || session.AppID != app.AppID ||
		session.Status != "active" || session.CurrentRunID != "run-9" ||
		session.LastDaemonID != "daemon-9" || session.ExpiresAt == nil {
		t.Fatalf("session = %+v", session)
	}

	if _, err := store.GetSession(ctx, "missing"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("missing session error = %v", err)
	}
}

func TestAppendMWEventUsesReservedSeq(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, err := store.CreateRun(ctx, Run{
		RunID:       "run-" + id.New(),
		AppID:       app.AppID,
		Runtime:     "normal",
		RuntimeName: "echo1",
		Params:      json.RawMessage(`{}`),
		Model:       json.RawMessage(`{"provider":"anthropic","model":"claude-test"}`),
		TraceID:     "trace-mw",
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}

	first, err := store.AppendMWEvent(ctx, Event{
		RunID:   run.RunID,
		Type:    "RUN_STATUS",
		Payload: json.RawMessage(`{"status":"cancelled"}`),
	})
	if err != nil {
		t.Fatalf("AppendMWEvent() error = %v", err)
	}
	if first.Source != "mw" || first.Seq < MWSeqBase {
		t.Fatalf("event source/seq = %s/%d", first.Source, first.Seq)
	}
	if first.Attempt != 0 {
		t.Fatalf("attempt = %d, want 0 for a queued run", first.Attempt)
	}

	second, err := store.AppendMWEvent(ctx, Event{
		RunID:   run.RunID,
		Type:    "RUN_STATUS",
		Payload: json.RawMessage(`{"status":"timeout"}`),
	})
	if err != nil {
		t.Fatalf("second AppendMWEvent() error = %v", err)
	}
	if second.Seq <= first.Seq {
		t.Fatalf("seq did not advance: %d then %d", first.Seq, second.Seq)
	}

	got, err := store.GetRun(ctx, run.RunID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got.LastEventSeq != 0 {
		t.Fatalf("MW event advanced daemon watermark to %d", got.LastEventSeq)
	}

	events, err := store.ListEvents(ctx, run.RunID, 0, 0, 10)
	if err != nil {
		t.Fatalf("ListEvents() error = %v", err)
	}
	if len(events) != 2 || events[0].Source != "mw" || events[1].Source != "mw" {
		t.Fatalf("events = %+v", events)
	}
}

func TestCustomEventRoundTrip(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, _ := store.CreateRun(ctx, Run{RunID: "run-" + id.New(), AppID: app.AppID, RuntimeName: "react1"})
	if _, err := store.AssignRun(ctx, Assignment{
		RunID: run.RunID, ExpectedStatus: StatusQueued,
		ExpectedAttempt: 0, ExpectedLeaseEpoch: 0,
		Attempt: 1, LeaseEpoch: 1, DaemonID: "daemon-1",
	}); err != nil {
		t.Fatalf("AssignRun() error = %v", err)
	}

	result, err := store.AppendEvent(ctx, Event{
		RunID:         run.RunID,
		Attempt:       1,
		Seq:           1,
		Source:        "daemon",
		Type:          "CUSTOM",
		Name:          "graph.node.started",
		SchemaVersion: "1",
		Payload:       json.RawMessage(`{"node":"research"}`),
		LeaseEpoch:    1,
	})
	if err != nil || !result.Inserted {
		t.Fatalf("AppendEvent() = %+v, %v", result, err)
	}

	events, err := store.ListEvents(ctx, run.RunID, 0, 0, 10)
	if err != nil {
		t.Fatalf("ListEvents() error = %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %+v", events)
	}
	if events[0].Type != "CUSTOM" || events[0].Name != "graph.node.started" || events[0].SchemaVersion != "1" {
		t.Fatalf("custom event = %+v", events[0])
	}
}

func TestRunTenantScopeAndFilter(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)

	first, err := store.CreateRun(ctx, Run{
		RunID:       "run-" + id.New(),
		AppID:       app.AppID,
		TenantID:    "tenant-a",
		RuntimeName: "echo1",
		TraceID:     "trace-a",
	})
	if err != nil {
		t.Fatalf("CreateRun(tenant-a) error = %v", err)
	}
	second, err := store.CreateRun(ctx, Run{
		RunID:       "run-" + id.New(),
		AppID:       app.AppID,
		TenantID:    "tenant-b",
		RuntimeName: "echo1",
		TraceID:     "trace-b",
	})
	if err != nil {
		t.Fatalf("CreateRun(tenant-b) error = %v", err)
	}

	got, err := store.GetRun(ctx, first.RunID)
	if err != nil || got.TenantID != "tenant-a" {
		t.Fatalf("GetRun() = %+v, %v", got, err)
	}

	page, err := store.ListRuns(ctx, RunFilter{TenantID: "tenant-a", Limit: 10})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if len(page.Runs) != 1 || page.Runs[0].RunID != first.RunID {
		t.Fatalf("tenant-a runs = %+v", page.Runs)
	}
	for _, run := range page.Runs {
		if run.RunID == second.RunID {
			t.Fatalf("tenant-b run leaked into tenant-a filter")
		}
	}

	tracePage, err := store.ListRuns(ctx, RunFilter{TraceID: "trace-a", Limit: 10})
	if err != nil {
		t.Fatalf("ListRuns(trace-a) error = %v", err)
	}
	if len(tracePage.Runs) != 1 || tracePage.Runs[0].RunID != first.RunID {
		t.Fatalf("trace-a runs = %+v", tracePage.Runs)
	}
}

func createSessionRun(t *testing.T, store *Store, appID, sessionID string) Run {
	t.Helper()
	run, err := store.CreateRun(context.Background(), Run{
		RunID:        id.New(),
		AppID:        appID,
		Runtime:      "longterm",
		RuntimeName:  "echo1",
		SessionID:    sessionID,
		RequiredCaps: []string{"session"},
		Params:       json.RawMessage(`{}`),
		Input:        json.RawMessage(`[]`),
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	return run
}

// A session lease admits exactly one run at a time and frees once released.
func TestAcquireSessionRunSerializesRuns(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	sessionID := "session-lease-" + id.New()
	if _, err := store.EnsureSession(ctx, sessionID, app.AppID, ""); err != nil {
		t.Fatalf("EnsureSession() error = %v", err)
	}
	runA := createSessionRun(t, store, app.AppID, sessionID)
	runB := createSessionRun(t, store, app.AppID, sessionID)

	ok, err := store.AcquireSessionRun(ctx, sessionID, runA.RunID)
	if err != nil || !ok {
		t.Fatalf("AcquireSessionRun(A) = %v, %v; want true, nil", ok, err)
	}
	ok, err = store.AcquireSessionRun(ctx, sessionID, runB.RunID)
	if err != nil {
		t.Fatalf("AcquireSessionRun(B) error = %v", err)
	}
	if ok {
		t.Fatal("B acquired the lease while A was still active")
	}

	if err := store.ReleaseSessionRun(ctx, sessionID, runA.RunID); err != nil {
		t.Fatalf("ReleaseSessionRun(A) error = %v", err)
	}
	ok, err = store.AcquireSessionRun(ctx, sessionID, runB.RunID)
	if err != nil || !ok {
		t.Fatalf("AcquireSessionRun(B after release) = %v, %v; want true, nil", ok, err)
	}
}

// Concurrent claims of one session produce a single winner: the CAS does not
// let two runs both believe they own the conversation.
func TestAcquireSessionRunConcurrentSingleWinner(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	sessionID := "session-race-" + id.New()
	if _, err := store.EnsureSession(ctx, sessionID, app.AppID, ""); err != nil {
		t.Fatalf("EnsureSession() error = %v", err)
	}
	const racers = 6
	runs := make([]Run, racers)
	for i := range runs {
		runs[i] = createSessionRun(t, store, app.AppID, sessionID)
	}
	results := make([]bool, racers)
	var wg sync.WaitGroup
	for i := range runs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			acquired, err := store.AcquireSessionRun(ctx, sessionID, runs[i].RunID)
			if err != nil {
				t.Errorf("AcquireSessionRun(%d) error = %v", i, err)
				return
			}
			results[i] = acquired
		}(i)
	}
	wg.Wait()
	winners := 0
	for _, acquired := range results {
		if acquired {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("lease winners = %d, want exactly 1", winners)
	}
}
