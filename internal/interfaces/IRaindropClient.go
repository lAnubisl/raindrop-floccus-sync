package interfaces

import (
	"context"

	"raindrop-floccus-sync/internal/models"
)

type IRaindropClient interface {
	Collections(context.Context) ([]models.Collection, error)
	Bookmarks(context.Context) ([]models.RaindropBookmark, error)
	SaveCollection(context.Context, int64, string, *int64) (models.Collection, error)
	SaveBookmark(context.Context, int64, string, string, int64) (models.RaindropBookmark, error)
	TrashBookmarks(context.Context, int64, []int64) error
	DeleteCollections(context.Context, []int64) error
}
