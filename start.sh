#!/bin/sh
# Levier — thin source-checkout wrapper around the Levier CLI.
#
# Only locates/builds the local `levier` binary, translates the legacy
# start-script arguments (see docs/specs/CLI_PARADIGM.md §10 CLI-WRAP-004), and
# forwards stdio/exit code. All defaults, validation, confirmation and business
# behavior live in the `levier` CLI itself.
#
# Copyright 2026 The Levier Authors.
set -eu
umask 077

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)

usage() {
	cat <<'EOF'
Levier start (thin source-checkout wrapper)

Usage:
  ./start.sh [up|down|status|ps|logs|reset] [options]

Commands:
  up          Start the stack (default); forwards to `levier up`
  down        Stop the stack; forwards to `levier down`
  status      Show control-plane status; forwards to `levier status`
  ps          Show compose service status; forwards to `levier ps`
  logs [svc]  Show logs; forwards to `levier logs`
  reset       Remove volumes; forwards to `levier down --volumes` (confirmation handled by levier)
  help        Show this help

Options (only translated; no wrapper defaults):
  --dry-run, --no-open, --build, --no-build, --mode M, --runner-config P,
  --demo, --all, --profile P, --env-file P, --timeout D (up only),
  --allow-weak-secrets, --volumes (down/reset), --yes/-y (down/reset),
  --follow/-f (logs), --verbose/-v, --file P

See `levier help` and `levier up --help` for CLI options.
EOF
}

die_usage() {
	printf 'start: %s\n\n' "$*" >&2
	usage >&2
	exit 2
}

require_value() {
	# require_value FLAG VALUE
	[ -n "$2" ] || die_usage "$1 requires a non-empty value"
}

COMMAND=""
DRY_RUN=0 NO_OPEN=0 BUILD=0 NO_BUILD=0 DEMO=0 ALL=0 ALLOW_WEAK=0
VOLUMES=0 YES=0 FOLLOW=0 VERBOSE=0
MODE="" RUNNER_CONFIG="" PROFILE_NAMES="" ENV_FILE="" TIMEOUT=""
FILE=""
LOG_SERVICES=""

BOOL_VALUE=0
parse_bool_value() {
	case "$1" in
		[Tt][Rr][Uu][Ee]) BOOL_VALUE=1 ;;
		[Ff][Aa][Ll][Ss][Ee]) BOOL_VALUE=0 ;;
		*) die_usage "invalid boolean value: $1 (use true or false)" ;;
	esac
}

add_log_service() {
	if [ -z "$LOG_SERVICES" ]; then
		LOG_SERVICES=$1
	else
		LOG_SERVICES="${LOG_SERVICES}
$1"
	fi
}

while [ $# -gt 0 ]; do
	case "$1" in
		up|down|status|ps|logs|reset|help)
			if [ -z "$COMMAND" ]; then
				COMMAND=$1
			elif [ "$COMMAND" = logs ]; then
				add_log_service "$1"
			else
				die_usage "unexpected argument: $1"
			fi
			shift
			;;
		-h|--help) COMMAND=help; shift ;;
		--dry-run) DRY_RUN=1; shift ;;
		--dry-run=*) parse_bool_value "${1#*=}"; DRY_RUN=$BOOL_VALUE; shift ;;
		--no-open) NO_OPEN=1; shift ;;
		--no-open=*) parse_bool_value "${1#*=}"; NO_OPEN=$BOOL_VALUE; shift ;;
		--build) BUILD=1; shift ;;
		--build=*) parse_bool_value "${1#*=}"; BUILD=$BOOL_VALUE; shift ;;
		--no-build) NO_BUILD=1; shift ;;
		--no-build=*) parse_bool_value "${1#*=}"; NO_BUILD=$BOOL_VALUE; shift ;;
		--demo) DEMO=1; shift ;;
		--demo=*) parse_bool_value "${1#*=}"; DEMO=$BOOL_VALUE; shift ;;
		--all) ALL=1; shift ;;
		--all=*) parse_bool_value "${1#*=}"; ALL=$BOOL_VALUE; shift ;;
		--allow-weak-secrets) ALLOW_WEAK=1; shift ;;
		--allow-weak-secrets=*) parse_bool_value "${1#*=}"; ALLOW_WEAK=$BOOL_VALUE; shift ;;
		--volumes) VOLUMES=1; shift ;;
		--volumes=*) parse_bool_value "${1#*=}"; VOLUMES=$BOOL_VALUE; shift ;;
		--yes|-y) YES=1; shift ;;
		--yes=*|-y=*) parse_bool_value "${1#*=}"; YES=$BOOL_VALUE; shift ;;
		--follow|-f) FOLLOW=1; shift ;;
		--follow=*|-f=*) parse_bool_value "${1#*=}"; FOLLOW=$BOOL_VALUE; shift ;;
		--verbose|-v) VERBOSE=1; shift ;;
		--verbose=*|-v=*) parse_bool_value "${1#*=}"; VERBOSE=$BOOL_VALUE; shift ;;
		--mode)
			[ $# -ge 2 ] || die_usage "--mode requires a value"
			require_value "--mode" "$2"
			MODE=$2
			shift 2
			;;
		--mode=*)
			MODE=${1#*=}
			require_value "--mode" "$MODE"
			shift
			;;
		--runner-config)
			[ $# -ge 2 ] || die_usage "--runner-config requires a value"
			require_value "--runner-config" "$2"
			RUNNER_CONFIG=$2
			shift 2
			;;
		--runner-config=*)
			RUNNER_CONFIG=${1#*=}
			require_value "--runner-config" "$RUNNER_CONFIG"
			shift
			;;
		--profile)
			[ $# -ge 2 ] || die_usage "--profile requires a value"
			require_value "--profile" "$2"
			PROFILE_NAMES="${PROFILE_NAMES}${PROFILE_NAMES:+,}$2"
			shift 2
			;;
		--profile=*)
			profile_value=${1#*=}
			require_value "--profile" "$profile_value"
			PROFILE_NAMES="${PROFILE_NAMES}${PROFILE_NAMES:+,}${profile_value}"
			shift
			;;
		--env-file)
			[ $# -ge 2 ] || die_usage "--env-file requires a value"
			require_value "--env-file" "$2"
			ENV_FILE=$2
			shift 2
			;;
		--env-file=*)
			ENV_FILE=${1#*=}
			require_value "--env-file" "$ENV_FILE"
			shift
			;;
		--timeout)
			[ $# -ge 2 ] || die_usage "--timeout requires a value"
			require_value "--timeout" "$2"
			TIMEOUT=$2
			shift 2
			;;
		--timeout=*)
			TIMEOUT=${1#*=}
			require_value "--timeout" "$TIMEOUT"
			shift
			;;
		--file)
			[ $# -ge 2 ] || die_usage "--file requires a value"
			require_value "--file" "$2"
			FILE=$2
			shift 2
			;;
		--file=*)
			FILE=${1#*=}
			require_value "--file" "$FILE"
			shift
			;;
		--)
			shift
			while [ $# -gt 0 ]; do
				if [ "$COMMAND" = logs ]; then
					add_log_service "$1"
				else
					die_usage "unexpected argument after --: $1"
				fi
				shift
			done
			;;
		-*) die_usage "unknown option: $1" ;;
		*)
			if [ "$COMMAND" = logs ]; then
				add_log_service "$1"
				shift
			else
				die_usage "unexpected argument: $1"
			fi
			;;
	esac
done

[ -n "$COMMAND" ] || COMMAND=up
[ "$COMMAND" = help ] && { usage; exit 0; }

if [ "$COMMAND" != up ]; then
	[ "$NO_OPEN" = 0 ] || die_usage "--no-open is only valid for up"
	[ "$BUILD" = 0 ] || die_usage "--build is only valid for up"
	[ "$NO_BUILD" = 0 ] || die_usage "--no-build is only valid for up"
	[ -z "$MODE" ] || die_usage "--mode is only valid for up"
	[ -z "$RUNNER_CONFIG" ] || die_usage "--runner-config is only valid for up"
	[ "$DEMO" = 0 ] || die_usage "--demo is only valid for up"
	[ "$ALL" = 0 ] || die_usage "--all is only valid for up"
	[ -z "$PROFILE_NAMES" ] || die_usage "--profile is only valid for up"
	[ -z "$TIMEOUT" ] || die_usage "--timeout is only valid for up"
	[ "$ALLOW_WEAK" = 0 ] || die_usage "--allow-weak-secrets is only valid for up"
fi
case "$COMMAND" in
	down|reset)
		;;
	*)
		[ "$VOLUMES" = 0 ] || die_usage "--volumes is only valid for down/reset"
		[ "$YES" = 0 ] || die_usage "--yes is only valid for down/reset"
		;;
esac
if [ "$COMMAND" != logs ]; then
	[ "$FOLLOW" = 0 ] || die_usage "--follow is only valid for logs"
	[ -z "$LOG_SERVICES" ] || die_usage "log service names require the logs command"
fi
if [ "$COMMAND" = status ] && [ "$DRY_RUN" = 1 ]; then
	die_usage "--dry-run is not supported by status"
fi
if [ "$COMMAND" = status ] && [ -n "$FILE$ENV_FILE" ]; then
	die_usage "--file/--env-file are not valid for status"
fi

if [ -n "$TIMEOUT" ]; then
	case "$TIMEOUT" in
		*[!0-9]*) ;;
		*) TIMEOUT="${TIMEOUT}s" ;;
	esac
fi

# reset is exactly `down --volumes`; keep all down options translated.
if [ "$COMMAND" = reset ]; then
	COMMAND=down
	VOLUMES=1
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
			# A dry-run must not mutate the checkout by creating bin/levier;
			# use `go run` so the plan is produced without a build artifact.
			LEVIER_BIN=""
			return 0
		fi
		mkdir -p "$ROOT_DIR/bin"
		if ! (cd "$ROOT_DIR" && go build -o "$candidate" ./cmd/levier); then
			printf 'start: failed to build %s\n' "$candidate" >&2
			exit 1
		fi
		LEVIER_BIN=$candidate
		return 0
	fi
	if command -v levier >/dev/null 2>&1; then
		LEVIER_BIN=$(command -v levier)
		return 0
	fi
	printf 'start: levier CLI not found; install levier or install Go to build ./cmd/levier\n' >&2
	exit 1
}

is_secret_flag() {
	lower=$(printf '%s' "$1" | tr 'A-Z' 'a-z')
	case "$lower" in
		-*) ;;
		*) return 1 ;;
	esac
	lower_name=${lower%%=*}
	[ "$lower_name" != "--allow-weak-secrets" ] || return 1
	case "$lower" in
		*token*|*key*|*secret*|*password*|*credentials*)
			return 0
			;;
		*)
			return 1
			;;
	esac
}

print_quoted_arg() {
	escaped=$(printf '%s' "$1" | sed "s/'/'\\\\''/g")
	printf " '%s'" "$escaped" >&2
}

print_verbose_command() {
	printf '+ levier' >&2
	skip_value=0
	for arg in "$@"; do
		if [ "$skip_value" = 1 ]; then
			printf " '***'" >&2
			skip_value=0
			continue
		fi
		if is_secret_flag "$arg"; then
			case "$arg" in
				*=*)
					name=${arg%%=*}
					printf ' %s=***' "$name" >&2
					continue
					;;
			esac
			printf ' %s' "$arg" >&2
			skip_value=1
			continue
		fi
		print_quoted_arg "$arg"
	done
	printf '\n' >&2
}

invoke_levier() {
	if [ "$VERBOSE" = 1 ]; then
		print_verbose_command "$@"
	fi
	if [ -n "$LEVIER_BIN" ]; then
		exec "$LEVIER_BIN" "$@"
	fi
	( cd "$ROOT_DIR" && exec go run ./cmd/levier "$@" )
}

set -- "$COMMAND"
case "$COMMAND" in
	up)
		[ -z "$FILE" ] || set -- "$@" --file "$FILE"
		[ -z "$ENV_FILE" ] || set -- "$@" --env-file "$ENV_FILE"
		[ -z "$PROFILE_NAMES" ] || set -- "$@" --profile "$PROFILE_NAMES"
		[ -z "$MODE" ] || set -- "$@" --mode "$MODE"
		[ -z "$RUNNER_CONFIG" ] || set -- "$@" --runner-config "$RUNNER_CONFIG"
		[ -z "$TIMEOUT" ] || set -- "$@" --timeout "$TIMEOUT"
		[ "$DRY_RUN" = 0 ] || set -- "$@" --dry-run
		[ "$NO_OPEN" = 0 ] || set -- "$@" --no-open
		[ "$BUILD" = 0 ] || set -- "$@" --build
		[ "$NO_BUILD" = 0 ] || set -- "$@" --no-build
		[ "$DEMO" = 0 ] || set -- "$@" --demo
		[ "$ALL" = 0 ] || set -- "$@" --all
		[ "$ALLOW_WEAK" = 0 ] || set -- "$@" --allow-weak-secrets
		;;
	down)
		[ -z "$FILE" ] || set -- "$@" --file "$FILE"
		[ -z "$ENV_FILE" ] || set -- "$@" --env-file "$ENV_FILE"
		[ "$DRY_RUN" = 0 ] || set -- "$@" --dry-run
		[ "$VOLUMES" = 0 ] || set -- "$@" --volumes
		[ "$YES" = 0 ] || set -- "$@" --yes
		;;
	ps)
		[ -z "$FILE" ] || set -- "$@" --file "$FILE"
		[ -z "$ENV_FILE" ] || set -- "$@" --env-file "$ENV_FILE"
		[ "$DRY_RUN" = 0 ] || set -- "$@" --dry-run
		;;
	logs)
		[ -z "$FILE" ] || set -- "$@" --file "$FILE"
		[ -z "$ENV_FILE" ] || set -- "$@" --env-file "$ENV_FILE"
		[ "$DRY_RUN" = 0 ] || set -- "$@" --dry-run
		[ "$FOLLOW" = 0 ] || set -- "$@" --follow
		if [ -n "$LOG_SERVICES" ]; then
			set -- "$@" --
			set -f
			old_ifs=$IFS
			IFS='
'
			for service in $LOG_SERVICES; do
				[ -n "$service" ] && set -- "$@" "$service"
			done
			IFS=$old_ifs
			set +f
		fi
		;;
	status)
		;;
esac

resolve_levier
invoke_levier "$@"
