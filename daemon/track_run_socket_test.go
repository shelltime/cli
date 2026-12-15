package daemon

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The daemon acknowledges a track_run message once it queued it, and SendTrackRun takes that
// as delivered. A daemon from before it closes the connection without an answer, which
// SendTrackRun reports as ErrTrackRunUnsupported so the CLI sends the halves instead.
func TestSendTrackRun(t *testing.T) {
	sockDir, err := os.MkdirTemp("", "st-run")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(sockDir) })

	pre := model.Command{Shell: "fish", SessionID: 1, Command: "ls", Username: "u", Time: time.Now().Add(-time.Second)}
	post := pre
	post.Time = time.Now()

	t.Run("queued and acknowledged", func(t *testing.T) {
		ch := NewGoChannel(PubSubConfig{}, nil)
		t.Cleanup(func() { ch.Close() })
		msgs, err := ch.Subscribe(context.Background(), PubSubTopic)
		require.NoError(t, err)
		sockPath := filepath.Join(sockDir, "new.sock")
		handler := NewSocketHandler(&model.ShellTimeConfig{SocketPath: sockPath}, ch)
		require.NoError(t, handler.Start())
		t.Cleanup(handler.Stop)

		require.NoError(t, SendTrackRun(context.Background(), sockPath, pre, post, time.Now(), time.Now()))
		select {
		case m := <-msgs:
			var got SocketMessage
			require.NoError(t, unmarshalSocketMessage(m.Payload, &got))
			assert.Equal(t, SocketMessageTypeTrackRun, got.Type)
			m.Ack()
		case <-time.After(2 * time.Second):
			t.Fatal("the track_run message was not queued")
		}
	})

	t.Run("a daemon from before track_run", func(t *testing.T) {
		sockPath := filepath.Join(sockDir, "old.sock")
		ln, err := net.Listen("unix", sockPath)
		require.NoError(t, err)
		t.Cleanup(func() { ln.Close() })
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			var msg SocketMessage
			_ = decodeSocketMessage(conn, &msg)
			conn.Close()
		}()
		assert.ErrorIs(t, SendTrackRun(context.Background(), sockPath, pre, post, time.Now(), time.Now()), ErrTrackRunUnsupported)
	})

	t.Run("an answer it can't read is taken as delivered", func(t *testing.T) {
		sockPath := filepath.Join(sockDir, "garbled.sock")
		ln, err := net.Listen("unix", sockPath)
		require.NoError(t, err)
		t.Cleanup(func() { ln.Close() })
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			var msg SocketMessage
			_ = decodeSocketMessage(conn, &msg)
			_, _ = conn.Write([]byte("not json\n"))
			conn.Close()
		}()
		assert.NoError(t, SendTrackRun(context.Background(), sockPath, pre, post, time.Now(), time.Now()))
	})

	t.Run("a command it couldn't queue is answered as failed", func(t *testing.T) {
		ch := NewGoChannel(PubSubConfig{}, nil)
		sockPath := filepath.Join(sockDir, "closed.sock")
		handler := NewSocketHandler(&model.ShellTimeConfig{SocketPath: sockPath}, ch)
		require.NoError(t, handler.Start())
		t.Cleanup(handler.Stop)
		require.NoError(t, ch.Close()) // Publish fails from here on

		err := SendTrackRun(context.Background(), sockPath, pre, post, time.Now(), time.Now())
		require.Error(t, err, "the CLI must save the command itself")
		assert.NotErrorIs(t, err, ErrTrackRunUnsupported, "it must not be sent again as halves")
	})
}
