package config

import (
	"errors"
	"slices"
)

// Config holds the application configuration.
type Config struct {
	LibraryPath  string      `yaml:"libraryPath" validate:"required"`
	DownloadPath string      `yaml:"downloadPath" validate:"required"`
	Logger       Logger      `yaml:"logger"`
	Downloaders  Downloaders `yaml:"downloaders"`
	Server       Server      `yaml:"server"`
	Database     Database    `yaml:"database"`
	Import       Import      `yaml:"import"`
	Metadata     Metadata    `yaml:"metadata"`
	Lyrics       Lyrics      `yaml:"lyrics"`
	Jobs         Jobs        `yaml:"jobs"`
	Auth         Auth        `yaml:"auth"`
	MCP          MCP         `yaml:"mcp"`
}
type Jobs struct {
	Log      bool          `yaml:"log"`
	LogPath  string        `yaml:"log_path"`
	Webhooks WebhookConfig `yaml:"webhooks"`
}

type WebhookConfig struct {
	Enabled bool `yaml:"enabled"`
	// JobTrigger lists the job types that fire the webhook ("*" = all).
	JobTrigger []string `yaml:"job_trigger"`
	// JobTypesDeprecated is the old job_types key, migrated into JobTrigger on load.
	JobTypesDeprecated []string `yaml:"job_types,omitempty"`
	Command            string   `yaml:"command"`
}

type Import struct {
	Move                 bool                 `yaml:"move"` // If not copies
	AlwaysQueue          bool                 `yaml:"always_queue"`
	Duplicates           string               `yaml:"duplicates"` // "replace", "skip", "queue"
	PathOptions          Paths                `yaml:"paths"`
	AutoStartWatcher     bool                 `yaml:"auto_start_watcher"`
	AllowMissingMetadata AllowMissingMetadata `yaml:"allow_missing_metadata"`
	// Exclude lists glob patterns (e.g. "*.mp3") matched case-insensitively against each
	// file's name. Matching files are left out of directory imports and download-path pruning.
	Exclude []string `yaml:"exclude,omitempty"`
}

// AllowMissingMetadata controls, per field, whether tracks missing that metadata field may
// still be imported. When a field is allowed, a fallback default is filled in on import;
// when it is not allowed, a track missing that field is sent to the manual review queue.
type AllowMissingMetadata struct {
	Artist bool `yaml:"artist"`
	Album  bool `yaml:"album"`
	Title  bool `yaml:"title"`
	Year   bool `yaml:"year"`
	Genre  bool `yaml:"genre"`
}

type Paths struct {
	Compilations    string `yaml:"compilations"`
	AlbumSoundtrack string `yaml:"album:soundtrack"`
	AlbumSingle     string `yaml:"album:single"`
	AlbumEP         string `yaml:"album:ep"`
	DefaultPath     string `yaml:"default_path"`
	Fat32Safe       bool   `yaml:"fat32_safe"`
}

// Database holds the configuration for the database
type Database struct {
	Path string `yaml:"path" validate:"required"`
}

// Server hold the configuration for the Fiber server Config
type Server struct {
	PrintRoutes bool   `yaml:"show_routes"`
	Port        uint32 `yaml:"port"`
}

// Logger holds the configuration for the app logging
type Logger struct {
	Enabled   bool   `yaml:"enabled"`
	Level     string `yaml:"level"`
	Format    string `yaml:"format"`
	HTMXDebug bool   `yaml:"htmx_debug"`
}

// Downloaders holds the configuration for the various downloaders.
type Downloaders struct {
	Plugins []PluginConfig `yaml:"plugins"`
	Artwork Artwork        `yaml:"artwork"`
}

// Metadata holds the configuration for metadata tagging providers
type Metadata struct {
	Providers map[string]Provider `yaml:"providers"`
}

// Provider holds configuration for individual tagging providers
type Provider struct {
	Enabled bool    `yaml:"enabled"`
	Secret  *string `yaml:"secret,omitempty"`
}

// Lyrics holds the configuration for lyrics providers
type Lyrics struct {
	Providers map[string]LyricsProvider `yaml:"providers"`
}

// Provider holds configuration for individual lyric providers
type LyricsProvider struct {
	Enabled      bool `yaml:"enabled"`
	PreferSynced bool `yaml:"prefer_synced"`
}

// Artwork holds configuration for artwork handling
type Artwork struct {
	Embedded EmbeddedArtwork `yaml:"embedded"`
}

// EmbeddedArtwork holds configuration for embedded artwork
type EmbeddedArtwork struct {
	Enabled bool `yaml:"enabled"`
	Size    int  `yaml:"size"`
	Quality int  `yaml:"quality"`
}

// PluginConfig holds configuration for a plugin downloader
type PluginConfig struct {
	Name   string         `yaml:"name"`
	Path   string         `yaml:"path"`
	URL    string         `yaml:"url,omitempty"`
	Icon   string         `yaml:"icon,omitempty"`
	Config map[string]any `yaml:"config"`
}

// Auth holds authentication settings.
type Auth struct {
	// Enabled requires an OpenID Connect login to use the web UI and HTTP API.
	Enabled bool `yaml:"enabled"`
	// PublicURLs are the base URLs Soulsolid is reached at. Requests are matched
	// to one by Host header, falling back to the first.
	PublicURLs []string `yaml:"publicURLs"`
	OIDC       OIDC     `yaml:"oidc"`
}

// OIDC holds the OpenID Connect provider settings.
type OIDC struct {
	Issuer       string `yaml:"issuer"`
	ClientID     string `yaml:"clientID"`
	ClientSecret string `yaml:"clientSecret" json:"-"`
	// CIMD identifies Soulsolid by a self-hosted Client ID Metadata Document
	// instead of a clientID and clientSecret.
	CIMD bool `yaml:"cimd"`
}

// Validate checks what struct tags cannot: enabled auth needs a provider, set
// up with either a client or CIMD.
func (a *Auth) Validate() error {
	if !a.Enabled {
		return nil
	}
	if a.OIDC.CIMD && (a.OIDC.ClientID != "" || a.OIDC.ClientSecret != "") {
		return errors.New("auth.oidc.cimd cannot be combined with clientID or clientSecret")
	}
	if a.OIDC.Issuer == "" {
		return errors.New("auth.enabled is true but auth.oidc.issuer is not set")
	}
	if !a.OIDC.CIMD && (a.OIDC.ClientID == "" || a.OIDC.ClientSecret == "") {
		return errors.New("auth.enabled is true but auth.oidc.clientID and clientSecret are not set")
	}
	if len(a.PublicURLs) == 0 || slices.Contains(a.PublicURLs, "") {
		return errors.New("auth.enabled is true but auth.publicURLs is empty")
	}
	return nil
}

// MCP holds the Model Context Protocol server settings.
type MCP struct {
	Enabled bool `yaml:"enabled"`
}
