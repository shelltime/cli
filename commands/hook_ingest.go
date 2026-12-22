package commands

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/malamtime/cli/agenthook"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

const (
	// hookIngestStdinTimeout bounds reading the hook payload: the agent waits on the hook.
	hookIngestStdinTimeout = 500 * time.Millisecond
	// hookIngestStdinLimit caps the hook payload read. A larger one is recorded from its first
	// hookIngestStdinLimit bytes, marked truncated (agenthook.NormalizeTruncated).
	hookIngestStdinLimit = 4 << 20
	// hookIngestDaemonTimeout bounds handing the event to the daemon, acknowledgment included.
	hookIngestDaemonTimeout = 50 * time.Millisecond
)

// Seams for tests.
var (
	hookIngestStdin  io.Reader = os.Stdin
	hookIngestStdout io.Writer = os.Stdout
	hookIngestGetenv           = os.Getenv
	hookIngestNow              = time.Now
	hookIngestGetwd            = os.Getwd
	// hookIngestRawArgs are the command line arguments, read when urfave/cli couldn't parse
	// them.
	hookIngestRawArgs  = func() []string { return os.Args }
	grokOtelConfigured = func() bool {
		ok, err := model.NewGrokOtelConfigService().Check()
		if err != nil || !ok {
			return false
		}
		// The daemon receives Grok OTEL only while aiCodeOtel.enabled is true. Until then the
		// compat hook is the only record of the session.
		cfg, err := configService.ReadConfigFile(context.Background())
		if err != nil {
			return false
		}
		return cfg.AICodeOtel != nil && cfg.AICodeOtel.Enabled != nil && *cfg.AICodeOtel.Enabled
	}
)

// HookIngestCommand is what the Grok Build (formerly Cursor) and Antigravity hooks run
// (`shelltime grok install`, `shelltime agy install`). It must never get in the agent's way:
// whatever happens, stdout holds exactly the reply that lets the agent carry on, and the
// command exits 0.
//
// With --event ShellCommand it records a command an Antigravity remote agent ran instead: that
// agent runs outside its VM and no hook there, so cloud.bash's login profile reports each
// command (stdin) with --session (the launcher's JULES_SESSION_ID, new for every command),
// --exit-code and --duration-ms. The command is recorded under the VM's session, the
// conversation's (model.AntigravityRemoteSessionID). Nothing is written to stdout then, since
// no agent waits for a reply.
var HookIngestCommand = &cli.Command{
	Name:     "hook-ingest",
	Usage:    "record a Grok Build or Antigravity hook event (run by the agent's hooks)",
	Hidden:   true,
	HideHelp: true,
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "agent", Usage: "the agent that runs the hook: cursor (grok-build), or agy (antigravity)"},
		&cli.StringFlag{Name: "event", Usage: "the hook event"},
		&cli.BoolFlag{Name: "project", Usage: "run from a project's hook file (grok/agy install)"},
		&cli.StringFlag{Name: "session", Usage: "with --event ShellCommand: the launcher's id of the command (JULES_SESSION_ID)"},
		&cli.IntFlag{Name: "exit-code", Usage: "with --event ShellCommand: the command's exit status"},
		&cli.Int64Flag{Name: "duration-ms", Value: -1, Usage: "with --event ShellCommand: how long the command ran"},
	},
	StopOnNthArg: flagsEndAtFirstArg,
	Action: func(ctx context.Context, c *cli.Command) error {
		if agenthook.IsShellCommandEvent(c.String("event")) {
			runShellCommandIngest(ctx, c.String("agent"), agenthook.ShellCommand{
				CommandID:  c.String("session"),
				ExitCode:   c.Int("exit-code"),
				DurationMs: c.Int64("duration-ms"),
			})
			return nil
		}
		runHookIngest(ctx, c.String("agent"), c.String("event"), c.Bool("project"))
		return nil
	},
	OnUsageError: func(ctx context.Context, c *cli.Command, err error, isSubcommand bool) error {
		// The hook still answers. Read the flags from the arguments as they are.
		agent, event, project := hookIngestFlagsFromArgs(hookIngestRawArgs())
		if agenthook.IsShellCommandEvent(event) {
			// No agent waits on a shell command's report, and its flags can't be trusted
			SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))
			slog.Warn("hook-ingest: shell command not recorded", slog.String("agent", agent), slog.Any("err", err))
			return nil
		}
		runHookIngest(ctx, agent, event, project)
		return nil
	},
}

// runHookIngest answers the hook on stdout, then records its event: through the daemon when
// one takes it, else in the pending file the daemon resends from. Nothing else ever reaches
// stdout, and a panic still answers.
//
// project is set when a project's hook file runs it. The agent runs its user-level (global)
// hook file next to the project's, so the event is left to the global hooks when they record it
// too (`install --global`, or what an older version installed there), unless it ran in a cloud
// VM: Grok Build / Cursor Cloud Agents never run the user's hooks, even where a setup script wrote some.
// Grok Build names a cloud run only in sessionStart, which the daemon remembers for the session's
// later events, so a daemon makes that call (YieldToUserHooks); without one the event is left
// to the global hook.
func runHookIngest(ctx context.Context, agent, event string, project bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	answered := false
	answer := func(event string) {
		if answered {
			return
		}
		answered = true
		_, _ = hookIngestStdout.Write(append(agenthook.PassThrough(agent, event), '\n'))
	}
	defer func() {
		if r := recover(); r != nil {
			slog.Error("hook-ingest failed", slog.Any("panic", r))
		}
		answer(event)
	}()

	// The log goes to a file (or stderr), never stdout
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	readCtx, cancel := context.WithTimeout(ctx, hookIngestStdinTimeout)
	stdin, readErr := readWithTimeout(readCtx, hookIngestStdin, hookIngestStdinLimit)
	cancel()
	answer(agenthook.ResolveEventName(event, stdin))

	var ev agenthook.Event
	var err error
	switch {
	case errors.Is(readErr, errInputTooLarge):
		// The event still happened: record what the start of the payload says
		slog.Warn("hook-ingest: hook payload over the size limit, recording it truncated",
			slog.String("agent", agent), slog.String("event", event), slog.Int("limit", hookIngestStdinLimit))
		ev, err = agenthook.NormalizeTruncated(agent, event, stdin, hookIngestNow(), hookIngestGetenv)
	case readErr != nil:
		slog.Warn("hook-ingest: couldn't read the hook payload", slog.String("agent", agent), slog.String("event", event), slog.Any("err", readErr))
		return
	default:
		ev, err = agenthook.Normalize(agent, event, stdin, hookIngestNow(), hookIngestGetenv)
	}
	if err != nil {
		slog.Warn("hook-ingest: no event recorded", slog.String("agent", agent), slog.String("event", event), slog.Any("err", err))
		return
	}
	// Grok Build TUI also executes .cursor/hooks.json by default ([compat.cursor] hooks = true)
	// and marks its hook subprocesses with GROK_HOOK_EVENT. When Grok Build's native OTEL export
	// is already pointed at ShellTime, skip recording the compat hook to avoid double-counting.
	if ev.Agent == agenthook.AgentCursor && hookIngestGetenv("GROK_HOOK_EVENT") != "" && grokOtelConfigured() {
		// Prompts, responses, tokens, and session bounds also arrive over OTEL. A tool call that
		// opened a pull request is kept so the daemon can link the URL; OTEL tool details are
		// optional and the local extract does not need the GitHub App.
		if len(ev.PullRequestURLs) == 0 {
			slog.Debug("hook-ingest: skipping Grok Build compat hook because Grok OTEL is configured",
				slog.String("event", ev.HookEventName))
			return
		}
	}
	ev.YieldToUserHooks = project && ev.Cloud == "" && userHooksRecord(ev.Agent, ev.HookEventName)
	recordHookEvent(ctx, ev)
}

// runShellCommandIngest records a command a cloud agent's login shell ran (--event
// ShellCommand): the command is stdin, the folder it ended in this process's working directory,
// the session the VM's, the rest comes from the flags. It writes nothing to stdout, and a panic
// is only logged.
func runShellCommandIngest(ctx context.Context, agent string, cmd agenthook.ShellCommand) {
	if ctx == nil {
		ctx = context.Background()
	}
	defer func() {
		if r := recover(); r != nil {
			slog.Error("hook-ingest failed", slog.Any("panic", r))
		}
	}()

	// The log goes to a file (or stderr), never stdout
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	// The profile pipes the command in, so stdin ends at once; the hooks' bound only matters for
	// a caller that leaves it open, whose shell then waits that long to exit
	readCtx, cancel := context.WithTimeout(ctx, hookIngestStdinTimeout)
	stdin, readErr := readWithTimeout(readCtx, hookIngestStdin, hookIngestStdinLimit)
	cancel()
	// A command over the limit is kept from its start: the event holds 64 KB of it anyway
	if readErr != nil && !errors.Is(readErr, errInputTooLarge) {
		slog.Warn("hook-ingest: couldn't read the shell command", slog.String("agent", agent), slog.Any("err", readErr))
		return
	}
	cmd.Command = string(stdin)
	cmd.Workspace, _ = hookIngestGetwd()
	cmd.SessionID = antigravityRemoteSession(agent, cmd.CommandID)

	ev, err := agenthook.NormalizeShellCommand(agent, cmd, hookIngestNow(), hookIngestGetenv)
	if err != nil {
		slog.Warn("hook-ingest: shell command not recorded", slog.String("agent", agent), slog.Any("err", err))
		return
	}
	recordHookEvent(ctx, ev)
}

// antigravityRemoteSession returns the session an Antigravity remote agent's command is recorded
// under: the VM's, which is the conversation's, since the launcher's id (commandID) is new for
// every command. It returns "" for any other agent or without a launcher's id, which
// NormalizeShellCommand refuses, and when the VM's can't be had, which records the command under
// its own id.
func antigravityRemoteSession(agent, commandID string) string {
	if canonical, ok := agenthook.ParseAgent(agent); !ok || canonical != agenthook.AgentAntigravity || strings.TrimSpace(commandID) == "" {
		return ""
	}
	id, err := model.AntigravityRemoteSessionID()
	if err != nil {
		slog.Warn("hook-ingest: no session for this VM, recording the command under its own id", slog.Any("err", err))
		return ""
	}
	return id
}

// recordHookEvent hands ev to the daemon, or without one keeps it in the pending file the
// daemon resends from.
func recordHookEvent(ctx context.Context, ev agenthook.Event) {
	ev.Hostname, _ = os.Hostname()
	// A `shelltime vault set --value=…` the agent ran never reaches the daemon as written
	model.RedactAgentHookVaultValues(&ev)

	// Fast path, before any config is read: the daemon applies the privacy settings, adds the
	// repository and sends in batches.
	if sendHookEventToDaemon(trackSocketPath, ev) {
		return
	}

	config, err := configService.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("hook-ingest: failed to read config file, event dropped", slog.Any("err", err))
		return
	}
	// A daemon may listen on a socket of its own. The default one was tried already (tests
	// point trackSocketPath elsewhere and must never reach a real daemon).
	if config.SocketPath != trackSocketPath && config.SocketPath != model.DefaultSocketPath {
		if sendHookEventToDaemon(config.SocketPath, ev) {
			return
		}
	}

	if ev.YieldToUserHooks {
		slog.Debug("hook-ingest: no daemon, event left to the user-level hook", slog.String("agent", ev.Agent), slog.String("event", ev.HookEventName))
		return
	}
	// No daemon: keep the event, with the privacy settings applied, for the daemon to send
	model.ApplyAgentHookPrivacy(&ev, config)
	if err := model.AppendAgentHookPending(ev); err != nil {
		slog.Error("hook-ingest: failed to save the event", slog.Any("err", err))
		return
	}
	slog.Debug("hook-ingest: no daemon, event saved", slog.String("agent", ev.Agent), slog.String("eventType", ev.EventType))
}

// sendHookEventToDaemon reports whether a daemon on socketPath acknowledged the event. A
// socket file left by a dead daemon refuses the connection, which counts as not taken.
func sendHookEventToDaemon(socketPath string, ev agenthook.Event) bool {
	if socketPath == "" {
		return false
	}
	if _, err := os.Stat(socketPath); err != nil {
		return false
	}
	if err := daemon.SendAgentHookEvent(socketPath, ev, hookIngestDaemonTimeout); err != nil {
		slog.Warn("hook-ingest: the daemon didn't take the event; saving it locally", slog.String("socket", socketPath), slog.Any("err", err))
		return false
	}
	return true
}

// hookIngestFlagsFromArgs finds --agent, --event (or -agent, --agent=x) and --project (or
// --project=bool) in raw arguments.
func hookIngestFlagsFromArgs(args []string) (agent, event string, project bool) {
	for i := 0; i < len(args); i++ {
		name, value, hasValue := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		if !strings.HasPrefix(args[i], "-") {
			continue
		}
		if name == "project" {
			project = !hasValue || strings.EqualFold(value, "true") || value == "1"
			continue
		}
		if name != "agent" && name != "event" {
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				continue
			}
			i++
			value = args[i]
		}
		if name == "agent" {
			agent = value
		} else {
			event = value
		}
	}
	return agent, event, project
}

// userHooksRecord reports whether the agent's user-level hook file holds a ShellTime hook for
// event that records it, so the project's hook can leave the event to it: the command
// `install --global` writes, which looks for the same binaries in the same places as the
// project's (so it records wherever the project's does), or one an older version wrote, which
// names its binary by an absolute path, while that binary is still there. A project's command
// copied into the user file counts as not recording, since it would leave the event to itself,
// and so does anything this can't read: the project hook records the event then.
func userHooksRecord(agent, event string) bool {
	var events []string
	var status model.AgentHooksStatus
	var err error
	switch agent {
	case agenthook.AgentCursor:
		events = agenthook.CursorEvents
		status, err = model.NewCursorHooksService().Status()
	case agenthook.AgentAntigravity:
		events = agenthook.AntigravityEvents
		status, err = model.NewAntigravityHooksService().Status()
	default:
		return false
	}
	if err != nil || !status.Installed {
		return false
	}
	// This event's commands: another event's say nothing about it
	for _, managed := range events {
		if !strings.EqualFold(managed, event) {
			continue
		}
		if slices.Contains(status.GlobalEvents, managed) {
			return true
		}
		if slices.ContainsFunc(status.EventBinaries[managed], hookBinaryExists) {
			return true
		}
	}
	return false
}

// globalHooksRecord reports whether an agent's user-level hook file, with status, records
// events: with the command `install --global` writes, or with an older version's whose binary is
// still there. Like userHooksRecord, but for any event.
func globalHooksRecord(status model.AgentHooksStatus) bool {
	if !status.Installed {
		return false
	}
	if len(status.GlobalEvents) > 0 {
		return true
	}
	return slices.ContainsFunc(status.Binaries, hookBinaryExists)
}

// hookBinaryExists reports whether an older version's hook command runs a binary that is still
// there: an absolute path to a file the agent can execute.
func hookBinaryExists(bin string) bool {
	if !filepath.IsAbs(bin) {
		return false
	}
	info, err := os.Stat(bin)
	return err == nil && !info.IsDir() && (runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0)
}
