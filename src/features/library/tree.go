package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// renderTree draws the folder tree of root in the style of the `tree` command:
// hidden entries are skipped and symlinks are shown but not followed.
func renderTree(root string) (string, error) {
	var b strings.Builder
	var dirs, files int

	var walk func(dir string, all []os.DirEntry, prefix string)
	walk = func(dir string, all []os.DirEntry, prefix string) {
		var entries []os.DirEntry
		for _, e := range all {
			if !strings.HasPrefix(e.Name(), ".") {
				entries = append(entries, e)
			}
		}
		for i, e := range entries {
			branch, indent := "├── ", "│   "
			if i == len(entries)-1 {
				branch, indent = "└── ", "    "
			}
			path := filepath.Join(dir, e.Name())
			name, isDir := e.Name(), e.IsDir()
			if e.Type()&os.ModeSymlink != 0 {
				if target, err := os.Readlink(path); err == nil {
					name += " -> " + target
				}
				info, err := os.Stat(path)
				isDir = err == nil && info.IsDir()
			}
			b.WriteString(prefix + branch + name)
			if isDir {
				dirs++
			} else {
				files++
			}
			if !e.IsDir() {
				b.WriteString("\n")
				continue
			}
			// An unreadable subfolder is marked instead of failing the whole tree.
			children, err := os.ReadDir(path)
			if err != nil {
				b.WriteString("  [error opening dir]\n")
				continue
			}
			b.WriteString("\n")
			walk(path, children, prefix+indent)
		}
	}

	b.WriteString(root + "\n")
	entries, err := os.ReadDir(root) // sorted by name
	if err != nil {
		return "", err
	}
	walk(root, entries, "")
	fmt.Fprintf(&b, "\n%d directories, %d files\n", dirs, files)
	return b.String(), nil
}
