package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/malamtime/cli/agenthook"
)

const (
	// AntigravityHookGroup is the named hook group ShellTime owns in a project's Antigravity hook
	// file, and the one older versions wrote into the global file.
	AntigravityHookGroup = "shelltime"
	// AntigravityGlobalHookGroup is the named hook group ShellTime owns in the global hook file.
	// It is named apart from the project's group: should Antigravity ever let a workspace group
	// replace a global group of the same name, the project's hooks, which leave events to the
	// global ones, would otherwise record nothing.
	AntigravityGlobalHookGroup = "shelltime-global"
	// AntigravityHookTimeoutSeconds bounds each hook run, in whole seconds as Antigravity wants.
	AntigravityHookTimeoutSeconds = 15
	// antigravityHookAgent is the --agent value written into the commands.
	antigravityHookAgent = "agy"
)

// AntigravityHooksService registers `shelltime hook-ingest` for Antigravity's hook events in a
// hook file: a project's .agents/hooks.json, which the app and the agy CLI run in that workspace
// and the Antigravity agent reads in its Gemini API sandbox, or the user's global
// ~/.gemini/config/hooks.json, which they run in every workspace on the machine. The file's root
// is an object of named hook groups; ShellTime owns the "shelltime" group of a project's file
// and the "shelltime-global" group of the global one (where older versions wrote "shelltime",
// which install replaces), and leaves the others alone.
//
// Antigravity's parser is strict: a byte order mark, a comment or a trailing comma makes it
// drop the whole file. A file like that is refused, never rewritten, and the file is always
// written as strict JSON without a byte order mark.
type AntigravityHooksService struct {
	path    string
	project bool
}

// NewAntigravityHooksService manages the user's global ~/.gemini/config/hooks.json.
func NewAntigravityHooksService() *AntigravityHooksService {
	return &AntigravityHooksService{path: os.ExpandEnv("$HOME/.gemini/config/hooks.json")}
}

// NewAntigravityProjectHooksService manages the .agents/hooks.json of the project at root.
func NewAntigravityProjectHooksService(root string) *AntigravityHooksService {
	return &AntigravityHooksService{path: filepath.Join(root, ".agents", "hooks.json"), project: true}
}

// Path returns the hook file.
func (s *AntigravityHooksService) Path() string {
	return s.path
}

// AntigravityProjectHookCommand is the command a project's hook file runs for an Antigravity
// hook event (see hookCommand).
func AntigravityProjectHookCommand(event string) string {
	return hookCommand(antigravityHookAgent, event, true)
}

// AntigravityGlobalHookCommand is the command the global hook file runs for an Antigravity hook
// event (see hookCommand).
func AntigravityGlobalHookCommand(event string) string {
	return hookCommand(antigravityHookAgent, event, false)
}

// group is the hook group ShellTime installs into this file.
func (s *AntigravityHooksService) group() string {
	if s.project {
		return AntigravityHookGroup
	}
	return AntigravityGlobalHookGroup
}

// groups are the hook groups of ShellTime's in this file: what Status reads and Uninstall
// removes. The global file's include the one older versions wrote.
func (s *AntigravityHooksService) groups() []string {
	if s.project {
		return []string{AntigravityHookGroup}
	}
	return []string{AntigravityGlobalHookGroup, AntigravityHookGroup}
}

type antigravityHookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

type antigravityHookMatcher struct {
	Matcher string                   `json:"matcher"`
	Hooks   []antigravityHookHandler `json:"hooks"`
}

// antigravityHookGroupValue builds ShellTime's group, with the commands of a project's file or
// of the global one. Tool events take matchers, the others a flat list of handlers. PreToolUse
// is never registered: a reply without a decision denies the tool call.
func antigravityHookGroupValue(project bool) (json.RawMessage, error) {
	var group []jsonField
	for _, event := range agenthook.AntigravityEvents {
		handler := antigravityHookHandler{
			Type:    "command",
			Command: hookCommand(antigravityHookAgent, event, project),
			Timeout: AntigravityHookTimeoutSeconds,
		}
		var value any = []antigravityHookHandler{handler}
		if event == agenthook.AntigravityPostToolUse {
			value = []antigravityHookMatcher{{Matcher: "*", Hooks: []antigravityHookHandler{handler}}}
		}
		raw, err := marshalJSONValue(value)
		if err != nil {
			return nil, err
		}
		group = append(group, jsonField{Key: event, Value: raw})
	}
	return encodeOrderedObject(group), nil
}

// Install sets ShellTime's group, in place when it is already there. In the global file it
// takes the place of the group older versions wrote. It creates the file when missing.
func (s *AntigravityHooksService) Install() error {
	data, mode, err := readJSONFileWithMode(s.path)
	if err != nil {
		return err
	}
	root, err := s.parse(data)
	if err != nil {
		return err
	}
	group, err := antigravityHookGroupValue(s.project)
	if err != nil {
		return err
	}
	name := s.group()
	if _, ok := getField(root, name); !ok {
		// Where the group an older version wrote was
		for i := range root {
			if containsString(s.groups(), root[i].Key) {
				root[i].Key = name
				break
			}
		}
	}
	root = setField(root, name, group)
	for _, legacy := range s.groups() {
		if legacy != name {
			root, _ = deleteField(root, legacy)
		}
	}
	return s.write(root, data, mode)
}

// Uninstall removes ShellTime's groups. A missing file, or one without them, is left alone.
func (s *AntigravityHooksService) Uninstall() error {
	data, mode, err := readJSONFileWithMode(s.path)
	if err != nil || data == nil {
		return err
	}
	root, err := s.parse(data)
	if err != nil {
		return err
	}
	removedAny := false
	for _, name := range s.groups() {
		var removed bool
		root, removed = deleteField(root, name)
		removedAny = removedAny || removed
	}
	if !removedAny {
		return nil
	}
	return s.write(root, data, mode)
}

// Status reports which managed events ShellTime's groups register hook-ingest for and which
// binaries those commands run.
func (s *AntigravityHooksService) Status() (AgentHooksStatus, error) {
	status := AgentHooksStatus{}
	data, _, err := readJSONFileWithMode(s.path)
	if err != nil {
		return status, err
	}
	root, err := s.parse(data)
	if err != nil {
		return status, err
	}
	var groups [][]jsonField
	for _, name := range s.groups() {
		raw, ok := getField(root, name)
		if !ok {
			continue
		}
		// Uninstall removes the whole group, whatever it holds
		status.Present = true
		group, _ := decodeOrderedObject(raw)
		if raw, ok := getField(group, "enabled"); ok && string(bytes.TrimSpace(raw)) == "false" {
			// A disabled group runs none of its hooks
			continue
		}
		groups = append(groups, group)
	}
	for _, event := range agenthook.AntigravityEvents {
		var commands []string
		for _, group := range groups {
			if raw, ok := getField(group, event); ok {
				var value any
				if json.Unmarshal(raw, &value) == nil {
					commands = collectHookCommands(value, commands)
				}
			}
		}
		found := false
		for _, command := range commands {
			if strings.Contains(command, HookIngestSubcommand) {
				found = true
				status.addCommand(event, command)
			}
		}
		if !found {
			status.MissingEvents = append(status.MissingEvents, event)
		}
	}
	status.Installed = len(status.MissingEvents) < len(agenthook.AntigravityEvents)
	return status, nil
}

// collectHookCommands appends every "command" string found in a decoded JSON value.
func collectHookCommands(value any, commands []string) []string {
	switch v := value.(type) {
	case map[string]any:
		// Antigravity runs nothing marked "enabled": false
		if enabled, ok := v["enabled"].(bool); ok && !enabled {
			return commands
		}
		if command, ok := v["command"].(string); ok {
			commands = append(commands, command)
		}
		for key, child := range v {
			if key != "command" {
				commands = collectHookCommands(child, commands)
			}
		}
	case []any:
		for _, child := range v {
			commands = collectHookCommands(child, commands)
		}
	}
	return commands
}

// parse decodes the file, refusing anything Antigravity's strict parser would drop.
func (s *AntigravityHooksService) parse(data []byte) ([]jsonField, error) {
	if bytes.HasPrefix(data, utf8BOM) {
		return nil, fmt.Errorf("%w: %s starts with a byte order mark, which makes Antigravity ignore the whole file", ErrHookFileInvalid, s.path)
	}
	root, err := decodeOrderedObject(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %s isn't strict JSON (comments and trailing commas make Antigravity ignore the whole file): %v", ErrHookFileInvalid, s.path, err)
	}
	return root, nil
}

func (s *AntigravityHooksService) write(root []jsonField, original []byte, mode os.FileMode) error {
	out, err := formatOrderedJSON(root)
	if err != nil {
		return err
	}
	if bytes.Equal(out, original) {
		return nil
	}
	return writeHookFile(s.path, out, mode)
}
