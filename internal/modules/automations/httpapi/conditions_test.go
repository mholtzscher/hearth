package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationsapi "github.com/mholtzscher/hearth/internal/modules/automations/httpapi"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type conditionWriteTrap struct {
	automationsapi.Automations

	test *testing.T
}

func (trap *conditionWriteTrap) CreateAutomation(
	context.Context,
	automations.Definition,
) (automations.Record, error) {
	trap.test.Fatal("malformed Conditions reached CreateAutomation")
	return automations.Record{}, nil
}

// The definition API must apply the strict recursive Condition schema: null,
// unknown members, contradictory families, empty groups, duplicate IDs,
// invalid operators, and missing required fields are all refused without
// creating an Automation.
func TestAutomationDefinitionConditionsStrictJSONIsRejected(t *testing.T) {
	t.Parallel()
	router := newHTTPScenario(t, &conditionWriteTrap{test: t}).router
	entity, err := devices.NewEntityID()
	if err != nil {
		t.Fatal(err)
	}
	leaf := fmt.Sprintf(
		`{"id":"leaf","kind":"entity_state","entity_id":%q,"value_pointer":"","operator":"eq","operand":1}`,
		string(entity),
	)

	for _, test := range []struct {
		name       string
		conditions string
	}{
		{"null conditions", `null`},
		{"unknown node member", fmt.Sprintf(`{"id":"root","kind":"all","children":[%s],"extra":true}`, leaf)},
		{
			"contradictory family fields",
			fmt.Sprintf(`{"id":"root","kind":"all","children":[%s],"child":%s}`, leaf, leaf),
		},
		{"empty children group", `{"id":"root","kind":"all","children":[]}`},
		{
			"duplicate condition IDs",
			fmt.Sprintf(`{"id":"root","kind":"any","children":[%s,%s]}`, leaf, leaf),
		},
		{
			"invalid operator",
			fmt.Sprintf(`{"id":"root","kind":"entity_state","entity_id":%q,"value_pointer":"","operator":"within","operand":1}`, string(entity)),
		},
		{
			"missing pointer",
			fmt.Sprintf(`{"id":"root","kind":"entity_state","entity_id":%q,"operator":"eq","operand":1}`, string(entity)),
		},
		{
			"missing operand",
			fmt.Sprintf(`{"id":"root","kind":"entity_state","entity_id":%q,"value_pointer":"","operator":"eq"}`, string(entity)),
		},
		{"not with a children array", fmt.Sprintf(`{"id":"root","kind":"not","children":[%s]}`, leaf)},
		{"over-age bound", fmt.Sprintf(`{"id":"root","kind":"entity_state","entity_id":%q,"value_pointer":"","operator":"eq","operand":1,"max_age_seconds":0}`, string(entity))},
	} {
		response := performJSON(
			router,
			http.MethodPost,
			"/v1/automations",
			definitionWithRawConditions(t, test.conditions),
		)
		if response.Code != http.StatusBadRequest || decodeAutomationProblem(t, response).Code != "invalid_automation" {
			t.Fatalf(
				"%s status = %d, want 400 invalid_automation: %s",
				test.name,
				response.Code,
				response.Body.String(),
			)
		}
	}
}
