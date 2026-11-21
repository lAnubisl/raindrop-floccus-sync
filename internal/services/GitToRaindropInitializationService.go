package services

import (
	"context"

	"raindrop-floccus-sync/internal/helpers"
	"raindrop-floccus-sync/internal/interfaces"
	"raindrop-floccus-sync/internal/models"
)

type GitToRaindropInitializationService struct{ Raindrop interfaces.IRaindropClient }

func (s GitToRaindropInitializationService) CreateJournal(ctx context.Context, revision string, doc models.XbelDocument, content string) (*models.Journal, error) {
	source, err := CreateXbelSource(models.State{}, doc)
	if err != nil {
		return nil, err
	}
	if err = helpers.ValidateRaindropInputs(source.Tree); err != nil {
		return nil, err
	}
	collections, err := s.Raindrop.Collections(ctx)
	if err != nil {
		return nil, err
	}
	bookmarks, err := s.Raindrop.Bookmarks(ctx)
	if err != nil {
		return nil, err
	}
	if err = ValidateRaindropSnapshot(collections, bookmarks); err != nil {
		return nil, err
	}
	plan := models.Plan{XbelTree: source.Tree, RaindropTree: helpers.CanonicalTree(source.Tree), Folders: []models.PendingFolderMapping{}, Bookmarks: []models.PendingBookmarkMapping{}, XbelContent: content}
	for _, f := range source.Tree.Folders {
		plan.Folders = append(plan.Folders, models.PendingFolderMapping{StableID: f.ID, XbelID: source.FolderIDs[f.ID]})
	}
	for _, b := range source.Tree.Bookmarks {
		plan.Bookmarks = append(plan.Bookmarks, models.PendingBookmarkMapping{StableID: b.ID, XbelID: source.BookmarkIDs[b.ID]})
	}
	return &models.Journal{Version: 1, Initialization: true, BaseRevision: revision, SourceXbelContent: content, Plan: plan, ExpectedCollections: collections, ExpectedBookmarks: bookmarks}, nil
}
