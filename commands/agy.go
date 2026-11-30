package commands

import (
	"github.com/urfave/cli/v2"
)

var AgyCommand = &cli.Command{
	Name:    "agy",
	Aliases: []string{"antigravity"},
	Usage:   "Google Antigravity integration commands",
	Subcommands: []*cli.Command{
		AgyInstallCommand,
		AgyUninstallCommand,
		AgyBackfillCommand,
	},
}

var AgyInstallCommand = &cli.Command{
	Name:    "install",
	Aliases: []string{"i"},
	Usage:   "Install the ShellTime hooks into the current repository's .agents/hooks.json (Antigravity app, agy CLI and its Gemini API sandbox), or with --global into ~/.gemini/config/hooks.json",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "global",
			Aliases: []string{"g"},
			Usage:   "install into ~/.gemini/config/hooks.json, which Antigravity runs in every workspace on this machine (its Gemini API sandbox reads only a repository's hooks)",
		},
	},
	Action: commandAgyInstall,
}

var AgyUninstallCommand = &cli.Command{
	Name:    "uninstall",
	Aliases: []string{"u"},
	Usage:   "Remove the ShellTime hooks from the current repository's .agents/hooks.json and ~/.gemini/config/hooks.json, or with --global from ~/.gemini/config/hooks.json only",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "global",
			Aliases: []string{"g"},
			Usage:   "remove only the ShellTime hooks in ~/.gemini/config/hooks.json, leaving the repository's",
		},
	},
	Action: commandAgyUninstall,
}

func commandAgyInstall(c *cli.Context) error {
	if err := installAgentHooks(antigravityHooks, globalFlag(c)); err != nil {
		return err
	}
	printAgentHooksPrivacyNote("Antigravity")
	return nil
}

func commandAgyUninstall(c *cli.Context) error {
	return uninstallAgentHooks(antigravityHooks, globalFlag(c))
}
