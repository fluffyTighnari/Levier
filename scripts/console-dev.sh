#!/bin/sh
# Levier — console development launcher.
#
# Checks the host dependencies, verifies the control plane is ready, then starts
# the console proxy and the Vite dev server together. The browser talks to Vite
# on 5173; Vite forwards API paths to `levier console` on 3000, which injects the
# admin credential. This keeps the development flow on the same trust boundary as
# production.
#
# Usage:
#   LEVIER_ADMIN_TOKEN=... sh scripts/console-dev.sh
#
# Optional:
#   LEVIER_SERVER=http://127.0.0.1:8080
#   LEVIER_CONSOLE_LISTEN=127.0.0.1:3000

set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
CONSOLE_DIR="$ROOT_DIR/console"
SERVER=${LEVIER_SERVER:-http://127.0.0.1:8080}
LISTEN=${LEVIER_CONSOLE_LISTEN:-127.0.0.1:3000}
ADMIN_TOKEN=${LEVIER_ADMIN_TOKEN:-}
if [ -z "${NPM:-}" ]; then
	NPM=npm
	case "$(uname -s 2>/dev/null || true)" in
		MINGW* | MSYS* | CYGWIN*) NPM=npm.cmd ;;
	esac
fi

need() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "console-dev: missing dependency: $1" >&2
		exit 2
	fi
}

need go
need node
need curl
if ! "$NPM" --version >/dev/null 2>&1; then
	echo "console-dev: missing dependency: npm" >&2
	exit 2
fi

if [ -z "$ADMIN_TOKEN" ]; then
	echo "console-dev: LEVIER_ADMIN_TOKEN is required" >&2
	exit 2
fi
if [ ! -d "$CONSOLE_DIR/node_modules" ]; then
	echo "console-dev: installing console dependencies..."
	(cd "$CONSOLE_DIR" && "$NPM" install --no-audit --no-fund)
fi
if ! curl -fsS "$SERVER/readyz" >/dev/null 2>&1; then
	echo "console-dev: control plane is not ready at $SERVER" >&2
	echo "console-dev: start it first with: levier up" >&2
	exit 1
fi

pids=""
cleanup() {
	for pid in $pids; do
		kill "$pid" 2>/dev/null || true
	done
}
trap cleanup INT TERM EXIT

echo "console-dev: starting console proxy on $LISTEN (upstream $SERVER)"
(cd "$ROOT_DIR" && go run ./cmd/levier console \
	--listen "$LISTEN" \
	--upstream "$SERVER" \
	--allow-origin "http://127.0.0.1:5173,http://localhost:5173") &
pids="$pids $!"

echo "console-dev: starting Vite on http://127.0.0.1:5173"
(cd "$CONSOLE_DIR" && "$NPM" run dev) &
pids="$pids $!"

wait
