package interfaces

import (
	"context"

	"raindrop-floccus-sync/internal/models"
)

type ICommandRunner interface {
	Run(context.Context, string, []string, string, map[string]string) (models.CommandResult, error)
}
