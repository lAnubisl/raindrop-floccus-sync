package models

type CommandResult struct {
	Output        string
	StandardError string
	ExitCode      int
}
