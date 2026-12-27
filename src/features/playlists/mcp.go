// This file exposes playlists over the Model Context Protocol.
package playlists

import (
	"context"
	"errors"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/music"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

type createInput struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type updateInput struct {
	ID          string  `json:"id" jsonschema:"playlist ID"`
	Name        string  `json:"name,omitempty" jsonschema:"new name; omit to keep"`
	Description *string `json:"description,omitempty" jsonschema:"new description; omit to keep"`
}

type addInput struct {
	PlaylistID string `json:"playlist_id"`
	ItemType   string `json:"item_type" jsonschema:"track, album or artist"`
	ItemID     string `json:"item_id"`
}

type removeInput struct {
	PlaylistID string `json:"playlist_id"`
	TrackID    string `json:"track_id"`
}

func summary(p *music.Playlist) map[string]any {
	return map[string]any{"id": p.ID, "name": p.Name, "description": p.Description, "track_count": len(p.Tracks)}
}

// find returns the playlist, or an error when there is none with that ID.
func (s *Service) find(ctx context.Context, id string) (*music.Playlist, error) {
	p, err := s.GetPlaylist(ctx, id)
	if err == nil && p == nil {
		err = errors.New("playlist not found")
	}
	return p, err
}

// RegisterMCPTools registers the playlist tools.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.PlaylistsRead, tool.Read, "list_playlists", "List all playlists.",
		func(ctx context.Context, _ tool.None) (any, error) {
			playlists, err := s.GetAllPlaylists(ctx)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, p := range playlists {
				out = append(out, summary(p))
			}
			return out, nil
		})

	tool.Add(srv, access.PlaylistsRead, tool.Read, "get_playlist", "Get a playlist and its tracks.",
		func(ctx context.Context, in tool.ID) (any, error) {
			p, err := s.find(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			tracks := []map[string]any{}
			for _, t := range p.Tracks {
				tracks = append(tracks, tool.Track(t))
			}
			out := summary(p)
			out["tracks"] = tracks
			return out, nil
		})

	tool.Add(srv, access.PlaylistsWrite, tool.Write, "create_playlist", "Create an empty playlist.",
		func(ctx context.Context, in createInput) (any, error) {
			if in.Name == "" {
				return nil, errors.New("name is required")
			}
			p, err := s.CreatePlaylist(ctx, in.Name, in.Description)
			if err != nil {
				return nil, err
			}
			return summary(p), nil
		})

	tool.Add(srv, access.PlaylistsWrite, tool.Write, "update_playlist", "Rename a playlist or change its description.",
		func(ctx context.Context, in updateInput) (any, error) {
			p, err := s.find(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			if in.Name != "" {
				p.Name = in.Name
			}
			if in.Description != nil {
				p.Description = *in.Description
			}
			return tool.Done(s.UpdatePlaylist(ctx, p))
		})

	tool.Add(srv, access.PlaylistsWrite, tool.Write, "add_to_playlist", "Add a track, or all tracks of an album or artist, to a playlist.",
		func(ctx context.Context, in addInput) (any, error) {
			return tool.Done(s.AddItemToPlaylist(ctx, in.PlaylistID, in.ItemType, in.ItemID))
		})

	tool.Add(srv, access.PlaylistsWrite, tool.Destructive, "remove_from_playlist", "Remove a track from a playlist.",
		func(ctx context.Context, in removeInput) (any, error) {
			return tool.Done(s.RemoveTrackFromPlaylist(ctx, in.PlaylistID, in.TrackID))
		})

	tool.Add(srv, access.PlaylistsDelete, tool.Destructive, "delete_playlist", "Delete a playlist. Its tracks stay in the library.",
		func(ctx context.Context, in tool.ID) (any, error) { return tool.Done(s.DeletePlaylist(ctx, in.ID)) })
}
