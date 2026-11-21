package interfaces

import (
	"raindrop-floccus-sync/internal/models"
)

type ISynchronizationJournalStore interface {
	Read() (*models.Journal, error)
	Save(*models.Journal) error
	Delete() error
}
