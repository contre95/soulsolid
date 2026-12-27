// This file exposes tagging over the Model Context Protocol.
package metadata

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/music"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

// tagsInput uses pointers so that an omitted field keeps its value and an empty
// string clears it.
type tagsInput struct {
	TrackID       string  `json:"track_id"`
	Title         string  `json:"title,omitempty"`
	ArtistIDs     string  `json:"artist_ids,omitempty" jsonschema:"comma-separated artist IDs"`
	AlbumID       string  `json:"album_id,omitempty"`
	AlbumArtistID string  `json:"album_artist_id,omitempty"`
	Year          *string `json:"year,omitempty"`
	Genre         *string `json:"genre,omitempty"`
	TrackNumber   *string `json:"track_number,omitempty"`
	DiscNumber    *string `json:"disc_number,omitempty"`
	Composer      *string `json:"composer,omitempty"`
	ISRC          *string `json:"isrc,omitempty"`
	Lyrics        *string `json:"lyrics,omitempty"`
}

type providerInput struct {
	TrackID  string `json:"track_id"`
	Provider string `json:"provider" jsonschema:"musicbrainz, discogs or deezer"`
}

type previewInput struct {
	TrackID  string `json:"track_id"`
	Provider string `json:"provider"`
	Index    int    `json:"index,omitempty" jsonschema:"index of the search result, default 0"`
}

type trackInput struct {
	TrackID string `json:"track_id"`
}

// tagFormData overlays in on the track's current values. UpdateTrackTags takes
// the whole form the web UI submits, so every field has to be filled.
func tagFormData(t *music.Track, in tagsInput) map[string]string {
	f := map[string]string{
		"title":         t.Title,
		"year":          strconv.Itoa(t.Metadata.Year),
		"genre":         t.Metadata.Genre,
		"track_number":  strconv.Itoa(t.Metadata.TrackNumber),
		"disc_number":   strconv.Itoa(t.Metadata.DiscNumber),
		"composer":      t.Metadata.Composer,
		"lyrics":        t.Metadata.Lyrics,
		"isrc":          t.ISRC,
		"title_version": t.TitleVersion,
		"source":        t.MetadataSource.Source,
		"source_url":    t.MetadataSource.MetadataSourceURL,
		"bpm":           strconv.FormatFloat(t.Metadata.BPM, 'f', -1, 64),
		"gain":          strconv.FormatFloat(t.Metadata.Gain, 'f', -1, 64),
		"has_lyrics":    strconv.FormatBool(t.HasLyrics),
	}
	var artistIDs []string
	for _, r := range t.Artists {
		if r.Artist != nil && r.Artist.ID != "" {
			artistIDs = append(artistIDs, r.Artist.ID)
		}
	}
	f["artist_ids"] = strings.Join(artistIDs, ",")
	if t.Album != nil {
		f["album_id"] = t.Album.ID
	}

	for key, value := range map[string]string{"title": in.Title, "artist_ids": in.ArtistIDs, "album_id": in.AlbumID, "album_artist_id": in.AlbumArtistID} {
		if value != "" {
			f[key] = value
		}
	}
	for key, value := range map[string]*string{
		"year": in.Year, "genre": in.Genre, "track_number": in.TrackNumber, "disc_number": in.DiscNumber,
		"composer": in.Composer, "isrc": in.ISRC, "lyrics": in.Lyrics,
	} {
		if value != nil {
			f[key] = *value
		}
	}
	if in.Lyrics != nil {
		f["has_lyrics"] = "true"
	}
	return f
}

func (s *Service) findTrack(ctx context.Context, id string) (*music.Track, error) {
	track, err := s.libraryRepo.GetTrack(ctx, id)
	if err == nil && track == nil {
		err = errors.New("track not found")
	}
	return track, err
}

// RegisterMCPTools registers the metadata tools.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.LibraryWrite, tool.Destructive, "update_track_tags",
		"Write tags to a track's file and the database. Omitted fields are kept; an empty string clears year, genre, track_number, disc_number, composer, isrc or lyrics. Artists and albums are referenced by ID.",
		func(ctx context.Context, in tagsInput) (any, error) {
			track, err := s.findTrack(ctx, in.TrackID)
			if err != nil {
				return nil, err
			}
			return tool.Done(s.UpdateTrackTags(ctx, in.TrackID, tagFormData(track, in)))
		})

	tool.Add(srv, access.LibraryRead, tool.Read, "search_metadata_provider", "Search a metadata provider for tags matching a track.",
		func(ctx context.Context, in providerInput) (any, error) {
			tracks, err := s.SearchTrackMetadata(ctx, in.TrackID, in.Provider)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for i, t := range tracks {
				result := tool.Track(t)
				delete(result, "id") // provider results are not library tracks
				result["index"] = i
				result["year"] = t.Metadata.Year
				result["genre"] = t.Metadata.Genre
				result["source_url"] = t.MetadataSource.MetadataSourceURL
				out = append(out, result)
			}
			return out, nil
		})

	tool.Add(srv, access.LibraryRead, tool.Read, "get_provider_track",
		"Preview a provider result merged with the track's current tags. Nothing is saved; use update_track_tags.",
		func(ctx context.Context, in previewInput) (any, error) {
			tracks, err := s.SearchTrackMetadata(ctx, in.TrackID, in.Provider)
			if err != nil {
				return nil, err
			}
			if in.Index < 0 || in.Index >= len(tracks) {
				return nil, errors.New("invalid result index")
			}
			current, err := s.GetTrackFileTags(ctx, in.TrackID)
			if err != nil {
				return nil, err
			}
			return s.MergeFetchedData(current, tracks[in.Index]), nil
		})

	tool.Add(srv, access.LibraryWrite, tool.Write, "fingerprint_track", "Compute and store a track's Chromaprint fingerprint and AcoustID.",
		func(ctx context.Context, in trackInput) (any, error) {
			return tool.Done(s.AddChromaprintAndAcoustID(ctx, in.TrackID))
		})

	tool.Add(srv, access.LibraryWrite, tool.Write, "run_acoustid_analysis", "Start a job that fingerprints unidentified tracks.",
		func(ctx context.Context, _ tool.None) (any, error) { return tool.Job(s.StartAcoustIDAnalysis(ctx)) })
}
