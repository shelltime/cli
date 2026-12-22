package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolvedGrokBuildConfigAndSyncFlags(t *testing.T) {
	assert.Nil(t, ShellTimeConfig{}.ResolvedGrokBuildConfig())
	assert.False(t, ShellTimeConfig{}.CursorUsageSyncEnabled())

	enabled := true
	disabled := false
	cfg := ShellTimeConfig{
		Cursor:    &CursorConfig{APIKey: "cursor-key", APIEndpoint: "https://cursor.example"},
		GrokBuild: &CursorConfig{Enabled: &enabled, APIKey: "grok-key", APIEndpoint: "https://grok.example"},
	}
	merged := cfg.ResolvedGrokBuildConfig()
	require.NotNil(t, merged)
	assert.Equal(t, "grok-key", merged.APIKey)
	assert.Equal(t, "https://grok.example", merged.APIEndpoint)
	require.NotNil(t, merged.Enabled)
	assert.True(t, *merged.Enabled)
	assert.True(t, cfg.CursorUsageSyncEnabled())
	assert.True(t, cfg.GrokBuildUsageSyncEnabled())

	cfg.GrokBuild.Enabled = &disabled
	assert.False(t, cfg.CursorUsageSyncEnabled())

	keyOnly := ShellTimeConfig{GrokBuild: &CursorConfig{APIKey: "k"}}
	assert.True(t, keyOnly.CursorUsageSyncEnabled())

	otelOn := true
	assert.True(t, ShellTimeConfig{AICodeOtel: &AICodeOtel{Enabled: &otelOn}}.CursorUsageSyncEnabled())
}

func TestMergeLocalGrokBuildAndHTTPPort(t *testing.T) {
	base := ShellTimeConfig{AICodeOtel: &AICodeOtel{HTTPPort: 1}}
	enabled := false
	local := ShellTimeConfig{
		AICodeOtel: &AICodeOtel{HTTPPort: 54028},
		GrokBuild:  &CursorConfig{Enabled: &enabled, APIKey: "local-key", APIEndpoint: "https://local.example"},
	}
	mergeConfig(&base, &local)
	require.NotNil(t, base.AICodeOtel)
	assert.Equal(t, 54028, base.AICodeOtel.HTTPPort)
	require.NotNil(t, base.GrokBuild)
	assert.Equal(t, "local-key", base.GrokBuild.APIKey)
	assert.Equal(t, "https://local.example", base.GrokBuild.APIEndpoint)
	require.NotNil(t, base.GrokBuild.Enabled)
	assert.False(t, *base.GrokBuild.Enabled)

	base2 := ShellTimeConfig{}
	mergeConfig(&base2, &ShellTimeConfig{GrokBuild: &CursorConfig{APIKey: "only"}})
	require.NotNil(t, base2.GrokBuild)
	assert.Equal(t, "only", base2.GrokBuild.APIKey)
}
