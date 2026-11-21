package models

type BookmarkMapping struct {
	StableID   string `json:"stableId"`
	XbelID     int64  `json:"xbelId"`
	RaindropID int64  `json:"raindropBookmarkId"`
}
