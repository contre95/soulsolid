// This file exposes reorganizing over the Model Context Protocol.
package reorganize

import (
	"context"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

// RegisterMCPTools registers the reorganize tool.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.LibraryWrite, tool.Destructive, "run_reorganize",
		"Start a job that moves library files to match the path templates.",
		func(ctx context.Context, _ tool.None) (any, error) {
			return tool.Job(s.StartReorganizeAnalysis(ctx, s.config.Get().Import.PathOptions.Fat32Safe))
		})
}
