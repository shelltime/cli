package commands

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/malamtime/cli/model"
)

// claudeCodeDetected reports whether Claude Code is on this computer: claude is on PATH or
// where its installer puts it, or it has run here. ~/.claude alone is not enough, since
// `shelltime cc install` creates it.
func claudeCodeDetected(lookPath func(string) (string, error)) bool {
	return onPath(lookPath, "claude") || homePathExists(
		".claude.json",
		filepath.Join(".claude", "projects"),
		filepath.Join(".claude", "local", "claude"),
		filepath.Join(".local", "bin", "claude"),
	)
}

// codexDetected reports whether Codex is on this computer: codex is on PATH, or its CLI or
// editor extension has signed in or run here. ~/.codex alone is not enough, since `shelltime
// codex install` creates it.
func codexDetected(lookPath func(string) (string, error)) bool {
	return onPath(lookPath, "codex") || homePathExists(
		filepath.Join(".codex", "auth.json"),
		filepath.Join(".codex", "sessions"),
	)
}

// grokTUIDetected reports whether Grok Build Terminal UI looks installed: $GROK_HOME / ~/.grok
// exists, or grok is on PATH.
func grokTUIDetected(lookPath func(string) (string, error)) bool {
	return grokHomeDirExists() || onPath(lookPath, "grok")
}

// cursorHooksDetected reports whether Grok Build Agents Window / Cursor looks installed:
// ~/.cursor exists, or cursor, cursor-agent, or grok-build is on PATH.
func cursorHooksDetected(lookPath func(string) (string, error)) bool {
	return homeDirExists(".cursor") || onPath(lookPath, "cursor", "cursor-agent", "grok-build")
}

func grokHomeDirExists() bool {
	home := model.ResolveGrokHome()
	if home == "" {
		return false
	}
	info, err := os.Stat(home)
	return err == nil && info.IsDir()
}

// antigravityDetected reports whether Google Antigravity looks installed: the app's or the
// agy CLI's folder under ~/.gemini exists, or agy is on PATH.
func antigravityDetected(lookPath func(string) (string, error)) bool {
	return homeDirExists(filepath.Join(".gemini", "antigravity")) ||
		homeDirExists(filepath.Join(".gemini", "antigravity-cli")) ||
		onPath(lookPath, "agy")
}

// homePathExists reports whether any of the files or folders, relative to $HOME, exists.
func homePathExists(rels ...string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	return slices.ContainsFunc(rels, func(rel string) bool {
		_, err := os.Stat(filepath.Join(home, rel))
		return err == nil
	})
}

func homeDirExists(rel string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(home, rel))
	return err == nil && info.IsDir()
}

func onPath(lookPath func(string) (string, error), names ...string) bool {
	for _, name := range names {
		if _, err := lookPath(name); err == nil {
			return true
		}
	}
	return false
}
