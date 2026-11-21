package models

type Comparison struct {
	State          State
	Xbel, Raindrop SourceTree
	Changed        bool
}
