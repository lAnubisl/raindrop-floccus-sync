package helpers

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"

	"raindrop-floccus-sync/internal/models"
)

// ConfigureOpenTelemetryLogging adds bounded, asynchronous OTLP/HTTP export.
// An empty endpoint keeps local logging only; synchronization never depends on delivery.
func ConfigureOpenTelemetryLogging(ctx context.Context, logger *StandardOutputLoggingHelper, configuration models.Configuration) (func(context.Context) error, error) {
	if configuration.OTLPLogsEndpoint == "" {
		return func(context.Context) error { return nil }, nil
	}
	exporter, err := otlploghttp.New(ctx,
		otlploghttp.WithEndpointURL(configuration.OTLPLogsEndpoint),
		otlploghttp.WithTimeout(5*time.Second),
		otlploghttp.WithHeaders(map[string]string{"VL-Stream-Fields": "service.name,service.version"}),
	)
	if err != nil {
		return nil, err
	}
	provider := sdklog.NewLoggerProvider(
		sdklog.WithResource(resource.NewSchemaless(
			attribute.String("service.name", configuration.TelemetryServiceName),
			attribute.String("service.version", configuration.TelemetryServiceVersion),
		)),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter,
			sdklog.WithMaxQueueSize(512),
			sdklog.WithExportMaxBatchSize(128),
			sdklog.WithExportInterval(time.Second),
			sdklog.WithExportTimeout(5*time.Second),
		)),
	)
	logger.Telemetry = provider.Logger("raindrop-floccus-sync")
	return provider.Shutdown, nil
}
