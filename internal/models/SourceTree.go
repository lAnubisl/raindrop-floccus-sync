package models

type SourceTree struct {
	Tree        Tree
	FolderIDs   map[string]int64
	BookmarkIDs map[string]int64
}
