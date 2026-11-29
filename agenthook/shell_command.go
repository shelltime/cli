package agenthook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// HookEventShellCommand is the --event value for a shell command a cloud agent ran in its VM
// with no hook to see it. An Antigravity remote agent (antigravity.google.com/remote) runs
// outside its VM: it sends each command in through a launcher as `bash -l -c <command>`, with
// JULES_SESSION_ID naming the conversation, and runs no hook there, neither the repository's
// .agents/hooks.json nor ~/.gemini/config/hooks.json. The login shell reports the command
// itself instead (the profile script cloud.bash installs), and it reads like one of the
// agent's own shell tool calls.
const HookEventShellCommand = "ShellCommand"

// AntigravityShellTool is the tool Antigravity runs shell commands with.
const AntigravityShellTool = "run_command"

var (
	// ErrShellCommandAgent is returned for a shell command of an agent other than Antigravity:
	// the others run their hooks in their cloud VMs.
	ErrShellCommandAgent = errors.New("shell commands are recorded for Antigravity only")
	// ErrNoSessionID is returned for a shell command without the conversation it belongs to.
	ErrNoSessionID = errors.New("no session id")
)

// ShellCommand is one command a cloud agent ran, as its login shell saw it.
type ShellCommand struct {
	// SessionID is the agent's conversation, JULES_SESSION_ID in an Antigravity remote VM.
	SessionID string
	Command   string
	// Workspace is the directory the command ended in.
	Workspace string
	ExitCode  int
	// DurationMs is how long the command ran; negative when unknown.
	DurationMs int64
}

// IsShellCommandEvent reports whether an --event value names HookEventShellCommand.
func IsShellCommandEvent(event string) bool {
	return strings.EqualFold(strings.TrimSpace(event), HookEventShellCommand)
}

// NormalizeShellCommand turns a command a cloud agent's login shell ran into an Event: a call
// of the agent's shell tool, failed when the command exited non-zero. agent is a --agent
// value; getenv reads the shell's environment (nil reads nothing).
func NormalizeShellCommand(agent string, cmd ShellCommand, now time.Time, getenv func(string) string) (Event, error) {
	canonical, ok := ParseAgent(agent)
	if !ok {
		return Event{}, fmt.Errorf("%w %q", ErrUnknownAgent, agent)
	}
	if canonical != AgentAntigravity {
		return Event{}, ErrShellCommandAgent
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	sessionID := strings.TrimSpace(cmd.SessionID)
	if sessionID == "" {
		return Event{}, ErrNoSessionID
	}
	command := strings.TrimSpace(cmd.Command)
	if command == "" {
		return Event{}, ErrEmptyPayload
	}
	workspace := workspacePath(cmd.Workspace)

	// The input of Antigravity's own run_command calls
	args := map[string]string{"CommandLine": command}
	if workspace != "" {
		args["Cwd"] = workspace
	}
	// Without HTML escaping: the input is shown as the command reads, && and all
	var input bytes.Buffer
	enc := json.NewEncoder(&input)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(args); err != nil {
		return Event{}, err
	}

	ev := Event{
		ID:            NewID(),
		Agent:         canonical,
		SessionID:     sessionID,
		HookEventName: HookEventShellCommand,
		Timestamp:     now.UTC().Format(time.RFC3339Nano),
		Workspace:     workspace,
		ToolName:      AntigravityShellTool,
		Command:       command,
		ToolInput:     strings.TrimSuffix(input.String(), "\n"),
	}
	if cmd.DurationMs > 0 {
		ev.DurationMs = cmd.DurationMs
	}
	if cmd.ExitCode == 0 {
		ev.EventType = EventToolUse
		ev.Status = StatusOK
	} else {
		ev.EventType = EventToolFailure
		ev.Status = StatusError
		ev.Error = fmt.Sprintf("exit status %d", cmd.ExitCode)
	}
	ev.SetMetadata("exit_code", int64(cmd.ExitCode))
	ev.SetMetadata("source", "login_shell")
	ev.Cloud = cloudSignal(canonical, payload{}, getenv)
	capEvent(&ev)
	return ev, nil
}
