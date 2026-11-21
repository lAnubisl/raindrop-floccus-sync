package models

type Bookmark struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parentId"`
	Title    string  `json:"title"`
	URL      string  `json:"url"`
}
