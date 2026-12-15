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

func parseTrackEvent(payload interface{}) (model.Command, time.Time, error) {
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
func handlePubSubTrackPre(ctx context.Context, payload interface{}) error {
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
func handlePubSubTrackRun(ctx context.Context, payload interface{}) error {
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

	if err := flushTrackStore(ctx, store, cfg); err != nil {
		slog.Warn("Failed to sync after track_run; commands stay buffered", slog.Any("err", err))
	}
	return nil
}

// handlePubSubTrackPost persists a post-execution command, then runs the
// flush/sync/cursor/prune cycle against the active store — the daemon-side
// equivalent of commands.trySyncLocalToServer.
func handlePubSubTrackPost(ctx context.Context, payload interface{}) error {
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
	if err := flushTrackStore(ctx, store, cfg); err != nil {
		slog.Warn("Failed to sync after track_post; commands stay buffered", slog.Any("err", err))
	}
	return nil
}

// flushTrackStore runs the flush/sync/cursor/prune cycle against store.
func flushTrackStore(ctx context.Context, store model.CommandStore, cfg model.ShellTimeConfig) error {
	result, err := model.BuildTrackingData(ctx, store, cfg)
	if err != nil {
		return err
	}
	if len(result.Data) == 0 {
		return nil
	}

	// Respect FlushCount, allowing the very first batch through (no cursor yet).
	if !result.NoCursorExist && len(result.Data) < cfg.FlushCount {
		slog.Debug("not enough data to flush", slog.Int("current", len(result.Data)), slog.Int("flushCount", cfg.FlushCount))
		return nil
	}

	// Nothing would be uploaded. Ack the message (a nack re-runs SavePost and
	// duplicates the command) and leave the cursor where it is so a later
	// authenticated sync can still send this batch.
	if cfg.Token == "" && len(cfg.Endpoints) == 0 {
		slog.Debug("no token configured; leaving commands buffered for a later sync")
		return nil
	}

	args := model.PostTrackArgs{
		CursorID: result.LatestRecordingTime.UnixNano(),
		Data:     result.Data,
		Meta:     result.Meta.WithOSInfo(),
	}

	if err := sendTrackArgsToServer(ctx, args); err != nil {
		slog.Error("Failed to send tracking data from command store", slog.Any("err", err))
		// Leave the data in the store; a later post will retry. Do not advance
		// the cursor. Returning an error nacks the message, and the subscriber
		// redelivers it — which appends this post command again.
		return nil
	}

	if err := store.SetCursor(ctx, result.LatestRecordingTime); err != nil {
		slog.Error("Failed to advance cursor", slog.Any("err", err))
		return err
	}
	if err := store.Prune(ctx, result.LatestRecordingTime); err != nil {
		slog.Warn("Failed to prune synced commands", slog.Any("err", err))
	}
	return nil
}
