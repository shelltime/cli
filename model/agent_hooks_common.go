package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/malamtime/cli/agenthook"
)

// HookIngestSubcommand is what every agent hook command runs: `… shelltime hook-ingest --agent …`.
const HookIngestSubcommand = "hook-ingest"

// The binaries a hook command looks for before it records anything.
const (
	ProjectHookCLI    = "shelltime"
	ProjectHookDaemon = "shelltime-daemon"
)

const (
	// ProjectHookFlag marks the hook-ingest runs of a project's hook file. The agent runs the
	// user's global hook file next to the project's, so such a run leaves the event to the
	// global hooks when they record it too.
	ProjectHookFlag = "--project"
	// projectHookPath is added to the PATH a hook command searches: where the install script
	// puts shelltime and shelltime-daemon when it doesn't use Homebrew, then Homebrew's folders,
	// which an app started from the Dock may not have on its PATH.
	projectHookPath = "$HOME/.shelltime/bin:/opt/homebrew/bin:/usr/local/bin"
)

// ProjectHookSearchDirs are the folders a hook command searches after PATH, for home.
func ProjectHookSearchDirs(home string) []string {
	return []string{filepath.Join(home, COMMAND_BASE_STORAGE_FOLDER, "bin"), "/opt/homebrew/bin", "/usr/local/bin"}
}

// ErrProjectHooksUnsupported is returned for installing the hooks on Windows: their command is
// POSIX sh, and shelltime-daemon, which they record through, runs on macOS and Linux only.
var ErrProjectHooksUnsupported = errors.New("the Cursor and Antigravity hooks need shelltime-daemon, which runs on macOS and Linux only")

// ErrHomeIsNotAProject is returned for a project root that is the user's home folder, whose
// .cursor/hooks.json is Cursor's user-level hook file, not a project's.
var ErrHomeIsNotAProject = errors.New("the home folder isn't a project; run this inside the project's repository")

// hookCommand is the command a hook file runs for an agent's event (agent is the --agent
// value), with ProjectHookFlag in a project's file. A project's file is committed and runs on
// every machine that checks the repository out, a cloud agent's VM included, a global one may
// be synced to machines without ShellTime along with the rest of a home folder, and the agents
// disagree on the folder a hook runs in, so the command is self-contained POSIX sh: where the
// shelltime CLI and its daemon are installed (on PATH, or in ProjectHookSearchDirs) it hands the
// event to hook-ingest; anywhere else it answers with the reply that lets the agent carry on, so
// the hook never fails, also once ShellTime moves or is removed. A shelltime from before
// hook-ingest exits non-zero with its error on stderr; its stdout is dropped and the reply
// answers instead.
func hookCommand(agent, event string, project bool) string {
	args := fmt.Sprintf("%s --agent %s --event %s", HookIngestSubcommand, agent, event)
	if project {
		args += " " + ProjectHookFlag
	}
	return fmt.Sprintf("PATH=${PATH:+$PATH:}%s; command -v %s >/dev/null 2>&1 && command -v %s >/dev/null 2>&1 && out=$(%s %s) && printf '%%s\\n' \"$out\" || echo '%s'",
		projectHookPath, ProjectHookCLI, ProjectHookDaemon,
		ProjectHookCLI, args,
		agenthook.PassThrough(agent, event))
}

// isGlobalHookCommand reports whether command is one `install --global` writes: the
// self-contained command (hookCommand) without ProjectHookFlag. It records an event wherever a
// project's command for it does, since both look for the same binaries in the same places.
func isGlobalHookCommand(command string) bool {
	if !strings.Contains(command, "command -v "+ProjectHookDaemon+" ") || hookCommandBinary(command) != ProjectHookCLI {
		return false
	}
	return !slices.ContainsFunc(hookIngestArgs(command), func(arg string) bool {
		return arg == ProjectHookFlag || strings.HasPrefix(arg, ProjectHookFlag+"=")
	})
}

// hookIngestArgs returns the arguments a hook command passes to hook-ingest: the words after
// " hook-ingest" up to the end of that invocation (the ")" closing hookCommand's "$(", or a
// shell operator), so text elsewhere in a hand-edited command doesn't count.
func hookIngestArgs(command string) []string {
	_, rest, ok := strings.Cut(command, " "+HookIngestSubcommand)
	if !ok {
		return nil
	}
	if i := strings.IndexAny(rest, ");|&"); i >= 0 {
		rest = rest[:i]
	}
	return strings.Fields(rest)
}

// ProjectHooksRoot returns the root of the project dir is in, where its agents look for project
// hook files: the nearest folder up from dir that holds .git (a folder, or a file in a worktree
// or submodule), else dir itself. The user's home folder is no project (ErrHomeIsNotAProject),
// and the walk stops below it: a dotfiles repository in ~/.git makes no folder in home part of
// one.
func ProjectHooksRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	home, homeErr := os.UserHomeDir()
	isHome := func(d string) bool { return homeErr == nil && sameFile(d, home) }
	if isHome(dir) {
		return "", ErrHomeIsNotAProject
	}
	for d := dir; !isHome(d); {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d, nil
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return dir, nil
}

// AgentHooksStatus is what an agent's hook file says about the ShellTime hooks in it.
type AgentHooksStatus struct {
	// Installed is true when the file registers ShellTime for at least one event, counting only
	// hooks the agent runs (Antigravity skips what is marked "enabled": false).
	Installed bool
	// Present is true when the file holds ShellTime hooks at all, disabled ones included: what
	// Uninstall removes.
	Present bool
	// MissingEvents are the managed events ShellTime isn't registered for, in install order.
	MissingEvents []string
	// Binaries are the shelltime binaries the registered commands run, each once.
	Binaries []string
	// EventBinaries are the binaries each managed event's commands run, by event.
	EventBinaries map[string][]string
	// GlobalEvents are the managed events registered with the command `install --global` writes
	// (isGlobalHookCommand), in install order. Older versions wrote the binary's absolute path
	// instead, which only EventBinaries shows.
	GlobalEvents []string
}

// addCommand records command, a ShellTime command registered for event.
func (s *AgentHooksStatus) addCommand(event, command string) {
	s.addBinary(event, hookCommandBinary(command))
	if isGlobalHookCommand(command) && !containsString(s.GlobalEvents, event) {
		s.GlobalEvents = append(s.GlobalEvents, event)
	}
}

// addBinary records bin as run by event's commands.
func (s *AgentHooksStatus) addBinary(event, bin string) {
	if bin == "" {
		return
	}
	if s.EventBinaries == nil {
		s.EventBinaries = map[string][]string{}
	}
	if !containsString(s.EventBinaries[event], bin) {
		s.EventBinaries[event] = append(s.EventBinaries[event], bin)
	}
	if !containsString(s.Binaries, bin) {
		s.Binaries = append(s.Binaries, bin)
	}
}

func containsString(values []string, s string) bool {
	for _, v := range values {
		if v == s {
			return true
		}
	}
	return false
}

// hookCommandBinary returns the binary a hook command runs hook-ingest with: the text before
// " hook-ingest" (after "out=$(" or "&& exec " in a project hook command), unquoted. Empty when
// the command doesn't run hook-ingest. Older versions wrote `<absolute path> hook-ingest …`,
// quoted when the shell would split the path.
func hookCommandBinary(command string) string {
	before, _, ok := strings.Cut(command, " "+HookIngestSubcommand)
	if !ok {
		return ""
	}
	for _, prefix := range []string{"out=$(", "&& exec "} {
		if i := strings.LastIndex(before, prefix); i >= 0 {
			before = before[i+len(prefix):]
			break
		}
	}
	bin := strings.TrimSpace(before)
	switch {
	case len(bin) >= 2 && bin[0] == '\'' && bin[len(bin)-1] == '\'':
		return strings.ReplaceAll(bin[1:len(bin)-1], `'\''`, "'")
	case len(bin) >= 2 && bin[0] == '"' && bin[len(bin)-1] == '"':
		return bin[1 : len(bin)-1]
	}
	return bin
}

// writeHookFile replaces an agent's hook file with data, creating its folder (0755) when
// missing. A hook file that is a symlink (kept in a dotfiles repository) is written through,
// not replaced.
func writeHookFile(path string, data []byte, mode os.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create %s: %w", filepath.Dir(path), err)
	}
	return writeFileAtomicMode(path, data, mode)
}

// marshalJSONValue encodes v without escaping <, > and &, which a command line may hold.
func marshalJSONValue(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// commandField returns the "command" string of a hook entry object; ok is false for anything
// that isn't an object with a string command.
func commandField(entry json.RawMessage) (fields []jsonField, command string, ok bool) {
	trimmed := bytes.TrimSpace(entry)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, "", false
	}
	fields, err := decodeOrderedObject(entry)
	if err != nil {
		return nil, "", false
	}
	raw, found := getField(fields, "command")
	if !found {
		return fields, "", false
	}
	if err := json.Unmarshal(raw, &command); err != nil {
		return fields, "", false
	}
	return fields, command, true
}

// decodeJSONArray decodes a JSON array into its raw elements. null is an empty array.
func decodeJSONArray(data json.RawMessage) ([]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func encodeJSONArray(items []json.RawMessage) json.RawMessage {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(item)
	}
	buf.WriteByte(']')
	return buf.Bytes()
}
