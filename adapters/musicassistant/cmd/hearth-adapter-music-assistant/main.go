package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/urfave/cli/v3"

	"github.com/mholtzscher/hearth/adapters/musicassistant/app"
	platformconfig "github.com/mholtzscher/hearth/internal/process/config"
	"github.com/mholtzscher/hearth/internal/process/logging"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

const executable = "hearth-adapter-music-assistant"

var errAdapterFailed = errors.New("hearth-adapter-music-assistant failed")

func main() { os.Exit(run()) }

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := command(musicassistant.Run, os.Stderr).Run(ctx, os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func command(
	run func(context.Context, musicassistant.Config, *slog.Logger) error,
	stderr io.Writer,
) *cli.Command {
	return &cli.Command{
		Name: executable, Writer: stderr, ErrWriter: stderr,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name: "config", Value: "configs/music-assistant.yaml",
				Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_MUSIC_ASSISTANT_CONFIG")),
			},
			&cli.StringFlag{
				Name: "log-level", Value: "info",
				Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_MUSIC_ASSISTANT_LOG_LEVEL")),
			},
			&cli.StringFlag{
				Name: "log-format", Value: "text",
				Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_MUSIC_ASSISTANT_LOG_FORMAT")),
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			return start(ctx, cmd, run, stderr)
		},
	}
}

func start(
	ctx context.Context,
	cmd *cli.Command,
	run func(context.Context, musicassistant.Config, *slog.Logger) error,
	stderr io.Writer,
) error {
	logger, err := logging.NewApplicationLogger(
		stderr, executable, logging.LogOptions{Level: cmd.String("log-level"), Format: cmd.String("log-format")},
	)
	if err != nil {
		return err
	}
	process := logger.With(slog.String("component", "process"))
	stop, err := telemetry.StartProcess(ctx, executable, process)
	if err != nil {
		return errAdapterFailed
	}
	defer stop()
	process.InfoContext(ctx, "hearth-adapter-music-assistant starting", slog.String("event", "process.starting"))
	config, err := platformconfig.LoadYAML[musicassistant.Config](cmd.String("config"), true)
	if err != nil {
		process.ErrorContext(
			ctx,
			"hearth-adapter-music-assistant configuration failed",
			slog.String("event", "process.failed"),
			slog.String("error_code", "config_invalid"),
			slog.String("stage", "load_config"),
			slog.String("error", platformconfig.Reason(err)),
		)
		return errAdapterFailed
	}
	process.InfoContext(
		ctx,
		"hearth-adapter-music-assistant configuration loaded",
		slog.String("event", "process.config_loaded"),
	)
	if err = run(ctx, config, logger); err != nil && !errors.Is(err, context.Canceled) {
		process.ErrorContext(ctx, "hearth-adapter-music-assistant failed", slog.String("event", "process.failed"),
			slog.String("stage", "run"), slog.String("error_code", "run_failed"))
		return errAdapterFailed
	}
	process.InfoContext(ctx, "hearth-adapter-music-assistant stopped", slog.String("event", "process.stopped"))
	return nil
}
