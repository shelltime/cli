package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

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
	// PointsAtShellTime reports whether otel_endpoint is one ShellTime wrote.
	PointsAtShellTime() (bool, error)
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

// GrokHomes returns the Grok Build home directories: $GROK_HOME split as a comma-separated
// path list, or ~/.grok when that variable is unset. The first entry holds config.toml.
func GrokHomes() []string {
	homes := splitPathList(os.Getenv("GROK_HOME"))
	if len(homes) > 0 {
		return homes
	}
	homeDir, _ := os.UserHomeDir()
	if homeDir == "" {
		return nil
	}
	return []string{filepath.Join(homeDir, grokConfigDir)}
}

// ResolveGrokHome returns the Grok Build home that holds config.toml: the first $GROK_HOME
// entry, otherwise ~/.grok.
func ResolveGrokHome() string {
	homes := GrokHomes()
	if len(homes) == 0 {
		return grokConfigDir
	}
	return homes[0]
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

func (s *grokOtelConfigService) configTarget() (string, error) {
	target := s.configPath
	// Follow a leaf symlink (e.g. dotfiles repo) just as Grok Build itself does.
	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(target)
		if err != nil {
			return "", fmt.Errorf("failed to resolve config symlink: %w", err)
		}
		if resolved != "" {
			target = resolved
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return "", fmt.Errorf("failed to create config directory: %w", err)
	}
	return target, nil
}

func (s *grokOtelConfigService) writeConfigBytes(data []byte) error {
	target, err := s.configTarget()
	if err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
	}
	if err := writeFileAtomicMode(target, data, mode); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}
	return nil
}

func (s *grokOtelConfigService) readConfigBytes() ([]byte, error) {
	data, err := os.ReadFile(s.configPath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}
	return data, nil
}

// Install merges ShellTime's external OTEL settings into the [telemetry] table of ~/.grok/config.toml,
// keeping the user's other [telemetry] keys (events_url, trace_upload, ...), comments, and all other
// tables intact.
func (s *grokOtelConfigService) Install() error {
	data, err := s.readConfigBytes()
	if err != nil {
		return err
	}
	if len(data) > 0 {
		var parsed map[string]any
		if err := toml.Unmarshal(data, &parsed); err != nil {
			return fmt.Errorf("failed to parse existing config: %w", err)
		}
	}
	patched, err := patchGrokTelemetry(data, grokTelemetryInstallValues(), nil)
	if err != nil {
		return err
	}
	return s.writeConfigBytes(patched)
}

func grokTelemetryInstallValues() map[string]string {
	values := make(map[string]string, len(grokOtelManagedSettings)+1)
	for _, setting := range grokOtelManagedSettings {
		values[setting.key] = tomlLiteral(setting.value)
	}
	values["otel_endpoint"] = tomlLiteral(AICodeOtelHTTPEndpoint)
	return values
}

func tomlLiteral(value any) string {
	switch v := value.(type) {
	case bool:
		if v {
			return "true"
		}
		return "false"
	case string:
		return strconv.Quote(v)
	default:
		return fmt.Sprint(v)
	}
}

// Uninstall removes ShellTime's OTEL settings from [telemetry] in ~/.grok/config.toml when
// otel_endpoint points at ShellTime. A disabled block is removed too: install wrote those keys,
// and leaving them would point a later enable at ShellTime again. Other keys and comments stay.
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
	if endpoint != AICodeOtelHTTPEndpoint && endpoint != AICodeOtelEndpoint {
		return nil
	}
	data, err := s.readConfigBytes()
	if err != nil {
		return err
	}
	remove := make([]string, 0, len(grokOtelManagedSettings)+1)
	remove = append(remove, "otel_endpoint")
	for _, setting := range grokOtelManagedSettings {
		remove = append(remove, setting.key)
	}
	patched, err := patchGrokTelemetry(data, nil, remove)
	if err != nil {
		return err
	}
	return s.writeConfigBytes(patched)
}

// PointsAtShellTime reports whether otel_endpoint is one ShellTime has written, including the
// older gRPC endpoint. Uninstall uses this so a disabled managed block is still removed.
func (s *grokOtelConfigService) PointsAtShellTime() (bool, error) {
	endpoint, err := s.Endpoint()
	if err != nil {
		return false, err
	}
	return endpoint == AICodeOtelHTTPEndpoint || endpoint == AICodeOtelEndpoint, nil
}

// Check returns true when ~/.grok/config.toml sends external OTEL to ShellTime's HTTP receiver.
// The gRPC endpoint is not enough: Grok Build's exporter uses HTTP, and doctor treats the gRPC
// endpoint as a mismatch. An unset protocol is accepted; a set protocol must be http/protobuf
// or http/json, the same rule doctor applies.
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
	if !enabled || endpoint != AICodeOtelHTTPEndpoint {
		return false, nil
	}
	protocol, _ := telemetry["otel_protocol"].(string)
	if protocol != "" && protocol != "http/protobuf" && protocol != "http/json" {
		return false, nil
	}
	return true, nil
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
