// cli/commands/web.go
package commands

import (
	"context"
	"fmt"

	"github.com/gookit/color"
	"github.com/pkg/browser"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/trace"
)

var WebCommand *cli.Command = &cli.Command{
	Name:         "web",
	Usage:        "open ShellTime web dashboard in browser",
	Action:       commandWeb,
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: func(ctx context.Context, cCtx *cli.Command, err error, isSubcommand bool) error {
		color.Red.Println(err.Error())
		return nil
	},
}

func commandWeb(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "web", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	config, err := configService.ReadConfigFile(ctx)
	if err != nil {
		return fmt.Errorf("failed to read config: %v", err)
	}

	if config.WebEndpoint == "" {
		return fmt.Errorf("web endpoint is not configured. Please check your configuration")
	}

	url := config.WebEndpoint
	err = browser.OpenURL(url)
	if err != nil {
		return fmt.Errorf("failed to open browser: %v", err)
	}

	color.Green.Printf("Opening %s in your default browser\n", url)
	return nil
}
