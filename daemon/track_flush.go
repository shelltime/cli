package daemon

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill/message"
)

// minTrackFlushDelay keeps a timer for commands already past the flush interval from
// firing at once, behind the track_post that is still being handled.
var minTrackFlushDelay = time.Second

// trackFlushPublisher is where the flush timer posts its message: the daemon's GoChannel,
// so the flush runs on the same single processor as track_pre and track_post.
type trackFlushPublisher interface {
	Publish(topic string, messages ...*message.Message) error
}

// trackFlushTimer uploads the commands that wait for FlushCount once the oldest of them
// has waited the flush interval, also when no further command comes to send them. It is
// armed by a track_post that leaves commands pending and disarmed by every upload. Only
// one timer runs, for the earliest due time, and nothing ticks while nothing is pending.
type trackFlushTimer struct {
	pub trackFlushPublisher

	mu      sync.Mutex
	timer   *time.Timer
	due     time.Time
	gen     uint64
	stopped bool
}

// trackFlusher is the daemon's flush timer; nil (tests, AI cloud only mode) arms nothing.
var trackFlusher *trackFlushTimer

// StartTrackFlushTimer lets the daemon upload pending commands after the flush interval.
func StartTrackFlushTimer(pub trackFlushPublisher) {
	trackFlusher = &trackFlushTimer{pub: pub}
}

// StopTrackFlushTimer stops the flush timer before the channel it publishes to closes.
// Commands still pending stay in the store for the next upload.
func StopTrackFlushTimer() {
	trackFlusher.stop()
}

// arm makes sure a flush is posted within d. An earlier timer is kept.
func (t *trackFlushTimer) arm(d time.Duration) {
	if t == nil {
		return
	}
	if d < minTrackFlushDelay {
		d = minTrackFlushDelay
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped {
		return
	}
	due := time.Now().Add(d)
	if t.timer != nil {
		if !t.due.After(due) {
			return
		}
		t.timer.Stop()
	}
	t.gen++
	gen := t.gen
	t.due = due
	t.timer = time.AfterFunc(d, func() { t.fire(gen) })
}

// disarm drops the pending flush: an upload has just sent what it was for.
func (t *trackFlushTimer) disarm() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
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
		// The next track_post arms it again
		slog.Warn("Failed to publish track_flush message", slog.Any("err", err))
	}
}

// handlePubSubTrackFlush uploads every pending command, however few: the flush timer
// posts it once the oldest of them has waited the flush interval.
func handlePubSubTrackFlush(ctx context.Context) error {
	cfg, err := stConfig.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("Failed to read config in track_flush handler", slog.Any("err", err))
		return err
	}
	return flushTrackedCommands(ctx, trackStore(), cfg, true)
}
