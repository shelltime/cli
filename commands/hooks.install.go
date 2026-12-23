package commands

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

var HooksInstallCommand = &cli.Command{
	Name:         "install",
	Usage:        "Install shelltime shell hooks",
	Action:       commandHooksInstall,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandHooksInstall(ctx context.Context, c *cli.Command) error {
	if !shellHooksInstallable(ctx) {
		return nil
	}

	printHooksHeader()
	printHookResults(installShellHooks())
	return nil
}

// printHooksHeader opens the hook installers' own lines.
func printHooksHeader() {
	color.Yellow.Println("🔍 Starting hooks installation...")
}

// shellHooksInstallable reports whether shell hooks can be installed here, after saying
// why not when they can't.
func shellHooksInstallable(ctx context.Context) bool {
	if skippedInAICloudOnly(configForAICloudOnly(ctx), "Shell hooks not installed") {
		return false
	}

	binFolder := os.ExpandEnv(fmt.Sprintf("$HOME/%s/bin", model.COMMAND_BASE_STORAGE_FOLDER))
	_, binFolderErr := os.Stat(binFolder)
	_, lookPathErr := exec.LookPath("shelltime")
	if os.IsNotExist(binFolderErr) && lookPathErr != nil {
		color.Red.Println("📁 shelltime binary not found.")
		color.Red.Println("Install via Homebrew:  brew install shelltime/tap/shelltime")
		color.Red.Println("Or via curl installer: curl -sSL https://shelltime.xyz/i | bash")
		return false
	}
	return true
}

// installShellHooks installs the hooks of the shells the user has: those with a config
// file, and the login shell.
func installShellHooks() []model.HookInstallResult {
	return model.InstallShellHooks(model.ShellHookServices(), os.Getenv("SHELL"))
}

// printHookResults prints a line per shell, for `hooks install` and `init --verbose`.
func printHookResults(results []model.HookInstallResult) {
	var skipped []string
	for _, r := range results {
		switch r.Status {
		case model.HookInstalled:
			color.Green.Printf("✅ Installed the %s hook in %s\n", r.Shell, tildePath(r.ConfigPath))
		case model.HookAlreadyInstalled:
			color.Green.Printf("✅ The %s hook is already installed in %s\n", r.Shell, tildePath(r.ConfigPath))
		case model.HookFailed:
			color.Red.Printf("❌ Failed to install the %s hook: %v\n", r.Shell, r.Err)
		case model.HookSkipped:
			skipped = append(skipped, r.Shell)
		}
	}

	switch {
	case len(skipped) == len(results):
		color.Yellow.Println("⚠️  " + noShellFound(results))
		color.Yellow.Println("Create your shell's config file, then run `shelltime hooks install`.")
	case len(skipped) > 0:
		color.Gray.Printf("Skipped %s: no config file, and not your login shell.\n", joinWithAnd(skipped))
	}
}

// printHookProblems prints what init says about the shell hooks before its line of what is
// connected: the shells whose hook failed, or that no shell has one.
func printHookProblems(results []model.HookInstallResult) {
	skipped := 0
	for _, r := range results {
		switch r.Status {
		case model.HookFailed:
			color.Red.Printf("✗ Failed to install the %s hook: %v\n", r.Shell, r.Err)
		case model.HookSkipped:
			skipped++
		}
	}
	if skipped == len(results) {
		printNotDone(noShellFound(results)+" Create your shell's config file, then run:", "shelltime hooks install")
	}
}

// noShellFound explains why no shell got the hook: none of the config files exists, and $SHELL
// is none of the supported shells.
func noShellFound(results []model.HookInstallResult) string {
	paths := make([]string, 0, len(results))
	for _, r := range results {
		paths = append(paths, tildePath(r.ConfigPath))
	}
	return fmt.Sprintf("No shell hook installed: none of %s exists, and $SHELL isn't zsh, fish or bash.", strings.Join(paths, ", "))
}

// joinWithAnd joins names as "a", "a and b" or "a, b and c".
func joinWithAnd(names []string) string {
	if len(names) <= 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// joinWithOr lists names as "a, b or c".
func joinWithOr(names []string) string {
	if len(names) <= 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// tildePath shows a path under the home directory as ~/...
func tildePath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return path
	}
	if rel, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rel
	}
	return path
}
