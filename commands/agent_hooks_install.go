package commands

import (
	"context"
	"errors"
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
	// commit says why the project file is committed
	commit string
	// cloud says what the global file doesn't reach and what to run for it
	cloud string
	// restart says what to restart for the hooks to apply
	restart string
	// command is the install command
	command string
}

var cursorHooks = agentHooks{
	name:    "Grok Build",
	project: func(root string) agentHooksFile { return model.NewCursorProjectHooksService(root) },
	global:  func() agentHooksFile { return model.NewCursorHooksService() },
	commit:  "Commit it: Grok Build Cloud Agents run only the hooks in the repository.",
	cloud:   "Grok Build Cloud Agents run only a repository's .cursor/hooks.json: run `shelltime grok install` in the repository for those.",
	restart: "Restart Grok Build (the Agents Window and any running CLI sessions) to apply them.",
	command: "shelltime grok install",
}

var antigravityHooks = agentHooks{
	name:    "Antigravity",
	project: func(root string) agentHooksFile { return model.NewAntigravityProjectHooksService(root) },
	global:  func() agentHooksFile { return model.NewAntigravityHooksService() },
	commit:  "Commit it: the Antigravity agent reads .agents/hooks.json from the repository its Gemini API sandbox mounts.",
	cloud:   "The Antigravity agent's Gemini API sandbox reads only a repository's .agents/hooks.json: run `shelltime agy install` in the repository for it.",
	restart: "Restart Antigravity (the app and any running agy sessions) to apply them.",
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
// through doesn't run there.
func installAgentHooks(a agentHooks, global bool) error {
	color.Yellow.Printf("Installing %s hooks...\n", a.name)

	if agentHooksGOOS == "windows" {
		color.Red.Printf("Failed to install the %s hooks: %v\n", a.name, model.ErrProjectHooksUnsupported)
		return reported(model.ErrProjectHooksUnsupported)
	}
	if global {
		return installGlobalAgentHooks(a)
	}
	root, err := currentProjectRoot()
	if err != nil {
		color.Red.Printf("Failed to find the project: %v\n", err)
		if errors.Is(err, model.ErrHomeIsNotAProject) {
			color.Yellow.Printf("To track %s in every folder on this machine, run `%s --global`.\n", a.name, a.command)
		}
		return reported(err)
	}
	svc := a.project(root)
	if err := svc.Install(); err != nil {
		color.Red.Printf("Failed to install the %s hooks: %v\n", a.name, err)
		return reported(err)
	}
	color.Green.Printf("%s hooks installed in %s\n", a.name, svc.Path())
	if status, err := a.global().Status(); err == nil && globalHooksRecord(status) {
		color.Gray.Printf("The ShellTime hooks in %s keep recording your other folders; this project's hooks\n", a.global().Path())
		color.Gray.Printf("leave events to them, so nothing is counted twice. `%s` removes both.\n", uninstallCommand(a))
	}

	color.Yellow.Println(a.commit)
	color.Yellow.Println(a.restart)
	printProjectHooksNote()
	return nil
}

// installGlobalAgentHooks registers ShellTime in the agent's user-level hook file, replacing in
// place what an older version wrote there.
func installGlobalAgentHooks(a agentHooks) error {
	svc := a.global()
	if err := svc.Install(); err != nil {
		color.Red.Printf("Failed to install the %s hooks: %v\n", a.name, err)
		return reported(err)
	}
	color.Green.Printf("%s hooks installed in %s\n", a.name, svc.Path())
	color.Gray.Printf("They record %s in every folder on this machine; projects with ShellTime hooks of their own\n", a.name)
	color.Gray.Println("leave events to them, so nothing is counted twice.")
	color.Yellow.Println(a.cloud)
	color.Yellow.Println(a.restart)
	return nil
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
	color.Yellow.Printf("Removing %s hooks...\n", a.name)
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
			color.Red.Printf("Failed to remove the %s hooks: %v\n", a.name, err)
			projectErr = err
			break
		}
		color.Green.Printf("%s hooks removed from %s\n", a.name, svc.Path())
		removed = true
	case !errors.Is(err, model.ErrHomeIsNotAProject):
		color.Red.Printf("Failed to find the project: %v\n", err)
		projectErr = err
	}

	user := a.global()
	status, err := user.Status()
	switch {
	case err != nil:
		color.Yellow.Printf("Couldn't read %s, so any ShellTime hooks in it stay: %v\n", user.Path(), err)
	case status.Present:
		if err := user.Uninstall(); err != nil {
			color.Yellow.Printf("Couldn't remove the ShellTime hooks from %s: %v\n", user.Path(), err)
			break
		}
		color.Green.Printf("%s hooks removed from %s\n", a.name, user.Path())
	case !removed && projectErr == nil:
		color.Yellow.Printf("No ShellTime hooks for %s to remove here or in %s.\n", a.name, user.Path())
	}
	return reported(projectErr)
}

// uninstallGlobalAgentHooks removes ShellTime from the agent's user-level hook file only, which
// is what `uninstall --global` is for, so a file it can't read is an error.
func uninstallGlobalAgentHooks(a agentHooks) error {
	svc := a.global()
	status, err := svc.Status()
	if err == nil && !status.Present {
		color.Yellow.Printf("No ShellTime hooks for %s to remove in %s.\n", a.name, svc.Path())
		return nil
	}
	if err == nil {
		err = svc.Uninstall()
	}
	if err != nil {
		color.Red.Printf("Failed to remove the %s hooks from %s: %v\n", a.name, svc.Path(), err)
		return reported(err)
	}
	color.Green.Printf("%s hooks removed from %s\n", a.name, svc.Path())
	return nil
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

// printProjectHooksNote says what a committed project hook file does on other machines and what
// a cloud environment needs for it.
func printProjectHooksNote() {
	color.Gray.Println("The hooks record events only where shelltime and shelltime-daemon are installed (on PATH, or in")
	color.Gray.Println("~/.shelltime/bin, /opt/homebrew/bin or /usr/local/bin), each to that machine's account; anywhere")
	color.Gray.Println("else they let the agent carry on.")
	color.Gray.Println("In a cloud environment, install shelltime, sign it in (`shelltime auth --token …`), set")
	color.Gray.Println("SHELLTIME_CLOUD=true, and start shelltime-daemon with it set, so its sessions show as cloud sessions.")
}

// printAgentHooksPrivacyNote says what the Cursor or Antigravity hooks send.
func printAgentHooksPrivacyNote(agent string) {
	color.Gray.Printf("Privacy: the %s hooks send your prompts, the agent's responses, tool names and inputs\n", agent)
	color.Gray.Println("(shell commands, file paths) and the workspace folder to your ShellTime account. Data masking")
	color.Gray.Println("and your exclude patterns apply. To keep prompt, response and tool input text out and send only")
	color.Gray.Println("the activity, run `shelltime config disable agentHooks.sendContent`.")
}
