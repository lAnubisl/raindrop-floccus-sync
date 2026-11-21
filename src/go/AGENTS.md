# Go worker

- Preserve the repository's synchronization, identity, and recovery contracts.
- Keep component boundaries in `internal/models`, `internal/interfaces`, `internal/helpers`, `internal/clients`, and `internal/services`.
- Access environment variables through `EnvironmentConfigurationHelper`; execute processes through `CommandRunner`.
- Run `go vet ./...` and `go build ./cmd/raindrop-to-floccus`. Keep verification offline.
- Never run this worker against a live account during development without explicit authorization.
