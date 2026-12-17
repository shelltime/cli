// cli/commands/hooks.go
package commands

import "github.com/urfave/cli/v3"

var HooksCommand = &cli.Command{
	Name:  "hooks",
	Usage: "shelltime hooks management",
	Commands: []*cli.Command{
		HooksInstallCommand,
		HooksUninstallCommand,
	},
}
