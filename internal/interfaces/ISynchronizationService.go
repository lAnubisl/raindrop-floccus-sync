package interfaces

import (
	"context"
)

type ISynchronizationService interface {
	Synchronize(context.Context) error
}
