package model

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestCollectVaultCaller(t *testing.T) {
	env := VaultCallerEnv{
		Getenv: envOf(map[string]string{
			"CLAUDECODE":             "1",
			"CLAUDE_CODE_SESSION_ID": "sess-123",
			"CLAUDE_CODE_VERSION":    "2.1.42",
			"CLAUDE_CODE_ENTRYPOINT": "cli",
			"GITHUB_ACTIONS":         "true",
			"GITHUB_SERVER_URL":      "https://github.com",
			"GITHUB_REPOSITORY":      "acme/app",
			"GITHUB_RUN_ID":          "42",
			"GITHUB_WORKFLOW":        "deploy",
			"TERM_PROGRAM":           "ghostty",
			"SHELL":                  "/bin/zsh",
			"TMUX":                   "/tmp/tmux-1/default,1,0",
			"SSH_CONNECTION":         "198.51.100.4 51000 10.0.0.2 22",
		}),
		Hostname:  func() (string, error) { return "build-1", nil },
		Getwd:     func() (string, error) { return "/srv/app", nil },
		OSUser:    func() string { return "runner" },
		Processes: func() []string { return []string{"sshd", "zsh", "claude"} },
		Repo:      func(dir string) string { return "https://github.com/acme/app" },
		SysStat:   func() SysStat { return SysStat{OSVersion: "Ubuntu 24.04", Kernel: "6.8.0", Container: "docker"} },
		IsTTY:     func() bool { return true },
	}
	got := CollectVaultCaller(env)
	assert.Equal(t, "build-1", got["hostname"])
	assert.Equal(t, "Ubuntu 24.04", got["osVersion"])
	assert.Equal(t, "6.8.0", got["kernel"])
	assert.Equal(t, "docker", got["container"])
	assert.Equal(t, "runner", got["osUser"])
	assert.Equal(t, "sshd > zsh > claude", got["process"], "outermost first")
	assert.Equal(t, "claude_code", got["agent"])
	assert.Equal(t, "sess-123", got["agentSession"])
	assert.Equal(t, "2.1.42", got["agentVersion"])
	assert.Equal(t, "cli", got["agentEntrypoint"])
	assert.Equal(t, "/srv/app", got["cwd"])
	assert.Equal(t, "https://github.com/acme/app", got["repository"])
	assert.Equal(t, "github_actions", got["ci"])
	assert.Equal(t, "https://github.com/acme/app/actions/runs/42", got["ciRunUrl"])
	assert.Equal(t, "deploy", got["ciWorkflow"])
	assert.Equal(t, "ghostty", got["terminal"])
	assert.Equal(t, "zsh", got["shell"])
	assert.Equal(t, "tmux", got["multiplexer"])
	assert.Equal(t, "true", got["ssh"])
	assert.Equal(t, "198.51.100.4", got["sshFrom"])
	assert.Equal(t, "true", got["tty"])
	assert.NotContains(t, got, "ciJob", "empty values are left out")
	assert.NotEmpty(t, got["os"])
	assert.NotEmpty(t, got["arch"])

	bare := CollectVaultCaller(VaultCallerEnv{Hostname: func() (string, error) { return "", errors.New("no") }})
	assert.NotContains(t, bare, "hostname")
	assert.NotContains(t, bare, "agent")
	assert.NotEmpty(t, bare["os"], "the system is always known")
}

func TestDetectVaultAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// An Antigravity remote agent's session is the VM's, not the launcher's id of one command
	vmSession, err := AntigravityRemoteSessionID()
	require.NoError(t, err)

	cases := []struct {
		name    string
		env     map[string]string
		procs   []string
		agent   string
		session string
	}{
		{"claude code", map[string]string{"CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "s1"}, nil, "claude_code", "s1"},
		{"claude code in the cloud", map[string]string{"CLAUDE_CODE_ENTRYPOINT": "remote", "CLAUDE_CODE_REMOTE_SESSION_ID": "cse_1"}, nil, "claude_code", "cse_1"},
		{"codex", map[string]string{"CODEX_SANDBOX": "seatbelt", "CODEX_THREAD_ID": "t-9"}, nil, "codex", "t-9"},
		{"cursor agent", map[string]string{"CURSOR_AGENT": "1"}, nil, "cursor", ""},
		{"gemini", map[string]string{"GEMINI_CLI": "1"}, nil, "gemini_cli", ""},
		{"antigravity remote", map[string]string{"JULES_SESSION_ID": "j-1"}, nil, "antigravity", vmSession},
		{"by process", nil, []string{"zsh", "codex", "bash"}, "codex", ""},
		{"the nearest agent", nil, []string{"claude", "zsh", "aider"}, "aider", ""},
		{"AI_AGENT convention", map[string]string{"AI_AGENT": "Some-Agent_1-2_agent"}, []string{"zsh"}, "some_agent", ""},
		{"none", map[string]string{"TERM_PROGRAM": "vscode"}, []string{"zsh"}, "", ""},
	}
	for _, tc := range cases {
		agent, session := detectVaultAgent(envOf(tc.env), tc.procs)
		assert.Equal(t, tc.agent, agent, tc.name)
		assert.Equal(t, tc.session, session, tc.name)
	}
}

func TestDetectVaultCI(t *testing.T) {
	for want, env := range map[string]map[string]string{
		"gitlab_ci":       {"GITLAB_CI": "true", "CI_JOB_URL": "https://gitlab.com/j/1"},
		"buildkite":       {"BUILDKITE": "true"},
		"circleci":        {"CIRCLECI": "true"},
		"jenkins":         {"JENKINS_URL": "https://ci"},
		"azure_pipelines": {"TF_BUILD": "True"},
		"ci":              {"CI": "true"},
		"":                {"CI": "false"},
	} {
		got, _ := detectVaultCI(envOf(env))
		assert.Equal(t, want, got, env)
	}
	_, extra := detectVaultCI(envOf(map[string]string{"GITLAB_CI": "true", "CI_JOB_URL": "https://gitlab.com/j/1"}))
	assert.Equal(t, "https://gitlab.com/j/1", extra["ciRunUrl"])
}

func TestDetectTerminal(t *testing.T) {
	assert.Equal(t, "cursor", detectTerminal(envOf(map[string]string{"TERM_PROGRAM": "vscode", "CURSOR_TRACE_ID": "x"})))
	assert.Equal(t, "vscode", detectTerminal(envOf(map[string]string{"TERM_PROGRAM": "vscode"})))
	assert.Equal(t, "iTerm", detectTerminal(envOf(map[string]string{"TERM_PROGRAM": "iTerm.app"})))
	assert.Equal(t, "windows_terminal", detectTerminal(envOf(map[string]string{"WT_SESSION": "1"})))
	assert.Empty(t, detectTerminal(envOf(nil)))
}

func TestParseProcStat(t *testing.T) {
	ppid, name, ok := parseProcStat("1234 (tmux: server (1)) S 77 1234 1234 0 -1")
	require.True(t, ok)
	assert.Equal(t, 77, ppid)
	assert.Equal(t, "tmux: server (1)", name, "a name with spaces and parentheses")
	_, _, ok = parseProcStat("garbage")
	assert.False(t, ok)
}

func TestParsePSTable(t *testing.T) {
	table := parsePSTable([]byte("  1     0 /sbin/launchd\n 501     1 /Applications/Ghostty.app/Contents/MacOS/ghostty\n 777   501 -zsh\n 900   777 /opt/homebrew/bin/claude code\nbad line\n"))
	assert.Equal(t, psEntry{ppid: 0, name: "launchd"}, table[1])
	assert.Equal(t, psEntry{ppid: 501, name: "-zsh"}, table[777])
	assert.Equal(t, "claude code", table[900].name, "a path is cut to its base name")
	assert.Len(t, table, 4)
}

func TestEncodeVaultCaller(t *testing.T) {
	assert.Empty(t, EncodeVaultCaller(nil))
	enc := EncodeVaultCaller(map[string]string{"agent": "codex", "cwd": "/srv"})
	assert.NotContains(t, enc, "=", "unpadded")
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	require.NoError(t, err)
	var got map[string]string
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, map[string]string{"agent": "codex", "cwd": "/srv"}, got)

	big := map[string]string{"agent": "codex", "process": strings.Repeat("p", 1024), "cwd": strings.Repeat("c", 1024), "repository": strings.Repeat("r", 512)}
	for i := 0; i < 20; i++ {
		big["k"+strings.Repeat("x", i)] = strings.Repeat("v", 256)
	}
	enc = EncodeVaultCaller(big)
	require.NotEmpty(t, enc)
	assert.LessOrEqual(t, len(enc), vaultCallerHeaderMax)
	raw, err = base64.RawURLEncoding.DecodeString(enc)
	require.NoError(t, err)
	got = nil
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, "codex", got["agent"], "the agent stays")
	assert.NotContains(t, got, "process", "long keys go first")
	assert.Len(t, big["process"], 1024, "the caller's map is left as it was")

	// Still too long once the listed keys are gone: the longest others go, the core keys stay
	crowded := map[string]string{"agent": "codex", "hostname": "ci-runner", "os": "linux", "osUser": "runner"}
	for i := 0; i < 40; i++ {
		crowded[fmt.Sprintf("ci%02d", i)] = strings.Repeat("v", 250)
	}
	enc = EncodeVaultCaller(crowded)
	require.NotEmpty(t, enc, "a partial header rather than none")
	assert.LessOrEqual(t, len(enc), vaultCallerHeaderMax)
	raw, err = base64.RawURLEncoding.DecodeString(enc)
	require.NoError(t, err)
	got = nil
	require.NoError(t, json.Unmarshal(raw, &got))
	for _, k := range []string{"agent", "hostname", "os", "osUser"} {
		assert.Equal(t, crowded[k], got[k], k)
	}
	assert.Less(t, len(got), len(crowded))
	assert.Equal(t, enc, EncodeVaultCaller(crowded), "the same header every time")
}

func TestClipCallerValue(t *testing.T) {
	assert.Equal(t, "ab", clipCallerValue(" a\x00b\n", 10))
	assert.Equal(t, "日", clipCallerValue("日本", 4))
}

func TestVaultClientValue(t *testing.T) {
	orig := commitID
	t.Cleanup(func() { commitID = orig })
	commitID = "0.1.205"
	assert.Equal(t, "cli/0.1.205", VaultClientValue())
	commitID = ""
	assert.Equal(t, "cli/dev", VaultClientValue())
}

func TestVaultRequestHeaders(t *testing.T) {
	h := VaultRequestHeaders(context.Background())
	assert.True(t, strings.HasPrefix(h[VaultClientHeader], "cli/"))
	raw, err := base64.RawURLEncoding.DecodeString(h[VaultCallerHeader])
	require.NoError(t, err)
	var got map[string]string
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.NotEmpty(t, got["os"])
}
