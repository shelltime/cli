package commands

import "github.com/urfave/cli/v3"

var ConfigCommand *cli.Command = &cli.Command{
	Name:  "config",
	Usage: "manage shelltime configuration",
	Commands: []*cli.Command{
		ConfigViewCommand,
		ConfigEnableCommand,
		ConfigDisableCommand,
	},
}
