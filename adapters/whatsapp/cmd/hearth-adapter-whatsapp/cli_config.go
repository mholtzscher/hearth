package main

import (
	"context"
	"errors"
	"io"
	"log/slog"

	"github.com/urfave/cli/v3"

	"github.com/mholtzscher/hearth/adapters/whatsapp/app"
	platformconfig "github.com/mholtzscher/hearth/internal/process/config"
	"github.com/mholtzscher/hearth/internal/process/logging"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

var errAdapterFailed = errors.New("hearth-adapter-whatsapp failed")

func newCommand(run func(context.Context, whatsapp.Config, *slog.Logger) error, stderr io.Writer) *cli.Command {
	return &cli.Command{Name: "hearth-adapter-whatsapp", Writer: stderr, ErrWriter: stderr, Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "config",
			Value:   "configs/whatsapp.yaml",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_WHATSAPP_CONFIG")),
		},
		&cli.StringFlag{
			Name:    "adapter-id",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_WHATSAPP_ADAPTER_ID")),
		},
		&cli.StringFlag{
			Name:    "nats-url",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_WHATSAPP_NATS_URL")),
		},
		&cli.StringFlag{
			Name:    "log-level",
			Value:   "info",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_WHATSAPP_LOG_LEVEL")),
		},
		&cli.StringFlag{
			Name:    "log-format",
			Value:   "text",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_WHATSAPP_LOG_FORMAT")),
		},
	}, Action: func(ctx context.Context, cmd *cli.Command) error {
		logger, err := logging.NewApplicationLogger(
			stderr,
			"hearth-adapter-whatsapp",
			logging.LogOptions{Level: cmd.String("log-level"), Format: cmd.String("log-format")},
		)
		if err != nil {
			return err
		}
		process := logger.With(slog.String("component", "process"))
		process.InfoContext(ctx, "hearth-adapter-whatsapp starting", slog.String("event", "process.starting"))
		shutdownTelemetry, err := telemetry.Start(ctx, "hearth-adapter-whatsapp", process)
		if err != nil {
			process.ErrorContext(ctx, "telemetry failed", slog.String("event", "process.failed"),
				slog.String("stage", "telemetry"), slog.String("error_code", "telemetry_invalid"))
			return errAdapterFailed
		}
		defer telemetry.Flush(process, shutdownTelemetry)
		config, err := resolvedConfig(cmd)
		if err != nil {
			process.ErrorContext(
				ctx,
				"hearth-adapter-whatsapp configuration failed",
				slog.String("event", "process.failed"),
				slog.String("error_code", "config_invalid"),
				slog.String("stage", "load_config"),
				slog.String("error", platformconfig.Reason(err)),
			)
			return errAdapterFailed
		}
		process.InfoContext(
			ctx,
			"hearth-adapter-whatsapp configuration loaded",
			slog.String("event", "process.config_loaded"),
		)
		if err = run(ctx, config, logger); err != nil && !errors.Is(err, context.Canceled) {
			stage, code := "run", "run_failed"
			if errors.Is(err, whatsapp.ErrTokenUnavailable) {
				stage, code = "load_token", "token_unavailable"
			}
			process.ErrorContext(
				ctx,
				"hearth-adapter-whatsapp failed",
				slog.String("event", "process.failed"),
				slog.String("error_code", code),
				slog.String("stage", stage),
			)
			return errAdapterFailed
		}
		process.InfoContext(ctx, "hearth-adapter-whatsapp stopped", slog.String("event", "process.stopped"))
		return nil
	}}
}

func resolvedConfig(cmd *cli.Command) (whatsapp.Config, error) {
	config, err := platformconfig.LoadYAML[whatsapp.Config](cmd.String("config"), cmd.IsSet("config"))
	if err != nil {
		return config, err
	}
	if cmd.IsSet("adapter-id") {
		config.AdapterID = cmd.String("adapter-id")
	}
	if cmd.IsSet("nats-url") {
		config.NATSURL = cmd.String("nats-url")
	}
	if config.NATSURL == "" && !cmd.IsSet("nats-url") {
		config.NATSURL = "nats://127.0.0.1:4222"
	}
	if err = config.Validate(); err != nil {
		return whatsapp.Config{}, platformconfig.Invalid("", err)
	}
	return config, nil
}
