package commands

import "github.com/urfave/cli/v3"

var DaemonCommand *cli.Command = &cli.Command{
	Name:  "daemon",
	Usage: "shelltime daemon service",
	Commands: []*cli.Command{
		DaemonStatusCommand,
		DaemonInstallCommand,
		DaemonUninstallCommand,
		DaemonReinstallCommand,
	},
}
