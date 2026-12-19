package commands

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/platform/config"
	"github.com/fluffyTighnari/levier/internal/platform/db"
)

type migrateStatusResult struct {
	Database string                `json:"database"`
	Current  int64                 `json:"current"`
	Applied  int                   `json:"applied"`
	Pending  []db.PendingMigration `json:"pending"`
}

type migrateUpResult struct {
	Database string `json:"database"`
	Before   int64  `json:"before"`
	After    int64  `json:"after"`
	Applied  int    `json:"applied"`
	Pending  int    `json:"pending"`
}

func runMigrate(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printMigrateUsage(stdout)
		return 0
	}
	switch args[0] {
	case "status":
		return runMigrateStatus(args[1:], stdout, stderr)
	case "up":
		return runMigrateUp(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printMigrateUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown migrate command: %s\n\n", args[0])
		printMigrateUsage(stderr)
		return 2
	}
}

func printMigrateUsage(out io.Writer) {
	fmt.Fprintln(out, "usage:")
	fmt.Fprintln(out, "  levier admin migrate status [--config path] [--json]")
	fmt.Fprintln(out, "  levier admin migrate up [--config path] [--json]")
}

func runMigrateStatus(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("migrate status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", controlConfigValue(), "path to YAML configuration")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 30*time.Second, "database operation timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "admin migrate status", "unexpected argument: "+flags.Arg(0), "")
	}

	cfg, pool, openErr := openMigrationPool(*configPath, *timeout)
	if openErr != nil {
		return failWith(*asJSON, stdout, stderr, openErr)
	}
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	state, err := db.Status(ctx, pool)
	if err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, "migration status failed").
				WithFix("check PostgreSQL connectivity and retry"))
	}
	result := migrateStatusResult{
		Database: redactDatabaseURL(cfg.Database.URL),
		Current:  state.Current,
		Applied:  len(state.Applied),
		Pending:  state.Pending,
	}
	if *asJSON {
		return encodeJSON(stdout, result, stderr)
	}
	fmt.Fprintf(stdout, "database: %s\n", result.Database)
	fmt.Fprintf(stdout, "current: %d\n", result.Current)
	fmt.Fprintf(stdout, "applied: %d\n", result.Applied)
	fmt.Fprintf(stdout, "pending: %d\n", len(result.Pending))
	for _, pending := range result.Pending {
		fmt.Fprintf(stdout, "  %s\n", pending.Filename)
	}
	return 0
}

func runMigrateUp(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("migrate up", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", controlConfigValue(), "path to YAML configuration")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 2*time.Minute, "database operation timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "admin migrate up", "unexpected argument: "+flags.Arg(0), "")
	}

	cfg, pool, openErr := openMigrationPool(*configPath, *timeout)
	if openErr != nil {
		return failWith(*asJSON, stdout, stderr, openErr)
	}
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	before, err := db.Status(ctx, pool)
	if err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, "migration status failed").
				WithFix("check PostgreSQL connectivity and retry"))
	}
	database := redactDatabaseURL(cfg.Database.URL)
	if !*asJSON {
		fmt.Fprintf(stdout, "database: %s\n", database)
		fmt.Fprintf(stdout, "pending: %d\n", len(before.Pending))
		for _, pending := range before.Pending {
			fmt.Fprintf(stdout, "  %s\n", pending.Filename)
		}
	}
	if len(before.Pending) == 0 {
		result := migrateUpResult{Database: database, Before: before.Current, After: before.Current}
		if *asJSON {
			return encodeJSON(stdout, result, stderr)
		}
		fmt.Fprintln(stdout, "already up to date")
		return 0
	}

	if err := db.Migrate(ctx, pool); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, "migration up failed").
				WithFix("inspect control-plane database logs and retry"))
	}
	after, err := db.Status(ctx, pool)
	if err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, "migration status after up failed").
				WithFix("check PostgreSQL connectivity and retry"))
	}
	applied := len(before.Pending) - len(after.Pending)
	if applied < 0 {
		applied = 0
	}
	result := migrateUpResult{
		Database: database,
		Before:   before.Current,
		After:    after.Current,
		Applied:  applied,
		Pending:  len(after.Pending),
	}
	if *asJSON {
		return encodeJSON(stdout, result, stderr)
	}
	fmt.Fprintf(stdout, "applied: %d\n", result.Applied)
	fmt.Fprintf(stdout, "current: %d\n", result.After)
	return 0
}

func openMigrationPool(configPath string, timeout time.Duration) (config.Config, *pgxpool.Pool, *clierr.Error) {
	configPath = expandUserPath(configPath)
	cfg, err := config.Load(configPath)
	if err != nil {
		return config.Config{}, nil, clierr.New(clierr.ConfigError, "load config failed").
			WithFix("check --config path or LEVIER_CONFIG")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	pool, err := db.Open(ctx, db.Config{
		URL:            cfg.Database.URL,
		MaxConns:       cfg.Database.MaxConns,
		MinConns:       cfg.Database.MinConns,
		ConnectTimeout: cfg.Database.ConnectTimeout.Std(),
		HealthTimeout:  cfg.Database.HealthTimeout.Std(),
	})
	if err != nil {
		return config.Config{}, nil, clierr.New(clierr.NetworkError, "connect database failed").
			WithFix("check PostgreSQL and LEVIER_DATABASE_URL").WithRetryable(true)
	}
	return cfg, pool, nil
}

func redactDatabaseURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return "invalid database url"
	}
	return parsed.Redacted()
}
