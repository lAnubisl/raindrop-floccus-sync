package models

type State struct {
	SchemaVersion           int               `json:"schemaVersion"`
	Generation              int64             `json:"generation"`
	InitializationCompleted bool              `json:"initializationCompleted"`
	XbelSnapshot            Tree              `json:"xbelSnapshot"`
	RaindropSnapshot        Tree              `json:"raindropSnapshot"`
	FolderMappings          []FolderMapping   `json:"folderMappings"`
	BookmarkMappings        []BookmarkMapping `json:"bookmarkMappings"`
}
