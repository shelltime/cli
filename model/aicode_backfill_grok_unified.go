package model

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Grok Build 2.x (the "unified" release line) keeps a session in
// <grok home>/agent-host/sessions/<session id>/ instead of sessions/<cwd>/<session id>/:
// meta.json has its folder and usage.json the same totals as 1.x. The conversation is in a
// SQLite file, so prompts are read from sessions/<cwd>/prompt_history.jsonl, which both write.

// grokUnifiedMeta is a 2.x session's meta.json.
type grokUnifiedMeta struct {
	SessionID      string   `json:"sessionId"`
	WorkspacePaths []string `json:"workspacePaths"`
}

// grokHistoryPrompt is a line of prompt_history.jsonl.
type grokHistoryPrompt struct {
	Timestamp string `json:"timestamp"`
	SessionID string `json:"session_id"`
	Prompt    string `json:"prompt"`
	IsBash    bool   `json:"is_bash"`
}

// grokUnifiedSessionsDir is where 2.x keeps its sessions, next to the 1.x root.
func grokUnifiedSessionsDir(root string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(root)), "agent-host", "sessions")
}

func readGrokUnifiedMeta(dir string) (grokUnifiedMeta, bool) {
	var meta grokUnifiedMeta
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil || json.Unmarshal(raw, &meta) != nil {
		return grokUnifiedMeta{}, false
	}
	return meta, true
}

func (m grokUnifiedMeta) cwd() string {
	return firstNonEmptyGrok(m.WorkspacePaths...)
}

// parseGrokUnifiedSessions adds the 2.x sessions next to root to sessions. One that 1.x files
// already gave is left as it is. usage.json's session id wins over meta.json's, as in 1.x, for
// every event of the session.
func parseGrokUnifiedSessions(root string, sessions map[string]*BackfillSession, machine backfillMachine, opts BackfillOptions, result *BackfillParseResult) {
	dir := grokUnifiedSessionsDir(root)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var prompts map[string][]grokHistoryPrompt // by meta.json's session id
	for _, entry := range entries {
		sessionDir := filepath.Join(dir, entry.Name())
		meta, ok := readGrokUnifiedMeta(sessionDir)
		if !ok {
			continue
		}
		result.Files++
		id := firstNonEmptyGrok(meta.SessionID, entry.Name())
		if _, seen := sessions[id]; seen {
			continue
		}
		if prompts == nil {
			prompts = readGrokPromptHistory(root, result)
		}
		sess, files, bad := parseGrokSessionDir(sessionDir, id, meta.cwd(), machine, opts)
		result.Files += files
		result.BadLines += bad
		if sess == nil {
			sess = &BackfillSession{ID: id, ClientType: AICodeClientCursor}
		} else if _, seen := sessions[sess.ID]; seen {
			continue
		}
		for _, p := range prompts[id] {
			ts := parseGrokTime(p.Timestamp)
			if ts.IsZero() {
				continue
			}
			ev := newBackfillEvent(AICodeClientCursor, AICodeEventUserPrompt, grokBackfillEventID(sess.ID, "h:"+p.Timestamp), sess.ID, ts)
			machine.apply(&ev)
			ev.Pwd = meta.cwd()
			prompt := UnwrapGrokPrompt(p.Prompt)
			if prompt == "" {
				continue
			}
			ev.PromptLength = new(len(prompt))
			if !opts.NoPrompts {
				ev.Prompt = CapAICodeText(prompt, AICodeOtelMaxTextBytes)
			}
			sess.Events = append(sess.Events, ev)
		}
		if len(sess.Events) > 0 {
			sessions[sess.ID] = sess
		}
	}
}

// readGrokPromptHistory returns the prompts of every folder under root by session. Lines that
// ran a shell command are not prompts.
func readGrokPromptHistory(root string, result *BackfillParseResult) map[string][]grokHistoryPrompt {
	prompts := map[string][]grokHistoryPrompt{}
	groups, _ := os.ReadDir(root)
	for _, group := range groups {
		f, err := os.Open(filepath.Join(root, group.Name(), "prompt_history.jsonl"))
		if err != nil {
			continue
		}
		result.Files++
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var p grokHistoryPrompt
			if json.Unmarshal([]byte(line), &p) != nil {
				result.BadLines++
				continue
			}
			p.Prompt = strings.TrimSpace(p.Prompt)
			if p.SessionID == "" || p.Prompt == "" || p.IsBash {
				continue
			}
			prompts[p.SessionID] = append(prompts[p.SessionID], p)
		}
		_ = f.Close()
	}
	return prompts
}
