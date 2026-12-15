package daemon

import (
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Records each call in $SHELLTIME_LOG instead of tracking anything.
const zshShelltimeStub = `#!/bin/sh
printf '%s\n' "$*" >> "$SHELLTIME_LOG"
`

// Runs commands through the hook the way zsh does at a prompt, with the hook's socket pointed
// at the test's listener ($2). The last pair runs after the socket is gone.
const zshHookScript = `source "$1" || exit 1
_SHELLTIME_SOCKET=$2
SESSION_ID=20261215010203
preexec $'echo "a\\b"\there\nnext ✓ 日本'
(exit 3); precmd
preexec 'shelltime vault set API_KEY --value=secret'
precmd
rm -f -- "$2"
preexec 'ls'
precmd
`

// The zsh hook writes track events to the daemon itself instead of starting `shelltime track`.
// What the daemon reads must be what track would have sent, and every case the hook can't
// handle must still reach track.
func TestZshHookSendsTrackEventsToTheSocket(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh is not installed")
	}
	if exec.Command(zsh, "-c", "zmodload zsh/net/socket && zmodload zsh/datetime").Run() != nil {
		t.Skip("zsh has no socket or datetime module")
	}

	// A short path: unix socket paths are limited to about 100 bytes.
	sockDir, err := os.MkdirTemp("", "st-zsh")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "s.sock")
	ln, err := net.Listen("unix", sockPath)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })

	var (
		mu       sync.Mutex
		received [][]byte
		wg       sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			b, _ := io.ReadAll(conn)
			conn.Close()
			mu.Lock()
			received = append(received, b)
			mu.Unlock()
		}
	}()

	hookPath := filepath.Join(t.TempDir(), "zsh.zsh")
	require.NoError(t, os.WriteFile(hookPath, model.EmbeddedZshHook, 0644))
	binDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "shelltime"), []byte(zshShelltimeStub), 0755))
	logPath := filepath.Join(t.TempDir(), "shelltime.log")

	before := time.Now()
	cmd := exec.Command(zsh, "-f", "-c", zshHookScript, "zsh", hookPath, sockPath)
	cmd.Env = []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"USER=tester",
		"TZ=Asia/Shanghai",
		"SHELLTIME_LOG=" + logPath,
	}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	after := time.Now()
	ln.Close()
	wg.Wait()

	hostname, err := os.Hostname()
	require.NoError(t, err)

	require.Len(t, received, 2, "only the first command goes through the socket")
	wantTypes := []SocketMessageType{SocketMessageTypeTrackPre, SocketMessageTypeTrackPost}
	for i, raw := range received {
		var msg SocketMessage
		require.NoError(t, unmarshalSocketMessage(raw, &msg), string(raw))
		assert.Equal(t, wantTypes[i], msg.Type)
		got, recordingTime, err := parseTrackEvent(msg.Payload)
		require.NoError(t, err, string(raw))

		assert.Equal(t, "zsh", got.Shell)
		assert.Equal(t, int64(20261215010203), got.SessionID)
		assert.Equal(t, "echo \"a\\b\"\there\nnext ✓ 日本", got.Command)
		assert.Equal(t, hostname, got.Hostname)
		assert.Equal(t, "tester", got.Username)
		assert.Equal(t, model.CommandPhase(model.CommandPhasePre), got.Phase)
		assert.Positive(t, got.PPID)
		require.NotNil(t, got.ViaSSH)
		assert.False(t, *got.ViaSSH)
		assert.WithinRange(t, got.Time, before.Add(-time.Second), after)
		assert.WithinRange(t, recordingTime, before.Add(-time.Second), after)
		assert.WithinDuration(t, got.Time, recordingTime, time.Millisecond)
		_, offset := got.Time.Zone()
		assert.Equal(t, 8*3600, offset, "the time carries the shell's zone")
		if i == 1 {
			assert.Equal(t, 3, got.Result)
		} else {
			assert.Equal(t, 0, got.Result)
		}
	}

	logged, err := os.ReadFile(logPath)
	require.NoError(t, err)
	var tracks []string
	for _, line := range strings.Split(strings.TrimSpace(string(logged)), "\n") {
		if strings.HasPrefix(line, "track ") {
			tracks = append(tracks, line)
		}
	}
	require.Len(t, tracks, 4, "the vault line and the commands after the socket is gone go to track:\n%s", logged)
	assert.Contains(t, tracks[0], "-p=pre")
	assert.Contains(t, tracks[0], "vault set API_KEY")
	assert.Contains(t, tracks[1], "-p=post")
	assert.Contains(t, tracks[2], "-cmd=ls -p=pre")
	assert.Contains(t, tracks[3], "-cmd=ls -p=post")
}

// A vault value reaches the store hidden even from a sender that didn't hide it.
func TestParseTrackEventHidesVaultValues(t *testing.T) {
	got, _, err := parseTrackEvent(map[string]any{
		"command": map[string]any{"cmd": "shelltime vault set K --value=secret"},
	})
	require.NoError(t, err)
	assert.NotContains(t, got.Command, "secret")
}
