package commands

import (
	"context"

	"github.com/gookit/color"
	"github.com/urfave/cli/v3"
)

// DaemonReinstallCommand is also `daemon restart`, the name people reach for
// after a config change. It stays a full reinstall rather than a plain service
// restart: rewriting the service definition is what points it at the current
// binary after an update or a move between Homebrew and the curl installer.
var DaemonReinstallCommand = &cli.Command{
	Name:         "reinstall",
	Aliases:      []string{"restart"},
	Usage:        "Reinstall and restart the shelltime daemon service (uninstall then install)",
	Action:       commandDaemonReinstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandDaemonReinstall(ctx context.Context, c *cli.Command) error {
	if err := daemonUninstall(); err != nil {
		return err
	}
	if err := daemonInstall(ctx, c); err != nil {
		return err
	}

	color.Green.Println("✅ Daemon restarted")
	return nil
}
