package commands

import (
	"context"
	"errors"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

var CCCommand = &cli.Command{
	Name:  "cc",
	Usage: "Claude Code integration commands",
	Commands: []*cli.Command{
		CCInstallCommand,
		CCUninstallCommand,
		CCStatuslineCommand,
		CCBackfillCommand,
		CCPullRequestCommand,
		AICodeProjectsCommand,
	},
}

var CCInstallCommand = &cli.Command{
	Name:         "install",
	Aliases:      []string{"i"},
	Usage:        "Install Claude Code OTEL environment configuration into ~/.claude/settings.json",
	Action:       commandCCInstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

var CCUninstallCommand = &cli.Command{
	Name:         "uninstall",
	Aliases:      []string{"u"},
	Usage:        "Remove Claude Code OTEL environment configuration from ~/.claude/settings.json",
	Action:       commandCCUninstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

// legacyAICodeOtelEnvServices returns the shell rc services that older versions of `cc install`
// wrote the OTEL block to.
func legacyAICodeOtelEnvServices() []model.AICodeOtelEnvService {
	return []model.AICodeOtelEnvService{
		model.NewZshAICodeOtelEnvService(),
		model.NewFishAICodeOtelEnvService(),
		model.NewBashAICodeOtelEnvService(),
	}
}

func commandCCInstall(ctx context.Context, c *cli.Command) error {
	if err := installCCOtelConfig(); err != nil {
		return err
	}
	printInstallEnding("Restart any open Claude Code sessions (terminal, desktop app, IDE).")
	return nil
}

// installCCOtelConfig is `cc install` without what comes next, which init says in its own words.
func installCCOtelConfig() error {
	// settings.json env reaches every Claude Code session (terminal, desktop app, IDE),
	// unlike shell rc exports.
	settingsService := model.NewClaudeSettingsAICodeOtelEnvService()
	if err := settingsService.Install(); err != nil {
		color.Red.Printf("❌ Claude Code telemetry not installed: %v\n", err)
		return reported(err)
	}
	color.Green.Printf("✅ Claude Code telemetry installed in %s\n", tildePath(settingsService.SettingsPath()))

	// Migrate: drop the shell rc blocks written by older versions. Only touch files that have one.
	for _, shellService := range legacyAICodeOtelEnvServices() {
		if shellService.Check() != nil {
			continue
		}
		if err := shellService.Uninstall(); err != nil {
			color.Red.Printf("❌ Failed to remove the older setup from your %s config: %v\n", shellService.ShellName(), err)
			continue
		}
		color.Gray.Printf("   Removed the older setup from your %s config.\n", shellService.ShellName())
	}
	return nil
}

func commandCCUninstall(ctx context.Context, c *cli.Command) error {
	settingsService := model.NewClaudeSettingsAICodeOtelEnvService()
	err := settingsService.Uninstall()
	if err != nil {
		color.Red.Printf("❌ Claude Code telemetry not removed: %v\n", err)
	} else {
		color.Green.Printf("✅ Claude Code telemetry removed from %s\n", tildePath(settingsService.SettingsPath()))
	}

	// Also clean up shell rc blocks written by older versions
	for _, shellService := range legacyAICodeOtelEnvServices() {
		if shellErr := shellService.Uninstall(); shellErr != nil {
			color.Red.Printf("❌ Failed to remove the older setup from your %s config: %v\n", shellService.ShellName(), shellErr)
			err = errors.Join(err, shellErr)
		}
	}
	if err != nil {
		return reported(err)
	}
	return nil
}
