package commands

import (
	"context"
	"os"
	"os/exec"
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
	assert.Contains(t, stripANSI(out.String()), "✅ Grok Build telemetry installed in ~/.grok/config.toml")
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
}

// The Terminal UI's telemetry and the hooks are independent: neither failing keeps the other
// from being set up or removed.
func TestGrokInstallConfiguresOtelWhenHooksCannotBeInstalled(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	t.Setenv("GROK_HOME", filepath.Join(home, ".grok"))
	t.Chdir(home) // no project to put hooks in
	out := captureColor(t)

	app := &cli.Command{Name: "t", Commands: []*cli.Command{GrokCommand}}
	err := app.Run(context.Background(), []string{"t", "grok", "install"})
	require.ErrorIs(t, err, model.ErrHomeIsNotAProject)
	assert.Equal(t, 1, ExitCode(err))
	ok, checkErr := model.NewGrokOtelConfigService().Check()
	require.NoError(t, checkErr)
	assert.True(t, ok)
	text := stripANSI(out.String())
	assert.Contains(t, text, "Grok Build telemetry installed in")
	assert.Contains(t, text, privacyDocsURL)
	assert.NotContains(t, text, "hooks installed in")
}

func TestGrokUninstallRemovesOtelThatIsTurnedOff(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	grokHome := filepath.Join(home, ".grok")
	t.Setenv("GROK_HOME", grokHome)
	captureColor(t)
	path := filepath.Join(grokHome, "config.toml")
	app := &cli.Command{Name: "t", Commands: []*cli.Command{GrokCommand}}
	uninstall := func() error { return app.Run(context.Background(), []string{"t", "grok", "uninstall"}) }
	require.NoError(t, os.MkdirAll(grokHome, 0755))

	require.NoError(t, os.WriteFile(path, []byte("model = \"m\"\n[telemetry]\notel_enabled = false\notel_endpoint = \""+model.AICodeOtelHTTPEndpoint+"\"\n"), 0644))
	require.NoError(t, uninstall())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "model = \"m\"\n", string(data))

	own := "[telemetry]\notel_enabled = true\notel_endpoint = \"https://otel.example\"\n"
	require.NoError(t, os.WriteFile(path, []byte(own), 0644))
	require.NoError(t, uninstall())
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, own, string(data), "another collector's settings stay")

	require.NoError(t, os.WriteFile(path, []byte("[[[bad"), 0644))
	require.Error(t, uninstall())
}

func TestGrokIsNotDetectedInTheCurrentFolderWithoutAHome(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".grok"), 0o755))
	t.Chdir(dir)
	t.Setenv("GROK_HOME", "")
	t.Setenv("HOME", "")
	notOnPath := func(string) (string, error) { return "", exec.ErrNotFound }

	assert.False(t, grokTUIDetected(notOnPath))
	t.Setenv("HOME", dir)
	assert.True(t, grokTUIDetected(notOnPath))
}
