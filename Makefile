# Levier — build, test, and lint entry points.
# Copyright 2026 The Levier Authors.

SHELL := /bin/sh
GO ?= go
NPM ?= $(if $(filter Windows_NT,$(OS)),npm.cmd,npm)
PYTHON ?= $(if $(wildcard execution/react_runtime/.venv/bin/python),execution/react_runtime/.venv/bin/python,$(if $(wildcard execution/react_runtime/.venv/Scripts/python.exe),execution/react_runtime/.venv/Scripts/python.exe,$(if $(filter Windows_NT,$(OS)),python,python3)))
MCP_PYTHON ?= $(if $(wildcard execution/mcp_runtime/.venv/bin/python),execution/mcp_runtime/.venv/bin/python,$(if $(wildcard execution/mcp_runtime/.venv/Scripts/python.exe),execution/mcp_runtime/.venv/Scripts/python.exe,$(if $(filter Windows_NT,$(OS)),python,python3)))
PYTHONPATH_SEP ?= $(if $(filter Windows_NT,$(OS)),;,:)
CONTRACT_PYTHONPATH := execution/agent_core/src$(PYTHONPATH_SEP)execution/runtime_sdk/src$(PYTHONPATH_SEP)execution/react_runtime/src
BUF ?= $(shell command -v buf 2>/dev/null || printf '%s\n' "$(HOME)/go/bin/buf")
PROTOC_BIN ?= $(HOME)/go/bin

# Optional local-only overrides (git-ignored).
-include .env.local
export
BIN_DIR := bin
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)
LEVIER_BIN := $(BIN_DIR)/levier$(EXE)
GO_FILES := $(shell git ls-files '*.go' --cached --others --exclude-standard 2>/dev/null | grep -v '^workflow_engine/' | grep -v '^vendor/' 2>/dev/null)
ifeq ($(strip $(GO_FILES)),)
GO_FILES := $(shell find . -name '*.go' -not -path './workflow_engine/*' -not -path './vendor/*')
endif
VERSION ?= v$(shell cat VERSION 2>/dev/null || echo 1.0.0)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -X github.com/fluffyTighnari/levier/internal/platform/version.Version=$(VERSION) \
	-X github.com/fluffyTighnari/levier/internal/platform/version.Commit=$(COMMIT) \
	-X github.com/fluffyTighnari/levier/internal/platform/version.Built=$(BUILD_TIME)

# The console is embedded only after `make console-build` has produced assets.
# A clean checkout still builds the binary with the placeholder page.
CONSOLE_DIST := internal/console/dist
CONSOLE_TAGS := $(if $(wildcard $(CONSOLE_DIST)/index.html),consoleembed,)

.PHONY: all build install wheels test test-postgres lint fmt fmt-check vet run clean dev-up dev-down migrate proto proto-check proto-lint contract-check react-runtime-test runtime-sdk-test langgraph-runtime-test mcp-runtime-test sdk-test assistant-sdk-reference assistant-sdk-reference-check image-runtime image-mcp-runtime counter-agent counter-agent-test crewai-agent-test http-smoke retrofit-e2e mcp-e2e global-e2e sandbox-e2e deps-check structure-check scripts-check size-report daemon-check agent-core-test demo demo-react fault-matrix fault-matrix-stub i3-multireplica secrets-check docker-up docker-down docker-smoke docker-logs docker-reset release-dist console-proxy-test console-install console-build console-test console-contract console-dev console-dev-stack console-smoke console-security cli-check functional-test ts-sdk-install ts-sdk-typecheck ts-sdk-test ts-sdk-conformance ts-sdk-build ts-sdk-check ts-sdk-boundary

PREFIX ?= $(HOME)/.local/bin

all: build

build:
	@mkdir -p $(BIN_DIR)
	$(GO) build $(if $(CONSOLE_TAGS),-tags $(CONSOLE_TAGS)) -trimpath -ldflags "$(LDFLAGS)" -o $(LEVIER_BIN) ./cmd/levier

console-proxy-test:
	$(GO) test ./internal/console/...

console-install:
	cd console && $(NPM) install --no-audit --no-fund

console-build:
	cd console && $(NPM) ci --no-audit --no-fund && $(NPM) run build

console-test:
	cd console && $(NPM) test

console-contract:
	cd console && $(NPM) run generate:api
	@git diff --exit-code -- console/src/api/generated.ts || { \
		echo "generated API types are stale; run make console-contract and commit the result" >&2; \
		exit 1; \
	}

console-smoke:
	LEVIER_CONSOLE_URL="$${LEVIER_CONSOLE_URL:-http://127.0.0.1:3521}" $(PYTHON) tests/e2e/console_smoke.py

console-security:
	LEVIER_CONSOLE_URL="$${LEVIER_CONSOLE_URL:-http://127.0.0.1:3521}" \
	LEVIER_ADMIN_URL="$${LEVIER_ADMIN_URL:-http://127.0.0.1:3520}" \
	LEVIER_ADMIN_TOKEN="$${LEVIER_ADMIN_TOKEN:-$$(sed -n 's/^LEVIER_ADMIN_TOKEN=//p' .env 2>/dev/null | tail -n1)}" \
	$(PYTHON) tests/e2e/console_security.py

# Offline CLI baseline gate (CLI-GATE-001/004/008/011 skeleton).
# Prefer a Python interpreter that can import the gate's offline dependencies
# (PyYAML + jsonschema); fall back to PYTHON for a clear import error otherwise.
PYTHON_WITH_CLI_DEPS := $(shell sh -c 'for candidate in "$(PYTHON)" python python3; do "$$candidate" -c "import yaml, jsonschema" >/dev/null 2>&1 && { printf "%s\n" "$$candidate"; exit 0; }; done')
CLI_PYTHON := $(if $(strip $(PYTHON_WITH_CLI_DEPS)),$(PYTHON_WITH_CLI_DEPS),$(PYTHON))
cli-check:
	$(CLI_PYTHON) scripts/gen_cli_registry.py --check
	$(CLI_PYTHON) scripts/cli_check.py
	$(CLI_PYTHON) scripts/sync_sdk_profile.py --check
	$(CLI_PYTHON) -m unittest tests.contract.cli.test_cli_baseline tests.contract.cli.test_wrappers -v
	$(GO) test ./internal/cli/... ./cmd/... ./internal/platform/config ./internal/runner
	$(GO) vet ./internal/cli/... ./cmd/...
	PYTHONPATH="execution/runtime_sdk/src" $(PYTHON) -m unittest execution.runtime_sdk.tests.test_cli execution.runtime_sdk.tests.test_config execution.runtime_sdk.tests.test_profile -v
	PYTHONPATH="execution/runtime_sdk/src$(PYTHONPATH_SEP)execution/langgraph_runtime/src" $(PYTHON) -m unittest execution.langgraph_runtime.tests.test_cli -v
	PYTHONPATH="execution/mcp_runtime/src" $(MCP_PYTHON) -m unittest execution.mcp_runtime.tests.test_cli -v
	PYTHONPATH="sdk/python/src" $(PYTHON) -m unittest sdk.python.tests.test_app sdk.python.tests.test_credentials -v

functional-test:
	LEVIER_BIN="$(if $(filter command line,$(origin LEVIER_BIN)),$(LEVIER_BIN),)" $(CLI_PYTHON) -m tests.functional.run -v

console-dev:
	cd console && $(NPM) run dev

console-dev-stack:
	sh scripts/console-dev.sh

install: build
	@mkdir -p "$(PREFIX)"
	@cp "$(LEVIER_BIN)" "$(PREFIX)/levier$(EXE)"
	@chmod 0755 "$(PREFIX)/levier$(EXE)" 2>/dev/null || true
	@printf 'installed: %s\n' "$(PREFIX)/levier$(EXE)"
	@case ":$$PATH:" in *":$(PREFIX):"*) ;; *) printf 'PATH hint:\n  export PATH="%s:$$PATH"\n' "$(PREFIX)" ;; esac

wheels:
	PYTHON="$(PYTHON)" sh scripts/build-wheels.sh

release-dist:
	VERSION="$(VERSION)" COMMIT="$(COMMIT)" BUILT="$(BUILD_TIME)" sh scripts/build-release.sh
	PYTHON="$(PYTHON)" sh scripts/build-wheels.sh

test:
	$(GO) test ./...

# Requires PostgreSQL and LEVIER_TEST_DATABASE_URL. The schema is isolated per
# test, so the database only needs to be reachable and empty of test schemas.
test-postgres:
	LEVIER_TEST_POSTGRES=1 $(GO) test ./...

lint: fmt-check vet secrets-check structure-check scripts-check assistant-sdk-reference-check cli-lint

cli-lint:
	$(CLI_PYTHON) scripts/gen_cli_registry.py --check
	$(CLI_PYTHON) scripts/cli_check.py
	$(CLI_PYTHON) scripts/sync_sdk_profile.py --check

fmt-check:
	@files="$$(gofmt -l $(GO_FILES))"; \
	if [ -n "$$files" ]; then \
		echo "gofmt required for:"; echo "$$files"; exit 1; \
	fi

vet:
	$(GO) vet ./...

fmt:
	gofmt -w $(GO_FILES)

run:
	$(GO) run ./cmd/levier serve

migrate:
	$(GO) run ./cmd/levier admin migrate up -config levier.example.yaml

clean:
	rm -rf $(BIN_DIR)

dev-up:
	docker compose up -d postgres

dev-down:
	docker compose down

proto:
	@command -v $(BUF) >/dev/null 2>&1 || { echo "buf is not installed"; exit 1; }
	@test -f sdk/typescript/node_modules/ts-proto/build/src/plugin.js || { echo "run: cd sdk/typescript && npm ci (needed for ts-proto)"; exit 1; }
	PATH="$(PROTOC_BIN):$$PATH" $(BUF) generate
	PATH="$(PROTOC_BIN):$$PATH" $(BUF) generate --template buf.gen.python.yaml --path proto/middleware/runtime/v1
	PATH="$(PROTOC_BIN):$$PATH" $(BUF) generate --template buf.gen.ts.yaml --path proto/middleware/runtime/v1

proto-check:
	@node sdk/typescript/scripts/check-proto.mjs
	@$(MAKE) proto
	@git diff --exit-code -- gen execution/runtime_sdk/src

proto-lint:
	$(BUF) lint
	$(BUF) build -o /dev/null
	$(BUF) breaking --against '.git#branch=main'

contract-check: proto-lint
	$(GO) test ./internal/contract/protocol -run TestContractGolden -v
	PYTHONPATH="$(CONTRACT_PYTHONPATH)" $(PYTHON) tests/contract/test_contract.py -v

react-runtime-test:
	PYTHONPATH="$(CONTRACT_PYTHONPATH)" $(PYTHON) -m unittest discover -s execution/react_runtime/tests -v

runtime-sdk-test:
	PYTHONPATH="execution/agent_core/src$(PYTHONPATH_SEP)execution/runtime_sdk/src" $(PYTHON) -m unittest discover -s execution/runtime_sdk/tests -v

assistant-sdk-reference:
	$(PYTHON) scripts/generate_runtime_sdk_reference.py

assistant-sdk-reference-check:
	$(PYTHON) scripts/generate_runtime_sdk_reference.py --check

langgraph-runtime-test:
	PYTHONPATH="execution/runtime_sdk/src$(PYTHONPATH_SEP)execution/langgraph_runtime/src" $(PYTHON) -m unittest discover -s execution/langgraph_runtime/tests -v

mcp-runtime-test:
	PYTHONPATH="execution/mcp_runtime/src" $(MCP_PYTHON) -m unittest discover -s execution/mcp_runtime/tests -v

sdk-test:
	PYTHONPATH="sdk/python/src$(PYTHONPATH_SEP)sdk/levier/src" $(PYTHON) -m unittest discover -s sdk/python/tests -v
	PYTHONPATH="sdk/levier/src$(PYTHONPATH_SEP)sdk/python/src$(PYTHONPATH_SEP)execution/runtime_sdk/src" $(PYTHON) -m unittest discover -s sdk/levier/tests -v

ts-sdk-install:
	cd sdk/typescript && $(NPM) ci --no-audit --no-fund

ts-sdk-typecheck:
	cd sdk/typescript && $(NPM) run typecheck

ts-sdk-test:
	cd sdk/typescript && $(NPM) test

ts-sdk-conformance:
	cd sdk/typescript && $(NPM) run conformance

ts-sdk-build:
	cd sdk/typescript && $(NPM) run build

ts-sdk-check:
	cd sdk/typescript && $(NPM) run check-generated && $(NPM) run check:proto

ts-sdk-boundary: ts-sdk-build
	node sdk/typescript/scripts/check-boundaries.mjs

image-runtime:
	docker build -f deploy/runtime.Dockerfile -t levier-runtime:1.0.0 .

image-mcp-runtime:
	docker build -f deploy/mcp-runtime.Dockerfile -t levier-mcp-runtime:1.0.0 .

counter-agent:
	PYTHONPATH="sdk/levier/src$(PYTHONPATH_SEP)sdk/python/src" $(PYTHON) examples/counter_agent/app.py

http-smoke:
	$(PYTHON) examples/http_client/client.py

retrofit-e2e:
	./tests/e2e/retrofit_e2e.sh

mcp-e2e:
	./tests/e2e/mcp_e2e.sh

global-e2e:
	sh tests/e2e/global_cli_e2e.sh

# Real Docker E2E matrix for sandbox containers (opt-in). Requires a Docker
# engine and a long-running image with /bin/sh:
#
#   LEVIER_DOCKER_E2E_IMAGE=levier-runtime:1.0.0 make sandbox-e2e
#
# LEVIER_DOCKER_TEST_HOST selects a non-default engine endpoint. Scenario 1's
# Hello → TaskAssign → terminal leg additionally needs a live stack
# (LEVIER_DOCKER_E2E_ADMIN_URL, LEVIER_DOCKER_E2E_RUN_ID); it is skipped
# otherwise. Scenarios 3–5 are control-plane-only and always run
# deterministically.
sandbox-e2e:
	LEVIER_DOCKER_E2E=1 $(GO) test ./internal/runtime/sandbox -run TestSandboxE2EMatrix -count=1 -v -timeout 10m
	LEVIER_DOCKER_E2E=1 $(GO) test ./internal/controlplane/control -run 'TestSandboxAcceptance|TestSandboxLiveHelloAndTerminal' -count=1 -v -timeout 10m

deps-check:
	./tests/checks/check_deps.sh

structure-check:
	bash tests/checks/check_structure.sh

scripts-check:
	@sh -n start.sh
	@for script in scripts/*.sh; do sh -n "$$script"; done

size-report:
	./tests/checks/size_report.sh

daemon-check:
	go run ./cmd/levier daemon check

agent-core-test:
	PYTHONPATH=execution/agent_core/src python3 -m unittest discover -s execution/agent_core/tests -v

demo:
	./tests/e2e/demo.sh echo

demo-react:
	./tests/e2e/demo.sh react

fault-matrix:
	python3 tests/e2e/fault_matrix.py

# Single-node fault matrix with a deterministic local model stub. It needs a
# reachable PostgreSQL database and psql, but no real model key.
#
#   LEVIER_DATABASE_URL=postgres://... make fault-matrix-stub
#
# If the control plane config does not listen on 127.0.0.1:3520, set
# LEVIER_CONFIG and LEVIER_URL as well.
fault-matrix-stub:
	sh tests/e2e/fault_matrix_stub.sh

i3-multireplica:
	python3 tests/e2e/i3_multireplica.py

secrets-check:
	python3 tests/checks/check_secrets.py

docker-up:
	docker compose up --build -d postgres levier console mcp-runtime react-runtime echo-runtime
	@mkdir -p data/agent
	@if [ ! -f data/agent/credentials.json ]; then \
		for i in $$(seq 1 100); do \
			curl -fsS http://127.0.0.1:3520/healthz >/dev/null 2>&1 && break; \
			sleep 0.2; \
		done; \
		LEVIER_ADMIN_TOKEN="$${LEVIER_ADMIN_TOKEN:-admin-change-me}" \
			$(GO) run ./cmd/levier app init \
			--name "$${LEVIER_APP_NAME:-counter-agent}" \
			--server http://127.0.0.1:3520 \
			--credentials-out data/agent/credentials.json \
			--rotate --yes; \
	fi
	docker compose up -d agent

docker-down:
	docker compose down

docker-smoke: docker-up
	docker compose --profile smoke run --rm smoke

docker-logs:
	docker compose logs -f

docker-reset:
	docker compose down -v

counter-agent-test:
	PYTHONPATH="sdk/levier/src$(PYTHONPATH_SEP)sdk/python/src" $(PYTHON) -m unittest discover -s examples/counter_agent/tests -p 'test_*.py' -v

crewai-agent-test:
	PYTHONPATH="execution/runtime_sdk/src$(PYTHONPATH_SEP)examples/crewai_agent" $(PYTHON) -m unittest discover -s examples/crewai_agent/tests -v
