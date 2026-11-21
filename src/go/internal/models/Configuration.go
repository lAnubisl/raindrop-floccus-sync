package models

import "time"

type Configuration struct {
	RepositoryURL, SSHPrivateKey, APIToken, AuthorName, AuthorEmail, WorkingDirectory, LogLevel string
	OTLPLogsEndpoint, TelemetryServiceName, TelemetryServiceVersion                             string
	RequestTimeout                                                                              time.Duration
}
