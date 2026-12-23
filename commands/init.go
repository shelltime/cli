package commands

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"

	"github.com/gookit/color"
	"github.com/urfave/cli/v3"
)

// ErrInitIncomplete is init's error when a step failed and init went on with the others:
// init has printed what failed and how to finish it.
var ErrInitIncomplete = errors.New("shelltime init did not finish every step")

var InitCommand *cli.Command = &cli.Command{
	Name:  "init",
	Usage: "Initialize shelltime: authenticate, install hooks, start daemon, and configure AI code integrations",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:     "token",
			Aliases:  []string{"t"},
			Usage:    "Authentication token",
			Required: false,
		},
		emailFlag,
		qrcodeFlag,
		&cli.BoolFlag{
			Name:  "verbose",
			Usage: "Print every step's details instead of one line per step",
		},
	},
	Action:       commandInit,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandInit(ctx context.Context, c *cli.Command) error {
	verbose := c.Bool("verbose")
	color.Yellow.Println("Initializing ShellTime...")

	// Step 1: Authenticate
	if err := authenticate(ctx, c, verbose); err != nil {
		return err
	}
	if !verbose {
		color.Green.Println("✅ Signed in")
	}

	// Step 2: Install shell hooks. A shell that fails doesn't stop the other steps.
	if verbose {
		if err := commandHooksInstall(ctx, c); err != nil {
			return err
		}
	} else if shellHooksInstallable(ctx) {
		printHookSummary(installShellHooks())
	}

	// Step 3: Install daemon service. A machine that can't run it (no systemd, a container)
	// still gets the agents' configs, so `shelltime daemon install` is all that's left once
	// the problem is fixed.
	daemonErr := runInitStep(verbose, func() error { return commandDaemonInstall(ctx, c) })
	printDaemonStep(verbose, daemonErr)

	// Steps 4 and 5: Claude Code, Codex, and (when detected) Grok Build OTEL configuration
	ccErr := runInitStep(verbose, func() error {
		_, err := installCCOtelConfig()
		return err
	})
	codexErr := runInitStep(verbose, installCodexOtelConfig)
	agents := []agentSetupStep{
		{name: "Claude Code", config: "Claude Code OTEL config", retry: "shelltime cc install", err: ccErr},
		{name: "Codex", config: "Codex OTEL config", retry: "shelltime codex install", err: codexErr},
	}
	if grokTUIDetected(initLookPath) {
		grokErr := runInitStep(verbose, installGrokOtelConfig)
		agents = append(agents, agentSetupStep{
			name:   "Grok Build",
			config: "Grok Build OTEL config",
			retry:  "shelltime grok install --otel-only",
			err:    grokErr,
		})
	}

	printAgentTelemetrySummary(verbose, agents)
	// Step 6: the agents without OTEL take hooks in each project's repository, which init has
	// none of, so it says how to add them on machines that have the agents
	printProjectAgentHooksHint(initLookPath)

	return finishInit(daemonErr, agents)
}

// printDaemonStep reports the daemon step: its failure, unless the step printed it in
// its own words (reported), or, quiet, one line that it worked.
func printDaemonStep(verbose bool, err error) {
	if _, ok := errors.AsType[reportedError](err); ok {
		return
	}
	if err != nil {
		color.Red.Printf("❌ Failed to install the daemon: %v\n", err)
	} else if !verbose {
		color.Green.Println("✅ Daemon installed and running")
	}
}

// finishInit prints init's closing lines and returns its result: ErrInitIncomplete when
// the daemon or an agent's telemetry failed to install, after saying how to finish.
func finishInit(daemonErr error, agents []agentSetupStep) error {
	names := make([]string, 0, len(agents))
	var configured []string
	var failed []agentSetupStep
	for _, a := range agents {
		names = append(names, a.name)
		if a.err != nil {
			failed = append(failed, a)
		} else {
			configured = append(configured, a.name)
		}
	}
	color.Println()
	switch {
	case daemonErr != nil:
		// An agent whose own step failed is named below with its own fix, not here:
		// the daemon alone won't track it
		printInitWithoutDaemon(configured)
	case len(failed) > 0:
		failedNames := make([]string, len(failed))
		for i, a := range failed {
			failedNames[i] = a.name
		}
		color.Yellow.Printf("ShellTime is set up, except for %s.\n", joinWithAnd(failedNames))
		color.Normal.Println("Commands are tracked from a new terminal.")
	default:
		color.Green.Println("ShellTime is ready.")
		color.Normal.Printf("Open a new terminal to start tracking commands, and restart any running %s sessions.\n", joinWithOr(names))
		return nil
	}
	for _, a := range failed {
		color.Normal.Printf("To track %s, fix the problem above, then run `%s`.\n", a.name, a.retry)
	}
	return ErrInitIncomplete
}

// printInitWithoutDaemon closes an init whose daemon failed to install: what works without
// it, what doesn't, and the one command that finishes the setup.
func printInitWithoutDaemon(agents []string) {
	color.Yellow.Println("ShellTime is set up, except for the daemon.")
	color.Normal.Println("Commands are still tracked, a little slower, from a new terminal.")
	if len(agents) == 0 {
		color.Normal.Println("To finish it, fix the problem above, then run `shelltime daemon install`.")
		return
	}
	color.Normal.Printf("%s activity reaches ShellTime only through the daemon: fix the problem above, then run `shelltime daemon install`.\n", joinWithAnd(agents))
}

// initLookPath finds the coding agents init sets up; replaced in tests.
var initLookPath = exec.LookPath

// agentSetupStep is the outcome of setting up one coding agent's telemetry in init.
type agentSetupStep struct {
	name   string // the agent, e.g. Claude Code
	config string // what was installed, e.g. Claude Code OTEL config
	retry  string // the command that installs it again, e.g. shelltime cc install
	err    error
}

// initStepOutput is where a quiet step's held-back output goes when the step fails.
// Replaced in tests.
var initStepOutput io.Writer = os.Stdout

// runInitStep runs one step of init. With --verbose the step prints everything, as its
// own command does. Otherwise its progress lines, all printed through gookit/color, are
// held back: dropped when the step succeeds, printed when it fails, so a failure still
// shows what led to it.
func runInitStep(verbose bool, step func() error) error {
	if verbose {
		return step()
	}

	var held bytes.Buffer
	color.SetOutput(&held)
	err := func() error {
		defer color.ResetOutput()
		return step()
	}()
	if err != nil {
		_, _ = initStepOutput.Write(held.Bytes())
	}
	return err
}

// printProjectAgentHooksHint says how to track the detected agents whose hooks go into each
// project's repository, or with --global into every folder: Grok Build and Antigravity. Not on
// Windows, where their install refuses.
func printProjectAgentHooksHint(lookPath func(string) (string, error)) {
	if agentHooksGOOS == "windows" {
		return
	}
	var agents, commands []string
	if cursorHooksDetected(lookPath) {
		agents = append(agents, "Grok Build")
		commands = append(commands, "`shelltime grok install`")
	}
	if antigravityDetected(lookPath) {
		agents = append(agents, "Antigravity")
		commands = append(commands, "`shelltime agy install`")
	}
	if len(agents) == 0 {
		return
	}
	color.Yellow.Printf("To track %s, run %s in each project's repository and commit the hook file,\n", joinWithAnd(agents), joinWithAnd(commands))
	color.Yellow.Println("or add --global to track every folder on this machine (cloud agents run only a repository's hooks).")
}

// printAgentTelemetrySummary reports the coding agent steps: a line per failure, and,
// quiet, one line for the ones that worked.
func printAgentTelemetrySummary(verbose bool, agents []agentSetupStep) {
	var configured []string
	for _, a := range agents {
		if a.err != nil {
			// A step that already printed why it failed (reported) isn't printed again
			if _, ok := errors.AsType[reportedError](a.err); !ok {
				color.Red.Printf("❌ Failed to install %s: %v\n", a.config, a.err)
			}
			continue
		}
		configured = append(configured, a.name)
	}
	if verbose || len(configured) == 0 {
		return
	}
	color.Green.Printf("✅ %s telemetry configured\n", joinWithAnd(configured))
}
