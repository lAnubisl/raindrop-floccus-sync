package interfaces

import (
	"raindrop-floccus-sync/internal/models"
)

type IConfigurationProvider interface {
	Read() (models.Configuration, error)
}
