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
	printCodexPrivacyNote()
	return nil
}

// installCodexOtelConfig is `codex install` without the privacy note, which init leaves out.
func installCodexOtelConfig() error {
	color.Yellow.Println("Installing Codex OTEL configuration...")

	service := model.NewCodexOtelConfigService()

	if err := service.Install(); err != nil {
		color.Red.Printf("Failed to install Codex OTEL config: %v\n", err)
		return reported(err)
	}

	color.Green.Println("Codex OTEL configuration has been installed to ~/.codex/config.toml")
	color.Yellow.Println("The Codex CLI will now send telemetry to ShellTime daemon. Restart Codex if it's open.")
	return nil
}

// printCodexPrivacyNote says what the installed config sends beyond token counts.
func printCodexPrivacyNote() {
	color.Gray.Println("Privacy: besides usage, Codex now sends your prompts, tool details (shell commands, patches")
	color.Gray.Println("and other tool arguments, truncated tool output, tool errors), its final responses and the")
	color.Gray.Println("rationale of its automated approval reviews to your ShellTime account. To keep any of them out,")
	color.Gray.Println("set otel.log_user_prompt, otel.log_agent_responses or otel.log_guardian_assessments to false")
	color.Gray.Println("in ~/.codex/config.toml (re-running install resets them).")
}

func commandCodexUninstall(ctx context.Context, c *cli.Command) error {
	color.Yellow.Println("Removing Codex OTEL configuration...")

	service := model.NewCodexOtelConfigService()

	if err := service.Uninstall(); err != nil {
		color.Red.Printf("Failed to uninstall Codex OTEL config: %v\n", err)
		return reported(err)
	}

	color.Green.Println("Codex OTEL configuration has been removed from ~/.codex/config.toml")

	return nil
}
