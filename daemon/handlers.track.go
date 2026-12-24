package daemon

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/malamtime/cli/model"
)

// newFallbackStore builds the store used for track events when the bolt engine
// is disabled (commandStore is nil). It is a var so tests can substitute an
// in-memory store without touching the filesystem.
var newFallbackStore = model.NewFileStore

// trackStore returns the active command store for the daemon. The CLI forwards
// every track event to the daemon and lets it decide where to persist: the
// daemon-owned bolt store when the bolt engine is enabled, otherwise the txt
// file store (both satisfy model.CommandStore).
func trackStore() model.CommandStore {
	if commandStore != nil {
		return commandStore
	}
	return newFallbackStore()
}

func parseTrackEvent(payload any) (model.Command, time.Time, error) {
	pb, err := json.Marshal(payload)
	if err != nil {
		return model.Command{}, time.Time{}, err
	}
	var ev TrackEventPayload
	if err := json.Unmarshal(pb, &ev); err != nil {
		return model.Command{}, time.Time{}, err
	}
	// `shelltime track` hides a vault value before it sends the line, and the zsh hook
	// leaves such a line to it. Hide it here too, so no sender can store one.
	ev.Command.Command = model.RedactVaultValue(ev.Command.Command)
	recordingTime := time.Unix(0, ev.RecordingTimeNano)
	return ev.Command, recordingTime, nil
}

// handlePubSubTrackPre persists a pre-execution command to the active bucket,
// unless config marks the command as excluded.
func handlePubSubTrackPre(ctx context.Context, payload any) error {
	cmd, recordingTime, err := parseTrackEvent(payload)
	if err != nil {
		slog.Error("Failed to parse track_pre payload", slog.Any("err", err))
		return err
	}

	cfg, err := stConfig.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("Failed to read config in track_pre handler", slog.Any("err", err))
		return err
	}
	if model.ShouldExcludeCommand(cmd.Command, cfg.Exclude) {
		slog.Debug("Command excluded by pattern", slog.String("command", cmd.Command))
		return nil
	}

	return trackStore().SavePre(ctx, cmd, recordingTime)
}

// runPresSaved names the track_run messages whose pre is stored but whose post
// isn't yet, with when the pre was stored. A failed post save nacks the message,
// and its redelivery must not store the pre a second time. Only
// SocketTopicProcessor's goroutine handles messages, but the lock keeps that an
// assumption nobody has to check.
var (
	runPresMu    sync.Mutex
	runPresSaved = map[string]time.Time{}
)

// runPreSavedTTL is how long an entry is kept. The subscriber redelivers a nacked
// message a few times within a second (see sendMessageToSubscriber), then gives up
// on it, whose entry nothing else removes.
const runPreSavedTTL = time.Minute

// maxRunPresSaved bounds runPresSaved even when that many posts fail within a TTL:
// past it the oldest entry goes, never one of a message still being retried
// unless that many are.
const maxRunPresSaved = 256

func runPreSaved(id string) bool {
	runPresMu.Lock()
	defer runPresMu.Unlock()
	_, ok := runPresSaved[id]
	return ok
}

func setRunPreSaved(id string, saved bool) {
	runPresMu.Lock()
	defer runPresMu.Unlock()
	if !saved {
		delete(runPresSaved, id)
		return
	}
	now := time.Now()
	var oldest string
	for k, at := range runPresSaved {
		if now.Sub(at) > runPreSavedTTL {
			delete(runPresSaved, k)
		} else if oldest == "" || at.Before(runPresSaved[oldest]) {
			oldest = k
		}
	}
	if len(runPresSaved) >= maxRunPresSaved {
		delete(runPresSaved, oldest)
	}
	runPresSaved[id] = now
}

// handlePubSubTrackRun persists a finished command, its pre and then its post,
// and syncs the store as handlePubSubTrackPost does. It nacks (returns an error)
// only before both halves are stored, and a redelivery stores only what is
// missing: once they are, a failed sync leaves the commands buffered for the
// next post instead of having both halves appended again.
func handlePubSubTrackRun(ctx context.Context, payload any) error {
	pb, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var run TrackRunPayload
	if err := json.Unmarshal(pb, &run); err != nil {
		slog.Error("Failed to parse track_run payload", slog.Any("err", err))
		return err
	}
	pre, preRecorded, err := parseTrackEvent(run.Pre)
	if err != nil {
		return err
	}
	post, postRecorded, err := parseTrackEvent(run.Post)
	if err != nil {
		return err
	}

	cfg, err := stConfig.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("Failed to read config in track_run handler", slog.Any("err", err))
		return err
	}
	if model.ShouldExcludeCommand(pre.Command, cfg.Exclude) {
		slog.Debug("Command excluded by pattern", slog.String("command", pre.Command))
		return nil
	}

	store := trackStore()
	id := strconv.FormatInt(preRecorded.UnixNano(), 10) + "|" + pre.GetUniqueKey()
	if !runPreSaved(id) {
		if err := store.SavePre(ctx, pre, preRecorded); err != nil {
			return err
		}
		setRunPreSaved(id, true)
	}
	if err := store.SavePost(ctx, post, post.Result, postRecorded); err != nil {
		return err
	}
	setRunPreSaved(id, false)

	flushTrackStore(ctx, store, cfg)
	return nil
}

// handlePubSubTrackPost persists a post-execution command, then runs the
// flush/sync/cursor/prune cycle against the active store — the daemon-side
// equivalent of commands.trySyncLocalToServer.
func handlePubSubTrackPost(ctx context.Context, payload any) error {
	cmd, recordingTime, err := parseTrackEvent(payload)
	if err != nil {
		slog.Error("Failed to parse track_post payload", slog.Any("err", err))
		return err
	}

	cfg, err := stConfig.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("Failed to read config in track_post handler", slog.Any("err", err))
		return err
	}
	if model.ShouldExcludeCommand(cmd.Command, cfg.Exclude) {
		slog.Debug("Command excluded by pattern", slog.String("command", cmd.Command))
		return nil
	}

	store := trackStore()
	if err := store.SavePost(ctx, cmd, cmd.Result, recordingTime); err != nil {
		return err
	}
	// The post is stored: a nack from here on would store it again on redelivery.
	// What wasn't synced stays buffered for the next post.
	flushTrackStore(ctx, store, cfg)
	return nil
}

// flushTrackStore runs the flush/sync/cursor/prune cycle against store. The commands
// go only when ShouldFlush says so (the first batch, FlushCount of them, or one that
// has waited the flush interval); otherwise the flush timer is armed for when the
// oldest of them will have waited it. Its failures are logged and left to the flush
// timer's retry, never returned: the message that ran it is acked either way.
func flushTrackStore(ctx context.Context, store model.CommandStore, cfg model.ShellTimeConfig) {
	result, err := model.BuildTrackingData(ctx, store, cfg)
	if err != nil {
		// The store couldn't be read (an IO error). Look again later, also when no other
		// command comes: the flush that failed here may be the timer's. Ack, as for a
		// failed upload: a nack would redeliver the message at once, running SavePost
		// again for a track_post and counting each redelivery as another failure.
		slog.Error("Failed to read the command store for an upload", slog.Any("err", err))
		trackFlusher.retry(cfg.FlushIntervalDuration())
		return
	}
	if len(result.Data) == 0 {
		trackFlusher.disarm()
		return
	}

	// Nothing would be uploaded. Ack the message (a nack re-runs SavePost and
	// duplicates the command) and leave the cursor where it is so a later
	// authenticated sync can still send this batch. The timer looks again within the
	// flush interval, so what is pending goes soon after a sign-in (`shelltime init`
	// writes the token to the config, which every flush reads again), also when no
	// other command comes. Being signed out is no failed upload: it doesn't grow the
	// retry backoff, and the commands typed meanwhile don't push the timer out.
	if cfg.Token == "" && len(cfg.Endpoints) == 0 {
		slog.Debug("no token configured; leaving commands buffered for a later sync")
		// Signing out breaks a run of failures: the next sign-in starts the backoff over
		trackFlusher.resetFailures()
		if interval := cfg.FlushIntervalDuration(); interval > 0 {
			trackFlusher.arm(interval)
		}
		return
	}

	now := time.Now()
	if !result.ShouldFlush(cfg, now) {
		slog.Debug("not enough data to flush", slog.Int("current", len(result.Data)), slog.Int("flushCount", cfg.FlushCount))
		if due := result.FlushDueIn(cfg, now); due >= 0 {
			trackFlusher.arm(due)
		}
		return
	}

	// An upload failed and its retry waits out the backoff: leave the commands to it
	// rather than try the server again for every command typed meanwhile.
	if trackFlusher.backingOff() {
		slog.Debug("upload waits for the retry after a failure", slog.Int("current", len(result.Data)))
		return
	}

	args := model.PostTrackArgs{
		CursorID: result.LatestRecordingTime.UnixNano(),
		Data:     result.Data,
		Meta:     result.Meta.WithOSInfo(),
	}

	switch err := sendTrackArgsToServer(ctx, args); {
	case model.IsInsufficientScope(err):
		// The token may not send commands: let these go, as if sent, rather than pile them up
		// and ask again for good
		slog.Warn("The API token may not send commands, dropping them", slog.Int("count", len(args.Data)))
	case err != nil:
		slog.Error("Failed to send tracking data from command store", slog.Any("err", err))
		// Leave the data in the store and don't advance the cursor. The next post
		// sends again (these commands are past the flush interval or flushCount by
		// then), and the timer retries with a growing delay for a terminal that stays
		// quiet. Returning an error would nack the message, and the subscriber would
		// redeliver it, which appends a post command again.
		trackFlusher.retry(cfg.FlushIntervalDuration())
		return
	}

	if err := store.SetCursor(ctx, result.LatestRecordingTime); err != nil {
		// The commands went, but the store still counts them as pending. Send them
		// again later, also when no other command comes: the server drops commands it
		// already has (a unique index, ON CONFLICT DO NOTHING). Ack, as above.
		slog.Error("Failed to advance cursor", slog.Any("err", err))
		trackFlusher.retry(cfg.FlushIntervalDuration())
		return
	}
	// Only now is the cycle done: disarming before the cursor is written would reset
	// the failures, and a cursor that can't be written would retry at the base delay
	// for good instead of backing off.
	trackFlusher.disarm()
	if err := store.Prune(ctx, result.LatestRecordingTime); err != nil {
		slog.Warn("Failed to prune synced commands", slog.Any("err", err))
	}
}
