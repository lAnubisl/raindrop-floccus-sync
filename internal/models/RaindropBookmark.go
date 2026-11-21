package models

type RaindropBookmark struct {
	ID           int64  `json:"id"`
	CollectionID int64  `json:"collectionId"`
	Title        string `json:"title"`
	Link         string `json:"link"`
}
