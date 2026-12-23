package commands

import (
	"context"
	"fmt"

	"github.com/gookit/color"
	"github.com/pkg/browser"
	"github.com/urfave/cli/v3"
)

const appStoreURL = "https://apps.apple.com/us/app/shelltime-xyz/id6757661383"

var IosCommand *cli.Command = &cli.Command{
	Name:  "ios",
	Usage: "iOS app related commands",
	Commands: []*cli.Command{
		{
			Name:         "dl",
			Usage:        "open the ShellTime iOS app download page on the App Store",
			Action:       commandIosDl,
			StopOnNthArg: flagsEndAtFirstArg,
			OnUsageError: func(ctx context.Context, cCtx *cli.Command, err error, isSubcommand bool) error {
				color.Red.Println(err.Error())
				return nil
			},
		},
	},
	OnUsageError: func(ctx context.Context, cCtx *cli.Command, err error, isSubcommand bool) error {
		color.Red.Println(err.Error())
		return nil
	},
}

func commandIosDl(ctx context.Context, c *cli.Command) error {
	if err := browser.OpenURL(appStoreURL); err != nil {
		fmt.Printf("Couldn't open a browser. The app is at %s\n", appStoreURL)
		return nil
	}
	color.Green.Printf("Opening %s in your default browser\n", appStoreURL)
	return nil
}
