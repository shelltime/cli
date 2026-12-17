package commands

import (
	"context"
	"log/slog"
	"os"

	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/trace"
)

var SyncCommand *cli.Command = &cli.Command{
	Name:         "sync",
	Usage:        "manually sync local commands to server",
	Action:       commandSync,
	StopOnNthArg: flagsEndAtFirstArg,
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:        "dry-run",
			Aliases:     []string{"dr"},
			DefaultText: "false",
			Usage:       "Dry run only. do not do anything with side effect",
		},
	},
	OnUsageError: func(ctx context.Context, cCtx *cli.Command, err error, isSubcommand bool) error {
		return nil
	},
}

func commandSync(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "sync", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	config, err := configService.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("failed to read config file", slog.Any("err", err))
		return err
	}
	if skippedInAICloudOnly(config, "Nothing synced") {
		return nil
	}

	isDryRun := c.Bool("dry-run")
	return trySyncLocalToServer(ctx, config, syncOptions{
		isForceSync: true,
		isDryRun:    isDryRun,
	})
}
