# Levier Console

The browser console for Levier. It is a separate listener:

```text
browser -> levier console (:3000) -> levier serve (:8080)
              SPA + same-origin proxy   control plane
```

The proxy injects the admin credential on the server. The browser never sees it.

## Development

Start the control plane first, then run the console proxy and Vite together:

```sh
LEVIER_ADMIN_TOKEN=... sh ../scripts/console-dev.sh
```

Or run them separately:

```sh
# terminal 1
LEVIER_ADMIN_TOKEN=... go run ../cmd/levier console \
  --listen 127.0.0.1:3000 \
  --upstream http://127.0.0.1:8080 \
  --allow-origin http://127.0.0.1:5173

# terminal 2
npm install
npm run dev
```

Vite serves the UI on `http://127.0.0.1:5173` and forwards API paths to the
console proxy. The proxy's Origin allowlist includes the Vite origin so writes
still pass the CSRF check.

## Checks

```sh
npm run typecheck
npm test
npm run build
```

`npm run build` writes to `../internal/console/dist`. The Go Makefile detects
that directory and builds the binary with the `consoleembed` build tag; a clean
checkout without dist serves the placeholder page instead.

## Design

The UI follows the Material light style reference supplied for this project:

- primary `#7c4dff`, hover `#6a3ff0`, soft `rgba(124, 77, 255, 0.08)`;
- 8dp spacing, 4px cards/buttons/inputs, elevation for hierarchy;
- Roboto (Latin subset bundled locally), system CJK fallback;
- 250ms `cubic-bezier(0.4, 0, 0.2, 1)` transitions, reduced-motion aware;
- status colors only for real state; one primary action per page.
