// Levier — control
//
// Split from control.go (P8R.3).
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/runtime/ports"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

var (
	errNoDaemon   = errors.New("no healthy daemon available")
	errAckTimeout = errors.New("task ack timed out")
)

// EventPublisher pushes events to App WebSocket subscribers.
type EventPublisher interface {
	Publish(appID, runID string, payload []byte)
}

// Config controls the minimal Control loop.
type Config struct {
	AckTimeout           time.Duration
	RetryDelay           time.Duration
	MaxPlacementAttempts int
	// WaitingTimeout bounds how long a paused run may wait for an external
	// decision. Zero keeps a waiting run alive until it is resumed or cancelled.
	WaitingTimeout time.Duration
	EventBuffer    int
	// EventShards splits event processing across independent queues keyed by run.
	// One shard reproduces the old single-loop behaviour.
	EventShards       int
	CriticalEventWait time.Duration
	// NonCriticalEventWait bounds how long ordinary events wait for room.
	NonCriticalEventWait time.Duration
	ToolConcurrency      int
	Publisher            EventPublisher
	Scheduler            Scheduler
	Tools                ToolInvoker
	Tasks                TaskStore
	LocalTools           LocalToolCanceller
	ModelProviders       ModelProviderResolver
	Checkpoints          CheckpointStore
	// Sessions locates the daemon that holds a session's conversation.
	Sessions SessionDirectory
	// SessionLeases serializes runs of one session so only one is active at a
	// time. Optional: when nil, dispatch does not gate on the lease.
	SessionLeases SessionLeases
	// EnsureDispatch, when set, is called once when a dispatch misses every
	// eligible daemon and the failure is retryable. It is the seam for
	// launch-on-miss: the hook may bring the required runtime up (for example a
	// sandbox container) so the retried dispatch can find it. A hook error is
	// logged and the run still defers retryably; making resources available is
	// best effort, not a reason to fail the run.
	EnsureDispatch func(ctx context.Context, run runstore.Run, request PlacementRequest) error
	// Approvals records the decision when a person answers a tool approval.
	Approvals       ApprovalDecider
	DaemonAvailable func(daemonID string) bool
	Logger          *slog.Logger
	Metrics         *observe.Registry
}

// ApprovalDecider records a person's decision on a pending tool call.
type ApprovalDecider interface {
	DecideApproval(ctx context.Context, runID string, approved bool) (string, error)
}

// ToolInvoker routes one ToolCallRequest.
type ToolInvoker interface {
	Invoke(ctx context.Context, runID, appID string, request *runtimev1.ToolCallRequest) *runtimev1.ToolCallResult
}

// TaskStore cancels and enqueues durable RunTasks.
type TaskStore interface {
	CancelRun(ctx context.Context, runID, reason string) (int, error)
	Enqueue(ctx context.Context, task workflow.Task) (workflow.Task, error)
}

// CheckpointStore persists and loads run- and session-scoped state.
type CheckpointStore interface {
	// SaveRunCheckpoint stores a checkpoint on the run itself: what a retry or a
	// resumed pause of that run continues from. A session's conversation lives
	// on the runtime, so there is no session-scoped domain.
	SaveRunCheckpoint(ctx context.Context, checkpoint runstore.Checkpoint) error
	// GetRunCheckpoint loads the run-scoped checkpoint for one run.
	GetRunCheckpoint(ctx context.Context, runID string) (runstore.Checkpoint, error)
}

// LocalToolCanceller fails pending App tool calls for a run.
type LocalToolCanceller interface {
	CancelLocalTools(appID, runID, code, message string)
}

// RunStore is the persistence subset used by Control.
type RunStore interface {
	GetRun(ctx context.Context, runID string) (runstore.Run, error)
	ListQueuedRuns(ctx context.Context) ([]runstore.Run, error)
	AssignRun(ctx context.Context, assignment runstore.Assignment) (runstore.Run, error)
	Transition(ctx context.Context, transition runstore.Transition) (runstore.Run, error)
	AppendEvent(ctx context.Context, event runstore.Event) (runstore.AppendResult, error)
	AppendMWEvent(ctx context.Context, event runstore.Event) (runstore.Event, error)
	ListActiveRuns(ctx context.Context) ([]runstore.Run, error)
	ListActiveRunsForDaemon(ctx context.Context, daemonID string) ([]runstore.Run, error)
	RequeueRun(ctx context.Context, runID string) (runstore.Run, error)
	RequeueRunWithResume(ctx context.Context, runID string, resume json.RawMessage) (runstore.Run, error)
}

// SessionDirectory tracks which daemon holds a session's conversation.
//
// Session content lives on the runtime, so placement has to send the next run of
// a session back to the daemon that has it.
type SessionDirectory interface {
	GetSession(ctx context.Context, sessionID string) (runstore.Session, error)
	SetSessionDaemon(ctx context.Context, sessionID, daemonID string) error
}

// SessionLeases serializes runs that share a session.
//
// Two runs of one session must not execute at the same time: they would both
// read the same conversation and write different continuations, branching it.
// AcquireSessionRun is a compare-and-swap that returns false while another
// active run of the session holds the lease.
type SessionLeases interface {
	AcquireSessionRun(ctx context.Context, sessionID, runID string) (bool, error)
	ReleaseSessionRun(ctx context.Context, sessionID, runID string) error
}

// MaterialAssembler supplies TaskAssign tools and MCP bindings.
type MaterialAssembler interface {
	AssembleTaskMaterials(ctx context.Context, appID string) (register.TaskMaterials, error)
}

// ModelProviderResolver resolves a logical provider/model into runtime settings.
type ModelProviderResolver interface {
	ResolveModelProfile(ctx context.Context, name, model string, params map[string]string) (register.ModelProfile, error)
	ResolveDefaultModelProfile(ctx context.Context, params map[string]string) (register.ModelProfile, error)
}

// DaemonHub is the local Runtime connection boundary used by Control.
//
// The split runtime-gateway path uses the narrow ports.RuntimeTransport and
// ports.RuntimePlacement interfaces instead.
type DaemonHub interface {
	Send(daemonID string, env *runtimev1.Envelope) error
	Reserve(daemonID string) bool
	Release(daemonID string)
	Disconnect(daemonID string)
	PickHealthy(runtimeType runtimev1.RuntimeType, runtimeName string, labels map[string]string, requiredCapabilities []string) (string, bool)
	Capabilities(daemonID string) map[string]string
}

type daemonCapabilities struct {
	runtimeName string
	runtimeType string
	values      map[string]string
}

// Control claims RUN_DISPATCH tasks, assigns daemons, and drives run state.
type Control struct {
	runs       RunStore
	transport  ports.RuntimeTransport
	dispatcher ports.RuntimeDispatcher
	placement  ports.RuntimePlacement
	materials  MaterialAssembler
	cfg        Config
	log        *slog.Logger
	metrics    *observe.Registry

	pendingMu      sync.Mutex
	pending        map[string]chan *runtimev1.TaskAck
	waitingMu      sync.Mutex
	capabilitiesMu sync.Mutex
	capabilities   map[string]daemonCapabilities
	// events is one queue per shard. A run always lands in the same shard, so its
	// events stay ordered while different runs are processed in parallel.
	events []chan *runtimev1.Envelope
	// ephemeral carries the live view (token deltas). Separate lane, separate
	// budget: these are never stored, so they must not consume durable capacity.
	ephemeral chan *runtimev1.Envelope

	toolMu     sync.Mutex
	toolClosed bool
	toolSlots  chan struct{}
	toolWG     sync.WaitGroup

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	staleEvents     atomic.Int64
	gapEvents       atomic.Int64
	ephemeralEvents atomic.Int64
	// ephemeralDrops counts live-view events shed because their lane was full.
	ephemeralDrops atomic.Int64
	criticalEvents atomic.Int64
	// Drop logging is rate limited so a flood is one line, not thousands.
	dropLogMu sync.Mutex
	dropLogAt time.Time
	// Update logging for ephemeral drops is rate limited the same way.
	ephemeralLogMu sync.Mutex
	ephemeralLogAt time.Time
}

// ephemeralBuffer bounds the live-view lane. It is deliberately smaller than
// the durable buffer: dropping a token delta costs a frame, dropping history
// costs the record of what happened.
const ephemeralBuffer = 256

// New returns a Control instance with one combined local Runtime hub.
func New(runs RunStore, hub DaemonHub, cfg Config, assemblers ...MaterialAssembler) *Control {
	control := NewWithPorts(runs, hubTransport{hub: hub}, hubPlacement{hub: hub}, cfg, assemblers...)
	if dispatcher, ok := hub.(ports.RuntimeDispatcher); ok {
		control.dispatcher = dispatcher
	}
	return control
}

// NewWithPorts returns a Control with transport and placement split.
func NewWithPorts(
	runs RunStore,
	transport ports.RuntimeTransport,
	placement ports.RuntimePlacement,
	cfg Config,
	assemblers ...MaterialAssembler,
) *Control {
	if cfg.AckTimeout <= 0 {
		cfg.AckTimeout = 5 * time.Second
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = 2 * time.Second
	}
	if cfg.MaxPlacementAttempts <= 0 {
		cfg.MaxPlacementAttempts = 3
	}
	if cfg.EventBuffer <= 0 {
		cfg.EventBuffer = 1024
	}
	if cfg.EventShards <= 0 {
		// One shard is the old single-loop behaviour; four lifts the ceiling
		// roughly fourfold while keeping each run's events on one goroutine.
		cfg.EventShards = 4
	}
	if cfg.NonCriticalEventWait <= 0 {
		cfg.NonCriticalEventWait = 200 * time.Millisecond
	}
	if cfg.CriticalEventWait <= 0 {
		cfg.CriticalEventWait = 500 * time.Millisecond
	}
	if cfg.ToolConcurrency <= 0 {
		cfg.ToolConcurrency = 64
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	// One queue per shard: a run hashes to a fixed shard, so its events stay in
	// order while disjoint runs are processed concurrently.
	events := make([]chan *runtimev1.Envelope, cfg.EventShards)
	for index := range events {
		events[index] = make(chan *runtimev1.Envelope, cfg.EventBuffer)
	}
	control := &Control{
		runs:         runs,
		transport:    transport,
		placement:    placement,
		cfg:          cfg,
		log:          cfg.Logger,
		metrics:      cfg.Metrics,
		pending:      make(map[string]chan *runtimev1.TaskAck),
		capabilities: make(map[string]daemonCapabilities),
		events:       events,
		// Live-view events get their own lane. Sharing the durable buffer let a
		// talkative model's token deltas starve the run's actual history.
		ephemeral: make(chan *runtimev1.Envelope, ephemeralBuffer),
		toolSlots: make(chan struct{}, cfg.ToolConcurrency),
	}
	if dispatcher, ok := transport.(ports.RuntimeDispatcher); ok {
		control.dispatcher = dispatcher
	}
	if len(assemblers) > 0 {
		control.materials = assemblers[0]
	}
	return control
}

// Start starts the asynchronous event consumer.
func (c *Control) Start(ctx context.Context) {
	c.ctx, c.cancel = context.WithCancel(ctx)
	c.wg.Add(len(c.events) + 1)
	for index := range c.events {
		go c.eventLoop(index)
	}
	go c.ephemeralLoop()
}

// Close stops the event consumer and waits for in-flight tool calls.
func (c *Control) Close() {
	if c.cancel != nil {
		c.cancel()
	}
	c.toolMu.Lock()
	c.toolClosed = true
	c.toolMu.Unlock()
	c.toolWG.Wait()
	c.wg.Wait()
}

// Ensure Control satisfies the worker handler contract.
var _ workflow.Handler = (*Control)(nil)
