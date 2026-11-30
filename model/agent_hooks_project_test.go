package model

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/malamtime/cli/agenthook"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectHooksRoot(t *testing.T) {
	t.Run("the folder that holds .git", func(t *testing.T) {
		repo := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0755))
		sub := filepath.Join(repo, "a", "b")
		require.NoError(t, os.MkdirAll(sub, 0755))

		root, err := ProjectHooksRoot(sub)
		require.NoError(t, err)
		assert.Equal(t, repo, root)

		root, err = ProjectHooksRoot(repo)
		require.NoError(t, err)
		assert.Equal(t, repo, root)
	})

	t.Run("a worktree's .git file", func(t *testing.T) {
		worktree := t.TempDir()
		writeFile(t, filepath.Join(worktree, ".git"), "gitdir: /elsewhere/.git/worktrees/x\n", 0644)
		sub := filepath.Join(worktree, "pkg")
		require.NoError(t, os.Mkdir(sub, 0755))

		root, err := ProjectHooksRoot(sub)
		require.NoError(t, err)
		assert.Equal(t, worktree, root)
	})

	t.Run("outside a repository, the folder itself", func(t *testing.T) {
		dir := t.TempDir()
		root, err := ProjectHooksRoot(dir)
		require.NoError(t, err)
		assert.Equal(t, dir, root)
	})

	t.Run("a relative folder comes back absolute", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		root, err := ProjectHooksRoot(".")
		require.NoError(t, err)
		assert.True(t, filepath.IsAbs(root), root)
	})

	t.Run("the home folder is no project", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		sub := filepath.Join(home, "notes")
		require.NoError(t, os.Mkdir(sub, 0755))

		_, err := ProjectHooksRoot(home)
		assert.ErrorIs(t, err, ErrHomeIsNotAProject, "its .cursor/hooks.json is Cursor's user-level file")

		root, err := ProjectHooksRoot(sub)
		require.NoError(t, err)
		assert.Equal(t, sub, root, "a folder in it, outside a repository, is one")

		require.NoError(t, os.Mkdir(filepath.Join(home, ".git"), 0755)) // dotfiles kept in git
		root, err = ProjectHooksRoot(sub)
		require.NoError(t, err)
		assert.Equal(t, sub, root, "a dotfiles repository in home doesn't swallow the folders in it")
		_, err = ProjectHooksRoot(home)
		assert.ErrorIs(t, err, ErrHomeIsNotAProject)

		repo := filepath.Join(home, "code", "app")
		require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0755))
		require.NoError(t, os.Mkdir(filepath.Join(repo, "web"), 0755))
		root, err = ProjectHooksRoot(filepath.Join(repo, "web"))
		require.NoError(t, err)
		assert.Equal(t, repo, root, "a repository under home is found as before")
	})
}

func TestProjectHookCommand(t *testing.T) {
	assert.Equal(t,
		`PATH=${PATH:+$PATH:}$HOME/.shelltime/bin:/opt/homebrew/bin:/usr/local/bin; command -v shelltime >/dev/null 2>&1 && command -v shelltime-daemon >/dev/null 2>&1 && out=$(shelltime hook-ingest --agent cursor --event beforeSubmitPrompt --project) && printf '%s\n' "$out" || echo '{"continue":true}'`,
		CursorProjectHookCommand("beforeSubmitPrompt"))
	assert.True(t, strings.HasSuffix(CursorProjectHookCommand("stop"), `--event stop --project) && printf '%s\n' "$out" || echo '{}'`))
	assert.True(t, strings.HasSuffix(AntigravityProjectHookCommand("Stop"), `--agent agy --event Stop --project) && printf '%s\n' "$out" || echo '{"decision":"allow"}'`))
	assert.True(t, strings.HasSuffix(AntigravityProjectHookCommand("PostToolUse"), `--event PostToolUse --project) && printf '%s\n' "$out" || echo '{}'`))

	// The global file's are the same without --project
	assert.Equal(t, strings.Replace(CursorProjectHookCommand("beforeSubmitPrompt"), " --project)", ")", 1), CursorGlobalHookCommand("beforeSubmitPrompt"))
	assert.True(t, strings.HasSuffix(AntigravityGlobalHookCommand("Stop"), `--agent agy --event Stop) && printf '%s\n' "$out" || echo '{"decision":"allow"}'`))
	assert.NotContains(t, CursorGlobalHookCommand("stop"), "--project")
}

// runProjectHookCommand runs a project hook command in sh the way the agents do, with PATH and
// HOME as given and payload on stdin, and returns its stdout.
func runProjectHookCommand(t *testing.T, command, path, home, payload string) string {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", isolateSystemDirs(t, command))
	cmd.Env = []string{"PATH=" + path, "HOME=" + home}
	cmd.Stdin = strings.NewReader(payload)
	cmd.Dir = t.TempDir() // the agents disagree on the folder a hook runs in
	out, err := cmd.Output()
	require.NoError(t, err, "the hook never fails")
	return string(out)
}

// isolateSystemDirs points the command's system folders at empty ones, so a ShellTime installed
// on the machine running the tests is never found, and never reaches that machine's daemon.
func isolateSystemDirs(t *testing.T, command string) string {
	t.Helper()
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		require.Contains(t, command, dir)
		command = strings.ReplaceAll(command, dir, t.TempDir())
	}
	return command
}

// With PATH empty, the command adds no empty entry, which would make sh search the folder the
// hook runs in (the repository) and run a shelltime found there.
func TestProjectHookCommand_EmptyPATHDoesNotSearchTheWorkingFolder(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "shelltime"), "#!/bin/sh\necho planted\n", 0755)
	writeFile(t, filepath.Join(dir, "shelltime-daemon"), "#!/bin/sh\n", 0755)
	cmd := exec.Command("/bin/sh", "-c", isolateSystemDirs(t, CursorProjectHookCommand("stop")))
	cmd.Env = []string{"PATH=", "HOME=" + t.TempDir()}
	cmd.Dir = dir
	out, err := cmd.Output()
	require.NoError(t, err)
	assert.NotContains(t, string(out), "planted")
	assert.Equal(t, "{}\n", string(out), "nothing else was found either")
}

func TestProjectHookCommand_RunsHookIngestOnlyWithTheCLIAndDaemon(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	// The command needs nothing from the system (its tools are shell builtins and the fakes
	// start with #!/bin/sh), so a ShellTime installed in /usr/bin is never found either
	sysPath := t.TempDir()
	home := t.TempDir()
	fake := func(dir, name, script string) {
		writeFile(t, filepath.Join(dir, name), "#!/bin/sh\n"+script, 0755)
	}
	// A fake shelltime that shows how it was run
	cli := `echo "ran $*"; while read -r _; do :; done` + "\n"

	command := CursorProjectHookCommand("beforeSubmitPrompt")
	assert.Equal(t, "{\"continue\":true}\n", runProjectHookCommand(t, command, sysPath, home, "{}"), "nothing installed: the agent carries on")

	bin := t.TempDir()
	fake(bin, "shelltime", cli)
	assert.Equal(t, "{\"continue\":true}\n", runProjectHookCommand(t, command, bin+":"+sysPath, home, "{}"), "no daemon: nothing is recorded")

	fake(bin, "shelltime-daemon", "")
	assert.Equal(t, "ran hook-ingest --agent cursor --event beforeSubmitPrompt --project\n", runProjectHookCommand(t, command, bin+":"+sysPath, home, "{}"))

	// A shelltime from before hook-ingest: an error on stderr and a non-zero exit, so only the
	// reply reaches the agent
	old := t.TempDir()
	fake(old, "shelltime", `echo "No help topic for 'hook-ingest'" >&2; exit 3`+"\n")
	fake(old, "shelltime-daemon", "")
	assert.Equal(t, "{\"continue\":true}\n", runProjectHookCommand(t, command, old+":"+sysPath, home, "{}"))

	// Not on PATH, but where the install script puts them
	shelltimeBin := filepath.Join(home, ".shelltime", "bin")
	fake(shelltimeBin, "shelltime", cli)
	fake(shelltimeBin, "shelltime-daemon", "")
	assert.Equal(t, "ran hook-ingest --agent agy --event Stop --project\n", runProjectHookCommand(t, AntigravityProjectHookCommand("Stop"), sysPath, home, "{}"))

	// The global file's command looks in the same places
	assert.Equal(t, "ran hook-ingest --agent cursor --event stop\n", runProjectHookCommand(t, CursorGlobalHookCommand("stop"), sysPath, home, "{}"))
	assert.Equal(t, "{\"decision\":\"allow\"}\n", runProjectHookCommand(t, AntigravityGlobalHookCommand("Stop"), sysPath, t.TempDir(), "{}"), "ShellTime moved away: the agent carries on")
}

func TestCursorProjectHooks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	svc := NewCursorProjectHooksService(repo)
	path := filepath.Join(repo, ".cursor", "hooks.json")
	require.Equal(t, path, svc.Path())
	writeFile(t, path, `{"version":1,"hooks":{"afterFileEdit":[{"command":".cursor/hooks/format.sh"}]}}`, 0644)

	require.NoError(t, svc.Install())

	f := readCursorHooks(t, path)
	for _, event := range agenthook.CursorEvents {
		require.Len(t, f.Hooks[event], 1, event)
		assert.Equal(t, CursorProjectHookCommand(event), f.Hooks[event][0]["command"], event)
	}
	assert.Equal(t, ".cursor/hooks/format.sh", f.Hooks["afterFileEdit"][0]["command"], "the project's own hooks stay")
	_, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".cursor", "hooks.json"))
	assert.True(t, os.IsNotExist(err), "the user's hook file is left alone")

	status, err := svc.Status()
	require.NoError(t, err)
	assert.True(t, status.Installed)
	assert.Empty(t, status.MissingEvents)
	assert.Equal(t, []string{ProjectHookCLI}, status.Binaries)

	// Installing again changes nothing
	before := mustRead(t, path)
	require.NoError(t, svc.Install())
	assert.Equal(t, before, mustRead(t, path))

	require.NoError(t, svc.Uninstall())
	assert.JSONEq(t, `{"version":1,"hooks":{"afterFileEdit":[{"command":".cursor/hooks/format.sh"}]}}`, string(mustRead(t, path)))
}

func TestAntigravityStatus_SkipsDisabledHooks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	svc := NewAntigravityHooksService()
	writeFile(t, svc.Path(), `{"shelltime":{
		"Stop":[{"type":"command","command":"`+legacyHookCommand("/a/shelltime", "agy", "Stop")+`","enabled":false}],
		"PostToolUse":[{"matcher":"*","enabled":false,"hooks":[{"type":"command","command":"`+legacyHookCommand("/a/shelltime", "agy", "PostToolUse")+`"}]}],
		"PreInvocation":[{"type":"command","command":"`+legacyHookCommand("/a/shelltime", "agy", "PreInvocation")+`","enabled":true}]}}`, 0644)
	status, err := svc.Status()
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"PreInvocation": {"/a/shelltime"}}, status.EventBinaries, "Antigravity runs nothing marked enabled: false")
	assert.Contains(t, status.MissingEvents, "Stop")
	assert.Contains(t, status.MissingEvents, "PostToolUse")

	writeFile(t, svc.Path(), `{"shelltime":{"enabled":false,
		"Stop":[{"type":"command","command":"`+legacyHookCommand("/a/shelltime", "agy", "Stop")+`"}]}}`, 0644)
	status, err = svc.Status()
	require.NoError(t, err)
	assert.False(t, status.Installed, "a disabled group runs none of its hooks")
	assert.True(t, status.Present, "but Uninstall still removes it")

	writeFile(t, svc.Path(), `{"other":{}}`, 0644)
	status, err = svc.Status()
	require.NoError(t, err)
	assert.False(t, status.Present)
}

func TestCursorStatus_PresentCountsRetiredEvents(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	svc := NewCursorHooksService()
	writeFile(t, svc.Path(), `{"version":1,"hooks":{
		"retiredEvent":[{"command":"`+legacyHookCommand("/a/shelltime", "cursor", "retiredEvent")+`"},{"command":"say hi"}],
		"stop":[{"command":"say done"}]}}`, 0644)
	status, err := svc.Status()
	require.NoError(t, err)
	assert.False(t, status.Installed, "no managed event records")
	assert.True(t, status.Present, "Uninstall removes the command under the retired event")

	require.NoError(t, svc.Uninstall())
	status, err = svc.Status()
	require.NoError(t, err)
	assert.False(t, status.Present)
	assert.JSONEq(t, `{"version":1,"hooks":{"retiredEvent":[{"command":"say hi"}],"stop":[{"command":"say done"}]}}`, string(mustRead(t, svc.Path())))
}

func TestProjectHookSearchDirs(t *testing.T) {
	assert.Equal(t, []string{"/home/me/.shelltime/bin", "/opt/homebrew/bin", "/usr/local/bin"}, ProjectHookSearchDirs("/home/me"))
}

func TestStatus_EventBinaries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cursor := NewCursorHooksService()
	writeFile(t, cursor.Path(), `{"version":1,"hooks":{
		"beforeSubmitPrompt":[{"command":"`+legacyHookCommand("/a/shelltime", "cursor", "beforeSubmitPrompt")+`"}],
		"stop":[{"command":"`+legacyHookCommand("/b/shelltime", "cursor", "stop")+`"},{"command":"say done"}]}}`, 0644)
	status, err := cursor.Status()
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"beforeSubmitPrompt": {"/a/shelltime"}, "stop": {"/b/shelltime"}}, status.EventBinaries)
	assert.Equal(t, []string{"/a/shelltime", "/b/shelltime"}, status.Binaries)

	agy := NewAntigravityHooksService()
	writeFile(t, agy.Path(), `{"shelltime":{"Stop":[{"type":"command","command":"`+legacyHookCommand("/c/shelltime", "agy", "Stop")+`","timeout":15}]}}`, 0644)
	status, err = agy.Status()
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"Stop": {"/c/shelltime"}}, status.EventBinaries)
}

func TestGlobalCursorHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cursor := NewCursorHooksService()
	assert.Equal(t, filepath.Join(home, ".cursor", "hooks.json"), cursor.Path())

	// What an older version left there is replaced in place, next to the user's own hook
	writeFile(t, cursor.Path(), `{"version":1,"hooks":{"stop":[{"command":"say done"},{"command":"`+legacyHookCommand("/usr/local/bin/shelltime", "cursor", "stop")+`","timeout":5}]}}`, 0644)
	status, err := cursor.Status()
	require.NoError(t, err)
	assert.True(t, status.Installed)
	assert.Empty(t, status.GlobalEvents, "an older version's command names its binary by path")
	assert.Equal(t, []string{"/usr/local/bin/shelltime"}, status.Binaries)

	require.NoError(t, cursor.Install())
	status, err = cursor.Status()
	require.NoError(t, err)
	assert.Empty(t, status.MissingEvents)
	assert.Equal(t, agenthook.CursorEvents, status.GlobalEvents)
	assert.Equal(t, []string{ProjectHookCLI}, status.Binaries)
	stop := readCursorHooks(t, cursor.Path()).Hooks["stop"]
	require.Len(t, stop, 2)
	assert.Equal(t, "say done", stop[0]["command"])
	assert.Equal(t, CursorGlobalHookCommand("stop"), stop[1]["command"])
	assert.EqualValues(t, 5, stop[1]["timeout"], "the entry's other keys stay")

	data := mustRead(t, cursor.Path())
	require.NoError(t, cursor.Install())
	assert.Equal(t, string(data), string(mustRead(t, cursor.Path())), "installing again changes nothing")

	require.NoError(t, cursor.Uninstall())
	assert.JSONEq(t, `{"version":1,"hooks":{"stop":[{"command":"say done"}]}}`, string(mustRead(t, cursor.Path())))
}

func TestGlobalAntigravityHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	agy := NewAntigravityHooksService()
	assert.Equal(t, filepath.Join(home, ".gemini", "config", "hooks.json"), agy.Path())

	require.NoError(t, agy.Install())
	status, err := agy.Status()
	require.NoError(t, err)
	assert.Empty(t, status.MissingEvents)
	assert.Equal(t, agenthook.AntigravityEvents, status.GlobalEvents)
	var root map[string]map[string][]map[string]any
	require.NoError(t, json.Unmarshal(mustRead(t, agy.Path()), &root))
	assert.Equal(t, []string{AntigravityGlobalHookGroup}, slices.Collect(maps.Keys(root)))
	assert.Equal(t, AntigravityGlobalHookCommand("Stop"), root[AntigravityGlobalHookGroup]["Stop"][0]["command"])

	// The group an older version wrote is replaced where it was
	writeFile(t, agy.Path(), `{"a":{},"shelltime":{"Stop":[{"type":"command","command":"`+legacyHookCommand("/usr/local/bin/shelltime", "agy", "Stop")+`","timeout":15}]},"z":{}}`, 0644)
	status, err = agy.Status()
	require.NoError(t, err)
	assert.True(t, status.Installed, "the older version's group is read")
	assert.Equal(t, []string{"/usr/local/bin/shelltime"}, status.Binaries)
	require.NoError(t, agy.Install())
	data := string(mustRead(t, agy.Path()))
	assert.Regexp(t, `(?s)^\{\s*"a".*"shelltime-global".*"z"`, data)
	assert.NotContains(t, data, `"shelltime":`)

	// Both groups are ShellTime's: Status reads them and Uninstall removes them
	writeFile(t, agy.Path(), `{"shelltime":{"enabled":false},"shelltime-global":{"enabled":false},"mine":{}}`, 0644)
	status, err = agy.Status()
	require.NoError(t, err)
	assert.True(t, status.Present)
	assert.False(t, status.Installed, "disabled groups run nothing")
	require.NoError(t, agy.Uninstall())
	assert.JSONEq(t, `{"mine":{}}`, string(mustRead(t, agy.Path())))

	// A project's file has only its own group
	repo := t.TempDir()
	project := NewAntigravityProjectHooksService(repo)
	globalGroup, err := json.Marshal(map[string]any{AntigravityGlobalHookGroup: map[string]any{
		"Stop": []any{map[string]any{"type": "command", "command": AntigravityGlobalHookCommand("Stop")}},
	}})
	require.NoError(t, err)
	writeFile(t, project.Path(), string(globalGroup), 0644)
	status, err = project.Status()
	require.NoError(t, err)
	assert.False(t, status.Present)
}

func TestIsGlobalHookCommand(t *testing.T) {
	assert.True(t, isGlobalHookCommand(CursorGlobalHookCommand("stop")))
	assert.True(t, isGlobalHookCommand(AntigravityGlobalHookCommand("Stop")))
	assert.False(t, isGlobalHookCommand(CursorProjectHookCommand("stop")), "a project's command leaves events to the global hooks")
	assert.False(t, isGlobalHookCommand(legacyHookCommand("/usr/local/bin/shelltime", "cursor", "stop")), "an older version's names its binary by path")
	assert.False(t, isGlobalHookCommand("shelltime hook-ingest --agent cursor --event stop"), "without the search, it may not find what a project's command finds")
	assert.False(t, isGlobalHookCommand("say done"))

	// Only hook-ingest's own arguments say whether it is a project's
	assert.True(t, isGlobalHookCommand(CursorGlobalHookCommand("stop")+"; echo ' --project'"), "the flag outside the invocation")
	assert.False(t, isGlobalHookCommand(strings.Replace(CursorGlobalHookCommand("stop"), "--event stop)", "--event stop --project=true)", 1)))
}

func TestHookIngestArgs(t *testing.T) {
	assert.Equal(t, []string{"--agent", "cursor", "--event", "stop", "--project"}, hookIngestArgs(CursorProjectHookCommand("stop")))
	assert.Equal(t, []string{"--agent", "agy", "--event", "Stop"}, hookIngestArgs(AntigravityGlobalHookCommand("Stop")))
	assert.Equal(t, []string{"--agent", "cursor", "--event", "stop"}, hookIngestArgs(legacyHookCommand("/usr/local/bin/shelltime", "cursor", "stop")))
	assert.Nil(t, hookIngestArgs("say done"))
}

func TestAntigravityProjectHooks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	svc := NewAntigravityProjectHooksService(repo)
	path := filepath.Join(repo, ".agents", "hooks.json")
	require.Equal(t, path, svc.Path())

	require.NoError(t, svc.Install())
	assertAntigravityGroup(t, path)

	status, err := svc.Status()
	require.NoError(t, err)
	assert.True(t, status.Installed)
	assert.Equal(t, []string{ProjectHookCLI}, status.Binaries)

	require.NoError(t, svc.Uninstall())
	assert.JSONEq(t, `{}`, string(mustRead(t, path)))
}
