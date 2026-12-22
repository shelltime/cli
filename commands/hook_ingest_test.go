package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/malamtime/cli/agenthook"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace/noop"
)

const testHookJWT = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"

type hookIngestTest struct {
	home   string
	stdout *bytes.Buffer
	config *model.MockConfigService
}

// setupHookIngest runs hook-ingest with stdin under a temp HOME, capturing stdout, with the
// default socket pointing nowhere.
func setupHookIngest(t *testing.T, stdin io.Reader) *hookIngestTest {
	t.Helper()
	otel.SetTracerProvider(noop.NewTracerProvider())
	SKIP_LOGGER_SETTINGS = true
	home := t.TempDir()
	t.Setenv("HOME", home)

	mc := model.NewMockConfigService(t)
	stdout := &bytes.Buffer{}
	origConfig, origIn, origOut := configService, hookIngestStdin, hookIngestStdout
	origEnv, origNow, origArgs, origSocket := hookIngestGetenv, hookIngestNow, hookIngestRawArgs, trackSocketPath
	origGetwd := hookIngestGetwd
	t.Cleanup(func() {
		configService, hookIngestStdin, hookIngestStdout = origConfig, origIn, origOut
		hookIngestGetenv, hookIngestNow, hookIngestRawArgs, trackSocketPath = origEnv, origNow, origArgs, origSocket
		hookIngestGetwd = origGetwd
	})
	configService = mc
	hookIngestStdin = stdin
	hookIngestStdout = stdout
	hookIngestGetenv = func(string) string { return "" }
	hookIngestNow = func() time.Time { return time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC) }
	hookIngestRawArgs = func() []string { return nil }
	hookIngestGetwd = func() (string, error) { return "/home/antigravity/server", nil }
	trackSocketPath = filepath.Join(home, "no-daemon.sock")
	return &hookIngestTest{home: home, stdout: stdout, config: mc}
}

// run runs the command with args after `hook-ingest`. Anything urfave/cli or gookit/color
// would print to stdout lands in the same buffer.
func (h *hookIngestTest) run(t *testing.T, args ...string) {
	t.Helper()
	colorOut := captureColor(t)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{HookIngestCommand}, Writer: h.stdout, ErrWriter: io.Discard}
	require.NoError(t, app.Run(context.Background(), append([]string{"t", "hook-ingest"}, args...)))
	assert.Empty(t, colorOut.String(), "nothing printed in color")
}

// assertOnlyReply checks stdout holds exactly the reply, on one line.
func (h *hookIngestTest) assertOnlyReply(t *testing.T, reply string) {
	t.Helper()
	assert.Equal(t, reply+"\n", h.stdout.String())
	assert.True(t, json.Valid(bytes.TrimSpace(h.stdout.Bytes())))
}

func pendingHookEvents(t *testing.T) []agenthook.Event {
	t.Helper()
	data, err := os.ReadFile(model.GetAgentHooksPendingFilePath())
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var events []agenthook.Event
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var ev agenthook.Event
		require.NoError(t, json.Unmarshal([]byte(line), &ev))
		events = append(events, ev)
	}
	return events
}

const cursorPromptPayload = "\xEF\xBB\xBF{\"conversation_id\":\"c1\",\"hook_event_name\":\"beforeSubmitPrompt\",\"prompt\":\"hi " + testHookJWT + "\",\"workspace_roots\":[\"/tmp/x\"]}"

func TestHookIngest_RepliesOnBadInput(t *testing.T) {
	tests := []struct {
		name  string
		stdin string
		args  []string
		reply string
	}{
		{"malformed stdin", "garbage", []string{"--agent", "cursor", "--event", "beforeSubmitPrompt"}, `{"continue":true}`},
		{"empty stdin", "", []string{"--agent", "agy", "--event", "Stop"}, `{"decision":"allow"}`},
		{"unknown agent", `{"x":1}`, []string{"--agent", "vim", "--event", "Stop"}, `{}`},
		{"missing flags", "{}", nil, `{}`},
		{"missing agent", cursorPromptPayload, []string{"--event", "beforeSubmitPrompt"}, `{}`},
		{"positional arguments", "{}", []string{"--agent", "cursor", "--event", "stop", "extra", "args"}, `{}`},
		{"help flag", "{}", []string{"--agent", "agy", "--event", "Stop", "--help"}, `{"decision":"allow"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := setupHookIngest(t, strings.NewReader(tt.stdin))
			h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil).Maybe()
			hookIngestRawArgs = func() []string { return append([]string{"shelltime", "hook-ingest"}, tt.args...) }

			h.run(t, tt.args...)

			h.assertOnlyReply(t, tt.reply)
		})
	}
}

func TestHookIngest_UsageErrorStillAnswers(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(`{"conversationId":"a","terminationReason":"completed"}`))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
	args := []string{"--bogus", "--agent=agy", "--event", "Stop"}
	hookIngestRawArgs = func() []string { return append([]string{"shelltime", "hook-ingest"}, args...) }

	h.run(t, args...)

	h.assertOnlyReply(t, `{"decision":"allow"}`)
	events := pendingHookEvents(t)
	require.Len(t, events, 1, "the event is recorded from the raw arguments")
	assert.Equal(t, agenthook.EventStop, events[0].EventType)
}

func TestHookIngest_NoDaemonSavesMaskedEvent(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorPromptPayload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		DataMasking: new(true),
		SocketPath:  model.DefaultSocketPath,
	}, nil)

	h.run(t, "--agent", "cursor", "--event", "beforeSubmitPrompt")

	h.assertOnlyReply(t, `{"continue":true}`)
	events := pendingHookEvents(t)
	require.Len(t, events, 1)
	ev := events[0]
	assert.Equal(t, agenthook.AgentCursor, ev.Agent)
	assert.Equal(t, agenthook.EventPromptSubmit, ev.EventType)
	assert.Equal(t, "c1", ev.SessionID)
	assert.Equal(t, "/tmp/x", ev.Workspace)
	assert.Equal(t, "2026-11-27T09:00:00Z", ev.Timestamp)
	assert.NotEmpty(t, ev.Hostname)
	assert.Regexp(t, `^[0-9a-f]{32}$`, ev.ID)
	assert.True(t, strings.HasPrefix(ev.Prompt, "hi "))
	assert.NotContains(t, ev.Prompt, testHookJWT, "masked before it is saved")

	info, err := os.Stat(model.GetAgentHooksPendingFilePath())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func TestHookIngest_NoDaemonAppliesContentAndExcludeSettings(t *testing.T) {
	payload := `{"conversation_id":"c1","tool_name":"Shell","tool_input":{"command":"vault read secret/x"},"cwd":"/repo"}`
	h := setupHookIngest(t, strings.NewReader(payload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		Exclude:    []string{`^vault `},
		AgentHooks: &model.AgentHooksConfig{SendContent: new(false)},
	}, nil)

	h.run(t, "--agent", "cursor", "--event", "postToolUse")

	h.assertOnlyReply(t, `{}`)
	events := pendingHookEvents(t)
	require.Len(t, events, 1)
	assert.Empty(t, events[0].Command)
	assert.Empty(t, events[0].ToolInput)
	assert.Equal(t, true, events[0].Metadata["excluded"])
	assert.Equal(t, "Shell", events[0].ToolName)
}

func TestHookIngest_EventNameFromPayload(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorPromptPayload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)

	h.run(t, "--agent", "cursor")

	h.assertOnlyReply(t, `{"continue":true}`)
	events := pendingHookEvents(t)
	require.Len(t, events, 1)
	assert.Equal(t, "beforeSubmitPrompt", events[0].HookEventName)
}

func TestHookIngest_ConfigErrorDropsEvent(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorPromptPayload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, errors.New("no config"))

	h.run(t, "--agent", "cursor", "--event", "beforeSubmitPrompt")

	h.assertOnlyReply(t, `{"continue":true}`)
	assert.Empty(t, pendingHookEvents(t))
}

func TestHookIngest_PanicStillAnswersOnce(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(`{"conversationId":"a"}`))
	hookIngestNow = func() time.Time { panic("boom") }

	h.run(t, "--agent", "agy", "--event", "Stop")

	h.assertOnlyReply(t, `{"decision":"allow"}`)
}

func TestHookIngest_OversizedPayload(t *testing.T) {
	big := `{"conversation_id":"c1","workspace_roots":["/repo"],"prompt":"` + strings.Repeat("x", hookIngestStdinLimit) + `"}`
	h := setupHookIngest(t, strings.NewReader(big))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)

	h.run(t, "--agent", "cursor", "--event", "beforeSubmitPrompt")

	h.assertOnlyReply(t, `{"continue":true}`)
	events := pendingHookEvents(t)
	require.Len(t, events, 1, "the event is still recorded")
	ev := events[0]
	assert.Equal(t, agenthook.AgentCursor, ev.Agent)
	assert.Equal(t, agenthook.EventPromptSubmit, ev.EventType)
	assert.Equal(t, "beforeSubmitPrompt", ev.HookEventName)
	assert.Equal(t, "2026-11-27T09:00:00Z", ev.Timestamp)
	assert.NotEmpty(t, ev.Hostname)
	assert.Equal(t, "c1", ev.SessionID, "fields before the cut are kept")
	assert.Equal(t, "/repo", ev.Workspace)
	assert.Empty(t, ev.Prompt, "the field cut short is not")
	assert.Equal(t, true, ev.Metadata["truncated"])
}

func TestHookIngest_StdinThatNeverEnds(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() {
		w.Close()
		r.Close()
	})
	_, _ = w.Write([]byte(`{"conversation_id":"c1"`))
	h := setupHookIngest(t, r)

	start := time.Now()
	h.run(t, "--agent", "cursor", "--event", "stop")

	assert.Less(t, time.Since(start), 3*time.Second)
	h.assertOnlyReply(t, `{}`)
}

// fakeHookDaemon listens on a unix socket and answers each agent_hook message with reply
// (none when empty), handing the messages to the returned channel.
func fakeHookDaemon(t *testing.T, reply string) (string, <-chan daemon.SocketMessage) {
	t.Helper()
	socketPath := shortSocketPath(t)
	ln, err := net.Listen("unix", socketPath)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })

	got := make(chan daemon.SocketMessage, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			var msg daemon.SocketMessage
			if json.NewDecoder(conn).Decode(&msg) == nil {
				got <- msg
				if reply != "" {
					_, _ = conn.Write([]byte(reply + "\n"))
				}
			}
			conn.Close()
		}
	}()
	return socketPath, got
}

func TestHookIngest_SendsToDaemon(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorPromptPayload))
	socketPath, got := fakeHookDaemon(t, `{"status":"ok"}`)
	trackSocketPath = socketPath

	h.run(t, "--agent", "cursor", "--event", "beforeSubmitPrompt")

	h.assertOnlyReply(t, `{"continue":true}`)
	select {
	case msg := <-got:
		assert.Equal(t, daemon.SocketMessageTypeAgentHook, msg.Type)
		raw, err := json.Marshal(msg.Payload)
		require.NoError(t, err)
		var ev agenthook.Event
		require.NoError(t, json.Unmarshal(raw, &ev))
		assert.Equal(t, agenthook.AgentCursor, ev.Agent)
		assert.Equal(t, agenthook.EventPromptSubmit, ev.EventType)
		assert.Equal(t, "beforeSubmitPrompt", ev.HookEventName)
		assert.Equal(t, "c1", ev.SessionID)
		assert.Equal(t, "/tmp/x", ev.Workspace)
		assert.Equal(t, agenthook.SurfaceCLI, ev.Surface)
		assert.NotEmpty(t, ev.Hostname)
		assert.NotEmpty(t, ev.ID)
		assert.Contains(t, ev.Prompt, testHookJWT, "the daemon applies the privacy settings")
	case <-time.After(time.Second):
		t.Fatal("the daemon got no message")
	}
	assert.Empty(t, pendingHookEvents(t), "nothing saved locally")
}

// With a daemon, a project hook's event that a user-level hook records too goes to the daemon
// marked to yield: only the daemon knows whether the session is a cloud run.
func TestHookIngest_ProjectHookLeavesTheYieldToTheDaemon(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
	installUserCursorHooks(t, "")
	socketPath, got := fakeHookDaemon(t, `{"status":"ok"}`)
	trackSocketPath = socketPath

	h.run(t, "--agent", "cursor", "--event", "stop", "--project")

	h.assertOnlyReply(t, `{}`)
	select {
	case msg := <-got:
		raw, err := json.Marshal(msg.Payload)
		require.NoError(t, err)
		var ev agenthook.Event
		require.NoError(t, json.Unmarshal(raw, &ev))
		assert.True(t, ev.YieldToUserHooks)
		assert.Equal(t, agenthook.EventStop, ev.EventType)
	case <-time.After(time.Second):
		t.Fatal("the daemon got no message")
	}
	assert.Empty(t, pendingHookEvents(t))
}

func TestHookIngest_DaemonOnConfiguredSocket(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(`{"conversationId":"a"}`))
	socketPath, got := fakeHookDaemon(t, `{"status":"ok"}`)
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{SocketPath: socketPath}, nil)

	h.run(t, "--agent", "agy", "--event", "SessionStart")

	h.assertOnlyReply(t, `{}`)
	select {
	case msg := <-got:
		assert.Equal(t, daemon.SocketMessageTypeAgentHook, msg.Type)
	case <-time.After(time.Second):
		t.Fatal("the daemon got no message")
	}
	assert.Empty(t, pendingHookEvents(t))
}

func TestHookIngest_DaemonWithoutAckFallsBackToFile(t *testing.T) {
	for name, reply := range map[string]string{"no answer": "", "disabled": `{"status":"disabled"}`} {
		t.Run(name, func(t *testing.T) {
			h := setupHookIngest(t, strings.NewReader(cursorPromptPayload))
			socketPath, got := fakeHookDaemon(t, reply)
			trackSocketPath = socketPath
			h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{SocketPath: model.DefaultSocketPath}, nil)

			h.run(t, "--agent", "cursor", "--event", "beforeSubmitPrompt")

			h.assertOnlyReply(t, `{"continue":true}`)
			<-got
			assert.Len(t, pendingHookEvents(t), 1)
		})
	}
}

func TestHookIngestFlagsFromArgs(t *testing.T) {
	agent, event, project := hookIngestFlagsFromArgs([]string{"shelltime", "hook-ingest", "--agent", "cursor", "--event", "stop"})
	assert.Equal(t, "cursor", agent)
	assert.Equal(t, "stop", event)
	assert.False(t, project)

	agent, event, project = hookIngestFlagsFromArgs([]string{"-agent=agy", "--x", "-event=Stop"})
	assert.Equal(t, "agy", agent)
	assert.Equal(t, "Stop", event)
	assert.False(t, project)

	agent, event, project = hookIngestFlagsFromArgs([]string{"agent", "cursor", "--event"})
	assert.Empty(t, agent)
	assert.Empty(t, event)
	assert.False(t, project)

	agent, event, project = hookIngestFlagsFromArgs([]string{"--agent", "cursor", "--project", "--event", "stop"})
	assert.Equal(t, "cursor", agent)
	assert.Equal(t, "stop", event, "--project takes no value")
	assert.True(t, project)

	_, _, project = hookIngestFlagsFromArgs([]string{"--project=false"})
	assert.False(t, project)
	_, _, project = hookIngestFlagsFromArgs([]string{"-project=true"})
	assert.True(t, project)
}

// legacyHookCommand is the command older versions registered in the user-level hook files.
func legacyHookCommand(bin, agent, event string) string {
	return bin + " hook-ingest --agent " + agent + " --event " + event
}

// installUserCursorHooks writes what an older version installed in ~/.cursor/hooks.json under
// the test's HOME, with a binary that exists (the test binary) unless bin is given.
func installUserCursorHooks(t *testing.T, bin string) {
	t.Helper()
	installUserHooksFor(t, model.NewCursorHooksService().Path(), "cursor", agenthook.CursorEvents, bin)
}

func installUserHooksFor(t *testing.T, path, agent string, events []string, bin string) {
	t.Helper()
	if bin == "" {
		exe, err := os.Executable()
		require.NoError(t, err)
		bin = exe
	}
	var data []byte
	var err error
	if agent == "cursor" {
		hooks := map[string]any{}
		for _, event := range events {
			hooks[event] = []any{map[string]any{"command": legacyHookCommand(bin, agent, event)}}
		}
		data, err = json.Marshal(map[string]any{"version": 1, "hooks": hooks})
	} else {
		group := map[string]any{}
		for _, event := range events {
			group[event] = []any{map[string]any{"type": "command", "command": legacyHookCommand(bin, agent, event), "timeout": 15}}
		}
		data, err = json.Marshal(map[string]any{"shelltime": group})
	}
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, data, 0644))
}

const cursorStopPayload = `{"conversation_id":"c1","status":"completed","workspace_roots":["/tmp/x"]}`

func TestHookIngest_ProjectHookRecordsWithoutUserHooks(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)

	h.run(t, "--agent", "cursor", "--event", "stop", "--project")

	h.assertOnlyReply(t, `{}`)
	events := pendingHookEvents(t)
	require.Len(t, events, 1)
	assert.Equal(t, agenthook.EventStop, events[0].EventType)
	assert.Empty(t, events[0].Cloud)
}

func TestHookIngest_ProjectHookLeavesTheEventToUserHooks(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
	installUserCursorHooks(t, "")

	h.run(t, "--agent", "cursor", "--event", "stop", "--project")

	h.assertOnlyReply(t, `{}`)
	assert.Empty(t, pendingHookEvents(t), "the user's own hook records it")
}

func TestHookIngest_UserHookRecordsNextToProjectHook(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
	installUserCursorHooks(t, "")

	h.run(t, "--agent", "cursor", "--event", "stop")

	assert.Len(t, pendingHookEvents(t), 1)
}

func TestHookIngest_ProjectHookLeavesTheEventToGlobalHooks(t *testing.T) {
	for _, tc := range []struct {
		agent, event, payload, reply string
	}{
		{"cursor", "stop", cursorStopPayload, `{}`},
		{"agy", "Stop", `{"conversationId":"a1","terminationReason":"completed"}`, `{"decision":"allow"}`},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			h := setupHookIngest(t, strings.NewReader(tc.payload))
			h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
			// The services read HOME, which setupHookIngest set, when they are made
			if tc.agent == "cursor" {
				require.NoError(t, model.NewCursorHooksService().Install())
			} else {
				require.NoError(t, model.NewAntigravityHooksService().Install())
			}

			h.run(t, "--agent", tc.agent, "--event", tc.event, "--project")

			h.assertOnlyReply(t, tc.reply)
			assert.Empty(t, pendingHookEvents(t), "`install --global`'s hook records it")
		})
	}
}

func TestHookIngest_GlobalHookRecordsNextToProjectHook(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
	require.NoError(t, model.NewCursorHooksService().Install())

	h.run(t, "--agent", "cursor", "--event", "stop")

	h.assertOnlyReply(t, `{}`)
	assert.Len(t, pendingHookEvents(t), 1)
}

func TestHookIngest_ProjectHookRecordsWhenUserHooksCantRun(t *testing.T) {
	t.Run("their binary is gone", func(t *testing.T) {
		h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
		h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
		installUserCursorHooks(t, filepath.Join(h.home, "gone", "shelltime"))

		h.run(t, "--agent", "cursor", "--event", "stop", "--project")

		assert.Len(t, pendingHookEvents(t), 1)
	})

	t.Run("they don't register the event", func(t *testing.T) {
		h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
		h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
		installUserHooksFor(t, model.NewCursorHooksService().Path(), "cursor", []string{"beforeSubmitPrompt"}, "")

		h.run(t, "--agent", "cursor", "--event", "stop", "--project")

		assert.Len(t, pendingHookEvents(t), 1)
	})

	t.Run("their file isn't valid", func(t *testing.T) {
		h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
		h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
		path := model.NewCursorHooksService().Path()
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
		require.NoError(t, os.WriteFile(path, []byte(`{"hooks":`), 0644))

		h.run(t, "--agent", "cursor", "--event", "stop", "--project")

		assert.Len(t, pendingHookEvents(t), 1)
	})
}

func TestHookIngest_ProjectHookRecordsCloudEvents(t *testing.T) {
	t.Run("a Cursor Cloud Agent's session start", func(t *testing.T) {
		h := setupHookIngest(t, strings.NewReader(`{"session_id":"c1","is_background_agent":true,"composer_mode":"agent"}`))
		h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
		installUserCursorHooks(t, "") // a setup script wrote some; Cloud Agents never run them

		h.run(t, "--agent", "cursor", "--event", "sessionStart", "--project")

		events := pendingHookEvents(t)
		require.Len(t, events, 1)
		assert.Equal(t, agenthook.CloudSignalCursorBackgroundAgent, events[0].Cloud)
	})

	t.Run("SHELLTIME_CLOUD in the environment", func(t *testing.T) {
		h := setupHookIngest(t, strings.NewReader(`{"conversationId":"a1","terminationReason":"completed"}`))
		h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
		installUserHooksFor(t, model.NewAntigravityHooksService().Path(), "agy", agenthook.AntigravityEvents, "")
		hookIngestGetenv = func(k string) string { return map[string]string{"SHELLTIME_CLOUD": "true"}[k] }

		h.run(t, "--agent", "agy", "--event", "Stop", "--project")

		h.assertOnlyReply(t, `{"decision":"allow"}`)
		events := pendingHookEvents(t)
		require.Len(t, events, 1)
		assert.Equal(t, agenthook.AgentAntigravity, events[0].Agent)
		assert.Equal(t, agenthook.CloudSignalEnv, events[0].Cloud)
	})
}

func TestHookIngest_ProjectFlagAfterAUsageError(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorStopPayload))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
	installUserCursorHooks(t, "")
	args := []string{"--bogus", "--agent", "cursor", "--event", "stop", "--project"}
	hookIngestRawArgs = func() []string { return append([]string{"shelltime", "hook-ingest"}, args...) }

	h.run(t, args...)

	h.assertOnlyReply(t, `{}`)
	assert.Empty(t, pendingHookEvents(t), "--project is read from the raw arguments too")
}

func TestUserHooksRecord(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	assert.False(t, userHooksRecord(agenthook.AgentCursor, "stop"), "no hook file")
	assert.False(t, userHooksRecord("codex", "stop"))

	installUserCursorHooks(t, "")
	assert.True(t, userHooksRecord(agenthook.AgentCursor, "stop"))
	assert.True(t, userHooksRecord(agenthook.AgentCursor, "STOP"))
	assert.False(t, userHooksRecord(agenthook.AgentCursor, "preToolUse"), "an event ShellTime doesn't register")
	assert.False(t, userHooksRecord(agenthook.AgentCursor, ""))
	assert.False(t, userHooksRecord(agenthook.AgentAntigravity, "Stop"), "another agent's file")
}

func TestGlobalHooksRecord(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	status := func() model.AgentHooksStatus {
		s, err := model.NewCursorHooksService().Status()
		require.NoError(t, err)
		return s
	}
	assert.False(t, globalHooksRecord(status()), "no hook file")

	installUserCursorHooks(t, "")
	assert.True(t, globalHooksRecord(status()), "an older version's, whose binary is there")
	installUserCursorHooks(t, filepath.Join(t.TempDir(), "shelltime"))
	assert.False(t, globalHooksRecord(status()), "an older version's, whose binary is gone")

	require.NoError(t, model.NewCursorHooksService().Install())
	assert.True(t, globalHooksRecord(status()))
}

func TestHookBinaryExists(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	assert.True(t, hookBinaryExists(exe))
	assert.False(t, hookBinaryExists(filepath.Join(t.TempDir(), "shelltime")))
	assert.False(t, hookBinaryExists(t.TempDir()), "a folder isn't a binary")
	notExecutable := filepath.Join(t.TempDir(), "shelltime")
	require.NoError(t, os.WriteFile(notExecutable, []byte("#!/bin/sh\n"), 0644))
	assert.False(t, hookBinaryExists(notExecutable), "the agent can't run a file that lost its executable bit")
	assert.False(t, hookBinaryExists("sh"), "a project command's PATH name isn't an older version's hook")
}

func TestUserHooksRecord_ChecksTheEventsOwnBinary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	exe, err := os.Executable()
	require.NoError(t, err)
	path := model.NewCursorHooksService().Path()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	data, err := json.Marshal(map[string]any{"version": 1, "hooks": map[string]any{
		"beforeSubmitPrompt": []any{map[string]any{"command": legacyHookCommand(exe, "cursor", "beforeSubmitPrompt")}},
		"stop":               []any{map[string]any{"command": legacyHookCommand(filepath.Join(home, "gone", "shelltime"), "cursor", "stop")}},
	}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0644))

	assert.True(t, userHooksRecord(agenthook.AgentCursor, "beforeSubmitPrompt"))
	assert.False(t, userHooksRecord(agenthook.AgentCursor, "stop"), "the stop hook runs a binary that's gone, whatever beforeSubmitPrompt's runs")
	assert.False(t, userHooksRecord(agenthook.AgentCursor, "postToolUse"), "not registered at all")
}

func TestUserHooksRecord_GlobalHooks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	require.NoError(t, model.NewCursorHooksService().Install())
	for _, event := range agenthook.CursorEvents {
		assert.True(t, userHooksRecord(agenthook.AgentCursor, event), event)
	}
	assert.False(t, userHooksRecord(agenthook.AgentAntigravity, "Stop"), "another agent's file")

	require.NoError(t, model.NewAntigravityHooksService().Install())
	for _, event := range agenthook.AntigravityEvents {
		assert.True(t, userHooksRecord(agenthook.AgentAntigravity, event), event)
	}

	// A disabled group runs nothing
	path := model.NewAntigravityHooksService().Path()
	var root map[string]map[string]any
	require.NoError(t, json.Unmarshal(mustReadFile(t, path), &root))
	root[model.AntigravityGlobalHookGroup]["enabled"] = false
	data, err := json.Marshal(root)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0644))
	assert.False(t, userHooksRecord(agenthook.AgentAntigravity, "Stop"))
}

func TestUserHooksRecord_ProjectCommandsInTheUserFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := model.NewCursorHooksService().Path()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	data, err := json.Marshal(map[string]any{"version": 1, "hooks": map[string]any{
		"stop": []any{map[string]any{"command": model.CursorProjectHookCommand("stop")}},
	}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0644))

	assert.False(t, userHooksRecord(agenthook.AgentCursor, "stop"), "the project hook must not leave the event to itself")
}

func TestHookIngest_ShellCommandWithoutDaemonSavesEvent(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader("cd ~/server && go test ./...\n"))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)

	h.run(t, "--agent", "agy", "--event", "ShellCommand", "--session", "f35305b9", "--exit-code", "1", "--duration-ms", "1520")

	assert.Empty(t, h.stdout.String(), "no agent waits for a reply")
	events := pendingHookEvents(t)
	require.Len(t, events, 1)
	ev := events[0]
	assert.Equal(t, agenthook.AgentAntigravity, ev.Agent)
	assert.Equal(t, vmSession(t), ev.SessionID, "the VM's session: --session is the launcher's id of this one command")
	assert.Equal(t, "f35305b9", ev.Metadata["jules_session_id"])
	assert.Equal(t, agenthook.HookEventShellCommand, ev.HookEventName)
	assert.Equal(t, agenthook.EventToolFailure, ev.EventType)
	assert.Equal(t, "exit status 1", ev.Error)
	assert.Equal(t, agenthook.AntigravityShellTool, ev.ToolName)
	assert.Equal(t, "cd ~/server && go test ./...", ev.Command)
	assert.Equal(t, "/home/antigravity/server", ev.Workspace, "the folder the command ended in")
	assert.Equal(t, int64(1520), ev.DurationMs)
	assert.Equal(t, "2026-11-27T09:00:00Z", ev.Timestamp)
	assert.NotEmpty(t, ev.Hostname)
}

func TestHookIngest_ShellCommandSendsToDaemon(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader("ls -la"))
	socketPath, got := fakeHookDaemon(t, `{"status":"ok"}`)
	trackSocketPath = socketPath

	h.run(t, "--agent", "agy", "--event", "ShellCommand", "--session", "s1")

	assert.Empty(t, h.stdout.String())
	select {
	case msg := <-got:
		assert.Equal(t, daemon.SocketMessageTypeAgentHook, msg.Type)
		raw, err := json.Marshal(msg.Payload)
		require.NoError(t, err)
		var ev agenthook.Event
		require.NoError(t, json.Unmarshal(raw, &ev))
		assert.Equal(t, vmSession(t), ev.SessionID)
		assert.Equal(t, "s1", ev.Metadata["jules_session_id"])
		assert.Equal(t, agenthook.EventToolUse, ev.EventType)
		assert.Equal(t, "ls -la", ev.Command)
		assert.Zero(t, ev.DurationMs, "no --duration-ms, no duration")
		assert.False(t, ev.YieldToUserHooks)
	case <-time.After(2 * time.Second):
		t.Fatal("the daemon got nothing")
	}
	assert.Empty(t, pendingHookEvents(t))
}

// A `shelltime vault set --value=…` an agent ran reaches neither the daemon nor the pending
// file as written
func TestHookIngest_HidesVaultValues(t *testing.T) {
	const cmd = "shelltime vault set --name=X --value=sk-S3CR3T"
	h := setupHookIngest(t, strings.NewReader(cmd))
	socketPath, got := fakeHookDaemon(t, `{"status":"ok"}`)
	trackSocketPath = socketPath
	h.run(t, "--agent", "agy", "--event", "ShellCommand", "--session", "s1")
	select {
	case msg := <-got:
		raw, err := json.Marshal(msg.Payload)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "S3CR3T")
		var ev agenthook.Event
		require.NoError(t, json.Unmarshal(raw, &ev))
		assert.Equal(t, "shelltime vault set --name=X --value='***'", ev.Command)
	case <-time.After(2 * time.Second):
		t.Fatal("the daemon got nothing")
	}

	// Without a daemon: the event saved for it, its tool input included
	h = setupHookIngest(t, strings.NewReader(`{"conversation_id":"c1","hook_event_name":"postToolUse","tool_name":"Shell","tool_input":{"command":"`+cmd+`"},"workspace_roots":["/tmp/x"]}`))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
	h.run(t, "--agent", "cursor", "--event", "postToolUse")
	events := pendingHookEvents(t)
	require.Len(t, events, 1)
	assert.Equal(t, "shelltime vault set --name=X --value='***'", events[0].Command)
	assert.NotEmpty(t, events[0].ToolInput)
	data, err := os.ReadFile(model.GetAgentHooksPendingFilePath())
	require.NoError(t, err)
	assert.NotContains(t, string(data), "S3CR3T")
}

// The launcher gives every command a JULES_SESSION_ID of its own: the commands of a VM, the
// conversation's, are one session
func TestHookIngest_ShellCommandsOfAVMShareASession(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader("ls"))
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)
	h.run(t, "--agent", "agy", "--event", "ShellCommand", "--session", "99f290bd-dea3-48cd-8103-8d75d331310d")
	hookIngestStdin = strings.NewReader("pwd")
	h.run(t, "--agent", "agy", "--event", "ShellCommand", "--session", "b2249bed-328c-4563-b7c4-082e8e915012")

	events := pendingHookEvents(t)
	require.Len(t, events, 2)
	assert.Equal(t, events[0].SessionID, events[1].SessionID)
	assert.Equal(t, vmSession(t), events[0].SessionID)
	assert.Equal(t, "99f290bd-dea3-48cd-8103-8d75d331310d", events[0].Metadata["jules_session_id"])
	assert.Equal(t, "b2249bed-328c-4563-b7c4-082e8e915012", events[1].Metadata["jules_session_id"])
	assert.FileExists(t, filepath.Join(h.home, model.COMMAND_BASE_STORAGE_FOLDER, "agy-remote-session"))
}

func TestHookIngest_ShellCommandRecordsNothingWithoutASession(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader("ls"))

	h.run(t, "--agent", "agy", "--event", "ShellCommand", "--exit-code", "0")

	assert.Empty(t, h.stdout.String())
	assert.Empty(t, pendingHookEvents(t))
	assert.NoFileExists(t, filepath.Join(h.home, model.COMMAND_BASE_STORAGE_FOLDER, "agy-remote-session"),
		"no remote agent ran it: no session made")
}

func TestHookIngest_ShellCommandOfAnotherAgentRecordsNothing(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader("ls"))

	h.run(t, "--agent", "cursor", "--event", "ShellCommand", "--session", "s1")

	assert.Empty(t, h.stdout.String())
	assert.Empty(t, pendingHookEvents(t))
	assert.NoFileExists(t, filepath.Join(h.home, model.COMMAND_BASE_STORAGE_FOLDER, "agy-remote-session"))
}

// vmSession is the session the VM's commands are recorded under.
func vmSession(t *testing.T) string {
	t.Helper()
	id, err := model.AntigravityRemoteSessionID()
	require.NoError(t, err)
	return id
}

func TestHookIngest_ShellCommandWithBadFlagsRecordsNothing(t *testing.T) {
	args := []string{"--agent", "agy", "--event", "ShellCommand", "--session", "s1", "--exit-code", "abc"}
	h := setupHookIngest(t, strings.NewReader("ls"))
	hookIngestRawArgs = func() []string { return append([]string{"shelltime", "hook-ingest"}, args...) }

	h.run(t, args...)

	assert.Empty(t, h.stdout.String(), "not even a hook's reply")
	assert.Empty(t, pendingHookEvents(t))
}

func TestHookIngest_SkipsGrokCompatHookWhenOtelConfigured(t *testing.T) {
	h := setupHookIngest(t, strings.NewReader(cursorPromptPayload))
	origGrokOtel := grokOtelConfigured
	t.Cleanup(func() { grokOtelConfigured = origGrokOtel })

	hookIngestGetenv = func(key string) string {
		if key == "GROK_HOOK_EVENT" {
			return "UserPromptSubmit"
		}
		return ""
	}
	grokOtelConfigured = func(context.Context) bool { return true }

	h.run(t, "--agent", "cursor", "--event", "beforeSubmitPrompt")
	h.assertOnlyReply(t, `{"continue":true}`)
	assert.Empty(t, pendingHookEvents(t), "compat hook must not double-count when Grok OTEL is configured")

	// When Grok OTEL is NOT configured, the compat hook still records normally.
	grokOtelConfigured = func(context.Context) bool { return false }
	hookIngestStdin = strings.NewReader(cursorPromptPayload)
	h.stdout.Reset()
	h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, nil)

	h.run(t, "--agent", "cursor", "--event", "beforeSubmitPrompt")
	h.assertOnlyReply(t, `{"continue":true}`)
	require.Len(t, pendingHookEvents(t), 1)
}

// The compat hook is skipped only when the daemon takes Grok Build's own telemetry; otherwise it
// is the only record of the session.
func TestGrokReportsToDaemon(t *testing.T) {
	on, off := true, false
	tests := []struct {
		name     string
		endpoint string
		otel     *model.AICodeOtel
		readErr  error
		want     bool
	}{
		{name: "received", endpoint: model.AICodeOtelHTTPEndpoint, otel: &model.AICodeOtel{Enabled: &on, HTTPPort: model.DefaultAICodeOtelHTTPPort}, want: true},
		{name: "receiver off", endpoint: model.AICodeOtelHTTPEndpoint, otel: &model.AICodeOtel{Enabled: &off}},
		{name: "receiver not set up", endpoint: model.AICodeOtelHTTPEndpoint},
		{name: "receiver on another port", endpoint: model.AICodeOtelHTTPEndpoint, otel: &model.AICodeOtel{Enabled: &on, HTTPPort: 4318}},
		{name: "grpc receiver", endpoint: model.AICodeOtelEndpoint, otel: &model.AICodeOtel{Enabled: &on}},
		{name: "unreadable config", endpoint: model.AICodeOtelHTTPEndpoint, otel: &model.AICodeOtel{Enabled: &on}, readErr: errors.New("bad config")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := setupHookIngest(t, strings.NewReader(""))
			h.config.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{AICodeOtel: tt.otel}, tt.readErr).Maybe()
			grokHome := t.TempDir()
			t.Setenv("GROK_HOME", grokHome)
			require.NoError(t, os.WriteFile(filepath.Join(grokHome, "config.toml"),
				[]byte("[telemetry]\notel_enabled = true\notel_endpoint = \""+tt.endpoint+"\"\n"), 0644))

			assert.Equal(t, tt.want, grokReportsToDaemon(t.Context()))
		})
	}
}
