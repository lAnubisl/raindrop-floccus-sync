package helpers

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"raindrop-floccus-sync/internal/models"
)

type VersionedSynchronizationStateSerializer struct{}

func (VersionedSynchronizationStateSerializer) Parse(content string) (models.State, error) {
	var state models.State
	if len(content) > 16*1024*1024 || StrictJSON([]byte(content), &state) != nil {
		return state, models.Fatal("The synchronization state is invalid versioned JSON.")
	}
	if err := ValidateState(state); err != nil {
		return state, models.Fatal("The synchronization state is invalid: " + err.Error())
	}
	return state, nil
}
func (VersionedSynchronizationStateSerializer) Serialize(state models.State) (string, error) {
	if err := ValidateState(state); err != nil {
		return "", models.Fatal("Refusing to write invalid state: " + err.Error())
	}
	state.XbelSnapshot = CanonicalTree(state.XbelSnapshot)
	state.RaindropSnapshot = CanonicalTree(state.RaindropSnapshot)
	state.FolderMappings = slices.Clone(state.FolderMappings)
	state.BookmarkMappings = slices.Clone(state.BookmarkMappings)
	slices.SortFunc(state.FolderMappings, func(a, b models.FolderMapping) int { return strings.Compare(a.StableID, b.StableID) })
	slices.SortFunc(state.BookmarkMappings, func(a, b models.BookmarkMapping) int { return strings.Compare(a.StableID, b.StableID) })
	data, err := json.MarshalIndent(state, "", "  ")
	return string(data) + "\n", err
}
func ValidateState(s models.State) error {
	if s.SchemaVersion != 1 || s.Generation <= 0 || !s.InitializationCompleted {
		return fmt.Errorf("unsupported schema, generation or initialization status")
	}
	if err := ValidateTree(s.XbelSnapshot); err != nil {
		return err
	}
	if err := ValidateTree(s.RaindropSnapshot); err != nil {
		return err
	}
	xf, rf := FolderMap(s.XbelSnapshot), FolderMap(s.RaindropSnapshot)
	xb, rb := BookmarkMap(s.XbelSnapshot), BookmarkMap(s.RaindropSnapshot)
	if len(xf) != len(rf) || len(xb) != len(rb) {
		return fmt.Errorf("endpoint identities differ")
	}
	for id, f := range xf {
		r, ok := rf[id]
		if !ok || !EqualParent(f.ParentID, r.ParentID) {
			return fmt.Errorf("folder structure differs")
		}
	}
	for id, b := range xb {
		r, ok := rb[id]
		if !ok || !EqualParent(b.ParentID, r.ParentID) {
			return fmt.Errorf("bookmark structure differs")
		}
	}
	if s.FolderMappings == nil || s.BookmarkMappings == nil || len(s.FolderMappings) != len(xf) || len(s.BookmarkMappings) != len(xb) {
		return fmt.Errorf("incomplete mappings")
	}
	xids, fids, bids, stableF, stableB := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}, map[string]bool{}, map[string]bool{}
	for _, m := range s.FolderMappings {
		if _, ok := xf[m.StableID]; !ok || stableF[m.StableID] || xids[m.XbelID] || fids[m.RaindropID] || m.XbelID <= 0 || m.XbelID > MaximumFloccusID || m.RaindropID <= 0 {
			return fmt.Errorf("invalid folder mapping")
		}
		stableF[m.StableID] = true
		xids[m.XbelID] = true
		fids[m.RaindropID] = true
	}
	for _, m := range s.BookmarkMappings {
		if _, ok := xb[m.StableID]; !ok || stableB[m.StableID] || xids[m.XbelID] || bids[m.RaindropID] || m.XbelID <= 0 || m.XbelID > MaximumFloccusID || m.RaindropID <= 0 {
			return fmt.Errorf("invalid bookmark mapping")
		}
		stableB[m.StableID] = true
		xids[m.XbelID] = true
		bids[m.RaindropID] = true
	}
	return nil
}
