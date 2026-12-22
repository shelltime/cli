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

// Install and Uninstall touch only the lines of the keys they manage, so what the user wrote
// around them, comments included, comes back byte for byte.
func TestGrokOtelConfigService_KeepsTheFileAsWritten(t *testing.T) {
	managed := `otel_enabled = true
otel_metrics_exporter = "otlp"
otel_logs_exporter = "otlp"
otel_protocol = "http/protobuf"
otel_log_user_prompts = true
otel_log_assistant_responses = true
otel_log_tool_details = true
otel_log_tool_content = false
otel_endpoint = "` + AICodeOtelHTTPEndpoint + `"
`
	tests := []struct {
		name, before, installed, after string
	}{
		{
			name:      "a table of the user's own",
			before:    "# my models\nmodel = \"grok-4.7\" # fast\n\n[telemetry] # mine\n# keep this\nevents_url = \"https://e.example\"\n\n[ui]\ntheme = \"dark\"\n",
			installed: "# my models\nmodel = \"grok-4.7\" # fast\n\n[telemetry] # mine\n" + managed + "# keep this\nevents_url = \"https://e.example\"\n\n[ui]\ntheme = \"dark\"\n",
		},
		{
			name:      "no table",
			before:    "z = 1\n# last word\na = 2\n",
			installed: "z = 1\n# last word\na = 2\n\n[telemetry]\n" + managed,
			after:     "z = 1\n# last word\na = 2\n\n",
		},
		{
			name:      "no final newline",
			before:    "a = 2",
			installed: "a = 2\n\n[telemetry]\n" + managed,
			after:     "a = 2\n\n",
		},
		{
			name:      "an empty table before another",
			before:    "[telemetry]\n[ui]\ntheme = \"dark\"\n",
			installed: "[telemetry]\n" + managed + "[ui]\ntheme = \"dark\"\n",
			after:     "[ui]\ntheme = \"dark\"\n",
		},
		{
			name:   "keys set already",
			before: "[telemetry]\notel_endpoint = 'https://old.example' # was ours\nx = 1\notel_enabled = false\n",
			installed: "[telemetry]\n" + `otel_metrics_exporter = "otlp"
otel_logs_exporter = "otlp"
otel_protocol = "http/protobuf"
otel_log_user_prompts = true
otel_log_assistant_responses = true
otel_log_tool_details = true
otel_log_tool_content = false
` + "otel_endpoint = \"" + AICodeOtelHTTPEndpoint + "\" # was ours\nx = 1\notel_enabled = true\n",
			after: "[telemetry]\nx = 1\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			require.NoError(t, os.WriteFile(path, []byte(tt.before), 0600))
			svc := NewGrokOtelConfigServiceAt(path)

			require.NoError(t, svc.Install())
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, tt.installed, string(data))
			require.NoError(t, svc.Install(), "again changes nothing")
			data, _ = os.ReadFile(path)
			assert.Equal(t, tt.installed, string(data))

			require.NoError(t, svc.Uninstall())
			data, err = os.ReadFile(path)
			require.NoError(t, err)
			want := tt.after
			if want == "" {
				want = tt.before
			}
			assert.Equal(t, want, string(data))

			info, err := os.Stat(path)
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0600), info.Mode().Perm(), "a private config stays private")
			entries, err := os.ReadDir(filepath.Dir(path))
			require.NoError(t, err)
			assert.Len(t, entries, 1, "no temporary file left behind")
		})
	}
}

// A [telemetry] written in a shape the line edit doesn't handle still ends up right.
func TestGrokOtelConfigService_OtherTableShapes(t *testing.T) {
	for name, before := range map[string]string{
		"inline table":     "telemetry = { events_url = \"https://e.example\" }\n",
		"dotted keys":      "telemetry.events_url = \"https://e.example\"\n",
		"quoted header":    "[\"telemetry\"]\nevents_url = \"https://e.example\"\n",
		"a value to undo":  "[telemetry]\nevents_url = \"https://e.example\"\notel_endpoint = [\"a\"]\n",
		"multiline string": "[telemetry]\notel_endpoint = \"\"\"\nhttps://a\"\"\"\nevents_url = \"https://e.example\"\n",
		"crlf":             "[telemetry]\r\nevents_url = \"https://e.example\"\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			require.NoError(t, os.WriteFile(path, []byte(before), 0644))
			svc := NewGrokOtelConfigServiceAt(path)

			require.NoError(t, svc.Install())
			ok, err := svc.Check()
			require.NoError(t, err)
			assert.True(t, ok)

			require.NoError(t, svc.Uninstall())
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			var got map[string]any
			require.NoError(t, toml.Unmarshal(data, &got))
			assert.Equal(t, map[string]any{"telemetry": map[string]any{"events_url": "https://e.example"}}, got)
		})
	}
}

func TestGrokOtelConfigService_CheckNeedsWhatTheDaemonServes(t *testing.T) {
	tests := []struct {
		name, endpoint, protocol string
		want                     bool
	}{
		{"http", AICodeOtelHTTPEndpoint, "http/protobuf", true},
		{"http json", AICodeOtelHTTPEndpoint, "http/json", true},
		{"no protocol", AICodeOtelHTTPEndpoint, "", true},
		{"grpc protocol", AICodeOtelHTTPEndpoint, "grpc", false},
		{"grpc receiver", AICodeOtelEndpoint, "grpc", false},
		{"another collector", "https://otel.example", "http/protobuf", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			body := "[telemetry]\notel_enabled = true\notel_endpoint = \"" + tt.endpoint + "\"\n"
			if tt.protocol != "" {
				body += "otel_protocol = \"" + tt.protocol + "\"\n"
			}
			require.NoError(t, os.WriteFile(path, []byte(body), 0644))
			ok, err := NewGrokOtelConfigServiceAt(path).Check()
			require.NoError(t, err)
			assert.Equal(t, tt.want, ok)
		})
	}
}
