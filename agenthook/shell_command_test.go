package agenthook

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeShellCommand(t *testing.T) {
	ev, err := NormalizeShellCommand("agy", ShellCommand{
		CommandID:  " f35305b9-fb6a-4f61-987f-f733f1dc4ee9 ",
		SessionID:  " 0c6f2b1e-6a3d-4e47-9a51-2d1b7c4f8e90 ",
		Command:    "cd ~/server && go test ./...\n",
		Workspace:  "/home/antigravity/server",
		DurationMs: 1520,
	}, testNow, nil)
	require.NoError(t, err)

	assert.Regexp(t, `^[0-9a-f]{32}$`, ev.ID)
	assert.Equal(t, AgentAntigravity, ev.Agent)
	assert.Equal(t, "0c6f2b1e-6a3d-4e47-9a51-2d1b7c4f8e90", ev.SessionID, "the VM's session, not the command's")
	assert.Equal(t, HookEventShellCommand, ev.HookEventName)
	assert.Equal(t, testNow.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"), ev.Timestamp)
	assert.Equal(t, EventToolUse, ev.EventType)
	assert.Equal(t, StatusOK, ev.Status)
	assert.Empty(t, ev.Error)
	assert.Equal(t, AntigravityShellTool, ev.ToolName)
	assert.Equal(t, "cd ~/server && go test ./...", ev.Command)
	assert.Equal(t, "/home/antigravity/server", ev.Workspace)
	assert.Equal(t, `{"CommandLine":"cd ~/server && go test ./...","Cwd":"/home/antigravity/server"}`, ev.ToolInput)
	assert.Equal(t, int64(1520), ev.DurationMs)
	assert.Equal(t, int64(0), ev.Metadata["exit_code"])
	assert.Equal(t, "login_shell", ev.Metadata["source"])
	assert.Equal(t, "f35305b9-fb6a-4f61-987f-f733f1dc4ee9", ev.Metadata["jules_session_id"])
	assert.Empty(t, ev.Cloud, "the test process isn't the OS user antigravity")
}

// Without the VM's session the command is recorded under the launcher's id
func TestNormalizeShellCommand_SessionDefaultsToTheCommand(t *testing.T) {
	ev, err := NormalizeShellCommand("agy", ShellCommand{CommandID: "j-1", Command: "ls"}, testNow, nil)
	require.NoError(t, err)
	assert.Equal(t, "j-1", ev.SessionID)
	assert.Equal(t, "j-1", ev.Metadata["jules_session_id"])
}

func TestNormalizeShellCommand_NonZeroExitFails(t *testing.T) {
	ev, err := NormalizeShellCommand("antigravity", ShellCommand{CommandID: "s1", Command: "false", ExitCode: 2, DurationMs: -1}, testNow, nil)
	require.NoError(t, err)

	assert.Equal(t, EventToolFailure, ev.EventType)
	assert.Equal(t, StatusError, ev.Status)
	assert.Equal(t, "exit status 2", ev.Error)
	assert.Equal(t, int64(2), ev.Metadata["exit_code"])
	assert.Zero(t, ev.DurationMs, "an unknown duration is left out")
	assert.Empty(t, ev.Workspace)
	assert.Equal(t, `{"CommandLine":"false"}`, ev.ToolInput)
}

func TestNormalizeShellCommand_Cloud(t *testing.T) {
	cmd := ShellCommand{CommandID: "s1", Command: "ls"}

	asOSUser(t, "antigravity")
	ev, err := NormalizeShellCommand("agy", cmd, testNow, nil)
	require.NoError(t, err)
	assert.Equal(t, CloudSignalAntigravitySandbox, ev.Cloud, "the remote VM runs commands as the OS user antigravity")

	ev, err = NormalizeShellCommand("agy", cmd, testNow, envOf(map[string]string{"SHELLTIME_CLOUD": "false"}))
	require.NoError(t, err)
	assert.Empty(t, ev.Cloud, "an explicit SHELLTIME_CLOUD=false wins")

	asOSUser(t, "me")
	ev, err = NormalizeShellCommand("agy", cmd, testNow, envOf(map[string]string{"SHELLTIME_CLOUD": "true"}))
	require.NoError(t, err)
	assert.Equal(t, CloudSignalEnv, ev.Cloud)
}

func TestNormalizeShellCommand_Refused(t *testing.T) {
	tests := []struct {
		name  string
		agent string
		cmd   ShellCommand
		err   error
	}{
		{"unknown agent", "vim", ShellCommand{CommandID: "s1", Command: "ls"}, ErrUnknownAgent},
		{"Cursor runs its hooks in its cloud VMs", "cursor", ShellCommand{CommandID: "s1", Command: "ls"}, ErrShellCommandAgent},
		{"no launcher's id", "agy", ShellCommand{CommandID: "  ", SessionID: "vm-1", Command: "ls"}, ErrNoSessionID},
		{"no command", "agy", ShellCommand{CommandID: "s1", Command: " \n"}, ErrEmptyPayload},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NormalizeShellCommand(tt.agent, tt.cmd, testNow, nil)
			assert.ErrorIs(t, err, tt.err)
		})
	}
}

func TestNormalizeShellCommand_CapsText(t *testing.T) {
	long := strings.Repeat("é", MaxTextBytes)
	ev, err := NormalizeShellCommand("agy", ShellCommand{CommandID: "s1", Command: "echo " + long}, testNow, nil)
	require.NoError(t, err)

	assert.LessOrEqual(t, len(ev.Command), MaxTextBytes)
	assert.LessOrEqual(t, len(ev.ToolInput), MaxTextBytes)
	assert.True(t, json.Valid([]byte(ev.ToolInput)), "the input is cut before it is encoded")
	assert.True(t, strings.HasPrefix(ev.Command, "echo é"))

	// Escaping makes the input up to six times the command
	escaped := strings.Repeat("\x01\"", MaxTextBytes/2)
	ev, err = NormalizeShellCommand("agy", ShellCommand{CommandID: "s1", Command: "echo " + escaped, Workspace: "/" + strings.Repeat("w", 10_000)}, testNow, nil)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(ev.ToolInput), MaxTextBytes)
	assert.True(t, json.Valid([]byte(ev.ToolInput)))
	var args map[string]string
	require.NoError(t, json.Unmarshal([]byte(ev.ToolInput), &args))
	assert.True(t, strings.HasPrefix(args["CommandLine"], "echo \x01\""))
	assert.Len(t, args["Cwd"], maxShellWorkspaceBytes)
	assert.Equal(t, "echo "+escaped[:MaxTextBytes-len("echo ")], ev.Command, "the command itself keeps its 64 KB")
}

func TestNormalizeShellCommand_InputIsJSON(t *testing.T) {
	command := "printf '%s\\n' \"a\tb\" | jq -r '.x' # <tag> \x01"
	ev, err := NormalizeShellCommand("agy", ShellCommand{CommandID: "s1", Command: command, Workspace: "file:///repo"}, testNow, nil)
	require.NoError(t, err)

	var args map[string]string
	require.NoError(t, json.Unmarshal([]byte(ev.ToolInput), &args))
	assert.Equal(t, command, args["CommandLine"])
	assert.Equal(t, "/repo", args["Cwd"])
	assert.Equal(t, "/repo", ev.Workspace)
}

func TestIsShellCommandEvent(t *testing.T) {
	assert.True(t, IsShellCommandEvent("ShellCommand"))
	assert.True(t, IsShellCommandEvent(" shellcommand "))
	assert.False(t, IsShellCommandEvent("PostToolUse"))
	assert.False(t, IsShellCommandEvent(""))
}
