package helpers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"raindrop-floccus-sync/internal/models"
)

// Uses the existing persistent clone and .NET version-1 recovery contract.
type LocalSynchronizationJournalStore struct{ Directory string }

func (s LocalSynchronizationJournalStore) path() string {
	return filepath.Join(s.Directory, ".git", "raindrop-sync-pending.json")
}
func (s LocalSynchronizationJournalStore) Read() (*models.Journal, error) {
	if _, err := os.Lstat(filepath.Join(s.Directory, ".git", "raindrop-sync-go-pending.json")); !os.IsNotExist(err) {
		return nil, models.Recovery("An earlier Go recovery journal exists or cannot be inspected. Preserve all recovery files for inspection before proceeding.")
	}
	content, err := ReadOptionalFile(s.path(), 128*1024*1024)
	if err != nil {
		return nil, models.Recovery("The synchronization journal cannot be read safely.")
	}
	if content == nil {
		return nil, nil
	}
	var env models.JournalEnvelope
	if StrictJSON([]byte(*content), &env) != nil || !strings.EqualFold(hashPayload(env.Payload), env.SHA256) {
		return nil, models.Recovery("The synchronization journal is damaged or unsupported. Preserve it for manual recovery.")
	}
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal([]byte(env.Payload), &header); err != nil {
		return nil, models.Recovery("The synchronization journal is damaged or unsupported. Preserve it for manual recovery.")
	}
	var journal models.Journal
	switch header.Version {
	case 1:
		err = StrictJSON([]byte(env.Payload), &journal)
	case 2:
		var initialization models.InitializationJournal
		err = StrictJSON([]byte(env.Payload), &initialization)
		journal = initialization.Journal
		journal.Initialization = true
		journal.InitialClearCompleted = initialization.InitialClearCompleted
	default:
		return nil, models.Recovery("The synchronization journal is damaged or unsupported. Preserve it for manual recovery.")
	}
	if err != nil || journal.Version != 1 || journal.Plan.ValidateMappingIDs() != nil {
		return nil, models.Recovery("The synchronization journal is damaged or unsupported. Preserve it for manual recovery.")
	}
	return &journal, nil
}
func (s LocalSynchronizationJournalStore) Save(j *models.Journal) error {
	if j.Version != 1 || !j.Initialization && j.InitialClearCompleted || j.Plan.ValidateMappingIDs() != nil {
		return models.Recovery("Cannot serialize an invalid synchronization journal.")
	}
	var payload []byte
	var err error
	if j.Initialization {
		payload, err = json.Marshal(models.InitializationJournal{Version: 2, InitialClearCompleted: j.InitialClearCompleted, Journal: *j})
	} else {
		payload, err = json.Marshal(j)
	}
	if err != nil {
		return models.Recovery("Cannot serialize the synchronization journal.")
	}
	data, err := json.Marshal(models.JournalEnvelope{Payload: string(payload), SHA256: hashPayload(string(payload))})
	if err != nil {
		return err
	}
	if len(data) > 128*1024*1024 {
		return models.Recovery("The synchronization journal exceeds its size limit.")
	}
	return AtomicWrite(s.path(), data)
}
func (s LocalSynchronizationJournalStore) Delete() error {
	if err := os.Remove(s.path()); err != nil && !os.IsNotExist(err) {
		return models.Recovery("Cannot remove the completed synchronization journal.")
	}
	return syncDirectory(filepath.Dir(s.path()))
}
func hashPayload(payload string) string {
	h := sha256.Sum256([]byte(payload))
	return strings.ToUpper(hex.EncodeToString(h[:]))
}
