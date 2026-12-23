// cli/commands/hooks.uninstall.go
package commands

import (
	"context"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

var HooksUninstallCommand = &cli.Command{
	Name:         "uninstall",
	Usage:        "Uninstall shelltime shell hooks",
	Action:       commandHooksUninstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandHooksUninstall(ctx context.Context, c *cli.Command) error {
	// Create shell services
	zshService := model.NewZshHookService()
	fishService := model.NewFishHookService()
	bashService := model.NewBashHookService()

	// Uninstall hooks for all shells
	if err := zshService.Uninstall(); err != nil {
		color.Red.Printf("❌ Failed to uninstall zsh hook: %v\n", err)
		return reported(err)
	}

	if err := fishService.Uninstall(); err != nil {
		color.Red.Printf("❌ Failed to uninstall fish hook: %v\n", err)
		return reported(err)
	}

	if err := bashService.Uninstall(); err != nil {
		color.Red.Printf("❌ Failed to uninstall bash hook: %v\n", err)
		return reported(err)
	}

	color.Green.Println("✅ Shell hooks uninstalled")
	return nil
}
