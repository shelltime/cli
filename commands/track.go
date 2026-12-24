package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var TrackCommand *cli.Command = &cli.Command{
	Name:  "track",
	Usage: "track user commands",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "shell",
			Aliases: []string{"s"},
			Value:   "",
			Usage:   "the shell that user use",
		},
		&cli.Int64Flag{
			Name:    "sessionId",
			Aliases: []string{"id"},
			Value:   0,
			Usage:   "session identifier shared by the pre and post events (hooks pass a per-shell id)",
		},
		&cli.StringFlag{
			Name:    "command",
			Aliases: []string{"cmd"},
			Value:   "",
			Usage:   "command that user executed",
		},
		&cli.StringFlag{
			Name:    "phase",
			Aliases: []string{"p"},
			Usage:   "Phase: pre, post, or both (a finished command: its pre and its post at once)",
		},
		&cli.IntFlag{
			Name:    "result",
			Aliases: []string{"r"},
			Usage:   "Exit code of last command",
		},
		&cli.IntFlag{
			Name:  "ppid",
			Value: 0,
			Usage: "Parent process ID of the shell (for terminal detection)",
		},
		&cli.Int64Flag{
			Name:  "end-us",
			Usage: "with --phase both: when the command ended, in Unix microseconds (default: now)",
		},
		&cli.DurationFlag{
			Name:  "duration",
			Usage: "with --phase both: how long the command ran, e.g. 1500us or 42ms",
		},
	},
	Action:       hookAction(commandTrack),
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: hookUsageError,
}

// trackPhaseBoth records a finished command: its pre and its post, from one process. The bash
// and fish hooks start it in the background once the command has ended, instead of waiting
// for `track` before and after every command. They pass when the command ended and how long
// it ran, since this process starts a few milliseconds after that.
const trackPhaseBoth = "both"

// trackRunFallbackGap separates a finished command's pre and post sent to a daemon
// from before track_run, which handles each connection on its own goroutine. It is
// best effort, as the foreground hooks always were (their pre and post are apart by
// the command's run time, often less): a daemon busy for longer can still take the
// post first. Only an upgrade to a daemon that knows track_run removes the race.
const trackRunFallbackGap = 50 * time.Millisecond

// errTrackPostLost is a finished command whose pre an older daemon took and whose post
// it then didn't.
var errTrackPostLost = errors.New("track post not sent after its pre")

// trackSocketPath is the daemon socket the fast path tries before reading any config. Tests
// point it elsewhere, so they never hand their commands to a real daemon on this machine.
var trackSocketPath = model.DefaultSocketPath

func commandTrack(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "track", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	slog.Debug("track command args", slog.String("first", c.Args().First()))

	hostname, err := os.Hostname()
	if err != nil {
		slog.Error("failed to get hostname", slog.Any("err", err))
		return err
	}

	username := os.Getenv("USER")

	shell := c.String("shell")
	sessionId := c.Int64("sessionId")
	// A `vault set --value=…` line carries a secret: it is never stored or
	// uploaded as written
	cmdCommand := model.RedactVaultValue(c.String("command"))
	cmdPhase := c.String("phase")
	result := c.Int("result")
	ppid := c.Int("ppid")
	viaSSH := model.IsSSHSession(os.Getenv)
	start, end := trackTimes(ctx, c, time.Now())

	instance := &model.Command{
		Shell:     shell,
		SessionID: sessionId,
		Command:   cmdCommand,
		Hostname:  hostname,
		Username:  username,
		Time:      start,
		Phase:     model.CommandPhasePre,
		PPID:      ppid,
		ViaSSH:    &viaSSH,
	}

	// Fast path: `track` runs inside the shell hook on every command, so it must
	// stay cheap. A fresh `shelltime track` process is spawned per command, which
	// means the in-memory config cache never helps and reading the config would add
	// two TOML file reads to every command. Instead, if a daemon is listening on the
	// default socket, hand it the raw event (fire-and-forget) and return. The daemon
	// is a long-lived process: it reads config once (cached) and owns the
	// storage-engine decision (bolt vs txt), exclude filtering, sync and pruning.
	// A socket file left behind by a dead daemon still stats as present; if the
	// send fails, fall through and persist locally instead of dropping the command.
	if forwarded, err := forwardTrackToDaemon(ctx, span, trackSocketPath, cmdPhase, instance, result, end); forwarded || err != nil {
		return err
	}

	// Slow path: no daemon on the default socket. We can now afford to read config —
	// it may point at a custom socket path, and it carries the exclude rules and the
	// settings the direct (daemon-less) sync needs.
	config, err := configService.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("failed to read config file", slog.Any("err", err))
		return err
	}

	// A daemon in AI cloud only mode drops the event itself; without one, drop it here.
	if model.IsAICloudOnly(config, os.Getenv) {
		slog.Debug("Command not tracked: AI cloud only mode")
		return nil
	}

	// Check if command should be excluded
	if model.ShouldExcludeCommand(cmdCommand, config.Exclude) {
		slog.Debug("Command excluded by pattern", slog.String("command", cmdCommand))
		return nil
	}

	// A daemon may still be listening on a non-default socket path.
	if config.SocketPath != model.DefaultSocketPath {
		if forwarded, err := forwardTrackToDaemon(ctx, span, config.SocketPath, cmdPhase, instance, result, end); forwarded || err != nil {
			return err
		}
	}

	// No daemon at all: persist to the local txt store and sync directly over HTTP.
	if cmdPhase == "pre" {
		span.SetAttributes(attribute.Int("phase", 0))
		err = instance.DoSavePre()
	}
	if cmdPhase == "post" {
		span.SetAttributes(attribute.Int("phase", 1))
		err = instance.DoUpdate(result)
	}
	if cmdPhase == trackPhaseBoth {
		span.SetAttributes(attribute.Int("phase", 2))
		if err = instance.DoSavePre(); err == nil {
			post := *instance
			post.Time = end
			err = post.DoUpdate(result)
		}
	}
	if err != nil {
		slog.Error("failed to save/update command", slog.Any("err", err))
		return err
	}

	if cmdPhase == "post" || cmdPhase == trackPhaseBoth {
		return trySyncLocalToServer(ctx, config, syncOptions{
			isDryRun:    false,
			isForceSync: false,
		})
	}
	return nil
}

// trackTimes returns when the command started and ended. Only a finished command
// (--phase both) takes them from the flags: its pre and post are sent after it ended.
// A pre or a post is the moment it is tracked, as the hooks run it then.
func trackTimes(ctx context.Context, c *cli.Command, now time.Time) (start, end time.Time) {
	if c.String("phase") != trackPhaseBoth {
		return now, now
	}
	end = now
	if us := c.Int64("end-us"); us > 0 {
		end = time.UnixMicro(us)
	}
	// A clock stepped back while the command ran gives a negative duration
	return end.Add(-max(c.Duration("duration"), 0)), end
}

// forwardTrackToDaemon reports whether the event was accepted by a daemon on
// socketPath. A missing socket is not an error. A present socket that refuses
// the connection (stale socket file) is logged and reported as not forwarded
// so the caller can persist the command itself.
func forwardTrackToDaemon(ctx context.Context, span trace.Span, socketPath, cmdPhase string, instance *model.Command, result int, end time.Time) (bool, error) {
	if !daemon.IsSocketReady(ctx, socketPath) {
		return false, nil
	}
	if err := sendTrackEventToDaemon(ctx, span, socketPath, cmdPhase, instance, result, end); err != nil {
		if errors.Is(err, errTrackPostLost) {
			// The daemon has the pre. Saving the pair here too would record the
			// command twice; without its post it is never uploaded.
			slog.Warn("daemon took the pre but not the post; the command is not recorded", slog.String("socket", socketPath), slog.Any("err", err))
			return true, nil
		}
		slog.Warn("failed to send track event to daemon; saving locally", slog.String("socket", socketPath), slog.Any("err", err))
		return false, nil
	}
	return true, nil
}

// sendTrackEventToDaemon forwards a single raw pre/post command event to the
// daemon. The daemon owns persistence, exclude filtering, sync and pruning.
// A finished command (--phase both) goes in one track_run message.
func sendTrackEventToDaemon(ctx context.Context, span trace.Span, socketPath, cmdPhase string, instance *model.Command, result int, end time.Time) error {
	now := time.Now()
	switch cmdPhase {
	case trackPhaseBoth:
		span.SetAttributes(attribute.Int("phase", 2))
		post := *instance
		post.Time = end
		post.Result = result
		// The post's recording time must come after its pre's, which is now
		postRecorded := now.Add(time.Microsecond)
		err := daemon.SendTrackRun(ctx, socketPath, *instance, post, now, postRecorded)
		if !errors.Is(err, daemon.ErrTrackRunUnsupported) {
			return err
		}
		// A daemon from before track_run: send the halves, apart enough that it
		// handles the pre first, as it does for the hooks' foreground calls
		if err := daemon.SendTrackEvent(ctx, socketPath, daemon.SocketMessageTypeTrackPre, *instance, now); err != nil {
			return err
		}
		time.Sleep(trackRunFallbackGap)
		if err := daemon.SendTrackEvent(ctx, socketPath, daemon.SocketMessageTypeTrackPost, post, time.Now()); err != nil {
			return fmt.Errorf("%w: %w", errTrackPostLost, err)
		}
		return nil
	case "pre":
		span.SetAttributes(attribute.Int("phase", 0))
		return daemon.SendTrackEvent(ctx, socketPath, daemon.SocketMessageTypeTrackPre, *instance, now)
	case "post":
		span.SetAttributes(attribute.Int("phase", 1))
		instance.Result = result
		return daemon.SendTrackEvent(ctx, socketPath, daemon.SocketMessageTypeTrackPost, *instance, now)
	}
	return nil
}

type syncOptions struct {
	isForceSync bool
	isDryRun    bool
}

func trySyncLocalToServer(
	ctx context.Context,
	config model.ShellTimeConfig,
	options syncOptions,
) error {
	isForceSync := options.isForceSync
	isDryRun := options.isDryRun

	// The local sync path always uses the txt file store. It must never open the
	// bolt DB, which the daemon owns exclusively.
	store := model.NewFileStore()

	result, err := model.BuildTrackingData(ctx, store, config)
	if err != nil {
		return err
	}

	if len(result.Data) == 0 {
		slog.Debug("no tracking data need to be sync")
		return nil
	}

	// no matter the flush count is, just force sync
	if !isForceSync {
		// the first command, FlushCount of them, or one that waited the flush interval
		if !result.ShouldFlush(config, time.Now()) {
			slog.Debug("not enough data need to flush, abort", slog.Int("current", len(result.Data)))
			return nil
		}
	}

	err = DoSyncData(ctx, config, result.LatestRecordingTime, result.Data, result.Meta.WithOSInfo())
	if model.IsInsufficientScope(err) && !isForceSync && !isDryRun {
		// The token may not send commands. Let these go as if sent, or every command from now
		// on would ask the server again. `shelltime sync` was asked for, so it says why instead.
		slog.Warn("The API token may not send commands, dropping them", slog.Int("count", len(result.Data)))
		return store.SetCursor(ctx, result.LatestRecordingTime)
	}
	if err != nil {
		slog.Error("Failed to send data to server", slog.Any("err", err))
		return err
	}

	if isDryRun {
		return nil
	}
	// SendLocalDataToServer returns nil without uploading when no token is
	// configured. Advancing the cursor here would permanently skip those
	// commands once the user authenticates.
	if config.Token == "" && len(config.Endpoints) == 0 {
		slog.Debug("no token configured; leaving commands buffered for a later sync")
		return nil
	}
	return store.SetCursor(ctx, result.LatestRecordingTime)
}

func DoSyncData(
	ctx context.Context,
	config model.ShellTimeConfig,
	cursor time.Time,
	trackingData []model.TrackingData,
	meta model.TrackingMetaData,
) error {
	socketPath := config.SocketPath
	isSocketReady := daemon.IsSocketReady(ctx, socketPath)

	slog.Debug("is socket ready", slog.Bool("ready", isSocketReady))

	// if the socket not ready, just call http to sync data
	if !isSocketReady {
		return model.SendLocalDataToServer(ctx, config, model.PostTrackArgs{
			CursorID: cursor.UnixNano(),
			Data:     trackingData,
			Meta:     meta,
		})
	}

	// send to socket if the socket is ready
	return daemon.SendLocalDataToSocket(ctx, socketPath, config, cursor, trackingData, meta)
}
