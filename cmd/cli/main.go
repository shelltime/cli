package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"time"

	"github.com/malamtime/cli/commands"
	"github.com/malamtime/cli/model"
	"github.com/uptrace/uptrace-go/uptrace"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/attribute"
)

var (
	version    = "dev"
	commit     = "none"
	date       = "unknown"
	uptraceDsn = ""
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "track" {
		// track runs in the shell hook on every command and exits within
		// milliseconds, so a garbage collection only adds latency. Package init
		// alone allocates about half of Go's 4 MB starting heap goal, and the
		// direct (daemon-less) post path used to cross it and pay for a
		// collection: raise the goal to 16 MB for this command only.
		debug.SetGCPercent(400)
	}
	os.Exit(run())
}

// run holds main's body so its deferred cleanup finishes before main sets the exit code.
func run() int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
	defer cancel()
	cli.VersionFlag = &cli.BoolFlag{
		Name:    "version",
		Aliases: []string{"v"},
		Usage:   "print the version",
	}
	configDir := os.ExpandEnv(fmt.Sprintf("%s/%s", "$HOME", model.COMMAND_BASE_STORAGE_FOLDER))
	configService := model.NewConfigService(configDir)

	uptraceOptions := []uptrace.Option{
		uptrace.WithDSN(uptraceDsn),
		uptrace.WithServiceName("cli"),
		uptrace.WithServiceVersion(version),
	}

	hs, err := os.Hostname()
	if err == nil && hs != "" {
		uptraceOptions = append(uptraceOptions, uptrace.WithResourceAttributes(attribute.String("hostname", hs)))
	}

	cfg, err := configService.ReadConfigFile(ctx)
	if err == nil {
		if proxyErr := model.ConfigureProxy(cfg.Proxy); proxyErr != nil {
			slog.Warn("invalid proxy config, falling back to environment proxy", slog.Any("err", proxyErr))
		}
	}
	if err != nil ||
		cfg.EnableMetrics == nil ||
		!*cfg.EnableMetrics ||
		uptraceDsn == "" {
		uptraceOptions = append(
			uptraceOptions,
			uptrace.WithMetricsDisabled(),
			uptrace.WithTracingDisabled(),
			uptrace.WithLoggingDisabled(),
		)
	}
	uptrace.ConfigureOpentelemetry(uptraceOptions...)
	defer uptrace.Shutdown(ctx)
	defer uptrace.ForceFlush(ctx)

	model.InjectVar(version)
	commands.InjectVar(version, configService)

	// Initialize AI service if user has a token configured
	if cfg.Token != "" {
		aiService := model.NewAIService()
		commands.InjectAIService(aiService)
	}
	app := &cli.Command{}
	app.Name = "shelltime CLI"
	app.Description = "shelltime.xyz CLI for track DevOps works"
	app.Usage = "shelltime.xyz CLI for track DevOps works"
	app.Version = version
	app.Copyright = "Copyright (c) 2026 shelltime.xyz Team"
	app.Authors = []any{"shelltime.xyz Team <annatar.he+shelltime.xyz@gmail.com>"}
	app.Suggest = true
	app.HideVersion = false
	app.Metadata = map[string]any{
		"version": version,
	}

	app.Commands = []*cli.Command{
		commands.InitCommand,
		commands.AuthCommand,
		commands.TrackCommand,
		commands.GCCommand,
		commands.SyncCommand,
		commands.DaemonCommand,
		commands.HooksCommand,
		commands.LsCommand,
		commands.WebCommand,
		commands.AliasCommand,
		commands.DotfilesCommand,
		commands.DoctorCommand,
		commands.QueryCommand,
		commands.CCCommand,
		commands.CodexCommand,
		commands.CursorCommand,
		commands.AgyCommand,
		commands.HookIngestCommand,
		commands.SchemaCommand,
		commands.GrepCommand,
		commands.ConfigCommand,
		commands.IosCommand,
		commands.UpdateCommand,
		commands.VaultCommand,
	}
	// A mistyped flag: urfave/cli's own handler prints it and returns it, which main
	// would print again
	app.OnUsageError = commands.UsageError
	commands.SetUsageErrors(app.Commands)
	// Not ctx: its 10 s deadline is for reading the config and flushing telemetry, and
	// commands like daemon, auth and vault run take longer
	err = app.Run(context.Background(), os.Args)
	// How a command ended (the exit of the command `vault run` ran, doctor's problems)
	// is not a failure of ours to log
	if commands.ShouldLog(err) {
		slog.Error("CLI error", slog.Any("err", err))
	}
	commands.CloseLogger()
	// The log file is not where anyone looks: say in the terminal why it failed, unless
	// the command did, and exit non-zero.
	commands.ReportError(os.Stderr, err)
	return commands.ExitCode(err)
}
