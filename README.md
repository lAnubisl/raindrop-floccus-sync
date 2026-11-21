# Raindrop.io ↔ Floccus Sync

A Go console application that synchronizes Raindrop.io bookmarks with a Floccus XBEL file stored in Gitea. It succeeds the .NET Docker worker. Cron invokes the application; each invocation performs one synchronization attempt and exits.

Synchronization is bidirectional. Git wins conflicting changes. Folders, bookmark titles, and URLs are synchronized; duplicate titles and URLs retain independent identities. Raindrop-specific metadata such as tags, notes, descriptions, favourites, and covers is preserved.

## Build and operate

The application lives in [`src/go`](src/go/README.md). Building requires Go 1.26 or later; running the compiled executable requires Git and OpenSSH on `PATH`, SSH read/write access to the Gitea repository, and a personal Raindrop token.

Use the same account, repository, `main` branch, and root-level `bookmarks.xbel` as Floccus. Configure a protected, persistent `GIT_WORKING_DIRECTORY`. See [Go configuration and commands](src/go/README.md#build-and-run) for environment variables and build/run instructions.

Cron owns the schedule, subsequent attempts, and overlap prevention. Capture stdout/stderr and the exit status. Exit code `0` means success, including no changes; exit code `1` means failure or interruption. There is no HTTP health endpoint or internal scheduling loop. Request-level rate-limit handling remains in the Raindrop client.

## Migrate from .NET to Go

An existing deployment continues from its committed state. Switching languages must not trigger a new account replacement.

1. Back up Git and preserve the .NET working volume, logs, and SSH material. Pause Floccus during the handover.
2. Stop .NET and disable automatic restart. For the supplied Compose deployment, `docker compose down` stops it while preserving the named volume; do not use `--volumes`.
3. Point Go's `GIT_WORKING_DIRECTORY` at the existing clone using its host filesystem path. Preserve the complete clone, including `.git`, `.raindrop-sync/state.json`, and `.git/raindrop-sync-pending.json` if present. Go reads the existing version-1 journal and resumes confirmed work. An in-flight operation with an unknown outcome still requires manual recovery; neither runtime may replay it automatically.
4. Supply the same account, repository, SSH key, token, and author settings. Go reuses the sibling `.ssh/gitea_sync_key` and `.ssh/known_hosts` paths. A hostname reachable only inside Docker may need its host-accessible SSH equivalent. The former schedule/retry and health-port settings are unused; cron owns those responsibilities.
5. Run Go once before enabling cron. Confirm exit code `0`, inspect logs, and verify that existing mappings continue. With reconciled endpoints and no pending work, this is a no-op: no Raindrop writes, state rewrite, or generation advance.
6. Enable cron with overlap prevention and resume Floccus. Keep .NET stopped.

The state format and regular version-1 journal contract are shared without conversion or file renaming. Stable UUIDs, numeric endpoint IDs, reconciled snapshots, generations, confirmed writes, and prepared finalization are retained. Never run both workers against the same account/repository pair.

Use a new clone only after pending work in the old clone has been completed. A fresh clone cannot recover the local journal left in the Docker volume. Never delete or edit state or journals to hand over.

The .NET source, `Dockerfile`, and Compose definition remain available for legacy recovery. They are not part of the Go deployment.

## First-run warning

Only a genuinely absent `.raindrop-sync/state.json` starts initialization. Initialization validates the complete XBEL source, moves all active Raindrop bookmarks to Trash, deletes user collections, imports the Git tree, and commits generation-1 state. This is a Git-to-Raindrop replacement, not a merge. Trash is never emptied.

An established .NET deployment already has state. **Never delete that state to migrate.** Invalid, empty, unsupported, or unreadable state fails closed.

For a genuinely new installation, export Raindrop, back up Git, and pause Floccus before initialization. Re-enable Floccus only after a successful run and verification of the committed state and expected tree.

## Recovery and upgrades

Preserve the persistent clone and Go journal between invocations and upgrades. Confirmed operations resume without recreating items. An unconfirmed write outcome blocks automatic replay; inspect the account and journal before manual recovery. Do not delete recovery data to make a later cron invocation proceed.

Stop a running invocation with Ctrl+C or SIGTERM. An already started bounded write and its confirmation are allowed to reach a safe boundary. Future invocations use the same state and recovery files.

See [the Go operating guide](src/go/README.md) and [architecture.md](architecture.md) for configuration, synchronization, and recovery contracts.
