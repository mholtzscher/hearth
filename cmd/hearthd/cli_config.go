package main

import (
	"context"
	"errors"
	"io"
	"log/slog"

	"github.com/urfave/cli/v3"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/modules/agent"
	platformconfig "github.com/mholtzscher/hearth/internal/process/config"
	"github.com/mholtzscher/hearth/internal/process/logging"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

const defaultHearthdConfigPath = "configs/hearthd.yaml"

var errHearthdFailed = errors.New("hearthd failed")

func newHearthdCommand(
	run func(context.Context, hearthd.Config, *slog.Logger) error,
	stderr io.Writer,
) *cli.Command {
	flags := hearthdFlags()
	return &cli.Command{
		Name: "hearthd", Usage: "run Hearth Core", Flags: flags, Writer: stderr, ErrWriter: stderr,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			logger, err := logging.NewApplicationLogger(stderr, "hearthd", logging.LogOptions{
				Level: cmd.String("log-level"), Format: cmd.String("log-format"),
			})
			if err != nil {
				return err
			}
			processLogger := logger.With(slog.String("component", "process"))
			// Telemetry starts before configuration loads, so the sampler begins at
			// its default ratio and takes the configured one below.
			factSampler := hearthd.NewUnmatchedFactSampler()
			shutdownTelemetry, err := startTelemetry(ctx, processLogger, factSampler)
			if err != nil {
				return err
			}
			defer telemetry.Flush(processLogger, shutdownTelemetry)
			processLogger.InfoContext(ctx, "hearthd starting", slog.String("event", "process.starting"))
			config, err := resolvedHearthdConfig(cmd)
			if err != nil {
				processLogger.ErrorContext(ctx, "hearthd configuration failed",
					slog.String("event", "process.failed"), slog.String("error_code", "config_invalid"),
					slog.String("stage", "load_config"), slog.String("error", platformconfig.Reason(err)))
				return errHearthdFailed
			}
			processLogger.InfoContext(
				ctx, "hearthd configuration loaded", slog.String("event", "process.config_loaded"),
			)
			factSampler.SetRatio(config.EffectiveUnmatchedFactSampleRatio())
			if runErr := run(ctx, config, logger); runErr != nil && !errors.Is(runErr, context.Canceled) {
				processLogger.ErrorContext(ctx, "hearthd failed", slog.String("event", "process.failed"),
					slog.String("error_code", "run_failed"), slog.String("stage", hearthd.ErrorStage(runErr)))
				return errHearthdFailed
			}
			processLogger.InfoContext(ctx, "hearthd stopped", slog.String("event", "process.stopped"))
			return nil
		},
	}
}

// startTelemetry installs tracing from the OTEL_* environment and reports a
// failure as a process failure.
func startTelemetry(
	ctx context.Context, processLogger *slog.Logger, factSampler *hearthd.UnmatchedFactSampler,
) (telemetry.Shutdown, error) {
	shutdown, err := telemetry.Start(ctx, "hearthd", processLogger, telemetry.WithRootSpanFilter(factSampler.Filter()))
	if err != nil {
		processLogger.ErrorContext(ctx, "telemetry failed", slog.String("event", "process.failed"),
			slog.String("stage", "telemetry"), slog.String("error_code", "telemetry_invalid"))
		return nil, errHearthdFailed
	}
	return shutdown, nil
}

func hearthdEnvFlag(name, env string) *cli.StringFlag {
	return &cli.StringFlag{Name: name, Sources: cli.NewValueSourceChain(cli.EnvVar(env))}
}

func resolvedHearthdConfig(cmd *cli.Command) (hearthd.Config, error) {
	config, err := platformconfig.LoadYAML[hearthd.Config](cmd.String("config"), cmd.IsSet("config"))
	if err != nil {
		return hearthd.Config{}, err
	}
	if cmd.IsSet("household-timezone") {
		config.HouseholdTimezone = cmd.String("household-timezone")
	}
	if cmd.IsSet("household-unit-system") {
		config.HouseholdUnitSystem = cmd.String("household-unit-system")
	}
	if cmd.IsSet("http-addr") {
		config.HTTPAddr = cmd.String("http-addr")
	}
	if cmd.IsSet("nats-url") {
		config.NATSURL = cmd.String("nats-url")
	}
	if cmd.IsSet("sqlite-path") {
		config.SQLitePath = cmd.String("sqlite-path")
	}
	if cmd.IsSet("observation-retention") {
		config.ObservationRetention = cmd.Duration("observation-retention")
	}
	if cmd.IsSet("automation-history-retention") {
		config.AutomationHistoryRetention = cmd.Duration("automation-history-retention")
	}
	if cmd.IsSet("agent-provider") {
		config.Agent.Provider = agent.Provider(cmd.String("agent-provider"))
	}
	if cmd.IsSet("agent-model") {
		config.Agent.Model = cmd.String("agent-model")
	}
	if cmd.IsSet("agent-base-url") {
		config.Agent.BaseURL = cmd.String("agent-base-url")
	}
	if cmd.IsSet("agent-reasoning-effort") {
		config.Agent.ReasoningEffort = cmd.String("agent-reasoning-effort")
	}
	if cmd.IsSet("agent-service-tier") {
		config.Agent.ServiceTier = cmd.String("agent-service-tier")
	}
	if cmd.IsSet("agent-max-iterations") {
		config.Agent.MaxIterations = cmd.Int("agent-max-iterations")
	}
	if cmd.IsSet("agent-history-retention") {
		config.Agent.HistoryRetention = cmd.Duration("agent-history-retention")
	}
	if cmd.IsSet("agent-starter-questions") {
		enabled := cmd.Bool("agent-starter-questions")
		config.Agent.StarterQuestions.Enabled = &enabled
	}
	if cmd.IsSet("agent-starter-question-refresh-interval") {
		config.Agent.StarterQuestions.RefreshInterval = cmd.Duration("agent-starter-question-refresh-interval")
	}
	if cmd.IsSet("telemetry-unmatched-fact-sample-ratio") {
		ratio := cmd.Float("telemetry-unmatched-fact-sample-ratio")
		config.Telemetry.UnmatchedFactSampleRatio = &ratio
	}
	if cmd.IsSet("agent-turn-timeout") {
		config.Agent.TurnTimeout = cmd.Duration("agent-turn-timeout")
	}
	config = hearthd.NormalizeConfig(config)
	if validationErr := config.Validate(); validationErr != nil {
		return hearthd.Config{}, platformconfig.Invalid("", validationErr)
	}
	return config, nil
}

// hearthdFlags declares every Core flag; each also reads its HEARTHD_* variable.
func hearthdFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{
			Name: "config", Value: defaultHearthdConfigPath,
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTHD_CONFIG")),
		},
		hearthdEnvFlag("household-timezone", "HEARTHD_HOUSEHOLD_TIMEZONE"),
		hearthdEnvFlag("household-unit-system", "HEARTHD_HOUSEHOLD_UNIT_SYSTEM"),
		hearthdEnvFlag("http-addr", "HEARTHD_HTTP_ADDR"),
		hearthdEnvFlag("nats-url", "HEARTHD_NATS_URL"),
		hearthdEnvFlag("sqlite-path", "HEARTHD_SQLITE_PATH"),
		&cli.DurationFlag{
			Name: "observation-retention",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("HEARTHD_OBSERVATION_RETENTION"),
			),
		},
		&cli.DurationFlag{
			Name: "automation-history-retention",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("HEARTHD_AUTOMATION_HISTORY_RETENTION"),
			),
		},
		hearthdEnvFlag("agent-provider", "HEARTHD_AGENT_PROVIDER"),
		hearthdEnvFlag("agent-model", "HEARTHD_AGENT_MODEL"),
		hearthdEnvFlag("agent-base-url", "HEARTHD_AGENT_BASE_URL"),
		hearthdEnvFlag("agent-reasoning-effort", "HEARTHD_AGENT_REASONING_EFFORT"),
		hearthdEnvFlag("agent-service-tier", "HEARTHD_AGENT_SERVICE_TIER"),
		&cli.IntFlag{
			Name: "agent-max-iterations", Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTHD_AGENT_MAX_ITERATIONS")),
		},
		&cli.DurationFlag{
			Name: "agent-history-retention",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("HEARTHD_AGENT_HISTORY_RETENTION"),
			),
		},
		&cli.BoolFlag{
			Name: "agent-starter-questions",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("HEARTHD_AGENT_STARTER_QUESTIONS"),
			),
		},
		&cli.DurationFlag{
			Name: "agent-starter-question-refresh-interval",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("HEARTHD_AGENT_STARTER_QUESTION_REFRESH_INTERVAL"),
			),
		},
		&cli.DurationFlag{
			Name:    "agent-turn-timeout",
			Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTHD_AGENT_TURN_TIMEOUT")),
		},
		&cli.FloatFlag{
			Name: "telemetry-unmatched-fact-sample-ratio",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("HEARTHD_TELEMETRY_UNMATCHED_FACT_SAMPLE_RATIO"),
			),
		},
		&cli.StringFlag{
			Name: "log-level", Value: "info", Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTHD_LOG_LEVEL")),
			Usage: "log level: debug, info, warn, or error",
		},
		&cli.StringFlag{
			Name: "log-format", Value: "text", Sources: cli.NewValueSourceChain(cli.EnvVar("HEARTHD_LOG_FORMAT")),
			Usage: "log format: text or json",
		},
	}
}
