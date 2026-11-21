package services

import (
	"context"
	"fmt"
	"slices"
	"time"

	"raindrop-floccus-sync/internal/helpers"
	"raindrop-floccus-sync/internal/interfaces"
	"raindrop-floccus-sync/internal/models"
)

// RaindropPlanApplier keeps all per-cycle state in the explicit journal argument.
type RaindropPlanApplier struct {
	Raindrop interfaces.IRaindropClient
	Journals interfaces.ISynchronizationJournalStore
	Logger   interfaces.ILogger
}

func (s RaindropPlanApplier) Verify(ctx context.Context, j *models.Journal) error {
	collections, err := s.Raindrop.Collections(ctx)
	if err != nil {
		return err
	}
	bookmarks, err := s.Raindrop.Bookmarks(ctx)
	if err != nil {
		return err
	}
	if !sameRaindropSnapshot(collections, bookmarks, j.ExpectedCollections, j.ExpectedBookmarks) {
		return models.Recovery("Raindrop changed outside the confirmed operations. Preserve the journal for reconciliation.")
	}
	return nil
}
func sameRaindropSnapshot(a []models.Collection, b []models.RaindropBookmark, c []models.Collection, d []models.RaindropBookmark) bool {
	if len(a) != len(c) || len(b) != len(d) {
		return false
	}
	fm := map[int64]models.Collection{}
	bm := map[int64]models.RaindropBookmark{}
	for _, v := range c {
		fm[v.ID] = v
	}
	for _, v := range d {
		bm[v.ID] = v
	}
	for _, v := range a {
		w, ok := fm[v.ID]
		if !ok || v.Title != w.Title || !helpers.EqualParent(v.ParentID, w.ParentID) {
			return false
		}
	}
	for _, v := range b {
		w, ok := bm[v.ID]
		if !ok || v != w {
			return false
		}
	}
	return true
}
func journalMutation[T any](ctx context.Context, j *models.Journal, store interfaces.ISynchronizationJournalStore, logger interfaces.ILogger, operation string, write func(context.Context) (T, error), accept func(T) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	j.InFlightOperation = &operation
	if err := store.Save(j); err != nil {
		return err
	}
	// The intent is durable. Finish the request and confirmation independently of shutdown.
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	result, err := write(bounded)
	if err != nil {
		return err
	}
	if err = accept(result); err != nil {
		return err
	}
	j.InFlightOperation = nil
	j.AppliedOperations++
	if err = store.Save(j); err != nil {
		return models.Recovery("A confirmed write could not be journaled. Automatic replay is disabled.")
	}
	logger.Info("Confirmed Raindrop operation: " + operation + ".")
	return nil
}
func (s RaindropPlanApplier) Apply(ctx context.Context, j *models.Journal) error {
	if j.Initialization && !j.InitialClearCompleted {
		if err := s.clearInitial(ctx, j); err != nil {
			return err
		}
	}
	if err := s.detachCollections(ctx, j); err != nil {
		return err
	}
	if err := s.applyCollections(ctx, j); err != nil {
		return err
	}
	if err := s.applyBookmarks(ctx, j); err != nil {
		return err
	}
	if err := s.trashObsoleteBookmarks(ctx, j, false); err != nil {
		return err
	}
	if err := s.deleteObsoleteCollections(ctx, j, false); err != nil {
		return err
	}
	return nil
}
func (s RaindropPlanApplier) clearInitial(ctx context.Context, j *models.Journal) error {
	s.Logger.Warning("Initial Git-to-Raindrop replacement is clearing active bookmarks and user collections.")
	if err := s.trashObsoleteBookmarks(ctx, j, true); err != nil {
		return err
	}
	if err := s.deleteObsoleteCollections(ctx, j, true); err != nil {
		return err
	}
	if err := s.Verify(ctx, j); err != nil {
		return err
	}
	if len(j.ExpectedCollections) != 0 || len(j.ExpectedBookmarks) != 0 {
		return models.Recovery("Initial account clearing was incomplete.")
	}
	j.InitialClearCompleted = true
	return s.Journals.Save(j)
}
func folderMapping(j *models.Journal, id string) *models.PendingFolderMapping {
	for i := range j.Plan.Folders {
		if j.Plan.Folders[i].StableID == id {
			return &j.Plan.Folders[i]
		}
	}
	return nil
}
func bookmarkMapping(j *models.Journal, id string) *models.PendingBookmarkMapping {
	for i := range j.Plan.Bookmarks {
		if j.Plan.Bookmarks[i].StableID == id {
			return &j.Plan.Bookmarks[i]
		}
	}
	return nil
}
func collectionIndex(j *models.Journal, id int64) int {
	for i, c := range j.ExpectedCollections {
		if c.ID == id {
			return i
		}
	}
	return -1
}
func bookmarkIndex(j *models.Journal, id int64) int {
	for i, b := range j.ExpectedBookmarks {
		if b.ID == id {
			return i
		}
	}
	return -1
}
func resolveParent(j *models.Journal, parent *string) (*int64, error) {
	if parent == nil {
		return nil, nil
	}
	m := folderMapping(j, *parent)
	if m == nil || m.RaindropID == nil {
		return nil, models.Recovery("A required parent collection has not been confirmed.")
	}
	return m.RaindropID, nil
}
func (s RaindropPlanApplier) saveCollection(ctx context.Context, j *models.Journal, mapping *models.PendingFolderMapping, id int64, title string, parent *int64, updateTarget bool) error {
	return journalMutation(ctx, j, s.Journals, s.Logger, "save collection", func(bounded context.Context) (models.Collection, error) {
		return s.Raindrop.SaveCollection(bounded, id, title, parent)
	}, func(result models.Collection) error {
		index := collectionIndex(j, result.ID)
		if result.ID <= 0 || id > 0 && result.ID != id || id == 0 && index >= 0 || !helpers.EqualParent(parent, result.ParentID) {
			return models.Recovery("The collection write returned an ambiguous identity or parent.")
		}
		if id > 0 && index < 0 {
			return models.Recovery("The updated collection was not in the expected snapshot.")
		}
		if index < 0 {
			j.ExpectedCollections = append(j.ExpectedCollections, result)
		} else {
			j.ExpectedCollections[index] = result
		}
		if mapping != nil {
			mapping.RaindropID = &result.ID
			if updateTarget {
				for i := range j.Plan.RaindropTree.Folders {
					if j.Plan.RaindropTree.Folders[i].ID == mapping.StableID {
						j.Plan.RaindropTree.Folders[i].Title = result.Title
					}
				}
			}
		}
		return nil
	})
}
func (s RaindropPlanApplier) detachCollections(ctx context.Context, j *models.Journal) error {
	wanted := map[int64]models.Folder{}
	for _, f := range j.Plan.RaindropTree.Folders {
		m := folderMapping(j, f.ID)
		if m.RaindropID != nil {
			wanted[*m.RaindropID] = f
		}
	}
	for _, current := range slices.Clone(j.ExpectedCollections) {
		if current.ParentID == nil {
			continue
		}
		desired, retained := wanted[current.ID]
		var target *int64
		var err error
		if retained {
			target, err = resolveParent(j, desired.ParentID)
		}
		if !retained || err != nil || !helpers.EqualParent(current.ParentID, target) {
			if err := s.saveCollection(ctx, j, nil, current.ID, current.Title, nil, false); err != nil {
				return err
			}
		}
	}
	return nil
}
func (s RaindropPlanApplier) applyCollections(ctx context.Context, j *models.Journal) error {
	for _, desired := range helpers.OrderFolders(j.Plan.RaindropTree) {
		m := folderMapping(j, desired.ID)
		parent, err := resolveParent(j, desired.ParentID)
		if err != nil {
			return err
		}
		if m.RaindropID != nil {
			index := collectionIndex(j, *m.RaindropID)
			if index < 0 {
				return models.Recovery("A retained collection disappeared.")
			}
			current := j.ExpectedCollections[index]
			if current.Title == desired.Title && helpers.EqualParent(current.ParentID, parent) {
				continue
			}
		}
		id := int64(0)
		if m.RaindropID != nil {
			id = *m.RaindropID
		}
		if err = s.saveCollection(ctx, j, m, id, desired.Title, parent, true); err != nil {
			return err
		}
	}
	return nil
}
func (s RaindropPlanApplier) applyBookmarks(ctx context.Context, j *models.Journal) error {
	for _, desired := range j.Plan.RaindropTree.Bookmarks {
		m := bookmarkMapping(j, desired.ID)
		parent, err := resolveParent(j, desired.ParentID)
		if err != nil {
			return err
		}
		collection := int64(-1)
		if parent != nil {
			collection = *parent
		}
		if m.RaindropID != nil {
			index := bookmarkIndex(j, *m.RaindropID)
			if index < 0 {
				return models.Recovery("A retained bookmark disappeared.")
			}
			current := j.ExpectedBookmarks[index]
			if current.Title == desired.Title && current.Link == desired.URL && current.CollectionID == collection {
				continue
			}
		}
		id := int64(0)
		if m.RaindropID != nil {
			id = *m.RaindropID
		}
		err = journalMutation(ctx, j, s.Journals, s.Logger, "save bookmark", func(bounded context.Context) (models.RaindropBookmark, error) {
			return s.Raindrop.SaveBookmark(bounded, id, desired.Title, desired.URL, collection)
		}, func(result models.RaindropBookmark) error {
			index := bookmarkIndex(j, result.ID)
			if result.ID <= 0 || id > 0 && result.ID != id || id == 0 && index >= 0 || result.CollectionID != collection {
				return models.Recovery("The bookmark write returned an ambiguous identity or collection.")
			}
			if id > 0 && index < 0 {
				return models.Recovery("The updated bookmark was not in the expected snapshot.")
			}
			if index < 0 {
				j.ExpectedBookmarks = append(j.ExpectedBookmarks, result)
			} else {
				j.ExpectedBookmarks[index] = result
			}
			m.RaindropID = &result.ID
			for i := range j.Plan.RaindropTree.Bookmarks {
				if j.Plan.RaindropTree.Bookmarks[i].ID == desired.ID {
					j.Plan.RaindropTree.Bookmarks[i].Title = result.Title
					j.Plan.RaindropTree.Bookmarks[i].URL = result.Link
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
func (s RaindropPlanApplier) trashObsoleteBookmarks(ctx context.Context, j *models.Journal, all bool) error {
	retained := map[int64]bool{}
	if !all {
		for _, m := range j.Plan.Bookmarks {
			if m.RaindropID != nil {
				retained[*m.RaindropID] = true
			}
		}
	}
	groups := map[int64][]int64{}
	for _, b := range j.ExpectedBookmarks {
		if !retained[b.ID] {
			groups[b.CollectionID] = append(groups[b.CollectionID], b.ID)
		}
	}
	collections := make([]int64, 0, len(groups))
	for id := range groups {
		collections = append(collections, id)
	}
	slices.Sort(collections)
	for _, collection := range collections {
		ids := groups[collection]
		for offset := 0; offset < len(ids); offset += 100 {
			batch := ids[offset:min(offset+100, len(ids))]
			err := journalMutation(ctx, j, s.Journals, s.Logger, "trash bookmarks", func(bounded context.Context) (bool, error) {
				return true, s.Raindrop.TrashBookmarks(bounded, collection, batch)
			}, func(bool) error {
				gone := map[int64]bool{}
				for _, id := range batch {
					gone[id] = true
				}
				j.ExpectedBookmarks = slices.DeleteFunc(j.ExpectedBookmarks, func(b models.RaindropBookmark) bool { return gone[b.ID] })
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}
func (s RaindropPlanApplier) deleteObsoleteCollections(ctx context.Context, j *models.Journal, all bool) error {
	retained := map[int64]bool{}
	if !all {
		for _, m := range j.Plan.Folders {
			if m.RaindropID != nil {
				retained[*m.RaindropID] = true
			}
		}
	}
	for {
		obsolete := []models.Collection{}
		for _, c := range j.ExpectedCollections {
			if !retained[c.ID] {
				obsolete = append(obsolete, c)
			}
		}
		if len(obsolete) == 0 {
			return nil
		}
		slices.SortFunc(obsolete, func(a, b models.Collection) int {
			if a.ID < b.ID {
				return -1
			}
			if a.ID > b.ID {
				return 1
			}
			return 0
		})
		removed := false
		for _, c := range obsolete {
			hasChild := false
			for _, child := range j.ExpectedCollections {
				if child.ParentID != nil && *child.ParentID == c.ID {
					hasChild = true
					break
				}
			}
			if hasChild {
				continue
			}
			for _, b := range j.ExpectedBookmarks {
				if b.CollectionID == c.ID {
					return models.Recovery("Refusing to delete a collection that still contains a bookmark.")
				}
			}
			err := journalMutation(ctx, j, s.Journals, s.Logger, "delete collection", func(bounded context.Context) (bool, error) {
				return true, s.Raindrop.DeleteCollections(bounded, []int64{c.ID})
			}, func(bool) error {
				j.ExpectedCollections = slices.DeleteFunc(j.ExpectedCollections, func(v models.Collection) bool { return v.ID == c.ID })
				return nil
			})
			if err != nil {
				return err
			}
			removed = true
		}
		if !removed {
			return fmt.Errorf("cannot delete obsolete collections with unresolved children")
		}
	}
}
