package commands

import (
	"context"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

var CodexCommand = &cli.Command{
	Name:  "codex",
	Usage: "OpenAI Codex integration commands",
	Commands: []*cli.Command{
		CodexInstallCommand,
		CodexUninstallCommand,
		CodexBackfillCommand,
		AICodeProjectsCommand,
	},
}

var CodexInstallCommand = &cli.Command{
	Name:         "install",
	Aliases:      []string{"i"},
	Usage:        "Install Codex OTEL configuration to ~/.codex/config.toml",
	Action:       commandCodexInstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

var CodexUninstallCommand = &cli.Command{
	Name:         "uninstall",
	Aliases:      []string{"u"},
	Usage:        "Remove ShellTime OTEL configuration from ~/.codex/config.toml",
	Action:       commandCodexUninstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandCodexInstall(ctx context.Context, c *cli.Command) error {
	if err := installCodexOtelConfig(); err != nil {
		return err
	}
	printInstallEnding("Restart Codex if it's open.")
	return nil
}

// installCodexOtelConfig is `codex install` without what comes next, which init says in its own
// words.
func installCodexOtelConfig() error {
	service := model.NewCodexOtelConfigService()

	if err := service.Install(); err != nil {
		color.Red.Printf("❌ Codex telemetry not installed: %v\n", err)
		return reported(err)
	}

	color.Green.Printf("✅ Codex telemetry installed in %s\n", tildePath(service.ConfigPath()))
	return nil
}

func commandCodexUninstall(ctx context.Context, c *cli.Command) error {
	service := model.NewCodexOtelConfigService()

	if err := service.Uninstall(); err != nil {
		color.Red.Printf("❌ Codex telemetry not removed: %v\n", err)
		return reported(err)
	}

	color.Green.Printf("✅ Codex telemetry removed from %s\n", tildePath(service.ConfigPath()))
	return nil
}
