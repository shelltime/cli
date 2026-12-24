package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// scopeRefusingServer answers every request the way the server does for a token without scope.
func scopeRefusingServer(t *testing.T, scope string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":403,"error":"no","reason":"insufficient_scope","scope":"` + scope + `"}`))
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

// Commands the token may not send are dropped: nothing is saved for later, the batch isn't
// redelivered, and the server isn't taken for one that is down.
func TestHandlePubSubSync_DropsWhatTheTokenMayNotSend(t *testing.T) {
	server, requests := scopeRefusingServer(t, "commands:write")
	cb := &fakeDaemonCB{open: false}
	withCircuitBreaker(t, cb)
	syncConfigFor(t, server.URL)

	payload := model.PostTrackArgs{CursorID: time.Now().UnixNano(), Data: []model.TrackingData{{Command: "ls"}}}
	require.NoError(t, handlePubSubSync(context.Background(), payload))
	assert.Equal(t, int32(1), requests.Load())
	assert.Empty(t, cb.savedPayloads)
	assert.Zero(t, cb.failureCount.Load())
}

// The command store moves on, so the same commands aren't asked about again and again.
func TestTrackFlush_MovesPastWhatTheTokenMayNotSend(t *testing.T) {
	server, requests := scopeRefusingServer(t, "commands:write")
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())
	pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))

	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	assert.Equal(t, int32(1), requests.Load())
	assert.Equal(t, 1, store.cursorSetCalls)
	_, armed := flusher.armed()
	assert.False(t, armed, "nothing left to retry")
}

func TestHandlePubSubHeartbeat_DropsWhatTheTokenMayNotSend(t *testing.T) {
	server, requests := scopeRefusingServer(t, "editor:write")
	mockCS := model.NewMockConfigService(t)
	mockCS.On("ReadConfigFile", mock.Anything, mock.Anything).
		Return(model.ShellTimeConfig{Token: "tok", APIEndpoint: server.URL}, nil)
	withStConfig(t, mockCS)
	home := t.TempDir()
	t.Setenv("HOME", home)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".shelltime"), 0o755))

	payload := model.HeartbeatPayload{Heartbeats: []model.HeartbeatData{{HeartbeatID: "hb", Entity: "f.go", Time: 2}}}
	require.NoError(t, handlePubSubHeartbeat(context.Background(), payload))
	assert.Equal(t, int32(1), requests.Load())
	assert.NoFileExists(t, filepath.Join(home, ".shelltime", "coding-heartbeat.data.log"))
}

// Heartbeats saved while the server was away are dropped too, once it says the token may not
// send them.
func TestResendHeartbeats_DoneWithWhatTheTokenMayNotSend(t *testing.T) {
	server, _ := scopeRefusingServer(t, "editor:write")
	payload := model.HeartbeatPayload{Heartbeats: []model.HeartbeatData{{HeartbeatID: "hb", Entity: "f.go", Time: 2}}}
	assert.True(t, resendHeartbeats(context.Background(), d2trackingConfig(server.URL), payload))
}
