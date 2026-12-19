// Levier - control plane `serve` command handler.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"context"
	"crypto/subtle"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/app/httpapi"
	"github.com/fluffyTighnari/levier/internal/contract/roles"
	"github.com/fluffyTighnari/levier/internal/controlplane/control"
	"github.com/fluffyTighnari/levier/internal/controlplane/controlremote"
	"github.com/fluffyTighnari/levier/internal/controlplane/controlservice"
	"github.com/fluffyTighnari/levier/internal/ops/assistant"
	"github.com/fluffyTighnari/levier/internal/ops/maintenance"
	"github.com/fluffyTighnari/levier/internal/ops/mcpcheck"
	"github.com/fluffyTighnari/levier/internal/ops/modelcheck"
	"github.com/fluffyTighnari/levier/internal/ops/probe"
	"github.com/fluffyTighnari/levier/internal/ops/quota"
	"github.com/fluffyTighnari/levier/internal/ops/runtimecontainer"
	"github.com/fluffyTighnari/levier/internal/ops/runtimeimport"
	"github.com/fluffyTighnari/levier/internal/ops/selfdesc"
	statuspkg "github.com/fluffyTighnari/levier/internal/ops/status"
	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/config"
	"github.com/fluffyTighnari/levier/internal/platform/db"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/platform/version"
	"github.com/fluffyTighnari/levier/internal/runtime/connection"
	"github.com/fluffyTighnari/levier/internal/runtime/gateway"
	"github.com/fluffyTighnari/levier/internal/runtime/gateway/executor"
	"github.com/fluffyTighnari/levier/internal/runtime/internalapi"
	"github.com/fluffyTighnari/levier/internal/runtime/runtimegateway"
	"github.com/fluffyTighnari/levier/internal/state/auditstore"
	"github.com/fluffyTighnari/levier/internal/state/cluster"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

func runServer(args []string, stdout, stderr io.Writer) int {
	_ = stdout
	defaultConfig := envValue("LEVIER_CONFIG")
	if defaultConfig == "" {
		defaultConfig = envValue("MIDDLEWARE_CONFIG")
	}
	if defaultConfig == "" {
		defaultConfig = strings.TrimSpace(loadProfile().ControlConfig)
	}
	if defaultConfig == "" {
		defaultConfig = "levier.example.yaml"
	}
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "path to YAML configuration (default: LEVIER_CONFIG, profile control_config, or levier.example.yaml)")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "serve: unexpected argument: %s\n\n", flags.Arg(0))
		printServeUsage(stderr)
		return 2
	}
	if strings.TrimSpace(*configPath) == "" {
		*configPath = defaultConfig
	}
	*configPath = expandUserPath(*configPath)

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("load config failed", "config", *configPath, "err", err)
		return 2
	}

	logRing := observe.NewRing(10_000)
	logger, err := observe.NewLogger(cfg.Log.Level, cfg.Log.Format)
	if err != nil {
		slog.Error("initialize logger failed", "err", err)
		return 2
	}
	logger = slog.New(observe.NewRingHandler(logger.Handler(), logRing))

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()
	startedAt := time.Now().UTC()

	pool, err := db.Open(ctx, db.Config{
		URL:            cfg.Database.URL,
		MaxConns:       cfg.Database.MaxConns,
		MinConns:       cfg.Database.MinConns,
		ConnectTimeout: cfg.Database.ConnectTimeout.Std(),
		HealthTimeout:  cfg.Database.HealthTimeout.Std(),
	})
	if err != nil {
		logger.Error("connect database failed", "err", err)
		return 4
	}
	defer pool.Close()

	migrationCtx, cancelMigrations := context.WithTimeout(ctx, cfg.Database.HealthTimeout.Std())
	migrations, err := db.Status(migrationCtx, pool)
	cancelMigrations()
	if err != nil {
		logger.Error("check database migrations failed", "err", err)
		return 4
	}
	if len(migrations.Pending) > 0 {
		logger.Error("database schema is behind",
			"current", migrations.Current,
			"pending", len(migrations.Pending),
			"fix", "run levier migrate up")
		return 1
	}

	roleSet, err := roles.Parse(cfg.Gateway.Roles)
	if err != nil {
		logger.Error("invalid gateway roles", "roles", cfg.Gateway.Roles, "err", err)
		return 2
	}
	if !roleSet.IsAll() {
		switch {
		case roleSet.Has(roles.AppGateway) &&
			(roleSet.Has(roles.Control) || roleSet.Has(roles.API) || roleSet.Has(roles.RuntimeGateway)):
			logger.Error("app-gateway must run as its own deployment unit in this stage", "roles", roleSet.List())
			return 2
		case roleSet.Has(roles.RuntimeGateway) && (roleSet.Has(roles.Control) || roleSet.Has(roles.API)):
			logger.Error("runtime-gateway must run as its own deployment unit in this stage", "roles", roleSet.List())
			return 2
		case roleSet.Has(roles.API) && !roleSet.Has(roles.Control):
			logger.Error("api role requires control in the current deployment unit", "roles", roleSet.List())
			return 2
		case roleSet.Has(roles.Control) && !roleSet.Has(roles.API):
			logger.Error("control role requires api in the current deployment unit", "roles", roleSet.List())
			return 2
		case !roleSet.Has(roles.Control) && !roleSet.Has(roles.RuntimeGateway) && !roleSet.Has(roles.AppGateway):
			logger.Error("partial roles must include control, runtime-gateway, or app-gateway", "roles", roleSet.List())
			return 2
		}
		if roleSet.Has(roles.AppGateway) && strings.TrimSpace(cfg.HTTP.WSTokenSecret) == "" {
			logger.Error("app-gateway requires http.ws_token_secret shared with control/api", "roles", roleSet.List())
			return 2
		}
		if strings.TrimSpace(cfg.GRPC.InternalAddr) == "" || strings.TrimSpace(cfg.GRPC.InternalToken) == "" {
			logger.Error("partial roles require grpc.internal_addr and grpc.internal_token", "roles", roleSet.List())
			return 2
		}
	}
	var internalServer *internalapi.Server
	if strings.TrimSpace(cfg.GRPC.InternalAddr) != "" {
		internalServer, err = internalapi.New(internalapi.ServerOptions{
			Addr:            cfg.GRPC.InternalAddr,
			Token:           cfg.GRPC.InternalToken,
			MaxRecvMsgBytes: cfg.GRPC.MaxRecvMsgBytes,
			MaxSendMsgBytes: cfg.GRPC.MaxSendMsgBytes,
			Logger:          logger,
		})
		if err != nil {
			logger.Error("start internal grpc failed", "addr", cfg.GRPC.InternalAddr, "err", err)
			return 1
		}
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.GRPC.ShutdownTimeout.Std())
			defer cancel()
			internalServer.Stop(shutdownCtx)
		}()
	}
	gatewayLease, err := startGatewayLease(ctx, cluster.New(pool), cfg, roleSet, logger)
	if err != nil {
		logger.Error("register gateway failed", "gateway_id", cfg.Gateway.InstanceID, "err", err)
		return 1
	}
	defer gatewayLease.Stop()
	go func() {
		select {
		case <-ctx.Done():
		case <-gatewayLease.Done():
			logger.Error("gateway lease lost; shutting down", "gateway_id", cfg.Gateway.InstanceID)
			stop()
		}
	}()

	if !roleSet.IsAll() && roleSet.Has(roles.RuntimeGateway) &&
		!roleSet.Has(roles.Control) && !roleSet.Has(roles.API) {
		return runRuntimeGatewayOnly(ctx, cfg, pool, internalServer, logger)
	}
	if !roleSet.IsAll() && roleSet.Has(roles.AppGateway) {
		return runAppGatewayOnly(ctx, cfg, pool, internalServer, logger)
	}

	metrics := observe.NewRegistry()
	startConnectionReaper(ctx, cluster.New(pool), cfg.Workflow.ReapInterval.Std(), cfg.Workflow.ReapLimit, logger, metrics)

	var hub *connection.Hub
	if roleSet.IsAll() {
		hub = connection.New(connection.Config{
			Authenticate: daemonAuthenticator(cfg.GRPC.DaemonTokens),
			OnError: func(err error) {
				// A rejected daemon retries forever; say so once per attempt so an
				// operator can see a bad token instead of a silent reconnect loop.
				logger.Warn("runtime connection error", "err", err)
			},
		})
		defer hub.Close()
		if internalServer != nil {
			runtimegateway.New(hub, 6*time.Second).Register(internalServer.GRPC())
		}
	}

	runs := runstore.New(pool)
	if cfg.Sandbox.Enabled && hub == nil {
		logger.Error("sandbox is enabled but this role has no local daemon hub; use roles: [all]")
		return 1
	}
	sandboxRT, err := buildSandboxRuntime(cfg.Sandbox, hub, runs, nil, logger)
	if err != nil {
		logger.Error("initialize sandbox runtime failed", "err", err)
		return 1
	}
	registry := register.New(pool)
	resolvers := []register.SecretResolver{register.EnvSecretResolver{}}
	if secretsPath := envValue("LEVIER_SECRETS_FILE"); secretsPath != "" {
		resolver, err := register.LoadFileSecretResolver(secretsPath)
		if err != nil {
			logger.Error("load control-plane secrets failed", "err", err)
			return 1
		}
		resolvers = append(resolvers, resolver)
	}
	managedPath := envValue("LEVIER_SECRETS_WRITE_FILE")
	if managedPath == "" && envValue("LEVIER_SECRETS_FILE") == "" {
		if dir, err := levierDataDir(); err == nil {
			managedPath = filepath.Join(dir, "secrets.json")
		}
	}
	var secretWriter register.SecretWriter
	if managedPath != "" {
		store, err := register.LoadMutableFileSecretStore(managedPath)
		if err != nil {
			logger.Error("load managed provider secrets failed", "err", err)
			return 1
		}
		resolvers = append(resolvers, store)
		secretWriter = store
	}
	if len(resolvers) > 1 {
		registry = register.NewWithSecretsAndWriter(pool, register.ChainResolver{Resolvers: resolvers}, secretWriter)
	}
	queue := workflow.NewPostgres(pool)
	reaperDone := make(chan struct{})
	go func() {
		defer close(reaperDone)
		workflow.RunReaper(ctx, queue, cfg.Workflow.ReapInterval.Std(), cfg.Workflow.ReapLimit,
			func(result workflow.ReapResult) {
				if result.Err != nil {
					logger.Warn("workflow reaper failed", "err", result.Err)
					return
				}
				if result.Count == 0 {
					return
				}
				logger.Info("workflow reaped expired tasks", "count", result.Count)
				metrics.Add(observe.MetricWorkflowReapedTotal,
					"Cumulative expired leases reclaimed by the reaper.", nil, float64(result.Count))
			})
	}()
	// Retention runs on its own ticker once enabled: expiring sessions and
	// terminal runs is a property of the deployment, not a verb someone remembers.
	if cfg.Retention.Enabled {
		retention := maintenance.Runner{
			Policy: maintenance.Policy{
				Enabled:     true,
				RunDays:     cfg.Retention.RunDays,
				SessionDays: cfg.Retention.SessionDays,
				BatchSize:   cfg.Retention.BatchSize,
			},
			Interval: cfg.Retention.Interval.Std(),
			OnResult: func(result maintenance.Result, err error) {
				if err != nil {
					logger.Warn("retention pass failed", "err", err)
					return
				}
				if result.RunsDeleted == 0 && result.SessionsDeleted == 0 {
					return
				}
				logger.Info("retention pruned",
					"runs", result.RunsDeleted,
					"sessions", result.SessionsDeleted,
					"batches", result.Batches,
				)
			},
		}
		go func() {
			if err := retention.Run(ctx, pool); err != nil {
				logger.Warn("retention stopped", "err", err)
			}
		}()
	}
	appHub := connection.NewAppHub()
	defer appHub.Close()
	var appPlane *controlremote.AppPlane
	if hub == nil {
		appPlane = controlremote.NewAppPlane(cluster.New(pool), cfg.GRPC.InternalToken, 3*time.Second, logger).
			WithMetrics(metrics)
		appPlane.StartFanout(ctx, 1)
		defer appPlane.Close()
	}
	var publisher control.EventPublisher = appHub
	var localTools control.LocalToolCanceller = appHub
	var localToolCaller gateway.LocalToolCaller = appHub
	if appPlane != nil {
		publisher = appPlane
		localTools = appPlane
		localToolCaller = appPlane
	}
	toolApprovals := gateway.NewPostgresApprovalStore(pool)
	toolInvoker := gateway.NewInvoker(
		registry,
		localToolCaller,
		gateway.NewExecutorRegistry(map[string]gateway.GlobalExecutor{
			"builtin:http":    executor.NewHTTP(),
			"builtin:webhook": executor.NewWebhook(),
		}),
		gateway.WithInvocationStore(gateway.NewPostgresInvocationStore(pool)),
		gateway.WithApprovalStore(toolApprovals),
		gateway.WithMetrics(metrics),
	)
	controlCfg := control.Config{
		Logger:         logger,
		Publisher:      publisher,
		Tools:          toolInvoker,
		Tasks:          queue,
		EventBuffer:    cfg.Workflow.EventBuffer,
		EventShards:    cfg.Workflow.EventShards,
		WaitingTimeout: cfg.Workflow.WaitingTimeout.Std(),
		LocalTools:     localTools,
		ModelProviders: registry,
		Checkpoints:    runs,
		Sessions:       runs,
		SessionLeases:  runs,
		Approvals:      toolApprovals,
		Metrics:        metrics,
		EnsureDispatch: sandboxRT.EnsureDispatch,
	}
	var controller *control.Control
	var remotePlane *controlremote.Plane
	if hub != nil {
		controlCfg.Scheduler = control.NewHubScheduler(hub)
		controlCfg.DaemonAvailable = func(daemonID string) bool {
			_, ok := hub.Get(daemonID)
			return ok
		}
		controller = control.New(runs, hub, controlCfg, registry)
		hub.SetOnEnvelope(func(daemonID string, env *runtimev1.Envelope) {
			if env.GetToolCallRequest() != nil {
				controller.DispatchToolCall(daemonID, env)
				return
			}
			controller.HandleEnvelope(daemonID, env)
		})
		hub.SetOnHello(controller.ReconcileDaemon)
		hub.SetOnOffline(controller.HandleDaemonOffline)
	} else {
		remotePlane = controlremote.New(controlremote.Options{
			Store:       cluster.New(pool),
			Token:       cfg.GRPC.InternalToken,
			DialTimeout: 3 * time.Second,
			Logger:      logger,
		}).WithMetrics(metrics)
		defer remotePlane.Close()
		controlCfg.Scheduler = remotePlane
		controlCfg.DaemonAvailable = remotePlane.DaemonAvailable
		controller = control.NewWithPorts(runs, remotePlane, remotePlane, controlCfg, registry)
	}
	controlSvc := controlservice.New(controller).WithRuntimeStore(cluster.New(pool))
	if internalServer != nil {
		controlSvc.Register(internalServer.GRPC())
	}
	controller.Start(ctx)
	defer controller.Close()
	startSandboxReaper(ctx, sandboxRT.Reaper, cfg.Sandbox.ReapInterval.Std(), logger)
	if internalServer != nil {
		internalServer.Serve()
	}
	if hub == nil {
		go controlservice.ConsumeEnvelopeOutbox(
			ctx,
			cluster.New(pool),
			controlSvc,
			"control:"+cfg.Gateway.InstanceID,
			100*time.Millisecond,
			logger,
		)
	}

	if err := controller.RecoverQueued(ctx); err != nil {
		logger.Warn("recover queued runs failed", "err", err)
	}

	workers := workflow.NewPool(queue, controller, cfg.Workflow.Workers, workflow.WorkerConfig{
		Owner:        "control",
		LeaseTTL:     cfg.Workflow.LeaseTTL.Std(),
		PollInterval: cfg.Workflow.PollInterval.Std(),
	})
	workers.Start()
	defer workers.Stop()

	recoveryDone := make(chan struct{})
	go func() {
		defer close(recoveryDone)
		interval := cfg.Workflow.RecoveryDelay.Std()
		if interval <= 0 {
			interval = 10 * time.Second
		}
		timer := time.NewTimer(interval)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		// Continue reconciling after startup: a lost offline callback from a
		// crashed Runtime Gateway must not strand an active Run until timeout.
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := controller.RecoverActive(ctx); err != nil {
				logger.Warn("recover active runs failed", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	metricsCollector := func(ctx context.Context) {
		collectControlPlaneMetrics(ctx, pool, metrics)
		stats, err := queue.Stats(ctx)
		if err != nil {
			logger.Warn("collect workflow metrics failed", "err", err)
			return
		}
		for _, taskType := range []workflow.TaskType{
			workflow.TaskDispatch, workflow.TaskRetry, workflow.TaskTimeout, workflow.TaskReconcile,
		} {
			for _, status := range []workflow.Status{
				workflow.StatusPending, workflow.StatusLeased, workflow.StatusDone,
				workflow.StatusDead, workflow.StatusCancelled,
			} {
				count := stats.ByTypeStatus[taskType][status]
				metrics.Set(observe.MetricWorkflowTasks, "Run tasks by type and status.", map[string]string{
					"type": string(taskType), "status": string(status),
				}, float64(count))
			}
			metrics.Set(observe.MetricWorkflowTaskAge, "Age of the oldest pending task by type.", map[string]string{
				"type": string(taskType),
			}, stats.OldestPendingByType[taskType].Seconds())
		}
		snapshot := workers.Metrics().Snapshot()
		metrics.SetCounter(observe.MetricWorkflowClaimsTotal, "Cumulative workflow task claims.", nil, float64(snapshot.Claims))
		metrics.SetCounter(observe.MetricWorkflowAcksTotal, "Cumulative workflow task acks.", nil, float64(snapshot.Acks))
		metrics.SetCounter(observe.MetricWorkflowNacksTotal, "Cumulative workflow task nacks.", nil, float64(snapshot.Nacks))
		metrics.SetCounter(observe.MetricWorkflowFailsTotal, "Cumulative workflow task failures.", nil, float64(snapshot.Fails))
		metrics.SetCounter(observe.MetricWorkflowDeadTotal, "Cumulative dead-lettered tasks.", nil, float64(snapshot.Dead))
		metrics.SetCounter(observe.MetricWorkflowLeaseLostTotal, "Cumulative lost leases.", nil, float64(snapshot.LeaseLost))
		metrics.SetCounter(observe.MetricWorkflowPanicsTotal, "Cumulative handler panics.", nil, float64(snapshot.Panics))
		metrics.Set(observe.MetricWorkflowClaimDuration, "Average workflow claim duration in seconds.", nil, snapshot.ClaimAverage.Seconds())
		metrics.Set(observe.MetricWorkflowHandlerDuration, "Average workflow handler duration in seconds.", nil, snapshot.HandlerAverage.Seconds())
		metrics.SetCounter(observe.MetricStaleDaemonEventsTotal, "Dropped stale-epoch events.", nil, float64(controller.StaleEvents()))
		metrics.SetCounter(observe.MetricEventGapsTotal, "Event sequence gaps.", nil, float64(controller.GapEvents()))
		metrics.SetCounter(observe.MetricEphemeralEventsTotal, "Skipped ephemeral events.", nil, float64(controller.EphemeralEvents()))
		if hub == nil {
			return
		}
		for _, daemon := range hub.List() {
			used := daemon.RunningCount
			if daemon.Reserved > used {
				used = daemon.Reserved
			}
			total := daemon.MaxConcurrentRuns
			if total <= 0 {
				total = 1
			}
			labels := map[string]string{
				"daemon": daemon.DaemonID, "runtime": daemon.RuntimeType.String(),
			}
			metrics.Set(observe.MetricDaemonCapacity, "Daemon capacity by kind.", map[string]string{
				"daemon": labels["daemon"], "runtime": labels["runtime"], "kind": "used",
			}, float64(used))
			metrics.Set(observe.MetricDaemonCapacity, "Daemon capacity by kind.", map[string]string{
				"daemon": labels["daemon"], "runtime": labels["runtime"], "kind": "total",
			}, float64(total))
		}
	}

	var daemonListener net.Listener
	var grpcServer *grpc.Server
	if hub != nil {
		daemonListener, grpcServer, err = startDaemonGRPC(cfg, hub)
		if err != nil {
			logger.Error("listen grpc failed", "addr", cfg.GRPC.Addr, "err", err)
			return 1
		}
	}

	statusService := statuspkg.New(statuspkg.Options{
		Hub:      hub,
		AppHub:   appHub,
		Runs:     runs,
		Workflow: queue,
		Health: func(ctx context.Context) error {
			return db.Health(ctx, pool, cfg.Database.HealthTimeout.Std())
		},
		Version:   version.Version,
		Commit:    version.Commit,
		StartedAt: startedAt,
	})

	// Admission control. Limits are per App; zero disables the dimension.
	quotaPolicy := quota.New(runs, quota.Limits{
		MaxConcurrentRuns: cfg.Quota.MaxConcurrentRuns,
		RunsPerMinute:     cfg.Quota.RunsPerMinute,
	})

	// Probes read the connection inventory this process actually owns. In the
	// single-process deployment that is AppHub + DaemonHub; the split control/api
	// role owns neither, so it reads the shared PostgreSQL leases instead.
	presence := probe.Inventory{}
	if hub != nil {
		presence.LocalApps = appHub
		presence.LocalDaemons = hub
	} else {
		presence.Cluster = cluster.New(pool)
	}
	probes := probe.New(probe.Options{
		Apps:      registry,
		Bindings:  registry,
		Inventory: presence,
	})
	mcpChecks := mcpcheck.New(mcpcheck.Options{
		Resolver: registry,
		Address:  cfg.MCP.RuntimeAddr,
		Timeout:  cfg.MCP.Timeout.Std(),
	})
	runnerStore := runnerstore.New(pool)
	workspaceManager, err := workspace.New(cfg.Workspace.Root, workspace.Options{
		MaxFileBytes:  cfg.Workspace.MaxFileBytes,
		MaxTotalBytes: cfg.Workspace.MaxTotalBytes,
		MaxFiles:      cfg.Workspace.MaxFiles,
		MaxDepth:      cfg.Workspace.MaxDepth,
	})
	if err != nil {
		logger.Error("initialize runtime workspace failed", "root", cfg.Workspace.Root, "err", err)
		return 1
	}
	runtimeStore := runtimestore.New(pool)
	runtimeContainers, err := runtimecontainer.New(cfg.Runtime.DockerHost, cfg.Runtime.DockerAPIVersion, runtimecontainer.Options{
		Enabled:              cfg.Runtime.Enabled,
		Image:                cfg.Runtime.Image,
		GatewayAddr:          cfg.Runtime.GatewayAddr,
		Token:                cfg.Runtime.Token,
		Network:              cfg.Runtime.Network,
		HostWorkspaceRoot:    cfg.Runtime.HostWorkspaceRoot,
		HostRevisionRoot:     cfg.Runtime.HostRevisionRoot,
		ControlWorkspaceRoot: filepath.Join(workspaceManager.Root(), "workspaces"),
		ContainerPrefix:      cfg.Runtime.ContainerPrefix,
		InstancePrefix:       cfg.Runtime.InstancePrefix,
		User:                 cfg.Runtime.User,
		MemoryBytes:          cfg.Runtime.MemoryBytes,
		NanoCPUs:             cfg.Runtime.NanoCPUs,
		PIDsLimit:            cfg.Runtime.PIDsLimit,
		WorkspaceMemoryBytes: cfg.Runtime.WorkspaceMemoryBytes,
		WorkspaceNanoCPUs:    cfg.Runtime.WorkspaceNanoCPUs,
		WorkspacePIDsLimit:   cfg.Runtime.WorkspacePIDsLimit,
		WorkspaceIdleTimeout: cfg.Runtime.WorkspaceIdleTimeout.Std(),
		Revisions:            registry,
		State:                runtimeStore,
		Runtimes:             runtimeStore,
		Logger:               logger,
	})
	if err != nil {
		logger.Error("initialize runtime container manager failed", "err", err)
		return 1
	}
	if runtimeContainers.Enabled() {
		reconcileCtx, cancelReconcile := context.WithCancel(context.Background())
		defer cancelReconcile()
		go runtimeContainers.RunReconciler(reconcileCtx, 30*time.Second, logger)
	}
	importCtx, cancelImport := context.WithTimeout(context.Background(), 30*time.Second)
	if err := runtimeimport.MigrateLegacyProjects(importCtx, pool, workspaceManager, runtimeStore, registry, logger); err != nil {
		logger.Warn("legacy runtime project migration incomplete", "err", err)
	}
	cancelImport()

	api := httpapi.NewServer(runs, queue, httpapi.Config{
		BearerToken:          cfg.HTTP.BearerToken,
		AdminToken:           cfg.HTTP.AdminToken,
		ConsoleToken:         cfg.HTTP.ConsoleToken,
		AllowLegacyBearer:    cfg.HTTP.AllowLegacyBearer,
		WSTokenTTL:           cfg.HTTP.WSTokenTTL.Std(),
		WSTokenSecret:        cfg.HTTP.WSTokenSecret,
		PublicWSURL:          cfg.HTTP.PublicWSURL,
		DisableWS:            appPlane != nil,
		DefaultRunTimeoutMS:  selfdesc.DefaultRunTimeoutMS,
		DefaultToolTimeoutMS: selfdesc.DefaultToolTimeoutMS,
		Meta: selfdesc.New(selfdesc.Options{
			Version:              version.Version,
			Commit:               version.Commit,
			Built:                version.Built,
			DefaultRunTimeoutMS:  selfdesc.DefaultRunTimeoutMS,
			DefaultToolTimeoutMS: selfdesc.DefaultToolTimeoutMS,
			MaxToolTimeoutMS:     selfdesc.DefaultMaxToolTimeoutMS,
			WSTokenTTL:           cfg.HTTP.WSTokenTTL.Std(),
		}),
		Status:             statusService,
		Logs:               logRing,
		Audit:              auditstore.New(pool),
		AppHub:             appHub,
		Daemons:            hub,
		Presence:           &presence,
		Probes:             probes,
		MCPCheck:           mcpChecks,
		ModelCheck:         modelcheck.New(registry),
		Runners:            runnerStore,
		RunnerToken:        cfg.Runner.Token,
		RuntimeToken:       cfg.Runtime.Token,
		RunnerLeaseTTL:     cfg.Runner.LeaseTTL.Std(),
		Workspace:          workspaceManager,
		Revisions:          registry,
		SandboxTasks:       runnerStore,
		Runtimes:           runtimeStore,
		RuntimeContainers:  runtimeContainers,
		RuntimeImportRoots: cfg.Runtime.ImportRoots,
		Assistant:          assistant.New(registry),
		ReadinessCheck: func(ctx context.Context) error {
			return db.Health(ctx, pool, cfg.Database.HealthTimeout.Std())
		},
		Canceller:        controller,
		Resumer:          controller,
		QuotaPolicy:      quotaPolicy,
		Metrics:          metrics,
		MetricsCollector: metricsCollector,
		Logger:           logger,
	}, registry)
	httpListener, err := net.Listen("tcp", cfg.HTTP.Addr)
	if err != nil {
		logger.Error("listen http failed", "addr", cfg.HTTP.Addr, "err", err)
		return 1
	}
	httpServer := &http.Server{
		Handler:      api.Handler(),
		ReadTimeout:  cfg.HTTP.ReadTimeout.Std(),
		WriteTimeout: cfg.HTTP.WriteTimeout.Std(),
	}
	go func() {
		if err := httpServer.Serve(httpListener); err != nil && err != http.ErrServerClosed {
			logger.Error("http server stopped", "err", err)
		}
	}()

	logger.Info("levier ready",
		"config", *configPath,
		"grpc_addr", cfg.GRPC.Addr,
		"internal_grpc_addr", cfg.GRPC.InternalAddr,
		"http_addr", cfg.HTTP.Addr,
	)
	<-ctx.Done()

	shutdownStarted := time.Now()
	forcedShutdown := false
	logger.Info("levier stopping")
	workers.Stop()
	logger.Info("workflow workers stopped")
	controller.Close()
	logger.Info("control stopped")
	if hub != nil {
		hub.Close()
		logger.Info("daemon hub stopped")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout.Std())
	_ = httpServer.Shutdown(shutdownCtx)
	cancel()
	_ = httpListener.Close()
	if grpcServer != nil {
		stopped := make(chan struct{})
		go func() {
			grpcServer.GracefulStop()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-time.After(cfg.GRPC.ShutdownTimeout.Std()):
			forcedShutdown = true
			logger.Warn("grpc graceful shutdown timed out; forcing stop")
			grpcServer.Stop()
		}
		_ = daemonListener.Close()
	}
	<-recoveryDone
	<-reaperDone
	logger.Info("levier stopped",
		"forced", forcedShutdown,
		"duration_ms", time.Since(shutdownStarted).Milliseconds(),
	)
	return 0
}

func printServeUsage(out io.Writer) {
	fmt.Fprintln(out, "usage: levier serve [--config path]")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Start the Levier control plane (long-running).")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Options:")
	fmt.Fprintln(out, "  --config path   path to YAML configuration")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "next: levier serve --config levier.yaml")
}

func daemonAuthenticator(tokens map[string]string) connection.Authenticator {
	shared := tokens["*"]
	return func(daemonID, token string) bool {
		if expected, ok := tokens[daemonID]; ok {
			return subtle.ConstantTimeCompare([]byte(expected), []byte(token)) == 1
		}
		// A shared runtime token lets the local SDK register a fresh runtime
		// without asking its author to invent a daemon id/token pair.
		if shared != "" {
			return subtle.ConstantTimeCompare([]byte(shared), []byte(token)) == 1
		}
		return false
	}
}
