// Package access defines the permissions an API token can carry.
package access

import (
	"slices"
	"strings"
)

// Scope is one permission an API token can carry. No scope implies another.
type Scope string

const (
	LibraryRead     Scope = "library:read"
	LibraryWrite    Scope = "library:write"
	LibraryDelete   Scope = "library:delete"
	PlaylistsRead   Scope = "playlists:read"
	PlaylistsWrite  Scope = "playlists:write"
	PlaylistsDelete Scope = "playlists:delete"
	ImportsRead     Scope = "imports:read"
	ImportsWrite    Scope = "imports:write"
	DownloadsRead   Scope = "downloads:read"
	DownloadsWrite  Scope = "downloads:write"
	JobsRead        Scope = "jobs:read"
	JobsWrite       Scope = "jobs:write"
	ConfigRead      Scope = "config:read"
	ConfigWrite     Scope = "config:write"
)

// ScopeInfo describes a scope to the person creating a token.
type ScopeInfo struct {
	Scope       Scope
	Description string
}

// catalog lists every scope, in the order they are shown and stored.
var catalog = []ScopeInfo{
	{LibraryRead, "Search and read the library, look up metadata and lyrics, find duplicates"},
	{LibraryWrite, "Edit tags and lyrics, merge metadata, fingerprint and reorganize files"},
	{LibraryDelete, "Delete artists, albums, tracks and their files"},
	{PlaylistsRead, "Read playlists"},
	{PlaylistsWrite, "Create and edit playlists"},
	{PlaylistsDelete, "Delete playlists"},
	{ImportsRead, "Read the import queue and watcher status"},
	{ImportsWrite, "Import files, resolve the queue and control the watcher"},
	{DownloadsRead, "Search downloaders"},
	{DownloadsWrite, "Download music"},
	{JobsRead, "Read jobs and their logs"},
	{JobsWrite, "Start, cancel and clear jobs"},
	{ConfigRead, "Read the configuration, with secrets redacted"},
	{ConfigWrite, "Change settings"},
}

// Catalog returns every scope a token can be granted.
func Catalog() []ScopeInfo { return slices.Clone(catalog) }

// Scopes is the set of permissions granted to a token.
type Scopes []Scope

// All returns every scope in the catalog.
func All() Scopes {
	all := make(Scopes, len(catalog))
	for i, info := range catalog {
		all[i] = info.Scope
	}
	return all
}

// Parse reads the space-separated form produced by Scopes.String.
// Unknown names are dropped.
func Parse(s string) Scopes {
	names := strings.Fields(s)
	var scopes Scopes
	for _, scope := range All() {
		if slices.Contains(names, string(scope)) {
			scopes = append(scopes, scope)
		}
	}
	return scopes
}

// Has reports whether the set includes scope.
func (s Scopes) Has(scope Scope) bool { return slices.Contains(s, scope) }

// String returns the space-separated form of the set.
func (s Scopes) String() string {
	names := make([]string, len(s))
	for i, scope := range s {
		names[i] = string(scope)
	}
	return strings.Join(names, " ")
}
