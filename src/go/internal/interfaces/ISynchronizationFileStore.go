package interfaces

type ISynchronizationFileStore interface {
	ReadXbel() (string, error)
	ReadState() (*string, error)
	WriteXbel(string) error
	WriteState(string) error
}
