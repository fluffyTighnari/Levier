// Levier — httpapi
//
// Split from server.go (P8R.3).
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/mcpcheck"
	"github.com/fluffyTighnari/levier/internal/ops/modelcheck"
	"github.com/fluffyTighnari/levier/internal/ops/probe"
	"github.com/fluffyTighnari/levier/internal/ops/selfdesc"
	statuspkg "github.com/fluffyTighnari/levier/internal/ops/status"
	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/runtime/connection"
	"github.com/fluffyTighnari/levier/internal/runtime/ports"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

const defaultMaxBodyBytes = 1 << 20

// RunStore is the persistence subset used by the HTTP API.
type RunStore interface {
	CreateRun(ctx context.Context, run runstore.Run) (runstore.Run, error)
	GetRun(ctx context.Context, runID string) (runstore.Run, error)
	ListEvents(ctx context.Context, runID string, afterAttempt int32, afterSeq int64, limit int) ([]runstore.Event, error)
}

// SessionStore is the optional longterm session subset used by the HTTP API.
type SessionStore interface {
	GetSession(ctx context.Context, sessionID string) (runstore.Session, error)
	ListSessionEvents(ctx context.Context, sessionID string, afterAttempt int32, afterSeq int64, limit int) ([]runstore.Event, error)
}

// SessionCreator creates or validates a longterm session for a Run.
type SessionCreator interface {
	EnsureSession(ctx context.Context, sessionID, appID, tenantID string) (runstore.Session, error)
}

// SessionLister lists sessions owned by one App and tenant.
type SessionLister interface {
	ListSessions(ctx context.Context, appID, tenantID string, limit int) ([]runstore.Session, error)
}

// SessionCloser closes one session when it has no active runs.
type SessionCloser interface {
	CloseSession(ctx context.Context, sessionID, appID, tenantID string) (runstore.Session, error)
}

// AppRegistry is the App registration subset used by the HTTP API.
type AppRegistry interface {
	RegisterApp(ctx context.Context, name string, multiagent bool) (runstore.App, string, bool, error)
	GetApp(ctx context.Context, appID string) (runstore.App, error)
	AuthenticateAPIKey(ctx context.Context, key string) (runstore.App, error)
	UpdateApp(ctx context.Context, appID, name string, multiagent bool) (runstore.App, error)
	RotateAPIKey(ctx context.Context, appID string) (string, error)
}

// AppLister is the optional admin-only App inventory subset.
type AppLister interface {
	ListApps(ctx context.Context) ([]runstore.App, error)
}

// AppTenantRegistrar is the optional tenant-aware App registration subset.
type AppTenantRegistrar interface {
	RegisterAppInTenant(ctx context.Context, tenantID, name string, multiagent bool) (runstore.App, string, bool, error)
}

// CatalogRegistry is the optional App tool/MCP catalog subset.
// Canceller cancels one non-terminal run.
type Canceller interface {
	CancelRun(ctx context.Context, runID, reason string) (runstore.Run, error)
}

// Resumer requeues one waiting run for another dispatch attempt.
type Resumer interface {
	ResumeRun(ctx context.Context, runID string, resume json.RawMessage) (runstore.Run, error)
}

// RunLister is the optional operator run-listing subset.
type RunLister interface {
	ListRuns(ctx context.Context, filter runstore.RunFilter) (runstore.RunPage, error)
}

// TaskLister is the optional operator task-listing subset.
type TaskLister interface {
	ListTasks(ctx context.Context, filter workflow.TaskFilter) ([]workflow.Task, error)
}

// DaemonSource supplies connected daemon snapshots for the admin view.
type DaemonSource interface {
	List() []connection.DaemonInfo
}

// StatusProvider supplies the runtime status overview.
type StatusProvider interface {
	Snapshot(ctx context.Context) statuspkg.Snapshot
}

// LogSource supplies the bounded platform log ring.
type LogSource interface {
	List(filter observe.LogFilter) []observe.LogEntry
}

type CatalogRegistry interface {
	ReplaceLocalTools(ctx context.Context, appID string, tools []register.ToolInput) ([]register.ToolMaterial, error)
	SetAppMCPRefs(ctx context.Context, appID string, names []string) error
}

// TaskQueue is the dispatch queue subset used by the HTTP API.
type TaskQueue interface {
	Enqueue(ctx context.Context, task workflow.Task) (workflow.Task, error)
}

// QuotaPolicy decides whether a tenant may start another Run.
// I1 only defines the extension point; enforcement is configured by the host.
type QuotaPolicy interface {
	AllowRun(ctx context.Context, tenantID, appID string) error
}

// ProbeRunner executes read-only App/Runtime connectivity checks.
type ProbeRunner interface {
	Run(ctx context.Context, request probe.Request) probe.Response
}

// MCPChecker checks one MCP server through the shared MCP runtime.
type MCPChecker interface {
	Check(ctx context.Context, name string) (mcpcheck.Result, error)
}

// ModelChecker performs a live connectivity probe against one model provider.
type ModelChecker interface {
	Check(ctx context.Context, name string) (modelcheck.Result, error)
}

// Config controls the minimal HTTP API.
type Config struct {
	BearerToken          string
	AdminToken           string
	ConsoleToken         string
	AllowLegacyBearer    bool
	DefaultRunTimeoutMS  int
	DefaultToolTimeoutMS int
	MaxBodyBytes         int64
	WSTokenTTL           time.Duration
	WSTokenSecret        string
	PublicWSURL          string
	DisableWS            bool
	AppHub               ports.AppConnections
	Daemons              DaemonSource
	Presence             *probe.Inventory
	ReadinessCheck       func(context.Context) error
	Canceller            Canceller
	Resumer              Resumer
	QuotaPolicy          QuotaPolicy
	Metrics              *observe.Registry
	MetricsCollector     func(context.Context)
	Logger               *slog.Logger
	Meta                 selfdesc.Document
	Status               StatusProvider
	Logs                 LogSource
	Audit                AuditStore
	Probes               ProbeRunner
	MCPCheck             MCPChecker
	ModelCheck           ModelChecker
	Runners              RunnerStore
	RunnerToken          string
	RuntimeToken         string
	RunnerLeaseTTL       time.Duration
	Workspace            *workspace.Manager
	Revisions            RuntimeRevisionStore
	SandboxTasks         SandboxTaskStore
	Runtimes             RuntimeStore
	RuntimeContainers    RuntimeContainerManager
	RuntimeImportRoots   []string
	Assistant            RuntimeAssistant
}

// Server implements the minimal App HTTP API.
type Server struct {
	runs      RunStore
	queue     TaskQueue
	apps      AppRegistry
	sessions  SessionStore
	appHub    ports.AppConnections
	wsTokens  *WSTokenStore
	canceller Canceller
	resumer   Resumer
	quota     QuotaPolicy
	cfg       Config
	log       *slog.Logger
	mux       *http.ServeMux
	envTasks  *runtimeEnvTaskStore
}

// NewServer builds the HTTP handler.
func NewServer(runs RunStore, queue TaskQueue, cfg Config, registries ...AppRegistry) *Server {
	if cfg.DefaultRunTimeoutMS <= 0 {
		cfg.DefaultRunTimeoutMS = 1_800_000
	}
	if cfg.DefaultToolTimeoutMS <= 0 {
		cfg.DefaultToolTimeoutMS = 60_000
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = defaultMaxBodyBytes
	}
	if cfg.Meta.MetaVersion == 0 {
		cfg.Meta = selfdesc.New(selfdesc.Options{
			MaxBodyBytes:         cfg.MaxBodyBytes,
			DefaultRunTimeoutMS:  cfg.DefaultRunTimeoutMS,
			DefaultToolTimeoutMS: cfg.DefaultToolTimeoutMS,
			WSTokenTTL:           cfg.WSTokenTTL,
		})
	}
	appHub := cfg.AppHub
	if appHub == nil {
		appHub = connection.NewAppHub()
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	server := &Server{
		runs:      runs,
		queue:     queue,
		cfg:       cfg,
		log:       cfg.Logger,
		appHub:    appHub,
		wsTokens:  NewWSTokenStoreWithSecret(cfg.WSTokenTTL, cfg.WSTokenSecret),
		canceller: cfg.Canceller,
		resumer:   cfg.Resumer,
		quota:     cfg.QuotaPolicy,
		mux:       http.NewServeMux(),
		envTasks:  newRuntimeEnvTaskStore(),
	}
	if len(registries) > 0 {
		server.apps = registries[0]
	}
	if sessions, ok := runs.(SessionStore); ok {
		server.sessions = sessions
	}
	server.routes()
	return server
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	return requestIDMiddleware(s.instrumentHandler(s.mux))
}

// WSHandler returns only the App WebSocket handler. The app-gateway role uses
// this on its own listener without exposing the control-plane HTTP API.
func (s *Server) WSHandler() http.Handler {
	return s.websocketHandler(s.handleWS)
}

func (s *Server) wsURL() string {
	if s != nil && strings.TrimSpace(s.cfg.PublicWSURL) != "" {
		return s.cfg.PublicWSURL
	}
	return WSURL
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /readyz", s.handleReady)
	s.mux.HandleFunc("GET /meta", s.handleMeta)
	s.mux.HandleFunc("GET /status", s.handleStatus)
	if s.cfg.Metrics != nil {
		s.mux.HandleFunc("GET /metrics", s.handleMetrics)
	}
	s.mux.HandleFunc("POST "+APIPrefix+"/runs", s.handleCreateRun)
	s.mux.HandleFunc("GET "+APIPrefix+"/runs/{run_id}", s.handleGetRun)
	s.mux.HandleFunc("GET "+APIPrefix+"/runs/{run_id}/events", s.handleListEvents)
	s.mux.HandleFunc("POST "+APIPrefix+"/runs/{run_id}/cancel", s.handleCancelRun)
	s.mux.HandleFunc("POST "+APIPrefix+"/runs/{run_id}/resume", s.handleResumeRun)
	s.mux.HandleFunc("GET "+APIPrefix+"/sessions", s.handleListSessions)
	s.mux.HandleFunc("GET "+APIPrefix+"/sessions/{session_id}", s.handleGetSession)
	s.mux.HandleFunc("GET "+APIPrefix+"/sessions/{session_id}/events", s.handleListSessionEvents)
	s.mux.HandleFunc("POST "+APIPrefix+"/sessions/{session_id}/close", s.handleCloseSession)
	s.mux.HandleFunc("POST "+APIPrefix+"/ws-token", s.handleIssueWSToken)
	s.mux.HandleFunc("POST /admin/apps", s.handleAdminCreateApp)
	s.mux.HandleFunc("GET /admin/apps", s.handleAdminListApps)
	s.mux.HandleFunc("DELETE /admin/apps/{app_id}", s.handleAdminDeleteApp)
	s.mux.HandleFunc("PUT /admin/apps/{app_id}/status", s.handleAdminSetAppStatus)
	s.mux.HandleFunc("GET /admin/runs", s.handleAdminListRuns)
	s.mux.HandleFunc("GET /admin/runs/{run_id}", s.handleAdminGetRun)
	s.mux.HandleFunc("GET /admin/runs/{run_id}/timeline", s.handleAdminTimeline)
	s.mux.HandleFunc("POST /admin/runs/{run_id}/cancel", s.handleAdminCancelRun)
	s.mux.HandleFunc("POST /admin/runs/{run_id}/resume", s.handleAdminResumeRun)
	s.mux.HandleFunc("GET /admin/daemons", s.handleAdminListDaemons)
	s.mux.HandleFunc("GET /admin/tasks", s.handleAdminListTasks)
	s.mux.HandleFunc("GET /admin/logs", s.handleAdminLogs)
	s.mux.HandleFunc("GET /admin/tools", s.handleAdminListTools)
	s.mux.HandleFunc("GET /admin/audit", s.handleAdminAudit)
	s.mux.HandleFunc("POST /admin/assistant/explain", s.handleAdminExplainRun)
	s.mux.HandleFunc("POST /admin/mcp", s.handleAdminUpsertMCP)
	s.mux.HandleFunc("GET /admin/mcp", s.handleAdminListMCP)
	s.mux.HandleFunc("GET /admin/mcp/{name}", s.handleAdminGetMCP)
	s.mux.HandleFunc("DELETE /admin/mcp/{name}", s.handleAdminDeleteMCP)
	s.mux.HandleFunc("POST /admin/mcp/{name}/check", s.handleAdminMCPCheck)
	s.mux.HandleFunc("POST /admin/probes", s.handleAdminProbe)
	s.mux.HandleFunc("GET "+APIPrefix+"/model-providers", s.handlePublicListModelProviders)
	s.mux.HandleFunc("GET /admin/model-providers", s.handleAdminListModelProviders)
	s.mux.HandleFunc("POST /admin/model-providers", s.handleAdminUpsertModelProvider)
	s.mux.HandleFunc("GET /admin/model-providers/{name}", s.handleAdminGetModelProvider)
	s.mux.HandleFunc("PUT /admin/model-providers/{name}/secret", s.handleAdminPutModelProviderSecret)
	s.mux.HandleFunc("DELETE /admin/model-providers/{name}", s.handleAdminDeleteModelProvider)
	s.mux.HandleFunc("POST /admin/model-providers/{name}/check", s.handleAdminCheckModelProvider)
	s.mux.HandleFunc("POST /admin/apps/{app_id}/rotate-key", s.handleAdminRotateKey)
	s.mux.HandleFunc("POST /runner/register", s.handleRunnerRegister)
	s.mux.HandleFunc("POST /runner/{runner_id}/heartbeat", s.handleRunnerHeartbeat)
	s.mux.HandleFunc("GET /runner/{runner_id}/desired", s.handleRunnerDesired)
	s.mux.HandleFunc("POST /runner/{runner_id}/logs", s.handleRunnerLogs)
	s.mux.HandleFunc("POST /runner/{runner_id}/sandbox/{task_id}/result", s.handleRunnerSandboxResult)
	s.mux.HandleFunc("POST /runner/{runner_id}/app-init/{task_id}/identity", s.handleRunnerAppInitIdentity)
	s.mux.HandleFunc("POST /runner/{runner_id}/app-init/{task_id}/result", s.handleRunnerAppInitResult)
	s.mux.HandleFunc("POST /runner/{runner_id}/runtime-init/{task_id}/result", s.handleRunnerRuntimeInitResult)
	s.mux.HandleFunc("GET /admin/runner/setup", s.handleAdminRunnerSetup)
	s.mux.HandleFunc("GET /admin/runners", s.handleAdminListRunners)
	s.mux.HandleFunc("POST /admin/app-init-tasks", s.handleAdminCreateAppInitTask)
	s.mux.HandleFunc("GET /admin/app-init-tasks/{task_id}", s.handleAdminGetAppInitTask)
	s.mux.HandleFunc("POST /admin/runtime-init-tasks", s.handleAdminCreateRuntimeInitTask)
	s.mux.HandleFunc("GET /admin/runtime-init-tasks/{task_id}", s.handleAdminGetRuntimeInitTask)
	s.mux.HandleFunc("GET /admin/managed-processes", s.handleAdminListManagedProcesses)
	s.mux.HandleFunc("POST /admin/managed-processes/{name}/start", s.handleAdminManagedProcessStart)
	s.mux.HandleFunc("POST /admin/managed-processes/{name}/stop", s.handleAdminManagedProcessStop)
	s.mux.HandleFunc("GET /admin/managed-processes/{name}/logs", s.handleAdminManagedProcessLogs)
	s.mux.HandleFunc("GET /admin/runtimes/{name}/workspace", s.handleAdminRuntimeWorkspaceTree)
	s.mux.HandleFunc("GET /admin/runtimes/{name}/workspace/file", s.handleAdminRuntimeWorkspaceFileGet)
	s.mux.HandleFunc("PUT /admin/runtimes/{name}/workspace/file", s.handleAdminRuntimeWorkspaceFilePut)
	s.mux.HandleFunc("DELETE /admin/runtimes/{name}/workspace/file", s.handleAdminRuntimeWorkspaceFileDelete)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/revisions", s.handleAdminRuntimeRevisionCreate)
	s.mux.HandleFunc("GET /admin/runtimes/{name}/revisions", s.handleAdminRuntimeRevisionList)
	s.mux.HandleFunc("GET /admin/runtimes/{name}/revisions/{revision_id}/diff", s.handleAdminRuntimeRevisionDiff)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/revisions/{revision_id}/apply", s.handleAdminRuntimeRevisionApply)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/revisions/{revision_id}/rollback", s.handleAdminRuntimeRevisionRollback)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/revisions/{revision_id}/test", s.handleAdminRuntimeRevisionTest)
	s.mux.HandleFunc("GET /admin/sandbox-tasks/{task_id}", s.handleAdminSandboxTask)
	s.mux.HandleFunc("GET /admin/runtimes", s.handleAdminRuntimeList)
	s.mux.HandleFunc("POST /admin/runtimes", s.handleAdminRuntimeCreate)
	s.mux.HandleFunc("POST /admin/runtimes/adopt", s.handleAdminRuntimeAdopt)
	s.mux.HandleFunc("POST /admin/runtimes/import", s.handleAdminRuntimeImport)
	s.mux.HandleFunc("POST /admin/runtimes/register", s.handleAdminRuntimeRegister)
	s.mux.HandleFunc("GET /admin/runtimes/{name}", s.handleAdminRuntimeGet)
	s.mux.HandleFunc("PATCH /admin/runtimes/{name}", s.handleAdminRuntimeUpdate)
	s.mux.HandleFunc("DELETE /admin/runtimes/{name}", s.handleAdminRuntimeDelete)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/clone", s.handleAdminRuntimeClone)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/assist", s.handleAdminRuntimeAssist)
	s.mux.HandleFunc("GET /admin/runtimes/{name}/container", s.handleAdminRuntimeContainerStatus)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/container/start", s.handleAdminRuntimeContainerStart)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/container/stop", s.handleAdminRuntimeContainerStop)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/container/restart", s.handleAdminRuntimeContainerRestart)
	s.mux.HandleFunc("GET /admin/runtimes/{name}/container/logs", s.handleAdminRuntimeContainerLogs)
	s.mux.HandleFunc("GET /admin/runtimes/{name}/workspace/terminal", s.handleAdminRuntimeTerminal)
	s.mux.HandleFunc("POST /admin/runtimes/{name}/workspace/venv", s.handleAdminRuntimeVenvCreate)
	s.mux.HandleFunc("GET /admin/runtime-env-tasks/{task_id}", s.handleAdminRuntimeVenvTask)
	s.mux.HandleFunc("GET /admin/apps/{app_id}/binding", s.handleAdminGetAppBinding)
	s.mux.HandleFunc("PUT /admin/apps/{app_id}/binding", s.handleAdminUpsertAppBinding)
	s.mux.HandleFunc("DELETE /admin/apps/{app_id}/binding", s.handleAdminDeleteAppBinding)
	s.mux.HandleFunc("GET /admin/app-bindings", s.handleAdminListAppBindings)
	s.mux.HandleFunc("GET /admin/pairs", s.handleAdminListRuntimePairs)
	s.mux.HandleFunc("POST /admin/pairs", s.handleAdminUpsertRuntimePair)
	s.mux.HandleFunc("PUT /admin/pairs/{pair_id}", s.handleAdminUpdateRuntimePair)
	s.mux.HandleFunc("DELETE /admin/pairs/{pair_id}", s.handleAdminDeleteRuntimePair)
	s.mux.HandleFunc("POST /admin/pairs/{pair_id}/probe", s.handleAdminProbeRuntimePair)
	s.mux.HandleFunc("POST "+APIPrefix+"/apps", s.handleUpdateApp)
	s.mux.HandleFunc("GET "+APIPrefix+"/apps/{app_id}", s.handleGetApp)
	if !s.cfg.DisableWS {
		s.mux.Handle(APIPrefix+"/ws", s.websocketHandler(s.handleWS))
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadinessCheck == nil {
		writeJSON(w, http.StatusServiceUnavailable, HealthResponse{
			Status: "degraded", Database: "not_configured",
		})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.cfg.ReadinessCheck(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, HealthResponse{
			Status: "degraded", Database: "unavailable",
		})
		return
	}
	writeJSON(w, http.StatusOK, HealthResponse{Status: "ready", Database: "up"})
}

func (s *Server) readJSONBody(w http.ResponseWriter, r *http.Request, target any, required bool) ([]byte, bool) {
	if r.Body == nil {
		if required {
			writeErrorCode(w, errs.CodeBadRequest, "request body is required", false)
			return nil, false
		}
		return nil, true
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes))
	if err != nil {
		writeErrorCode(w, errs.CodeRequestTooLarge, "request body is too large", false)
		return nil, false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		if required {
			writeErrorCode(w, errs.CodeBadRequest, "request body is required", false)
			return nil, false
		}
		return body, true
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	// Unknown fields are rejected: silently ignoring them is how a typo ("runtime"
	// for "runtime_name") becomes a run that quietly ignores what the caller asked
	// for. A field that disappeared from the contract should fail loudly too.
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "invalid JSON body", false)
		return nil, false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErrorCode(w, errs.CodeBadRequest, "invalid JSON body", false)
		return nil, false
	}
	return body, true
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

// writeErrorCode derives the HTTP status from the shared error model.
func writeErrorCode(w http.ResponseWriter, code errs.Code, message string, retryable bool) {
	writeError(w, errs.HTTPStatus(code), string(code), message, retryable)
}

func writeError(w http.ResponseWriter, statusCode int, code, message string, retryable bool) {
	writeJSON(w, statusCode, ErrorResponse{Error: ErrorBody{
		Code:      code,
		Message:   message,
		Retryable: retryable,
		RequestID: w.Header().Get(RequestIDHeader),
	}})
}

func emptyMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func requestHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func queryInt32(value string) (int32, error) {
	if value == "" {
		return 0, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 32)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("invalid int32")
	}
	return int32(parsed), nil
}

func queryInt64(value string) (int64, error) {
	if value == "" {
		return 0, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("invalid int64")
	}
	return parsed, nil
}

func queryLimit(value string) (int, error) {
	if value == "" {
		return 100, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 || parsed > 1000 {
		return 0, fmt.Errorf("invalid limit")
	}
	return parsed, nil
}
