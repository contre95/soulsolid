package tag

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/contre95/soulsolid/src/music"
	"github.com/stretchr/testify/require"
	"go.senan.xyz/taglib"
)

// id3v23WithPaddedCover returns an ID3v2.3 tag holding one APIC frame laid out
// as a tagger in the wild wrote it: a UTF-16 description, "Cover", ending in
// three zero bytes instead of two, so the image follows a stray 00.
func id3v23WithPaddedCover(image []byte) []byte {
	body := []byte{0x01}
	body = append(body, "image/jpeg\x00"...)
	body = append(body, 0x03)
	body = append(body, "\xfe\xff\x00C\x00o\x00v\x00e\x00r\x00\x00\x00"...)
	body = append(body, image...)

	frame := []byte("APIC")
	frame = binary.BigEndian.AppendUint32(frame, uint32(len(body)))
	frame = append(frame, 0, 0)
	frame = append(frame, body...)

	size := len(frame)
	tag := []byte{'I', 'D', '3', 3, 0, 0, byte(size >> 21 & 0x7f), byte(size >> 14 & 0x7f), byte(size >> 7 & 0x7f), byte(size & 0x7f)}
	return append(tag, frame...)
}

// What the writer stores in a file is read back the same, except for the label
// and barcode, which the reader does not read.
func TestReadFileTags_RoundTrip(t *testing.T) {
	for _, extension := range supportedFormats() {
		t.Run("success: every field is read back from "+extension, func(t *testing.T) {
			path := newAudioFile(t, extension)
			require.NoError(t, writeTrack(t, path, newTrack(t)))

			actualTrack, actualError := NewTagReader().ReadFileTags(t.Context(), path)
			require.NoError(t, actualError)

			expectedTrack := newTrack(t)
			expectedTrack.Path = path
			expectedTrack.Format = extension[1:]
			expectedTrack.HasLyrics = true
			expectedTrack.Album.Label = ""
			expectedTrack.Album.Barcode = ""
			expectedTrack.Album.ArtworkData = nil
			// Checked in TestReadFileTags_AudioProperties
			expectedTrack.Metadata.Duration = actualTrack.Metadata.Duration
			expectedTrack.Bitrate = actualTrack.Bitrate
			expectedTrack.SampleRate = actualTrack.SampleRate
			expectedTrack.Channels = actualTrack.Channels
			expectedTrack.BitDepth = actualTrack.BitDepth
			require.Equal(t, expectedTrack, actualTrack)
		})
	}
}

// A file without tags is an untitled track, so the import queues it as missing
// metadata instead of failed.
func TestReadFileTags_Untagged(t *testing.T) {
	for _, extension := range supportedFormats() {
		t.Run("success: no title, album or artists in "+extension, func(t *testing.T) {
			path := newAudioFile(t, extension)

			actualTrack, actualError := NewTagReader().ReadFileTags(t.Context(), path)
			require.NoError(t, actualError)
			require.Empty(t, actualTrack.Title)
			require.Empty(t, actualTrack.Album.Title)
			require.Empty(t, actualTrack.Artists)
		})
	}
}

// The album takes the track's artists when the file names no album artist.
func TestReadFileTags_AlbumArtists(t *testing.T) {
	tests := []struct {
		name                 string
		givenAlbumArtists    []music.ArtistRole
		expectedAlbumArtists []music.ArtistRole
	}{
		{
			name:                 "success: several album artists are all read",
			givenAlbumArtists:    artistRoles("Album Artist One", "Album Artist Two"),
			expectedAlbumArtists: artistRoles("Album Artist One", "Album Artist Two"),
		},
		{
			name:                 "success: no album artist falls back to every track artist",
			expectedAlbumArtists: artistRoles("Artist One", "Artist Two"),
		},
	}

	for _, test := range tests {
		for _, extension := range supportedFormats() {
			t.Run(test.name+" in "+extension, func(t *testing.T) {
				path := newAudioFile(t, extension)
				track := newTrack(t)
				track.Album.Artists = test.givenAlbumArtists
				require.NoError(t, writeTrack(t, path, track))

				actualTrack, actualError := NewTagReader().ReadFileTags(t.Context(), path)
				require.NoError(t, actualError)
				require.Equal(t, test.expectedAlbumArtists, actualTrack.Album.Artists)
			})
		}
	}
}

// Only lossless formats have a bit depth.
func TestReadFileTags_AudioProperties(t *testing.T) {
	tests := []struct {
		name               string
		givenExtension     string
		givenOptions       []string
		expectedSampleRate int
		expectedChannels   int
		expectedBitDepth   int
	}{
		{
			name:               "success: mono MP3",
			givenExtension:     ".mp3",
			givenOptions:       []string{"-ar", "32000", "-ac", "1"},
			expectedSampleRate: 32000,
			expectedChannels:   1,
		},
		{
			name:               "success: 16-bit FLAC",
			givenExtension:     ".flac",
			givenOptions:       []string{"-ar", "48000", "-ac", "2", "-sample_fmt", "s16"},
			expectedSampleRate: 48000,
			expectedChannels:   2,
			expectedBitDepth:   16,
		},
		{
			name:               "success: 24-bit FLAC",
			givenExtension:     ".flac",
			givenOptions:       []string{"-ar", "96000", "-ac", "2", "-sample_fmt", "s32"},
			expectedSampleRate: 96000,
			expectedChannels:   2,
			expectedBitDepth:   24,
		},
		{
			name:               "success: 16-bit WAV",
			givenExtension:     ".wav",
			givenOptions:       []string{"-ar", "44100", "-ac", "2"},
			expectedSampleRate: 44100,
			expectedChannels:   2,
			expectedBitDepth:   16,
		},
		{
			name:               "success: mono M4A",
			givenExtension:     ".m4a",
			givenOptions:       []string{"-ar", "22050", "-ac", "1"},
			expectedSampleRate: 22050,
			expectedChannels:   1,
		},
		{
			name:               "success: stereo OGG",
			givenExtension:     ".ogg",
			givenOptions:       []string{"-ar", "32000"},
			expectedSampleRate: 32000,
			expectedChannels:   2,
		},
		{
			name:               "success: stereo OPUS",
			givenExtension:     ".opus",
			givenOptions:       []string{"-ar", "48000", "-ac", "2"},
			expectedSampleRate: 48000,
			expectedChannels:   2,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := newAudioFile(t, test.givenExtension, test.givenOptions...)

			actualTrack, actualError := NewTagReader().ReadFileTags(t.Context(), path)
			require.NoError(t, actualError)
			require.Equal(t, 1, actualTrack.Metadata.Duration)
			require.Equal(t, test.expectedSampleRate, actualTrack.SampleRate)
			require.Equal(t, test.expectedChannels, actualTrack.Channels)
			require.Equal(t, test.expectedBitDepth, actualTrack.BitDepth)
			require.Positive(t, actualTrack.Bitrate)
		})
	}
}

func TestReadFileTags_Error(t *testing.T) {
	path := filepath.Join(t.TempDir(), "track.flac")
	require.NoError(t, os.WriteFile(path, []byte("not audio"), 0o644))

	tests := []struct {
		name          string
		givenPath     string
		expectedError string
	}{
		{
			name:          "fail: file that is not audio",
			givenPath:     path,
			expectedError: "failed to read tags: invalid file",
		},
		{
			name:          "fail: missing file",
			givenPath:     path + ".missing",
			expectedError: "failed to read tags: invalid file",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, actualError := NewTagReader().ReadFileTags(t.Context(), test.givenPath)
			require.EqualError(t, actualError, test.expectedError)
		})
	}
}

func TestReadArtwork(t *testing.T) {
	cover := encodeImage(t, "jpeg", 16)

	tests := []struct {
		name             string
		givenTag         []byte
		expectedArtwork  []byte
		expectedMIMEType string
	}{
		{
			name: "success: file without a cover has no artwork",
		},
		{
			name:             "success: stray zero byte before the cover is dropped",
			givenTag:         id3v23WithPaddedCover(cover),
			expectedArtwork:  cover,
			expectedMIMEType: "image/jpeg",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := newAudioFile(t, ".mp3", "-write_id3v1", "0", "-write_id3v2", "0")
			audio, err := os.ReadFile(path)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, append(test.givenTag, audio...), 0o644))

			actualArtwork, actualMIMEType, actualError := NewTagReader().ReadArtwork(path)
			require.NoError(t, actualError)
			require.Equal(t, test.expectedArtwork, actualArtwork)
			require.Equal(t, test.expectedMIMEType, actualMIMEType)
		})
	}
}

// Up to four zero bytes are dropped, and only in front of a known image format.
func TestTrimImagePadding(t *testing.T) {
	jpegData := "\xff\xd8\xff\xe0JFIF"
	pngData := "\x89PNG\r\n\x1a\nIHDR"

	tests := []struct {
		name         string
		givenData    string
		expectedData string
	}{
		{
			name:         "success: clean image is kept",
			givenData:    jpegData,
			expectedData: jpegData,
		},
		{
			name:         "success: one zero byte before a JPEG is dropped",
			givenData:    "\x00" + jpegData,
			expectedData: jpegData,
		},
		{
			name:         "success: four zero bytes before a PNG are dropped",
			givenData:    "\x00\x00\x00\x00" + pngData,
			expectedData: pngData,
		},
		{
			name:         "success: five zero bytes are too many to be padding",
			givenData:    "\x00\x00\x00\x00\x00" + jpegData,
			expectedData: "\x00\x00\x00\x00\x00" + jpegData,
		},
		{
			name:         "success: zero byte before anything else is kept",
			givenData:    "\x00garbage",
			expectedData: "\x00garbage",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualData := trimImagePadding([]byte(test.givenData))
			require.Equal(t, test.expectedData, string(actualData))
		})
	}
}

// Dates and numbers come in several forms, and only their leading part counts.
func TestTrackFromTags_Numbers(t *testing.T) {
	tests := []struct {
		name                string
		givenDate           string
		givenTrackNumber    string
		expectedYear        int
		expectedTrackNumber int
	}{
		{
			name:                "success: year and plain number",
			givenDate:           "2001",
			givenTrackNumber:    "3",
			expectedYear:        2001,
			expectedTrackNumber: 3,
		},
		{
			name:                "success: full date and number with a total",
			givenDate:           "2001-05-17",
			givenTrackNumber:    "3/12",
			expectedYear:        2001,
			expectedTrackNumber: 3,
		},
		{
			name:             "success: date one digit short and text number are left unset",
			givenDate:        "200",
			givenTrackNumber: "A3",
		},
		{
			name: "success: missing values are left unset",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tags := fileTags{taglib.Date: {test.givenDate}, taglib.TrackNumber: {test.givenTrackNumber}}

			actualTrack := NewTagReader().trackFromTags(tags, "track.mp3")
			require.Equal(t, test.expectedYear, actualTrack.Metadata.Year)
			require.Equal(t, test.expectedTrackNumber, actualTrack.Metadata.TrackNumber)
		})
	}
}
