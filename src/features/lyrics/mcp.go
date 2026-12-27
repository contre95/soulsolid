// This file exposes lyrics over the Model Context Protocol.
package lyrics

import (
	"context"
	"errors"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

type fetchInput struct {
	TrackID  string `json:"track_id"`
	Provider string `json:"provider" jsonschema:"for example lrclib"`
}

type analysisInput struct {
	Provider        string `json:"provider" jsonschema:"for example lrclib"`
	IncludeExisting bool   `json:"include_existing,omitempty" jsonschema:"also fetch for tracks that already have lyrics"`
	OverrideNoQueue bool   `json:"override_no_queue,omitempty" jsonschema:"overwrite lyrics without queueing them for review"`
}

const actionHelp = "override or keep_old for existing lyrics, no_lyrics for lyrics not found, skip, edit_manual or no_lyrics for failed ones"

type itemInput struct {
	ID     string `json:"id" jsonschema:"lyrics queue item ID"`
	Action string `json:"action"`
}

type groupInput struct {
	GroupType string `json:"group_type" jsonschema:"album or artist"`
	GroupKey  string `json:"group_key" jsonschema:"album title or artist name"`
	Action    string `json:"action"`
}

// RegisterMCPTools registers the lyrics tools.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.LibraryRead, tool.Read, "fetch_lyrics",
		"Fetch a track's lyrics from a provider without saving them; save with update_track_tags.",
		func(ctx context.Context, in fetchInput) (any, error) {
			return s.SearchLyrics(ctx, in.TrackID, in.Provider)
		})

	tool.Add(srv, access.LibraryWrite, tool.Destructive, "run_lyrics_analysis", "Start a job that fetches and embeds lyrics across the library.",
		func(ctx context.Context, in analysisInput) (any, error) {
			return tool.Job(s.StartLyricsAnalysis(ctx, in.Provider, !in.IncludeExisting, in.OverrideNoQueue))
		})

	tool.Add(srv, access.LibraryRead, tool.Read, "list_lyrics_queue", "List lyrics waiting for review.",
		func(_ context.Context, _ tool.None) (any, error) {
			return tool.QueueItems(s.GetLyricsQueueItems()), nil
		})

	tool.Add(srv, access.LibraryRead, tool.Read, "get_new_lyrics", "Read the fetched lyrics of a queue item.",
		func(_ context.Context, in tool.ID) (any, error) {
			item, ok := s.GetLyricsQueueItems()[in.ID]
			if !ok || item.Metadata["new_lyrics"] == "" {
				return nil, errors.New("no new lyrics for that queue item")
			}
			return item.Metadata["new_lyrics"], nil
		})

	tool.Add(srv, access.LibraryWrite, tool.Destructive, "resolve_lyrics_item", "Resolve a lyrics queue item. Actions: "+actionHelp+".",
		func(ctx context.Context, in itemInput) (any, error) {
			return tool.Done(s.ProcessLyricsQueueItem(ctx, in.ID, in.Action))
		})

	tool.Add(srv, access.LibraryWrite, tool.Destructive, "resolve_lyrics_group", "Apply an action to all lyrics queue items of an album or artist. Actions: "+actionHelp+".",
		func(ctx context.Context, in groupInput) (any, error) {
			return tool.Done(s.ProcessLyricsQueueGroup(ctx, in.GroupKey, in.GroupType, in.Action))
		})

	tool.Add(srv, access.LibraryWrite, tool.Destructive, "clear_lyrics_queue", "Empty the lyrics queue.",
		func(_ context.Context, _ tool.None) (any, error) { return tool.Done(s.ClearLyricsQueue()) })
}
