package main

import (
	"context"
	"errors"
	"io"
	"log/slog"

	"github.com/urfave/cli/v3"

	"github.com/mholtzscher/hearth/adapters/zigbee2mqtt/app"
	platformconfig "github.com/mholtzscher/hearth/internal/process/config"
	"github.com/mholtzscher/hearth/internal/process/logging"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

const defaultConfigPath = "configs/zigbee2mqtt.yaml"

var errAdapterFailed = errors.New("hearth-adapter-zigbee2mqtt failed")

func newCommand(run func(context.Context, zigbee2mqtt.Config, *slog.Logger) error, stderr io.Writer) *cli.Command {
	return &cli.Command{Name: "hearth-adapter-zigbee2mqtt", Writer: stderr, ErrWriter: stderr, Flags: []cli.Flag{
		&cli.StringFlag{
			Name: "config", Value: defaultConfigPath,
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_ZIGBEE2MQTT_CONFIG")),
		},
		&cli.StringFlag{
			Name:    "adapter-id",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_ZIGBEE2MQTT_ADAPTER_ID")),
		},
		&cli.StringFlag{
			Name:    "nats-url",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_ZIGBEE2MQTT_NATS_URL")),
		},
		&cli.StringFlag{
			Name:    "mqtt-url",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_ZIGBEE2MQTT_MQTT_URL")),
		},
		&cli.StringFlag{
			Name:    "mqtt-base-topic",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_ZIGBEE2MQTT_MQTT_BASE_TOPIC")),
		},
		&cli.StringFlag{
			Name: "log-level", Value: "info",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_ZIGBEE2MQTT_LOG_LEVEL")),
		},
		&cli.StringFlag{
			Name: "log-format", Value: "text",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTH_ADAPTER_ZIGBEE2MQTT_LOG_FORMAT")),
		},
	}, Action: func(ctx context.Context, cmd *cli.Command) error {
		logger, err := logging.NewApplicationLogger(
			stderr,
			"hearth-adapter-zigbee2mqtt",
			logging.LogOptions{Level: cmd.String("log-level"), Format: cmd.String("log-format")},
		)
		if err != nil {
			return err
		}
		process := logger.With(slog.String("component", "process"))
		shutdownTelemetry, err := telemetry.Start(ctx, "hearth-adapter-zigbee2mqtt", process)
		if err != nil {
			process.ErrorContext(ctx, "telemetry failed", slog.String("event", "process.failed"),
				slog.String("stage", "telemetry"), slog.String("error_code", "telemetry_invalid"))
			return errAdapterFailed
		}
		defer telemetry.Flush(process, shutdownTelemetry)
		process.InfoContext(ctx, "hearth-adapter-zigbee2mqtt starting", slog.String("event", "process.starting"))
		config, err := resolvedConfig(cmd)
		if err != nil {
			process.ErrorContext(
				ctx,
				"hearth-adapter-zigbee2mqtt configuration failed",
				slog.String("event", "process.failed"),
				slog.String("error_code", "config_invalid"),
				slog.String("stage", "load_config"),
				slog.String("error", platformconfig.Reason(err)),
			)
			return errAdapterFailed
		}
		process.InfoContext(
			ctx,
			"hearth-adapter-zigbee2mqtt configuration loaded",
			slog.String("event", "process.config_loaded"),
		)
		if runErr := run(ctx, config, logger); runErr != nil && !errors.Is(runErr, context.Canceled) {
			process.ErrorContext(
				ctx,
				"hearth-adapter-zigbee2mqtt failed",
				slog.String("event", "process.failed"),
				slog.String("error_code", "run_failed"),
				slog.String("stage", "run"),
			)
			return errAdapterFailed
		}
		process.InfoContext(ctx, "hearth-adapter-zigbee2mqtt stopped", slog.String("event", "process.stopped"))
		return nil
	}}
}

func resolvedConfig(cmd *cli.Command) (zigbee2mqtt.Config, error) {
	path, explicit := cmd.String("config"), cmd.IsSet("config")
	c, err := platformconfig.LoadYAML[zigbee2mqtt.Config](path, explicit)
	if err != nil {
		return c, err
	}
	set := func(flag string, target *string) {
		if cmd.IsSet(flag) {
			*target = cmd.String(flag)
		}
	}
	set("adapter-id", &c.AdapterID)
	set("nats-url", &c.NATSURL)
	set("mqtt-url", &c.MQTT.URL)
	set("mqtt-base-topic", &c.MQTT.BaseTopic)
	c = zigbee2mqtt.NormalizeConfig(c)
	if validationErr := c.Validate(); validationErr != nil {
		return zigbee2mqtt.Config{}, platformconfig.Invalid("", validationErr)
	}
	return c, nil
}
