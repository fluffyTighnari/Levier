---
title: Apps page
status: published
description: App registry, connection paths, credentials, default Runtime binding, connection checks and lifecycle.
updated: 2026-12-20
---

The **Apps** page manages host tool services: the registry is on the left, and the selected App's connection detail, default Runtime and lifecycle are on the right.

## 1. Page layout

- **Top actions**: `Connect App` opens the connection dialog; `Refresh` reloads Apps, bindings, daemons and runners.
- **Left registry**: search by name, App ID or tenant; each row shows status, default Runtime binding and live connection count.
- **Right detail**: identity, connection sources, default Runtime, credentials and lifecycle.

## 2. Connect an App

### CLI handoff

The console provides the complete `levier init` command. Run it in the App project root; the control plane registers the App identity and waits for the App WebSocket connection.

```sh
levier init --name counter-agent
```

### Runner initialization

Choose a registered Runner and an existing host directory. The Runner writes these files into that directory:

- `.levier.json`
- `.levier/credentials.json`
- `.levier/.gitignore`

The Runner does not write `app.py`, requirements or a virtual environment. After the Runner task completes, the App process must still start and connect before the page shows it online.

> [!TIP]
> The API key is returned only once on creation or rotation; the control plane stores only a hash. Keep the credentials file out of Git; rotation invalidates the old key immediately.

## 3. App detail

### Identity and connection

The detail card shows the App name, status, App ID, tenant, creation time and WebSocket connection count. More than one connection shows a duplicate warning; Runner-backed connections show `runner_id/spec_name`, otherwise the source is shown as manual startup.

### Default Runtime binding

The default binding is a fallback when a Run omits `runtime_name`, not a candidate route. Candidate routes live on the Pairs page. The selector can bind an existing Runtime or clear the binding.

### Credentials and lifecycle

- The credentials card is marked `write-only` and shows the App ID and credential-reference guidance; `Rotate key` reveals a one-time key and supports showing, copying and downloading credentials.
- If the key is lost, reissue it with `levier app init --name <name> --rotate --yes`.
- The local and global tool catalog lives on the **Tools** page, not on the Apps page.

## 4. Connection checks and lifecycle

- `Check connection` runs a connectivity check and returns the App-to-Runtime result without creating a Run.
- `Disable` prevents the App from authenticating; `Enable` restores eligibility.
- `Delete App` only applies to Apps with no Run history; Apps with runs keep their audit trail.

## 5. Next

- [Web console](console.md)
- [Runtimes page](console-runtimes.md)
- [Pairs routing](console-routing.md)
- [Runs from the CLI or SDK](app-runs.md)
