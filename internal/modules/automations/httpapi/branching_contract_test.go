package httpapi_test

import (
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// Compile the actual advertised schema locations, so dangling recursive refs fail.
func TestBranchingPublishedSchemasResolveAndValidateNestedDefinitions(t *testing.T) {
	t.Parallel()
	entity, err := devices.NewEntityID()
	if err != nil {
		t.Fatal(err)
	}
	router := newHTTPScenario(t, nil).router
	openapi := pageObject(t, restJSON(t, router, "/openapi.json"))
	document := nestedBranchDocument(t, entity)
	for _, fragment := range []string{
		"#/components/schemas/AutomationDefinition",
		"#/components/schemas/AutomationBody/$defs/definition",
	} {
		assertPublishedBranchSchema(t, openapi, "https://hearth.test/openapi.json", fragment, document)
	}
}
