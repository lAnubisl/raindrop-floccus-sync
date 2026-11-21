package models

type XbelDocument struct {
	HighestID int64      `json:"highestId"`
	Items     []XbelItem `json:"items"`
}
