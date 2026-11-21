package helpers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type GitSshEnvironmentHelper struct{ Directory, PrivateKey string }

func (h GitSshEnvironmentHelper) Environment() (map[string]string, error) {
	dir := filepath.Join(filepath.Dir(h.Directory), ".ssh")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("cannot prepare SSH directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, fmt.Errorf("cannot protect SSH directory")
	}
	key := filepath.Join(dir, "gitea_sync_key")
	known := filepath.Join(dir, "known_hosts")
	if err := AtomicWrite(key, []byte(strings.TrimSpace(strings.ReplaceAll(h.PrivateKey, "\r\n", "\n"))+"\n")); err != nil {
		return nil, fmt.Errorf("cannot write SSH key")
	}
	if err := CheckRegularPath(known); err != nil {
		return nil, err
	}
	quote := func(p string) string { return "'" + strings.ReplaceAll(filepath.ToSlash(p), "'", "'\\''") + "'" }
	command := "ssh -i " + quote(key) + " -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=" + quote(known) + " -o ConnectTimeout=30"
	return map[string]string{"GIT_SSH_COMMAND": command, "GIT_SSH_VARIANT": "ssh", "GIT_TERMINAL_PROMPT": "0", "GCM_INTERACTIVE": "Never"}, nil
}
