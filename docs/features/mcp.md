---
weight: 130
title: "MCP server"
description: "Let an AI assistant browse and manage your library."
icon: "smart_toy"
draft: false
toc: true
---

Soulsolid can expose a [Model Context Protocol](https://modelcontextprotocol.io) server, so
an AI assistant can search your library, fix tags, manage playlists, import and download.

```yaml
mcp:
  enabled: true
```

Restart after changing it. The endpoint is `<your Soulsolid URL>/mcp` (Streamable HTTP
transport), on the same port as the web interface.

## Connecting

`/mcp` always needs an API token, whether or not [login](./auth.md) is enabled. Create one
under **Settings → API tokens** and send it as `Authorization: Bearer <token>`. For
example, with Claude Code:

```bash
claude mcp add --transport http soulsolid https://music.example.com/mcp \
  --header "Authorization: Bearer <token>"
```

Soulsolid is not an OAuth server, so clients that only support OAuth sign-in can't connect.

A token has a name, a set of scopes and an optional expiry (90 days by default). It is
shown once, and only its hash is stored. You can change its scopes and expiry, or revoke
it, at any time. Turning login on or off invalidates the tokens created before the change.

## Scopes

A token can only do what its scopes allow. No scope implies another, and the client is
offered only the tools its token covers.

| Scope | Tools |
|-------|-------|
| `library:read` | `search_library`, `get_track`, `get_album`, `get_artist`, `library_stats`, `get_library_tree`, `search_metadata_provider`, `get_provider_track`, `fetch_lyrics`, `list_lyrics_queue`, `get_new_lyrics`, `find_merge_groups` |
| `library:write` | `update_track_tags`, `fingerprint_track`, `run_acoustid_analysis`, `run_lyrics_analysis`, `resolve_lyrics_item`, `resolve_lyrics_group`, `clear_lyrics_queue`, `merge_metadata`, `keep_duplicate_tracks`, `run_reorganize` |
| `library:delete` | `delete_track`, `delete_album`, `delete_artist`, `merge_tracks` |
| `playlists:read` | `list_playlists`, `get_playlist` |
| `playlists:write` | `create_playlist`, `update_playlist`, `add_to_playlist`, `remove_from_playlist` |
| `playlists:delete` | `delete_playlist` |
| `imports:read` | `list_import_queue`, `get_watcher_status` |
| `imports:write` | `import_path`, `resolve_queue_item`, `resolve_import_group`, `clear_import_queue`, `toggle_watcher` |
| `downloads:read` | `list_downloaders`, `search_downloads` |
| `downloads:write` | `download_track`, `download_album`, `download_artist`, `download_tracks` |
| `jobs:read` | `list_jobs`, `get_job`, `get_job_logs` |
| `jobs:write` | `calculate_metrics`, `cancel_job`, `clear_finished_jobs` |
| `config:read` | `get_config` |
| `config:write` | `update_settings` |

## Safety

- The `replace` and `delete` queue actions also need `library:delete`.
- Imports follow your [import settings](./importing.md), so they can move files or
  overwrite a duplicate.
- `import_path` only accepts directories inside the download path.
- `get_config` redacts secrets, downloader plugin config and the webhook command.
- `update_settings` can't change paths on disk, secrets, `auth` or `mcp`.
- Tags, lyrics and search results come from files and third parties, and the assistant
  reads them. Give a token only the scopes you need, and use a client that asks before
  running destructive tools.
