package tag

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/contre95/soulsolid/src/music"
	"go.senan.xyz/taglib"
)

// TagReader is an implementation of the MetadataReader interface that reads
// tags, audio properties and artwork with TagLib.
type TagReader struct{}

// NewTagReader creates a new TagReader
func NewTagReader() *TagReader {
	return &TagReader{}
}

// parseArtists parses a string containing multiple artists separated by common delimiters
func parseArtists(artistString string) []*music.Artist {
	if strings.TrimSpace(artistString) == "" {
		return nil
	}

	// Common delimiters: semicolon, slash, comma, "feat.", "ft.", "&"
	delimiters := []string{";", "/", ",", " feat. ", " ft. ", " & "}

	// Try each delimiter
	for _, delim := range delimiters {
		if strings.Contains(artistString, delim) {
			names := strings.Split(artistString, delim)
			artists := make([]*music.Artist, 0, len(names))
			for _, name := range names {
				name = strings.TrimSpace(name)
				if name != "" {
					artists = append(artists, &music.Artist{Name: name})
				}
			}
			if len(artists) > 0 {
				return artists
			}
		}
	}

	// If no delimiters found, treat as single artist
	return []*music.Artist{{Name: strings.TrimSpace(artistString)}}
}

// parseArtistValues parses each value of a multi-valued artist field with parseArtists.
func parseArtistValues(values []string) []*music.Artist {
	var artists []*music.Artist
	for _, value := range values {
		artists = append(artists, parseArtists(value)...)
	}
	return artists
}

// fileTags holds a file's tags as TagLib reports them, keyed by upper-cased
// field name: TagLib maps ID3 frames, MP4 atoms and Vorbis comments to common
// names such as ARTIST or ACOUSTID_ID, and repeats a value for each instance
// of a repeated field.
type fileTags map[string][]string

// readFileTags reads every tag of the file with TagLib.
func readFileTags(filePath string) (fileTags, error) {
	raw, err := taglib.ReadTags(filePath)
	if err != nil {
		return nil, err
	}
	tags := make(fileTags, len(raw))
	for key, values := range raw {
		key = strings.ToUpper(key)
		tags[key] = append(tags[key], values...)
	}
	return tags, nil
}

// first returns the first non-empty value of the first of keys the file has.
func (t fileTags) first(keys ...string) string {
	for _, key := range keys {
		for _, value := range t[key] {
			if value = strings.TrimSpace(value); value != "" {
				return value
			}
		}
	}
	return ""
}

// parseYear reads the year from a date such as 2001 or 2001-05-17.
func parseYear(date string) int {
	if len(date) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(date[:4])
	return year
}

// parseNumber reads a track or disc number such as 3 or 3/12.
func parseNumber(value string) int {
	number, _, _ := strings.Cut(value, "/")
	n, _ := strconv.Atoi(strings.TrimSpace(number))
	return n
}

// Read reads metadata from a music file.
func (r *TagReader) ReadFileTags(ctx context.Context, filePath string) (*music.Track, error) {
	tags, err := readFileTags(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read tags: %w", err)
	}
	track := r.trackFromTags(tags, filePath)
	// Try to extract basic audio properties
	r.extractAudioProperties(track)
	return track, nil
}

// trackFromTags returns the track a file's tags describe, without the audio
// properties.
func (r *TagReader) trackFromTags(tags fileTags, filePath string) *music.Track {
	// Parse multiple artists for track and album
	trackArtists := parseArtistValues(tags[taglib.Artist])
	albumArtists := parseArtistValues(tags[taglib.AlbumArtist])

	// Fall back to the track artists if there is no album artist
	if len(albumArtists) == 0 {
		albumArtists = parseArtistValues(tags[taglib.Artist])
	}

	track := &music.Track{
		Path:  filePath,
		Title: tags.first(taglib.Title),
		Album: &music.Album{
			Title:   tags.first(taglib.Album),
			Artists: make([]music.ArtistRole, 0, len(albumArtists)),
		},
		Artists: make([]music.ArtistRole, 0, len(trackArtists)),
		Metadata: music.Metadata{
			// YEAR is the legacy Vorbis field the writer adds next to DATE
			Year:        parseYear(tags.first(taglib.Date, "YEAR")),
			Genre:       tags.first(taglib.Genre),
			TrackNumber: parseNumber(tags.first(taglib.TrackNumber)),
			DiscNumber:  parseNumber(tags.first(taglib.DiscNumber)),
			Composer:    tags.first(taglib.Composer),
		},
		HasLyrics: true,
	}

	// Add track artists with "main" role
	for _, artist := range trackArtists {
		track.Artists = append(track.Artists, music.ArtistRole{
			Artist: artist,
			Role:   "main",
		})
	}

	// Add album artists with "main" role
	for _, artist := range albumArtists {
		track.Album.Artists = append(track.Album.Artists, music.ArtistRole{
			Artist: artist,
			Role:   "main",
		})
	}

	// Set format from file extension
	track.Format = strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), ".")

	// Try to read additional metadata from the remaining tags
	r.readAdditionalMetadata(tags, track)

	return track
}

// readAdditionalMetadata attempts to read additional metadata fields from tags
func (r *TagReader) readAdditionalMetadata(tags fileTags, track *music.Track) {
	// Try to read ISRC from the tags
	if isrc := r.findISRC(tags); isrc != "" {
		track.ISRC = isrc
	}

	// Try to read BPM from the tags
	if bpm := r.findBPM(tags); bpm > 0 {
		track.Metadata.BPM = bpm
	}

	// Try to read lyrics from tags. TagLib reports both ID3 USLT and the
	// TXXX:LYRICS frame older versions wrote to MP3 as LYRICS.
	if lyrics := tags.first(taglib.Lyrics, "UNSYNCEDLYRICS"); lyrics != "" {
		slog.Debug("Found lyrics in file", "path", track.Path, "lyrics", lyrics)
		track.Metadata.Lyrics = lyrics
		track.HasLyrics = true
	} else {
		slog.Debug("No lyrics found in file", "path", track.Path)
	}

	// Try to read chromaprint fingerprint from tags
	if fingerprint := tags.first("CHROMAPRINT_FINGERPRINT", "CHROMAPRINT", "FINGERPRINT"); fingerprint != "" {
		slog.Debug("Found chromaprint fingerprint in file", "path", track.Path, "fingerprint", fingerprint)
		track.ChromaprintFingerprint = fingerprint
	} else {
		slog.Debug("No chromaprint fingerprint found in file", "path", track.Path)
	}

	// Try to read AcoustID from tags
	if acoustID := tags.first(taglib.AcoustIDID, "ACOUSTID"); acoustID != "" {
		slog.Debug("Found AcoustID in file", "path", track.Path, "acoustID", acoustID)
		if track.Attributes == nil {
			track.Attributes = make(map[string]string)
		}
		track.Attributes["acoustid"] = acoustID
	} else {
		slog.Debug("No AcoustID found in file", "path", track.Path)
	}

	// ID3 keeps a title's version in its subtitle frame, which TagLib calls
	// SUBTITLE; the writer stores it there for MP3 and WAV and as VERSION elsewhere
	track.TitleVersion = tags.first("VERSION", taglib.Subtitle)

	// ReplayGain values read like "-6.50 dB"
	if gain := tags.first("REPLAYGAIN_TRACK_GAIN"); gain != "" {
		if value, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(gain), "dB")), 64); err == nil {
			track.Metadata.Gain = value
		}
	}
}

// extractAudioProperties reads the audio properties of the file with TagLib.
// They are left unset if TagLib cannot read the file.
func (r *TagReader) extractAudioProperties(track *music.Track) {
	props, err := taglib.ReadProperties(track.Path)
	// TagLib returns empty properties, not an error, for a file it can't parse
	if err == nil && props.Format == "" {
		err = taglib.ErrInvalidFile
	}
	if err != nil {
		slog.Warn("Failed to read audio properties", "path", track.Path, "error", err)
		return
	}

	track.Metadata.Duration = int(props.Length.Round(time.Second) / time.Second)
	track.Bitrate = int(props.BitRate)
	track.SampleRate = int(props.SampleRate)
	track.Channels = int(props.Channels)
	// Lossy formats have no bit depth. TagLib reports none for them, except
	// for AAC, where it returns the nominal 16 bits of the MP4 sample entry.
	if props.InnerCodec != "aac" {
		track.BitDepth = int(props.BitDepth)
	}
}

// findISRC returns the first ISRC in the tags
func (r *TagReader) findISRC(tags fileTags) string {
	strValue := tags.first(taglib.ISRC)
	if strValue == "" {
		slog.Debug("No ISRC found in standard fields")
		return ""
	}
	slog.Debug("Processing ISRC field", "value", strValue)
	// Handle multiple ISRCs separated by "/" - take only the first one
	if first, _, found := strings.Cut(strValue, "/"); found {
		if firstISRC := strings.TrimSpace(first); firstISRC != "" {
			slog.Debug("Returning first ISRC from slash-separated", "isrc", firstISRC)
			return firstISRC
		}
	}
	// Handle concatenated or overlong ISRCs by taking the first 12 characters
	if len(strValue) > 12 {
		result := strValue[:12]
		slog.Debug("Returning first 12 chars of long ISRC", "isrc", result)
		return result
	}
	slog.Debug("Returning ISRC as-is", "isrc", strValue)
	return strValue
}

// ReadArtwork reads embedded artwork from a music file.
// Returns the raw image bytes, MIME type, and any error.
// Returns nil bytes (no error) if the file has no embedded artwork.
func (r *TagReader) ReadArtwork(filePath string) ([]byte, string, error) {
	data, err := taglib.ReadImage(filePath)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read artwork: %w", err)
	}
	if len(data) == 0 {
		return nil, "", nil
	}
	data = trimImagePadding(data)

	// The type comes from the image bytes, falling back to JPEG
	mimeType := http.DetectContentType(data)
	if !strings.HasPrefix(mimeType, "image/") {
		mimeType = "image/jpeg"
	}

	return data, mimeType, nil
}

// imageSignatures are the leading bytes of the formats covers come in: JPEG,
// PNG, GIF and WebP.
var imageSignatures = [][]byte{{0xFF, 0xD8, 0xFF}, []byte("\x89PNG\r\n\x1a\n"), []byte("GIF8"), []byte("RIFF")}

// trimImagePadding drops the zero bytes some taggers leave in front of an
// embedded image. One wrote ID3v2 APIC frames whose UTF-16 description ends
// in three zero bytes instead of two, so TagLib, following the spec, returns
// the image after a stray 00 that browsers refuse to decode. Data that does
// not then start like an image is returned as it was.
func trimImagePadding(data []byte) []byte {
	trimmed := bytes.TrimLeft(data, "\x00")
	if len(trimmed) == len(data) || len(data)-len(trimmed) > 4 {
		return data
	}
	for _, signature := range imageSignatures {
		if bytes.HasPrefix(trimmed, signature) {
			return trimmed
		}
	}
	return data
}

// findBPM returns the BPM in the tags, or 0 if there is none
func (r *TagReader) findBPM(tags fileTags) float64 {
	strValue := tags.first(taglib.BPM)
	if strValue == "" {
		slog.Debug("No BPM found in standard fields")
		return 0
	}
	slog.Debug("Processing BPM field", "value", strValue)
	bpm, err := strconv.ParseFloat(strValue, 64)
	if err != nil || bpm <= 0 {
		slog.Debug("Failed to parse BPM", "value", strValue, "error", err)
		return 0
	}
	slog.Debug("Returning BPM", "bpm", bpm)
	return bpm
}
