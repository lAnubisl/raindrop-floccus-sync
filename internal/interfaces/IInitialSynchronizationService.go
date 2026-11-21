package interfaces

import (
	"context"

	"raindrop-floccus-sync/internal/models"
)

type IInitialSynchronizationService interface {
	CreateJournal(context.Context, string, models.XbelDocument, string) (*models.Journal, error)
}
