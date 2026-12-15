package daemon

import (
	"context"
	"encoding/json"
	"errors"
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

// withTrackFlusher gives a test its own flush timer and short delays. The start's look
// at the store is put off by startup; tests that don't check it pass 0 to drop it.
func withTrackFlusherStartup(t *testing.T, pub trackFlushPublisher, startup time.Duration) *trackFlushTimer {
	t.Helper()
	prev, prevMin, prevStartup := trackFlusher, minTrackFlushDelay, startupTrackFlushDelay
	minTrackFlushDelay = time.Millisecond
	startupTrackFlushDelay = startup
	if startup == 0 {
		// Far enough out that it can't fire before the disarm below
		startupTrackFlushDelay = time.Hour
	}
	StartTrackFlushTimer(pub)
	flusher := trackFlusher
	if startup == 0 {
		flusher.disarm()
	}
	t.Cleanup(func() {
		flusher.stop()
		trackFlusher, minTrackFlushDelay, startupTrackFlushDelay = prev, prevMin, prevStartup
	})
	return flusher
}

func withTrackFlusher(t *testing.T, pub trackFlushPublisher) *trackFlushTimer {
	t.Helper()
	return withTrackFlusherStartup(t, pub, 0)
}

// failingServer answers every upload with a 500 and counts them.
func failingServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var uploads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	return server, &uploads
}

// pendingCommand stores a finished command recorded at recorded, as an earlier post did.
func pendingCommand(t *testing.T, store *fakeCommandStore, name string, recorded time.Time) {
	t.Helper()
	cmd := model.Command{Shell: "zsh", SessionID: 1, Command: name, Username: "u", Time: recorded}
	require.NoError(t, store.SavePre(context.Background(), cmd, recorded))
	require.NoError(t, store.SavePost(context.Background(), cmd, 0, recorded))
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

// Without a token nothing is sent, but the timer looks again within the flush interval,
// so commands typed before signing in go once the token is there, without another
// command. Commands typed meanwhile neither push it out nor grow the retry backoff.
func TestTrackPost_NoTokenArmsTheInterval(t *testing.T) {
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	start := time.Now()
	for _, name := range []string{"ls", "pwd", "git status", "make", "go test", "cd"} {
		trackPost(t, store, name, time.Now())
	}

	assert.Equal(t, 0, store.cursorSetCalls)
	due, armed := flusher.armed()
	require.True(t, armed, "the timer looks again for a token")
	assert.WithinDuration(t, start.Add(30*time.Second), due, 2*time.Second)

	// The timer's own look, still signed out, waits the interval again, not longer
	flusher.disarmTimerOnly()
	again := time.Now()
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	due, _ = flusher.armed()
	assert.WithinDuration(t, again.Add(30*time.Second), due, 2*time.Second)
}

// A flush by count alone (negative interval) has no timer, signed out too.
func TestTrackPost_NoTokenCountOnlyArmsNothing(t *testing.T) {
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{FlushCount: 10, FlushInterval: -1})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	trackPost(t, store, "ls", time.Now())

	_, armed := flusher.armed()
	assert.False(t, armed)
}

// A store that can't be read leaves the timer armed, so the timer's flush is tried again
// even when no other command comes.
func TestTrackFlush_StoreReadErrorArmsARetry(t *testing.T) {
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour), readErr: errors.New("store busy")}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())
	pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))

	start := time.Now()
	require.NoError(t, handlePubSubTrackFlush(context.Background()), "acked: a nack would redeliver it at once")
	due, armed := flusher.armed()
	require.True(t, armed)
	assert.WithinDuration(t, start.Add(30*time.Second), due, 2*time.Second)
}

// A track_post whose upload can't read the store is acked: a nack would have the channel
// run SavePost again for each redelivery.
func TestTrackPost_StoreReadErrorIsAcked(t *testing.T) {
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour), readErr: errors.New("store busy")}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	trackPost(t, store, "ls", time.Now())

	assert.Len(t, store.post, 1)
	_, armed := flusher.armed()
	assert.True(t, armed)
}

// The daemon started before sign-in: once the config has a token, the timer's flush
// sends what was typed before it.
func TestTrackFlush_SendsAfterSignIn(t *testing.T) {
	server, uploads := countingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	require.Equal(t, int32(0), uploads.Load())
	_, armed := flusher.armed()
	require.True(t, armed)

	// Signed in: the next flush reads the token from the config
	stConfig = fakeConfigService{cfg: model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30}}
	flusher.disarmTimerOnly()
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	assert.Equal(t, int32(1), uploads.Load())
	assert.Equal(t, 1, store.cursorSetCalls)
	_, armed = flusher.armed()
	assert.False(t, armed)
}

type failingConfigService struct{}

func (failingConfigService) ReadConfigFile(ctx context.Context, opts ...model.ReadConfigOption) (model.ShellTimeConfig, error) {
	return model.ShellTimeConfig{}, errors.New("config unreadable")
}

// A config that can't be read acks the flush (a nack would redeliver it at once) and
// looks again later.
func TestTrackFlush_ConfigErrorArmsARetry(t *testing.T) {
	prev := stConfig
	stConfig = failingConfigService{}
	t.Cleanup(func() { stConfig = prev })
	flusher := withTrackFlusher(t, newRecordingPublisher())

	start := time.Now()
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	due, armed := flusher.armed()
	require.True(t, armed)
	assert.WithinDuration(t, start.Add(model.DefaultFlushInterval), due, 2*time.Second)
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

// The flush the timer posts sends a command that has waited the interval, however few
// are pending, and disarms the timer.
func TestTrackFlush_SendsWhatWaitedTheInterval(t *testing.T) {
	server, uploads := countingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	pendingCommand(t, store, "ls", time.Now().Add(-31*time.Second))
	flusher.arm(time.Hour)

	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	assert.Equal(t, int32(1), uploads.Load())
	assert.Equal(t, 1, store.cursorSetCalls)
	_, armed := flusher.armed()
	assert.False(t, armed)

	// Nothing left: a second flush sends nothing
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	assert.Equal(t, int32(1), uploads.Load())
}

// A flush for commands that aren't due yet (the start's look, a clock that moved) sends
// nothing and arms the timer for when they are.
func TestTrackFlush_NotDueArmsTheTimer(t *testing.T) {
	server, uploads := countingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	recorded := time.Now().Add(-10 * time.Second)
	pendingCommand(t, store, "ls", recorded)

	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	assert.Equal(t, int32(0), uploads.Load())
	due, armed := flusher.armed()
	require.True(t, armed)
	assert.WithinDuration(t, recorded.Add(30*time.Second), due, 2*time.Second)
}

// A failed upload is retried by the timer, also when no further command comes, with a
// delay that doubles with each failure in a row.
func TestTrackFlush_FailedUploadIsRetried(t *testing.T) {
	server, uploads := failingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())

	pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))

	start := time.Now()
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	require.Equal(t, int32(1), uploads.Load())
	assert.Equal(t, 0, store.cursorSetCalls, "a failed upload keeps the cursor")
	due, armed := flusher.armed()
	require.True(t, armed, "the timer retries")
	assert.WithinDuration(t, start.Add(30*time.Second), due, 2*time.Second)

	// The timer fired and failed again: twice the interval
	flusher.disarmTimerOnly()
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	due, _ = flusher.armed()
	assert.WithinDuration(t, time.Now().Add(time.Minute), due, 2*time.Second)
}

// A failure replaces a timer due sooner: the backoff holds even when a not-yet-due
// flush was armed before the upload failed.
// While a retry waits out its backoff, the commands typed meanwhile don't each try
// the server: the retry sends them.
func TestTrackPost_WaitsForTheRetryAfterAFailure(t *testing.T) {
	server, uploads := failingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 1, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())
	pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))

	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	require.Equal(t, int32(1), uploads.Load())
	backoff, armed := flusher.armed()
	require.True(t, armed)

	for _, name := range []string{"pwd", "date", "whoami"} {
		pendingCommand(t, store, name, time.Now())
		require.NoError(t, handlePubSubTrackFlush(context.Background()))
	}
	assert.Equal(t, int32(1), uploads.Load(), "no upload while the retry waits")
	due, _ := flusher.armed()
	assert.Equal(t, backoff, due, "the backoff isn't cut short")

	// The retry fires: it tries again, and backs off further
	flusher.disarmTimerOnly()
	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	assert.Equal(t, int32(2), uploads.Load())
}

func TestTrackFlush_CursorFailuresBackOff(t *testing.T) {
	var uploads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour), setCursorErr: errors.New("read-only")}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 1, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())
	pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))

	// Each upload goes, each cursor write fails: the retries wait longer each time
	var delays []time.Duration
	for range 3 {
		start := time.Now()
		require.NoError(t, handlePubSubTrackFlush(context.Background()))
		due, armed := flusher.armed()
		require.True(t, armed)
		delays = append(delays, due.Sub(start))
		flusher.disarmTimerOnly()
	}
	assert.Equal(t, int32(3), uploads.Load())
	assert.InDelta(t, 30*time.Second, delays[0], float64(2*time.Second))
	assert.InDelta(t, 60*time.Second, delays[1], float64(2*time.Second))
	assert.InDelta(t, 120*time.Second, delays[2], float64(2*time.Second))
}

func TestTrackFlushTimer_RetryKeepsTheFirstBase(t *testing.T) {
	flusher := withTrackFlusher(t, newRecordingPublisher())

	flusher.retry(5 * time.Minute)
	// A failure with no config to read the interval from passes the default: the
	// backoff still doubles the first failure's delay rather than shrinking to it
	start := time.Now()
	flusher.retry(model.DefaultFlushInterval)
	due, armed := flusher.armed()
	require.True(t, armed)
	assert.WithinDuration(t, start.Add(10*time.Minute), due, 2*time.Second)

	// A success starts over from the next failure's interval
	flusher.disarm()
	start = time.Now()
	flusher.retry(model.DefaultFlushInterval)
	due, _ = flusher.armed()
	assert.WithinDuration(t, start.Add(model.DefaultFlushInterval), due, 2*time.Second)
}

type failingPublisher struct{ calls atomic.Int32 }

func (p *failingPublisher) Publish(string, ...*message.Message) error {
	p.calls.Add(1)
	return errors.New("closed")
}

func TestTrackFlushTimer_FailedPublishRetries(t *testing.T) {
	pub := &failingPublisher{}
	flusher := withTrackFlusher(t, pub)

	flusher.arm(time.Millisecond)
	require.Eventually(t, func() bool { return pub.calls.Load() == 1 }, 2*time.Second, time.Millisecond)
	require.Eventually(t, func() bool {
		due, armed := flusher.armed()
		return armed && time.Until(due) > model.DefaultFlushInterval/2
	}, 2*time.Second, time.Millisecond, "the flush is tried again later")
}

func TestTrackFlushTimer_RetryReplacesASoonerTimer(t *testing.T) {
	flusher := withTrackFlusher(t, newRecordingPublisher())

	flusher.arm(time.Second)
	start := time.Now()
	flusher.retry(30 * time.Second)
	due, armed := flusher.armed()
	require.True(t, armed)
	assert.WithinDuration(t, start.Add(30*time.Second), due, 2*time.Second)

	// An arm due after it leaves it as it is
	flusher.arm(time.Minute)
	got, _ := flusher.armed()
	assert.Equal(t, due, got)
}

func TestTrackFlushTimer_NilArmedIsFalse(t *testing.T) {
	var flusher *trackFlushTimer
	_, armed := flusher.armed()
	assert.False(t, armed)
}

func TestTrackFlushTimer_RetryBackoff(t *testing.T) {
	flusher := withTrackFlusher(t, newRecordingPublisher())

	for _, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute} {
		flusher.disarmTimerOnly()
		before := time.Now()
		flusher.retry(30 * time.Second)
		due, armed := flusher.armed()
		require.True(t, armed)
		assert.WithinDuration(t, before.Add(want), due, time.Second)
	}

	for range 10 {
		flusher.disarmTimerOnly()
		flusher.retry(30 * time.Second)
	}
	due, _ := flusher.armed()
	assert.WithinDuration(t, time.Now().Add(maxTrackFlushRetryDelay), due, time.Second, "capped")

	// An upload that works starts over
	flusher.disarm()
	before := time.Now()
	flusher.retry(30 * time.Second)
	due, _ = flusher.armed()
	assert.WithinDuration(t, before.Add(30*time.Second), due, time.Second)

	// Count only still retries, from the default interval
	flusher.disarm()
	before = time.Now()
	flusher.retry(-time.Second)
	due, armed := flusher.armed()
	require.True(t, armed)
	assert.WithinDuration(t, before.Add(model.DefaultFlushInterval), due, time.Second)
}

// Signing out ends a run of failures: the next sign-in's failure starts from the interval.
func TestTrackFlush_SignOutResetsTheBackoff(t *testing.T) {
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{FlushCount: 10, FlushInterval: 30})
	flusher := withTrackFlusher(t, newRecordingPublisher())
	pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))
	for range 3 {
		flusher.retry(30 * time.Second)
	}

	require.NoError(t, handlePubSubTrackFlush(context.Background()))
	flusher.disarmTimerOnly()
	before := time.Now()
	flusher.retry(30 * time.Second)
	due, _ := flusher.armed()
	assert.WithinDuration(t, before.Add(30*time.Second), due, time.Second)
}

// A failure is acked, so with count only (flushInterval < 0) the timer is still what
// sends the batch again: nothing else would before the next command.
func TestTrackFlush_CountOnlyFailuresAreRetried(t *testing.T) {
	t.Run("failed upload", func(t *testing.T) {
		server, uploads := failingServer(t)
		store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
		withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 1, FlushInterval: -1})
		flusher := withTrackFlusher(t, newRecordingPublisher())
		pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))

		start := time.Now()
		require.NoError(t, handlePubSubTrackFlush(context.Background()))
		require.Equal(t, int32(1), uploads.Load())
		due, armed := flusher.armed()
		require.True(t, armed)
		assert.WithinDuration(t, start.Add(model.DefaultFlushInterval), due, 2*time.Second)
	})
	t.Run("store read error", func(t *testing.T) {
		store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour), readErr: errors.New("store busy")}
		withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", FlushCount: 10, FlushInterval: -1})
		flusher := withTrackFlusher(t, newRecordingPublisher())
		pendingCommand(t, store, "ls", time.Now().Add(-time.Minute))

		start := time.Now()
		require.NoError(t, handlePubSubTrackFlush(context.Background()))
		due, armed := flusher.armed()
		require.True(t, armed)
		assert.WithinDuration(t, start.Add(model.DefaultFlushInterval), due, 2*time.Second)
	})
}

// The daemon starts by looking at the store, so commands an earlier daemon left pending
// reach the server without another command, end to end through its channel.
func TestTrackFlush_StartupSendsWhatAnEarlierDaemonLeft(t *testing.T) {
	server, uploads := countingServer(t)
	store := &fakeCommandStore{cursor: time.Now().Add(-time.Hour)}
	withTrackHandlers(t, store, model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 10, FlushInterval: 30})
	pendingCommand(t, store, "ls", time.Now().Add(-time.Hour))

	pubsub := NewGoChannel(PubSubConfig{}, nil)
	msgs, err := pubsub.Subscribe(context.Background(), PubSubTopic)
	require.NoError(t, err)
	done := startTopicProcessor(msgs)
	t.Cleanup(func() {
		require.NoError(t, pubsub.Close())
		<-done
	})
	withTrackFlusherStartup(t, pubsub, 20*time.Millisecond)

	require.Eventually(t, func() bool { return uploads.Load() == 1 }, 3*time.Second, 10*time.Millisecond)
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

// disarmTimerOnly drops the timer and keeps the failure count, as a timer that fired does.
func (t *trackFlushTimer) disarmTimerOnly() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.gen++
	t.due = time.Time{}
}
