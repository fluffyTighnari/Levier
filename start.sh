#!/bin/sh
# Levier — local bootstrap for Docker Compose.
#
# This script is intentionally a thin wrapper around docker compose. It does
# not start a second orchestration stack: it prepares .env, builds missing
# images, starts the selected services, waits for the console, and optionally
# starts the demo App or a host runner.
#
# Usage:
#   ./start.sh [up|down|status|logs|reset] [options]
#   ./start.sh --help
#
# Copyright 2026 The Levier Authors.

set -eu
umask 077

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$ROOT_DIR"

COMPOSE_FILE=${LEVIER_COMPOSE_FILE:-docker-compose.yml}
ENV_FILE=${LEVIER_ENV_FILE:-.env}
CONSOLE_URL=${LEVIER_CONSOLE_URL:-http://127.0.0.1:3000}
LEVIER_URL=${LEVIER_SERVER:-http://127.0.0.1:8080}

COMMAND=up
MODE=containers
BUILD=auto
OPEN=1
DRY_RUN=0
DEMO=0
TIMEOUT=180
PROFILE_NAMES=
ALLOW_WEAK=0
VOLUMES=0
ASSUME_YES=0
FOLLOW=0
VERBOSE=0
LOG_ARGS=
RUNNER_CONFIG=${LEVIER_RUNNER_CONFIG:-runner.yaml}

RUNNER_PID_FILE="$ROOT_DIR/data/run/runner.pid"
RUNNER_TOKEN_FILE="$ROOT_DIR/data/run/runner_token"
RUNNER_LOG="$ROOT_DIR/data/logs/runner.log"
LEVIER_BIN=

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
	C_RESET=$(printf '\033[0m')
	C_OK=$(printf '\033[32m')
	C_WARN=$(printf '\033[33m')
	C_ERR=$(printf '\033[31m')
	C_DIM=$(printf '\033[2m')
else
	C_RESET= C_OK= C_WARN= C_ERR= C_DIM=
fi

info() { printf '%s\n' "$*"; }
ok() { printf '  %s✓%s %s\n' "$C_OK" "$C_RESET" "$*"; }
warn() { printf '  %s!%s %s\n' "$C_WARN" "$C_RESET" "$*" >&2; }
step() { printf '\n%s==> %s%s\n' "$C_DIM" "$*" "$C_RESET"; }
die() {
	printf '\n%sError:%s %s\n' "$C_ERR" "$C_RESET" "$*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
Levier start

Usage:
  ./start.sh [up|down|status|logs|reset] [options]

Commands:
  up                  Start the stack (default)
  down                Stop compose services and the host runner
  status              Show compose status, readiness and runner state
  logs [service...]   Show recent logs; -f/--follow to stream
  reset               Stop and remove database/volume state (requires --yes)
  help                Show this help

Options:
  --dry-run           Print actions without writing files or starting services
  --no-open           Do not open the browser
  --build             Force image rebuild
  --no-build          Never build images
  --mode MODE         containers (default) or host
  --runner-config P   Host runner YAML (default: runner.yaml)
  --demo              Create counter-agent credentials and start the agent
  --profile NAME      Compose profile; repeat or comma-separate
  --env-file PATH     Environment file (default: .env)
  --timeout SECONDS   Readiness timeout (default: 180)
  --allow-weak-secrets
                      Allow development placeholder tokens
  --verbose, -v       Print commands
  --yes, -y           Confirm destructive actions
  -f, --follow        Follow logs
  -h, --help          Show this help

Examples:
  ./start.sh
  ./start.sh --no-open
  ./start.sh --mode host --runner-config runner.yaml
  ./start.sh --demo
  ./start.sh logs -f levier
  ./start.sh down
  ./start.sh reset --yes
EOF
}

validate_name() {
	case "$1" in
		''|*[!A-Za-z0-9_.-]*) die "invalid name: $1" ;;
	esac
}

while [ $# -gt 0 ]; do
	case "$1" in
		up|down|status|logs|reset|help)
			COMMAND=$1
			shift
			;;
		--dry-run) DRY_RUN=1; shift ;;
		--no-open) OPEN=0; shift ;;
		--build) BUILD=always; shift ;;
		--no-build) BUILD=never; shift ;;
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
				LOG_ARGS="${LOG_ARGS}${LOG_ARGS:+ }$1"
				shift
			done
			;;
		-*)
			die "unknown option: $1 (try --help)"
			;;
		*)
			LOG_ARGS="${LOG_ARGS}${LOG_ARGS:+ }$1"
			shift
			;;
	esac
done

case "$MODE" in
	containers|host) ;;
	*) die "--mode must be containers or host" ;;
esac

case "$TIMEOUT" in
	''|*[!0-9]*) die "--timeout must be a number" ;;
esac

PROFILE_FLAGS=
if [ -n "$PROFILE_NAMES" ]; then
	OLD_IFS=$IFS
	IFS=,
	for profile in $PROFILE_NAMES; do
		validate_name "$profile"
		PROFILE_FLAGS="$PROFILE_FLAGS --profile $profile"
	done
	IFS=$OLD_IFS
fi

run_native() {
	if [ "$DRY_RUN" = 1 ]; then
		printf '  %swould run:%s %s\n' "$C_DIM" "$C_RESET" "$*"
		return 0
	fi
	if [ "$VERBOSE" = 1 ]; then
		printf '+ %s\n' "$*"
	fi
	"$@"
}

compose() {
	# PROFILE_FLAGS is validated above and intentionally word-split.
	# shellcheck disable=SC2086
	if [ -n "$PROFILE_FLAGS" ]; then
		docker compose --file "$COMPOSE_FILE" --project-directory "$ROOT_DIR" \
			--env-file "$ENV_FILE" $PROFILE_FLAGS "$@"
	else
		docker compose --file "$COMPOSE_FILE" --project-directory "$ROOT_DIR" \
			--env-file "$ENV_FILE" "$@"
	fi
}

run_compose() {
	if [ "$DRY_RUN" = 1 ]; then
		printf '  %swould run:%s docker compose --file %s --env-file %s %s %s\n' \
			"$C_DIM" "$C_RESET" "$COMPOSE_FILE" "$ENV_FILE" "$PROFILE_FLAGS" "$*"
		return 0
	fi
	if [ "$VERBOSE" = 1 ]; then
		printf '+ docker compose --file %s --env-file %s %s %s\n' \
			"$COMPOSE_FILE" "$ENV_FILE" "$PROFILE_FLAGS" "$*"
	fi
	compose "$@"
}

native_path() {
	case "$(uname -s 2>/dev/null || echo unknown)" in
		MINGW*|MSYS*|CYGWIN*)
			if command -v cygpath >/dev/null 2>&1; then
				cygpath -w "$1"
				return 0
			fi
			;;
	esac
	printf '%s' "$1"
}

check_docker() {
	step "检查依赖"
	command -v docker >/dev/null 2>&1 || die "docker is not installed"
	docker info >/dev/null 2>&1 || die "Docker daemon is not reachable"
	ok "docker $(docker version --format '{{.Server.Version}}' 2>/dev/null || echo unknown)"
	docker compose version >/dev/null 2>&1 || die "docker compose v2 is not installed"
	ok "docker compose available"
	[ -f "$COMPOSE_FILE" ] || die "compose file not found: $COMPOSE_FILE"
	ok "compose file: $COMPOSE_FILE"

	case "$(uname -s 2>/dev/null || echo unknown)" in
		MINGW*|MSYS*|CYGWIN*)
			if command -v cygpath >/dev/null 2>&1; then
				if [ -z "${LEVIER_RUNTIME_HOST_WORKSPACE_ROOT:-}" ]; then
					LEVIER_RUNTIME_HOST_WORKSPACE_ROOT=$(cygpath -w "$ROOT_DIR/data/workspaces")
					export LEVIER_RUNTIME_HOST_WORKSPACE_ROOT
				fi
				if [ -z "${LEVIER_RUNTIME_HOST_REVISION_ROOT:-}" ]; then
					LEVIER_RUNTIME_HOST_REVISION_ROOT=$(cygpath -w "$ROOT_DIR/data/revisions")
					export LEVIER_RUNTIME_HOST_REVISION_ROOT
				fi
			fi
			;;
	esac
}

port_in_use() {
	port=$1
	if command -v lsof >/dev/null 2>&1; then
		lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1
	elif command -v ss >/dev/null 2>&1; then
		ss -ltn 2>/dev/null | awk '{print $4}' | grep -Eq "[:.]${port}$"
	elif command -v netstat >/dev/null 2>&1; then
		netstat -an 2>/dev/null | grep -E "[:.]${port}[[:space:]].*LISTEN" >/dev/null 2>&1
	else
		return 1
	fi
}

check_ports() {
	if curl -fsS --max-time 2 "$CONSOLE_URL/readyz" >/dev/null 2>&1; then
		ok "existing console detected; skipping port checks"
		return 0
	fi
	for port in 3000 8080 9090 9091; do
		if port_in_use "$port"; then
			die "port $port is already in use; inspect it with: lsof -nP -iTCP:$port -sTCP:LISTEN"
		fi
	done
	ok "ports 3000/8080/9090/9091 are available"
}

get_env() {
	key=$1
	[ -f "$ENV_FILE" ] || return 1
	sed -n "s/^${key}=//p" "$ENV_FILE" | tr -d '\r' | tail -n 1
}

replace_env() {
	key=$1
	value=$2
	tmp="${ENV_FILE}.tmp.$$"
	awk -v k="$key" -v v="$value" '
		BEGIN { done = 0 }
		index($0, k "=") == 1 { print k "=" v; done = 1; next }
		{ print }
		END { if (!done) print k "=" v }
	' "$ENV_FILE" >"$tmp"
	mv "$tmp" "$ENV_FILE"
}

set_env() {
	key=$1
	value=$2
	if [ -f "$ENV_FILE" ] && grep -q "^${key}=" "$ENV_FILE" 2>/dev/null; then
		replace_env "$key" "$value"
	else
		printf '%s=%s\n' "$key" "$value" >>"$ENV_FILE"
	fi
}

gen_secret() {
	if command -v openssl >/dev/null 2>&1; then
		openssl rand -hex 32
	elif command -v python3 >/dev/null 2>&1; then
		python3 -c 'import secrets; print(secrets.token_hex(32))'
	elif command -v python >/dev/null 2>&1; then
		python -c 'import secrets; print(secrets.token_hex(32))'
	elif [ -r /dev/urandom ]; then
		od -An -N32 -tx1 /dev/urandom | tr -d ' \n'
	else
		die "cannot generate a secret: install openssl or python"
	fi
}

existing_postgres_password() {
	docker inspect levier-mvp-postgres-1 --format '{{range .Config.Env}}{{println .}}{{end}}' 2>/dev/null |
		sed -n 's/^POSTGRES_PASSWORD=//p' | head -n 1
}

pgdata_exists() {
	docker volume inspect levier-mvp_pgdata >/dev/null 2>&1
}

ensure_postgres_password() {
	value=$(get_env POSTGRES_PASSWORD 2>/dev/null || true)
	if [ -z "$value" ]; then
		running=$(existing_postgres_password 2>/dev/null || true)
		if [ -n "$running" ]; then
			if [ "$DRY_RUN" = 1 ]; then
				info "  would preserve the existing database password"
			else
				set_env POSTGRES_PASSWORD "$running"
				ok "preserved existing database password"
			fi
			return 0
		fi
		if pgdata_exists; then
			die "existing pgdata volume found but POSTGRES_PASSWORD is not set; set the original password in $ENV_FILE or run ./start.sh reset --yes"
		fi
		ensure_secret POSTGRES_PASSWORD
		return 0
	fi
	running=$(existing_postgres_password 2>/dev/null || true)
	if [ -n "$running" ] && [ "$running" != "$value" ]; then
		die "POSTGRES_PASSWORD in $ENV_FILE does not match the running postgres container; restore the old value or run ./start.sh reset --yes"
	fi
}

ensure_secret() {
	key=$1
	value=$(get_env "$key" 2>/dev/null || true)
	if [ -n "$value" ]; then
		return 0
	fi
	if [ "$DRY_RUN" = 1 ]; then
		info "  would generate $key"
		return 0
	fi
	set_env "$key" "$(gen_secret)"
	ok "$key generated"
}

check_weak_secrets() {
	[ "$DRY_RUN" = 1 ] && return 0
	for key in LEVIER_ADMIN_TOKEN LEVIER_CONSOLE_TOKEN LEVIER_RUNNER_TOKEN LEVIER_RUNTIME_TOKEN; do
		value=$(get_env "$key" 2>/dev/null || true)
		case "$value" in
			''|change-me|admin-change-me|runner-change-me)
				if [ "$ALLOW_WEAK" = 1 ]; then
					warn "$key is a development placeholder (allowed by --allow-weak-secrets)"
				else
					die "$key is a development placeholder; set a strong value or pass --allow-weak-secrets"
				fi
				;;
		esac
	done
}

ensure_env() {
	step "准备配置"
	for dir in data/control data/workspaces data/revisions data/approvals data/imports data/agent data/logs data/run; do
		if [ "$DRY_RUN" = 1 ]; then
			info "  would ensure $dir"
		else
			mkdir -p "$dir"
		fi
	done

	if [ ! -f "$ENV_FILE" ]; then
		if [ "$DRY_RUN" = 1 ]; then
			info "  would create $ENV_FILE with generated secrets"
		else
			{
				printf '# Generated by start.sh. Do not commit this file.\n'
				printf '# Regenerate secrets only with reset; existing database passwords are preserved.\n'
			} >"$ENV_FILE"
			ok "$ENV_FILE created"
		fi
	fi

	ensure_postgres_password
	ensure_secret LEVIER_ADMIN_TOKEN
	ensure_secret LEVIER_CONSOLE_TOKEN
	ensure_secret LEVIER_RUNNER_TOKEN
	ensure_secret LEVIER_RUNTIME_TOKEN
	check_weak_secrets

	if [ "$DRY_RUN" = 0 ]; then
		chmod 600 "$ENV_FILE" 2>/dev/null || warn "could not chmod 600 $ENV_FILE"
	fi
	ok "environment ready: $ENV_FILE"
}

images_missing() {
	for image in levier-mvp-levier levier-mvp-console levier-mvp-mcp-runtime; do
		docker image inspect "$image" >/dev/null 2>&1 || return 0
	done
	if [ "$MODE" = containers ]; then
		for image in levier-mvp-react-runtime levier-mvp-echo-runtime; do
			docker image inspect "$image" >/dev/null 2>&1 || return 0
		done
	fi
	if [ "$DEMO" = 1 ]; then
		docker image inspect levier-mvp-agent >/dev/null 2>&1 || return 0
	fi
	return 1
}

select_services() {
	if [ "$MODE" = host ]; then
		SERVICES="postgres levier console docker-socket-proxy mcp-runtime"
		BUILD_SERVICES="levier console mcp-runtime"
	else
		SERVICES="postgres levier console docker-socket-proxy mcp-runtime react-runtime echo-runtime"
		BUILD_SERVICES="levier console mcp-runtime react-runtime echo-runtime"
	fi
	if [ "$DEMO" = 1 ]; then
		BUILD_SERVICES="$BUILD_SERVICES agent"
	fi
}

build_images() {
	step "构建镜像"
	select_services
	need_build=0
	if [ "$BUILD" = always ]; then
		need_build=1
	elif [ "$BUILD" = auto ]; then
		if images_missing; then
			need_build=1
		fi
	fi
	if [ "$BUILD" = never ] && images_missing; then
		die "required images are missing but --no-build was passed"
	fi
	if [ "$need_build" = 1 ]; then
		run_compose build $BUILD_SERVICES || die "image build failed"
		ok "images built"
	else
		ok "images already present (use --build to rebuild)"
	fi
}

compose_supports_wait() {
	docker compose up --help 2>&1 | grep -q -- '--wait'
}

wait_console() {
	step "等待服务就绪"
	if [ "$DRY_RUN" = 1 ]; then
		info "  would wait for $CONSOLE_URL/readyz"
		return 0
	fi
	deadline=$(( $(date +%s) + TIMEOUT ))
	while [ "$(date +%s)" -lt "$deadline" ]; do
		if curl -fsS --max-time 2 "$CONSOLE_URL/readyz" >/dev/null 2>&1; then
			ok "console is ready: $CONSOLE_URL"
			return 0
		fi
		sleep 1
	done
	fail_with_logs "console did not become ready within ${TIMEOUT}s"
}

fail_with_logs() {
	warn "$1"
	printf '\nLast containers:\n' >&2
	compose ps >&2 2>/dev/null || true
	printf '\nRecent logs:\n' >&2
	compose logs --tail=80 levier console >&2 2>/dev/null || true
	printf '\nRetry:\n  ./start.sh --verbose\n' >&2
	exit 1
}

start_demo() {
	step "初始化示例 App"
	credentials="$ROOT_DIR/data/agent/credentials.json"
	if [ -f "$credentials" ]; then
		ok "agent credentials already exist"
	else
		if ! ensure_levier; then
			die "--demo requires levier or Go to build it"
		fi
		admin_token=$(get_env LEVIER_ADMIN_TOKEN 2>/dev/null || true)
		[ -n "$admin_token" ] || die "LEVIER_ADMIN_TOKEN is missing from $ENV_FILE"
		if [ "$DRY_RUN" = 1 ]; then
			info "  would register ${LEVIER_APP_NAME:-counter-agent} and write $credentials"
		else
			LEVIER_ADMIN_TOKEN="$admin_token" "$LEVIER_BIN" app init \
				--name "${LEVIER_APP_NAME:-counter-agent}" \
				--server "$LEVIER_URL" \
				--credentials-out "$(native_path "$credentials")" \
				--rotate --yes >/dev/null
			ok "agent credentials created"
		fi
	fi
	run_compose up -d agent || die "failed to start the agent container"
	ok "agent container started"
}

ensure_levier() {
	if [ -n "$LEVIER_BIN" ] && [ -x "$LEVIER_BIN" ]; then
		return 0
	fi
	case "$(uname -s 2>/dev/null || echo unknown)" in
		MINGW*|MSYS*|CYGWIN*) candidate="$ROOT_DIR/bin/levier.exe" ;;
		*) candidate="$ROOT_DIR/bin/levier" ;;
	esac
	if [ -x "$candidate" ]; then
		LEVIER_BIN=$candidate
		return 0
	fi
	if command -v levier >/dev/null 2>&1; then
		LEVIER_BIN=$(command -v levier)
		return 0
	fi
	if command -v go >/dev/null 2>&1; then
		if [ "$DRY_RUN" = 1 ]; then
			info "  would build $candidate"
			LEVIER_BIN=$candidate
			return 0
		fi
		mkdir -p "$ROOT_DIR/bin"
		if ! go build -o "$candidate" ./cmd/levier; then
			return 1
		fi
		LEVIER_BIN=$candidate
		ok "built $candidate"
		return 0
	fi
	return 1
}

runner_running() {
	[ -f "$RUNNER_PID_FILE" ] || return 1
	pid=$(cat "$RUNNER_PID_FILE" 2>/dev/null || true)
	[ -n "$pid" ] && kill -0 "$pid" 2>/dev/null
}

stop_runner() {
	if ! runner_running; then
		rm -f "$RUNNER_PID_FILE" 2>/dev/null || true
		return 0
	fi
	pid=$(cat "$RUNNER_PID_FILE")
	step "停止 host runner (pid $pid)"
	if [ "$DRY_RUN" = 1 ]; then
		info "  would stop pid $pid"
		return 0
	fi
	kill "$pid" 2>/dev/null || true
	i=0
	while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 10 ]; do
		sleep 1
		i=$((i + 1))
	done
	if kill -0 "$pid" 2>/dev/null; then
		kill -9 "$pid" 2>/dev/null || true
	fi
	rm -f "$RUNNER_PID_FILE"
	ok "host runner stopped"
}

start_runner() {
	step "启动 host runner"
	if ! ensure_levier; then
		die "--mode host requires levier or Go to build it"
	fi
	case "$RUNNER_CONFIG" in
		/*) config=$RUNNER_CONFIG ;;
		*) config="$ROOT_DIR/$RUNNER_CONFIG" ;;
	esac
	[ -f "$config" ] || die "runner config not found: $config (create runner.yaml with approved specs first)"
	if runner_running; then
		ok "host runner already running (pid $(cat "$RUNNER_PID_FILE"))"
		return 0
	fi
	token=$(get_env LEVIER_RUNNER_TOKEN 2>/dev/null || true)
	[ -n "$token" ] || die "LEVIER_RUNNER_TOKEN is missing from $ENV_FILE"
	if [ "$DRY_RUN" = 1 ]; then
		info "  would start host runner with $config"
		return 0
	fi
	mkdir -p "$ROOT_DIR/data/run" "$ROOT_DIR/data/logs"
	printf '%s\n' "$token" >"$RUNNER_TOKEN_FILE"
	chmod 600 "$RUNNER_TOKEN_FILE" 2>/dev/null || true
	if command -v nohup >/dev/null 2>&1; then
		nohup "$LEVIER_BIN" runner \
			--config "$(native_path "$config")" \
			--server "$LEVIER_URL" \
			--token-file "$(native_path "$RUNNER_TOKEN_FILE")" \
			--log-file "$(native_path "$RUNNER_LOG")" \
			>>"$ROOT_DIR/data/logs/runner.out.log" 2>&1 &
	else
		"$LEVIER_BIN" runner \
			--config "$(native_path "$config")" \
			--server "$LEVIER_URL" \
			--token-file "$(native_path "$RUNNER_TOKEN_FILE")" \
			--log-file "$(native_path "$RUNNER_LOG")" \
			>>"$ROOT_DIR/data/logs/runner.out.log" 2>&1 &
	fi
	pid=$!
	printf '%s\n' "$pid" >"$RUNNER_PID_FILE"
	sleep 1
	if ! kill -0 "$pid" 2>/dev/null; then
		tail -n 40 "$ROOT_DIR/data/logs/runner.out.log" >&2 2>/dev/null || true
		die "host runner exited during startup"
	fi
	ok "host runner started (pid $pid)"
}

open_console() {
	[ "$OPEN" = 1 ] || return 0
	if [ "$DRY_RUN" = 1 ]; then
		info "  would open $CONSOLE_URL"
		return 0
	fi
	case "$(uname -s 2>/dev/null || echo unknown)" in
		Darwin*) open "$CONSOLE_URL" >/dev/null 2>&1 || true ;;
		Linux*) command -v xdg-open >/dev/null 2>&1 && xdg-open "$CONSOLE_URL" >/dev/null 2>&1 || true ;;
		MINGW*|MSYS*|CYGWIN*)
			if command -v powershell.exe >/dev/null 2>&1; then
				powershell.exe -NoProfile -Command "Start-Process '$CONSOLE_URL'" >/dev/null 2>&1 || true
			elif command -v cmd.exe >/dev/null 2>&1; then
				cmd.exe /c start "" "$CONSOLE_URL" >/dev/null 2>&1 || true
			fi
			;;
		*) info "open $CONSOLE_URL in a browser" ;;
	esac
}

print_next_steps() {
	printf '\n%sLevier is ready.%s\n' "$C_OK" "$C_RESET"
	printf '  Console:   %s\n' "$CONSOLE_URL"
	printf '  Admin API: %s (loopback only)\n' "$LEVIER_URL"
	printf '\nNext:\n'
	printf '  levier model connect --url https://api.deepseek.com --key sk-... --model deepseek-chat\n'
	printf '  levier init\n'
	printf '  levier run "Add 2, then add 3, then read the counter." --with-app\n'
	printf '\nUseful:\n'
	printf '  ./start.sh status\n'
	printf '  ./start.sh logs -f\n'
	printf '  ./start.sh down\n'
}

up() {
	check_docker
	command -v curl >/dev/null 2>&1 || die "curl is required"
	check_ports
	ensure_env
	build_images

	step "启动服务"
	select_services
	if compose_supports_wait; then
		# shellcheck disable=SC2086
		if ! run_compose up -d --wait --wait-timeout "$TIMEOUT" $SERVICES; then
			fail_with_logs "docker compose up failed"
		fi
	else
		# shellcheck disable=SC2086
		if ! run_compose up -d $SERVICES; then
			fail_with_logs "docker compose up failed"
		fi
	fi
	ok "services started"

	wait_console
	if [ "$DEMO" = 1 ]; then
		start_demo
	fi
	if [ "$MODE" = host ]; then
		start_runner
	fi
	open_console
	print_next_steps
}

down() {
	check_docker
	[ -f "$ENV_FILE" ] || die "missing $ENV_FILE; run ./start.sh first"
	stop_runner
	if [ "$VOLUMES" = 1 ] && [ "$ASSUME_YES" = 0 ]; then
		printf 'This removes pgdata, session state and MCP sockets. Type "reset" to continue: '
		read -r answer
		[ "$answer" = reset ] || die "aborted"
	fi
	step "停止服务"
	if [ "$VOLUMES" = 1 ]; then
		run_compose down --remove-orphans --volumes || die "docker compose down failed"
	else
		run_compose down --remove-orphans || die "docker compose down failed"
	fi
	ok "services stopped"
}

status() {
	check_docker
	[ -f "$ENV_FILE" ] || die "missing $ENV_FILE; run ./start.sh first"
	step "服务状态"
	if [ "$DRY_RUN" = 1 ]; then
		info "  would show compose status"
	else
		compose ps
	fi
	step "就绪检查"
	if [ "$DRY_RUN" = 1 ]; then
		info "  would check $CONSOLE_URL/readyz"
	elif curl -fsS --max-time 3 "$CONSOLE_URL/readyz" >/dev/null 2>&1; then
		ok "console ready: $CONSOLE_URL"
	else
		warn "console is not ready: $CONSOLE_URL"
	fi
	if runner_running; then
		ok "host runner running (pid $(cat "$RUNNER_PID_FILE"))"
	else
		info "host runner not running"
	fi
}

logs() {
	check_docker
	[ -f "$ENV_FILE" ] || die "missing $ENV_FILE; run ./start.sh first"
	# LOG_ARGS contains simple service names.
	if [ "$FOLLOW" = 1 ]; then
		# shellcheck disable=SC2086
		run_compose logs --tail=200 --follow $LOG_ARGS
	else
		# shellcheck disable=SC2086
		run_compose logs --tail=200 $LOG_ARGS
	fi
}

main() {
	case "$COMMAND" in
		help) usage ;;
		up) up ;;
		down) down ;;
		reset) VOLUMES=1; down ;;
		status) status ;;
		logs) logs ;;
		*) die "unknown command: $COMMAND" ;;
	esac
}

main
