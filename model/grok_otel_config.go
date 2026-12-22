package model

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const (
	grokConfigDir  = ".grok"
	grokConfigFile = "config.toml"
)

// grokOtelManagedSettings are the [telemetry] keys `shelltime grok install` sets
// (xai-org/grok-build docs/user-guide/24-monitoring-usage.md). Together with
// otel_endpoint they are the only keys Install writes and Uninstall removes.
var grokOtelManagedSettings = []tomlTableKey{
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

// ResolveGrokHome returns $GROK_HOME when set, otherwise ~/.grok, and "" when there is no home
// folder to look in, so nothing is read from or written to the folder a command runs in.
func ResolveGrokHome() string {
	if custom := strings.TrimSpace(os.Getenv("GROK_HOME")); custom != "" {
		return custom
	}
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		return ""
	}
	return filepath.Join(homeDir, grokConfigDir)
}

// NewGrokOtelConfigService creates a new Grok Build TUI OTEL config service using $GROK_HOME or ~/.grok.
func NewGrokOtelConfigService() GrokOtelConfigService {
	home := ResolveGrokHome()
	if home == "" {
		return NewGrokOtelConfigServiceAt("")
	}
	return NewGrokOtelConfigServiceAt(filepath.Join(home, grokConfigFile))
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

// editTelemetry sets and removes keys of [telemetry] and saves the file, changing only the lines
// those keys are on. A table left empty goes.
func (s *grokOtelConfigService) editTelemetry(set []tomlTableKey, remove []string) error {
	if s.configPath == "" {
		return errors.New("no home folder: set HOME or GROK_HOME")
	}
	target := s.configPath
	// Follow a leaf symlink (e.g. dotfiles repo) just as Grok Build itself does.
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	perm := os.FileMode(0644)
	data, err := os.ReadFile(target)
	switch {
	case os.IsNotExist(err):
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return fmt.Errorf("failed to create config directory: %w", err)
		}
	case err != nil:
		return fmt.Errorf("failed to read config file: %w", err)
	default:
		if info, err := os.Stat(target); err == nil {
			perm = info.Mode().Perm()
		}
	}

	want, err := decodeConfigMap(data, formatTOML)
	if err != nil {
		return fmt.Errorf("failed to parse config: %w", err)
	}
	telemetry, _ := want["telemetry"].(map[string]any)
	if telemetry == nil {
		telemetry = make(map[string]any)
	}
	for _, setting := range set {
		telemetry[setting.key] = setting.value
	}
	for _, key := range remove {
		delete(telemetry, key)
	}
	want["telemetry"] = telemetry
	if len(telemetry) == 0 {
		delete(want, "telemetry")
	}

	edited, ok := editTOMLTable(data, "telemetry", set, remove, len(telemetry) == 0)
	if ok {
		got, err := decodeConfigMap(edited, formatTOML)
		ok = err == nil && reflect.DeepEqual(want, got)
	}
	if !ok {
		// [telemetry] is written in a shape the edit leaves alone: encode the file again, which
		// keeps every setting but not the comments
		if edited, err = toml.Marshal(want); err != nil {
			return fmt.Errorf("failed to marshal config: %w", err)
		}
	}
	if bytes.Equal(edited, data) {
		return nil
	}
	return replaceFileKeepingMode(target, edited, perm)
}

// Install merges ShellTime's external OTEL settings into the [telemetry] table of ~/.grok/config.toml,
// keeping the user's other [telemetry] keys (events_url, trace_upload, ...), all other tables and
// the comments as they are.
func (s *grokOtelConfigService) Install() error {
	endpoint := tomlTableKey{key: "otel_endpoint", value: AICodeOtelHTTPEndpoint}
	return s.editTelemetry(append(slices.Clone(grokOtelManagedSettings), endpoint), nil)
}

// Uninstall removes ShellTime's OTEL settings from [telemetry] in ~/.grok/config.toml when
// otel_endpoint points at the ShellTime daemon, whichever of its receivers. The [telemetry]
// table is removed only when nothing else remains in it.
func (s *grokOtelConfigService) Uninstall() error {
	endpoint, err := s.Endpoint()
	if err != nil {
		return err
	}
	if endpoint != AICodeOtelHTTPEndpoint && endpoint != AICodeOtelEndpoint {
		return nil
	}
	keys := []string{"otel_endpoint"}
	for _, setting := range grokOtelManagedSettings {
		keys = append(keys, setting.key)
	}
	return s.editTelemetry(nil, keys)
}

// Check returns true when ~/.grok/config.toml has external OTEL enabled and pointing at the
// ShellTime daemon's HTTP receiver over a protocol it serves. The gRPC endpoint doesn't count:
// Grok Build's gRPC exporter doesn't reach the daemon.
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
	protocol, _ := telemetry["otel_protocol"].(string)
	return enabled && endpoint == AICodeOtelHTTPEndpoint && GrokOtelProtocolServed(protocol), nil
}

// GrokOtelProtocolServed reports whether the daemon's HTTP receiver serves otel_protocol. One
// that isn't set counts, since the environment may name it.
func GrokOtelProtocolServed(protocol string) bool {
	return protocol == "" || protocol == "http/protobuf" || protocol == "http/json"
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
