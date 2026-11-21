# Go console worker

The production successor to the .NET Raindrop.io ↔ Floccus synchronization service. Each invocation performs one synchronization attempt and exits, suitable for cron. Git and OpenSSH must be available on `PATH`.

The worker synchronizes the root-level `bookmarks.xbel` on `main` with active Raindrop folders and bookmarks. Git wins conflicting changes. Titles and URLs are values, never identity keys: duplicates remain independent items. Raindrop-only metadata is preserved.

## Build and run

Requires Go 1.26 or later. The module uses the standard library and the official OpenTelemetry Go logging SDK/exporter.

From this directory, build the Windows console application:

```powershell
go build -o bin/raindrop-to-floccus.exe ./cmd/raindrop-to-floccus
```

Configure the process environment in a protected session. Replace the example values with your deployment settings:

```powershell
$env:GIT_REPOSITORY_URL = 'git@gitea.example:owner/bookmarks.git'
$env:GIT_SSH_PRIVATE_KEY = Get-Content -Raw -LiteralPath 'C:\secure\sync_key'
$env:RAINDROP_API_TOKEN = '<personal-token>'
$env:GIT_AUTHOR_NAME = 'raindrop-floccus'
$env:GIT_AUTHOR_EMAIL = 'sync@example.com'
$env:GIT_WORKING_DIRECTORY = 'D:\Data\raindrop-floccus\repository'
./bin/raindrop-to-floccus.exe
```

Alternatively, use `go run ./cmd/raindrop-to-floccus` after configuring the environment. On Linux or macOS, build with `go build -o bin/raindrop-to-floccus ./cmd/raindrop-to-floccus` and run that executable with the same variables exported.

Synchronization starts immediately. The process exits with code `0` after success, including a run with no changes, or `1` after a configuration error, synchronization failure, recovery-required condition, or interruption. There is no internal scheduling, cycle retry loop, or HTTP health server. Request-level rate-limit handling remains in the Raindrop client.

Configure cron to invoke the compiled executable with the required environment and a persistent working directory. Cron must prevent overlapping invocations against the same account/repository pair, for example with an external `flock` lock. Capture the process output and exit status for monitoring, and let cron control subsequent attempts.

Stop with Ctrl+C or SIGTERM. The worker finishes an already started bounded write and records its confirmation before stopping. It prevents new operations once cancellation reaches the next safe boundary.

The working directory, its sibling `.ssh` directory, and the account environment must be protected from other users. On Windows, configure user-only ACLs for that parent directory and the private key; Unix files use private directory and file modes. The SSH key must not require a passphrase. The host key is recorded on the first connection using `StrictHostKeyChecking=accept-new`.

## First run and recovery

**Only a genuinely absent `.raindrop-sync/state.json` starts destructive initialization.** Initialization moves all active Raindrop bookmarks to Trash, deletes user collections, and imports the complete validated Git tree. Back up both endpoints and pause Floccus beforehand. Trash is never emptied. Invalid, empty, unreadable, or unsupported state fails closed.

Never delete the state or recovery journal to reset the worker. Run one instance against an account/repository pair. Preserve the working directory when stopping or upgrading.

The Go worker continues the .NET worker's existing schema-version-1 state without conversion or reinitialization. Preserve both endpoint snapshots, UUID mappings, numeric IDs, and the generation. Follow [the .NET-to-Go handover](../../README.md#migrate-from-net-to-go) before enabling cron. The .NET worker must remain stopped after handover.

Go reuses `.git/raindrop-sync-pending.json` in the existing persistent clone and reads the .NET version-1 journal format directly. Confirmed writes and prepared finalization resume with their existing identities; an unconfirmed in-flight request remains blocked for manual recovery. The same `.ssh/gitea_sync_key` and `.ssh/known_hosts` paths preserve the existing SSH setup and host trust.

Regular synchronization writes the shared version-1 journal contract. New-installation initialization uses a version-2 wrapper in that same file to retain clearing progress, which .NET did not journal. Keep the retired .NET worker stopped. Preserve the full working directory; a fresh clone does not contain a local pending journal.

Every Go Raindrop mutation, including initialization, has a checksum-protected write-ahead intent and durable confirmation. Confirmed operations can resume on the next invocation without recreating items. If a request may have completed but its confirmation was not saved, automatic replay stops and the process exits with code `1`. Preserve the journal and inspect the account before manual recovery. Git commits rejected because `main` advanced are preserved under `refs/raindrop-sync/rejected/` before the plan is recalculated.

## Configuration

Repository, authentication, logging, and request-timeout settings match the .NET worker. The request timeout accepts its `hh:mm:ss` format and Go durations such as `30s`.

| Variable | Required | Default / limits |
| --- | --- | --- |
| `GIT_REPOSITORY_URL` | Yes | SSH URL; branch is always `main`. |
| `GIT_SSH_PRIVATE_KEY` | Yes | Complete multiline PEM key without a passphrase. |
| `RAINDROP_API_TOKEN` | Yes | Personal Bearer token. |
| `GIT_AUTHOR_NAME` | Yes | Commit author name. |
| `GIT_AUTHOR_EMAIL` | Yes | Commit author email. |
| `GIT_WORKING_DIRECTORY` | No | Windows: `raindrop-to-floccus/repository` under the temporary directory; Unix: `/var/lib/raindrop-to-floccus/repository`. Set an explicit persistent directory for operation. |
| `RAINDROP_REQUEST_TIMEOUT` | No | `00:00:30`; maximum 5 minutes. |
| `LOG_LEVEL` | No | `Information`, `Warning`, or `Error`; applies to local and exported logs. |
| `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` | No | Full OTLP/HTTP logs URL; unset disables remote export. Deployment: `http://192.168.100.174:9428/insert/opentelemetry/v1/logs`. |
| `OTEL_SERVICE_NAME` | No | `raindrop-to-floccus`; exported as `service.name`. |
| `SERVICE_VERSION` | No | `development`; set to the deployed release identifier. |

## OpenTelemetry logs

Set `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` in the protected service environment to
`http://192.168.100.174:9428/insert/opentelemetry/v1/logs`. The destination must be
reachable on the trusted LAN. Set `SERVICE_VERSION` to the installed release.
Existing application log calls continue writing to stdout and also emit structured
OTLP/HTTP log records with message, timestamp, severity, `service.name`, and
`service.version`. Remote export uses a bounded in-memory queue and batches;
shutdown allows up to ten seconds to flush a short cron invocation's final logs.
Delivery failure does not fail or delay synchronization beyond that bounded flush.
Keep the redirected local log as the durable fallback.

Only application log messages and the specified service identity are exported;
configuration, credentials, HTTP headers, and raw API responses are not attached.
In Grafana **Explore > VictoriaLogs**, query `service.name:="raindrop-to-floccus"`.
No collector or Docker logging driver is needed for this native process.

## Components

| Package | Responsibility |
| --- | --- |
| `cmd/raindrop-to-floccus` | Composition, one-shot console process lifetime, signals, and exit status. |
| `internal/clients` | Raindrop HTTP adapter and Gitea Git-over-SSH adapter. |
| `internal/helpers` | Environment configuration, logging, commands, SSH, strict serializers, atomic files, and journal persistence. |
| `internal/models` | Endpoint trees, identity mappings, plans, state, journal, and sanitized failures. |
| `internal/interfaces` | Injected component boundaries. |
| `internal/services` | Initialization, three-way comparison, Git-priority planning, journaled application, and a single-run worker. |

Planning and validation finish before side effects. Separate snapshots retain endpoint-specific normalized values. A no-op cycle preserves original XBEL bytes and does not advance state. Regenerated XBEL preserves existing sibling order and allocates new numeric IDs above both the document and historical mappings. Folder moves, bookmark evacuation, and deletions follow dependency order. The maximum folder depth is 128.

See [the architecture](../../architecture.md) for the synchronization and recovery contracts.

## Native Linux deployment

The files in `deploy/` follow the dedicated-user layout used by MagisterCalendar:

| Path | Purpose |
| --- | --- |
| `/opt/raindrop-floccus-sync/raindrop-to-floccus` | Root-owned executable. |
| `/opt/raindrop-floccus-sync/run-sync` | Environment loading and overlap lock. |
| `/etc/raindrop-floccus-sync/environment` | Shell-quoted settings; root:raindrop-floccus-sync, mode 0640. |
| `/var/lib/raindrop-floccus-sync/repository` | Persistent Git clone, committed state, and local journal. |
| `/var/lib/raindrop-floccus-sync/.ssh` | Private key and retained SSH host trust. |
| `/var/log/raindrop-floccus-sync/sync.log` | Redirected application logs. |
| `/etc/cron.d/raindrop-floccus-sync` | Hourly system crontab. |
| `/etc/logrotate.d/raindrop-floccus-sync` | Weekly rotation, eight retained logs. |

Build for the target's architecture (`arm` with `GOARM=6` for Bastet):

```powershell
$env:GOOS = 'linux'
$env:GOARCH = 'arm'
$env:GOARM = '6'
$env:CGO_ENABLED = '0'
go build -trimpath -buildvcs=false -o bin/linux-armv6/raindrop-to-floccus ./cmd/raindrop-to-floccus
```

Stage the executable and `deploy/install.sh`, `run-sync`, `cron.example`, and `logrotate.example` in a private directory on the server. Separately stage a file named `environment` containing shell-quoted environment assignments, including `HOME=/var/lib/raindrop-floccus-sync` and `GIT_WORKING_DIRECTORY=/var/lib/raindrop-floccus-sync/repository`. Preserve multiline keys inside quoted values. Transfer credentials over SSH; do not commit them or print the resolved configuration. Stage the existing `known_hosts` file to retain verified host trust.

Run `sudo sh ./install.sh` from that directory. It requires Git, OpenSSH, `flock`, `runuser`, and logrotate. It creates the `raindrop-floccus-sync` account with a nologin shell, installs protected files, and requires an existing nonempty state file in the configured Git repository before account access. A successful real synchronization as the service account precedes installation of cron and logrotate. If verification fails, preserve installed state and logs; cron is not installed by that attempt.

The cron entry is `0 * * * *`, running at the start of each hour in the server's timezone. All manual and scheduled runs must use `run-sync` so the same lock prevents overlap. A lock conflict exits with code `75`.

```sh
sudo -u raindrop-floccus-sync /opt/raindrop-floccus-sync/run-sync
sudo tail -n 50 /var/log/raindrop-floccus-sync/sync.log
sudo cat /etc/cron.d/raindrop-floccus-sync
```

Before upgrading, pause the cron entry and wait for the lock to be released. Preserve configuration, host trust, clone, and recovery journal. Replace the executable, verify one run under the service account, and restore the cron entry. The installer refuses an active existing cron file or different existing configuration rather than overwriting either implicitly. Remove the staged `environment` file after successful installation.

## Offline verification

```powershell
go vet ./...
go build -o bin/raindrop-to-floccus.exe ./cmd/raindrop-to-floccus
```

