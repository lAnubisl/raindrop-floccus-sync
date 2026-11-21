package models

type JournalEnvelope struct {
	Payload string `json:"payload"`
	SHA256  string `json:"sha256"`
}
