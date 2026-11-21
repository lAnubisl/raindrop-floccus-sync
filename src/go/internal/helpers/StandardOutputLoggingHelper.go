package helpers

import (
	"context"
	"fmt"

	"io"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
)

type StandardOutputLoggingHelper struct {
	Output    io.Writer
	Level     string
	Telemetry otellog.Logger
	mu        sync.Mutex
}

func (l *StandardOutputLoggingHelper) Info(s string)    { l.write("Information", s) }
func (l *StandardOutputLoggingHelper) Warning(s string) { l.write("Warning", s) }
func (l *StandardOutputLoggingHelper) Error(s string)   { l.write("Error", s) }
func (l *StandardOutputLoggingHelper) write(level, message string) {
	rank := map[string]int{"Information": 0, "Warning": 1, "Error": 2}
	if rank[level] < rank[l.Level] {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	message = strings.Map(func(r rune) rune {
		if r < ' ' || r == 127 {
			return ' '
		}
		return r
	}, message)
	now := time.Now().UTC()
	_, _ = fmt.Fprintf(l.Output, "%s [%s] %s\n", now.Format(time.RFC3339), level, message)
	if l.Telemetry != nil {
		var record otellog.Record
		record.SetTimestamp(now)
		record.SetObservedTimestamp(now)
		record.SetBody(attribute.StringValue(message))
		record.SetSeverityText(level)
		severity := otellog.SeverityInfo
		if level == "Warning" {
			severity = otellog.SeverityWarn
		}
		if level == "Error" {
			severity = otellog.SeverityError
		}
		record.SetSeverity(severity)
		l.Telemetry.Emit(context.Background(), record)
	}
}
