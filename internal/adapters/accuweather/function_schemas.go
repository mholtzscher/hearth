package accuweather

import (
	"encoding/json"
	"errors"

	"github.com/mholtzscher/hearth/contracts/functionschema"
)

//nolint:mnd,goconst // Schema literals describe the published contract.
func compileFunctionSchemas() (*functionschema.Schema, *functionschema.Schema, error) {
	input := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"days"},
		"properties": map[string]any{
			"days": map[string]any{
				"type": "integer", "minimum": 1, "maximum": maxForecastDays,
				"description": "Number of days to return, starting today.",
			},
		},
	}
	levels := map[string]any{}
	for _, i := range items() {
		properties := map[string]any{
			"level": map[string]any{
				"type": "integer", "minimum": 1, "maximum": i.maximumLevel(),
				"description": "AccuWeather category level; higher is worse.",
			},
			"category": map[string]any{
				"type": "string", "minLength": 1, "maxLength": maxCategoryLength,
				"description": "AccuWeather category name, such as Low or High.",
			},
		}
		if i.counted {
			properties["count"] = map[string]any{
				"type": "integer", "minimum": 0, "maximum": maxCount,
				"description": "Particles per cubic metre of air. Omitted when unavailable; " +
					"0 can also mean the location is outside AccuWeather's coverage.",
			}
		}
		levels[i.field] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"level", "category"},
			"description":          i.name + " for the day. Omitted when unavailable.",
			"properties":           properties,
		}
	}
	output := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"location_name", "retrieved_at", "days"},
		"properties": map[string]any{
			"location_name": map[string]any{"type": "string", "maxLength": 128},
			"retrieved_at":  map[string]any{"type": "string", "maxLength": 30},
			"days": map[string]any{
				"type":     "array",
				"minItems": 1,
				"maxItems": maxForecastDays,
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"date", "levels"},
					"properties": map[string]any{
						"date": map[string]any{
							"type": "string", "maxLength": 10,
							"description": "Local calendar date at the location.",
						},
						"levels": map[string]any{
							"type":                 "object",
							"additionalProperties": false,
							"properties":           levels,
						},
					},
				},
			},
		},
	}
	schemas := make([]*functionschema.Schema, 0, 2)
	for _, doc := range []map[string]any{input, output} {
		encoded, err := json.Marshal(doc)
		if err != nil {
			return nil, nil, errors.New("invalid allergy forecast schema")
		}
		compiled, err := functionschema.Compile(encoded)
		if err != nil {
			return nil, nil, errors.New("invalid allergy forecast schema")
		}
		schemas = append(schemas, compiled)
	}
	return schemas[0], schemas[1], nil
}
