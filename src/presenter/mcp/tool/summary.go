package tool

import (
	"strings"

	"github.com/contre95/soulsolid/src/music"
)

// The summaries below are the compact forms used in list results.

func artistNames(roles []music.ArtistRole) string {
	var names []string
	for _, r := range roles {
		if r.Artist != nil {
			names = append(names, r.Artist.Name)
		}
	}
	return strings.Join(names, ", ")
}

// Track summarizes a track.
func Track(t *music.Track) map[string]any {
	album := ""
	if t.Album != nil {
		album = t.Album.Title
	}
	return map[string]any{"id": t.ID, "type": "track", "title": t.Title, "artists": artistNames(t.Artists), "album": album, "duration": t.Metadata.Duration}
}

// Album summarizes an album.
func Album(a *music.Album) map[string]any {
	year := 0
	if !a.ReleaseDate.IsZero() {
		year = a.ReleaseDate.Year()
	}
	return map[string]any{"id": a.ID, "type": "album", "title": a.Title, "artists": artistNames(a.Artists), "year": year}
}

// Artist summarizes an artist.
func Artist(a *music.Artist) map[string]any {
	return map[string]any{"id": a.ID, "type": "artist", "name": a.Name}
}

// QueueItems summarizes import or lyrics queue items.
func QueueItems(items map[string]music.QueueItem) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		entry := map[string]any{"id": item.ID, "types": item.Types, "job_id": item.JobID, "timestamp": item.Timestamp}
		if item.Track != nil {
			track := Track(item.Track)
			track["track_id"] = track["id"]
			delete(track, "id")
			delete(track, "type")
			for k, v := range track {
				entry[k] = v
			}
		}
		meta := map[string]string{}
		for k, v := range item.Metadata {
			// New lyrics can be huge; expose only their presence.
			if k == "new_lyrics" {
				k, v = "has_new_lyrics", "true"
			}
			meta[k] = v
		}
		if len(meta) > 0 {
			entry["metadata"] = meta
		}
		out = append(out, entry)
	}
	return out
}
