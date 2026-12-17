package commands

import (
	"context"

	"github.com/urfave/cli/v3"
)

var CursorCommand = &cli.Command{
	Name:  "cursor",
	Usage: "Cursor integration commands",
	Commands: []*cli.Command{
		CursorInstallCommand,
		CursorUninstallCommand,
		CursorBackfillCommand,
	},
}

var CursorInstallCommand = &cli.Command{
	Name:    "install",
	Aliases: []string{"i"},
	Usage:   "Install the ShellTime hooks into the current repository's .cursor/hooks.json (Cursor IDE, cursor-agent and Cloud Agents), or with --global into ~/.cursor/hooks.json",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "global",
			Aliases: []string{"g"},
			Usage:   "install into ~/.cursor/hooks.json, which Cursor runs in every folder on this machine (Cloud Agents run only a repository's hooks)",
		},
	},
	Action:       commandCursorInstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

var CursorUninstallCommand = &cli.Command{
	Name:    "uninstall",
	Aliases: []string{"u"},
	Usage:   "Remove the ShellTime hooks from the current repository's .cursor/hooks.json and ~/.cursor/hooks.json, or with --global from ~/.cursor/hooks.json only",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "global",
			Aliases: []string{"g"},
			Usage:   "remove only the ShellTime hooks in ~/.cursor/hooks.json, leaving the repository's",
		},
	},
	Action:       commandCursorUninstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandCursorInstall(ctx context.Context, c *cli.Command) error {
	if err := installAgentHooks(cursorHooks, globalFlag(ctx, c)); err != nil {
		return err
	}
	printAgentHooksPrivacyNote("Cursor")
	return nil
}

func commandCursorUninstall(ctx context.Context, c *cli.Command) error {
	return uninstallAgentHooks(cursorHooks, globalFlag(ctx, c))
}
