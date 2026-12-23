package commands

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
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

	// Step 1: sign in, unless the saved sign-in still works
	account, err := initSignIn(ctx, c, verbose)
	if err != nil {
		return err
	}
	printSignedIn(account)

	// Step 2: Install shell hooks. A shell that fails doesn't stop the other steps.
	var hooks []model.HookInstallResult
	if shellHooksInstallable(ctx) {
		hooks = installShellHooks()
		if verbose {
			printHookResults(hooks)
		} else {
			printHookProblems(hooks)
		}
	}

	// Step 3: Install daemon service. A machine that can't run it (no systemd, a container)
	// still gets the agents' configs, so `shelltime daemon install` is all that's left once
	// the problem is fixed.
	daemonErr := runInitStep(verbose, func() error { return initInstallDaemon(ctx, c) })
	printDaemonStep(verbose, daemonErr, daemonErr == nil && waitForInitDaemon(account.config.SocketPath))

	// Steps 4 and 5: Claude Code, Codex, and (when detected) Grok Build OTEL configuration.
	// Claude Code and Codex get theirs also when they aren't here yet, for the day they are;
	// looked for first, since their config creates the folder an install would have
	claudeFound, codexFound := claudeCodeDetected(initLookPath), codexDetected(initLookPath)
	ccChanged, ccErr := changesFile(model.NewClaudeSettingsAICodeOtelEnvService().SettingsPath(), func() error {
		return runInitStep(verbose, func() error {
			_, err := installCCOtelConfig()
			return err
		})
	})
	codexChanged, codexErr := changesFile(model.NewCodexOtelConfigService().ConfigPath(), func() error {
		return runInitStep(verbose, installCodexOtelConfig)
	})
	agents := []agentSetupStep{
		{name: "Claude Code", config: "Claude Code OTEL config", retry: "shelltime cc install", absent: !claudeFound, changed: ccChanged, err: ccErr},
		{name: "Codex", config: "Codex OTEL config", retry: "shelltime codex install", absent: !codexFound, changed: codexChanged, err: codexErr},
	}
	if grokTUIDetected(initLookPath) {
		grokChanged, grokErr := changesFile(model.NewGrokOtelConfigService().ConfigPath(), func() error {
			return runInitStep(verbose, installGrokOtelConfig)
		})
		agents = append(agents, agentSetupStep{
			name:    "Grok Build",
			config:  "Grok Build OTEL config",
			retry:   "shelltime grok install --otel-only",
			changed: grokChanged,
			err:     grokErr,
		})
	}
	printAgentFailures(agents)

	// Step 6: the agents without OTEL take hooks, which init leaves to the user: in every
	// folder (--global) or in the repositories they choose
	setup := newInitSetup(hooks, agents, hookAgentsFound(initLookPath))
	printConnected(verbose, setup)

	return finishInit(account, setup, daemonErr, agents)
}

// printDaemonStep reports the daemon step: its failure, unless the step printed it in
// its own words (reported); that the daemon runs, quiet, once it answers; or that it was
// installed and doesn't answer.
func printDaemonStep(verbose bool, err error, answers bool) {
	if _, ok := errors.AsType[reportedError](err); ok {
		return
	}
	switch {
	case err != nil:
		color.Red.Printf("✗ Failed to install the daemon: %v\n", err)
	case !answers:
		printNotDone("Daemon installed, but it isn't answering yet", "shelltime doctor --fix")
	case !verbose:
		color.Green.Println("✓ Daemon running")
	}
}

// finishInit prints init's closing lines and returns its result: ErrInitIncomplete when
// the daemon or an agent's telemetry failed to install, after saying how to finish.
func finishInit(account initAccount, setup initSetup, daemonErr error, agents []agentSetupStep) error {
	var configured []string
	var failed []agentSetupStep
	for _, a := range agents {
		switch {
		case a.err != nil:
			failed = append(failed, a)
		case !a.absent:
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
		printNextStep(account, setup, time.Now())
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
	name    string // the agent, e.g. Claude Code
	config  string // what was installed, e.g. Claude Code OTEL config
	retry   string // the command that installs it again, e.g. shelltime cc install
	absent  bool   // set up for later: the agent isn't on this computer
	changed bool   // its config wasn't there before: sessions that are open don't have it
	err     error
}

// changesFile runs step and reports whether the file at path holds something else after it.
func changesFile(path string, step func() error) (bool, error) {
	before, _ := os.ReadFile(path)
	err := step()
	after, _ := os.ReadFile(path)
	return !bytes.Equal(before, after), err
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

// printAgentFailures prints a line per coding agent whose setup failed.
func printAgentFailures(agents []agentSetupStep) {
	for _, a := range agents {
		if a.err == nil {
			continue
		}
		// A step that already printed why it failed (reported) isn't printed again
		if _, ok := errors.AsType[reportedError](a.err); !ok {
			color.Red.Printf("✗ Failed to install %s: %v\n", a.config, a.err)
		}
	}
}
