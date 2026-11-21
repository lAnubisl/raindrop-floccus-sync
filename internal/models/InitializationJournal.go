package models

// InitializationJournal retains clearing progress around the existing journal contract.
type InitializationJournal struct {
	Version               int     `json:"version"`
	InitialClearCompleted bool    `json:"initialClearCompleted"`
	Journal               Journal `json:"journal"`
}
