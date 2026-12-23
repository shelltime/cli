package commands

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace/noop"
)

// initTest is a computer with zsh and Claude Code, whose daemon answers, and a server.
type initTest struct {
	home string
	// answer is the server's reply to every request, status its code
	answer   string
	status   int
	daemonUp bool
}

func setupInitTest(t *testing.T) *initTest {
	otel.SetTracerProvider(noop.NewTracerProvider())
	it := &initTest{home: t.TempDir(), status: http.StatusOK, daemonUp: true}
	t.Setenv("HOME", it.home)
	t.Chdir(it.home) // this repository has project hooks
	t.Setenv("GROK_HOME", filepath.Join(it.home, ".grok"))
	t.Setenv("SHELL", "/bin/zsh")

	origSkip := SKIP_LOGGER_SETTINGS
	SKIP_LOGGER_SETTINGS = true
	origLook, origInstall, origWait, origConfig := initLookPath, initInstallDaemon, initDaemonWait, configService
	t.Cleanup(func() {
		SKIP_LOGGER_SETTINGS = origSkip
		initLookPath, initInstallDaemon, initDaemonWait, configService = origLook, origInstall, origWait, origConfig
	})
	it.install("claude")
	initDaemonWait = 0
	initInstallDaemon = func(context.Context, *cli.Command) error { return nil }

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(it.status)
		_, _ = w.Write([]byte(it.answer))
	}))
	t.Cleanup(server.Close)

	// Short, since a socket's path is limited to about 100 bytes
	dir, err := os.MkdirTemp("", "st-init")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "d.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			// The question first: closing before it arrives fails the client's write
			var question json.RawMessage
			_ = json.NewDecoder(conn).Decode(&question)
			if it.daemonUp {
				_ = json.NewEncoder(conn).Encode(daemon.StatusResponse{Version: "v0.1.105"})
			}
			_ = conn.Close()
		}
	}()

	base := filepath.Join(it.home, model.COMMAND_BASE_STORAGE_FOLDER)
	require.NoError(t, os.MkdirAll(filepath.Join(base, "bin"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "config.yaml"), []byte(
		"apiEndpoint: "+server.URL+"\nwebEndpoint: https://shelltime.xyz\nsocketPath: "+socket+"\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(it.home, ".zshrc"), []byte("# mine\n"), 0644))
	return it
}

// install puts the agents on PATH, replacing the ones that were.
func (it *initTest) install(names ...string) {
	initLookPath = func(name string) (string, error) {
		if slices.Contains(names, name) {
			return "/usr/local/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
}

// run runs `shelltime init` as a new process would, and returns what it printed.
func (it *initTest) run(t *testing.T, args ...string) (string, error) {
	configService = model.NewConfigService(filepath.Join(it.home, model.COMMAND_BASE_STORAGE_FOLDER))
	// The real stdout, since a quiet step that ends resets the color package's output to it
	stdout, err := os.CreateTemp(it.home, "stdout")
	require.NoError(t, err)
	defer stdout.Close()
	orig := os.Stdout
	os.Stdout = stdout
	color.ResetOutput()
	defer func() {
		os.Stdout = orig
		color.ResetOutput()
	}()

	app := &cli.Command{Name: "t", Commands: []*cli.Command{InitCommand}}
	runErr := app.Run(context.Background(), append([]string{"t", "init"}, args...))
	printed, err := os.ReadFile(stdout.Name())
	require.NoError(t, err)
	return stripANSI(string(printed)), runErr
}

func (it *initTest) token(t *testing.T) string {
	cfg, err := model.NewConfigService(filepath.Join(it.home, model.COMMAND_BASE_STORAGE_FOLDER)).ReadConfigFile(context.Background())
	require.NoError(t, err)
	return cfg.Token
}

func setupAnswer(login, lastCommandAt string) string {
	if lastCommandAt != "null" {
		lastCommandAt = `"` + lastCommandAt + `"`
	}
	return `{"data":{"fetchUser":{"login":"` + login + `","setup":{"lastCommandAt":` + lastCommandAt + `}}}}`
}

func TestInit_FirstRunThenAgain(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")

	out, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)
	assert.Equal(t, `✓ Signed in as ada
✓ Daemon running
✓ zsh and Claude Code connected
    Restart Claude Code if it's open.
    Coding agents send prompts, responses and tool details to your account. To send less:
    https://github.com/shelltime/cli/blob/main/docs/AI_AGENTS.md#privacy

One step left:
  Open a new terminal window and run any command.

See it arrive: https://shelltime.xyz/start`, out)
	assert.Equal(t, "st_v1_first", it.token(t))

	// Again while nothing has arrived: no new sign-in, and the way to find out why
	out, err = it.run(t)
	require.NoError(t, err)
	assert.Contains(t, out, "✓ Signed in as ada\n✓ Daemon running\n✓ zsh and Claude Code connected\n")
	assert.NotContains(t, out, "to continue", "the saved sign-in works")
	assert.NotContains(t, out, privacyDocsURL, "said by the run that connected them")
	assert.True(t, strings.HasSuffix(out, "See it arrive: https://shelltime.xyz/start\nStill nothing there? Run `shelltime doctor --fix`."), out)
	assert.Equal(t, "st_v1_first", it.token(t))

	// Once commands arrive: what works, what isn't connected, and the dashboard
	it.install("claude", "codex", "agy")
	it.answer = setupAnswer("ada", time.Now().Add(-2*time.Minute-time.Second).UTC().Format(time.RFC3339))
	out, err = it.run(t)
	require.NoError(t, err)
	assert.Equal(t, `✓ Signed in as ada
✓ Daemon running
✓ zsh, Claude Code and Codex connected
○ Antigravity found, not connected
    shelltime agy install --global

Last command from your account: 2 minutes ago
Your dashboard: https://shelltime.xyz`, out)
}

// The account has commands from another computer: they say nothing about this one.
func TestInit_AnotherComputer(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", time.Now().UTC().Format(time.RFC3339))

	out, err := it.run(t, "--token", "st_v1_second")
	require.NoError(t, err)
	assert.Contains(t, out, "One step left:")
	assert.Contains(t, out, "See it arrive: https://shelltime.xyz/users/ada/commands")
	assert.NotContains(t, out, "Last command from your account")
}

// Without an answer the saved sign-in stays: a new one would need the server too.
func TestInit_ServerDoesNotAnswer(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")
	_, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)
	// A 403 is a firewall or a proxy in front of the server, not its word on the token
	for _, status := range []int{http.StatusBadGateway, http.StatusForbidden} {
		it.status, it.answer = status, http.StatusText(status)

		out, err := it.run(t)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(out, "○ ShellTime can't be reached now. Your saved sign-in is kept\n    shelltime doctor\n✓ Daemon running\n"), out)
		assert.True(t, strings.HasSuffix(out, "See it arrive: https://shelltime.xyz/start"), out)
		assert.Equal(t, "st_v1_first", it.token(t))
	}
}

func TestInit_TokenRejected(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")
	_, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)
	it.status, it.answer = http.StatusUnauthorized, `{"code":401,"error":"token expired"}`

	out, err := it.run(t, "--token", "st_v1_revoked")
	assert.ErrorIs(t, err, errTokenRejected)
	assert.Equal(t, 1, ExitCode(err))
	assert.Empty(t, out, "main prints the error; nothing was set up")
	assert.Equal(t, "st_v1_first", it.token(t), "a wrong token never replaces a sign-in")

	// The agent proxy of a cloud environment may not be up yet when init runs
	out, err = it.run(t, "--token", model.ProxyInjectedToken)
	require.NoError(t, err)
	assert.Contains(t, out, "○ Token saved, but ShellTime hasn't confirmed it yet\n    shelltime doctor\n")
	assert.Equal(t, model.ProxyInjectedToken, it.token(t))
}

// A --token is only as good as the server's word, so without an answer init doesn't call it signed in.
func TestInit_TokenUnconfirmed(t *testing.T) {
	it := setupInitTest(t)
	it.status, it.answer = http.StatusBadGateway, "bad gateway"

	out, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "○ Token saved, but ShellTime hasn't confirmed it yet\n    shelltime doctor\n✓ Daemon running\n"), out)
	assert.NotContains(t, out, "Signed in")
	assert.Equal(t, "st_v1_first", it.token(t))

	// An answer that names no account confirms nothing either
	it.status, it.answer = http.StatusOK, setupAnswer("", "null")
	out, err = it.run(t, "--token", "st_v1_second")
	require.NoError(t, err)
	assert.Contains(t, out, "○ Token saved, but ShellTime hasn't confirmed it yet\n    shelltime doctor\n")
	assert.NotContains(t, out, "Signed in")

	// Nor does it refuse the saved one, so running init again keeps it and asks for no new sign-in
	out, err = it.run(t)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "○ Your saved sign-in is kept, but ShellTime hasn't confirmed it yet\n    shelltime doctor\n✓ Daemon running\n"), out)
	assert.Equal(t, "st_v1_second", it.token(t))
}

// A sign-in with a code gets its token from the server, so without an answer it is a sign-in all the
// same, but not once the server refuses the token.
func TestInit_EmailSignInConfirmed(t *testing.T) {
	for status, first := range map[int]string{
		http.StatusBadGateway:   "✓ Signed in\n",
		http.StatusUnauthorized: "○ Token saved, but ShellTime hasn't confirmed it yet\n    shelltime doctor\n",
	} {
		it := setupInitTest(t)
		useFakeAppApproval(t, &fakeAppApproval{ticket: testTicket, steps: []pollStep{approvedWith("st_v1_code")}})
		it.status, it.answer = status, `{"code":0,"error":"no"}`

		out, err := it.run(t, "--email", "ada@example.com")
		require.NoError(t, err)
		assert.Contains(t, out, first)
		assert.Equal(t, status == http.StatusBadGateway, strings.Contains(out, "✓ Signed in"), out)
		assert.Equal(t, "st_v1_code", it.token(t))
	}
}

// --verbose adds the steps' details; whether the daemon runs is still said once, by its answer.
func TestInit_VerboseDaemon(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")

	out, err := it.run(t, "--token", "st_v1_first", "--verbose")
	require.NoError(t, err)
	assert.Contains(t, out, "✅ Installed the zsh hook in ~/.zshrc\n")
	assert.Equal(t, 1, strings.Count(out, "✓ Daemon running"), out)

	it.daemonUp = false
	out, err = it.run(t, "--verbose")
	require.NoError(t, err)
	assert.Contains(t, out, "○ Daemon installed, but it isn't answering yet\n    shelltime doctor --fix\n")
	assert.NotContains(t, out, "Daemon installed and started")
	assert.NotContains(t, out, "✓ Daemon running")
}

// The hooks of the repository init runs in record that one alone: said so, with what connects the rest.
func TestInit_ProjectHooks(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")
	it.install("agy")
	repo := filepath.Join(it.home, "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "cmd"), 0755))
	require.NoError(t, antigravityHooks.project(repo).Install())

	t.Chdir(filepath.Join(repo, "cmd"))
	out, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)
	assert.Contains(t, out, "○ Antigravity connected in this repository only. For every folder:\n    shelltime agy install --global\n")
	assert.NotContains(t, out, "not connected")

	t.Chdir(it.home)
	out, err = it.run(t)
	require.NoError(t, err)
	assert.Contains(t, out, "○ Antigravity found, not connected\n    shelltime agy install --global\n")

	require.NoError(t, antigravityHooks.global().Install())
	t.Chdir(repo)
	out, err = it.run(t)
	require.NoError(t, err)
	assert.Contains(t, out, "Antigravity connected\n")
	assert.NotContains(t, out, "this repository only")
}

// A computer whose only config is config.local.yaml, which names another server: that one is asked.
func TestInit_FirstRunWithLocalConfig(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")
	base := filepath.Join(it.home, model.COMMAND_BASE_STORAGE_FOLDER)
	require.NoError(t, os.Rename(filepath.Join(base, "config.yaml"), filepath.Join(base, "config.local.yaml")))

	out, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ Signed in as ada\n✓ Daemon running\n")
	assert.Equal(t, "st_v1_first", it.token(t))

	require.NoError(t, os.Remove(filepath.Join(base, "config.yaml")))
	it.status = http.StatusUnauthorized
	_, err = it.run(t, "--token", "st_v1_revoked")
	assert.ErrorIs(t, err, errTokenRejected)
	assert.NoFileExists(t, filepath.Join(base, "config.yaml"), "a refused token isn't kept")
	assert.FileExists(t, filepath.Join(base, "config.local.yaml"))
}

// A config that can't be read stays as it is, whatever the server says about the token.
func TestInit_TokenRejectedUnreadableConfig(t *testing.T) {
	// Not the test's server: init reads its address from the config
	fetchInitSetup = func(context.Context, model.ShellTimeConfig) (model.SetupStatus, error) {
		return model.SetupStatus{}, &model.HTTPStatusError{StatusCode: http.StatusUnauthorized}
	}
	t.Cleanup(func() { fetchInitSetup = model.FetchSetupStatus })
	for _, name := range []string{"config.yaml", "config.toml"} {
		it := setupInitTest(t)
		base := filepath.Join(it.home, model.COMMAND_BASE_STORAGE_FOLDER)
		require.NoError(t, os.Remove(filepath.Join(base, "config.yaml")))
		broken := []byte("token: [st_v1_first")
		require.NoError(t, os.WriteFile(filepath.Join(base, name), broken, 0o600))

		_, err := it.run(t, "--token", "st_v1_revoked")
		require.Error(t, err)
		kept, readErr := os.ReadFile(filepath.Join(base, name))
		require.NoError(t, readErr)
		assert.Equal(t, broken, kept)
		if name != "config.yaml" {
			assert.NoFileExists(t, filepath.Join(base, "config.yaml"), "it would hide "+name)
		}
	}
}

// An AI cloud environment has no shell hook: running init again still knows it was set up.
func TestInit_CloudOnlyAgain(t *testing.T) {
	it := setupInitTest(t)
	t.Setenv("SHELLTIME_CLOUD", "true")
	it.answer = setupAnswer("ada", time.Now().UTC().Format(time.RFC3339))

	out, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ Claude Code connected\n    Restart Claude Code if it's open.\n")
	assert.True(t, strings.HasSuffix(out, "One step left:\n  Send a prompt to Claude Code.\n\nSee it arrive: https://shelltime.xyz/users/ada/coding-agent"), out)

	out, err = it.run(t)
	require.NoError(t, err)
	assert.Contains(t, out, "✓ Claude Code connected\n")
	assert.True(t, strings.HasSuffix(out, "\n\nYour dashboard: https://shelltime.xyz"), out)
}

// A server that can't say more than the login: the ending claims nothing about commands.
func TestInit_OlderServer(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")
	_, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)

	fetchInitSetup = func(context.Context, model.ShellTimeConfig) (model.SetupStatus, error) {
		return model.SetupStatus{Login: "ada"}, nil
	}
	t.Cleanup(func() { fetchInitSetup = model.FetchSetupStatus })
	out, err := it.run(t)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(out, "See it arrive: https://shelltime.xyz/start"), out)
}

func TestInit_DaemonSilentOrFailed(t *testing.T) {
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")
	it.daemonUp = false

	out, err := it.run(t, "--token", "st_v1_first")
	require.NoError(t, err)
	assert.Contains(t, out, "○ Daemon installed, but it isn't answering yet\n    shelltime doctor --fix\n")
	assert.NotContains(t, out, "Daemon running")

	initInstallDaemon = func(context.Context, *cli.Command) error { return errors.New("no systemd") }
	out, err = it.run(t)
	assert.ErrorIs(t, err, ErrInitIncomplete)
	assert.Contains(t, out, "✗ Failed to install the daemon: no systemd\n✓ zsh and Claude Code connected\n")
	assert.Contains(t, out, "ShellTime is set up, except for the daemon.")
}

func TestHookAgentsFound(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GROK_HOME", filepath.Join(home, ".grok"))
	t.Chdir(home) // this repository has project hooks
	found := func(names ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			if slices.Contains(names, name) {
				return "/usr/local/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		}
	}

	assert.Empty(t, hookAgentsFound(found()))
	assert.Equal(t, []hookAgent{
		{name: "Grok Build", command: "shelltime grok install --global"},
		{name: "Antigravity", command: "shelltime agy install --global"},
	}, hookAgentsFound(found("cursor", "agy")))
	// The terminal UI is connected already, under the agent's name
	assert.Equal(t, "Grok Build's Agents Window", hookAgentsFound(found("cursor", "grok"))[0].name)

	require.NoError(t, antigravityHooks.global().Install())
	agents := hookAgentsFound(found("agy"))
	require.Len(t, agents, 1)
	assert.True(t, agents[0].connected)
	setup := newInitSetup(nil, nil, agents)
	assert.Equal(t, []string{"Antigravity"}, setup.agents)
	assert.Empty(t, setup.missing)
	assert.Empty(t, setup.changed)

	orig := agentHooksGOOS
	agentHooksGOOS = "windows"
	t.Cleanup(func() { agentHooksGOOS = orig })
	assert.Empty(t, hookAgentsFound(found("cursor", "agy")), "Windows can't install them")
}

func TestPrintNextStep(t *testing.T) {
	now := time.Now()
	account := initAccount{config: model.ShellTimeConfig{WebEndpoint: "https://shelltime.xyz/"}, login: "ada", kept: true, asked: true}
	print := func(account initAccount, setup initSetup) string {
		out := captureColor(t)
		printNextStep(account, setup, now)
		return stripANSI(out.String())
	}

	// Without a shell hook (an AI cloud environment) the first thing to arrive is a prompt
	assert.Equal(t, "One step left:\n  Send a prompt to Claude Code or Codex.\n\nSee it arrive: https://shelltime.xyz/start",
		print(account, initSetup{agents: []string{"Claude Code", "Codex"}}))
	assert.Equal(t, "One step left:\n  Send a prompt to Codex.\n\nSee it arrive: https://shelltime.xyz/start\nStill nothing there? Run `shelltime doctor --fix`.",
		print(account, initSetup{agents: []string{"Codex"}, ready: true}))
	// Nothing is connected, so nothing will arrive
	assert.Equal(t, "How to connect this computer: https://shelltime.xyz/start", print(account, initSetup{}))

	last := now.Add(-3 * 24 * time.Hour)
	account.lastCommandAt = &last
	assert.Equal(t, "Last command from your account: 3 days ago\nYour dashboard: https://shelltime.xyz\nExpected newer ones? Run `shelltime doctor --fix`.",
		print(account, initSetup{shells: []string{"zsh"}, ready: true}))
	// Without a shell hook those commands came from another computer
	assert.Equal(t, "Your dashboard: https://shelltime.xyz", print(account, initSetup{agents: []string{"Claude Code"}, ready: true}))
}

func TestNewInitSetup_Ready(t *testing.T) {
	hook := func(shell string, status model.HookInstallStatus) model.HookInstallResult {
		return model.HookInstallResult{Shell: shell, Status: status}
	}
	assert.True(t, newInitSetup([]model.HookInstallResult{hook("zsh", model.HookAlreadyInstalled), hook("fish", model.HookSkipped)}, nil, nil).ready)
	assert.False(t, newInitSetup([]model.HookInstallResult{hook("zsh", model.HookAlreadyInstalled), hook("bash", model.HookInstalled)}, nil, nil).ready)
	assert.False(t, newInitSetup([]model.HookInstallResult{hook("zsh", model.HookSkipped)}, nil, nil).ready)
	assert.False(t, newInitSetup(nil, nil, nil).ready)

	// Without a shell hook (an AI cloud environment) the agents tell
	agents := func(changed bool) []agentSetupStep {
		return []agentSetupStep{{name: "Claude Code"}, {name: "Codex", changed: changed}}
	}
	assert.True(t, newInitSetup(nil, agents(false), nil).ready)
	assert.False(t, newInitSetup(nil, agents(true), nil).ready)
	assert.False(t, newInitSetup([]model.HookInstallResult{hook("zsh", model.HookFailed)}, agents(false), nil).ready)
	assert.True(t, newInitSetup([]model.HookInstallResult{hook("zsh", model.HookAlreadyInstalled)}, agents(true), nil).ready)
}

func TestPrintConnected_Restart(t *testing.T) {
	step := func(name string, changed, absent bool) agentSetupStep {
		return agentSetupStep{name: name, changed: changed, absent: absent}
	}
	printed := func(verbose bool, agents ...agentSetupStep) string {
		out := captureColor(t)
		printConnected(verbose, newInitSetup(nil, agents, nil))
		return stripANSI(out.String())
	}
	sent := "Coding agents send prompts, responses and tool details to your account. To send less:"
	assert.Equal(t, "✓ Claude Code and Codex connected\n    Restart Claude Code and Codex if they're open.\n    "+sent+"\n    "+privacyDocsURL,
		printed(false, step("Claude Code", true, false), step("Codex", true, false)))
	assert.Equal(t, "✓ Claude Code connected\n    "+sent+"\n    "+privacyDocsURL,
		printed(false, step("Claude Code", false, false), step("Codex", true, true)), "Codex will, once it is here")
	assert.Equal(t, "✓ Claude Code connected", printed(false, step("Claude Code", false, false)))
	assert.Equal(t, "Restart Codex if it's open.\n"+sent+"\n"+privacyDocsURL, printed(true, step("Codex", true, false)), "its installer has printed the rest")
}

func TestAgoText(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second:     "just now",
		30 * time.Second: "just now",
		time.Minute:      "1 minute ago",
		59 * time.Minute: "59 minutes ago",
		time.Hour:        "1 hour ago",
		23 * time.Hour:   "23 hours ago",
		49 * time.Hour:   "2 days ago",
	} {
		assert.Equal(t, want, agoText(d))
	}
}
