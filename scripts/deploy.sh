#!/bin/sh
# Do not enable shell tracing: this process handles repository secrets.
set +x
set -eu
umask 077

fail() { echo 'Deployment settings or transfer failed.' >&2; exit 1; }
test -n "${DEPLOY_HOST:-}" || fail
test -n "${DEPLOY_PORT:-}" || fail
test -n "${DEPLOY_USER:-}" || fail
test -n "${DEPLOY_SSH_KEY:-}" || fail
test -n "${DEPLOY_KNOWN_HOSTS:-}" || fail
case "$DEPLOY_HOST" in -*|*[!a-zA-Z0-9._:%-]*) fail ;; esac
case "$DEPLOY_USER" in -*|*[!a-zA-Z0-9_-]*) fail ;; esac
case "$DEPLOY_PORT" in *[!0-9]*) fail ;; esac
test "$DEPLOY_PORT" -ge 1 2>/dev/null && test "$DEPLOY_PORT" -le 65535 2>/dev/null || fail

stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
trap 'exit 1' HUP INT TERM
printf '%s\n' "$DEPLOY_SSH_KEY" > "$stage/key"
printf '%s\n' "$DEPLOY_KNOWN_HOSTS" > "$stage/known_hosts"
chmod 600 "$stage/key" "$stage/known_hosts"
test "$(head -n 1 "$stage/key")" = '-----BEGIN OPENSSH PRIVATE KEY-----' || fail
# An empty passphrase must successfully decode the existing OpenSSH key.
ssh-keygen -y -P '' -f "$stage/key" >/dev/null 2>&1 || fail
tar -cf "$stage/payload.tar" -C artifacts application SHA256SUMS
unset DEPLOY_SSH_KEY DEPLOY_KNOWN_HOSTS

# This command is constant; no secret values are interpolated into shell code.
remote_command=$(cat <<'COMMAND'
sudo -n /bin/sh -c '
set -eu
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 077
target=/opt/raindrop-floccus-sync/raindrop-to-floccus
test -f "$target" && test ! -L "$target"
d=$(mktemp -d /opt/raindrop-floccus-sync/.deploy.XXXXXXXXXX)
trap "rm -rf -- \"$d\"" EXIT
trap "exit 1" HUP INT TERM
tar -xf - -C "$d" application SHA256SUMS
cd "$d"
sha256sum --check --status SHA256SUMS
install -m 0755 -o root -g root application candidate
mv -fT -- candidate "$target"
'
COMMAND
)
if ! ssh -F /dev/null -T -i "$stage/key" -p "$DEPLOY_PORT" -l "$DEPLOY_USER" \
    -o BatchMode=yes -o IdentitiesOnly=yes -o IdentityAgent=none \
    -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$stage/known_hosts" \
    -o GlobalKnownHostsFile=/dev/null -o PasswordAuthentication=no \
    -o KbdInteractiveAuthentication=no -o ConnectTimeout=15 \
    -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -o LogLevel=ERROR \
    -- "$DEPLOY_HOST" \
    "$remote_command" \
    < "$stage/payload.tar" >/dev/null 2>&1; then
    echo 'Deployment failed; check SSH access, sudo permissions, and server disk space.' >&2
    exit 1
fi
echo 'Deployment completed.'
