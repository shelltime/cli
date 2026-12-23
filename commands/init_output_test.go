package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace/noop"
)

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// stripANSI drops color codes and the surrounding whitespace.
func stripANSI(s string) string {
	return strings.TrimSpace(ansiEscape.ReplaceAllString(s, ""))
}

// captureColor sends everything printed through gookit/color to the returned buffer.
func captureColor(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	color.SetOutput(&buf)
	t.Cleanup(color.ResetOutput)
	return &buf
}

// --- hooks install --------------------------------------------------------------

// A machine with only bash gets the bash hook and no word about zsh or fish failing.
func TestCommandHooksInstall_OnlyBash(t *testing.T) {
	otel.SetTracerProvider(noop.NewTracerProvider())
	SKIP_LOGGER_SETTINGS = true
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	base := filepath.Join(home, model.COMMAND_BASE_STORAGE_FOLDER)
	require.NoError(t, os.MkdirAll(filepath.Join(base, "bin"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(base, "hooks"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "hooks", "bash-preexec.sh"), []byte("# stub\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# mine\n"), 0644))

	out := captureColor(t)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{HooksInstallCommand}}
	require.NoError(t, app.Run(context.Background(), []string{"t", "install"}))

	text := out.String()
	assert.Contains(t, text, "Installed the bash hook in ~/.bashrc")
	assert.Contains(t, text, "Skipped zsh and fish: no config file, and not your login shell.")
	assert.NotContains(t, text, "Failed")
	assert.NotContains(t, text, "❌")
	assert.NoFileExists(t, filepath.Join(home, ".zshrc"))
	assert.NoDirExists(t, filepath.Join(home, ".config", "fish"))
}

func TestPrintHookResults(t *testing.T) {
	t.Setenv("HOME", "/home/u")

	t.Run("one line per shell", func(t *testing.T) {
		out := captureColor(t)
		printHookResults([]model.HookInstallResult{
			{Shell: "zsh", ConfigPath: "/home/u/.zshrc", Status: model.HookAlreadyInstalled},
			{Shell: "fish", ConfigPath: "/home/u/.config/fish/config.fish", Status: model.HookFailed, Err: errors.New("disk full")},
			{Shell: "bash", ConfigPath: "/home/u/.bashrc", Status: model.HookSkipped},
		})
		text := out.String()
		assert.Contains(t, text, "The zsh hook is already installed in ~/.zshrc")
		assert.Contains(t, text, "Failed to install the fish hook: disk full")
		assert.Contains(t, text, "Skipped bash: no config file, and not your login shell.")
	})

	t.Run("no shell found", func(t *testing.T) {
		out := captureColor(t)
		printHookResults([]model.HookInstallResult{
			{Shell: "zsh", ConfigPath: "/home/u/.zshrc", Status: model.HookSkipped},
			{Shell: "bash", ConfigPath: "/home/u/.bashrc", Status: model.HookSkipped},
		})
		text := out.String()
		assert.Contains(t, text, "No shell hook installed: none of ~/.zshrc, ~/.bashrc exists")
		assert.Contains(t, text, "shelltime hooks install")
		assert.NotContains(t, text, "Skipped")
	})
}

func TestPrintHookProblems(t *testing.T) {
	t.Setenv("HOME", "/home/u")

	t.Run("nothing to say when the hooks are in", func(t *testing.T) {
		out := captureColor(t)
		printHookProblems([]model.HookInstallResult{
			{Shell: "zsh", ConfigPath: "/home/u/.zshrc", Status: model.HookInstalled},
			{Shell: "fish", ConfigPath: "/home/u/.config/fish/config.fish", Status: model.HookSkipped},
			{Shell: "bash", ConfigPath: "/home/u/.bashrc", Status: model.HookAlreadyInstalled},
		})
		assert.Empty(t, out.String())
	})

	t.Run("reports failures", func(t *testing.T) {
		out := captureColor(t)
		printHookProblems([]model.HookInstallResult{
			{Shell: "zsh", ConfigPath: "/home/u/.zshrc", Status: model.HookFailed, Err: errors.New("denied")},
			{Shell: "bash", ConfigPath: "/home/u/.bashrc", Status: model.HookSkipped},
		})
		assert.Equal(t, "✗ Failed to install the zsh hook: denied", stripANSI(out.String()))
	})

	t.Run("no shell found", func(t *testing.T) {
		out := captureColor(t)
		printHookProblems([]model.HookInstallResult{
			{Shell: "bash", ConfigPath: "/home/u/.bashrc", Status: model.HookSkipped},
		})
		assert.Equal(t, "○ No shell hook installed: none of ~/.bashrc exists, and $SHELL isn't zsh, fish or bash. "+
			"Create your shell's config file, then run:\n    shelltime hooks install", stripANSI(out.String()))
	})
}

func TestJoinWithAnd(t *testing.T) {
	assert.Equal(t, "", joinWithAnd(nil))
	assert.Equal(t, "bash", joinWithAnd([]string{"bash"}))
	assert.Equal(t, "zsh and bash", joinWithAnd([]string{"zsh", "bash"}))
	assert.Equal(t, "zsh, fish and bash", joinWithAnd([]string{"zsh", "fish", "bash"}))
}

func TestTildePath(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	assert.Equal(t, "~/.bashrc", tildePath("/home/u/.bashrc"))
	assert.Equal(t, "/home/user2/.bashrc", tildePath("/home/user2/.bashrc"))
	assert.Equal(t, "/etc/bashrc", tildePath("/etc/bashrc"))
}

// --- init ------------------------------------------------------------------------

func TestRunInitStep(t *testing.T) {
	step := func(err error) func() error {
		return func() error {
			color.Yellow.Println("🔄 Reloading systemd...")
			return err
		}
	}
	replayed := func(t *testing.T) *bytes.Buffer {
		var buf bytes.Buffer
		orig := initStepOutput
		initStepOutput = &buf
		t.Cleanup(func() { initStepOutput = orig })
		return &buf
	}

	t.Run("quiet success prints nothing", func(t *testing.T) {
		out := replayed(t)
		require.NoError(t, runInitStep(false, step(nil)))
		assert.Empty(t, out.String())
	})

	t.Run("quiet failure prints what the step printed", func(t *testing.T) {
		out := replayed(t)
		err := runInitStep(false, step(assert.AnError))
		assert.ErrorIs(t, err, assert.AnError)
		assert.Contains(t, out.String(), "Reloading systemd...")
	})

	t.Run("verbose prints as the step goes", func(t *testing.T) {
		out := replayed(t)
		live := captureColor(t)
		require.NoError(t, runInitStep(true, step(nil)))
		assert.Contains(t, live.String(), "Reloading systemd...")
		assert.Empty(t, out.String())
	})
}

func TestPrintAgentFailures(t *testing.T) {
	out := captureColor(t)
	printAgentFailures([]agentSetupStep{
		{name: "Claude Code", config: "Claude Code OTEL config"},
		{name: "Codex", config: "Codex OTEL config", err: errors.New("boom")},
		{name: "Grok Build", config: "Grok Build OTEL config", err: reported(errors.New("printed already"))},
	})
	assert.Equal(t, "✗ Failed to install Codex OTEL config: boom", stripANSI(out.String()))
}

func TestPrintInitWithoutDaemon(t *testing.T) {
	out := captureColor(t)
	printInitWithoutDaemon([]string{"Claude Code", "Codex"})
	assert.Contains(t, out.String(), "set up, except for the daemon")
	assert.Contains(t, out.String(), "Commands are still tracked")
	assert.Contains(t, out.String(), "Claude Code and Codex activity reaches ShellTime only through the daemon")
	assert.Contains(t, out.String(), "`shelltime daemon install`")
	assert.NotContains(t, out.String(), "ShellTime is ready")

	// No agent set up: the daemon is still the one command left
	out = captureColor(t)
	printInitWithoutDaemon(nil)
	assert.Contains(t, out.String(), "To finish it, fix the problem above, then run `shelltime daemon install`.")
	assert.NotContains(t, out.String(), "activity reaches")
}

func TestPrintDaemonStep(t *testing.T) {
	out := captureColor(t)
	printDaemonStep(false, nil, true)
	assert.Equal(t, "✓ Daemon running", stripANSI(out.String()))

	out = captureColor(t)
	printDaemonStep(true, nil, true)
	assert.Empty(t, out.String())

	// Installed is not running: that is said only once it answers
	for _, verbose := range []bool{false, true} {
		out = captureColor(t)
		printDaemonStep(verbose, nil, false)
		assert.Equal(t, "○ Daemon installed, but it isn't answering yet\n    shelltime doctor --fix", stripANSI(out.String()))
	}

	out = captureColor(t)
	printDaemonStep(false, errors.New("no systemd"), false)
	assert.Equal(t, "✗ Failed to install the daemon: no systemd", stripANSI(out.String()))

	// A failure the daemon step printed in its own words isn't repeated
	out = captureColor(t)
	printDaemonStep(false, reported(errors.New("shelltime-daemon binary not found")), false)
	assert.Empty(t, out.String())
}

func TestFinishInit(t *testing.T) {
	agents := func(ccErr, codexErr error) []agentSetupStep {
		return []agentSetupStep{
			{name: "Claude Code", retry: "shelltime cc install", err: ccErr},
			{name: "Codex", retry: "shelltime codex install", err: codexErr},
		}
	}
	account := initAccount{config: model.ShellTimeConfig{WebEndpoint: "https://shelltime.xyz"}, login: "ada"}
	finish := func(daemonErr error, agents []agentSetupStep) error {
		return finishInit(account, initSetup{shells: []string{"zsh"}}, daemonErr, agents)
	}

	out := captureColor(t)
	assert.NoError(t, finish(nil, agents(nil, nil)))
	assert.Contains(t, out.String(), "One step left:")

	out = captureColor(t)
	err := finish(errors.New("no systemd"), agents(nil, nil))
	assert.ErrorIs(t, err, ErrInitIncomplete)
	assert.Equal(t, 1, ExitCode(err))
	assert.Contains(t, out.String(), "set up, except for the daemon")
	assert.Contains(t, out.String(), "Claude Code and Codex activity reaches ShellTime only through the daemon")
	assert.NotContains(t, out.String(), "One step left")
	assert.NotContains(t, out.String(), "To track")

	// An agent set up for the day it is installed is not said to be missing anything
	out = captureColor(t)
	steps := agents(nil, nil)
	steps[1].absent = true
	assert.ErrorIs(t, finish(errors.New("no systemd"), steps), ErrInitIncomplete)
	assert.Contains(t, out.String(), "Claude Code activity reaches ShellTime only through the daemon")
	assert.NotContains(t, out.String(), "Codex")

	// A failed agent step fails init too, and says how to finish it
	out = captureColor(t)
	err = finish(nil, agents(errors.New("permission denied"), nil))
	assert.ErrorIs(t, err, ErrInitIncomplete)
	assert.Contains(t, out.String(), "set up, except for Claude Code.")
	assert.Contains(t, out.String(), "To track Claude Code, fix the problem above, then run `shelltime cc install`.")
	assert.NotContains(t, out.String(), "shelltime codex install")
	assert.NotContains(t, out.String(), "One step left")

	out = captureColor(t)
	err = finish(errors.New("no systemd"), agents(nil, errors.New("read-only")))
	assert.ErrorIs(t, err, ErrInitIncomplete)
	assert.Contains(t, out.String(), "set up, except for the daemon")
	assert.Contains(t, out.String(), "Claude Code activity reaches ShellTime only through the daemon")
	assert.NotContains(t, out.String(), "Codex activity reaches", "Codex needs its own fix, not only the daemon")
	assert.Contains(t, out.String(), "To track Codex, fix the problem above, then run `shelltime codex install`.")
}

func TestJoinWithOr(t *testing.T) {
	assert.Equal(t, "", joinWithOr(nil))
	assert.Equal(t, "Codex", joinWithOr([]string{"Codex"}))
	assert.Equal(t, "Claude Code or Codex", joinWithOr([]string{"Claude Code", "Codex"}))
	assert.Equal(t, "Claude Code, Codex or Cursor", joinWithOr([]string{"Claude Code", "Codex", "Cursor"}))
}

func TestAgentDetection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	notFound := func(string) (string, error) { return "", exec.ErrNotFound }
	found := func(want string) func(string) (string, error) {
		return func(name string) (string, error) {
			if name == want {
				return "/usr/local/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		}
	}

	assert.False(t, cursorHooksDetected(notFound))
	assert.False(t, antigravityDetected(notFound))

	assert.True(t, cursorHooksDetected(found("cursor")))
	assert.True(t, cursorHooksDetected(found("cursor-agent")))
	assert.True(t, antigravityDetected(found("agy")))
	assert.False(t, antigravityDetected(found("cursor")))

	require.NoError(t, os.MkdirAll(filepath.Join(home, ".gemini"), 0755))
	assert.False(t, antigravityDetected(notFound), "~/.gemini alone is the Gemini CLI's")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0755))
	assert.True(t, antigravityDetected(notFound))

	require.NoError(t, os.MkdirAll(filepath.Join(home, ".cursor"), 0755))
	assert.True(t, cursorHooksDetected(notFound))

	// The folders init itself creates with the agents' config say nothing
	for _, dir := range []string{".claude", ".codex"} {
		require.NoError(t, os.MkdirAll(filepath.Join(home, dir), 0755))
	}
	assert.False(t, claudeCodeDetected(notFound))
	assert.False(t, codexDetected(notFound))
	assert.True(t, claudeCodeDetected(found("claude")))
	assert.True(t, codexDetected(found("codex")))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte("{}"), 0600))
	assert.True(t, claudeCodeDetected(notFound))
	assert.True(t, codexDetected(notFound))
}

// --- gc ----------------------------------------------------------------------------

func TestCommandGC_SetupHint(t *testing.T) {
	tests := []struct {
		name     string
		cfgErr   error
		terminal bool
		wantHint bool
	}{
		{name: "no config, terminal", cfgErr: fmt.Errorf("%w in /x", model.ErrConfigNotFound), terminal: true, wantHint: true},
		{name: "no config, script", cfgErr: fmt.Errorf("%w in /x", model.ErrConfigNotFound), terminal: false},
		{name: "broken config", cfgErr: errors.New("failed to parse config file"), terminal: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseDir, _, mc := setupGCTest(t)
			require.NoError(t, os.MkdirAll(baseDir, 0755))
			mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, tt.cfgErr)

			var stderr bytes.Buffer
			origOut, origTerm := gcStderr, gcStderrIsTerminal
			gcStderr, gcStderrIsTerminal = &stderr, func() bool { return tt.terminal }
			t.Cleanup(func() { gcStderr, gcStderrIsTerminal = origOut, origTerm })

			app := &cli.Command{Name: "t", Commands: []*cli.Command{GCCommand}}
			require.NoError(t, app.Run(context.Background(), []string{"t", "gc", "--skipLogCreation"}))

			if tt.wantHint {
				assert.Equal(t, setupHint, stripANSI(stderr.String()))
			} else {
				assert.Empty(t, stderr.String())
			}
		})
	}
}

// doctor --fix doesn't repeat the reason a fix already printed.
func TestApplyDoctorFixesPrintsAFailureOnce(t *testing.T) {
	out := captureColor(t)
	fixes := []*doctorFix{
		{Label: "printed its own", Run: func(context.Context, *cli.Command) error { return reported(errors.New("disk full")) }},
		{Label: "plain", Run: func(context.Context, *cli.Command) error { return errors.New("no route") }},
	}
	applyDoctorFixes(context.Background(), nil, fixes, true)
	assert.Equal(t, 0, strings.Count(out.String(), "disk full"))
	assert.Contains(t, out.String(), "✗ Fix failed.")
	assert.Contains(t, out.String(), "✗ Fix failed: no route")
}
