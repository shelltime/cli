package daemon

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/malamtime/cli/model"
)

var (
	// minTrackFlushDelay keeps a timer for commands already past the flush interval from
	// firing at once, behind the track_post that is still being handled.
	minTrackFlushDelay = time.Second
	// startupTrackFlushDelay is when a starting daemon looks at what an earlier one left
	// pending, so commands buffered before a restart don't wait for the next command.
	startupTrackFlushDelay = 5 * time.Second
	// maxTrackFlushRetryDelay caps the delay between retries of a failed upload.
	maxTrackFlushRetryDelay = 30 * time.Minute
)

// trackFlushPublisher is where the flush timer posts its message: the daemon's GoChannel,
// so the flush runs on the same single processor as track_pre and track_post.
type trackFlushPublisher interface {
	Publish(topic string, messages ...*message.Message) error
}

// trackFlushTimer uploads the commands that wait for FlushCount once the oldest of them
// has waited the flush interval, also when no further command comes to send them. It is
// armed by a track_post that leaves commands pending, while signed out, by a failed
// upload, read or cursor write (retry) and once at start, and disarmed by every
// successful upload. Only one timer runs, for the earliest due time, and nothing ticks
// while nothing is pending. When it fires, the processor checks the
// store again (ShouldFlush), so a timer that fires early only arms the next one.
type trackFlushTimer struct {
	pub trackFlushPublisher

	mu       sync.Mutex
	timer    *time.Timer
	due      time.Time
	gen      uint64
	failures int
	// retryBase is the delay the first failure of a run waited; the later ones double it
	retryBase time.Duration
	stopped   bool
}

// trackFlusher is the daemon's flush timer; nil (tests, AI cloud only mode) arms nothing.
var trackFlusher *trackFlushTimer

// StartTrackFlushTimer lets the daemon upload pending commands after the flush interval,
// starting with a look at what an earlier daemon left pending.
func StartTrackFlushTimer(pub trackFlushPublisher) {
	trackFlusher = &trackFlushTimer{pub: pub}
	trackFlusher.arm(startupTrackFlushDelay)
}

// StopTrackFlushTimer stops the flush timer before the channel it publishes to closes.
// Commands still pending stay in the store for the next upload.
func StopTrackFlushTimer() {
	trackFlusher.stop()
}

// arm makes sure a flush is posted within d. An earlier timer is kept, and so is a
// retry's while it waits out its backoff.
func (t *trackFlushTimer) arm(d time.Duration) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.backingOffLocked() {
		return
	}
	t.armLocked(d, false)
}

// backingOff reports whether a retry after failures waits to fire. Uploads then wait
// for it, also those a new command would start: a server that is down would otherwise
// get one per command typed. The timer's own flush runs, since firing clears it.
func (t *trackFlushTimer) backingOff() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.backingOffLocked()
}

func (t *trackFlushTimer) backingOffLocked() bool {
	return t.failures > 0 && t.timer != nil
}

// armLocked sets the timer to fire in d. Unless replace, a timer due sooner is kept.
func (t *trackFlushTimer) armLocked(d time.Duration, replace bool) {
	if t.stopped {
		return
	}
	if d < minTrackFlushDelay {
		d = minTrackFlushDelay
	}
	due := time.Now().Add(d)
	if t.timer != nil {
		if !replace && !t.due.After(due) {
			return
		}
		t.timer.Stop()
	}
	t.gen++
	gen := t.gen
	t.due = due
	t.timer = time.AfterFunc(d, func() { t.fire(gen) })
}

// retry arms the timer after a failed upload: the flush interval, doubled with every
// failure in a row up to maxTrackFlushRetryDelay, so a daemon offline for hours tries a
// few times an hour. It replaces a timer due sooner, which was set for the commands
// before the failure and would hit the server again before the backoff. Until it fires,
// uploads wait for it (backingOff). Count only
// (no interval) still retries, from model.DefaultFlushInterval: the failure is acked,
// so nothing else would send the batch before the next command. The first failure of a
// run sets the base the later ones double, whatever interval they pass: a failure that
// has no config to read the interval from never cuts the backoff short.
func (t *trackFlushTimer) retry(interval time.Duration) {
	if t == nil {
		return
	}
	if interval <= 0 {
		interval = model.DefaultFlushInterval
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.failures == 0 {
		t.retryBase = interval
	}
	t.failures++
	d := t.retryBase
	for i := 1; i < t.failures && d < maxTrackFlushRetryDelay; i++ {
		d *= 2
	}
	t.armLocked(min(d, maxTrackFlushRetryDelay), true)
}

// resetFailures starts the retry backoff over without touching the timer.
func (t *trackFlushTimer) resetFailures() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.failures = 0
}

// disarm drops the pending flush: an upload has just sent what it was for.
func (t *trackFlushTimer) disarm() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.failures = 0
	t.clearLocked()
}

func (t *trackFlushTimer) stop() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped = true
	t.clearLocked()
}

func (t *trackFlushTimer) clearLocked() {
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	// A timer already firing sees another generation and posts nothing
	t.gen++
	t.due = time.Time{}
}

// armed reports whether a flush is pending, and when it is due.
func (t *trackFlushTimer) armed() (time.Time, bool) {
	if t == nil {
		return time.Time{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.due, t.timer != nil
}

func (t *trackFlushTimer) fire(gen uint64) {
	t.mu.Lock()
	if t.stopped || gen != t.gen {
		t.mu.Unlock()
		return
	}
	t.timer = nil
	t.due = time.Time{}
	t.mu.Unlock()

	buf, err := json.Marshal(SocketMessage{Type: SocketMessageTypeTrackFlush})
	if err != nil {
		slog.Error("Failed to encode track_flush message", slog.Any("err", err))
		return
	}
	if err := t.pub.Publish(PubSubTopic, message.NewMessage(watermill.NewUUID(), buf)); err != nil {
		// Try again later, also when no command comes. A stopped timer (the channel
		// closed at shutdown) arms nothing.
		slog.Warn("Failed to publish track_flush message", slog.Any("err", err))
		t.retry(model.DefaultFlushInterval)
	}
}

// handlePubSubTrackFlush uploads the pending commands when ShouldFlush says so: the flush
// timer posts it once the oldest of them has waited the flush interval, after a failed
// upload, and at start. Otherwise it arms the timer for when they will be due.
func handlePubSubTrackFlush(ctx context.Context) error {
	cfg, err := stConfig.ReadConfigFile(ctx)
	if err != nil {
		// Look again later rather than nack: the channel would redeliver the flush at
		// once, as often as the config stays unreadable.
		slog.Error("Failed to read config in track_flush handler", slog.Any("err", err))
		trackFlusher.retry(model.DefaultFlushInterval)
		return nil
	}
	flushTrackStore(ctx, trackStore(), cfg)
	return nil
}
