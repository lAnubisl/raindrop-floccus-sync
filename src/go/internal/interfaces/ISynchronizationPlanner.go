package interfaces

import (
	"raindrop-floccus-sync/internal/models"
)

type ISynchronizationPlanner interface {
	CreatePlan(models.Comparison, models.XbelDocument, string) (models.Plan, error)
}
