package hearthd

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/mholtzscher/hearth/internal/modules/agent"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

// startAgentService builds the required household agent from the already-built
// MCP catalog, dialed over an in-memory transport, and native view authoring.
// It registers nothing; newHTTPHandler owns every route. A missing secret, a
// catalog problem, or an unusable model configuration fails startup loudly
// instead of serving a tool-less or credential-less agent.
func startAgentService(
	ctx context.Context,
	config Config,
	mcpServer *mcpapi.Server,
	viewAuthoring agent.ViewAuthoring,
	householdDigest agent.HouseholdDigestReader,
	database *sql.DB,
	logger *slog.Logger,
) (*agent.Service, error) {
	apiKey, keyErr := config.LoadAgentAPIKey()
	if keyErr != nil {
		return nil, keyErr
	}
	agentTools, err := agent.MCPTools(ctx, mcpServer)
	if err != nil {
		return nil, err
	}
	return agent.NewService(ctx, agent.Config{
		DB:            database,
		Tools:         agentTools,
		ViewAuthoring: viewAuthoring,
		Model: agent.ModelConfig{
			Provider:        config.Agent.Provider.Effective(),
			APIKey:          apiKey,
			Model:           config.EffectiveAgentModel(),
			BaseURL:         config.Agent.BaseURL,
			ReasoningEffort: config.Agent.ReasoningEffort,
			ServiceTier:     config.Agent.ServiceTier,
		},
		ChatModel:       config.Agent.ChatModel,
		MaxIterations:   config.Agent.MaxIterations,
		Retention:       config.EffectiveAgentHistoryRetention(),
		Logger:          logger,
		HouseholdDigest: householdDigest,
		TurnTimeout:     config.EffectiveAgentTurnTimeout(),
	})
}
