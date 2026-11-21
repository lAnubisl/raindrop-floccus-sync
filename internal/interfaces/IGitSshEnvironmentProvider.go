package interfaces

type IGitSshEnvironmentProvider interface {
	Environment() (map[string]string, error)
}
