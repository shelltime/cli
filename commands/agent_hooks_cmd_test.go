package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/malamtime/cli/agenthook"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

// setupAgentHooksCommand gives the test a temp HOME and runs it in a new repository, whose root
// it returns with the HOME. GROK_HOME follows that HOME so `grok install` writes OTEL config
// there instead of the suite folder TestMain uses to hide the developer's login.
func setupAgentHooksCommand(t *testing.T) (home, repo string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GROK_HOME", filepath.Join(home, ".grok"))
	repo = t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0755))
	t.Chdir(repo)
	return home, repo
}

func TestCursorInstallAndUninstallCommands(t *testing.T) {
	home, repo := setupAgentHooksCommand(t)
	sub := filepath.Join(repo, "web")
	require.NoError(t, os.Mkdir(sub, 0755))
	t.Chdir(sub)
	path := filepath.Join(repo, ".cursor", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte(`{"version":1,"hooks":{"stop":[{"command":"say done"}]}}`), 0644))
	// What an older version installed in the user's own file, first with its binary gone, which
	// records nothing
	userPath := filepath.Join(home, ".cursor", "hooks.json")
	installUserHooksFor(t, userPath, "cursor", []string{"stop"}, filepath.Join(home, "gone", "shelltime"))
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "install"}))
	assert.NotContains(t, stripANSI(out.String()), "keep recording your other folders")

	installUserHooksFor(t, userPath, "cursor", []string{"stop"}, "")
	out.Reset()
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "install"}))
	text := stripANSI(out.String())
	assert.Contains(t, text, "Grok Build hooks installed in "+path)
	assert.Contains(t, text, "The ShellTime hooks in "+userPath+" keep recording your other folders")
	assert.Contains(t, text, "nothing is counted twice. `shelltime grok uninstall` removes both.")
	assert.Contains(t, text, "Commit it: Grok Build Cloud Agents run only the hooks in the repository.")
	assert.Contains(t, text, "Restart Grok Build")
	assert.Contains(t, text, "SHELLTIME_CLOUD=true")
	assert.Contains(t, text, "Privacy: the Grok Build hooks send your prompts")
	assert.Contains(t, text, "shelltime config disable agentHooks.sendContent")

	status, err := model.NewCursorProjectHooksService(repo).Status()
	require.NoError(t, err)
	assert.True(t, status.Installed)
	assert.Empty(t, status.MissingEvents)
	assert.Equal(t, []string{model.ProjectHookCLI}, status.Binaries)
	userStatus, err := model.NewCursorHooksService().Status()
	require.NoError(t, err)
	assert.True(t, userStatus.Installed, "the older version's hooks still record the other folders")

	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "u"}))
	userStatus, err = model.NewCursorHooksService().Status()
	require.NoError(t, err)
	assert.False(t, userStatus.Installed, "uninstall removes them too")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.JSONEq(t, `{"version":1,"hooks":{"stop":[{"command":"say done"}]}}`, string(data))
}

func TestCursorInstallCommand_RefusesInvalidFile(t *testing.T) {
	_, repo := setupAgentHooksCommand(t)
	path := filepath.Join(repo, ".cursor", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte(`{"version":1,`), 0644))
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	err := app.Run(context.Background(), []string{"t", "cursor", "i"})
	assert.ErrorIs(t, err, model.ErrHookFileInvalid)
	assert.Contains(t, out.String(), "Failed to install the Grok Build hooks")
	assert.NotContains(t, out.String(), "the Grok Build hooks send your prompts")
}

func TestCursorInstallCommand_RefusesWindows(t *testing.T) {
	_, repo := setupAgentHooksCommand(t)
	orig := agentHooksGOOS
	agentHooksGOOS = "windows"
	t.Cleanup(func() { agentHooksGOOS = orig })
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	err := app.Run(context.Background(), []string{"t", "cursor", "install"})
	assert.ErrorIs(t, err, model.ErrProjectHooksUnsupported)
	assert.Contains(t, stripANSI(out.String()), "macOS and Linux only")
	assert.NoFileExists(t, filepath.Join(repo, ".cursor", "hooks.json"))
}

func TestCursorInstallCommand_RefusesTheHomeFolder(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	t.Chdir(home)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	err := app.Run(context.Background(), []string{"t", "cursor", "install"})
	assert.ErrorIs(t, err, model.ErrHomeIsNotAProject)
	text := stripANSI(out.String())
	assert.Contains(t, text, "Failed to find the project")
	assert.Contains(t, text, "To track Grok Build in every folder on this machine, run `shelltime grok install --global`.")
	assert.NoFileExists(t, filepath.Join(home, ".cursor", "hooks.json"), "Grok Build's user-level file isn't written without --global")
}

func TestCursorInstallCommand_Global(t *testing.T) {
	home, repo := setupAgentHooksCommand(t)
	t.Chdir(home)
	userPath := filepath.Join(home, ".cursor", "hooks.json")
	// What an older version installed there, next to the user's own hook
	installUserHooksFor(t, userPath, "cursor", []string{"stop"}, "/usr/local/bin/shelltime")
	var file map[string]any
	require.NoError(t, json.Unmarshal(mustReadFile(t, userPath), &file))
	file["hooks"].(map[string]any)["stop"] = append([]any{map[string]any{"command": "say done"}}, file["hooks"].(map[string]any)["stop"].([]any)...)
	data, err := json.Marshal(file)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(userPath, data, 0644))
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "install", "--global"}))
	text := stripANSI(out.String())
	assert.Contains(t, text, "Grok Build hooks installed in "+userPath)
	assert.Contains(t, text, "They record Grok Build in every folder on this machine")
	assert.Contains(t, text, "Grok Build Cloud Agents run only a repository's .cursor/hooks.json")
	assert.Contains(t, text, "Restart Grok Build")
	assert.Contains(t, text, "Privacy: the Grok Build hooks send your prompts")
	assert.NotContains(t, text, "Commit it", "nothing to commit")

	status, err := model.NewCursorHooksService().Status()
	require.NoError(t, err)
	assert.Empty(t, status.MissingEvents)
	assert.Equal(t, agenthook.CursorEvents, status.GlobalEvents)
	assert.Equal(t, []string{model.ProjectHookCLI}, status.Binaries, "the older version's absolute path is replaced")
	require.NoError(t, json.Unmarshal(mustReadFile(t, userPath), &file))
	stop := file["hooks"].(map[string]any)["stop"].([]any)
	require.Len(t, stop, 2)
	assert.Equal(t, "say done", stop[0].(map[string]any)["command"], "the user's own hook stays first")
	assert.Equal(t, model.CursorGlobalHookCommand("stop"), stop[1].(map[string]any)["command"])

	// Both can be installed; --global uninstall leaves the repository's file
	t.Chdir(repo)
	out.Reset()
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "install"}))
	assert.Contains(t, stripANSI(out.String()), "The ShellTime hooks in "+userPath+" keep recording your other folders")
	out.Reset()
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "uninstall", "-g"}))
	assert.Contains(t, stripANSI(out.String()), "Grok Build hooks removed from "+userPath)
	status, err = model.NewCursorHooksService().Status()
	require.NoError(t, err)
	assert.False(t, status.Present)
	assert.JSONEq(t, `{"version":1,"hooks":{"stop":[{"command":"say done"}]}}`, string(mustReadFile(t, userPath)))
	projectStatus, err := model.NewCursorProjectHooksService(repo).Status()
	require.NoError(t, err)
	assert.True(t, projectStatus.Installed, "the repository's hooks stay")

	out.Reset()
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "uninstall", "--global"}))
	assert.Contains(t, stripANSI(out.String()), "No ShellTime hooks for Grok Build to remove in "+userPath)
}

func TestCursorInstallCommand_GlobalRefusesWindows(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	orig := agentHooksGOOS
	agentHooksGOOS = "windows"
	t.Cleanup(func() { agentHooksGOOS = orig })
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	captureColor(t)
	assert.ErrorIs(t, app.Run(context.Background(), []string{"t", "cursor", "install", "--global"}), model.ErrProjectHooksUnsupported)
	assert.NoFileExists(t, filepath.Join(home, ".cursor", "hooks.json"))
}

func TestCursorUninstallCommand_GlobalInvalidFileIsAnError(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	userPath := filepath.Join(home, ".cursor", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(userPath), 0755))
	require.NoError(t, os.WriteFile(userPath, []byte(`{"hooks":`), 0644))
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	assert.ErrorIs(t, app.Run(context.Background(), []string{"t", "cursor", "uninstall", "--global"}), model.ErrHookFileInvalid)
	assert.Contains(t, stripANSI(out.String()), "Failed to remove the Grok Build hooks from "+userPath)
}

func TestAgyInstallCommand_Global(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	userPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(userPath), 0755))
	// An older version's group between two of the user's
	require.NoError(t, os.WriteFile(userPath, []byte(`{"a":{},"shelltime":{"Stop":[{"type":"command","command":"/usr/local/bin/shelltime hook-ingest --agent agy --event Stop","timeout":15}]},"z":{}}`), 0644))
	app := &cli.Command{Name: "t", Commands: []*cli.Command{AgyCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "agy", "install", "--global"}))
	text := stripANSI(out.String())
	assert.Contains(t, text, "Antigravity hooks installed in "+userPath)
	assert.Contains(t, text, "They record Antigravity in every folder on this machine")
	assert.Contains(t, text, "Gemini API sandbox reads only a repository's .agents/hooks.json")
	assert.Contains(t, text, "Privacy: the Antigravity hooks send")

	var root map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(mustReadFile(t, userPath), &root))
	assert.NotContains(t, root, model.AntigravityHookGroup, "the older version's group is replaced")
	assert.Contains(t, root, model.AntigravityGlobalHookGroup)
	status, err := model.NewAntigravityHooksService().Status()
	require.NoError(t, err)
	assert.Equal(t, agenthook.AntigravityEvents, status.GlobalEvents)

	require.NoError(t, app.Run(context.Background(), []string{"t", "agy", "uninstall", "--global"}))
	assert.JSONEq(t, `{"a":{},"z":{}}`, string(mustReadFile(t, userPath)))
}

func TestCursorUninstallCommand_OutsideAProjectCleansTheUserFile(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	t.Chdir(home)
	userPath := filepath.Join(home, ".cursor", "hooks.json")
	installUserHooksFor(t, userPath, "cursor", agenthook.CursorEvents, "/usr/local/bin/shelltime")
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "uninstall"}))
	assert.Contains(t, stripANSI(out.String()), "Grok Build hooks removed from "+userPath)
	status, err := model.NewCursorHooksService().Status()
	require.NoError(t, err)
	assert.False(t, status.Installed)
}

func TestCursorUninstallCommand_NothingToRemoveOutsideAProject(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	t.Chdir(home)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "uninstall"}))
	assert.Contains(t, stripANSI(out.String()), "No ShellTime hooks for Grok Build to remove here")
}

func TestCursorUninstallCommand_RepositoryWithoutHooksIsNoRemoval(t *testing.T) {
	setupAgentHooksCommand(t)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "cursor", "uninstall"}))
	text := stripANSI(out.String())
	assert.NotContains(t, text, "removed from", "nothing was there to remove")
	assert.Contains(t, text, "No ShellTime hooks for Grok Build to remove here")
}

func TestCursorUninstallCommand_CleansTheUserFileWhenTheProjectFileIsInvalid(t *testing.T) {
	home, repo := setupAgentHooksCommand(t)
	path := filepath.Join(repo, ".cursor", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte(`{"version":1,`), 0644))
	installUserHooksFor(t, filepath.Join(home, ".cursor", "hooks.json"), "cursor", agenthook.CursorEvents, "/usr/local/bin/shelltime")
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CursorCommand}}

	captureColor(t)
	err := app.Run(context.Background(), []string{"t", "cursor", "uninstall"})
	assert.ErrorIs(t, err, model.ErrHookFileInvalid, "the project file's failure is still reported")
	status, statusErr := model.NewCursorHooksService().Status()
	require.NoError(t, statusErr)
	assert.False(t, status.Installed, "the user-level file was cleaned all the same")
}

func TestAgyUninstallCommand_InvalidGlobalFileIsAWarning(t *testing.T) {
	home, repo := setupAgentHooksCommand(t)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{AgyCommand}}
	captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "agy", "install"}))
	userPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(userPath), 0755))
	require.NoError(t, os.WriteFile(userPath, []byte("{\n// mine\n}"), 0644))

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "agy", "uninstall"}), "the project's hooks were removed, which is what was asked")
	text := stripANSI(out.String())
	assert.Contains(t, text, "Antigravity hooks removed from "+filepath.Join(repo, ".agents", "hooks.json"))
	assert.Contains(t, text, "Couldn't read "+userPath)
	assert.NotContains(t, text, "Failed")
}

func TestAgyInstallAndUninstallCommands(t *testing.T) {
	home, _ := setupAgentHooksCommand(t)
	repo := t.TempDir()
	t.Chdir(repo) // not a repository: the folder itself
	path := filepath.Join(repo, ".agents", "hooks.json")
	app := &cli.Command{Name: "t", Commands: []*cli.Command{AgyCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "antigravity", "install"}))
	text := stripANSI(out.String())
	assert.Contains(t, text, "Antigravity hooks installed in "+path)
	assert.Contains(t, text, "Gemini API sandbox")
	assert.Contains(t, text, "Restart Antigravity")
	assert.Contains(t, text, "Privacy: the Antigravity hooks send")
	assert.NotContains(t, text, "older version", "there was nothing to remove")

	var root map[string]map[string]json.RawMessage
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &root))
	assert.Len(t, root["shelltime"], 5)
	assert.NoFileExists(t, filepath.Join(home, ".gemini", "config", "hooks.json"), "the global file is left alone")

	require.NoError(t, app.Run(context.Background(), []string{"t", "agy", "uninstall"}))
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(data))
}

func TestAgyUninstallCommand_RemovesADisabledGroup(t *testing.T) {
	home, repo := setupAgentHooksCommand(t)
	userPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(userPath), 0755))
	require.NoError(t, os.WriteFile(userPath, []byte(`{"shelltime":{"enabled":false,"Stop":[{"type":"command","command":"/usr/local/bin/shelltime hook-ingest --agent agy --event Stop"}]},"mine":{}}`), 0644))
	projectPath := filepath.Join(repo, ".agents", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(projectPath), 0755))
	require.NoError(t, os.WriteFile(projectPath, []byte(`{"shelltime":{"enabled":false}}`), 0644))
	app := &cli.Command{Name: "t", Commands: []*cli.Command{AgyCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "agy", "uninstall"}))
	text := stripANSI(out.String())
	assert.Contains(t, text, "Antigravity hooks removed from "+projectPath)
	assert.Contains(t, text, "Antigravity hooks removed from "+userPath)
	assert.JSONEq(t, `{}`, string(mustReadFile(t, projectPath)))
	assert.JSONEq(t, `{"mine":{}}`, string(mustReadFile(t, userPath)), "disabled hooks would run again once enabled")
}

func TestAgyInstallCommand_LeavesAnInvalidGlobalFileAlone(t *testing.T) {
	home, repo := setupAgentHooksCommand(t)
	userPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(userPath), 0755))
	require.NoError(t, os.WriteFile(userPath, []byte("{\n// mine\n}"), 0644))
	app := &cli.Command{Name: "t", Commands: []*cli.Command{AgyCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "agy", "install"}))
	assert.NotContains(t, stripANSI(out.String()), "older version")
	status, err := model.NewAntigravityProjectHooksService(repo).Status()
	require.NoError(t, err)
	assert.True(t, status.Installed)
	assert.Equal(t, "{\n// mine\n}", string(mustReadFile(t, userPath)), "left as it was")
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func TestConfigDisableAgentHooksSendContent(t *testing.T) {
	path := setupConfigSetTest(t, "token: abc\n")
	app := &cli.Command{Name: "t", Commands: []*cli.Command{ConfigCommand}}

	out := captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "config", "disable", "agentHooks.sendContent"}))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "token: abc\nagentHooks:\n  sendContent: false\n", string(data))
	assert.Contains(t, out.String(), "agentHooks.sendContent is off")

	require.NoError(t, app.Run(context.Background(), []string{"t", "config", "enable", "agentHooks", "sendContent"}))
	cfg, err := configService.ReadConfigFile(t.Context(), model.WithSkipCache())
	require.NoError(t, err)
	assert.True(t, cfg.AgentHooksSendContent())
}

func TestConfigDisableAgentHooksSendContent_TOML(t *testing.T) {
	yamlPath := setupConfigSetTest(t, "token: abc\n")
	dir := filepath.Dir(yamlPath)
	require.NoError(t, os.Remove(yamlPath))
	tomlPath := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(tomlPath, []byte("Token = \"abc\"\n"), 0600))
	app := &cli.Command{Name: "t", Commands: []*cli.Command{ConfigCommand}}

	captureColor(t)
	require.NoError(t, app.Run(context.Background(), []string{"t", "config", "disable", "agentHooks.sendContent"}))
	cfg, err := configService.ReadConfigFile(t.Context(), model.WithSkipCache())
	require.NoError(t, err)
	assert.False(t, cfg.AgentHooksSendContent())
}
