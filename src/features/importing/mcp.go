// This file exposes importing over the Model Context Protocol.
package importing

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

type importPathInput struct {
	Path string `json:"path,omitempty" jsonschema:"directory inside the download path, relative or absolute; omit to import all of it"`
}

type itemInput struct {
	ID     string `json:"id" jsonschema:"queue item ID"`
	Action string `json:"action" jsonschema:"import, replace, cancel (drop from the queue) or delete (delete the file)"`
}

type groupInput struct {
	GroupType string `json:"group_type" jsonschema:"album or artist"`
	GroupKey  string `json:"group_key" jsonschema:"album title or artist name"`
	Action    string `json:"action" jsonschema:"import, replace, cancel (drop from the queue) or delete (delete the files)"`
}

type watcherInput struct {
	Action string `json:"action" jsonschema:"start or stop"`
}

// checkQueueAction rejects unknown actions, and actions that remove files
// unless the token can delete from the library.
func checkQueueAction(scopes access.Scopes, action string) error {
	if !slices.Contains([]string{"import", "replace", "cancel", "delete"}, action) {
		return errors.New("action must be one of: import, replace, cancel, delete")
	}
	if (action == "replace" || action == "delete") && !scopes.Has(access.LibraryDelete) {
		return fmt.Errorf("action %q removes files and needs the %s scope", action, access.LibraryDelete)
	}
	return nil
}

// confineToDownloadPath keeps path inside downloadPath. Imports may move files
// (import.move), so a token must never pull in files from elsewhere on the
// server. Symlinks are resolved so one inside cannot point outside.
func confineToDownloadPath(downloadPath, path string) (string, error) {
	root, err := filepath.EvalSymlinks(downloadPath)
	if err != nil {
		return "", fmt.Errorf("cannot resolve download path: %w", err)
	}
	if path == "" {
		return root, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(downloadPath, path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("cannot resolve path: %w", err)
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path must be inside the download path (%s)", downloadPath)
	}
	return resolved, nil
}

// RegisterMCPTools registers the import tools.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.ImportsWrite, tool.Write, "import_path",
		"Start a job that imports a directory inside the download path.",
		func(ctx context.Context, in importPathInput) (any, error) {
			path, err := confineToDownloadPath(s.config.Get().DownloadPath, in.Path)
			if err != nil {
				return nil, err
			}
			return tool.Job(s.ImportDirectory(ctx, path))
		})

	tool.Add(srv, access.ImportsRead, tool.Read, "list_import_queue", "List tracks waiting for review before being imported.",
		func(_ context.Context, _ tool.None) (any, error) { return tool.QueueItems(s.GetQueuedItems()), nil })

	tool.Add(srv, access.ImportsWrite, tool.Destructive, "resolve_queue_item",
		"Resolve an import queue item. replace and delete also need the library:delete scope.",
		func(ctx context.Context, in itemInput) (any, error) {
			if err := checkQueueAction(srv.Scopes, in.Action); err != nil {
				return nil, err
			}
			return tool.Done(s.ProcessQueueItem(ctx, in.ID, in.Action))
		})

	tool.Add(srv, access.ImportsWrite, tool.Destructive, "resolve_import_group",
		"Apply an action to all import queue items of an album or artist. replace and delete also need the library:delete scope.",
		func(ctx context.Context, in groupInput) (any, error) {
			if err := checkQueueAction(srv.Scopes, in.Action); err != nil {
				return nil, err
			}
			return tool.Done(s.ProcessQueueGroup(ctx, in.GroupKey, in.GroupType, in.Action))
		})

	tool.Add(srv, access.ImportsWrite, tool.Destructive, "clear_import_queue", "Empty the import queue without touching files.",
		func(_ context.Context, _ tool.None) (any, error) { return tool.Done(s.ClearQueue()) })

	tool.Add(srv, access.ImportsRead, tool.Read, "get_watcher_status", "Whether the download path watcher is running.",
		func(_ context.Context, _ tool.None) (any, error) {
			return map[string]bool{"running": s.GetWatcherStatus()}, nil
		})

	tool.Add(srv, access.ImportsWrite, tool.Write, "toggle_watcher", "Start or stop the watcher that auto-imports new files.",
		func(_ context.Context, in watcherInput) (any, error) {
			switch in.Action {
			case "start":
				return tool.Done(s.StartWatcher())
			case "stop":
				return tool.Done(s.StopWatcher())
			}
			return nil, errors.New("action must be start or stop")
		})
}
