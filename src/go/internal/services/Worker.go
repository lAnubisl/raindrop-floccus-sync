package services

import (
	"context"
	"errors"

	"raindrop-floccus-sync/internal/interfaces"
	"raindrop-floccus-sync/internal/models"
)

type Worker struct {
	Synchronization interfaces.ISynchronizationService
	Logger          interfaces.ILogger
}

// Run performs one synchronization attempt. The caller owns scheduling and retries.
func (w Worker) Run(ctx context.Context) error {
	err := w.Synchronization.Synchronize(ctx)
	if err == nil {
		w.Logger.Info("Synchronization run completed.")
		return nil
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		w.Logger.Warning("Synchronization interrupted.")
		return errors.New("synchronization interrupted")
	}
	message := "Synchronization failed unexpectedly."
	var failure *models.Failure
	if errors.As(err, &failure) {
		message = failure.Message
	}
	w.Logger.Error(message)
	return errors.New("synchronization failed")
}
