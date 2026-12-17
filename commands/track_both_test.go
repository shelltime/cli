package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

// trackListener is a daemon socket that records each message. One that knows track_run
// acknowledges it; one from before closes the connection without an answer.
func trackListener(t *testing.T, knowsTrackRun bool) <-chan daemon.SocketMessage {
	t.Helper()
	sockDir, err := os.MkdirTemp("", "st-both")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "s.sock")
	ln, err := net.Listen("unix", sockPath)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	orig := trackSocketPath
	trackSocketPath = sockPath
	t.Cleanup(func() { trackSocketPath = orig })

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
				if knowsTrackRun && msg.Type == daemon.SocketMessageTypeTrackRun {
					json.NewEncoder(conn).Encode(map[string]string{"status": "ok"})
				}
			}
			conn.Close()
		}
	}()
	return got
}

func receive(t *testing.T, got <-chan daemon.SocketMessage, n int) []daemon.SocketMessage {
	t.Helper()
	var msgs []daemon.SocketMessage
	for len(msgs) < n {
		select {
		case msg := <-got:
			msgs = append(msgs, msg)
		case <-time.After(2 * time.Second):
			t.Fatalf("got %d of %d messages", len(msgs), n)
		}
	}
	select {
	case msg := <-got:
		t.Fatalf("unexpected message %s", msg.Type)
	case <-time.After(100 * time.Millisecond):
	}
	return msgs
}

func runTrackBoth(t *testing.T, end time.Time) {
	t.Helper()
	app := &cli.Command{Name: "t", Commands: []*cli.Command{TrackCommand}}
	require.NoError(t, app.Run(context.Background(), []string{"t", "track", "-s=bash", "-id=42", "-cmd=shelltime vault set K --value=hunter2",
		"-p=both", "-r=3", "--ppid=7", "--end-us=" + strconv.FormatInt(end.UnixMicro(), 10), "--duration=1500000us"}))
}

func assertFinishedCommand(t *testing.T, pre, post model.Command, preRecorded, postRecorded, end time.Time) {
	t.Helper()
	assert.True(t, pre.Time.Equal(end.Add(-1500*time.Millisecond)), "pre time %s", pre.Time)
	assert.True(t, post.Time.Equal(end), "post time %s", post.Time)
	assert.Equal(t, 3, post.Result)
	assert.Equal(t, 7, post.PPID)
	assert.Equal(t, int64(42), post.SessionID)
	assert.Equal(t, pre.GetUniqueKey(), post.GetUniqueKey())
	assert.NotContains(t, pre.Command, "hunter2")
	assert.NotContains(t, post.Command, "hunter2")
	assert.True(t, postRecorded.After(preRecorded), "the post is recorded after its pre")
}

// The bash and fish hooks send a finished command with one `track -p=both` in the
// background. The daemon gets its pre and post in one track_run message, at the times the
// shell took.
func TestTrackBothSendsOneTrackRunToTheDaemon(t *testing.T) {
	x3SetupTrack(t)
	got := trackListener(t, true)
	end := time.Date(2026, 12, 15, 8, 0, 0, 123456000, time.UTC)
	runTrackBoth(t, end)

	msgs := receive(t, got, 1)
	require.Equal(t, daemon.SocketMessageTypeTrackRun, msgs[0].Type)
	raw, err := json.Marshal(msgs[0].Payload)
	require.NoError(t, err)
	var run daemon.TrackRunPayload
	require.NoError(t, json.Unmarshal(raw, &run))
	assertFinishedCommand(t, run.Pre.Command, run.Post.Command,
		time.Unix(0, run.Pre.RecordingTimeNano), time.Unix(0, run.Post.RecordingTimeNano), end)
}

// A daemon from before track_run gets the pre, then the post.
func TestTrackBothSendsTheHalvesToAnOlderDaemon(t *testing.T) {
	x3SetupTrack(t)
	got := trackListener(t, false)
	end := time.Date(2026, 12, 15, 8, 0, 0, 123456000, time.UTC)
	runTrackBoth(t, end)

	msgs := receive(t, got, 3)
	assert.Equal(t, daemon.SocketMessageTypeTrackRun, msgs[0].Type)
	assert.Equal(t, daemon.SocketMessageTypeTrackPre, msgs[1].Type)
	assert.Equal(t, daemon.SocketMessageTypeTrackPost, msgs[2].Type)
	pre, preRecorded := decodeTrackPayload(t, msgs[1])
	post, postRecorded := decodeTrackPayload(t, msgs[2])
	assertFinishedCommand(t, pre, post, preRecorded, postRecorded, end)
}

// Without a daemon, a finished command goes to the local store as a pair the sync uploads.
func TestTrackBothSavesAPairLocally(t *testing.T) {
	_, mc := x3SetupTrack(t)
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		SocketPath: x3UnreadySocket(t),
	}, nil)

	app := &cli.Command{Name: "t", Commands: []*cli.Command{TrackCommand}}
	require.NoError(t, app.Run(context.Background(), []string{"t", "track", "-s=fish", "-id=9", "-cmd=make test", "-p=both", "-r=1", "--duration=42ms"}))

	pre := readStoreLines(t, "pre.txt")
	post := readStoreLines(t, "post.txt")
	require.Len(t, pre, 1)
	require.Len(t, post, 1)
	assert.Equal(t, "make test", pre[0].Command)
	assert.Equal(t, 1, post[0].Result)
	assert.Equal(t, 42*time.Millisecond, post[0].Time.Sub(pre[0].Time))
}

// A negative duration (the clock stepped back while the command ran) starts the command
// when it ended.
func TestTrackTimesClampsANegativeDuration(t *testing.T) {
	app := &cli.Command{Name: "t", Commands: []*cli.Command{{
		Name:  "track",
		Flags: TrackCommand.Flags,
		Action: func(ctx context.Context, c *cli.Command) error {
			now := time.Now()
			start, end := trackTimes(ctx, c, now)
			assert.Equal(t, now, end)
			assert.Equal(t, now, start)
			return nil
		},
	}}}
	require.NoError(t, app.Run(context.Background(), []string{"t", "track", "-p=both", "--duration=-5ms"}))
}

func decodeTrackPayload(t *testing.T, msg daemon.SocketMessage) (model.Command, time.Time) {
	t.Helper()
	raw, err := json.Marshal(msg.Payload)
	require.NoError(t, err)
	var ev daemon.TrackEventPayload
	require.NoError(t, json.Unmarshal(raw, &ev))
	return ev.Command, time.Unix(0, ev.RecordingTimeNano)
}

func readStoreLines(t *testing.T, name string) []model.Command {
	t.Helper()
	f, err := os.Open(filepath.Join(model.GetCommandsStoragePath(), name))
	require.NoError(t, err)
	defer f.Close()
	var cmds []model.Command
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var cmd model.Command
		_, err := cmd.FromLineBytes([]byte(line))
		require.NoError(t, err)
		cmds = append(cmds, cmd)
	}
	return cmds
}

// An older daemon took the pre and then went away before the post. The command is not
// saved locally as well: the daemon would upload a pre, the local store a pair, and the
// command would be recorded twice.
func TestTrackBothDoesNotSaveAPairAnOlderDaemonHalfTook(t *testing.T) {
	x3SetupTrack(t)
	sockDir, err := os.MkdirTemp("", "st-both")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "s.sock")
	ln, err := net.Listen("unix", sockPath)
	require.NoError(t, err)
	orig := trackSocketPath
	trackSocketPath = sockPath
	t.Cleanup(func() { trackSocketPath = orig })

	got := make(chan daemon.SocketMessageType, 4)
	go func() {
		defer ln.Close() // removes the socket, so the post finds no daemon
		for range 2 {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			var msg daemon.SocketMessage
			if json.NewDecoder(conn).Decode(&msg) == nil {
				got <- msg.Type
			}
			conn.Close()
		}
	}()

	runTrackBoth(t, time.Now())

	assert.Equal(t, daemon.SocketMessageTypeTrackRun, <-got)
	assert.Equal(t, daemon.SocketMessageTypeTrackPre, <-got)
	for _, name := range []string{"pre.txt", "post.txt"} {
		_, err := os.Stat(filepath.Join(model.GetCommandsStoragePath(), name))
		assert.ErrorIs(t, err, os.ErrNotExist, name)
	}
}
