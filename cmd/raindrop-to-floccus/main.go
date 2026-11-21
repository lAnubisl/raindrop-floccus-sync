package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"raindrop-floccus-sync/internal/clients"
	"raindrop-floccus-sync/internal/helpers"
	"raindrop-floccus-sync/internal/services"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Startup or synchronization failure: "+err.Error())
		os.Exit(1)
	}
}
func run() error {
	configuration, err := (helpers.EnvironmentConfigurationHelper{}).Read()
	if err != nil {
		return err
	}
	logger := &helpers.StandardOutputLoggingHelper{Output: os.Stdout, Level: configuration.LogLevel}
	shutdownLogging, telemetryErr := helpers.ConfigureOpenTelemetryLogging(context.Background(), logger, configuration)
	if telemetryErr != nil {
		logger.Warning("OpenTelemetry logging could not be initialized; continuing with local logs.")
	} else {
		defer func() {
			flushCtx, cancelFlush := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancelFlush()
			if shutdownLogging(flushCtx) != nil {
				logger.Warning("OpenTelemetry log flush failed; local logs are retained.")
			}
		}()
	}
	ssh := helpers.GitSshEnvironmentHelper{Directory: configuration.WorkingDirectory, PrivateKey: configuration.SSHPrivateKey}
	git := &clients.GiteaSshGitClient{Configuration: configuration, Runner: helpers.CommandRunner{}, SSH: ssh}
	raindrop := clients.NewRaindropApiClient(configuration.APIToken, configuration.RequestTimeout, nil, "")
	files := helpers.RepositorySynchronizationFileStore{Directory: configuration.WorkingDirectory}
	journals := helpers.LocalSynchronizationJournalStore{Directory: configuration.WorkingDirectory}
	xbel := helpers.FloccusXbelSerializer{}
	states := helpers.VersionedSynchronizationStateSerializer{}
	applier := services.RaindropPlanApplier{Raindrop: raindrop, Journals: journals, Logger: logger}
	synchronization := &services.BidirectionalSynchronizationService{Git: git, Files: files, Journals: journals, Initialization: services.GitToRaindropInitializationService{Raindrop: raindrop}, Comparer: services.ThreeWaySynchronizationComparer{}, Planner: services.GitPrioritySynchronizationPlanner{Xbel: xbel}, States: states, Xbel: xbel, Raindrop: raindrop, Applier: applier, Logger: logger}
	worker := services.Worker{Synchronization: synchronization, Logger: logger}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	logger.Info("Synchronization invocation started.")
	if err := worker.Run(ctx); err != nil {
		logger.Error("Synchronization invocation failed: " + err.Error())
		return err
	}
	logger.Info("Synchronization invocation completed successfully.")
	return nil
}
