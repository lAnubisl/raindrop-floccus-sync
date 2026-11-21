package models

type PendingBookmarkMapping struct {
	StableID   string `json:"stableId"`
	XbelID     int64  `json:"xbelId"`
	RaindropID *int64 `json:"raindropId"`
}
