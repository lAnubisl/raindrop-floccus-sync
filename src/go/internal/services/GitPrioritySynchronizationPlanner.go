package services

import (
	"cmp"
	"fmt"
	"slices"

	"raindrop-floccus-sync/internal/helpers"
	"raindrop-floccus-sync/internal/interfaces"
	"raindrop-floccus-sync/internal/models"
)

type GitPrioritySynchronizationPlanner struct {
	Xbel interfaces.IXbelDocumentSerializer
}

func (p GitPrioritySynchronizationPlanner) CreatePlan(c models.Comparison, doc models.XbelDocument, original string) (models.Plan, error) {
	xf, rf := selectEntities(helpers.FolderMap(c.State.XbelSnapshot), helpers.FolderMap(c.State.RaindropSnapshot), helpers.FolderMap(c.Xbel.Tree), helpers.FolderMap(c.Raindrop.Tree), helpers.EqualFolder)
	xb, rb := selectEntities(helpers.BookmarkMap(c.State.XbelSnapshot), helpers.BookmarkMap(c.State.RaindropSnapshot), helpers.BookmarkMap(c.Xbel.Tree), helpers.BookmarkMap(c.Raindrop.Tree), helpers.EqualBookmark)
	gitF, gitB := helpers.FolderMap(c.Xbel.Tree), helpers.BookmarkMap(c.Xbel.Tree)
	resolveMissingAncestors(gitF, gitB, xf, rf, xb, rb)
	if err := resolveInvalidAncestry(gitF, xf, rf); err != nil {
		return models.Plan{}, err
	}
	x, r := models.EmptyTree(), models.EmptyTree()
	for _, f := range xf {
		x.Folders = append(x.Folders, f)
	}
	for _, f := range rf {
		r.Folders = append(r.Folders, f)
	}
	for _, b := range xb {
		x.Bookmarks = append(x.Bookmarks, b)
	}
	for _, b := range rb {
		r.Bookmarks = append(r.Bookmarks, b)
	}
	x = helpers.CanonicalTree(x)
	r = helpers.CanonicalTree(r)
	if err := helpers.ValidateRaindropInputs(r); err != nil {
		return models.Plan{}, err
	}
	if err := helpers.ValidateTree(x); err != nil {
		return models.Plan{}, err
	}
	plan := models.Plan{XbelTree: x, RaindropTree: r, Folders: []models.PendingFolderMapping{}, Bookmarks: []models.PendingBookmarkMapping{}}
	highest := doc.HighestID
	for _, m := range c.State.FolderMappings {
		highest = max(highest, m.XbelID)
	}
	for _, m := range c.State.BookmarkMappings {
		highest = max(highest, m.XbelID)
	}
	next := func() (int64, error) {
		if highest >= helpers.MaximumFloccusID {
			return 0, models.Fatal("The Floccus ID space is exhausted.")
		}
		highest++
		return highest, nil
	}
	for _, f := range x.Folders {
		id := c.Xbel.FolderIDs[f.ID]
		if id == 0 {
			var err error
			id, err = next()
			if err != nil {
				return plan, err
			}
		}
		var raindropID *int64
		if sourceID, ok := c.Raindrop.FolderIDs[f.ID]; ok {
			raindropID = &sourceID
		}
		plan.Folders = append(plan.Folders, models.PendingFolderMapping{StableID: f.ID, XbelID: id, RaindropID: raindropID})
	}
	for _, b := range x.Bookmarks {
		id := c.Xbel.BookmarkIDs[b.ID]
		if id == 0 {
			var err error
			id, err = next()
			if err != nil {
				return plan, err
			}
		}
		var raindropID *int64
		if sourceID, ok := c.Raindrop.BookmarkIDs[b.ID]; ok {
			raindropID = &sourceID
		}
		plan.Bookmarks = append(plan.Bookmarks, models.PendingBookmarkMapping{StableID: b.ID, XbelID: id, RaindropID: raindropID})
	}
	if helpers.EqualTree(x, c.Xbel.Tree) {
		plan.XbelContent = original
		return plan, nil
	}
	content, err := p.Xbel.Serialize(BuildXbel(plan, doc, highest))
	plan.XbelContent = content
	return plan, err
}
func selectEntities[T any](oldX, oldR, x, r map[string]T, equal func(T, T) bool) (map[string]T, map[string]T) {
	keys := map[string]bool{}
	for _, m := range []map[string]T{oldX, oldR, x, r} {
		for id := range m {
			keys[id] = true
		}
	}
	ids := make([]string, 0, len(keys))
	for id := range keys {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	outX, outR := map[string]T{}, map[string]T{}
	for _, id := range ids {
		ox, hasOX := oldX[id]
		or, hasOR := oldR[id]
		vx, hasX := x[id]
		vr, hasR := r[id]
		changedX := hasOX != hasX || hasX && !equal(ox, vx)
		changedR := hasOR != hasR || hasR && !equal(or, vr)
		if changedX {
			if hasX {
				outX[id] = vx
				outR[id] = vx
			}
		} else if changedR {
			if hasR {
				outX[id] = vr
				outR[id] = vr
			}
		} else if hasX && hasR {
			outX[id] = vx
			outR[id] = vr
		}
	}
	return outX, outR
}
func resolveMissingAncestors(gitF map[string]models.Folder, gitB map[string]models.Bookmark, xf, rf map[string]models.Folder, xb, rb map[string]models.Bookmark) {
	for {
		changed := false
		for _, id := range sortedKeys(xf) {
			f := xf[id]
			if f.ParentID == nil {
				continue
			}
			if _, ok := xf[*f.ParentID]; ok {
				continue
			}
			if parent, ok := gitF[*f.ParentID]; ok {
				xf[parent.ID] = parent
				rf[parent.ID] = parent
			} else if git, ok := gitF[id]; ok {
				xf[id] = git
				rf[id] = git
			} else {
				delete(xf, id)
				delete(rf, id)
			}
			changed = true
		}
		for _, id := range sortedKeys(xb) {
			b := xb[id]
			if b.ParentID == nil {
				continue
			}
			if _, ok := xf[*b.ParentID]; ok {
				continue
			}
			if parent, ok := gitF[*b.ParentID]; ok {
				xf[parent.ID] = parent
				rf[parent.ID] = parent
			} else if git, ok := gitB[id]; ok {
				xb[id] = git
				rb[id] = git
			} else {
				delete(xb, id)
				delete(rb, id)
			}
			changed = true
		}
		if !changed {
			return
		}
	}
}
func resolveInvalidAncestry(git, xf, rf map[string]models.Folder) error {
	for {
		invalid := invalidAncestry(xf)
		if invalid == nil {
			return nil
		}
		restored := false
		for _, id := range invalid {
			gf, ok := git[id]
			if !ok || helpers.EqualParent(gf.ParentID, xf[id].ParentID) {
				continue
			}
			xf[id] = gf
			rf[id] = gf
			restored = true
			for parent := gf.ParentID; parent != nil; {
				f, ok := git[*parent]
				if !ok {
					return fmt.Errorf("invalid Git ancestry")
				}
				if _, exists := xf[f.ID]; !exists {
					xf[f.ID] = f
					rf[f.ID] = f
				}
				parent = f.ParentID
			}
		}
		if restored {
			continue
		}
		promoted := false
		for i := len(invalid) - 1; i >= 0; i-- {
			id := invalid[i]
			if _, ok := git[id]; ok {
				continue
			}
			x, r := xf[id], rf[id]
			x.ParentID = nil
			r.ParentID = nil
			xf[id] = x
			rf[id] = r
			promoted = true
			break
		}
		if !promoted {
			return fmt.Errorf("cannot resolve merged folder ancestry")
		}
	}
}
func invalidAncestry(folders map[string]models.Folder) []string {
	for _, id := range sortedKeys(folders) {
		seen := map[string]bool{}
		chain := []string{}
		current := &id
		for current != nil {
			if seen[*current] {
				return chain
			}
			seen[*current] = true
			chain = append(chain, *current)
			if len(chain) > 128 {
				return chain
			}
			f, ok := folders[*current]
			if !ok {
				return chain
			}
			current = f.ParentID
		}
	}
	return nil
}
func sortedKeys[T any](m map[string]T) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
func BuildXbel(plan models.Plan, source models.XbelDocument, highest int64) models.XbelDocument {
	fids, bids, order := map[string]int64{}, map[string]int64{}, map[int64]int{}
	for _, m := range plan.Folders {
		fids[m.StableID] = m.XbelID
		highest = max(highest, m.XbelID)
	}
	for _, m := range plan.Bookmarks {
		bids[m.StableID] = m.XbelID
		highest = max(highest, m.XbelID)
	}
	var index func([]models.XbelItem)
	index = func(items []models.XbelItem) {
		for _, item := range items {
			order[item.ID] = len(order)
			index(item.Children)
		}
	}
	index(source.Items)
	var build func(*string) []models.XbelItem
	build = func(parent *string) []models.XbelItem {
		items := []models.XbelItem{}
		for _, f := range plan.XbelTree.Folders {
			if helpers.EqualParent(f.ParentID, parent) {
				id := f.ID
				items = append(items, models.XbelItem{ID: fids[id], Title: f.Title, IsFolder: true, Children: build(&id)})
			}
		}
		for _, b := range plan.XbelTree.Bookmarks {
			if helpers.EqualParent(b.ParentID, parent) {
				items = append(items, models.XbelItem{ID: bids[b.ID], Title: b.Title, URL: b.URL, Children: []models.XbelItem{}})
			}
		}
		slices.SortFunc(items, func(a, b models.XbelItem) int {
			ao, ok := order[a.ID]
			if !ok {
				ao = int(^uint(0) >> 1)
			}
			bo, ok := order[b.ID]
			if !ok {
				bo = int(^uint(0) >> 1)
			}
			if n := cmp.Compare(ao, bo); n != 0 {
				return n
			}
			return cmp.Compare(a.ID, b.ID)
		})
		return items
	}
	return models.XbelDocument{HighestID: highest, Items: build(nil)}
}
