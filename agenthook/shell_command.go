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
// JULES_SESSION_ID set, and runs no hook there, neither the repository's .agents/hooks.json nor
// ~/.gemini/config/hooks.json. The login shell reports the command itself instead (the profile
// script cloud.bash installs), and it reads like one of the agent's own shell tool calls.
// JULES_SESSION_ID is the launcher's id of that one command, new for every command, not the
// conversation's: the caller names the session (the VM's, model.AntigravityRemoteSessionID).
const HookEventShellCommand = "ShellCommand"

// AntigravityShellTool is the tool Antigravity runs shell commands with.
const AntigravityShellTool = "run_command"

var (
	// ErrShellCommandAgent is returned for a shell command of an agent other than Antigravity:
	// the others run their hooks in their cloud VMs.
	ErrShellCommandAgent = errors.New("shell commands are recorded for Antigravity only")
	// ErrNoSessionID is returned for a shell command without the launcher's id
	// (JULES_SESSION_ID), which is what shows a remote agent ran it.
	ErrNoSessionID = errors.New("no session id")
)

// ShellCommand is one command a cloud agent ran, as its login shell saw it.
type ShellCommand struct {
	// CommandID is the id the agent's launcher gave this one command: JULES_SESSION_ID in an
	// Antigravity remote VM, new for every command. It is kept as metadata.jules_session_id.
	CommandID string
	// SessionID is the session the command is recorded under: the conversation's, which in an
	// Antigravity remote VM is the VM's (model.AntigravityRemoteSessionID). Empty records it
	// under CommandID.
	SessionID string
	Command   string
	// Workspace is the directory the command ended in.
	Workspace string
	ExitCode  int
	// DurationMs is how long the command ran. Zero or less sends none: Event.DurationMs leaves
	// 0 out, so a command under a millisecond has no duration either.
	DurationMs int64
}

const (
	// maxShellWorkspaceBytes caps the folder in the tool input: a path is never longer on Linux.
	maxShellWorkspaceBytes = 4096
	// maxShellCommandIDBytes caps the launcher's id in the metadata: it is a UUID.
	maxShellCommandIDBytes = 256
)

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
	commandID := strings.TrimSpace(cmd.CommandID)
	if commandID == "" {
		return Event{}, ErrNoSessionID
	}
	sessionID := strings.TrimSpace(cmd.SessionID)
	if sessionID == "" {
		sessionID = commandID
	}
	command := strings.TrimSpace(cmd.Command)
	if command == "" {
		return Event{}, ErrEmptyPayload
	}
	workspace := capText(workspacePath(cmd.Workspace), maxShellWorkspaceBytes)

	input, err := shellToolInput(command, workspace)
	if err != nil {
		return Event{}, err
	}
	// capEvent would cut the JSON short: cut the command instead, in proportion, since escaping
	// can make it up to six times longer
	for len(input) > MaxTextBytes && command != "" {
		command = capText(command, max(len(command)*MaxTextBytes/len(input)-1, 0))
		if input, err = shellToolInput(command, workspace); err != nil {
			return Event{}, err
		}
	}

	ev := Event{
		ID:            NewID(),
		Agent:         canonical,
		SessionID:     sessionID,
		HookEventName: HookEventShellCommand,
		Timestamp:     now.UTC().Format(time.RFC3339Nano),
		Workspace:     workspace,
		ToolName:      AntigravityShellTool,
		Command:       strings.TrimSpace(cmd.Command),
		ToolInput:     input,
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
	ev.SetMetadata("jules_session_id", capText(commandID, maxShellCommandIDBytes))
	ev.Cloud = cloudSignal(canonical, payload{}, getenv)
	capEvent(&ev)
	return ev, nil
}

// shellToolInput is the input of Antigravity's own run_command calls, as JSON without HTML
// escaping: it is shown as the command reads, && and all.
func shellToolInput(command, workspace string) (string, error) {
	args := map[string]string{"CommandLine": command}
	if workspace != "" {
		args["Cwd"] = workspace
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(args); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
