package models

type XbelItem struct {
	ID       int64      `json:"id"`
	Title    string     `json:"title"`
	URL      string     `json:"url"`
	IsFolder bool       `json:"isFolder"`
	Children []XbelItem `json:"children"`
}
