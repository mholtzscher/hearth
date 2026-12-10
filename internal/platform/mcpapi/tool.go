package mcpapi

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Handler handles one typed Tool call with transport request context.
type Handler[I, O any] func(context.Context, I) (O, error)

// Tool binds a typed handler to type-owned schemas. Registration derives and
// prepares all contracts internally, including Huma's native schema hooks.
// Only input schemas are advertised; successful output is validated server-side.
type Tool[I, O any] struct {
	Name        string
	Description string
	Handler     Handler[I, O]
}

// Register adds a typed tool. Invalid static contracts panic at startup. Hearth
// input decoding and validation precede the handler; success validation checks
// its encoded result without changing its bytes or applying output defaults.
func Register[I, O any](server *Server, tool Tool[I, O]) {
	input, preparationErr := prepareInput[I]()
	if preparationErr != nil {
		panic(preparationErr)
	}
	validator, preparationErr := compileSuccessSchema[O]()
	if preparationErr != nil {
		panic(preparationErr)
	}
	call := func(ctx context.Context, request *mcp.CallToolRequest) (json.RawMessage, error) {
		decoded, inputErr := input.Decode(request.Params.Arguments)
		if inputErr != nil {
			return nil, inputErr
		}
		output, handlerErr := tool.Handler(ctx, decoded)
		if handlerErr != nil {
			return nil, handlerErr
		}
		encoded, validationErr := encodeValidatedOutput(output, validator)
		if validationErr != nil {
			return nil, InternalToolError(validationErr)
		}
		return encoded, nil
	}
	server.server.AddTool(&mcp.Tool{
		Name: tool.Name, Description: tool.Description,
		InputSchema: input.advertised,
	}, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ctx, span := startToolSpan(traceFromMeta(ctx, request.Params.Meta), tool.Name)
		encoded, callErr := call(ctx, request)
		endToolSpan(span, callErr)
		if callErr != nil {
			return renderToolFailure(callErr)
		}
		return &mcp.CallToolResult{
			StructuredContent: encoded,
			Content:           []mcp.Content{&mcp.TextContent{Text: string(encoded)}},
		}, nil
	})
}
