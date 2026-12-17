package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/malamtime/cli/stloader"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/attribute"
)

var QueryCommand *cli.Command = &cli.Command{
	Name:         "query",
	Aliases:      []string{"q"},
	Usage:        "Query AI for command suggestions",
	Action:       commandQuery,
	StopOnNthArg: flagsEndAtFirstArg,
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:  "show-context",
			Usage: "print the request (query and collected context) without calling the AI",
		},
	},
	Description: `Query AI for command suggestions based on your prompt.

Unless ai.shareContext is false, the request includes context about where
you run it: working directory, git state, project scripts and package
manager, installed tools, a directory listing and machine info. Your AI
Context from shelltime.xyz settings is applied as well.

Examples:
  shelltime query "get the top 5 memory-using processes"
  shelltime q "find all files modified in the last 24 hours"
  shelltime q "show disk usage for current directory"
  shelltime q --show-context "run the tests"`,
}

func commandQuery(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "query")
	defer span.End()

	showContext := c.Bool("show-context")

	// Check if AI service is initialized (a dry run never calls it)
	if aiService == nil && !showContext {
		color.Red.Println("AI service is not configured")
		return reported(fmt.Errorf("AI service is not available"))
	}

	// Get the query from command arguments
	args := c.Args().Slice()
	if len(args) == 0 {
		color.Red.Println("Please provide a query")
		return reported(fmt.Errorf("query is required"))
	}

	query := strings.Join(args, " ")

	// Read config to get endpoint/token
	cfg, err := configService.ReadConfigFile(ctx)
	if err != nil {
		color.Red.Printf("Failed to read config: %v\n", err)
		return reported(fmt.Errorf("failed to read config: %w", err))
	}

	endpoint := model.Endpoint{
		APIEndpoint: cfg.APIEndpoint,
		Token:       cfg.Token,
	}

	var l *stloader.Loader
	if !showContext {
		l = stloader.NewLoader(stloader.LoaderConfig{
			Text:          "Collecting context...",
			EnableShining: true,
			BaseColor:     stloader.RGB{R: 100, G: 180, B: 255},
		})
		l.Start()
	}

	// Get system context
	systemContext, err := getSystemContext(query, cfg.AI)
	if err != nil {
		slog.Warn("Failed to get system context", slog.Any("err", err))
	}
	if shareContextEnabled(cfg.AI) {
		start := time.Now()
		systemContext.Context = gatherQueryContextFn(ctx, systemContext.Pwd)
		span.SetAttributes(attribute.Int64("query.context_ms", time.Since(start).Milliseconds()))
	}

	if showContext {
		return printQueryRequest(systemContext)
	}

	l.UpdateText("Querying AI...")

	var result strings.Builder
	firstToken := true

	// Stream the AI response
	err = aiService.QueryCommandStream(ctx, systemContext, endpoint, func(token string) {
		if firstToken {
			l.Stop()
			color.Green.Printf("Suggested command:\n")
			firstToken = false
		}
		fmt.Print(token)
		result.WriteString(token)
	})

	if firstToken {
		// No tokens received, stop loader
		l.Stop()
	}

	if err != nil {
		if !firstToken {
			fmt.Println()
		}
		color.Red.Printf("Failed to query AI: %v\n", err)
		return reported(err)
	}

	// Print newline after streaming
	fmt.Println()

	newCommand := strings.TrimSpace(result.String())

	// Check auto-run configuration
	if cfg.AI != nil && (cfg.AI.Agent.View || cfg.AI.Agent.Edit || cfg.AI.Agent.Delete) {
		// Classify the command
		actionType := model.ClassifyCommand(newCommand)

		// Check if this action type is enabled for auto-run
		canAutoRun := false
		switch actionType {
		case model.ActionView:
			canAutoRun = cfg.AI.Agent.View
		case model.ActionEdit:
			canAutoRun = cfg.AI.Agent.Edit
		case model.ActionDelete:
			canAutoRun = cfg.AI.Agent.Delete
		}

		if canAutoRun {
			// For delete commands, add an extra confirmation
			if actionType == model.ActionDelete {
				color.Yellow.Printf("This is a DELETE command. Are you sure you want to run it? (y/N): ")

				var response string
				fmt.Scanln(&response)
				if strings.ToLower(strings.TrimSpace(response)) != "y" {
					color.Yellow.Printf("Command execution cancelled.\n")
					return nil
				}
			} else {
				color.Green.Printf("Auto-running command...\n")
			}

			// Execute the command
			return executeCommand(ctx, newCommand)
		} else if actionType != model.ActionOther && showQueryTip(cfg) {
			color.Yellow.Printf("\nTip: Run `shelltime config enable ai.agent %s` to let shelltime q run %s commands like this one.\n",
				actionType, actionType)
		}
	} else if showQueryTip(cfg) {
		color.Yellow.Printf("\nTip: Let shelltime q run the commands it suggests:\n")
		color.Yellow.Printf("   shelltime config enable ai.agent view        # read-only commands\n")
		color.Yellow.Printf("   shelltime config enable ai.agent view,edit   # and commands that change files\n")
		color.Yellow.Printf("   Hide tips: shelltime config disable ai.showTips\n")
	}

	return nil
}

// queryTipEvery: shelltime q shows a tip on every queryTipEvery-th call that has one to show,
// so it stays findable without printing on every call.
const queryTipEvery = 5

// queryTipCountPath is where shelltime q counts those calls. A variable so tests keep away from
// the real home.
var queryTipCountPath = func() string {
	return filepath.Join(os.ExpandEnv("$HOME"), model.COMMAND_BASE_STORAGE_FOLDER, "query-tip.count")
}

// showQueryTip reports whether this shelltime q call, which has a tip to show, shows it: tips
// are on and it is the call's turn.
func showQueryTip(cfg model.ShellTimeConfig) bool {
	return shouldShowTips(cfg) && takeQueryTipTurn()
}

// takeQueryTipTurn counts a call that has a tip to show and reports whether it is a
// queryTipEvery-th one. A count that can't be read starts over; one that can't be saved shows
// nothing, so a read-only home stays quiet rather than showing the tip every time.
func takeQueryTipTurn() bool {
	path := queryTipCountPath()
	count := 0
	if data, err := os.ReadFile(path); err == nil {
		count, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	if count < 0 || count >= queryTipEvery {
		count = 0
	}
	count++
	if err := os.WriteFile(path, []byte(strconv.Itoa(count)+"\n"), 0644); err != nil {
		slog.Debug("Failed to save the shelltime q tip count", slog.Any("err", err))
		return false
	}
	return count == queryTipEvery
}

// printQueryRequest prints the request body `shelltime q` would send.
func printQueryRequest(vars model.CommandSuggestVariables) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(vars); err != nil {
		return fmt.Errorf("failed to encode request: %w", err)
	}
	// On stderr so the JSON on stdout can be piped (e.g. into jq)
	fmt.Fprintln(os.Stderr, color.Gray.Sprint("Your AI Context from shelltime.xyz settings is added by the server."))
	return nil
}

// shareContextEnabled reports whether `shelltime q` may send identifying
// context. It defaults to true when ai.shareContext is unset.
func shareContextEnabled(ai *model.AIConfig) bool {
	return ai == nil || ai.ShareContext == nil || *ai.ShareContext
}

func shouldShowTips(cfg model.ShellTimeConfig) bool {
	// If ShowTips is not set (nil), default to true
	if cfg.AI == nil || cfg.AI.ShowTips == nil {
		return true
	}
	return *cfg.AI.ShowTips
}

func executeCommand(ctx context.Context, command string) error {
	// Get the shell to use
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}

	// Create command with shell
	cmd := exec.CommandContext(ctx, shell, "-c", command)

	// Connect stdin, stdout, stderr
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Run the command
	if err := cmd.Run(); err != nil {
		color.Red.Printf("\nCommand failed: %v\n", err)
		// The command's own exit: shelltime exits with its code, as `vault run` does
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return commandExitError{code: ranCommandExit(exitErr), err: err}
		}
		return reported(err)
	}

	return nil
}

func getSystemContext(query string, ai *model.AIConfig) (model.CommandSuggestVariables, error) {
	vars := model.CommandSuggestVariables{
		Shell: currentShell(),
		Os:    runtime.GOOS,
		Query: query,
	}

	// Skip context fields when the user has opted out via config:
	//   ai:
	//     shareContext: false
	if !shareContextEnabled(ai) {
		return vars, nil
	}

	if pwd, err := os.Getwd(); err == nil {
		vars.Pwd = pwd
	}
	if host, err := os.Hostname(); err == nil {
		vars.Hostname = host
	}

	return vars, nil
}
