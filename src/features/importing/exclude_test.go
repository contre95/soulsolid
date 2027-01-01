package importing

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/contre95/soulsolid/src/features/config"
	"github.com/contre95/soulsolid/src/infra/queue"
	"github.com/contre95/soulsolid/src/music"
	"github.com/stretchr/testify/require"
)

// deletingFileManager is a FileManager that only deletes: it removes the file,
// or returns deleteError when that is set.
type deletingFileManager struct {
	music.FileManager
	deleteError error
}

func (m deletingFileManager) DeleteTrack(_ context.Context, trackPath string) error {
	if m.deleteError != nil {
		return m.deleteError
	}
	return os.Remove(trackPath)
}

// enterDownloadFolder creates a folder with two MP3 files, one of them in a
// subfolder, a FLAC file and a text file, and makes it the working directory
// for the test.
func enterDownloadFolder(t *testing.T) {
	t.Helper()

	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("sub", 0o755))
	for _, path := range []string{"a.flac", "b.mp3", "notes.txt", "sub/c.MP3"} {
		require.NoError(t, os.WriteFile(path, nil, 0o644))
	}
}

// pruneDownloadFolder prunes a download folder while one track is queued, and
// returns the files left in it, the number of tracks left in the queue and the
// error PruneDownloadPath returned. Deleting a file fails with givenDeleteError
// when that is set.
func pruneDownloadFolder(t *testing.T, givenExclude []string, givenDeleteError string) ([]string, int, error) {
	t.Helper()

	enterDownloadFolder(t)

	manager := &config.Manager{}
	manager.Update(&config.Config{DownloadPath: ".", Import: config.Import{Exclude: givenExclude}})

	var fileManager deletingFileManager
	if givenDeleteError != "" {
		fileManager.deleteError = errors.New(givenDeleteError)
	}

	service := &Service{config: manager, fileManager: fileManager, queue: queue.NewInMemoryQueue()}
	require.NoError(t, service.queue.Add(music.QueueItem{ID: "queued"}))

	pruneError := service.PruneDownloadPath(t.Context())

	var remainingFiles []string
	require.NoError(t, filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			remainingFiles = append(remainingFiles, filepath.ToSlash(path))
		}
		return err
	}))
	return remainingFiles, len(service.GetQueuedItems()), pruneError
}

// A file is scanned when its format is supported and no exclude pattern
// matches its name.
func TestIsScannable(t *testing.T) {
	tests := []struct {
		name              string
		givenPath         string
		givenExclude      []string
		expectedScannable bool
	}{
		{
			name:              "success: supported file without patterns is scanned",
			givenPath:         "/downloads/a.flac",
			expectedScannable: true,
		},
		{
			name:              "success: unsupported file is not scanned",
			givenPath:         "/downloads/cover.jpg",
			expectedScannable: false,
		},
		{
			name:              "success: matching file is not scanned",
			givenPath:         "/downloads/a.mp3",
			givenExclude:      []string{"*.mp3"},
			expectedScannable: false,
		},
		{
			name:              "success: file name case is ignored",
			givenPath:         "/downloads/A.MP3",
			givenExclude:      []string{"*.mp3"},
			expectedScannable: false,
		},
		{
			name:              "success: pattern case is ignored",
			givenPath:         "/downloads/a.mp3",
			givenExclude:      []string{"*.MP3"},
			expectedScannable: false,
		},
		{
			name:              "success: last of several patterns counts",
			givenPath:         "/downloads/drum sample.flac",
			givenExclude:      []string{"*.mp3", "*sample*"},
			expectedScannable: false,
		},
		{
			name:              "success: file no pattern matches is scanned",
			givenPath:         "/downloads/a.flac",
			givenExclude:      []string{"*.mp3", "*sample*"},
			expectedScannable: true,
		},
		{
			name:              "success: pattern matching only part of the name does not count",
			givenPath:         "/downloads/drum sample.flac",
			givenExclude:      []string{"sample"},
			expectedScannable: true,
		},
		{
			name:              "success: folder name is not matched",
			givenPath:         "/downloads/samples/a.flac",
			givenExclude:      []string{"*sample*"},
			expectedScannable: true,
		},
		{
			name:              "success: malformed pattern never matches",
			givenPath:         "/downloads/a.flac",
			givenExclude:      []string{"[a.flac"},
			expectedScannable: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualScannable := isScannable(test.givenPath, test.givenExclude)
			require.Equal(t, test.expectedScannable, actualScannable)
		})
	}
}

// The progress total counts the files an import will process.
func TestCountSupportedFiles(t *testing.T) {
	tests := []struct {
		name          string
		givenExclude  []string
		expectedCount int
	}{
		{
			name:          "success: no patterns count every supported file",
			expectedCount: 3,
		},
		{
			name:          "success: matching files are left out in subfolders too",
			givenExclude:  []string{"*.mp3"},
			expectedCount: 1,
		},
		{
			name:          "success: patterns matching everything count nothing",
			givenExclude:  []string{"*"},
			expectedCount: 0,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			enterDownloadFolder(t)

			actualCount := countSupportedFiles(".", test.givenExclude)
			require.Equal(t, test.expectedCount, actualCount)
		})
	}
}

// Pruning deletes the files an import would process, so it keeps excluded ones,
// and then empties the queue.
func TestPruneDownloadPath(t *testing.T) {
	tests := []struct {
		name             string
		givenExclude     []string
		givenDeleteError string
		expectedError    string
		expectedFiles    []string
		expectedQueued   int
	}{
		{
			name:          "success: no patterns delete every supported file",
			expectedFiles: []string{"notes.txt"},
		},
		{
			name:          "success: matching files are kept in subfolders too",
			givenExclude:  []string{"*.mp3"},
			expectedFiles: []string{"b.mp3", "notes.txt", "sub/c.MP3"},
		},
		{
			name:          "success: patterns matching everything delete nothing",
			givenExclude:  []string{"*"},
			expectedFiles: []string{"a.flac", "b.mp3", "notes.txt", "sub/c.MP3"},
		},
		{
			name:             "fail: delete error is returned and the queue is kept",
			givenDeleteError: "read-only file system",
			expectedError:    "failed to prune download path: failed to delete a.flac: read-only file system",
			expectedFiles:    []string{"a.flac", "b.mp3", "notes.txt", "sub/c.MP3"},
			expectedQueued:   1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualFiles, actualQueued, actualError := pruneDownloadFolder(t, test.givenExclude, test.givenDeleteError)
			if test.expectedError != "" {
				require.EqualError(t, actualError, test.expectedError)
			} else {
				require.NoError(t, actualError)
			}
			require.Equal(t, test.expectedFiles, actualFiles)
			require.Equal(t, test.expectedQueued, actualQueued)
		})
	}
}
