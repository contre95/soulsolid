// Package tool is what features use to expose their services as MCP tools.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/contre95/soulsolid/src/access"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server is an MCP server limited to the scopes of the token it serves.
type Server struct {
	MCP    *mcpsdk.Server
	Scopes access.Scopes
}

// Kind tells MCP clients what a tool does, so they know when to ask the user.
type Kind int

const (
	// Read tools change nothing.
	Read Kind = iota
	// Write tools add or change data in a reversible way.
	Write
	// Destructive tools delete or overwrite data.
	Destructive
)

// Add registers a tool if the token has scope. Tools it doesn't cover are never
// registered, so they can be neither listed nor called. The input schema is
// inferred from In. A string result is sent as text, anything else as JSON.
func Add[In any](s *Server, scope access.Scope, kind Kind, name, description string, handler func(context.Context, In) (any, error)) {
	if !s.Scopes.Has(scope) {
		return
	}
	destructive := kind == Destructive
	mcpsdk.AddTool(s.MCP, &mcpsdk.Tool{
		Name:        name,
		Description: description,
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: kind == Read, DestructiveHint: &destructive},
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in In) (*mcpsdk.CallToolResult, any, error) {
		out, err := handler(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		text, ok := out.(string)
		if !ok {
			data, err := json.Marshal(out)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to serialize result: %w", err)
			}
			text = string(data)
		}
		return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: text}}}, nil, nil
	})
}

// None is the input of tools that take no arguments.
type None struct{}

// ID is the input of tools that act on one item.
type ID struct {
	ID string `json:"id" jsonschema:"ID of the item"`
}

// Job is the result of tools that start a background job.
func Job(id string, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]string{"job_id": id}, nil
}

// Done turns the error of an action into a tool result.
func Done(err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return "done", nil
}

// Limit clamps a requested page size to [1, 100], using def when unset.
func Limit(n, def int) int {
	if n < 1 {
		return def
	}
	return min(n, 100)
}

// maxText caps free-form results (file trees, logs) so one call cannot flood
// the agent's context.
const maxText = 64 << 10

// Truncate keeps the start of s, cut at a line break.
func Truncate(s string) string {
	if len(s) <= maxText {
		return s
	}
	cut := strings.LastIndexByte(s[:maxText], '\n') + 1
	if cut == 0 {
		cut = maxText
	}
	return s[:cut] + fmt.Sprintf("\n[truncated: %d of %d bytes shown]", cut, len(s))
}
