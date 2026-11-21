package models

type Collection struct {
	ID       int64  `json:"id"`
	ParentID *int64 `json:"parentId"`
	Title    string `json:"title"`
}
