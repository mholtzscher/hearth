package simulator

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
	simscripted "github.com/mholtzscher/hearth/simulator/scripted"
)

// runMultipleScriptedAdapters keeps each Adapter's Session and health independent.
func runMultipleScriptedAdapters(ctx context.Context, config Config, logger *slog.Logger) error {
	ctx, cancel := context.WithCancel(ctx)
	type started struct {
		id            string
		runtime       *scripted.Runtime
		notifications *simscripted.NotificationRuntime
		functions     *simscripted.FunctionRuntime
	}
	ready := make(chan started, len(config.Adapters))
	failures := make(chan error, len(config.Adapters)+1)
	var sessions sync.WaitGroup
	defer func() {
		cancel()
		sessions.Wait()
	}()
	for _, entry := range config.Adapters {
		sessions.Go(func() {
			session, err := adapter.Connect(ctx, adapter.Config{
				AdapterID: entry.AdapterID, SoftwareName: "hearth-simulator",
				SoftwareVersion: telemetry.Version, NATSURL: config.NATSURL, Logger: logger,
			})
			if err == nil {
				err = runScriptedSessionReady(
					ctx, entry, session, logger, "",
					func(runtime *scripted.Runtime, notifications *simscripted.NotificationRuntime,
						functions *simscripted.FunctionRuntime) {
						ready <- started{entry.AdapterID, runtime, notifications, functions}
					},
				)
			}
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				err = fmt.Errorf("session stopped unexpectedly")
			}
			failures <- fmt.Errorf("adapter %q: %w", entry.AdapterID, err)
		})
	}
	runtimes := make(map[string]*scripted.Runtime, len(config.Adapters))
	notifications := make(map[string]*simscripted.NotificationRuntime, len(config.Adapters))
	functions := make(map[string]*simscripted.FunctionRuntime, len(config.Adapters))
	for len(runtimes) < len(config.Adapters) {
		select {
		case result := <-ready:
			runtimes[result.id] = result.runtime
			notifications[result.id] = result.notifications
			functions[result.id] = result.functions
		case err := <-failures:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if config.ControlAddr != "" {
		sessions.Go(
			func() {
				failures <- serveSimulatorControl(ctx, config.ControlAddr, runtimes, notifications, functions, logger)
			},
		)
	}
	select {
	case err := <-failures:
		return err
	case <-ctx.Done():
		return nil
	}
}
