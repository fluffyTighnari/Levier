#!/bin/sh
# Levier — thin source-checkout wrapper around the Levier CLI.
#
# All stack behavior (environment files, secrets, image builds, host runner,
# demo App, profile sync and lifecycle commands) lives in `levier up/down/...`.
# This script only locates or builds the local CLI and forwards the legacy
# start-script flags.
#
# Copyright 2026 The Levier Authors.

set -eu
umask 077

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$ROOT_DIR"

COMPOSE_FILE=${LEVIER_COMPOSE_FILE:-docker-compose.yml}
ENV_FILE=${LEVIER_ENV_FILE:-.env}
RUNNER_CONFIG=${LEVIER_RUNNER_CONFIG:-runner.yaml}

COMMAND=
DRY_RUN=0
NO_OPEN=0
BUILD_FLAG=
MODE=containers
DEMO=0
START_AGENT=0
PROFILE_NAMES=
TIMEOUT=180
ALLOW_WEAK=0
VOLUMES=0
ASSUME_YES=0
FOLLOW=0
VERBOSE=0
LOG_ARGS=
LEVIER_BIN=

usage() {
	cat <<'EOF'
Levier start (source checkout wrapper)

Usage:
  ./start.sh [up|down|status|ps|logs|reset] [options]

Commands:
  up                  Start the stack (default); runs `levier up`
  down                Stop compose services and the host runner
  status              Show control-plane status; runs `levier status`
  ps                  Show compose service status; runs `levier ps`
  logs [service...]   Show recent logs; -f/--follow to stream
  reset               Stop and remove database/volume state (requires --yes)
  help                Show this help

Options:
  --dry-run           Print planned actions without changing state
  --no-open           Do not open the console in a browser
  --build             Force image rebuild
  --no-build          Never build images
  --mode MODE         containers (default) or host
  --runner-config P   Host runner YAML (default: runner.yaml)
  --demo              Initialize counter-agent credentials and start the agent
  --all               Also initialize and start the example App
  --profile NAME      Compose profile; repeat or comma-separate
  --env-file PATH     Environment file (default: .env)
  --timeout VALUE     Readiness timeout in seconds or a duration (default: 180)
  --allow-weak-secrets
                      Allow development placeholder tokens
  --volumes           With down/reset, remove named volumes
  --verbose, -v       Print the delegated levier command
  --yes, -y           Confirm destructive actions
  -f, --follow        Follow logs
  -h, --help          Show this help

All options are forwarded to `levier`; see `levier help`, `levier up --help`,
and `levier down --help`.
EOF
}

die() {
	printf 'Error: %s\n' "$*" >&2
	exit 1
}

append_log_arg() {
	LOG_ARGS="${LOG_ARGS}${LOG_ARGS:+ }$1"
}

while [ $# -gt 0 ]; do
	case "$1" in
		up|down|status|ps|logs|reset|help)
			if [ -z "$COMMAND" ]; then
				COMMAND=$1
			elif [ "$COMMAND" = logs ]; then
				append_log_arg "$1"
			else
				die "unexpected argument: $1"
			fi
			shift
			;;
		--dry-run) DRY_RUN=1; shift ;;
		--no-open) NO_OPEN=1; shift ;;
		--build) BUILD_FLAG=--build; shift ;;
		--no-build) BUILD_FLAG=--no-build; shift ;;
		--mode)
			[ $# -ge 2 ] || die "--mode requires a value"
			MODE=$2
			shift 2
			;;
		--mode=*) MODE=${1#*=}; shift ;;
		--runner-config)
			[ $# -ge 2 ] || die "--runner-config requires a value"
			RUNNER_CONFIG=$2
			shift 2
			;;
		--runner-config=*) RUNNER_CONFIG=${1#*=}; shift ;;
		--demo) DEMO=1; shift ;;
		--all) START_AGENT=1; shift ;;
		--profile)
			[ $# -ge 2 ] || die "--profile requires a value"
			PROFILE_NAMES="${PROFILE_NAMES}${PROFILE_NAMES:+,}$2"
			shift 2
			;;
		--profile=*)
			PROFILE_NAMES="${PROFILE_NAMES}${PROFILE_NAMES:+,}${1#*=}"
			shift
			;;
		--env-file)
			[ $# -ge 2 ] || die "--env-file requires a value"
			ENV_FILE=$2
			shift 2
			;;
		--env-file=*) ENV_FILE=${1#*=}; shift ;;
		--timeout)
			[ $# -ge 2 ] || die "--timeout requires a value"
			TIMEOUT=$2
			shift 2
			;;
		--timeout=*) TIMEOUT=${1#*=}; shift ;;
		--allow-weak-secrets) ALLOW_WEAK=1; shift ;;
		--yes|-y) ASSUME_YES=1; shift ;;
		--volumes) VOLUMES=1; shift ;;
		-f|--follow) FOLLOW=1; shift ;;
		-v|--verbose) VERBOSE=1; shift ;;
		-h|--help) COMMAND=help; shift ;;
		--)
			shift
			while [ $# -gt 0 ]; do
				append_log_arg "$1"
				shift
			done
			;;
		-*)
			die "unknown option: $1 (try --help)"
			;;
		*)
			if [ -z "$COMMAND" ]; then
				die "unknown command: $1 (try --help)"
			fi
			[ "$COMMAND" = logs ] || die "unexpected argument: $1"
			append_log_arg "$1"
			shift
			;;
	esac
done

[ -n "$COMMAND" ] || COMMAND=up
[ -n "$TIMEOUT" ] || die "--timeout must not be empty"

case "$MODE" in
	containers|host) ;;
	*) die "--mode must be containers or host" ;;
esac

case "$TIMEOUT" in
	*[!0-9]*) TIMEOUT_ARG=$TIMEOUT ;;
	*) TIMEOUT_ARG="${TIMEOUT}s" ;;
esac

if [ -n "$PROFILE_NAMES" ]; then
	OLD_IFS=$IFS
	IFS=,
	for profile in $PROFILE_NAMES; do
		case "$profile" in
			''|*[!A-Za-z0-9_.-]*) IFS=$OLD_IFS; die "invalid profile name: $profile" ;;
		esac
	done
	IFS=$OLD_IFS
fi

resolve_levier() {
	case "$(uname -s 2>/dev/null || echo unknown)" in
		MINGW*|MSYS*|CYGWIN*) candidate="$ROOT_DIR/bin/levier.exe" ;;
		*) candidate="$ROOT_DIR/bin/levier" ;;
	esac
	if [ -x "$candidate" ]; then
		LEVIER_BIN=$candidate
		return 0
	fi
	if command -v go >/dev/null 2>&1; then
		if [ "$DRY_RUN" = 1 ]; then
			return 0
		fi
		mkdir -p "$ROOT_DIR/bin"
		if ! go build -o "$candidate" ./cmd/levier; then
			die "failed to build $candidate"
		fi
		LEVIER_BIN=$candidate
		if [ "$VERBOSE" = 1 ]; then
			printf '+ built %s\n' "$candidate"
		fi
		return 0
	fi
	if command -v levier >/dev/null 2>&1; then
		LEVIER_BIN=$(command -v levier)
		return 0
	fi
	die "levier CLI not found; install levier or install Go to build ./cmd/levier"
}

invoke_levier() {
	if [ "$VERBOSE" = 1 ]; then
		printf '+ levier'
		for arg in "$@"; do
			printf ' %s' "$arg"
		done
		printf '\n'
	fi
	if [ -n "$LEVIER_BIN" ]; then
		exec "$LEVIER_BIN" "$@"
	fi
	exec go run ./cmd/levier "$@"
}

run_up() {
	set -- up --file "$COMPOSE_FILE" --env-file "$ENV_FILE" --timeout "$TIMEOUT_ARG" --mode "$MODE"
	if [ -n "$PROFILE_NAMES" ]; then
		set -- "$@" --profile "$PROFILE_NAMES"
	fi
	if [ "$DRY_RUN" = 1 ]; then set -- "$@" --dry-run; fi
	if [ "$NO_OPEN" = 1 ]; then set -- "$@" --no-open; fi
	if [ -n "$BUILD_FLAG" ]; then set -- "$@" "$BUILD_FLAG"; fi
	if [ "$DEMO" = 1 ]; then set -- "$@" --demo; fi
	if [ "$START_AGENT" = 1 ]; then set -- "$@" --all; fi
	if [ "$ALLOW_WEAK" = 1 ]; then set -- "$@" --allow-weak-secrets; fi
	if [ "$MODE" = host ]; then
		set -- "$@" --runner-config "$RUNNER_CONFIG"
	fi
	invoke_levier "$@"
}

run_down() {
	if [ "$VOLUMES" = 1 ] && [ "$ASSUME_YES" = 0 ] && [ "$DRY_RUN" = 0 ]; then
		printf 'This removes pgdata, session state and MCP sockets. Type "reset" to continue: '
		read -r answer
		[ "$answer" = reset ] || die "aborted"
	fi
	set -- down --file "$COMPOSE_FILE"
	if [ -f "$ENV_FILE" ] || [ -n "${LEVIER_ENV_FILE:-}" ]; then
		set -- "$@" --env-file "$ENV_FILE"
	fi
	if [ "$DRY_RUN" = 1 ]; then set -- "$@" --dry-run; fi
	if [ "$VOLUMES" = 1 ]; then set -- "$@" --volumes; fi
	invoke_levier "$@"
}

run_ps() {
	set -- ps --file "$COMPOSE_FILE"
	if [ -f "$ENV_FILE" ] || [ -n "${LEVIER_ENV_FILE:-}" ]; then
		set -- "$@" --env-file "$ENV_FILE"
	fi
	if [ "$DRY_RUN" = 1 ]; then set -- "$@" --dry-run; fi
	invoke_levier "$@"
}

run_logs() {
	set -- logs --file "$COMPOSE_FILE" --tail 200
	if [ -f "$ENV_FILE" ] || [ -n "${LEVIER_ENV_FILE:-}" ]; then
		set -- "$@" --env-file "$ENV_FILE"
	fi
	if [ "$DRY_RUN" = 1 ]; then set -- "$@" --dry-run; fi
	if [ "$FOLLOW" = 1 ]; then set -- "$@" --follow; fi
	if [ -n "$LOG_ARGS" ]; then
		# Word splitting is intentional: positional log service names.
		# shellcheck disable=SC2086
		set -- "$@" $LOG_ARGS
	fi
	invoke_levier "$@"
}

main() {
	case "$COMMAND" in
		help)
			usage
			return 0
			;;
		up)
			resolve_levier
			run_up
			;;
		down)
			resolve_levier
			run_down
			;;
		reset)
			VOLUMES=1
			resolve_levier
			run_down
			;;
		status)
			resolve_levier
			invoke_levier status
			;;
		ps)
			resolve_levier
			run_ps
			;;
		logs)
			resolve_levier
			run_logs
			;;
		*)
			die "unknown command: $COMMAND"
			;;
	esac
}

main "$@"
