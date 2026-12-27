// This file exposes downloading over the Model Context Protocol.
package downloading

import (
	"context"
	"errors"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

type searchInput struct {
	Downloader string `json:"downloader" jsonschema:"downloader name from list_downloaders"`
	Type       string `json:"type" jsonschema:"track, album, artist or link"`
	Query      string `json:"query" jsonschema:"search terms, or a URL when type is link"`
	Limit      int    `json:"limit,omitempty" jsonschema:"default 20, max 100"`
}

type downloadInput struct {
	Downloader string `json:"downloader"`
	ID         string `json:"id" jsonschema:"external ID from search_downloads"`
}

type downloadTracksInput struct {
	Downloader   string   `json:"downloader"`
	TrackIDs     []string `json:"track_ids" jsonschema:"external track IDs"`
	PlaylistName string   `json:"playlist_name,omitempty" jsonschema:"save the tracks as a playlist with this name"`
}

func summaries[T any](items []T, err error, summary func(*T) map[string]any) (any, error) {
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for i := range items {
		out = append(out, summary(&items[i]))
	}
	return out, nil
}

// RegisterMCPTools registers the download tools.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.DownloadsRead, tool.Read, "list_downloaders", "List downloader plugins with their status and capabilities.",
		func(_ context.Context, _ tool.None) (any, error) {
			out := map[string]any{}
			for name, status := range s.GetDownloaderStatuses() {
				entry := map[string]any{"status": status.Status, "message": status.Message}
				if caps, err := s.GetDownloaderCapabilities(name); err == nil {
					entry["capabilities"] = caps
				}
				out[name] = entry
			}
			return out, nil
		})

	tool.Add(srv, access.DownloadsRead, tool.Read, "search_downloads", "Search a downloader. Returns the external IDs to download.",
		func(_ context.Context, in searchInput) (any, error) {
			limit := tool.Limit(in.Limit, 20)
			switch in.Type {
			case "track":
				tracks, err := s.SearchTracks(in.Downloader, in.Query, limit)
				return summaries(tracks, err, tool.Track)
			case "album":
				albums, err := s.SearchAlbums(in.Downloader, in.Query, limit)
				return summaries(albums, err, tool.Album)
			case "artist":
				artists, err := s.SearchArtists(in.Downloader, in.Query, limit)
				return summaries(artists, err, tool.Artist)
			case "link":
				result, err := s.SearchLinks(in.Downloader, in.Query, limit)
				if err != nil {
					return nil, err
				}
				return result, nil
			}
			return nil, errors.New("type must be one of: track, album, artist, link")
		})

	tool.Add(srv, access.DownloadsWrite, tool.Write, "download_track", "Start a job that downloads a track.",
		func(_ context.Context, in downloadInput) (any, error) {
			return tool.Job(s.DownloadTrack(in.Downloader, in.ID))
		})
	tool.Add(srv, access.DownloadsWrite, tool.Write, "download_album", "Start a job that downloads an album.",
		func(_ context.Context, in downloadInput) (any, error) {
			return tool.Job(s.DownloadAlbum(in.Downloader, in.ID))
		})
	tool.Add(srv, access.DownloadsWrite, tool.Write, "download_artist", "Start a job that downloads an artist's albums.",
		func(_ context.Context, in downloadInput) (any, error) {
			return tool.Job(s.DownloadArtist(in.Downloader, in.ID))
		})
	tool.Add(srv, access.DownloadsWrite, tool.Write, "download_tracks", "Start a job that downloads several tracks, optionally as a playlist.",
		func(_ context.Context, in downloadTracksInput) (any, error) {
			if len(in.TrackIDs) == 0 {
				return nil, errors.New("track_ids is required")
			}
			if in.PlaylistName != "" {
				return tool.Job(s.DownloadPlaylist(in.Downloader, in.TrackIDs, in.PlaylistName))
			}
			return tool.Job(s.DownloadTracks(in.Downloader, in.TrackIDs))
		})
}
