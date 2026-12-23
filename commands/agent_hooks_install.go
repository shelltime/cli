package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

// agentHooksFile is an agent's hook file ShellTime registers in or removes itself from.
type agentHooksFile interface {
	Install() error
	Uninstall() error
	Status() (model.AgentHooksStatus, error)
	Path() string
}

// agentHooksGOOS is the platform install checks; replaced in tests.
var agentHooksGOOS = runtime.GOOS

// agentHooks describes one agent for `<agent> install` and `<agent> uninstall`.
type agentHooks struct {
	name string // the agent, as messages name it
	// project is the hook file of the project at root, the one ShellTime installs into by default
	project func(root string) agentHooksFile
	// global is the agent's user-level hook file, which it runs in every folder on the machine
	// (`install --global`; older versions installed there too); read when called, since it lives
	// under $HOME
	global func() agentHooksFile
	// cloud is where the agent runs only a repository's hook file, as messages name it
	cloud string
	// command is the install command
	command string
}

var cursorHooks = agentHooks{
	name:    "Grok Build",
	project: func(root string) agentHooksFile { return model.NewCursorProjectHooksService(root) },
	global:  func() agentHooksFile { return model.NewCursorHooksService() },
	cloud:   "Cloud Agents",
	command: "shelltime grok install",
}

var antigravityHooks = agentHooks{
	name:    "Antigravity",
	project: func(root string) agentHooksFile { return model.NewAntigravityProjectHooksService(root) },
	global:  func() agentHooksFile { return model.NewAntigravityHooksService() },
	cloud:   "the Gemini API sandbox",
	command: "shelltime agy install",
}

// globalFlag reports whether the command was run with --global. doctor runs the install
// actions with its own context, which has no such flag.
func globalFlag(ctx context.Context, c *cli.Command) bool {
	return c != nil && c.Bool("global")
}

// installAgentHooks registers ShellTime in the hook file of the project the working directory
// is in, or with global in the agent's user-level file, which it runs in every folder on this
// machine. Both can be installed: a project's hooks leave events to the global ones, so nothing
// is counted twice. Windows is refused: the hook command is POSIX sh, and the daemon it records
// through doesn't run there. What is left to do is printInstallEnding.
func installAgentHooks(a agentHooks, global bool) error {
	if agentHooksGOOS == "windows" {
		return agentHooksNotInstalled(a, model.ErrProjectHooksUnsupported)
	}
	if global {
		return installGlobalAgentHooks(a)
	}
	root, err := currentProjectRoot()
	if err != nil {
		err = agentHooksNotInstalled(a, err)
		if errors.Is(err, model.ErrHomeIsNotAProject) {
			color.Yellow.Printf("To track every folder on this machine, run `%s --global`.\n", a.command)
		}
		return err
	}
	svc := a.project(root)
	if err := svc.Install(); err != nil {
		return agentHooksNotInstalled(a, err)
	}
	color.Green.Printf("✅ %s hooks installed in %s\n", a.name, tildePath(svc.Path()))
	if status, err := a.global().Status(); err == nil && globalHooksRecord(status) {
		color.Gray.Printf("   Also in %s; nothing is counted twice.\n", tildePath(a.global().Path()))
	}
	return nil
}

// agentHooksNotInstalled prints why the agent's hooks weren't installed and marks err as printed.
func agentHooksNotInstalled(a agentHooks, err error) error {
	color.Red.Printf("❌ %s hooks not installed: %v\n", a.name, err)
	return reported(err)
}

// agentHooksNotRemoved prints why the agent's hooks weren't removed.
func agentHooksNotRemoved(a agentHooks, err error) {
	color.Red.Printf("❌ %s hooks not removed: %v\n", a.name, err)
}

// installGlobalAgentHooks registers ShellTime in the agent's user-level hook file, replacing in
// place what an older version wrote there.
func installGlobalAgentHooks(a agentHooks) error {
	svc := a.global()
	if err := svc.Install(); err != nil {
		return agentHooksNotInstalled(a, err)
	}
	color.Green.Printf("✅ %s hooks installed in %s, for every folder on this machine\n", a.name, tildePath(svc.Path()))
	return nil
}

// cloudStep says what the agent's cloud runs need: they read only a repository's hook file, and
// record where ShellTime is installed. docs/AI_AGENTS.md, "Cloud Agents", has the setup.
func (a agentHooks) cloudStep(global bool) string {
	if global {
		return fmt.Sprintf("For %s, run `%s` in the repository too.", a.cloud, a.command)
	}
	return fmt.Sprintf("For %s, also commit the hooks file and install ShellTime there.", a.cloud)
}

// uninstallCommand is the agent's uninstall command.
func uninstallCommand(a agentHooks) string {
	return strings.TrimSuffix(a.command, " install") + " uninstall"
}

// uninstallAgentHooks removes ShellTime from the hook file of the project the working directory
// is in, and from the agent's user-level file, or with global from the user-level file only.
// Outside a project only the user-level file is cleaned. Without global, a user-level file it
// can't read is reported and left alone, as install does: the project's file is what this
// command is for.
func uninstallAgentHooks(a agentHooks, global bool) error {
	if global {
		return uninstallGlobalAgentHooks(a)
	}

	// A project file that can't be cleaned is reported last: the user-level file is cleaned
	// whatever happens to it
	var projectErr error
	removed := false
	root, err := currentProjectRoot()
	switch {
	case err == nil:
		svc := a.project(root)
		status, err := svc.Status()
		if err == nil && !status.Present {
			break
		}
		if err == nil {
			err = svc.Uninstall()
		}
		if err != nil {
			agentHooksNotRemoved(a, err)
			projectErr = err
			break
		}
		printAgentHooksRemoved(a, svc)
		removed = true
	case !errors.Is(err, model.ErrHomeIsNotAProject):
		agentHooksNotRemoved(a, err)
		projectErr = err
	}

	user := a.global()
	status, err := user.Status()
	switch {
	case err != nil:
		color.Yellow.Printf("Couldn't read %s, so any ShellTime hooks in it stay: %v\n", tildePath(user.Path()), err)
	case status.Present:
		if err := user.Uninstall(); err != nil {
			color.Yellow.Printf("Couldn't remove the ShellTime hooks from %s: %v\n", tildePath(user.Path()), err)
			break
		}
		printAgentHooksRemoved(a, user)
	case !removed && projectErr == nil:
		color.Yellow.Printf("No %s hooks to remove here or in %s.\n", a.name, tildePath(user.Path()))
	}
	return reported(projectErr)
}

// uninstallGlobalAgentHooks removes ShellTime from the agent's user-level hook file only, which
// is what `uninstall --global` is for, so a file it can't read is an error.
func uninstallGlobalAgentHooks(a agentHooks) error {
	svc := a.global()
	status, err := svc.Status()
	if err == nil && !status.Present {
		color.Yellow.Printf("No %s hooks to remove in %s.\n", a.name, tildePath(svc.Path()))
		return nil
	}
	if err == nil {
		err = svc.Uninstall()
	}
	if err != nil {
		agentHooksNotRemoved(a, err)
		return reported(err)
	}
	printAgentHooksRemoved(a, svc)
	return nil
}

func printAgentHooksRemoved(a agentHooks, from agentHooksFile) {
	color.Green.Printf("✅ %s hooks removed from %s\n", a.name, tildePath(from.Path()))
}

// currentProjectRoot is the root of the project the working directory is in, where agents look
// for project hook files.
func currentProjectRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return model.ProjectHooksRoot(wd)
}

// privacyDocsURL says, per agent, what is sent and how to send less. Keep the heading there: released
// versions link to it.
const privacyDocsURL = "https://github.com/shelltime/cli/blob/main/docs/AI_AGENTS.md#privacy"

// printInstallEnding closes `cc|codex|grok|agy install`: what to do now, then what leaves this
// machine from now on and where to turn it down.
func printInstallEnding(steps ...string) {
	color.Println()
	for _, step := range steps {
		color.Normal.Println(step)
	}
	color.Gray.Println("Prompts, responses and tool details are sent to your ShellTime account. To send less:")
	color.Gray.Println(privacyDocsURL)
}
