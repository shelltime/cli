package daemon

import (
	"context"
	"encoding/json"
	"log/slog"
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

	return flushTrackedCommands(ctx, store, cfg)
}

// flushTrackedCommands runs the flush/sync/cursor/prune cycle against store. The
// commands go only when ShouldFlush says so (the first batch, FlushCount of them, or
// one that has waited the flush interval); otherwise the flush timer is armed for when
// the oldest of them will have waited it.
func flushTrackedCommands(ctx context.Context, store model.CommandStore, cfg model.ShellTimeConfig) error {
	result, err := model.BuildTrackingData(ctx, store, cfg)
	if err != nil {
		// The store couldn't be read (an IO error). Look again later, also when no other
		// command comes: the flush that failed here may be the timer's. Ack, as for a
		// failed upload: a nack would redeliver the message at once, running SavePost
		// again for a track_post and counting each redelivery as another failure.
		slog.Error("Failed to read the command store for an upload", slog.Any("err", err))
		trackFlusher.retry(cfg.FlushIntervalDuration())
		return nil
	}
	if len(result.Data) == 0 {
		trackFlusher.disarm()
		return nil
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
		return nil
	}

	now := time.Now()
	if !result.ShouldFlush(cfg, now) {
		slog.Debug("not enough data to flush", slog.Int("current", len(result.Data)), slog.Int("flushCount", cfg.FlushCount))
		if due := result.FlushDueIn(cfg, now); due >= 0 {
			trackFlusher.arm(due)
		}
		return nil
	}

	args := model.PostTrackArgs{
		CursorID: result.LatestRecordingTime.UnixNano(),
		Data:     result.Data,
		Meta:     result.Meta.WithOSInfo(),
	}

	if err := sendTrackArgsToServer(ctx, args); err != nil {
		slog.Error("Failed to send tracking data from command store", slog.Any("err", err))
		// Leave the data in the store and don't advance the cursor. The next post
		// sends again (these commands are past the flush interval or flushCount by
		// then), and the timer retries with a growing delay for a terminal that stays
		// quiet. Returning an error would nack the message, and the subscriber would
		// redeliver it, which appends a post command again.
		trackFlusher.retry(cfg.FlushIntervalDuration())
		return nil
	}
	trackFlusher.disarm()

	if err := store.SetCursor(ctx, result.LatestRecordingTime); err != nil {
		// The commands went, but the store still counts them as pending. Send them
		// again later, also when no other command comes: the server drops commands it
		// already has (a unique index, ON CONFLICT DO NOTHING). Ack, as above.
		slog.Error("Failed to advance cursor", slog.Any("err", err))
		trackFlusher.retry(cfg.FlushIntervalDuration())
		return nil
	}
	if err := store.Prune(ctx, result.LatestRecordingTime); err != nil {
		slog.Warn("Failed to prune synced commands", slog.Any("err", err))
	}
	return nil
}
