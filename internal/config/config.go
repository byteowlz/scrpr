package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/viper"
)

type Config struct {
	Schema     string           `toml:"$schema,omitempty" mapstructure:"$schema"`
	Browser    BrowserConfig    `toml:"browser" mapstructure:"browser"`
	Extraction ExtractionConfig `toml:"extraction" mapstructure:"extraction"`
	Output     OutputConfig     `toml:"output" mapstructure:"output"`
	Network    NetworkConfig    `toml:"network" mapstructure:"network"`
	Parallel   ParallelConfig   `toml:"parallel" mapstructure:"parallel"`
	Pipe       PipeConfig       `toml:"pipe" mapstructure:"pipe"`
	Logging    LoggingConfig    `toml:"logging" mapstructure:"logging"`
}

type BrowserConfig struct {
	Default string               `toml:"default"`
	Paths   map[string]string    `toml:"paths"`
	Cookies BrowserCookiesConfig `toml:"cookies"`
}

type BrowserCookiesConfig struct {
	Domains []string `toml:"domains"`
	Exclude []string `toml:"exclude"`
}

type ExtractionConfig struct {
	SkipCookieBanners bool   `toml:"skip_cookie_banners"`
	BannerTimeout     int    `toml:"banner_timeout"`
	EnableJavaScript  string `toml:"enable_javascript"`
	JSTimeout         int    `toml:"js_timeout"`
	WaitForSelector   string `toml:"wait_for_selector"`
	MinContentLength  int    `toml:"min_content_length"`
	RemoveAds         bool   `toml:"remove_ads"`
	CleanHTML         bool   `toml:"clean_html"`
	Backend           string `toml:"backend"` // empty = auto; readability, tavily, jina, fxtwitter, vxtwitter, defuddle, ytscrape, arcticshift, brwsr

	// Tavily extraction settings
	Tavily TavilyExtractionConfig `toml:"tavily"`

	// Jina extraction settings
	Jina JinaExtractionConfig `toml:"jina"`

	// Defuddle proxy settings
	Defuddle DefuddleExtractionConfig `toml:"defuddle"`

	Brwsr BrwsrExtractionConfig `toml:"brwsr"`
}

type BrwsrExtractionConfig struct {
	SSHHost string `toml:"ssh_host" mapstructure:"ssh_host"`
	Profile string `toml:"profile" mapstructure:"profile"`
}

// TavilyExtractionConfig holds Tavily Extract API settings
type TavilyExtractionConfig struct {
	APIKey       string `toml:"api_key"`
	ExtractDepth string `toml:"extract_depth"` // basic or advanced
}

// JinaExtractionConfig holds Jina Reader API settings
type JinaExtractionConfig struct {
	APIKey string `toml:"api_key"` // optional, for higher rate limits
}

// DefuddleExtractionConfig holds self-hosted defuddle proxy settings
type DefuddleExtractionConfig struct {
	BaseURL string `toml:"base_url"` // e.g. http://localhost:8890
}

type OutputConfig struct {
	DefaultFormat   string   `toml:"default_format"`
	IncludeMetadata bool     `toml:"include_metadata"`
	MetadataFields  []string `toml:"metadata_fields"`
	LineWidth       int      `toml:"line_width"`
	PreserveLinks   bool     `toml:"preserve_links"`
}

type NetworkConfig struct {
	Timeout         int    `toml:"timeout"`
	UserAgent       string `toml:"user_agent"`
	BrowserAgent    string `toml:"browser_agent"`
	FollowRedirects bool   `toml:"follow_redirects"`
	MaxRedirects    int    `toml:"max_redirects"`
	Delay           int    `toml:"delay"`
}

type ParallelConfig struct {
	MaxConcurrency  int  `toml:"max_concurrency"`
	BatchSize       int  `toml:"batch_size"`
	ShowProgress    bool `toml:"show_progress"`
	FailFast        bool `toml:"fail_fast"`
	MaxMemoryMB     int  `toml:"max_memory_mb"`
	CleanupInterval int  `toml:"cleanup_interval"`
}

type PipeConfig struct {
	BufferSize      int    `toml:"buffer_size"`
	OutputSeparator string `toml:"output_separator"`
	NullSeparator   bool   `toml:"null_separator"`
	StreamMode      bool   `toml:"stream_mode"`
}

type LoggingConfig struct {
	Level string `toml:"level"`
	File  string `toml:"file"`
}

func Default() *Config {
	return &Config{
		Browser: BrowserConfig{
			Default: "auto",
			Paths:   map[string]string{},
			Cookies: BrowserCookiesConfig{
				Domains: []string{"*"},
				Exclude: []string{},
			},
		},
		Extraction: ExtractionConfig{
			SkipCookieBanners: true,
			BannerTimeout:     5,
			EnableJavaScript:  "auto",
			JSTimeout:         15,
			WaitForSelector:   "",
			MinContentLength:  100,
			RemoveAds:         true,
			CleanHTML:         true,
		},
		Output: OutputConfig{
			DefaultFormat:   "text",
			IncludeMetadata: false,
			MetadataFields:  []string{"title", "author", "date", "url"},
			LineWidth:       80,
			PreserveLinks:   true,
		},
		Network: NetworkConfig{
			Timeout:         30,
			UserAgent:       "",
			BrowserAgent:    "auto",
			FollowRedirects: true,
			MaxRedirects:    10,
			Delay:           0,
		},
		Parallel: ParallelConfig{
			MaxConcurrency:  5,
			BatchSize:       0,
			ShowProgress:    true,
			FailFast:        false,
			MaxMemoryMB:     512,
			CleanupInterval: 30,
		},
		Pipe: PipeConfig{
			BufferSize:      4096,
			OutputSeparator: "---",
			NullSeparator:   false,
			StreamMode:      true,
		},
		Logging: LoggingConfig{
			Level: "info",
			File:  "",
		},
	}
}

func Load(configFile string) (*Config, error) {
	cfg := Default()

	if configFile != "" {
		viper.SetConfigFile(configFile)
	} else {
		configHome := os.Getenv("XDG_CONFIG_HOME")
		if configHome == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return cfg, fmt.Errorf("error finding home directory: %w", err)
			}
			configHome = filepath.Join(home, ".config")
		}

		configDir := filepath.Join(configHome, "scrpr")
		viper.AddConfigPath(configDir)
		viper.SetConfigType("toml")
		viper.SetConfigName("config")

		// Create config directory if it doesn't exist
		// Handle broken symlinks by removing them first
		if fi, err := os.Lstat(configDir); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				// It's a symlink - check if it's broken
				if _, err := os.Stat(configDir); os.IsNotExist(err) {
					// Broken symlink - remove it
					os.Remove(configDir)
				}
			}
		}
		if err := os.MkdirAll(configDir, 0755); err != nil {
			// Non-fatal: we can still use defaults
			// Only return error if it's not "file exists" (which means dir already exists)
			if !os.IsExist(err) {
				return cfg, fmt.Errorf("error creating config directory: %w", err)
			}
		}
	}

	viper.AutomaticEnv()
	viper.SetEnvPrefix("SCRPR")

	if err := viper.ReadInConfig(); err != nil {
		// Config file not found is not an error, we'll use defaults
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return cfg, fmt.Errorf("error reading config file: %w", err)
		}
	}

	if err := viper.Unmarshal(cfg); err != nil {
		return cfg, fmt.Errorf("error unmarshaling config: %w", err)
	}

	return cfg, nil
}

func (c *Config) CreateExampleConfig(configPath string) error {
	configDir := filepath.Dir(configPath)
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("error creating config directory: %w", err)
	}

	exampleContent := `#:schema https://raw.githubusercontent.com/byteowlz/schemas/refs/heads/main/scrpr/scrpr.config.schema.json

# scrpr configuration file

[browser]
# Default browser for cookie extraction
default = "auto"  # auto, chrome, firefox, safari, zen

# Specific browser paths (optional, auto-detected if empty)
[browser.paths]
chrome = ""
firefox = ""
safari = ""
zen = ""

# Domain patterns for cookie injection
[browser.cookies]
domains = ["*"]  # Inject cookies for all domains by default
exclude = []     # Domains to exclude from cookie injection

[extraction]
# Cookie banner handling
skip_cookie_banners = true
banner_timeout = 5  # seconds to wait for banner dismissal

# JavaScript rendering
enable_javascript = "auto"  # auto, always, never
js_timeout = 15            # seconds to wait for JS execution
wait_for_selector = ""     # CSS selector to wait for (optional)

# Content extraction
min_content_length = 100   # Minimum content length to consider valid
remove_ads = true          # Remove advertisement blocks
clean_html = true          # Clean HTML before processing

# Optional, used only with backend = "brwsr" or -B brwsr.
[extraction.brwsr]
ssh_host = ""              # empty = local bridge; otherwise SSH alias or user@host
profile = ""               # optional; required when the bridge has multiple profiles

[output]
# Default output format
default_format = "text"    # text, markdown

# Metadata inclusion
include_metadata = false
metadata_fields = ["title", "author", "date", "url"]

# Text formatting
line_width = 80           # Max line width for text output (0 = unlimited)
preserve_links = true     # Keep links in markdown output

[network]
# Request settings
timeout = 30              # seconds
user_agent = ""           # Custom user agent (overrides browser_agent if set)
browser_agent = "auto"    # Browser user agent: auto, chrome, firefox, safari, edge
follow_redirects = true
max_redirects = 10

# Rate limiting
delay = 0                 # seconds between requests (for multiple URLs)

[parallel]
# Parallel processing settings
max_concurrency = 5       # Maximum concurrent requests
batch_size = 0            # Process in batches (0 = process all at once)
show_progress = true      # Show progress bar for multiple URLs
fail_fast = false         # Stop on first error (false = continue processing)

# Resource management
max_memory_mb = 512       # Maximum memory usage in MB
cleanup_interval = 30     # Clean up resources every N seconds

[pipe]
# Pipe handling settings
buffer_size = 4096        # Input buffer size for reading from pipes
output_separator = "---"  # Separator between multiple URL outputs
null_separator = false    # Use null bytes as separators
stream_mode = true        # Process URLs as they arrive (vs batch mode)

[logging]
level = "info"            # debug, info, warn, error
file = ""                 # Log file path (empty = stderr only)
`

	return os.WriteFile(configPath, []byte(exampleContent), 0644)
}
