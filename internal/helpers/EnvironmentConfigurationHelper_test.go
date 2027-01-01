package helpers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMkdirTempWorkingDirectory(t *testing.T) {
	directory, err := createSecureWorkingDirectory()
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(directory)
	})

	name := filepath.Base(directory)
	if !strings.HasPrefix(name, "raindrop-to-floccus-") {
		t.Fatalf("temporary directory name %q does not use the expected prefix", name)
	}
	info, err := os.Stat(directory)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("temporary path %q is not a directory", directory)
	}
}
