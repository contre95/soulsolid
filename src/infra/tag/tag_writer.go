package tag

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	_ "image/gif"

	"github.com/contre95/soulsolid/src/features/config"
	"github.com/contre95/soulsolid/src/music"
	"github.com/nfnt/resize"
	"go.senan.xyz/taglib"
	_ "golang.org/x/image/webp"
)

// TagWriter implements writing tags into files for MP3, FLAC, Ogg Vorbis, Opus, MP4 and WAV
// formats with TagLib.
type TagWriter struct {
	artworkConfig config.EmbeddedArtwork
	mu            sync.Mutex
}

// NewTagWriter creates a new TagWriter.
func NewTagWriter(artworkConfig config.EmbeddedArtwork) *TagWriter {
	return &TagWriter{artworkConfig: artworkConfig}
}

// WriteFileTags writes metadata to the file.
func (t *TagWriter) WriteFileTags(ctx context.Context, filePath string, track *music.Track) error {
	ext := strings.ToLower(filepath.Ext(filePath))

	switch ext {
	case ".mp3", ".flac", ".m4a", ".ogg", ".opus", ".wav":
		return t.tagWithTagLib(filePath, track)
	default:
		return fmt.Errorf("unsupported format: %s", ext)
	}
}

// tagWithTagLib tags every supported format using TagLib. It writes TagLib's
// property keys, which TagLib maps to ID3v2 frames, Vorbis comments or MP4
// atoms, but only those whose value differs from the file's: see changedTags.
func (t *TagWriter) tagWithTagLib(filePath string, track *music.Track) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	current, err := readFileTags(filePath)
	if err != nil {
		return fmt.Errorf("failed to read the current tags: %w", err)
	}
	if tags := changedTags(current, track, filePath); len(tags) > 0 {
		if err := taglib.WriteTags(filePath, tags, 0); err != nil {
			return fmt.Errorf("failed to write tags: %w", err)
		}
	}
	if track.Album != nil && len(track.Album.ArtworkData) > 0 {
		t.embedArtwork(filePath, track.Album.ArtworkData)
	}

	slog.Info("Tagged file successfully", "filePath", filePath, "title", track.Title)

	return nil
}

// sameValue tells, for the keys tagLibTags writes from a track field, whether
// the file's tags, read back as a track, already hold the track's value. The
// file may spell the same value its own way: a full date for the year, a
// total after the track number, more genres after the first, or artists
// joined by "feat.".
var sameValue = map[string]func(file, track *music.Track) bool{
	taglib.Title:       func(f, t *music.Track) bool { return f.Title == t.Title },
	taglib.Artist:      func(f, t *music.Track) bool { return slices.Equal(roleNames(f.Artists), roleNames(t.Artists)) },
	taglib.Album:       func(f, t *music.Track) bool { return albumTitle(f) == albumTitle(t) },
	taglib.AlbumArtist: func(f, t *music.Track) bool { return slices.Equal(albumArtistNames(f), albumArtistNames(t)) },
	taglib.Date:        func(f, t *music.Track) bool { return f.Metadata.Year == t.Metadata.Year },
	"YEAR":             func(f, t *music.Track) bool { return f.Metadata.Year == t.Metadata.Year },
	taglib.Genre:       func(f, t *music.Track) bool { return f.Metadata.Genre == t.Metadata.Genre },
	taglib.TrackNumber: func(f, t *music.Track) bool { return f.Metadata.TrackNumber == t.Metadata.TrackNumber },
	taglib.DiscNumber:  func(f, t *music.Track) bool { return f.Metadata.DiscNumber == t.Metadata.DiscNumber },
	taglib.Composer:    func(f, t *music.Track) bool { return f.Metadata.Composer == t.Metadata.Composer },
	taglib.Lyrics:      func(f, t *music.Track) bool { return f.Metadata.Lyrics == t.Metadata.Lyrics },
	taglib.ISRC:        func(f, t *music.Track) bool { return f.ISRC == t.ISRC },
	taglib.BPM:         func(f, t *music.Track) bool { return f.Metadata.BPM == t.Metadata.BPM },
	"VERSION":          func(f, t *music.Track) bool { return f.TitleVersion == t.TitleVersion },
	taglib.Subtitle:    func(f, t *music.Track) bool { return f.TitleVersion == t.TitleVersion },
	"REPLAYGAIN_TRACK_GAIN": func(f, t *music.Track) bool {
		return f.Metadata.Gain == t.Metadata.Gain
	},
}

// keepWhenEmpty are the keys the library can lack a value for although the
// file has one, because the reader did not always read them: an empty value
// never removes them.
var keepWhenEmpty = map[string]bool{"VERSION": true, taglib.Subtitle: true, "REPLAYGAIN_TRACK_GAIN": true}

// changedTags returns the keys of tagLibTags(track) whose value differs from
// the file's current tags, so that writing a track changes only what changed
// and the file keeps its own form of every other value.
func changedTags(current fileTags, track *music.Track, filePath string) map[string][]string {
	file := (&TagReader{}).trackFromTags(current, filePath)
	tags := map[string][]string{}
	for key, values := range tagLibTags(track, filePath) {
		switch {
		case slices.Equal(current[key], values):
		case len(values) == 0 && keepWhenEmpty[key]:
		case sameValue[key] != nil && sameValue[key](file, track):
		default:
			tags[key] = values
		}
	}
	return tags
}

// roleNames returns the names of the artists in roles.
func roleNames(roles []music.ArtistRole) []string {
	var names []string
	for _, role := range roles {
		if role.Artist != nil && role.Artist.Name != "" {
			names = append(names, role.Artist.Name)
		}
	}
	return names
}

// albumTitle returns the title of the track's album, or "" for none.
func albumTitle(track *music.Track) string {
	if track.Album == nil {
		return ""
	}
	return track.Album.Title
}

// albumArtistNames returns the names of the track's album artists.
func albumArtistNames(track *music.Track) []string {
	if track.Album == nil {
		return nil
	}
	return roleNames(track.Album.Artists)
}

// tagLibTags returns every field of track under TagLib's property keys, for
// the file at filePath.
func tagLibTags(track *music.Track, filePath string) map[string][]string {
	ext := strings.ToLower(filepath.Ext(filePath))
	// WAV files carry an ID3v2 tag, as MP3 files do
	isID3 := ext == ".mp3" || ext == ".wav"
	// Many MP4 and ID3 readers only show the first value of an atom or a
	// frame, so multiple artists are joined into one value there. Vorbis
	// comments repeat the field instead.
	joinArtists := isID3 || ext == ".m4a"
	// ID3 keeps a title's version in its subtitle frame, TIT3
	versionKey := "VERSION"
	if isID3 {
		versionKey = taglib.Subtitle
	}

	// A key with no values removes the field, so a cleared value doesn't
	// leave the old one in the file. Keys left out of the map are untouched.
	tags := map[string][]string{
		taglib.Title:            tagLibValue(track.Title),
		taglib.Artist:           tagLibArtists(track.Artists, joinArtists),
		taglib.Date:             tagLibNumber(track.Metadata.Year),
		taglib.Genre:            tagLibValue(track.Metadata.Genre),
		taglib.ISRC:             tagLibValue(track.ISRC),
		taglib.TrackNumber:      tagLibNumber(track.Metadata.TrackNumber),
		taglib.DiscNumber:       tagLibNumber(track.Metadata.DiscNumber),
		taglib.Composer:         tagLibValue(track.Metadata.Composer),
		taglib.Lyrics:           tagLibValue(track.Metadata.Lyrics),
		taglib.BPM:              nil,
		versionKey:              tagLibValue(track.TitleVersion),
		"REPLAYGAIN_TRACK_GAIN": nil,
	}

	// Vorbis comments also get the legacy YEAR field. ID3 and MP4 have no
	// such field; DATE maps to their date frame and atom.
	if ext == ".flac" || ext == ".ogg" || ext == ".opus" {
		tags["YEAR"] = tags[taglib.Date]
	}
	if track.Metadata.BPM > 0 {
		tags[taglib.BPM] = []string{fmt.Sprintf("%.0f", track.Metadata.BPM)}
	}
	if track.Metadata.Gain != 0 {
		tags["REPLAYGAIN_TRACK_GAIN"] = []string{fmt.Sprintf("%.2f dB", track.Metadata.Gain)}
	}

	// These are only replaced when there is a new value.
	if track.ChromaprintFingerprint != "" {
		tags["CHROMAPRINT_FINGERPRINT"] = []string{track.ChromaprintFingerprint}
	}
	if track.Attributes != nil && track.Attributes["acoustid"] != "" {
		tags[taglib.AcoustIDID] = []string{track.Attributes["acoustid"]}
	}

	if track.Album != nil {
		tags[taglib.Album] = tagLibValue(track.Album.Title)
		tags[taglib.AlbumArtist] = tagLibArtists(track.Album.Artists, joinArtists)
		if track.Album.Label != "" {
			tags[taglib.Label] = []string{track.Album.Label}
		}
		if track.Album.Barcode != "" {
			tags[taglib.Barcode] = []string{track.Album.Barcode}
		}
	}
	return tags
}

// embedArtwork replaces the file's first embedded image with imgData, resized
// and converted as configured. A failure only loses the cover.
func (t *TagWriter) embedArtwork(filePath string, imgData []byte) {
	imgData, mimeType, err := t.prepareTagLibArtwork(imgData)
	if err != nil {
		slog.Warn("Artwork data is invalid, skipping embedding", "filePath", filePath, "error", err)
	} else if err := taglib.WriteImageOptions(filePath, imgData, 0, "Front Cover", "Cover", mimeType); err != nil {
		slog.Warn("Failed to embed artwork", "filePath", filePath, "error", err)
	} else {
		slog.Debug("Embedded artwork image", "filePath", filePath, "bytes", len(imgData), "mimeType", mimeType)
	}
}

// tagLibValue returns v as a TagLib property value, or no values when v is empty.
func tagLibValue(v string) []string {
	if v == "" {
		return nil
	}
	return []string{v}
}

// tagLibNumber returns n as a TagLib property value, or no values when n is not positive.
func tagLibNumber(n int) []string {
	if n <= 0 {
		return nil
	}
	return []string{strconv.Itoa(n)}
}

// tagLibArtists returns the artist names as TagLib property values, joined into one when join is set.
func tagLibArtists(roles []music.ArtistRole, join bool) []string {
	var names []string
	for _, ar := range roles {
		if ar.Artist != nil && ar.Artist.Name != "" {
			names = append(names, ar.Artist.Name)
		}
	}
	if join && len(names) > 1 {
		return []string{strings.Join(names, " / ")}
	}
	return names
}

// prepareTagLibArtwork resizes artwork as configured and returns it as JPEG
// or PNG. MP4 cover atoms have no widely read type for other formats, so
// anything else is converted to JPEG.
func (t *TagWriter) prepareTagLibArtwork(imgData []byte) ([]byte, string, error) {
	if t.artworkConfig.Enabled && t.artworkConfig.Size > 0 {
		resized, err := t.resizeImage(imgData, t.artworkConfig.Size)
		if err != nil {
			slog.Warn("Failed to resize artwork, using original", "error", err)
		} else {
			imgData = resized
		}
	}

	_, format, err := image.DecodeConfig(bytes.NewReader(imgData))
	if err != nil {
		return nil, "", fmt.Errorf("failed to decode image: %w", err)
	}
	switch format {
	case "jpeg":
		return imgData, "image/jpeg", nil
	case "png":
		return imgData, "image/png", nil
	}

	converted, err := t.convertToJPEG(imgData)
	if err != nil {
		return nil, "", err
	}
	slog.Debug("Converted artwork to JPEG", "format", format)
	return converted, "image/jpeg", nil
}

// convertToJPEG converts image data to JPEG format for better compatibility
func (t *TagWriter) convertToJPEG(imgData []byte) ([]byte, error) {
	// Decode image
	img, _, err := image.Decode(bytes.NewReader(imgData))
	if err != nil {
		return imgData, fmt.Errorf("failed to decode image for JPEG conversion: %w", err)
	}

	// Encode to JPEG
	var buf bytes.Buffer
	quality := t.artworkConfig.Quality
	if quality <= 0 {
		quality = 85
	}
	err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
	if err != nil {
		return imgData, fmt.Errorf("failed to encode image to JPEG: %w", err)
	}

	return buf.Bytes(), nil
}

// resizeImage resizes image data to fit within maxSize pixels, maintaining aspect ratio.
func (t *TagWriter) resizeImage(imgData []byte, maxSize int) ([]byte, error) {
	if maxSize <= 0 {
		return imgData, nil
	}

	// Decode image
	img, format, err := image.Decode(bytes.NewReader(imgData))
	if err != nil {
		return imgData, fmt.Errorf("failed to decode image: %w", err)
	}

	// Get current bounds
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	// Check if resizing is needed
	if width <= maxSize && height <= maxSize {
		return imgData, nil
	}

	// Calculate new dimensions
	if width > height {
		height = (height * maxSize) / width
		width = maxSize
	} else {
		width = (width * maxSize) / height
		height = maxSize
	}

	// Resize
	resizedImg := resize.Resize(uint(width), uint(height), img, resize.Lanczos3)

	// Encode back
	var buf bytes.Buffer
	switch strings.ToLower(format) {
	case "jpeg":
		quality := t.artworkConfig.Quality
		if quality <= 0 {
			quality = 85
		}
		err = jpeg.Encode(&buf, resizedImg, &jpeg.Options{Quality: quality})
	case "png":
		err = png.Encode(&buf, resizedImg)
	default:
		// Default to JPEG
		quality := t.artworkConfig.Quality
		if quality <= 0 {
			quality = 85
		}
		err = jpeg.Encode(&buf, resizedImg, &jpeg.Options{Quality: quality})
	}
	if err != nil {
		return imgData, fmt.Errorf("failed to encode resized image: %w", err)
	}

	return buf.Bytes(), nil
}
