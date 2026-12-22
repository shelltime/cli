package commands

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

func TestGrokInstallAndUninstallFlags(t *testing.T) {
	home, repo := setupAgentHooksCommand(t)
	grokHome := filepath.Join(home, ".grok")
	t.Setenv("GROK_HOME", grokHome)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{GrokCommand}}

	install := &cli.Command{Name: "install", Flags: GrokInstallCommand.Flags}
	require.NoError(t, install.Set("otel-only", "true"))
	require.NoError(t, install.Set("hooks-only", "true"))
	require.Error(t, commandGrokInstall(context.Background(), install))

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "grok", "install", "--otel-only"}))
	assert.Contains(t, stripANSI(out.String()), "Grok Build OTEL configuration has been installed")
	ok, err := model.NewGrokOtelConfigService().Check()
	require.NoError(t, err)
	assert.True(t, ok)
	assert.NoFileExists(t, filepath.Join(repo, ".cursor", "hooks.json"))

	require.NoError(t, app.Run(context.Background(), []string{"t", "grok", "uninstall", "--otel-only"}))
	ok, err = model.NewGrokOtelConfigService().Check()
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, app.Run(context.Background(), []string{"t", "grok", "install", "--hooks-only"}))
	assert.FileExists(t, filepath.Join(repo, ".cursor", "hooks.json"))
	ok, err = model.NewGrokOtelConfigService().Check()
	require.NoError(t, err)
	assert.False(t, ok)

	uninstall := &cli.Command{Name: "uninstall", Flags: GrokUninstallCommand.Flags}
	require.NoError(t, uninstall.Set("otel-only", "true"))
	require.NoError(t, uninstall.Set("hooks-only", "true"))
	require.Error(t, commandGrokUninstall(context.Background(), uninstall))

	require.NoError(t, app.Run(context.Background(), []string{"t", "grok", "install", "--otel-only"}))
	require.NoError(t, app.Run(context.Background(), []string{"t", "grok", "uninstall"}))
	status, err := model.NewCursorProjectHooksService(repo).Status()
	require.NoError(t, err)
	assert.False(t, status.Installed)
	ok, err = model.NewGrokOtelConfigService().Check()
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, os.MkdirAll(grokHome, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(grokHome, "config.toml"), []byte("[[[bad"), 0644))
	require.Error(t, commandGrokInstall(context.Background(), &cli.Command{Name: "install", Flags: GrokInstallCommand.Flags}))

	// Hooks need a repository. OTEL does not, and a failed hooks step still writes it.
	require.NoError(t, os.Remove(filepath.Join(grokHome, "config.toml")))
	t.Chdir(home)
	require.Error(t, app.Run(context.Background(), []string{"t", "grok", "install"}))
	ok, err = model.NewGrokOtelConfigService().Check()
	require.NoError(t, err)
	assert.True(t, ok)
}
