// This file exposes the library over the Model Context Protocol. Like the web
// Handler, it is a presenter over the same Service.
package library

import (
	"context"
	"errors"
	"strings"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/music"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

type searchInput struct {
	Query string `json:"query,omitempty" jsonschema:"matches title, artist and album; omit to browse all tracks"`
	Limit int    `json:"limit,omitempty" jsonschema:"results per page, default 20, max 100"`
	Page  int    `json:"page,omitempty" jsonschema:"page number, starting at 1"`
}

// found returns item, or an error when the repository has no such item.
func found[T any](item *T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, errors.New("not found")
	}
	return item, nil
}

// RegisterMCPTools registers the library tools.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.LibraryRead, tool.Read, "search_library",
		"Search the library for tracks, albums and artists. Use a result's id and type with get_track, get_album or get_artist.",
		func(ctx context.Context, in searchInput) (any, error) {
			limit, page := tool.Limit(in.Limit, 20), max(in.Page, 1)
			found, err := s.UnifiedSearch(ctx, music.TrackFilter{TextSearch: strings.TrimSpace(in.Query)}, limit, (page-1)*limit)
			if err != nil {
				return nil, err
			}
			results := []map[string]any{}
			for _, a := range found.Albums {
				results = append(results, tool.Album(a))
			}
			for _, a := range found.Artists {
				results = append(results, tool.Artist(a))
			}
			for _, t := range found.Tracks {
				results = append(results, tool.Track(t))
			}
			return map[string]any{"results": results, "total_count": found.Total, "page": page, "limit": limit}, nil
		})

	tool.Add(srv, access.LibraryRead, tool.Read, "get_track", "Get a track's full metadata, lyrics and fingerprint.",
		func(ctx context.Context, in tool.ID) (any, error) { return found(s.GetTrack(ctx, in.ID)) })
	tool.Add(srv, access.LibraryRead, tool.Read, "get_album", "Get an album.",
		func(ctx context.Context, in tool.ID) (any, error) { return found(s.GetAlbum(ctx, in.ID)) })
	tool.Add(srv, access.LibraryRead, tool.Read, "get_artist", "Get an artist.",
		func(ctx context.Context, in tool.ID) (any, error) { return found(s.GetArtist(ctx, in.ID)) })

	tool.Add(srv, access.LibraryRead, tool.Read, "library_stats", "Count tracks, artists and albums, and the storage used in bytes.",
		func(ctx context.Context, _ tool.None) (any, error) {
			tracks, err1 := s.GetTracksCount(ctx)
			artists, err2 := s.GetArtists(ctx)
			albums, err3 := s.GetAlbums(ctx)
			size, err4 := s.GetStorageSize(ctx)
			if err := errors.Join(err1, err2, err3, err4); err != nil {
				return nil, err
			}
			return map[string]any{"tracks": tracks, "artists": len(artists), "albums": len(albums), "storage_bytes": size}, nil
		})

	tool.Add(srv, access.LibraryRead, tool.Read, "get_library_tree",
		"Get the file tree of the library. Large libraries are truncated; prefer search_library.",
		func(_ context.Context, _ tool.None) (any, error) {
			tree, err := s.GetLibraryFileTree()
			if err != nil {
				return nil, err
			}
			return tool.Truncate(tree), nil
		})

	tool.Add(srv, access.LibraryDelete, tool.Destructive, "delete_track", "Permanently delete a track and its file.",
		func(ctx context.Context, in tool.ID) (any, error) { return tool.Done(s.DeleteTrack(ctx, in.ID)) })
	tool.Add(srv, access.LibraryDelete, tool.Destructive, "delete_album", "Permanently delete an album and its tracks.",
		func(ctx context.Context, in tool.ID) (any, error) { return tool.Done(s.DeleteAlbum(ctx, in.ID)) })
	tool.Add(srv, access.LibraryDelete, tool.Destructive, "delete_artist", "Permanently delete an artist and their tracks.",
		func(ctx context.Context, in tool.ID) (any, error) { return tool.Done(s.DeleteArtist(ctx, in.ID)) })
}
