#!/bin/sh
# Run as root from the private staging directory. Secrets are staged separately.
set -eu
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 077

test "$(id -u)" -eq 0 || { echo 'Run this installer as root.' >&2; exit 1; }
for dependency in git ssh flock runuser logrotate; do
    command -v "$dependency" >/dev/null || { echo "Missing dependency: $dependency" >&2; exit 1; }
done
for source in raindrop-to-floccus environment run-sync cron.example logrotate.example; do
    test -f "$source" || { echo "Missing deployment file: $source" >&2; exit 1; }
done
test ! -e /etc/cron.d/raindrop-floccus-sync || {
    echo 'Pause the existing cron job before upgrading.' >&2
    exit 1
}
if test -e /etc/raindrop-floccus-sync/environment; then
    cmp -s environment /etc/raindrop-floccus-sync/environment || {
        echo 'Existing configuration differs; preserve and reconcile it before installing.' >&2
        exit 1
    }
fi

if ! id raindrop-floccus-sync >/dev/null 2>&1; then
    useradd --system --user-group --home-dir /var/lib/raindrop-floccus-sync --shell /usr/sbin/nologin raindrop-floccus-sync
fi
install -d -m 0755 -o root -g root /opt/raindrop-floccus-sync
install -d -m 0750 -o root -g raindrop-floccus-sync /etc/raindrop-floccus-sync
install -d -m 0750 -o raindrop-floccus-sync -g raindrop-floccus-sync /var/lib/raindrop-floccus-sync /var/log/raindrop-floccus-sync
install -d -m 0700 -o raindrop-floccus-sync -g raindrop-floccus-sync /var/lib/raindrop-floccus-sync/.ssh
install -m 0755 -o root -g root raindrop-to-floccus /opt/raindrop-floccus-sync/raindrop-to-floccus
install -m 0755 -o root -g root run-sync /opt/raindrop-floccus-sync/run-sync
install -m 0640 -o root -g raindrop-floccus-sync environment /etc/raindrop-floccus-sync/environment
if test -f known_hosts; then
    if test -e /var/lib/raindrop-floccus-sync/.ssh/known_hosts; then
        cmp -s known_hosts /var/lib/raindrop-floccus-sync/.ssh/known_hosts || {
            echo 'Existing host trust differs; refusing to overwrite known_hosts.' >&2
            exit 1
        }
    else
        install -m 0600 -o raindrop-floccus-sync -g raindrop-floccus-sync known_hosts /var/lib/raindrop-floccus-sync/.ssh/known_hosts
    fi
fi
touch /var/log/raindrop-floccus-sync/sync.log
chown raindrop-floccus-sync:raindrop-floccus-sync /var/log/raindrop-floccus-sync/sync.log
chmod 0640 /var/log/raindrop-floccus-sync/sync.log

# Prepare Git and require existing state before any live account access.
runuser -u raindrop-floccus-sync -- /bin/sh <<'CHECK'
set -eu
umask 077
set -a
. /etc/raindrop-floccus-sync/environment
set +a
mkdir -p /var/lib/raindrop-floccus-sync/.ssh
chmod 0700 /var/lib/raindrop-floccus-sync/.ssh
printf '%s\n' "$GIT_SSH_PRIVATE_KEY" > /var/lib/raindrop-floccus-sync/.ssh/gitea_sync_key
chmod 0600 /var/lib/raindrop-floccus-sync/.ssh/gitea_sync_key
GIT_SSH_COMMAND='ssh -i /var/lib/raindrop-floccus-sync/.ssh/gitea_sync_key -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=/var/lib/raindrop-floccus-sync/.ssh/known_hosts -o ConnectTimeout=30'
export GIT_SSH_COMMAND
export GIT_SSH_VARIANT=ssh GIT_TERMINAL_PROMPT=0
if test ! -d "$GIT_WORKING_DIRECTORY/.git"; then
    if test -e "$GIT_WORKING_DIRECTORY"; then
        test -d "$GIT_WORKING_DIRECTORY" && test -z "$(ls -A "$GIT_WORKING_DIRECTORY")" || {
            echo 'Working directory is nonempty and is not a Git clone.' >&2
            exit 1
        }
    fi
    git clone --branch main --single-branch --origin origin -- "$GIT_REPOSITORY_URL" "$GIT_WORKING_DIRECTORY" >/dev/null 2>&1 || {
        echo 'Cannot clone the configured repository. No Raindrop requests were sent.' >&2
        exit 1
    }
fi
test "$(git -C "$GIT_WORKING_DIRECTORY" remote get-url origin 2>/dev/null)" = "$GIT_REPOSITORY_URL" || {
    echo 'Working clone belongs to another repository.' >&2
    exit 1
}
test -s "$GIT_WORKING_DIRECTORY/.raindrop-sync/state.json" || {
    echo 'Existing synchronization state is required for this deployment. No Raindrop requests were sent.' >&2
    exit 1
}
CHECK

# Enable scheduling only after a successful run under the dedicated service account.
runuser -u raindrop-floccus-sync -- /opt/raindrop-floccus-sync/run-sync >> /var/log/raindrop-floccus-sync/sync.log 2>&1
install -m 0644 -o root -g root logrotate.example /etc/logrotate.d/raindrop-floccus-sync
install -m 0644 -o root -g root cron.example /etc/cron.d/raindrop-floccus-sync
echo 'Synchronization succeeded; hourly cron job and log rotation installed.'
