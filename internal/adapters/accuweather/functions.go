package accuweather

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/mholtzscher/hearth/contracts/functionschema"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

const reasonInvalidArguments = "invalid_arguments"

//nolint:mnd // The descriptor deadline is part of the Function contract.
func (c *client) functions() []adapter.Function {
	return []adapter.Function{{
		Descriptor: adapter.FunctionDescriptor{
			Key: "get_allergy_forecast",
			Description: "Get fresh AccuWeather daily pollen, mold and air-quality levels, starting today. " +
				"Omitted levels are unavailable.",
			InputSchema:  c.forecastInput.Document(),
			OutputSchema: c.forecastOutput.Document(),
			// Covers a location lookup plus the forecast request.
			TimeoutMS: 25000,
		},
		Handler: c.allergyForecast,
	}}
}

func (c *client) allergyForecast(ctx context.Context, request adapter.FunctionRequest) adapter.FunctionResult {
	if c.forecastInput.Validate(request.Arguments) != nil {
		return adapter.FunctionNotExecuted{ReasonCode: reasonInvalidArguments}
	}
	var input struct {
		Days float64 `json:"days"`
	}
	if json.Unmarshal(request.Arguments, &input) != nil {
		return adapter.FunctionNotExecuted{ReasonCode: reasonInvalidArguments}
	}
	// Schema validation establishes a bounded integer, including 1.0 and 1e0.
	result, err := c.forecast(ctx, int(input.Days))
	if err != nil {
		return functionFailure(err)
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > functionschema.MaxValueBytes || c.forecastOutput.Validate(encoded) != nil {
		return adapter.FunctionFailed{ReasonCode: reasonInvalidResponse}
	}
	return adapter.FunctionSucceeded{Result: encoded}
}

func functionFailure(err error) adapter.FunctionResult {
	failure, ok := errors.AsType[*providerError](err)
	if !ok {
		return adapter.FunctionFailed{ReasonCode: reasonProviderUnavailable}
	}
	if !failure.started {
		return adapter.FunctionNotExecuted{ReasonCode: failure.reason}
	}
	return adapter.FunctionFailed{ReasonCode: failure.reason}
}
