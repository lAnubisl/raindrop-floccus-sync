package helpers

import (
	"path/filepath"

	"raindrop-floccus-sync/internal/models"
)

type RepositorySynchronizationFileStore struct{ Directory string }

func (f RepositorySynchronizationFileStore) ReadXbel() (string, error) {
	v, err := ReadOptionalFile(filepath.Join(f.Directory, "bookmarks.xbel"), 16*1024*1024)
	if err != nil || v == nil {
		return "", models.Fatal("The required bookmarks.xbel file is missing or unreadable.")
	}
	return *v, nil
}
func (f RepositorySynchronizationFileStore) ReadState() (*string, error) {
	v, err := ReadOptionalFile(filepath.Join(f.Directory, ".raindrop-sync", "state.json"), 16*1024*1024)
	if err != nil {
		return nil, models.Fatal("The existing synchronization state cannot be read safely.")
	}
	return v, nil
}
func (f RepositorySynchronizationFileStore) WriteXbel(v string) error {
	return AtomicWrite(filepath.Join(f.Directory, "bookmarks.xbel"), []byte(v))
}
func (f RepositorySynchronizationFileStore) WriteState(v string) error {
	return AtomicWrite(filepath.Join(f.Directory, ".raindrop-sync", "state.json"), []byte(v))
}
