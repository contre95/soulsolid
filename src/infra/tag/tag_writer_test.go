package tag

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/contre95/soulsolid/src/features/config"
	"github.com/contre95/soulsolid/src/music"
	"github.com/stretchr/testify/require"
	"go.senan.xyz/taglib"
)

// encoderArguments are the ffmpeg options that encode each supported format.
// Ogg Vorbis uses ffmpeg's own encoder, which is stereo only, because many
// builds come without libvorbis.
var encoderArguments = map[string][]string{
	".mp3":  {"-c:a", "libmp3lame"},
	".flac": {"-c:a", "flac"},
	".m4a":  {"-c:a", "aac"},
	".ogg":  {"-c:a", "vorbis", "-strict", "experimental", "-ac", "2"},
	".opus": {"-c:a", "libopus"},
	".wav":  {"-c:a", "pcm_s16le"},
}

// supportedFormats returns the extensions of the supported formats, sorted.
func supportedFormats() []string {
	return slices.Sorted(maps.Keys(encoderArguments))
}

// newAudioFile encodes one second of a sine tone without tags, in the format of
// givenExtension, and returns its path. Further ffmpeg options can be given. The
// test is skipped when ffmpeg is not installed.
func newAudioFile(t *testing.T, givenExtension string, givenOptions ...string) string {
	t.Helper()

	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found in PATH")
	}

	path := filepath.Join(t.TempDir(), "track"+givenExtension)
	arguments := []string{"-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "sine=duration=1", "-map_metadata", "-1", "-fflags", "+bitexact"}
	arguments = append(arguments, encoderArguments[givenExtension]...)
	arguments = append(arguments, givenOptions...)
	output, err := exec.Command(ffmpeg, append(arguments, path)...).CombinedOutput()
	require.NoError(t, err, string(output))
	return path
}

// newImage returns a square image with sides of the given size.
func newImage(size int) image.Image {
	return image.NewPaletted(image.Rect(0, 0, size, size), color.Palette{color.White, color.Black})
}

// encodeImage returns a square image with sides of the given size, encoded as
// jpeg, png or gif.
func encodeImage(t *testing.T, givenFormat string, givenSize int) []byte {
	t.Helper()

	var encoded bytes.Buffer
	switch givenFormat {
	case "jpeg":
		require.NoError(t, jpeg.Encode(&encoded, newImage(givenSize), nil))
	case "png":
		require.NoError(t, png.Encode(&encoded, newImage(givenSize)))
	case "gif":
		require.NoError(t, gif.Encode(&encoded, newImage(givenSize), nil))
	}
	return encoded.Bytes()
}

// artistRoles returns the named artists in the main role.
func artistRoles(names ...string) []music.ArtistRole {
	roles := make([]music.ArtistRole, len(names))
	for i, name := range names {
		roles[i] = music.ArtistRole{Artist: &music.Artist{Name: name}, Role: "main"}
	}
	return roles
}

// newTrack returns a track with a value in every field the writer stores.
func newTrack(t *testing.T) *music.Track {
	t.Helper()

	return &music.Track{
		Title:                  "Round Trip",
		TitleVersion:           "Live",
		Artists:                artistRoles("Artist One", "Artist Two"),
		ISRC:                   "USRC17607839",
		ChromaprintFingerprint: "AQADtFmUaEmUJEqS",
		Attributes:             map[string]string{"acoustid": "9ff43b6a-4f16-427c-93c2-92307ca505e0"},
		Album: &music.Album{
			Title:       "Test Album",
			Artists:     artistRoles("Album Artist"),
			Label:       "Test Label",
			Barcode:     "0123456789012",
			ArtworkData: encodeImage(t, "jpeg", 16),
		},
		Metadata: music.Metadata{
			Composer:    "Test Composer",
			Genre:       "Rock",
			Year:        2001,
			TrackNumber: 3,
			DiscNumber:  2,
			Lyrics:      "first line\nsecond line",
			BPM:         120,
			Gain:        -6.5,
		},
	}
}

// writeTrack writes givenTrack into the file with the artwork left unresized.
func writeTrack(t *testing.T, givenPath string, givenTrack *music.Track) error {
	t.Helper()

	return NewTagWriter(config.EmbeddedArtwork{}).WriteFileTags(t.Context(), givenPath, givenTrack)
}

// storedTags returns the tags TagLib finds in the file.
func storedTags(t *testing.T, givenPath string) map[string][]string {
	t.Helper()

	tags, err := taglib.ReadTags(givenPath)
	require.NoError(t, err)
	return tags
}

// changedKeys returns, sorted, the keys whose values differ between two sets of tags.
func changedKeys(before, after map[string][]string) []string {
	changed := []string{}
	for key := range before {
		if !slices.Equal(before[key], after[key]) {
			changed = append(changed, key)
		}
	}
	for key := range after {
		if _, found := before[key]; !found {
			changed = append(changed, key)
		}
	}
	slices.Sort(changed)
	return changed
}

// Each format stores the fields under its own keys: Vorbis comments repeat the
// artist and have a legacy YEAR, while MP3, WAV and MP4 join the artists into
// one value, and MP3 and WAV keep the title version as the subtitle.
func TestWriteFileTags_StoredTags(t *testing.T) {
	joinedArtists := []string{"Artist One / Artist Two"}
	repeatedArtists := []string{"Artist One", "Artist Two"}

	tests := []struct {
		name           string
		givenExtension string
		expectedTags   map[string][]string
	}{
		{
			name:           "success: MP3 joins artists and stores the version as subtitle",
			givenExtension: ".mp3",
			expectedTags:   map[string][]string{"ARTIST": joinedArtists, "SUBTITLE": {"Live"}, "VERSION": nil, "YEAR": nil},
		},
		{
			name:           "success: WAV joins artists and stores the version as subtitle",
			givenExtension: ".wav",
			expectedTags:   map[string][]string{"ARTIST": joinedArtists, "SUBTITLE": {"Live"}, "VERSION": nil, "YEAR": nil},
		},
		{
			name:           "success: M4A joins artists",
			givenExtension: ".m4a",
			expectedTags:   map[string][]string{"ARTIST": joinedArtists, "SUBTITLE": nil, "VERSION": {"Live"}, "YEAR": nil},
		},
		{
			name:           "success: FLAC repeats artists and stores the legacy year",
			givenExtension: ".flac",
			expectedTags:   map[string][]string{"ARTIST": repeatedArtists, "SUBTITLE": nil, "VERSION": {"Live"}, "YEAR": {"2001"}},
		},
		{
			name:           "success: OGG repeats artists and stores the legacy year",
			givenExtension: ".ogg",
			expectedTags:   map[string][]string{"ARTIST": repeatedArtists, "SUBTITLE": nil, "VERSION": {"Live"}, "YEAR": {"2001"}},
		},
		{
			name:           "success: OPUS repeats artists and stores the legacy year",
			givenExtension: ".opus",
			expectedTags:   map[string][]string{"ARTIST": repeatedArtists, "SUBTITLE": nil, "VERSION": {"Live"}, "YEAR": {"2001"}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := newAudioFile(t, test.givenExtension)
			require.NoError(t, writeTrack(t, path, newTrack(t)))

			expectedTags := map[string][]string{
				"TITLE":                   {"Round Trip"},
				"ALBUM":                   {"Test Album"},
				"ALBUMARTIST":             {"Album Artist"},
				"DATE":                    {"2001"},
				"GENRE":                   {"Rock"},
				"ISRC":                    {"USRC17607839"},
				"TRACKNUMBER":             {"3"},
				"DISCNUMBER":              {"2"},
				"COMPOSER":                {"Test Composer"},
				"LYRICS":                  {"first line\nsecond line"},
				"BPM":                     {"120"},
				"REPLAYGAIN_TRACK_GAIN":   {"-6.50 dB"},
				"CHROMAPRINT_FINGERPRINT": {"AQADtFmUaEmUJEqS"},
				"ACOUSTID_ID":             {"9ff43b6a-4f16-427c-93c2-92307ca505e0"},
				"LABEL":                   {"Test Label"},
				"BARCODE":                 {"0123456789012"},
			}
			maps.Copy(expectedTags, test.expectedTags)

			actualTags := storedTags(t, path)
			for key, expectedValues := range expectedTags {
				require.Equal(t, expectedValues, actualTags[key], key)
			}
		})
	}
}

// Writing a track changes only the tags whose value changed. The file keeps its
// own form of the others, such as a full date or a second genre, and the tags
// soulsolid doesn't know.
func TestWriteFileTags_ChangedTags(t *testing.T) {
	tests := []struct {
		name            string
		givenChange     func(track *music.Track)
		expectedChanged []string
	}{
		{
			name:            "success: unchanged track changes nothing",
			givenChange:     func(track *music.Track) {},
			expectedChanged: []string{},
		},
		{
			name:            "success: new title changes only the title",
			givenChange:     func(track *music.Track) { track.Title = "New Title" },
			expectedChanged: []string{"TITLE"},
		},
		{
			name:            "success: new track number changes only the track number",
			givenChange:     func(track *music.Track) { track.Metadata.TrackNumber = 4 },
			expectedChanged: []string{"TRACKNUMBER"},
		},
		{
			name: "success: cleared fields are removed",
			givenChange: func(track *music.Track) {
				track.Metadata.Genre = ""
				track.Metadata.Lyrics = ""
			},
			expectedChanged: []string{"GENRE", "LYRICS"},
		},
		{
			name: "success: missing version and gain stay in the file",
			givenChange: func(track *music.Track) {
				track.TitleVersion = ""
				track.Metadata.Gain = 0
			},
			expectedChanged: []string{},
		},
		{
			name: "success: missing fingerprint and AcoustID stay in the file",
			givenChange: func(track *music.Track) {
				track.ChromaprintFingerprint = ""
				track.Attributes = nil
			},
			expectedChanged: []string{},
		},
	}

	for _, test := range tests {
		for _, extension := range supportedFormats() {
			t.Run(test.name+" in "+extension, func(t *testing.T) {
				path := newAudioFile(t, extension)
				require.NoError(t, writeTrack(t, path, newTrack(t)))
				require.NoError(t, taglib.WriteTags(path, map[string][]string{
					"ARTIST":              {"Artist One feat. Artist Two"},
					"COMMENT":             {"a comment"},
					"DATE":                {"2001-05-17"},
					"GENRE":               {"Rock", "Pop"},
					"MUSICBRAINZ_TRACKID": {"8f8c4b2e-0000-4000-8000-000000000000"},
					"MY_CUSTOM":           {"custom"},
					"TRACKNUMBER":         {"3/12"},
				}, 0))
				tagsBefore := storedTags(t, path)

				track, err := NewTagReader().ReadFileTags(t.Context(), path)
				require.NoError(t, err)
				test.givenChange(track)
				require.NoError(t, writeTrack(t, path, track))

				actualChanged := changedKeys(tagsBefore, storedTags(t, path))
				require.Equal(t, test.expectedChanged, actualChanged)
			})
		}
	}
}

// A new cover replaces the one in the file, and no cover leaves it there.
func TestWriteFileTags_Artwork(t *testing.T) {
	tests := []struct {
		name          string
		givenArtwork  []byte
		expectedWidth int
	}{
		{
			name:          "success: new cover replaces the old one",
			givenArtwork:  encodeImage(t, "png", 24),
			expectedWidth: 24,
		},
		{
			name:          "success: no cover keeps the old one",
			expectedWidth: 16,
		},
		{
			name:          "success: invalid cover keeps the old one",
			givenArtwork:  []byte("not an image"),
			expectedWidth: 16,
		},
	}

	for _, test := range tests {
		for _, extension := range supportedFormats() {
			t.Run(test.name+" in "+extension, func(t *testing.T) {
				path := newAudioFile(t, extension)
				track := newTrack(t)
				require.NoError(t, writeTrack(t, path, track))
				track.Album.ArtworkData = test.givenArtwork
				require.NoError(t, writeTrack(t, path, track))

				properties, err := taglib.ReadProperties(path)
				require.NoError(t, err)
				require.Len(t, properties.Images, 1)

				artwork, _, err := NewTagReader().ReadArtwork(path)
				require.NoError(t, err)
				actualImage, _, err := image.DecodeConfig(bytes.NewReader(artwork))
				require.NoError(t, err)
				require.Equal(t, test.expectedWidth, actualImage.Width)
			})
		}
	}
}

func TestWriteFileTags_Error(t *testing.T) {
	tests := []struct {
		name          string
		givenFile     string
		expectedError string
	}{
		{
			name:          "fail: unsupported format",
			givenFile:     "track.txt",
			expectedError: "unsupported format: .txt",
		},
		{
			name:          "fail: file that is not audio",
			givenFile:     "track.flac",
			expectedError: "failed to read the current tags: invalid file",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), test.givenFile)
			require.NoError(t, os.WriteFile(path, []byte("not audio"), 0o644))

			actualError := writeTrack(t, path, newTrack(t))
			require.EqualError(t, actualError, test.expectedError)
		})
	}
}

// Artwork is embedded as JPEG or PNG, shrunk to the configured size.
func TestPrepareTagLibArtwork(t *testing.T) {
	tests := []struct {
		name             string
		givenConfig      config.EmbeddedArtwork
		givenArtwork     []byte
		expectedMIMEType string
		expectedError    string
		expectedWidth    int
	}{
		{
			name:             "success: JPEG stays JPEG",
			givenArtwork:     encodeImage(t, "jpeg", 16),
			expectedMIMEType: "image/jpeg",
			expectedWidth:    16,
		},
		{
			name:             "success: PNG stays PNG",
			givenArtwork:     encodeImage(t, "png", 16),
			expectedMIMEType: "image/png",
			expectedWidth:    16,
		},
		{
			name:             "success: GIF becomes JPEG",
			givenArtwork:     encodeImage(t, "gif", 16),
			expectedMIMEType: "image/jpeg",
			expectedWidth:    16,
		},
		{
			name:             "success: image of the configured size is kept",
			givenConfig:      config.EmbeddedArtwork{Enabled: true, Size: 16},
			givenArtwork:     encodeImage(t, "jpeg", 16),
			expectedMIMEType: "image/jpeg",
			expectedWidth:    16,
		},
		{
			name:             "success: image one pixel over the configured size is shrunk",
			givenConfig:      config.EmbeddedArtwork{Enabled: true, Size: 16},
			givenArtwork:     encodeImage(t, "jpeg", 17),
			expectedMIMEType: "image/jpeg",
			expectedWidth:    16,
		},
		{
			name:          "fail: data that is not an image",
			givenArtwork:  []byte("not an image"),
			expectedError: "failed to decode image: image: unknown format",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualArtwork, actualMIMEType, actualError := NewTagWriter(test.givenConfig).prepareTagLibArtwork(test.givenArtwork)
			if test.expectedError != "" {
				require.EqualError(t, actualError, test.expectedError)
				return
			}
			require.NoError(t, actualError)
			require.Equal(t, test.expectedMIMEType, actualMIMEType)

			actualImage, _, err := image.DecodeConfig(bytes.NewReader(actualArtwork))
			require.NoError(t, err)
			require.Equal(t, test.expectedWidth, actualImage.Width)
		})
	}
}
