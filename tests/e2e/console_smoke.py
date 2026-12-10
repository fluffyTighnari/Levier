#!/usr/bin/env python3
"""Levier console smoke test.

Requires a running `levier console` and a ready control plane behind it.

    LEVIER_CONSOLE_URL=http://127.0.0.1:3000 \
        python tests/e2e/console_smoke.py

Set LEVIER_ADMIN_TOKEN to additionally assert that the admin credential never
appears in the index or the built JavaScript bundle.
"""

from __future__ import annotations

import json
import os
import re
import sys
import urllib.error
import urllib.request

BASE = os.environ.get("LEVIER_CONSOLE_URL", "http://127.0.0.1:3000").rstrip("/")
TOKEN = os.environ.get("LEVIER_ADMIN_TOKEN", "")


def request(path: str, method: str = "GET", headers: dict[str, str] | None = None, data: bytes | None = None):
    req = urllib.request.Request(BASE + path, method=method, data=data, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=15) as response:
            return response.status, response.headers, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.headers, error.read()


def ok(name: str, condition: bool, detail: str = "") -> None:
    if not condition:
        print(f"fail {name}: {detail}")
        sys.exit(1)
    print(f"ok   {name}")


status, headers, index_body = request("/")
ok("GET /", status == 200 and b'id="root"' in index_body, f"status {status}: {index_body[:160]!r}")
ok("index content-type", "text/html" in headers.get("Content-Type", ""), headers.get("Content-Type", ""))
ok("index CSP", "Content-Security-Policy" in headers, "missing CSP")
ok("index not framed", headers.get("X-Frame-Options") == "DENY", headers.get("X-Frame-Options", ""))

html = index_body.decode("utf-8", "replace")
asset_match = re.search(r'<script[^>]+src="([^"]+)"', html)
ok("index references JS", asset_match is not None, html[:240])

asset_path = asset_match.group(1)
asset_status, asset_headers, asset_body = request(asset_path)
ok(f"GET {asset_path}", asset_status == 200 and b"createRoot" in asset_body, f"status {asset_status}")
ok("asset caching", "immutable" in asset_headers.get("Cache-Control", ""), asset_headers.get("Cache-Control", ""))

for path in (
    "/healthz",
    "/readyz",
    "/status",
    "/admin/apps",
    "/admin/app-bindings",
    "/admin/daemons",
    "/admin/runners",
    "/admin/managed-processes",
    "/admin/mcp",
    "/admin/runs",
    "/admin/logs?limit=10",
):
    status, _, body = request(path)
    ok(f"GET {path}", status == 200, f"status {status}: {body[:200]!r}")

runs_status, _, runs_body = request("/admin/runs")
if runs_status == 200:
    runs = json.loads(runs_body).get("runs", [])
    if runs:
        run_id = runs[0]["run_id"]
        timeline_status, _, timeline_body = request(f"/admin/runs/{run_id}/timeline?limit=50")
        ok(f"GET /admin/runs/{run_id}/timeline", timeline_status == 200,
           f"status {timeline_status}: {timeline_body[:200]!r}")
        if TOKEN:
            ok("timeline has no admin token", TOKEN.encode() not in timeline_body,
               "admin token leaked into timeline")
    else:
        print("skip timeline check (no runs)")

if TOKEN:
    needle = TOKEN.encode()
    ok("index has no admin token", needle not in index_body, "admin token leaked into index")
    ok("bundle has no admin token", needle not in asset_body, "admin token leaked into JS bundle")
else:
    print("skip admin token leak check (LEVIER_ADMIN_TOKEN is empty)")

probe_status, _, probe_body = request(
    "/admin/probes",
    method="POST",
    headers={"Content-Type": "application/json"},
    data=b'{"app_id":"missing"}',
)
ok(
    "POST /admin/probes",
    probe_status == 200 and b'"checks"' in probe_body,
    f"status {probe_status}: {probe_body[:200]!r}",
)

status, _, body = request(
    "/admin/apps",
    method="POST",
    headers={"Origin": "http://evil.example", "Content-Type": "application/json"},
    data=b"{}",
)
ok("cross-site POST rejected", status == 403, f"status {status}: {body[:200]!r}")

print("console smoke: ok")
