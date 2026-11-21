package services

import (
	"context"
	"fmt"
	"math"
	"sync"

	"raindrop-floccus-sync/internal/helpers"
	"raindrop-floccus-sync/internal/interfaces"
	"raindrop-floccus-sync/internal/models"
)

type BidirectionalSynchronizationService struct {
	Git            interfaces.IGitRepositoryClient
	Files          interfaces.ISynchronizationFileStore
	Journals       interfaces.ISynchronizationJournalStore
	Initialization interfaces.IInitialSynchronizationService
	Comparer       interfaces.ISynchronizationComparer
	Planner        interfaces.ISynchronizationPlanner
	States         interfaces.ISynchronizationStateSerializer
	Xbel           interfaces.IXbelDocumentSerializer
	Raindrop       interfaces.IRaindropClient
	Applier        interfaces.IRaindropPlanApplier
	Logger         interfaces.ILogger
	cycleLock      sync.Mutex
}

func (s *BidirectionalSynchronizationService) Synchronize(ctx context.Context) error {
	s.cycleLock.Lock()
	defer s.cycleLock.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.Git.Initialize(ctx); err != nil {
		return err
	}
	j, err := s.Journals.Read()
	if err != nil {
		return err
	}
	if j != nil {
		if err = s.validateJournal(j); err != nil {
			return err
		}
		if j.InFlightOperation != nil {
			return models.Recovery("A Raindrop write has no durably confirmed response. Preserve the journal; automatic replay is disabled.")
		}
	}
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		refreshed, err := s.Git.Refresh(ctx)
		if err != nil {
			return err
		}
		if !refreshed {
			if j == nil || j.FinalStateContent == nil {
				return models.Recovery("Git cannot fast-forward safely without a prepared synchronization state.")
			}
			if err = s.Git.Commit(ctx); err != nil {
				return err
			}
			if err = s.Git.RestoreRemote(ctx, j.BaseRevision); err != nil {
				return err
			}
		}
		if j == nil || !refreshed {
			j, err = s.createJournal(ctx, j)
			if err != nil {
				return err
			}
			if j == nil {
				return nil
			}
		}
		matches, err := s.sourceMatches(ctx, j)
		if err != nil {
			return err
		}
		if !matches {
			s.Logger.Warning("Git changed during synchronization; recalculating from the latest revision.")
			j, err = s.createJournal(ctx, j)
			if err != nil {
				return err
			}
			if j == nil {
				return nil
			}
			continue
		}
		if err = s.Applier.Verify(ctx, j); err != nil {
			return err
		}
		if j.FinalStateContent == nil {
			if err = s.Applier.Apply(ctx, j); err != nil {
				return err
			}
			if err = s.Applier.Verify(ctx, j); err != nil {
				return err
			}
			state, err := s.stateFromJournal(j, false)
			if err != nil {
				return err
			}
			observed, err := CreateRaindropSource(state, j.ExpectedCollections, j.ExpectedBookmarks)
			if err != nil {
				return err
			}
			if !helpers.EqualTree(observed.Tree, state.RaindropSnapshot) {
				return models.Recovery("The verified Raindrop snapshot differs from the completed plan.")
			}
			refreshed, err = s.Git.Refresh(ctx)
			if err != nil {
				return err
			}
			matches, err = s.sourceMatches(ctx, j)
			if err != nil {
				return err
			}
			if !refreshed || !matches {
				j, err = s.createJournal(ctx, j)
				if err != nil {
					return err
				}
				if j == nil {
					return nil
				}
				continue
			}
			final, err := s.States.Serialize(state)
			if err != nil {
				return err
			}
			j.FinalStateContent = &final
			if err = s.Journals.Save(j); err != nil {
				return err
			}
		}
		success, err := s.finalize(ctx, j)
		if err != nil {
			return err
		}
		if success {
			s.Logger.Info(fmt.Sprintf("Synchronization completed: %d Raindrop write operation(s).", j.AppliedOperations))
			return nil
		}
		if err = s.Git.RestoreRemote(ctx, j.BaseRevision); err != nil {
			return err
		}
		j, err = s.createJournal(ctx, j)
		if err != nil {
			return err
		}
		if j == nil {
			return nil
		}
	}
}
func (s *BidirectionalSynchronizationService) createJournal(ctx context.Context, previous *models.Journal) (*models.Journal, error) {
	if previous != nil {
		if err := s.Applier.Verify(ctx, previous); err != nil {
			return nil, err
		}
	}
	content, err := s.Files.ReadState()
	if err != nil {
		return nil, err
	}
	source, err := s.Files.ReadXbel()
	if err != nil {
		return nil, err
	}
	doc, err := s.Xbel.Parse(source)
	if err != nil {
		return nil, err
	}
	revision, err := s.Git.Revision(ctx)
	if err != nil {
		return nil, err
	}
	var j *models.Journal
	if content == nil {
		if previous != nil && !previous.Initialization {
			return nil, models.Recovery("The initialized synchronization state disappeared.")
		}
		j, err = s.Initialization.CreateJournal(ctx, revision, doc, source)
		if err != nil {
			return nil, err
		}
	} else {
		baseline, err := s.States.Parse(*content)
		if err != nil {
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
		var pending *models.Plan
		var previousSource *models.XbelDocument
		if previous != nil {
			pending = &previous.Plan
			parsedSource, err := s.Xbel.Parse(previous.SourceXbelContent)
			if err != nil {
				return nil, err
			}
			previousSource = &parsedSource
		}
		comparison, err := s.Comparer.CompareRecovered(baseline, doc, collections, bookmarks, pending, previousSource)
		if err != nil {
			return nil, err
		}
		if !comparison.Changed {
			if previous != nil {
				if err = s.Journals.Delete(); err != nil {
					return nil, err
				}
			}
			return nil, nil
		}
		plan, err := s.Planner.CreatePlan(comparison, doc, source)
		if err != nil {
			return nil, err
		}
		j = &models.Journal{Version: 1, BaseRevision: revision, BaseStateContent: *content, SourceXbelContent: source, Plan: plan, ExpectedCollections: collections, ExpectedBookmarks: bookmarks}
	}
	if err = s.validateJournal(j); err != nil {
		return nil, err
	}
	if err = s.Journals.Save(j); err != nil {
		return nil, err
	}
	s.Logger.Info(fmt.Sprintf("Synchronization plan prepared for %d folder(s) and %d bookmark(s); conflicting changes use Git priority.", len(j.Plan.Folders), len(j.Plan.Bookmarks)))
	return j, nil
}
func (s *BidirectionalSynchronizationService) sourceMatches(ctx context.Context, j *models.Journal) (bool, error) {
	revision, err := s.Git.Revision(ctx)
	if err != nil {
		return false, err
	}
	source, err := s.Files.ReadXbel()
	if err != nil {
		return false, err
	}
	state, err := s.Files.ReadState()
	if err != nil {
		return false, err
	}
	currentState := ""
	if state != nil {
		currentState = *state
	}
	if j.FinalStateContent == nil {
		return revision == j.BaseRevision && source == j.SourceXbelContent && currentState == j.BaseStateContent, nil
	}
	if (source != j.SourceXbelContent && source != j.Plan.XbelContent) || (currentState != j.BaseStateContent && currentState != *j.FinalStateContent) {
		return false, nil
	}
	if revision == j.BaseRevision {
		return true, nil
	}
	return s.Git.IsSynchronizationCommit(ctx, j.BaseRevision)
}
func (s *BidirectionalSynchronizationService) finalize(ctx context.Context, j *models.Journal) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	compatible, err := s.sourceMatches(ctx, j)
	if err != nil {
		return false, err
	}
	if !compatible {
		return false, models.Recovery("Synchronization files changed during finalization.")
	}
	// The prepared journal makes either partial atomic replacement recoverable.
	source, err := s.Files.ReadXbel()
	if err != nil {
		return false, err
	}
	if source != j.Plan.XbelContent {
		if err = s.Files.WriteXbel(j.Plan.XbelContent); err != nil {
			return false, err
		}
	}
	current, err := s.Files.ReadState()
	if err != nil {
		return false, err
	}
	if current == nil || *current != *j.FinalStateContent {
		if err = s.Files.WriteState(*j.FinalStateContent); err != nil {
			return false, err
		}
	}
	if err = s.Git.Commit(ctx); err != nil {
		return false, err
	}
	pushed, err := s.Git.Push(ctx, j.BaseRevision)
	if err != nil || !pushed {
		return false, err
	}
	if err = s.Journals.Delete(); err != nil {
		return false, err
	}
	return true, nil
}
func (s *BidirectionalSynchronizationService) stateFromJournal(j *models.Journal, temporary bool) (models.State, error) {
	generation := int64(1)
	if !j.Initialization {
		base, err := s.States.Parse(j.BaseStateContent)
		if err != nil {
			return models.State{}, err
		}
		if base.Generation == math.MaxInt64 {
			return models.State{}, models.Recovery("Synchronization generation is exhausted.")
		}
		generation = base.Generation + 1
	}
	state := models.State{SchemaVersion: 1, Generation: generation, InitializationCompleted: true, XbelSnapshot: j.Plan.XbelTree, RaindropSnapshot: j.Plan.RaindropTree, FolderMappings: []models.FolderMapping{}, BookmarkMappings: []models.BookmarkMapping{}}
	if err := j.Plan.ValidateMappingIDs(); err != nil {
		return state, models.Recovery("The synchronization plan has an invalid confirmed identity.")
	}
	for _, m := range j.Plan.Folders {
		id := int64(0)
		if m.RaindropID != nil {
			id = *m.RaindropID
		}
		state.FolderMappings = append(state.FolderMappings, models.FolderMapping{StableID: m.StableID, XbelID: m.XbelID, RaindropID: id})
	}
	for _, m := range j.Plan.Bookmarks {
		id := int64(0)
		if m.RaindropID != nil {
			id = *m.RaindropID
		}
		state.BookmarkMappings = append(state.BookmarkMappings, models.BookmarkMapping{StableID: m.StableID, XbelID: m.XbelID, RaindropID: id})
	}
	usedF, usedB := map[int64]bool{}, map[int64]bool{}
	for _, m := range state.FolderMappings {
		usedF[m.RaindropID] = true
	}
	for _, m := range state.BookmarkMappings {
		usedB[m.RaindropID] = true
	}
	next := func(used map[int64]bool) int64 {
		for id := int64(1); ; id++ {
			if !used[id] {
				used[id] = true
				return id
			}
		}
	}
	for i := range state.FolderMappings {
		if state.FolderMappings[i].RaindropID == 0 {
			if !temporary {
				return state, models.Recovery("A folder has no confirmed Raindrop identity.")
			}
			state.FolderMappings[i].RaindropID = next(usedF)
		}
	}
	for i := range state.BookmarkMappings {
		if state.BookmarkMappings[i].RaindropID == 0 {
			if !temporary {
				return state, models.Recovery("A bookmark has no confirmed Raindrop identity.")
			}
			state.BookmarkMappings[i].RaindropID = next(usedB)
		}
	}
	if err := helpers.ValidateState(state); err != nil {
		return state, models.Recovery("The synchronization plan cannot produce a valid state.")
	}
	return state, nil
}
func (s *BidirectionalSynchronizationService) validateJournal(j *models.Journal) error {
	bad := func() error {
		return models.Recovery("The synchronization journal is inconsistent. Preserve it for manual recovery.")
	}
	if j.Version != 1 || !j.Initialization && j.InitialClearCompleted || j.BaseRevision == "" || j.AppliedOperations < 0 || j.ExpectedCollections == nil || j.ExpectedBookmarks == nil {
		return bad()
	}
	if j.Initialization && j.BaseStateContent != "" {
		return bad()
	}
	if _, err := s.Xbel.Parse(j.SourceXbelContent); err != nil {
		return bad()
	}
	if err := ValidateRaindropSnapshot(j.ExpectedCollections, j.ExpectedBookmarks); err != nil {
		return bad()
	}
	state, err := s.stateFromJournal(j, true)
	if err != nil {
		return bad()
	}
	if err = helpers.ValidateRaindropInputs(state.RaindropSnapshot); err != nil {
		return bad()
	}
	doc, err := s.Xbel.Parse(j.Plan.XbelContent)
	if err != nil {
		return bad()
	}
	x, err := CreateXbelSource(state, doc)
	if err != nil || !helpers.EqualTree(x.Tree, state.XbelSnapshot) {
		return bad()
	}
	if j.FinalStateContent != nil {
		expected, err := s.stateFromJournal(j, false)
		if err != nil {
			return bad()
		}
		serialized, err := s.States.Serialize(expected)
		if err != nil {
			return bad()
		}
		final, err := s.States.Parse(*j.FinalStateContent)
		if err != nil {
			return bad()
		}
		canonical, err := s.States.Serialize(final)
		if err != nil || serialized != canonical {
			return bad()
		}
	}
	return nil
}
