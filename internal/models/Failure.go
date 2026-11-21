package models

import "time"

// Failure carries only sanitized, operator-safe messages.
type Failure struct {
	Message                                    string
	Fatal, Recovery, Transient, OutcomeUnknown bool
	RetryAfter                                 time.Duration
	Status                                     int
}

func (e *Failure) Error() string    { return e.Message }
func Fatal(message string) error    { return &Failure{Message: message, Fatal: true} }
func Recovery(message string) error { return &Failure{Message: message, Recovery: true} }
