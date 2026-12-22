package model

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v3"
)

// ErrConfigNotFound means there is no config file yet: shelltime is installed, but
// `shelltime init` (or `shelltime auth`) hasn't run.
var ErrConfigNotFound = errors.New("no config file found")

// configFormat represents the format of a config file
type configFormat string

const (
	formatTOML configFormat = "toml"
	formatYAML configFormat = "yaml"
)

// detectFormat returns the format based on file extension
func detectFormat(filename string) configFormat {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".yaml", ".yml":
		return formatYAML
	default:
		return formatTOML
	}
}

// unmarshalConfig unmarshals config data based on format
func unmarshalConfig(data []byte, format configFormat, config *ShellTimeConfig) error {
	switch format {
	case formatYAML:
		return yaml.Unmarshal(data, config)
	default:
		return toml.Unmarshal(data, config)
	}
}

// configFiles represents discovered config files
type configFiles struct {
	baseFile    string // config.yaml, config.yml, or config.toml
	localFile   string // config.local.yaml, config.local.yml, or config.local.toml
	baseFormat  configFormat
	localFormat configFormat
}

// ConfigFilePaths returns the base and local config files ReadConfigFile would load from
// configDir. Either is empty when no such file exists.
func ConfigFilePaths(configDir string) (base, local string) {
	files := findConfigFiles(configDir)
	return files.baseFile, files.localFile
}

// ValidateConfigFile reports whether the config file at path parses, using the format implied
// by its extension. ReadConfigFile silently skips a local override that fails this check.
func ValidateConfigFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var config ShellTimeConfig
	return unmarshalConfig(data, detectFormat(path), &config)
}

// findConfigFiles discovers config files in priority order
// Priority: config.local.yaml > config.local.yml > config.yaml > config.yml > config.local.toml > config.toml
func findConfigFiles(configDir string) configFiles {
	result := configFiles{}

	// Check for base config files (YAML first, then TOML)
	baseFiles := []string{"config.yaml", "config.yml", "config.toml"}
	for _, name := range baseFiles {
		path := filepath.Join(configDir, name)
		if _, err := os.Stat(path); err == nil {
			result.baseFile = path
			result.baseFormat = detectFormat(name)
			break
		}
	}

	// Check for local config files (YAML first, then TOML)
	localFiles := []string{"config.local.yaml", "config.local.yml", "config.local.toml"}
	for _, name := range localFiles {
		path := filepath.Join(configDir, name)
		if _, err := os.Stat(path); err == nil {
			result.localFile = path
			result.localFormat = detectFormat(name)
			break
		}
	}

	return result
}

var UserShellTimeConfig ShellTimeConfig

type ConfigService interface {
	ReadConfigFile(ctx context.Context, opts ...ReadConfigOption) (ShellTimeConfig, error)
}

// readConfigOptions holds configuration for ReadConfigFile behavior
type readConfigOptions struct {
	skipCache bool
}

// ReadConfigOption is a functional option for ReadConfigFile
type ReadConfigOption func(*readConfigOptions)

// WithSkipCache returns an option that skips the cache and reads from disk
func WithSkipCache() ReadConfigOption {
	return func(o *readConfigOptions) {
		o.skipCache = true
	}
}

type configService struct {
	configDir    string
	cachedConfig *ShellTimeConfig
	mu           sync.RWMutex
}

// NewConfigService creates a new ConfigService that reads config files from the given directory.
// It supports both YAML (.yaml, .yml) and TOML (.toml) formats with priority:
// config.local.yaml > config.local.yml > config.yaml > config.yml > config.local.toml > config.toml
func NewConfigService(configDir string) ConfigService {
	return &configService{
		configDir: configDir,
	}
}

// mergeConfig merges local config settings into the base config
// Local settings override base settings when they are non-zero values
func mergeConfig(base, local *ShellTimeConfig) {
	if local.Token != "" {
		base.Token = local.Token
	}
	if local.APIEndpoint != "" {
		base.APIEndpoint = local.APIEndpoint
	}
	if local.WebEndpoint != "" {
		base.WebEndpoint = local.WebEndpoint
	}
	if local.FlushCount > 0 {
		base.FlushCount = local.FlushCount
	}
	if local.FlushInterval != 0 {
		base.FlushInterval = local.FlushInterval
	}
	if local.GCTime > 0 {
		base.GCTime = local.GCTime
	}
	if local.DataMasking != nil {
		base.DataMasking = local.DataMasking
	}
	if local.EnableMetrics != nil {
		base.EnableMetrics = local.EnableMetrics
	}
	if local.Encrypted != nil {
		base.Encrypted = local.Encrypted
	}
	if local.AI != nil {
		base.AI = local.AI
	}
	if len(local.Endpoints) > 0 {
		base.Endpoints = local.Endpoints
	}
	if len(local.Exclude) > 0 {
		base.Exclude = local.Exclude
	}
	if local.AICodeOtel != nil {
		// Field by field: a local file that only sets debug or the port must not turn the
		// collector off or bring back the repository a base sendRepository: false keeps to itself
		if base.AICodeOtel == nil {
			base.AICodeOtel = &AICodeOtel{}
		}
		merged := *base.AICodeOtel
		if local.AICodeOtel.Enabled != nil {
			merged.Enabled = local.AICodeOtel.Enabled
		}
		if local.AICodeOtel.GRPCPort != 0 {
			merged.GRPCPort = local.AICodeOtel.GRPCPort
		}
		if local.AICodeOtel.HTTPPort != 0 {
			merged.HTTPPort = local.AICodeOtel.HTTPPort
		}
		if local.AICodeOtel.Debug != nil {
			merged.Debug = local.AICodeOtel.Debug
		}
		if local.AICodeOtel.SendRepository != nil {
			merged.SendRepository = local.AICodeOtel.SendRepository
		}
		base.AICodeOtel = &merged
	}
	if local.LogCleanup != nil {
		base.LogCleanup = local.LogCleanup
	}
	if local.SocketPath != "" {
		base.SocketPath = local.SocketPath
	}
	if local.CodeTracking != nil {
		// Field by field: a local file that only sets the code tracking token must not turn
		// tracking off by leaving enabled unset
		if base.CodeTracking == nil {
			base.CodeTracking = &CodeTracking{}
		}
		merged := *base.CodeTracking
		if local.CodeTracking.Enabled != nil {
			merged.Enabled = local.CodeTracking.Enabled
		}
		if local.CodeTracking.APIEndpoint != "" {
			merged.APIEndpoint = local.CodeTracking.APIEndpoint
		}
		if local.CodeTracking.Token != "" {
			merged.Token = local.CodeTracking.Token
		}
		base.CodeTracking = &merged
	}
	if local.AgentHooks != nil {
		// Field by field, like codeTracking, so settings added later don't reset each other
		if base.AgentHooks == nil {
			base.AgentHooks = &AgentHooksConfig{}
		}
		merged := *base.AgentHooks
		if local.AgentHooks.SendContent != nil {
			merged.SendContent = local.AgentHooks.SendContent
		}
		base.AgentHooks = &merged
	}
	if local.GrokBuild != nil {
		if base.GrokBuild == nil {
			base.GrokBuild = &CursorConfig{}
		}
		merged := *base.GrokBuild
		if local.GrokBuild.Enabled != nil {
			merged.Enabled = local.GrokBuild.Enabled
		}
		if local.GrokBuild.APIKey != "" {
			merged.APIKey = local.GrokBuild.APIKey
		}
		if local.GrokBuild.APIEndpoint != "" {
			merged.APIEndpoint = local.GrokBuild.APIEndpoint
		}
		base.GrokBuild = &merged
	}
	if local.Cursor != nil {
		if base.Cursor == nil {
			base.Cursor = &CursorConfig{}
		}
		merged := *base.Cursor
		if local.Cursor.Enabled != nil {
			merged.Enabled = local.Cursor.Enabled
		}
		if local.Cursor.APIKey != "" {
			merged.APIKey = local.Cursor.APIKey
		}
		if local.Cursor.APIEndpoint != "" {
			merged.APIEndpoint = local.Cursor.APIEndpoint
		}
		base.Cursor = &merged
	}
	if local.Antigravity != nil {
		if base.Antigravity == nil {
			base.Antigravity = &AntigravityConfig{}
		}
		merged := *base.Antigravity
		if local.Antigravity.Enabled != nil {
			merged.Enabled = local.Antigravity.Enabled
		}
		base.Antigravity = &merged
	}
	if local.AICloudOnly != nil {
		base.AICloudOnly = local.AICloudOnly
	}
	if local.Proxy != nil {
		base.Proxy = local.Proxy
	}
	if local.Storage != nil {
		base.Storage = local.Storage
	}
}

func (cs *configService) ReadConfigFile(ctx context.Context, opts ...ReadConfigOption) (config ShellTimeConfig, err error) {
	ctx, span := modelTracer.Start(ctx, "config.read")
	defer span.End()

	// Apply options
	options := &readConfigOptions{}
	for _, opt := range opts {
		opt(options)
	}

	// Check cache first (unless skipCache is set)
	if !options.skipCache {
		cs.mu.RLock()
		if cs.cachedConfig != nil {
			config = *cs.cachedConfig
			cs.mu.RUnlock()
			return config, nil
		}
		cs.mu.RUnlock()
	}

	// Discover config files with priority
	files := findConfigFiles(cs.configDir)

	// Read base config file
	if files.baseFile == "" {
		err = fmt.Errorf("%w in %s", ErrConfigNotFound, cs.configDir)
		return
	}

	existingConfig, err := os.ReadFile(files.baseFile)
	if err != nil {
		err = fmt.Errorf("failed to read config file: %w", err)
		return
	}

	err = unmarshalConfig(existingConfig, files.baseFormat, &config)
	if err != nil {
		err = fmt.Errorf("failed to parse config file: %w", err)
		return
	}

	// Read and merge local config if exists
	if files.localFile != "" {
		if localConfig, localErr := os.ReadFile(files.localFile); localErr == nil {
			var localSettings ShellTimeConfig
			unmarshalErr := unmarshalConfig(localConfig, files.localFormat, &localSettings)
			if unmarshalErr != nil {
				slog.WarnContext(
					ctx,
					"failed to parse local config file",
					slog.String("file", files.localFile),
					slog.Any("err", unmarshalErr),
				)
			}
			if unmarshalErr == nil {
				mergeConfig(&config, &localSettings)
			}

		}
	}

	// default 10 and at least 3 for performance reason
	if config.FlushCount == 0 {
		config.FlushCount = 10
	}
	if config.FlushCount < 3 {
		config.FlushCount = 3
	}

	if config.GCTime == 0 {
		config.GCTime = 14
	}

	if !strings.HasPrefix(config.WebEndpoint, "http") {
		config.WebEndpoint = "https://shelltime.xyz"
	}

	truthy := true
	if config.DataMasking == nil {
		config.DataMasking = &truthy
	}

	// Initialize AI config with defaults if not present
	if config.AI == nil {
		config.AI = DefaultAIConfig
	}

	// Initialize AICodeOtel config with default ports if enabled but port not set
	if config.AICodeOtel != nil && config.AICodeOtel.GRPCPort == 0 {
		config.AICodeOtel.GRPCPort = DefaultAICodeOtelGRPCPort
	}
	if config.AICodeOtel != nil && config.AICodeOtel.HTTPPort == 0 {
		config.AICodeOtel.HTTPPort = DefaultAICodeOtelHTTPPort
	}

	if config.AICodeOtel != nil && config.AICodeOtel.Debug != nil && *config.AICodeOtel.Debug {
		config.AICodeOtel.Debug = &truthy
	}
	if config.SocketPath == "" {
		config.SocketPath = DefaultSocketPath
	}

	// Initialize LogCleanup with defaults if not present (enabled by default with 100MB threshold)
	if config.LogCleanup == nil {
		config.LogCleanup = &LogCleanup{
			Enabled:     &truthy,
			ThresholdMB: 100,
		}
	} else {
		if config.LogCleanup.Enabled == nil {
			config.LogCleanup.Enabled = &truthy
		}
		if config.LogCleanup.ThresholdMB == 0 {
			config.LogCleanup.ThresholdMB = 100
		}
	}

	// Save to cache. The global is set under the same lock: the daemon reads with
	// WithSkipCache from several goroutines.
	cs.mu.Lock()
	cs.cachedConfig = &config
	UserShellTimeConfig = config
	cs.mu.Unlock()
	return
}
