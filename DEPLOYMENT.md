# Woodpecker deployment

The pipeline has two steps: `build` and `deploy`. It builds the Go application
for the documented server architecture, static Linux ARMv6
(`CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6`), on push, pull request, and manual
events. Deployment requires a successful build and a push or manual event on
`main`.

`scripts/deploy.sh` uploads the executable and SHA-256 checksum over SSH. A fixed
remote command verifies the checksum, prepares a root-owned mode-0755 executable
in a private directory on the installation filesystem, and atomically replaces
`/opt/raindrop-floccus-sync/raindrop-to-floccus`. Temporary files are removed on
exit. An active cycle can finish using the old executable; the next cron run uses
the new one.

Cron, the wrapper, configuration, credentials, SSH material, persistent clone,
state, journals, service units, and unrelated services remain unchanged.

## Woodpecker setup

1. Activate the repository and select `.woodpecker.yaml` as the pipeline path.
   Enable push and pull request hooks and allow pull requests. Use a Linux
   container agent that can run the pipeline images; privileged containers are
   unnecessary.
2. Keep `concurrency: 1` in the pipeline file to serialize deployments. Use
   Woodpecker 3.16 or later with workflow concurrency support. Disable cancellation
   of previous push/manual pipelines and allow enough timeout for build and SSH
   transfer.
3. In repository **Settings → Secrets**, add every secret below. Enable **push**
   and **manual** events only; deselect every other event, including pull requests.
   Leave plugin/image restrictions empty because deployment uses `commands`.

| Secret | Value |
| --- | --- |
| `deploy_host` | SSH hostname or IP reachable from the agent, without a scheme, account, or port. |
| `deploy_port` | Explicit SSH port, an integer from 1 to 65535. |
| `deploy_user` | Existing SSH login account. |
| `deploy_ssh_key` | Complete multiline, passphrase-free OpenSSH private key, with real newlines. |
| `deploy_known_hosts` | Independently verified server public host-key entry matching the SSH hostname and port; use bracketed host-and-port form for a nonstandard port. |

Secrets are injected only into `deploy`. The executable is root-owned and
retains the existing service account's ability to run it.

Reuse the existing deployment key. Its public key must be authorized in the
deployment login account's `~/.ssh/authorized_keys`; Woodpecker holds the matching
private key. `deploy_known_hosts` contains the server's public host key, a
different key from the login key. Verify the server fingerprint through a trusted
channel; an unverified key scan is insufficient. A server-side copy of the
deployment private key is unnecessary after it is saved in Woodpecker.

SSH uses strict host-key verification, explicit host trust, the supplied identity
only, and noninteractive authentication. Secrets are never printed or interpolated
into remote shell code. SSH output is suppressed to avoid disclosing secret
values in connection errors; deployment failures produce a generic CI error.

See the official [secrets documentation](https://woodpecker-ci.org/docs/usage/secrets),
[workflow concurrency documentation](https://woodpecker-ci.org/docs/usage/workflows#concurrency),
and [repository settings](https://woodpecker-ci.org/docs/usage/project-settings).

## Server access and tools

The executable must already exist at the installed application path above.
The server needs a POSIX `/bin/sh`, `sudo`, `tar`, and GNU coreutils providing
`mktemp`, `sha256sum`, `install`, `mv`, and `rm`. Existing Git, OpenSSH, and cron
dependencies remain in use. No Go runtime or compiler is needed on the server.

The agent needs network access to the source forge, container registry, Go module
proxy and checksum database, Alpine package repository, and configured SSH
target. The target keeps its existing application connectivity to Git, Raindrop,
and optional telemetry. CI does not need any application credentials.

The deployment login must be authorized to run the exact constant command in
`scripts/deploy.sh` as root via `sudo -n /bin/sh -c ...`, without a password or
TTY. This includes private staging in the installation directory, extraction,
checksum verification, ownership and permission assignment, atomic replacement,
and cleanup. No other sudo invocation is used. No sudoers rules are installed by
the pipeline; the administrator must review and authorize access separately.

**Treat the deployment key as having root authority:** this deployment uses a
privileged shell to process CI-controlled uploads. Granting general passwordless
`/bin/sh` access explicitly permits arbitrary root commands. Protect `main`,
review pipeline/script changes, and restrict who can run manual pipelines with
secrets.

## Recovery

If a release fails at runtime, build and deploy a known-good source revision
through the same pipeline. Keep the current configuration, clone, state, and
journals; never restore old state
or delete recovery data to make a deployment succeed.
