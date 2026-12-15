package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingPublisher keeps what the flush timer publishes.
type recordingPublisher struct {
	mu   sync.Mutex
	msgs []SocketMessage
	got  chan struct{}
}

func newRecordingPublisher() *recordingPublisher {
	return &recordingPublisher{got: make(chan struct{}, 16)}
}

func (p *recordingPublisher) Publish(topic string, messages ...*message.Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range messages {
		var sm SocketMessage
		if err := json.Unmarshal(m.Payload, &sm); err != nil {
			return err
		}
		p.msgs = append(p.msgs, sm)
		p.got <- struct{}{}
	}
	return nil
}

func (p *recordingPublisher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.msgs)
}

// withTrackFlusher gives a test its own flush timer and short delays.
func withTrackFlusher(t *testing.T, pub trackFlushPublisher) *trackFlushTimer {
	t.Helper()
	prev, prevMin := trackFlusher, minTrackFlushDelay
	minTrackFlushDelay = time.Millisecond
	StartTrackFlushTimer(pub)
	flusher := trackFlusher
	t.Cleanup(func() {
		flusher.stop()
		trackFlusher, minTrackFlushDelay = prev, prevMin
	})
	return flusher
}

// withTrackHandlers swaps in a store and config for the track handlers.
func withTrackHandlers(t *testing.T, store model.CommandStore, cfg model.ShellTimeConfig) {
	t.Helper()
	prevStore, prevConfig := commandStore, stConfig
	commandStore, stConfig = store, fakeConfigService{cfg: cfg}
	t.Cleanup(func() { commandStore, stConfig = prevStore, prevConfig })
}

// countingServer counts the track uploads it gets.
func countingServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var uploads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	return server, &uploads
}

func trackPost(t *testing.T, store *fakeCommandStore, name string, recorded time.Time) {
	t.Helper()
	cmd := model.Command{Shell: "zsh", SessionID: 1, Command: name, Username: "u", Time: recorded}
	require.NoError(t, store.SavePre(context.Background(), cmd, recorded))
	payload := TrackEventPayload{Command: cmd, RecordingTimeNano: recorded.UnixNano()}
	require.NoError(t, handlePubSubTrackPost(context.Background(), payload))
}

func TestTrackFlushTimer_FiresOnceAndPublishesAFlush(t *testing.T) {
	pub := newRecordingPublisher()
	flusher := withTrackFlusher(t, pub)

	flusher.arm(20 * time.Millisecond)
	select {
	case <-pub.got:
	case <-time.After(2 * time.Second):
		t.Fatal("the timer never published")
	}
	assert.Equal(t, SocketMessageTypeTrackFlush, pub.msgs[0].Type)
	_, armed := flusher.armed()
	assert.False(t, armed, "a fired timer is spent")

	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 1, pub.count(), "it fires once")
}

func TestTrackFlushTimer_KeepsTheEarlierDue(t *testing.T) {
	flusher := withTrackFlusher(t, newRecordingPublisher())

	flusher.arm(time.Hour)
	early, _ := flusher.armed()
	flusher.arm(2 * time.Hour)
	due, _ := flusher.armed()
	assert.Equal(t, early, due, "a later due time doesn't push the flush back")

	flusher.arm(time.Minute)
	due, _ = flusher.armed()
	assert.True(t, due.Before(early), "an earlier due time replaces it")
}

func TestTrackFlushTimer_DisarmAndStopPostNothing(t *testing.T) {
	pub := newRecordingPublisher()
	flusher := withTrackFlusher(t, pub)

	flusher.arm(20 * time.Millisecond)
	flusher.disarm()
	flusher.stop()
	flusher.arm(20 * time.Millisecond)
	_, armed := flusher.armed()
	assert.False(t, armed, "a stopped timer isn't armed again")

	time.Sleep(80 * time.Millisecond)
	assert.Equal(t, 0, pub.count())
}

func TestTrackFlushTimer_NilIsANoOp(t *testing.T) {
	var flusher *trackFlushTimer
	assert.NotPanics(t, func() {
		flusher.arm(time.Second)
		flusher.disarm()
		flusher.stop()
	})
}

// A command below flushCount isn't sent at once, but the timer is armed for when it will
// have waited the flush interval.
func TestTrackPost_BelowFlushCountArmsTheTimer(t *testing.T) {
	server, uploads := countingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	before := time.Now()
	trackPost(t, store, "ls", before)

	assert.Equal(t, int32(0), uploads.Load())
	due, armed := flusher.armed()
	require.True(t, armed)
	assert.WithinDuration(t, before.Add(30*time.Second), due, 2*time.Second)
}

// Without a token nothing could be uploaded, so nothing is armed.
func TestTrackPost_NoTokenArmsNothing(t *testing.T) {
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{FlushCount: 10})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	trackPost(t, store, "ls", time.Now())

	_, armed := flusher.armed()
	assert.False(t, armed)
}

// A command that has waited the interval goes with the next one, also when the timer was
// lost (the daemon restarted in between).
func TestTrackPost_SendsWhenTheOldestWaitedTheInterval(t *testing.T) {
	server, uploads := countingServer(t)
	now := time.Now()
	store := &fakeCommandStore{cursor: now.Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	old := model.Command{Shell: "zsh", SessionID: 1, Command: "git status", Username: "u", Time: now.Add(-time.Minute)}
	require.NoError(t, store.SavePre(context.Background(), old, old.Time))
	require.NoError(t, store.SavePost(context.Background(), old, 0, old.Time))

	trackPost(t, store, "ls", now)

	assert.Equal(t, int32(1), uploads.Load())
	assert.Equal(t, 1, store.cursorSetCalls)
	assert.Equal(t, 1, store.pruneCalls)
	_, armed := flusher.armed()
	assert.False(t, armed)
}

// The flush the timer posts sends what is pending, however few, and disarms it.
func TestTrackFlush_SendsBelowFlushCount(t *testing.T) {
	server, uploads := countingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	trackPost(t, store, "ls", time.Now())
	require.Equal(t, int32(0), uploads.Load())

	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	assert.Equal(t, int32(1), uploads.Load())
	assert.Equal(t, 1, store.cursorSetCalls)
	_, armed := flusher.armed()
	assert.False(t, armed)

	// Nothing left: a second flush sends nothing
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	assert.Equal(t, int32(1), uploads.Load())
}

// End to end through the daemon's channel and processor: one command below flushCount
// reaches the server once the flush interval has passed, with no other command after it.
func TestTrackFlush_ThroughTheProcessor(t *testing.T) {
	server, uploads := countingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 5})

	pubsub := NewGoChannel(PubSubConfig{}, nil)
	msgs, err := pubsub.Subscribe(context.Background(), PubSubTopic)
	require.NoError(t, err)
	done := startTopicProcessor(msgs)
	t.Cleanup(func() {
		require.NoError(t, pubsub.Close())
		<-done
	})
	withTrackFlusher(t, pubsub)

	// Recorded 4.9 s ago, so the 5 s interval ends in about 100 ms. The post goes through
	// the channel like the socket's, so only the processor touches the store.
	recorded := time.Now().Add(-4900 * time.Millisecond)
	cmd := model.Command{Shell: "zsh", SessionID: 1, Command: "ls", Username: "u", Time: recorded}
	require.NoError(t, store.SavePre(context.Background(), cmd, recorded))
	buf, err := json.Marshal(SocketMessage{
		Type:    SocketMessageTypeTrackPost,
		Payload: TrackEventPayload{Command: cmd, RecordingTimeNano: recorded.UnixNano()},
	})
	require.NoError(t, err)
	require.NoError(t, pubsub.Publish(PubSubTopic, message.NewMessage("post", buf)))

	require.Eventually(t, func() bool { return uploads.Load() == 1 }, 3*time.Second, 10*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, int32(1), uploads.Load(), "uploaded once")
}
