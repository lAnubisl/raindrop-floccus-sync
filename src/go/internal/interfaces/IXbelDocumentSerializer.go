package interfaces

import (
	"raindrop-floccus-sync/internal/models"
)

type IXbelDocumentSerializer interface {
	Parse(string) (models.XbelDocument, error)
	Serialize(models.XbelDocument) (string, error)
}
