package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGrokOtelConfigService_InstallCheckUninstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GROK_HOME", "")

	svc := NewGrokOtelConfigService()
	assert.Equal(t, filepath.Join(home, ".grok", "config.toml"), svc.ConfigPath())
	ok, err := svc.Check()
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, svc.Install())
	ok, err = svc.Check()
	require.NoError(t, err)
	assert.True(t, ok)

	endpoint, err := svc.Endpoint()
	require.NoError(t, err)
	assert.Equal(t, AICodeOtelHTTPEndpoint, endpoint)

	protocol, err := svc.Protocol()
	require.NoError(t, err)
	assert.Equal(t, "http/protobuf", protocol)

	missing, err := svc.MissingManagedKeys()
	require.NoError(t, err)
	assert.Empty(t, missing)

	require.NoError(t, svc.Uninstall())
	ok, err = svc.Check()
	require.NoError(t, err)
	assert.False(t, ok)
	endpoint, err = svc.Endpoint()
	require.NoError(t, err)
	assert.Empty(t, endpoint)
}

func TestGrokOtelConfigService_PreservesOtherSettingsAndGrokHome(t *testing.T) {
	customHome := t.TempDir()
	t.Setenv("GROK_HOME", customHome)

	cfgPath := filepath.Join(customHome, "config.toml")
	existing := `model = "grok-4.7"

[telemetry]
custom_flag = "keep-me"

[compat.cursor]
hooks = true
`
	require.NoError(t, os.WriteFile(cfgPath, []byte(existing), 0644))

	svc := NewGrokOtelConfigService()
	assert.Equal(t, cfgPath, svc.ConfigPath())

	require.NoError(t, svc.Install())
	data, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	var afterInstall map[string]any
	require.NoError(t, toml.Unmarshal(data, &afterInstall))
	assert.Equal(t, "grok-4.7", afterInstall["model"])
	telemetry, _ := afterInstall["telemetry"].(map[string]any)
	require.NotNil(t, telemetry)
	assert.Equal(t, "keep-me", telemetry["custom_flag"])
	assert.Equal(t, AICodeOtelHTTPEndpoint, telemetry["otel_endpoint"])
	compat, _ := afterInstall["compat"].(map[string]any)
	require.NotNil(t, compat)
	cursorCompat, _ := compat["cursor"].(map[string]any)
	require.NotNil(t, cursorCompat)
	assert.Equal(t, true, cursorCompat["hooks"])

	require.NoError(t, svc.Uninstall())
	data, err = os.ReadFile(cfgPath)
	require.NoError(t, err)
	var afterUninstall map[string]any
	require.NoError(t, toml.Unmarshal(data, &afterUninstall))
	assert.Equal(t, "grok-4.7", afterUninstall["model"])
	telemetry, _ = afterUninstall["telemetry"].(map[string]any)
	require.NotNil(t, telemetry)
	assert.Equal(t, "keep-me", telemetry["custom_flag"])
	_, hasEndpoint := telemetry["otel_endpoint"]
	assert.False(t, hasEndpoint)
}

func TestGrokOtelConfigService_MissingManagedKeys(t *testing.T) {
	customHome := t.TempDir()
	t.Setenv("GROK_HOME", customHome)

	cfgPath := filepath.Join(customHome, "config.toml")
	partial := `[telemetry]
otel_enabled = true
otel_endpoint = "` + AICodeOtelHTTPEndpoint + `"
otel_protocol = "http/protobuf"
`
	require.NoError(t, os.WriteFile(cfgPath, []byte(partial), 0644))

	svc := NewGrokOtelConfigService()
	missing, err := svc.MissingManagedKeys()
	require.NoError(t, err)
	assert.Contains(t, missing, "otel_metrics_exporter")
	assert.Contains(t, missing, "otel_logs_exporter")
	assert.Contains(t, missing, "otel_log_user_prompts")
}
