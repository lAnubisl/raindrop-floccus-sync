# Repository guidance

## Scope

This repository contains a Go console worker invoked by cron that synchronizes Raindrop.io with a Floccus XBEL file in Gitea. Treat data-loss prevention, stable identity, and recoverability as primary requirements.

## Repository map

- `cmd/raindrop-to-floccus/` — application entry point.
- `internal/` — production clients, helpers, interfaces, models, and services.
- `deploy/` — native Linux installation and cron assets.
- `scripts/` and `.woodpecker.yaml` — CI build and binary deployment.
- `README.md` — operator documentation.
- `OPERATIONS.md` — configuration, commands, and native installation.
- `architecture.md` — durable product and recovery contracts.

## Global rules

- Write documentation in English. Keep it focused on the current product; do not add implementation diaries, completed-stage lists, dated verification notes, or development progress reports.
- Preserve the destructive first-run guard: only a genuinely absent `.raindrop-sync/state.json` may trigger Git-to-Raindrop initialization. Invalid state must fail closed.
- Preserve stable IDs and one-to-one mappings. Never deduplicate folders or bookmarks by title or URL.
- Git wins conflicting changes. Keep planning separate from side effects and retain the write-ahead journal around every Raindrop mutation.
- Never log or commit tokens, SSH keys, authorization headers, raw sensitive responses, or deployment files containing secrets.
- Keep verification offline. Never run the worker or live Raindrop tests against a real account without explicit user authorization.
- Keep unrelated user changes intact. Do not delete recovery files or reset repository state to make a test pass.

## Code conventions

- Keep component boundaries in `internal/models`, `internal/interfaces`, `internal/helpers`, `internal/clients`, and `internal/services`.
- Keep one top-level type per file and match the filename to the type.
- Use interfaces for injected behaviour, not for data-only types.
- Access environment variables only through `EnvironmentConfigurationHelper`.
- Start external processes only through `CommandRunner`.
- Log through the project `ILogger`; direct console output is limited to unavoidable bootstrap failures.
- Pass dependencies and operation state explicitly. Do not move per-cycle state into service fields to shorten method signatures.
- Extract cohesive workflow phases and complex domain decisions into named methods. Simple selectors and predicates may remain lambdas.
- Preserve validation order, ID allocation order, batch boundaries, cancellation boundaries, deferred enumeration, atomic writes, and disposal behaviour when refactoring.

## Verification

Use the smallest relevant checks first:

```powershell
go vet ./...
go test ./...
go build -o bin/raindrop-to-floccus.exe ./cmd/raindrop-to-floccus
```

Run these commands from the repository root. For the deployment architecture, run `sh scripts/build.sh` to produce the static Linux ARMv6 executable and checksum.
