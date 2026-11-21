package interfaces

import (
	"raindrop-floccus-sync/internal/models"
)

type ISynchronizationComparer interface {
	Compare(models.State, models.XbelDocument, []models.Collection, []models.RaindropBookmark) (models.Comparison, error)
	CompareRecovered(models.State, models.XbelDocument, []models.Collection, []models.RaindropBookmark, *models.Plan, *models.XbelDocument) (models.Comparison, error)
}
