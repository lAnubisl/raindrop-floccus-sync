package models

type Journal struct {
	Version int `json:"version"`
	// Initialization progress is carried by the version-2 wrapper, never the v1 payload.
	Initialization        bool               `json:"-"`
	InitialClearCompleted bool               `json:"-"`
	BaseRevision          string             `json:"baseRevision"`
	BaseStateContent      string             `json:"baseStateContent"`
	SourceXbelContent     string             `json:"sourceXbelContent"`
	Plan                  Plan               `json:"plan"`
	ExpectedCollections   []Collection       `json:"expectedCollections"`
	ExpectedBookmarks     []RaindropBookmark `json:"expectedBookmarks"`
	InFlightOperation     *string            `json:"inFlightOperation"`
	FinalStateContent     *string            `json:"finalStateContent"`
	AppliedOperations     int                `json:"appliedOperations"`
}
