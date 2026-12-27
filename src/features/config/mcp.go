// This file exposes settings over the Model Context Protocol.
package config

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

const redacted = "[redacted]"

type settingsInput struct {
	Settings map[string]string `json:"settings" jsonschema:"dot-path keys and their new values"`
}

// redact returns a copy of cfg with every secret masked. Tool output lands in
// the agent's context, so credentials must not leave through it. Maps and
// slices are cloned first so the live config is never touched.
func redact(cfg *Config) Config {
	out := *cfg
	if out.Jobs.Webhooks.Command != "" {
		out.Jobs.Webhooks.Command = redacted
	}
	if out.Auth.OIDC.ClientSecret != "" {
		out.Auth.OIDC.ClientSecret = redacted
	}
	out.Metadata.Providers = maps.Clone(out.Metadata.Providers)
	for name, p := range out.Metadata.Providers {
		if p.Secret != nil && *p.Secret != "" {
			masked := redacted
			p.Secret = &masked
			out.Metadata.Providers[name] = p
		}
	}
	// Plugin config is free-form and typically holds credentials.
	out.Downloaders.Plugins = slices.Clone(out.Downloaders.Plugins)
	for i, p := range out.Downloaders.Plugins {
		masked := make(map[string]any, len(p.Config))
		for k := range p.Config {
			masked[k] = redacted
		}
		out.Downloaders.Plugins[i].Config = masked
	}
	return out
}

// validTemplate rejects path templates that would write outside the library.
func validTemplate(key, tmpl string) error {
	if tmpl == "" && key != "import.paths.compilations" {
		return fmt.Errorf("%s cannot be empty", key)
	}
	if filepath.IsAbs(tmpl) || slices.Contains(strings.Split(filepath.ToSlash(tmpl), "/"), "..") {
		return fmt.Errorf("%s must be a relative path without '..'", key)
	}
	return nil
}

// applySetting applies one setting. Paths on disk, secrets, auth and mcp are
// deliberately not settable.
func applySetting(cfg *Config, key, value string) error {
	paths := &cfg.Import.PathOptions
	templates := map[string]*string{
		"import.paths.default_path":     &paths.DefaultPath,
		"import.paths.compilations":     &paths.Compilations,
		"import.paths.album:soundtrack": &paths.AlbumSoundtrack,
		"import.paths.album:single":     &paths.AlbumSingle,
		"import.paths.album:ep":         &paths.AlbumEP,
	}
	if target, ok := templates[key]; ok {
		tmpl := strings.TrimSpace(value)
		if err := validTemplate(key, tmpl); err != nil {
			return err
		}
		*target = tmpl
		return nil
	}

	amm := &cfg.Import.AllowMissingMetadata
	bools := map[string]*bool{
		"import.move":                          &cfg.Import.Move,
		"import.always_queue":                  &cfg.Import.AlwaysQueue,
		"import.allow_missing_metadata.artist": &amm.Artist,
		"import.allow_missing_metadata.album":  &amm.Album,
		"import.allow_missing_metadata.title":  &amm.Title,
		"import.allow_missing_metadata.year":   &amm.Year,
		"import.allow_missing_metadata.genre":  &amm.Genre,
		"import.paths.fat32_safe":              &paths.Fat32Safe,
		"logger.enabled":                       &cfg.Logger.Enabled,
		"logger.htmx_debug":                    &cfg.Logger.HTMXDebug,
		"jobs.log":                             &cfg.Jobs.Log,
	}
	if target, ok := bools[key]; ok {
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("%s expects true or false", key)
		}
		*target = b
		return nil
	}

	choices := map[string]struct {
		target  *string
		allowed []string
	}{
		"import.duplicates": {&cfg.Import.Duplicates, []string{"replace", "skip", "queue"}},
		"logger.level":      {&cfg.Logger.Level, []string{"debug", "info", "warn", "error"}},
		"logger.format":     {&cfg.Logger.Format, []string{"text", "json", "logfmt"}},
	}
	if c, ok := choices[key]; ok {
		if !slices.Contains(c.allowed, value) {
			return fmt.Errorf("%s must be one of: %s", key, strings.Join(c.allowed, ", "))
		}
		*c.target = value
		return nil
	}

	parts := strings.Split(key, ".")
	if len(parts) == 4 && parts[1] == "providers" {
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("%s expects true or false", key)
		}
		name, field := parts[2], parts[3]
		if p, ok := cfg.Metadata.Providers[name]; ok && parts[0] == "metadata" && field == "enabled" {
			p.Enabled = b
			cfg.Metadata.Providers[name] = p
			return nil
		}
		if p, ok := cfg.Lyrics.Providers[name]; ok && parts[0] == "lyrics" && (field == "enabled" || field == "prefer_synced") {
			if field == "enabled" {
				p.Enabled = b
			} else {
				p.PreferSynced = b
			}
			cfg.Lyrics.Providers[name] = p
			return nil
		}
	}
	return fmt.Errorf("unknown or unsupported setting: %s", key)
}

// RegisterMCPTools registers the settings tools.
func (m *Manager) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.ConfigRead, tool.Read, "get_config", "Get the configuration, with secrets redacted.",
		func(_ context.Context, _ tool.None) (any, error) { return redact(m.Get()), nil })

	tool.Add(srv, access.ConfigWrite, tool.Destructive, "update_settings",
		`Change settings and save them, e.g. {"import.duplicates":"skip"}. Keys: import.move, import.always_queue, import.duplicates, import.allow_missing_metadata.{artist,album,title,year,genre}, import.paths.{default_path,compilations,album:soundtrack,album:single,album:ep,fat32_safe}, metadata.providers.<name>.enabled, lyrics.providers.<name>.{enabled,prefer_synced}, logger.{enabled,level,format,htmx_debug}, jobs.log.`,
		func(_ context.Context, in settingsInput) (any, error) {
			if len(in.Settings) == 0 {
				return nil, errors.New("no settings provided")
			}
			// Work on a copy, so a rejected key leaves nothing half applied.
			next := *m.Get()
			next.Metadata.Providers = maps.Clone(next.Metadata.Providers)
			next.Lyrics.Providers = maps.Clone(next.Lyrics.Providers)
			for key, value := range in.Settings {
				if err := applySetting(&next, key, value); err != nil {
					return nil, err
				}
			}
			m.Update(&next)
			return tool.Done(m.Save())
		})
}
