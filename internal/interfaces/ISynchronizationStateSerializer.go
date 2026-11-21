package interfaces

import (
	"raindrop-floccus-sync/internal/models"
)

type ISynchronizationStateSerializer interface {
	Parse(string) (models.State, error)
	Serialize(models.State) (string, error)
}
