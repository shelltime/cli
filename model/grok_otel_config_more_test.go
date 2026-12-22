package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGrokOtelConfigService_ErrorPathsAndSymlink(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	svc := NewGrokOtelConfigServiceAt(cfgPath)

	require.NoError(t, svc.Uninstall())
	endpoint, err := svc.Endpoint()
	require.NoError(t, err)
	assert.Empty(t, endpoint)
	protocol, err := svc.Protocol()
	require.NoError(t, err)
	assert.Empty(t, protocol)
	missing, err := svc.MissingManagedKeys()
	require.NoError(t, err)
	assert.NotEmpty(t, missing)

	require.NoError(t, os.WriteFile(cfgPath, []byte(""), 0644))
	ok, err := svc.Check()
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, os.WriteFile(cfgPath, []byte("model = 1\n"), 0644))
	require.NoError(t, svc.Uninstall())

	require.NoError(t, os.WriteFile(cfgPath, []byte("[[[bad"), 0644))
	_, err = svc.Check()
	require.Error(t, err)
	_, err = svc.Endpoint()
	require.Error(t, err)
	_, err = svc.Protocol()
	require.Error(t, err)
	_, err = svc.MissingManagedKeys()
	require.Error(t, err)
	require.Error(t, svc.Install())
	require.Error(t, svc.Uninstall())

	require.NoError(t, os.Remove(cfgPath))
	require.NoError(t, os.Mkdir(cfgPath, 0755))
	_, err = svc.Endpoint()
	require.Error(t, err)
	require.NoError(t, os.Remove(cfgPath))

	target := filepath.Join(dir, "real.toml")
	require.NoError(t, os.WriteFile(target, []byte("model = \"grok-4.7\"\n"), 0644))
	require.NoError(t, os.Symlink(target, cfgPath))
	require.NoError(t, svc.Install())
	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Contains(t, string(data), "otel_endpoint")
	link, err := os.Readlink(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, target, link)

	legacy := NewGrokOtelConfigServiceAt(filepath.Join(dir, "legacy.toml"))
	require.NoError(t, os.WriteFile(legacy.ConfigPath(), []byte("[telemetry]\notel_enabled = true\notel_endpoint = \""+AICodeOtelEndpoint+"\"\n"), 0644))
	ok, err = legacy.Check()
	require.NoError(t, err)
	assert.False(t, ok, "the gRPC endpoint is not the HTTP receiver Grok Build exports to")
	points, err := legacy.PointsAtShellTime()
	require.NoError(t, err)
	assert.True(t, points)
	require.NoError(t, legacy.Uninstall())
	endpoint, err = legacy.Endpoint()
	require.NoError(t, err)
	assert.Empty(t, endpoint)
}
