package helpers

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"raindrop-floccus-sync/internal/models"
)

const MaximumFloccusID int64 = 9007199254740991

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func NewStableID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("secure random source unavailable")
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func ValidStableID(id string) bool {
	return uuidPattern.MatchString(id) && id != "00000000-0000-0000-0000-000000000000"
}
func EqualParent[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
func EqualFolder(a, b models.Folder) bool {
	return a.ID == b.ID && a.Title == b.Title && EqualParent(a.ParentID, b.ParentID)
}
func EqualBookmark(a, b models.Bookmark) bool {
	return a.ID == b.ID && a.Title == b.Title && a.URL == b.URL && EqualParent(a.ParentID, b.ParentID)
}
func EqualTree(a, b models.Tree) bool {
	if len(a.Folders) != len(b.Folders) || len(a.Bookmarks) != len(b.Bookmarks) {
		return false
	}
	fm := FolderMap(b)
	bm := BookmarkMap(b)
	for _, f := range a.Folders {
		v, ok := fm[f.ID]
		if !ok || !EqualFolder(f, v) {
			return false
		}
	}
	for _, v := range a.Bookmarks {
		w, ok := bm[v.ID]
		if !ok || !EqualBookmark(v, w) {
			return false
		}
	}
	return true
}
func FolderMap(t models.Tree) map[string]models.Folder {
	m := map[string]models.Folder{}
	for _, v := range t.Folders {
		m[v.ID] = v
	}
	return m
}
func BookmarkMap(t models.Tree) map[string]models.Bookmark {
	m := map[string]models.Bookmark{}
	for _, v := range t.Bookmarks {
		m[v.ID] = v
	}
	return m
}
func ValidateTree(t models.Tree) error {
	if t.Folders == nil || t.Bookmarks == nil {
		return fmt.Errorf("missing tree arrays")
	}
	fm := FolderMap(t)
	if len(fm) != len(t.Folders) {
		return fmt.Errorf("duplicate folder identity")
	}
	for _, f := range t.Folders {
		if !ValidStableID(f.ID) {
			return fmt.Errorf("invalid folder identity")
		}
		seen := map[string]bool{}
		id := f.ID
		for depth := 0; ; depth++ {
			if depth >= 128 || seen[id] {
				return fmt.Errorf("invalid folder ancestry")
			}
			seen[id] = true
			p, ok := fm[id]
			if !ok {
				return fmt.Errorf("missing folder parent")
			}
			if p.ParentID == nil {
				break
			}
			id = *p.ParentID
		}
	}
	seen := map[string]bool{}
	for _, b := range t.Bookmarks {
		if !ValidStableID(b.ID) || seen[b.ID] || strings.TrimSpace(b.URL) == "" {
			return fmt.Errorf("invalid bookmark")
		}
		seen[b.ID] = true
		if b.ParentID != nil {
			if _, ok := fm[*b.ParentID]; !ok {
				return fmt.Errorf("missing bookmark parent")
			}
		}
	}
	return nil
}
func ValidateRaindropInputs(t models.Tree) error {
	if err := ValidateTree(t); err != nil {
		return err
	}
	for _, b := range t.Bookmarks {
		if len(utf16.Encode([]rune(b.Title))) > 1000 {
			return models.Fatal("A bookmark title exceeds the Raindrop limit of 1000 characters.")
		}
	}
	return nil
}
func CanonicalTree(t models.Tree) models.Tree {
	t.Folders = slices.Clone(t.Folders)
	t.Bookmarks = slices.Clone(t.Bookmarks)
	slices.SortFunc(t.Folders, func(a, b models.Folder) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(t.Bookmarks, func(a, b models.Bookmark) int { return strings.Compare(a.ID, b.ID) })
	return t
}
func OrderFolders(t models.Tree) []models.Folder {
	fm := FolderMap(t)
	out := slices.Clone(t.Folders)
	depth := func(f models.Folder) int {
		n := 0
		for f.ParentID != nil {
			n++
			f = fm[*f.ParentID]
		}
		return n
	}
	slices.SortFunc(out, func(a, b models.Folder) int {
		if n := depth(a) - depth(b); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}
