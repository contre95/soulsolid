// This file exposes merging over the Model Context Protocol.
package merge

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

type findInput struct {
	Kind        string `json:"kind" jsonschema:"artist, album, genre or track"`
	IncludeKept bool   `json:"include_kept,omitempty" jsonschema:"tracks only: include groups marked as intentional duplicates"`
}

type mergeInput struct {
	Kind      string   `json:"kind" jsonschema:"artist, album or genre"`
	Canonical string   `json:"canonical" jsonschema:"ID or genre to keep; must be in members"`
	Members   []string `json:"members" jsonschema:"IDs or genres of the whole group"`
}

type mergeTracksInput struct {
	TrackIDs  []string `json:"track_ids" jsonschema:"every track of the group"`
	RemoveIDs []string `json:"remove_ids" jsonschema:"tracks to delete, a subset of track_ids"`
}

type keepInput struct {
	AcoustID string   `json:"acoustid" jsonschema:"group key from find_merge_groups"`
	TrackIDs []string `json:"track_ids"`
}

// checkDuplicates requires remove to belong to the group and the whole group to
// share one AcoustID, so merge_tracks can only delete real duplicates.
func (s *Service) checkDuplicates(ctx context.Context, group, remove []string) error {
	acoustID := ""
	for _, id := range group {
		track, err := s.library.GetTrack(ctx, id)
		if err != nil {
			return err
		}
		if track == nil {
			return fmt.Errorf("track not found: %s", id)
		}
		own := track.Attributes["acoustid"]
		if own == "" || (acoustID != "" && own != acoustID) {
			return errors.New("all track_ids must share the same AcoustID")
		}
		acoustID = own
	}
	for _, id := range remove {
		if !slices.Contains(group, id) {
			return fmt.Errorf("remove_ids must be a subset of track_ids: %s", id)
		}
	}
	return nil
}

// RegisterMCPTools registers the merge tools.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.LibraryRead, tool.Read, "find_merge_groups",
		"Find duplicates: artists, albums or genres with near-identical names, or tracks sharing an AcoustID.",
		func(ctx context.Context, in findInput) (any, error) {
			var groups []Group
			var err error
			switch Kind(in.Kind) {
			case KindArtist:
				groups, err = s.FindArtistGroups(ctx)
			case KindAlbum:
				groups, err = s.FindAlbumGroups(ctx)
			case KindGenre:
				groups, err = s.FindGenreGroups(ctx)
			case KindTrack:
				groups, err = s.FindTrackGroups(ctx, in.IncludeKept)
			default:
				err = errors.New("kind must be one of: artist, album, genre, track")
			}
			if err != nil {
				return nil, err
			}
			return groups, nil
		})

	tool.Add(srv, access.LibraryWrite, tool.Destructive, "merge_metadata",
		"Start a job that merges artists, albums or genres into one and rewrites file tags.",
		func(ctx context.Context, in mergeInput) (any, error) {
			kind := Kind(in.Kind)
			if kind != KindArtist && kind != KindAlbum && kind != KindGenre {
				return nil, errors.New("kind must be one of: artist, album, genre")
			}
			if len(in.Members) < 2 || !slices.Contains(in.Members, in.Canonical) {
				return nil, errors.New("members needs at least two items, including canonical")
			}
			return tool.Job(s.StartMerge(ctx, kind, in.Canonical, in.Members))
		})

	tool.Add(srv, access.LibraryDelete, tool.Destructive, "merge_tracks",
		"Start a job that deletes duplicate tracks and their files, keeping at least one of the group.",
		func(ctx context.Context, in mergeTracksInput) (any, error) {
			if err := s.checkDuplicates(ctx, in.TrackIDs, in.RemoveIDs); err != nil {
				return nil, err
			}
			return tool.Job(s.StartTrackMerge(ctx, in.TrackIDs, in.RemoveIDs))
		})

	tool.Add(srv, access.LibraryWrite, tool.Write, "keep_duplicate_tracks", "Mark a group of duplicate tracks as intentional.",
		func(ctx context.Context, in keepInput) (any, error) {
			return tool.Done(s.KeepTracks(ctx, in.AcoustID, in.TrackIDs))
		})
}
