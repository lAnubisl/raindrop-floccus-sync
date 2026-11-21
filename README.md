# Raindrop.io ↔ Floccus Sync

A Go console application that synchronizes Raindrop.io bookmarks with a Floccus XBEL file stored in Gitea. Cron invokes the application; each invocation performs one synchronization attempt and exits.

Synchronization is bidirectional. Git wins conflicting changes. Folders, bookmark titles, and URLs are synchronized; duplicate titles and URLs retain independent identities. Raindrop-specific metadata such as tags, notes, descriptions, favourites, and covers is preserved.

## Build and operate

The Go module lives at the repository root, with the entry point in `cmd/raindrop-to-floccus`. Building requires Go 1.26 or later; running the compiled executable requires Git and OpenSSH on `PATH`, SSH read/write access to the Gitea repository, and a personal Raindrop token.

Use the same account, repository, `main` branch, and root-level `bookmarks.xbel` as Floccus. Configure a protected, persistent `GIT_WORKING_DIRECTORY`. See [Go configuration and commands](OPERATIONS.md#build-and-run) for environment variables and build/run instructions.

Cron owns the schedule, subsequent attempts, and overlap prevention. Capture stdout/stderr and the exit status. Exit code `0` means success, including no changes; exit code `1` means failure or interruption. There is no HTTP health endpoint or internal scheduling loop. Request-level rate-limit handling remains in the Raindrop client.

## Build from the repository root

```powershell
go vet ./...
go test ./...
go build -o bin/raindrop-to-floccus.exe ./cmd/raindrop-to-floccus
```

On Linux, use `-o bin/raindrop-to-floccus`. For the server's static Linux ARMv6
binary and checksum, run `sh scripts/build.sh`. See [Woodpecker deployment](DEPLOYMENT.md)
for the two-step build and binary-update pipeline and required SSH secrets.

## Existing installations

Reuse the complete persistent clone, including `.git`, `.raindrop-sync/state.json`,
and `.git/raindrop-sync-pending.json` if present. Preserve the existing account,
repository, SSH material, token, and author settings. Run only one worker against
an account/repository pair. Existing version-1 state and regular journals remain
compatible without conversion or identity changes. Confirmed work resumes; unknown
write outcomes require manual recovery. A fresh clone cannot recover a local
journal left in another working directory.

## First-run warning

Only a genuinely absent `.raindrop-sync/state.json` starts initialization. Initialization validates the complete XBEL source, moves all active Raindrop bookmarks to Trash, deletes user collections, imports the Git tree, and commits generation-1 state. This is a Git-to-Raindrop replacement, not a merge. Trash is never emptied.

An established deployment already has state. **Never delete that state during an upgrade.** Invalid, empty, unsupported, or unreadable state fails closed.

For a genuinely new installation, export Raindrop, back up Git, and pause Floccus before initialization. Re-enable Floccus only after a successful run and verification of the committed state and expected tree.

## Recovery and upgrades

Preserve the persistent clone and Go journal between invocations and upgrades. Confirmed operations resume without recreating items. An unconfirmed write outcome blocks automatic replay; inspect the account and journal before manual recovery. Do not delete recovery data to make a later cron invocation proceed.

Stop a running invocation with Ctrl+C or SIGTERM. An already started bounded write and its confirmation are allowed to reach a safe boundary. Future invocations use the same state and recovery files.

See [the Go operating guide](OPERATIONS.md) and [architecture.md](architecture.md) for configuration, synchronization, and recovery contracts.
