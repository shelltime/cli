package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"strings"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

// ErrDoctorFoundProblems is returned by `shelltime doctor` when at least one check fails, so the
// process exits non-zero.
var ErrDoctorFoundProblems = errors.New("shelltime doctor found problems")

var DoctorCommand *cli.Command = &cli.Command{
	Name:  "doctor",
	Usage: "Diagnose the shelltime setup and show how to fix any problems",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:  "offline",
			Usage: "skip checks that need the network (token, encryption key, latest version)",
		},
		&cli.StringFlag{
			Name:    "format",
			Aliases: []string{"f"},
			Value:   "table",
			Usage:   "output format (table/json)",
		},
		&cli.BoolFlag{
			Name:  "fix",
			Usage: "after the report, apply the automatic fixes (asks for confirmation)",
		},
		&cli.BoolFlag{
			Name:    "yes",
			Aliases: []string{"y"},
			Usage:   "with --fix, apply the fixes without asking",
		},
	},
	Action:       commandDoctor,
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: func(ctx context.Context, cCtx *cli.Command, err error, isSubcommand bool) error {
		color.Red.Println(err.Error())
		return nil
	},
}

type doctorStatus string

const (
	doctorOK   doctorStatus = "ok"
	doctorInfo doctorStatus = "info"
	doctorWarn doctorStatus = "warn"
	doctorFail doctorStatus = "fail"
	doctorSkip doctorStatus = "skip"
)

// doctorResult is the outcome of one check. Message says what was found in plain language and
// Fix says exactly what to run or change.
type doctorResult struct {
	ID      string       `json:"id"`
	Section string       `json:"section"`
	Status  doctorStatus `json:"status"`
	Message string       `json:"message"`
	Fix     string       `json:"fix,omitempty"`
	AutoFix *doctorFix   `json:"autoFix,omitempty"`
}

// doctorFix is a safe, idempotent fix that `doctor --fix` can apply. Fixes are deduplicated by Key.
type doctorFix struct {
	Key   string                                          `json:"key"`
	Label string                                          `json:"label"`
	Run   func(ctx context.Context, c *cli.Command) error `json:"-"`
}

type doctorSummary struct {
	OK   int `json:"ok"`
	Info int `json:"info"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
	Skip int `json:"skip"`
}

type doctorReport struct {
	Version string         `json:"version"`
	OS      string         `json:"os"`
	Arch    string         `json:"arch"`
	Summary doctorSummary  `json:"summary"`
	Checks  []doctorResult `json:"checks"`
}

func commandDoctor(ctx context.Context, c *cli.Command) error {
	format := c.String("format")
	if format != "table" && format != "json" {
		return fmt.Errorf("unsupported format: %s (use table or json)", format)
	}
	fix := c.Bool("fix")
	if fix && format == "json" {
		return fmt.Errorf("--fix can't be combined with --format json")
	}

	baseFolder := os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER)
	if info, err := os.Stat(baseFolder); err == nil && info.IsDir() {
		SetupLogger(baseFolder)
	} else if !SKIP_LOGGER_SETTINGS {
		// Don't create ~/.shelltime just to log, and keep library logs out of the report.
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	}

	opts := doctorOptions{offline: c.Bool("offline")}

	if format == "json" {
		results := runDoctorChecks(ctx, opts)
		if err := writeDoctorJSON(results); err != nil {
			return err
		}
		return doctorOutcome(results)
	}

	color.Gray.Println("Checking your setup...")
	results := runDoctorChecks(ctx, opts)
	printDoctorReport(results)

	fixes := collectDoctorFixes(results)
	summary := summarizeDoctor(results)
	switch {
	case fix && len(fixes) == 0 && summary.Fail+summary.Warn > 0:
		color.Yellow.Println("\nNone of these problems can be fixed automatically; follow the steps above.")
	case fix && len(fixes) > 0:
		if applyDoctorFixes(ctx, c, fixes, c.Bool("yes")) {
			color.Cyan.Println("\nChecking again...")
			results = runDoctorChecks(ctx, opts)
			printDoctorSummary(results, false)
		}
	case len(fixes) > 0:
		color.Cyan.Printf("\nRun `shelltime doctor --fix` to apply the %d auto-fixable ones.\n", len(fixes))
	}

	return doctorOutcome(results)
}

func doctorOutcome(results []doctorResult) error {
	if summarizeDoctor(results).Fail > 0 {
		return ErrDoctorFoundProblems
	}
	return nil
}

func summarizeDoctor(results []doctorResult) doctorSummary {
	var s doctorSummary
	for _, r := range results {
		switch r.Status {
		case doctorOK:
			s.OK++
		case doctorInfo:
			s.Info++
		case doctorWarn:
			s.Warn++
		case doctorFail:
			s.Fail++
		case doctorSkip:
			s.Skip++
		}
	}
	return s
}

func doctorVersion() string {
	if commitID == "" {
		return "dev"
	}
	return commitID
}

func writeDoctorJSON(results []doctorResult) error {
	report := doctorReport{
		Version: doctorVersion(),
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Summary: summarizeDoctor(results),
		Checks:  results,
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal doctor report: %w", err)
	}
	_, err = fmt.Fprintln(doctorOut, string(data))
	return err
}

// printDoctorReport prints the checks by section, then the summary. A section whose every check was
// skipped (an agent that isn't on this machine) is a line under "Not checked" at the end.
func printDoctorReport(results []doctorResult) {
	checked := map[string]bool{}
	for _, r := range results {
		if r.Status != doctorSkip {
			checked[r.Section] = true
		}
	}

	section := ""
	var notChecked []doctorResult
	for _, r := range results {
		if !checked[r.Section] {
			notChecked = append(notChecked, r)
			continue
		}
		if r.Section != section {
			printSectionHeader(r.Section)
			section = r.Section
		}
		printDoctorResult(r)
	}
	if len(notChecked) > 0 {
		printSectionHeader("Not checked")
		for _, r := range notChecked {
			printDoctorResult(r)
		}
	}
	printDoctorSummary(results, true)
}

// printDoctorResult prints what a check found. How to fix a problem is left to the summary's
// "How to fix" list, so only what isn't a problem has its tip here.
func printDoctorResult(r doctorResult) {
	switch r.Status {
	case doctorOK:
		printSuccess(r.Message)
	case doctorInfo:
		printInfo(r.Message)
	case doctorWarn:
		printWarning(r.Message)
	case doctorFail:
		printError(r.Message)
	case doctorSkip:
		printSkip(r.Message)
	}
	if r.Fix != "" && r.Status != doctorWarn && r.Status != doctorFail {
		color.Gray.Printf("    → %s\n", r.Fix)
	}
}

// doctorAction is one step of the "How to fix" list together with the problems it resolves.
type doctorAction struct {
	fix      string
	auto     bool
	problems []doctorResult
}

// groupDoctorActions groups warnings and failures by the action that fixes them (the auto-fix key,
// else the fix text), so one command that solves several problems is listed once. Actions that fix
// a failure come first.
func groupDoctorActions(results []doctorResult) []*doctorAction {
	var actions []*doctorAction
	byKey := map[string]*doctorAction{}
	for _, status := range []doctorStatus{doctorFail, doctorWarn} {
		for _, r := range results {
			if r.Status != status {
				continue
			}
			key := "fix:" + r.Fix
			if r.AutoFix != nil {
				key = "auto:" + r.AutoFix.Key
			}
			if r.Fix == "" {
				key = "id:" + r.ID
			}
			action, ok := byKey[key]
			if !ok {
				action = &doctorAction{fix: r.Fix, auto: r.AutoFix != nil}
				byKey[key] = action
				actions = append(actions, action)
			}
			action.problems = append(action.problems, r)
		}
	}
	return actions
}

// printDoctorSummary prints the counts and the "How to fix" list. underReport says the problems
// were just listed, so the list needs only the steps, and tags those `doctor --fix` can handle;
// after the fixes ran, each step names the problems it is for.
func printDoctorSummary(results []doctorResult, underReport bool) {
	s := summarizeDoctor(results)
	counts := fmt.Sprintf("%d passed · %s · %d failed · %d skipped", s.OK, countOf(s.Warn, "warning"), s.Fail, s.Skip)

	actions := groupDoctorActions(results)
	if len(actions) == 0 {
		color.Green.Printf("\n✓ Everything looks good: %s\n", counts)
		return
	}
	fmt.Printf("\n%s\n", counts)

	printSectionHeader("How to fix")
	for i, action := range actions {
		heading := action.fix
		if heading == "" {
			heading = action.problems[0].Message
		}
		auto := ""
		if underReport && action.auto {
			auto = color.Green.Render(" (auto-fixable)")
		}
		fmt.Printf("  %d. %s%s\n", i+1, heading, auto)
		if underReport || action.fix == "" {
			continue
		}
		for _, r := range action.problems {
			mark := color.Yellow.Render("⚠️")
			if r.Status == doctorFail {
				mark = color.Red.Render("✗")
			}
			color.Gray.Printf("     %s [%s] %s\n", mark, r.Section, r.Message)
		}
	}
}

// collectDoctorFixes returns the automatic fixes for every failure, then every warning, once per Key.
func collectDoctorFixes(results []doctorResult) []*doctorFix {
	var fixes []*doctorFix
	for _, action := range groupDoctorActions(results) {
		for _, r := range action.problems {
			if r.AutoFix != nil {
				fixes = append(fixes, r.AutoFix)
				break
			}
		}
	}
	return fixes
}

// applyDoctorFixes asks for confirmation (unless assumeYes) and runs the fixes. It reports whether
// any fix was attempted.
func applyDoctorFixes(ctx context.Context, c *cli.Command, fixes []*doctorFix, assumeYes bool) bool {
	printSectionHeader("Automatic fixes")
	for i, f := range fixes {
		fmt.Printf("  %d. %s\n", i+1, f.Label)
	}

	if !assumeYes {
		fmt.Printf("\nApply %d fix(es)? [y/N]: ", len(fixes))
		answer, _ := bufio.NewReader(doctorStdin).ReadString('\n')
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer != "y" && answer != "yes" {
			color.Yellow.Println("No changes made.")
			return false
		}
	}

	for _, f := range fixes {
		color.Cyan.Printf("\n→ %s\n", f.Label)
		if err := f.Run(ctx, c); err != nil {
			// A fix that printed why it failed (reported) gets the status line alone
			if _, ok := errors.AsType[reportedError](err); ok {
				printError("Fix failed.")
			} else {
				printError(fmt.Sprintf("Fix failed: %v", err))
			}
			continue
		}
		printSuccess("Done.")
	}
	return true
}

func printSectionHeader(title string) {
	color.Style{color.FgCyan, color.OpBold}.Println("\n" + title)
}

func printSuccess(message string) {
	color.Green.Printf("  ✓ %s\n", message)
}

func printError(message string) {
	color.Red.Printf("  ✗ %s\n", message)
}

func printWarning(message string) {
	color.Yellow.Printf("  ⚠️ %s\n", message)
}

func printInfo(message string) {
	color.Gray.Printf("  ℹ️ %s\n", message)
}

func printSkip(message string) {
	color.Gray.Printf("  - %s\n", message)
}
