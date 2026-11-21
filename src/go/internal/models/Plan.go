package models

import "errors"

type Plan struct {
	XbelTree     Tree                     `json:"xbelTree"`
	RaindropTree Tree                     `json:"raindropTree"`
	Folders      []PendingFolderMapping   `json:"folders"`
	Bookmarks    []PendingBookmarkMapping `json:"bookmarks"`
	XbelContent  string                   `json:"xbelContent"`
}

func (p Plan) ValidateMappingIDs() error {
	for _, mapping := range p.Folders {
		if mapping.RaindropID != nil && *mapping.RaindropID <= 0 {
			return errors.New("confirmed Raindrop IDs must be positive")
		}
	}
	for _, mapping := range p.Bookmarks {
		if mapping.RaindropID != nil && *mapping.RaindropID <= 0 {
			return errors.New("confirmed Raindrop IDs must be positive")
		}
	}
	return nil
}
