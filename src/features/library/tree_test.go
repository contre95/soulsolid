package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRenderTree(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"artist/album/01.flac", "artist/cover.jpg", "z.mp3", ".hidden"} {
		path := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("artist", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	got, err := renderTree(root)
	if err != nil {
		t.Fatal(err)
	}
	want := root + `
├── artist
│   ├── album
│   │   └── 01.flac
│   └── cover.jpg
├── link -> artist
└── z.mp3

3 directories, 3 files
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	if _, err := renderTree(filepath.Join(root, "missing")); err == nil {
		t.Error("expected an error for a missing folder")
	}
}
