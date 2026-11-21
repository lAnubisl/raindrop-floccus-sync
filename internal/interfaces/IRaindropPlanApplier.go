package interfaces

import (
	"context"

	"raindrop-floccus-sync/internal/models"
)

type IRaindropPlanApplier interface {
	Apply(context.Context, *models.Journal) error
	Verify(context.Context, *models.Journal) error
}
