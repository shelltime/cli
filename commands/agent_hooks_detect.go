package commands

import (
	"os"
	"path/filepath"

	"github.com/malamtime/cli/model"
)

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

// cursorDetected reports whether Grok Build (Agents Window or Terminal UI) looks installed.
func cursorDetected(lookPath func(string) (string, error)) bool {
	return cursorHooksDetected(lookPath) || grokTUIDetected(lookPath)
}

func grokHomeDirExists() bool {
	for _, home := range model.GrokHomes() {
		info, err := os.Stat(home)
		if err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

// antigravityDetected reports whether Google Antigravity looks installed: the app's or the
// agy CLI's folder under ~/.gemini exists, or agy is on PATH.
func antigravityDetected(lookPath func(string) (string, error)) bool {
	return homeDirExists(filepath.Join(".gemini", "antigravity")) ||
		homeDirExists(filepath.Join(".gemini", "antigravity-cli")) ||
		onPath(lookPath, "agy")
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
