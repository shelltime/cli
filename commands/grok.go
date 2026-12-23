package commands

import (
	"context"
	"errors"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

var GrokCommand = &cli.Command{
	Name:    "grok",
	Aliases: []string{"grok-build", "cursor"},
	Usage:   "Grok Build (formerly Cursor) integration commands",
	Commands: []*cli.Command{
		GrokInstallCommand,
		GrokUninstallCommand,
		GrokBackfillCommand,
		AICodeProjectsCommand,
	},
}

var GrokInstallCommand = &cli.Command{
	Name:    "install",
	Aliases: []string{"i"},
	Usage:   "Install Grok Build OTEL (~/.grok/config.toml) and hooks (.cursor/hooks.json, or --global ~/.cursor/hooks.json)",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "global",
			Aliases: []string{"g"},
			Usage:   "install hooks into ~/.cursor/hooks.json, which Grok Build runs in every folder on this machine (Cloud Agents run only a repository's hooks)",
		},
		&cli.BoolFlag{
			Name:  "otel-only",
			Usage: "only configure Grok Build Terminal UI OpenTelemetry in ~/.grok/config.toml",
		},
		&cli.BoolFlag{
			Name:  "hooks-only",
			Usage: "only install Grok Build Agents Window / Cloud hooks in .cursor/hooks.json",
		},
	},
	Action:       commandGrokInstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

var GrokUninstallCommand = &cli.Command{
	Name:    "uninstall",
	Aliases: []string{"u"},
	Usage:   "Remove ShellTime OTEL config from ~/.grok/config.toml and hooks from .cursor/hooks.json / ~/.cursor/hooks.json",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "global",
			Aliases: []string{"g"},
			Usage:   "remove only the ShellTime hooks in ~/.cursor/hooks.json, leaving the repository's",
		},
		&cli.BoolFlag{
			Name:  "otel-only",
			Usage: "only remove ShellTime OpenTelemetry keys from ~/.grok/config.toml",
		},
		&cli.BoolFlag{
			Name:  "hooks-only",
			Usage: "only remove ShellTime hooks from .cursor/hooks.json / ~/.cursor/hooks.json",
		},
	},
	Action:       commandGrokUninstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandGrokInstall(ctx context.Context, c *cli.Command) error {
	otelOnly := c != nil && c.Bool("otel-only")
	hooksOnly := c != nil && c.Bool("hooks-only")
	global := globalFlag(ctx, c)

	if otelOnly && hooksOnly {
		color.Red.Println("Cannot combine --otel-only and --hooks-only.")
		return reported(cli.Exit("cannot combine --otel-only and --hooks-only", 1))
	}

	// The two are independent: hooks that can't be installed here (the home folder, Windows)
	// don't keep the Terminal UI from reporting.
	var hooksErr, otelErr error
	if !otelOnly {
		hooksErr = installAgentHooks(cursorHooks, global)
	}
	if !hooksOnly {
		otelErr = installGrokOtelConfig()
	}

	if !otelOnly && hooksErr == nil {
		printAgentHooksPrivacyNote("Grok Build")
	}
	if !hooksOnly && otelErr == nil {
		printGrokOtelPrivacyNote()
	}
	return errors.Join(hooksErr, otelErr)
}

func commandGrokUninstall(ctx context.Context, c *cli.Command) error {
	otelOnly := c != nil && c.Bool("otel-only")
	hooksOnly := c != nil && c.Bool("hooks-only")
	global := globalFlag(ctx, c)

	if otelOnly && hooksOnly {
		color.Red.Println("Cannot combine --otel-only and --hooks-only.")
		return reported(cli.Exit("cannot combine --otel-only and --hooks-only", 1))
	}

	if otelOnly {
		return uninstallGrokOtelConfig()
	}
	if hooksOnly || global {
		return uninstallAgentHooks(cursorHooks, global)
	}

	hooksErr := uninstallAgentHooks(cursorHooks, false)
	var otelErr error
	// Also with otel_enabled off, or the gRPC endpoint an older version may have left
	endpoint, err := model.NewGrokOtelConfigService().Endpoint()
	if err != nil || endpoint == model.AICodeOtelHTTPEndpoint || endpoint == model.AICodeOtelEndpoint {
		otelErr = uninstallGrokOtelConfig()
	}
	return errors.Join(hooksErr, otelErr)
}

// installGrokOtelConfig is `grok install --otel-only` without the privacy note, which init leaves out.
func installGrokOtelConfig() error {
	color.Yellow.Println("Installing Grok Build OTEL configuration...")

	service := model.NewGrokOtelConfigService()
	if err := service.Install(); err != nil {
		color.Red.Printf("Failed to install Grok Build OTEL config: %v\n", err)
		return reported(err)
	}

	color.Green.Printf("Grok Build OTEL configuration has been installed to %s\n", tildePath(service.ConfigPath()))
	color.Yellow.Println("Grok Build Terminal UI will now send telemetry to the ShellTime daemon. Restart it if it's open.")
	return nil
}

func uninstallGrokOtelConfig() error {
	color.Yellow.Println("Removing Grok Build OTEL configuration...")

	service := model.NewGrokOtelConfigService()
	if err := service.Uninstall(); err != nil {
		color.Red.Printf("Failed to uninstall Grok Build OTEL config: %v\n", err)
		return reported(err)
	}

	color.Green.Printf("Grok Build OTEL configuration has been removed from %s\n", tildePath(service.ConfigPath()))
	return nil
}

func printGrokOtelPrivacyNote() {
	color.Gray.Println("Privacy: Grok Build OTEL sends your prompts, assistant responses, tool names and details")
	color.Gray.Println("to your ShellTime account (tool content stays off). To turn any of them off, set")
	color.Gray.Println("otel_log_user_prompts, otel_log_assistant_responses or otel_log_tool_details to false")
	color.Gray.Println("under [telemetry] in ~/.grok/config.toml (re-running install resets them).")
}
