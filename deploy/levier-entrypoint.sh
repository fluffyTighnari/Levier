#!/bin/sh
# Levier — container entrypoint; migrate then serve.
set -eu

CONFIG="${LEVIER_CONFIG:-${MIDDLEWARE_CONFIG:-/app/levier.example.yaml}}"

# Local Compose generates a random LEVIER_RUNTIME_TOKEN. The checked-in
# example config still contains the development placeholder, so synthesize a
# daemon-token file from the same value the runtimes receive. An explicit
# daemon_tokens_file always wins.
if [ -z "${LEVIER_GRPC_DAEMON_TOKENS_FILE:-}" ]; then
  RUNTIME_TOKEN="${LEVIER_RUNTIME_TOKEN:-${LEVIER_RUNTIME_CONTAINER_TOKEN:-}}"
  if [ -n "$RUNTIME_TOKEN" ]; then
    umask 077
    printf '{"*":"%s"}\n' "$RUNTIME_TOKEN" > /tmp/levier_daemon_tokens.json
    export LEVIER_GRPC_DAEMON_TOKENS_FILE=/tmp/levier_daemon_tokens.json
  fi
fi

/app/levier migrate up -config "$CONFIG"

exec /app/levier serve -config "$CONFIG"
