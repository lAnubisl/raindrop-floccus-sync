package services

import (
	"strings"

	"raindrop-floccus-sync/internal/helpers"
	"raindrop-floccus-sync/internal/models"
)

type ThreeWaySynchronizationComparer struct{}

func (s ThreeWaySynchronizationComparer) Compare(state models.State, doc models.XbelDocument, collections []models.Collection, bookmarks []models.RaindropBookmark) (models.Comparison, error) {
	return s.CompareRecovered(state, doc, collections, bookmarks, nil, nil)
}
func (ThreeWaySynchronizationComparer) CompareRecovered(state models.State, doc models.XbelDocument, collections []models.Collection, bookmarks []models.RaindropBookmark, pending *models.Plan, previousSource *models.XbelDocument) (models.Comparison, error) {
	var comparison models.Comparison
	if err := helpers.ValidateState(state); err != nil {
		return comparison, models.Fatal("Invalid synchronization baseline.")
	}
	if err := ValidateRaindropSnapshot(collections, bookmarks); err != nil {
		return comparison, err
	}
	identityX, identityR := recoveredIdentities(state, pending, previousSource)
	x, err := CreateXbelSource(identityX, doc)
	if err != nil {
		return comparison, err
	}
	r, err := CreateRaindropSource(identityR, collections, bookmarks)
	if err != nil {
		return comparison, err
	}
	return models.Comparison{State: state, Xbel: x, Raindrop: r, Changed: !helpers.EqualTree(state.XbelSnapshot, x.Tree) || !helpers.EqualTree(state.RaindropSnapshot, r.Tree)}, nil
}

// Only source-established XBEL IDs may link a pending entity to a later Git tree.
// IDs allocated for Raindrop additions have not yet been observed by Floccus and can collide.
func recoveredIdentities(state models.State, pending *models.Plan, source *models.XbelDocument) (models.State, models.State) {
	if pending == nil || source == nil {
		return state, state
	}
	establishedF, establishedB := map[int64]bool{}, map[int64]bool{}
	var index func([]models.XbelItem)
	index = func(items []models.XbelItem) {
		for _, item := range items {
			if item.IsFolder {
				establishedF[item.ID] = true
				index(item.Children)
			} else {
				establishedB[item.ID] = true
			}
		}
	}
	index(source.Items)
	xf, rf := map[string]models.FolderMapping{}, map[string]models.FolderMapping{}
	xb, rb := map[string]models.BookmarkMapping{}, map[string]models.BookmarkMapping{}
	for _, m := range state.FolderMappings {
		xf[m.StableID] = m
		rf[m.StableID] = m
	}
	for _, m := range state.BookmarkMappings {
		xb[m.StableID] = m
		rb[m.StableID] = m
	}
	for _, m := range pending.Folders {
		if m.RaindropID != nil {
			confirmed := models.FolderMapping{StableID: m.StableID, XbelID: m.XbelID, RaindropID: *m.RaindropID}
			rf[m.StableID] = confirmed
			if establishedF[m.XbelID] {
				xf[m.StableID] = confirmed
			}
		}
	}
	for _, m := range pending.Bookmarks {
		if m.RaindropID != nil {
			confirmed := models.BookmarkMapping{StableID: m.StableID, XbelID: m.XbelID, RaindropID: *m.RaindropID}
			rb[m.StableID] = confirmed
			if establishedB[m.XbelID] {
				xb[m.StableID] = confirmed
			}
		}
	}
	x, r := state, state
	x.FolderMappings = []models.FolderMapping{}
	x.BookmarkMappings = []models.BookmarkMapping{}
	r.FolderMappings = []models.FolderMapping{}
	r.BookmarkMappings = []models.BookmarkMapping{}
	for _, id := range sortedKeys(xf) {
		x.FolderMappings = append(x.FolderMappings, xf[id])
	}
	for _, id := range sortedKeys(xb) {
		x.BookmarkMappings = append(x.BookmarkMappings, xb[id])
	}
	for _, id := range sortedKeys(rf) {
		r.FolderMappings = append(r.FolderMappings, rf[id])
	}
	for _, id := range sortedKeys(rb) {
		r.BookmarkMappings = append(r.BookmarkMappings, rb[id])
	}
	return x, r
}
func newSource() models.SourceTree {
	return models.SourceTree{Tree: models.EmptyTree(), FolderIDs: map[string]int64{}, BookmarkIDs: map[string]int64{}}
}
func CreateXbelSource(state models.State, doc models.XbelDocument) (models.SourceTree, error) {
	out := newSource()
	folders, bookmarks := map[int64]string{}, map[int64]string{}
	for _, m := range state.FolderMappings {
		folders[m.XbelID] = m.StableID
	}
	for _, m := range state.BookmarkMappings {
		bookmarks[m.XbelID] = m.StableID
	}
	var add func([]models.XbelItem, *string) error
	add = func(items []models.XbelItem, parent *string) error {
		for _, item := range items {
			if item.IsFolder {
				if bookmarks[item.ID] != "" {
					return models.Fatal("An existing XBEL bookmark ID was reused for a folder.")
				}
				id := folders[item.ID]
				if id == "" {
					id = helpers.NewStableID()
				}
				out.FolderIDs[id] = item.ID
				out.Tree.Folders = append(out.Tree.Folders, models.Folder{ID: id, ParentID: parent, Title: item.Title})
				if err := add(item.Children, &id); err != nil {
					return err
				}
			} else {
				if folders[item.ID] != "" {
					return models.Fatal("An existing XBEL folder ID was reused for a bookmark.")
				}
				id := bookmarks[item.ID]
				if id == "" {
					id = helpers.NewStableID()
				}
				out.BookmarkIDs[id] = item.ID
				out.Tree.Bookmarks = append(out.Tree.Bookmarks, models.Bookmark{ID: id, ParentID: parent, Title: item.Title, URL: item.URL})
			}
		}
		return nil
	}
	err := add(doc.Items, nil)
	out.Tree = helpers.CanonicalTree(out.Tree)
	return out, err
}
func CreateRaindropSource(state models.State, collections []models.Collection, bookmarks []models.RaindropBookmark) (models.SourceTree, error) {
	out := newSource()
	knownF, knownB := map[int64]string{}, map[int64]string{}
	for _, m := range state.FolderMappings {
		knownF[m.RaindropID] = m.StableID
	}
	for _, m := range state.BookmarkMappings {
		knownB[m.RaindropID] = m.StableID
	}
	current := map[int64]string{}
	for _, c := range collections {
		id := knownF[c.ID]
		if id == "" {
			id = helpers.NewStableID()
		}
		current[c.ID] = id
		out.FolderIDs[id] = c.ID
	}
	for _, c := range collections {
		var parent *string
		if c.ParentID != nil {
			id, ok := current[*c.ParentID]
			if !ok {
				return out, models.Recovery("A collection parent is missing.")
			}
			parent = &id
		}
		out.Tree.Folders = append(out.Tree.Folders, models.Folder{ID: current[c.ID], ParentID: parent, Title: c.Title})
	}
	for _, b := range bookmarks {
		id := knownB[b.ID]
		if id == "" {
			id = helpers.NewStableID()
		}
		var parent *string
		if b.CollectionID != -1 {
			p, ok := current[b.CollectionID]
			if !ok {
				return out, models.Recovery("A bookmark collection is missing.")
			}
			parent = &p
		}
		out.BookmarkIDs[id] = b.ID
		out.Tree.Bookmarks = append(out.Tree.Bookmarks, models.Bookmark{ID: id, ParentID: parent, Title: b.Title, URL: b.Link})
	}
	out.Tree = helpers.CanonicalTree(out.Tree)
	return out, nil
}
func ValidateRaindropSnapshot(collections []models.Collection, bookmarks []models.RaindropBookmark) error {
	bad := func() error {
		return &models.Failure{Message: "The active Raindrop snapshot is incomplete or inconsistent.", Transient: true}
	}
	folders := map[int64]models.Collection{}
	for _, c := range collections {
		if _, ok := folders[c.ID]; c.ID <= 0 || ok {
			return bad()
		}
		folders[c.ID] = c
	}
	for _, c := range collections {
		visited := map[int64]bool{}
		current := c.ID
		for depth := 0; ; depth++ {
			f, ok := folders[current]
			if !ok || depth >= 128 || visited[current] {
				return bad()
			}
			visited[current] = true
			if f.ParentID == nil {
				break
			}
			current = *f.ParentID
		}
	}
	seen := map[int64]bool{}
	for _, b := range bookmarks {
		if b.ID <= 0 || seen[b.ID] || strings.TrimSpace(b.Link) == "" {
			return bad()
		}
		seen[b.ID] = true
		if b.CollectionID != -1 {
			if _, ok := folders[b.CollectionID]; !ok {
				return bad()
			}
		}
	}
	return nil
}
