package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gookit/color"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace/noop"
)

func setupCCTest(t *testing.T) string {
	t.Helper()
	otel.SetTracerProvider(noop.NewTracerProvider())
	SKIP_LOGGER_SETTINGS = true
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// const must match the markers used by model/aicode_otel_env.go.
const ccOtelMarker = "# >>> shelltime cc otel >>>"

func ccSettingsEnv(t *testing.T, home string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	require.NoError(t, err)
	var settings struct {
		Env map[string]any `json:"env"`
	}
	require.NoError(t, json.Unmarshal(data, &settings))
	return settings.Env
}

func runCC(t *testing.T, args ...string) {
	t.Helper()
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CCCommand}}
	require.NoError(t, app.Run(context.Background(), append([]string{"t", "cc"}, args...)))
}

func TestCCInstall_WritesClaudeSettingsEnv(t *testing.T) {
	home := setupCCTest(t)

	runCC(t, "install")

	env := ccSettingsEnv(t, home)
	assert.Equal(t, "1", env["CLAUDE_CODE_ENABLE_TELEMETRY"])
	assert.Equal(t, "http://localhost:54027", env["OTEL_EXPORTER_OTLP_ENDPOINT"])

	// Shell rc files are no longer created.
	_, err := os.Stat(filepath.Join(home, ".bashrc"))
	assert.True(t, os.IsNotExist(err), ".bashrc should not be created")
}

func TestCCInstall_MigratesLegacyShellBlocks(t *testing.T) {
	home := setupCCTest(t)

	fishDir := filepath.Join(home, ".config", "fish")
	require.NoError(t, os.MkdirAll(fishDir, 0755))
	rcFiles := map[string]string{
		filepath.Join(home, ".zshrc"):         "# zsh\n",
		filepath.Join(home, ".bashrc"):        "# bash\n",
		filepath.Join(fishDir, "config.fish"): "# fish\n",
	}
	for p, content := range rcFiles {
		require.NoError(t, os.WriteFile(p, []byte(content), 0644))
	}
	// Seed the legacy blocks the way older versions of `cc install` did.
	for _, svc := range legacyAICodeOtelEnvServices() {
		require.NoError(t, svc.Install())
	}

	runCC(t, "install")

	for p, content := range rcFiles {
		data, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.NotContains(t, string(data), ccOtelMarker, "legacy block should be removed from %s", p)
		assert.Contains(t, string(data), strings.TrimSpace(content), "other content should stay in %s", p)
	}
	assert.Equal(t, "1", ccSettingsEnv(t, home)["CLAUDE_CODE_ENABLE_TELEMETRY"])
}

func TestCCInstall_LeavesRcFilesWithoutBlockUntouched(t *testing.T) {
	home := setupCCTest(t)
	zshrc := filepath.Join(home, ".zshrc")
	content := "# zsh without trailing newline"
	require.NoError(t, os.WriteFile(zshrc, []byte(content), 0644))

	runCC(t, "install")

	data, err := os.ReadFile(zshrc)
	require.NoError(t, err)
	assert.Equal(t, content, string(data))
}

func TestCCUninstall_RemovesSettingsEnvAndLegacyBlock(t *testing.T) {
	home := setupCCTest(t)
	zshrc := filepath.Join(home, ".zshrc")
	require.NoError(t, os.WriteFile(zshrc, []byte("# zsh\n"), 0644))
	require.NoError(t, legacyAICodeOtelEnvServices()[0].Install())

	runCC(t, "install")
	runCC(t, "uninstall")

	assert.Empty(t, ccSettingsEnv(t, home))
	data, err := os.ReadFile(zshrc)
	require.NoError(t, err)
	assert.NotContains(t, string(data), ccOtelMarker)
}

func TestCCUninstall_NoConfigsSucceeds(t *testing.T) {
	setupCCTest(t)
	// Nothing exists; every Uninstall() returns nil for missing files.
	runCC(t, "uninstall")
}

// What was removed is said even when an older shell rc block couldn't be cleaned up.
func TestCCUninstall_ReportsBothTheRemovalAndAFailedCleanup(t *testing.T) {
	home := setupCCTest(t)
	runCC(t, "install")
	// A directory can't be rewritten as an rc file, whoever runs the test
	require.NoError(t, os.Mkdir(filepath.Join(home, ".zshrc"), 0755))

	var err error
	out := stripANSI(captureStdout(t, func() {
		color.SetOutput(os.Stdout)
		defer color.ResetOutput()
		err = commandCCUninstall(context.Background(), nil)
	}))

	require.Error(t, err)
	assert.Empty(t, ccSettingsEnv(t, home))
	assert.Contains(t, out, "✅ Claude Code telemetry removed from ~/.claude/settings.json")
	assert.Contains(t, out, "❌ Failed to remove the older setup from your zsh config")
}

func TestCCInstall_IdempotentNoDuplicateKeys(t *testing.T) {
	home := setupCCTest(t)
	settingsPath := filepath.Join(home, ".claude", "settings.json")

	runCC(t, "install")
	first, err := os.ReadFile(settingsPath)
	require.NoError(t, err)

	runCC(t, "install")
	second, err := os.ReadFile(settingsPath)
	require.NoError(t, err)

	assert.Equal(t, string(first), string(second), "install should be idempotent")
	assert.Equal(t, 1, strings.Count(string(second), "OTEL_EXPORTER_OTLP_ENDPOINT"))
}

// The installs say in one line that content is sent and link to what is and how to turn it
// off, so that section has to exist and name every switch.
func TestInstallEnding_LinksToThePrivacyDocs(t *testing.T) {
	out := captureColor(t)
	printInstallEnding("Restart it.", "For the cloud, commit it.")
	text := stripANSI(out.String())
	assert.Contains(t, text, "Restart it.\nFor the cloud, commit it.\n")
	assert.Contains(t, text, "Prompts, responses and tool details are sent to your ShellTime account.")
	assert.Contains(t, text, privacyDocsURL)

	file, ok := strings.CutPrefix(privacyDocsURL, "https://github.com/shelltime/cli/blob/main/")
	require.True(t, ok)
	path, anchor, _ := strings.Cut(file, "#")
	assert.Equal(t, "privacy", anchor)
	docs, err := os.ReadFile(filepath.Join("..", path))
	require.NoError(t, err)
	_, section, found := strings.Cut(string(docs), "\n## Privacy\n")
	require.True(t, found, "released versions link to #privacy")
	section, _, _ = strings.Cut(section, "\n## ")
	for _, want := range []string{
		"OTEL_LOG_USER_PROMPTS", "OTEL_LOG_TOOL_DETAILS", "OTEL_LOG_ASSISTANT_RESPONSES",
		"log_user_prompt", "log_agent_responses", "log_guardian_assessments",
		"otel_log_user_prompts", "otel_log_assistant_responses", "otel_log_tool_details",
		"shelltime config disable agentHooks.sendContent",
	} {
		assert.Contains(t, section, want)
	}
}
