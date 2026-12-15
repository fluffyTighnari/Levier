#!/usr/bin/env python3
"""Levier console security checks.

This is a read-only end-to-end check for the deployed console/control-plane
pair. It verifies the trust boundary, CSRF protection, secret redaction,
path traversal rejection, and local approval gates.

    LEVIER_CONSOLE_URL=http://127.0.0.1:3521 \
    LEVIER_ADMIN_URL=http://127.0.0.1:3520 \
    LEVIER_ADMIN_TOKEN=... \
        python tests/e2e/console_security.py

The script never creates or deletes resources. The unapproved revision check
only calls apply?restart=true for a revision already marked unapproved, so the
API must reject it before activation.
"""

from __future__ import annotations

import json
import os
import re
import socket
import sys
import urllib.error
import urllib.parse
import urllib.request

CONSOLE = os.environ.get("LEVIER_CONSOLE_URL", "http://127.0.0.1:3521").rstrip("/")
ADMIN = os.environ.get("LEVIER_ADMIN_URL", "http://127.0.0.1:3520").rstrip("/")
TOKEN = os.environ.get("LEVIER_ADMIN_TOKEN", "")

SUSPICIOUS_KEYS = {
    "api_key",
    "apikey",
    "api_key_hash",
    "secret_value",
    "token",
    "password",
    "authorization",
}
RAW_SECRET = re.compile(r"(?i)\bsk-[a-z0-9_-]{12,}\b")

failures: list[tuple[str, str, str]] = []
skips = 0
checks = 0


def request(
    base: str,
    path: str,
    method: str = "GET",
    headers: dict[str, str] | None = None,
    data: bytes | None = None,
    timeout: float = 10,
) -> tuple[int, dict[str, str], bytes]:
    req = urllib.request.Request(base + path, method=method, data=data, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as response:
            return response.status, dict(response.headers), response.read()
    except urllib.error.HTTPError as error:
        return error.code, dict(error.headers), error.read()
    except (urllib.error.URLError, TimeoutError, OSError) as error:
        return 0, {}, str(error).encode()


def check(name: str, condition: bool, detail: str = "", fix: str = "") -> None:
    global checks
    checks += 1
    if condition:
        print(f"ok   {name}")
        return
    print(f"fail {name}: {detail}")
    failures.append((name, detail, fix))


def skip(name: str, reason: str) -> None:
    global skips
    skips += 1
    print(f"skip {name} ({reason})")


def json_body(body: bytes):
    try:
        return json.loads(body)
    except (ValueError, UnicodeDecodeError):
        return None


def error_code(body: bytes) -> str:
    payload = json_body(body)
    if isinstance(payload, dict):
        error = payload.get("error")
        if isinstance(error, dict):
            return str(error.get("code", ""))
    return ""


def find_token_leaks(value, path: str = "$") -> list[str]:
    """Return suspicious key paths in a JSON value."""
    leaks: list[str] = []
    if isinstance(value, dict):
        for key, item in value.items():
            lowered = key.lower()
            if lowered in SUSPICIOUS_KEYS:
                if isinstance(item, str) and "${secret:" in item:
                    continue
                leaks.append(f"{path}.{key}")
            else:
                leaks.extend(find_token_leaks(item, f"{path}.{key}"))
    elif isinstance(value, list):
        for index, item in enumerate(value):
            leaks.extend(find_token_leaks(item, f"{path}[{index}]"))
    elif isinstance(value, str) and RAW_SECRET.search(value) and "${secret:" not in value:
        leaks.append(f"{path}=<raw secret>")
    return leaks


def is_loopback(host: str) -> bool:
    return host in {"127.0.0.1", "localhost", "::1"}


def lan_ip() -> str | None:
    try:
        infos = socket.getaddrinfo(socket.gethostname(), None, socket.AF_INET)
    except OSError:
        return None
    for info in infos:
        address = info[4][0]
        if not address.startswith("127."):
            return address
    return None


def main() -> int:
    print(f"console: {CONSOLE}")
    print(f"admin:   {ADMIN}")

    # Frontend and headers.
    status, headers, index = request(CONSOLE, "/")
    check("GET /", status == 200 and b'id="root"' in index, f"status {status}")
    check("index content-type", "text/html" in headers.get("Content-Type", ""), headers.get("Content-Type", ""))
    check("index CSP", "Content-Security-Policy" in headers, "missing Content-Security-Policy",
          "set a Content-Security-Policy in the console handler")
    check("index not framed", headers.get("X-Frame-Options") == "DENY", headers.get("X-Frame-Options", ""),
          "set X-Frame-Options: DENY")
    check("no wildcard CORS", headers.get("Access-Control-Allow-Origin") != "*",
          headers.get("Access-Control-Allow-Origin", ""),
          "do not allow Access-Control-Allow-Origin: *")

    asset_match = re.search(rb'<script[^>]+src="([^"]+)"', index)
    asset = b""
    if asset_match:
        asset_path = asset_match.group(1).decode("utf-8", "replace")
        asset_status, _, asset = request(CONSOLE, asset_path)
        check(f"GET {asset_path}", asset_status == 200 and b"createRoot" in asset, f"status {asset_status}")
    else:
        check("index references JS", False, "no script src found", "check the console build")

    if TOKEN:
        needle = TOKEN.encode()
        check("index has no admin token", needle not in index, "admin token leaked into index",
              "remove the token from the SPA bundle")
        check("bundle has no admin token", needle not in asset, "admin token leaked into JS bundle",
              "remove the token from the SPA bundle")
        for path in (
            "/meta",
            "/status",
            "/admin/apps",
            "/admin/logs?limit=50",
            "/admin/audit?limit=20",
            "/admin/model-providers",
            "/admin/mcp",
        ):
            status, _, body = request(CONSOLE, path)
            if status == 200:
                check(f"{path} has no admin token", needle not in body, "admin token leaked into response",
                      "redact the admin token from API responses")
    else:
        skip("admin token leak checks", "LEVIER_ADMIN_TOKEN is empty")

    # Admin API trust boundary.
    parsed_admin = urllib.parse.urlparse(ADMIN)
    admin_host = parsed_admin.hostname or ""
    admin_port = parsed_admin.port or (443 if parsed_admin.scheme == "https" else 80)
    check("admin URL is loopback", is_loopback(admin_host), admin_host,
          "bind the Admin API to 127.0.0.1 and use the console for LAN access")

    status, _, body = request(ADMIN, "/admin/apps")
    check("admin API rejects unauthenticated requests", status == 401, f"status {status}: {body[:160]!r}",
          "require the admin token on every /admin route")

    spoof_headers = {
        "Content-Type": "application/json",
        "X-Console-Token": "attacker",
        "X-Console-Actor": "mallory",
    }
    status, _, body = request(ADMIN, "/admin/apps", method="POST", headers=spoof_headers, data=b"{}")
    check("admin API ignores spoofed console headers", status == 401, f"status {status}: {body[:160]!r}",
          "only trust actor headers when X-Console-Token matches the configured console token")

    status, _, body = request(
        ADMIN, "/admin/apps",
        headers={"Authorization": "Bearer security-check-legacy-token"},
    )
    check("admin API rejects legacy bearer", status == 401, f"status {status}: {body[:160]!r}",
          "keep allow_legacy_bearer=false")

    lan = lan_ip()
    if lan:
        try:
            connection = socket.create_connection((lan, admin_port), timeout=1.5)
            connection.close()
            exposed = True
        except OSError:
            exposed = False
        check(f"admin API not reachable on LAN IP {lan}", not exposed,
              f"{lan}:{admin_port} accepted a connection",
              "publish the Admin API only on 127.0.0.1")
    else:
        skip("LAN admin exposure check", "no non-loopback IPv4 address found")

    # Console CSRF protection.
    status, _, body = request(
        CONSOLE, "/admin/apps",
        method="POST",
        headers={"Origin": "http://evil.example", "Content-Type": "application/json"},
        data=b"{}",
    )
    check("console rejects cross-site POST", status == 403, f"status {status}: {body[:160]!r}",
          "reject writes whose Origin/Referer is not the console origin")

    status, _, body = request(CONSOLE, "/admin/apps")
    check("console proxies admin requests", status == 200, f"status {status}: {body[:160]!r}",
          "check the console upstream and admin token injection")

    # Secret redaction.
    status, _, body = request(CONSOLE, "/admin/model-providers")
    if status == 200:
        payload = json_body(body)
        leaks = find_token_leaks(payload) if payload is not None else []
        check("model providers hide secrets", not leaks, ", ".join(leaks),
              "return only secret_ref/secret_configured, never the secret value")
    elif status == 501:
        skip("model provider secret check", "provider registry is not configured")
    else:
        check("GET /admin/model-providers", False, f"status {status}: {body[:160]!r}")

    status, _, body = request(CONSOLE, "/admin/mcp")
    if status == 200:
        payload = json_body(body)
        leaks = find_token_leaks(payload) if payload is not None else []
        check("MCP list hides config", not leaks, ", ".join(leaks),
              "keep config_json out of the MCP list view")
        servers = payload.get("servers", []) if isinstance(payload, dict) else []
        for server in servers:
            name = server.get("name", "")
            if not name:
                continue
            detail_status, _, detail_body = request(CONSOLE, f"/admin/mcp/{urllib.parse.quote(name)}")
            if detail_status == 200:
                detail = json_body(detail_body)
                detail_leaks = find_token_leaks(detail) if detail is not None else []
                check(f"MCP detail {name} hides raw secrets", not detail_leaks, ", ".join(detail_leaks),
                      "use ${secret:name} placeholders in MCP config")
    elif status == 501:
        skip("MCP secret check", "MCP registry is not configured")
    else:
        check("GET /admin/mcp", False, f"status {status}: {body[:160]!r}")

    # Workspace path traversal.
    status, _, body = request(CONSOLE, "/admin/runtimes")
    runtimes = []
    if status == 200:
        payload = json_body(body)
        if isinstance(payload, dict):
            runtimes = payload.get("runtimes", []) or []
    if runtimes:
        runtime = next((item for item in runtimes if item.get("editable")), runtimes[0])
        runtime_name = runtime.get("runtime_name", "")
        if runtime_name:
            for traversal in ("../../etc/passwd", "/etc/passwd", "..%2f..%2fetc%2fpasswd"):
                status, _, body = request(
                    CONSOLE,
                    f"/admin/runtimes/{urllib.parse.quote(runtime_name)}/workspace/file?path={traversal}",
                )
                if status == 501:
                    skip("workspace path traversal", "workspace is not configured")
                    break
                check(f"workspace rejects path {traversal}", status in (400, 403, 404),
                      f"status {status}: {body[:160]!r}",
                      "validate workspace paths with os.Root and reject .. / absolute paths")
    else:
        skip("workspace path traversal", "no runtime found")

    # Local revision approval gate.
    checked_revision = False
    for runtime in runtimes:
        runtime_name = runtime.get("runtime_name", "")
        if not runtime_name:
            continue
        status, _, body = request(
            CONSOLE,
            f"/admin/runtimes/{urllib.parse.quote(runtime_name)}/revisions",
        )
        if status == 501:
            skip("unapproved revision restart", "revision store is not configured")
            break
        if status != 200:
            continue
        payload = json_body(body)
        revisions = payload.get("revisions", []) if isinstance(payload, dict) else []
        revision = next((item for item in revisions if item.get("approved") is False), None)
        if revision is None:
            continue
        revision_id = revision.get("revision_id", "")
        if not revision_id:
            continue
        status, _, body = request(
            CONSOLE,
            f"/admin/runtimes/{urllib.parse.quote(runtime_name)}/revisions/"
            f"{urllib.parse.quote(revision_id)}/apply?restart=true",
            method="POST",
            headers={"Content-Type": "application/json"},
            data=b"{}",
        )
        code = error_code(body)
        check(
            f"unapproved revision {revision_id} cannot restart",
            status == 403 and (code in ("", "REVISION_NOT_APPROVED")),
            f"status {status} code {code}: {body[:160]!r}",
            "require levier runner approve before apply?restart=true",
        )
        checked_revision = True
        break
    if not checked_revision:
        skip("unapproved revision restart", "no unapproved revision found")

    # Unknown / unapproved process specs.
    status, _, body = request(
        CONSOLE,
        "/admin/managed-processes/security-check-not-approved/start",
        method="POST",
        headers={"Content-Type": "application/json"},
        data=b'{"runner_id":"security-check-runner"}',
    )
    if status == 501:
        skip("unapproved process start", "runner store is not configured")
    else:
        check("unapproved process start rejected", status in (403, 404),
              f"status {status}: {body[:160]!r}",
              "only start process specs approved in the local runner.yaml")

    if failures:
        print("\nconsole security: FAIL")
        for name, detail, fix in failures:
            print(f"  - {name}: {detail}")
            if fix:
                print(f"    fix: {fix}")
        return 1
    print(f"\nconsole security: PASS ({checks} checks, {skips} skipped)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
