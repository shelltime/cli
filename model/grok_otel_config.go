package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const (
	grokConfigDir  = ".grok"
	grokConfigFile = "config.toml"
)

// grokOtelSetting is a key under [telemetry] in ~/.grok/config.toml that
// `shelltime grok install` manages.
type grokOtelSetting struct {
	key   string
	value any
}

// grokOtelManagedSettings are the [telemetry] keys `shelltime grok install` sets
// (xai-org/grok-build docs/user-guide/24-monitoring-usage.md). Together with
// otel_endpoint they are the only keys Install writes and Uninstall removes.
var grokOtelManagedSettings = []grokOtelSetting{
	{key: "otel_enabled", value: true},
	{key: "otel_metrics_exporter", value: "otlp"},
	{key: "otel_logs_exporter", value: "otlp"},
	// Grok Build's gRPC exporter currently fails with HTTP transport in 1.0.x;
	// http/protobuf is the recommended and reliable protocol.
	{key: "otel_protocol", value: "http/protobuf"},
	{key: "otel_log_user_prompts", value: true},
	{key: "otel_log_assistant_responses", value: true},
	{key: "otel_log_tool_details", value: true},
	{key: "otel_log_tool_content", value: false},
}

// GrokOtelConfigService manages Grok Build Terminal UI external OpenTelemetry configuration
// in $GROK_HOME/config.toml (default ~/.grok/config.toml).
type GrokOtelConfigService interface {
	Install() error
	Uninstall() error
	Check() (bool, error)
	// Endpoint returns telemetry.otel_endpoint, or "" when not set.
	Endpoint() (string, error)
	// Protocol returns telemetry.otel_protocol, or "" when not set.
	Protocol() (string, error)
	// MissingManagedKeys returns the managed [telemetry] otel_* keys that aren't set.
	MissingManagedKeys() ([]string, error)
	// ConfigPath returns the resolved path to config.toml.
	ConfigPath() string
}

type grokOtelConfigService struct {
	configPath string
}

// ResolveGrokHome returns $GROK_HOME when set, otherwise ~/.grok.
func ResolveGrokHome() string {
	if custom := strings.TrimSpace(os.Getenv("GROK_HOME")); custom != "" {
		return custom
	}
	homeDir, _ := os.UserHomeDir()
	return filepath.Join(homeDir, grokConfigDir)
}

// NewGrokOtelConfigService creates a new Grok Build TUI OTEL config service using $GROK_HOME or ~/.grok.
func NewGrokOtelConfigService() GrokOtelConfigService {
	return NewGrokOtelConfigServiceAt(filepath.Join(ResolveGrokHome(), grokConfigFile))
}

// NewGrokOtelConfigServiceAt creates a Grok Build TUI OTEL config service targeting a specific config.toml path.
func NewGrokOtelConfigServiceAt(configPath string) GrokOtelConfigService {
	return &grokOtelConfigService{
		configPath: configPath,
	}
}

func (s *grokOtelConfigService) ConfigPath() string {
	return s.configPath
}

func (s *grokOtelConfigService) readConfig() (map[string]any, error) {
	config := make(map[string]any)
	data, err := os.ReadFile(s.configPath)
	if os.IsNotExist(err) {
		return config, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}
	if len(data) > 0 {
		if err := toml.Unmarshal(data, &config); err != nil {
			return nil, fmt.Errorf("failed to parse config: %w", err)
		}
	}
	return config, nil
}

func (s *grokOtelConfigService) writeConfig(config map[string]any) error {
	data, err := toml.Marshal(config)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}
	target := s.configPath
	// Follow a leaf symlink (e.g. dotfiles repo) just as Grok Build itself does.
	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if resolved, err := filepath.EvalSymlinks(target); err == nil && resolved != "" {
			target = resolved
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}
	if err := os.WriteFile(target, data, 0644); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}
	return nil
}

// Install merges ShellTime's external OTEL settings into the [telemetry] table of ~/.grok/config.toml,
// keeping the user's other [telemetry] keys (events_url, trace_upload, ...) and all other tables intact.
func (s *grokOtelConfigService) Install() error {
	config, err := s.readConfig()
	if err != nil {
		return fmt.Errorf("failed to parse existing config: %w", err)
	}

	telemetry, _ := config["telemetry"].(map[string]any)
	if telemetry == nil {
		telemetry = make(map[string]any)
	}
	for _, setting := range grokOtelManagedSettings {
		telemetry[setting.key] = setting.value
	}
	telemetry["otel_endpoint"] = AICodeOtelHTTPEndpoint
	config["telemetry"] = telemetry

	return s.writeConfig(config)
}

// Uninstall removes ShellTime's OTEL settings from [telemetry] in ~/.grok/config.toml when
// otel_endpoint points at ShellTime (or removes only the managed keys). The [telemetry] table
// is removed only when nothing else remains in it.
func (s *grokOtelConfigService) Uninstall() error {
	if _, err := os.Stat(s.configPath); os.IsNotExist(err) {
		return nil
	}

	config, err := s.readConfig()
	if err != nil {
		return err
	}

	telemetry, ok := config["telemetry"].(map[string]any)
	if !ok {
		return nil
	}
	endpoint, _ := telemetry["otel_endpoint"].(string)
	if endpoint == AICodeOtelHTTPEndpoint || endpoint == AICodeOtelEndpoint {
		delete(telemetry, "otel_endpoint")
		for _, setting := range grokOtelManagedSettings {
			delete(telemetry, setting.key)
		}
	}
	if len(telemetry) == 0 {
		delete(config, "telemetry")
	} else {
		config["telemetry"] = telemetry
	}

	return s.writeConfig(config)
}

// Check returns true when ~/.grok/config.toml has external OTEL enabled and pointing at the ShellTime daemon.
func (s *grokOtelConfigService) Check() (bool, error) {
	config, err := s.readConfig()
	if err != nil {
		return false, err
	}
	telemetry, _ := config["telemetry"].(map[string]any)
	if telemetry == nil {
		return false, nil
	}
	enabled, _ := telemetry["otel_enabled"].(bool)
	endpoint, _ := telemetry["otel_endpoint"].(string)
	return enabled && (endpoint == AICodeOtelHTTPEndpoint || endpoint == AICodeOtelEndpoint), nil
}

func (s *grokOtelConfigService) Endpoint() (string, error) {
	config, err := s.readConfig()
	if err != nil {
		return "", err
	}
	telemetry, _ := config["telemetry"].(map[string]any)
	if telemetry == nil {
		return "", nil
	}
	endpoint, _ := telemetry["otel_endpoint"].(string)
	return endpoint, nil
}

func (s *grokOtelConfigService) Protocol() (string, error) {
	config, err := s.readConfig()
	if err != nil {
		return "", err
	}
	telemetry, _ := config["telemetry"].(map[string]any)
	if telemetry == nil {
		return "", nil
	}
	protocol, _ := telemetry["otel_protocol"].(string)
	return protocol, nil
}

func (s *grokOtelConfigService) MissingManagedKeys() ([]string, error) {
	config, err := s.readConfig()
	if err != nil {
		return nil, err
	}
	telemetry, _ := config["telemetry"].(map[string]any)
	var missing []string
	for _, setting := range grokOtelManagedSettings {
		if _, ok := telemetry[setting.key]; !ok {
			missing = append(missing, setting.key)
		}
	}
	return missing, nil
}
