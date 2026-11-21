package models

type Tree struct {
	Folders   []Folder   `json:"folders"`
	Bookmarks []Bookmark `json:"bookmarks"`
}

func EmptyTree() Tree { return Tree{Folders: []Folder{}, Bookmarks: []Bookmark{}} }
