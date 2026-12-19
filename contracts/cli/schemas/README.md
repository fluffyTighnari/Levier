# Levier CLI JSON schemas

Non-executable-but-machine-readable schemas referenced by `contracts/cli/commands.yaml`
(`json_schemas.success` / `waiting` / `error`). Semantic authority remains
`docs/specs/CLI_PARADIGM.md`.

- `error-envelope.schema.json` (`ok:false, error{code,message,retryable,fix?,request_id?,details?}`)
- `waiting.schema.json` (`ok:true, status:"waiting", run_id, pending?, message?`; exit 8)
- `version.schema.json` (success `ok:true` + version fields + `spec_version`)

Command-specific success schemas are named `<command-path>.schema.json` and added as
each command is migrated to the registry (Phase 2). During Phase 0, placeholder success
schemas are created with `"x-levier-status": "placeholder-until-command-migration"`;
they only require `{"ok": true}` and are tightened when the command migrates. Missing
schema for a declared `supports_json: true` command is a `CLI-GATE-001` failure.
