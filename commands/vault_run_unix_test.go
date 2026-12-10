//go:build !windows

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVaultRun_SetsTheValues(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	t.Setenv("API_KEY", "from-the-shell")
	require.NoError(t, runVault("run", "--names", "api_key,db_url", "--", "sh", "-c", `printf '%s|%s|%s' "$API_KEY" "$DB_URL" "$APNS_KEY"`))
	assert.Equal(t, map[string]any{"names": []any{"API_KEY", "DB_URL"}}, env.last().Body)
	assert.Equal(t, "sk-123|postgres://u:p@h/db?x=1 2|-----BEGIN\nkey\n", env.stdout.String(), "the vault's value wins over the shell's")
}

func TestVaultRun_FlagsAfterTheCommandAreItsOwn(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	require.NoError(t, runVault("run", "--tags", "prod", "sh", "-c", `printf '%s' "$1"`, "sh", "--names"))
	assert.Equal(t, "--names", env.stdout.String())
	assert.Equal(t, map[string]any{"tags": []any{"prod"}}, env.last().Body)
}

func TestVaultRun_ExitCode(t *testing.T) {
	setupVaultTest(t, "", false, false)
	err := runVault("run", "--all", "--", "sh", "-c", "exit 3")
	var exit *VaultRunExitError
	require.True(t, errors.As(err, &exit), "%v", err)
	assert.Equal(t, 3, exit.Code)

	err = runVault("run", "--all", "--", "sh", "-c", "kill -KILL $$")
	require.True(t, errors.As(err, &exit), "%v", err)
	assert.Equal(t, 128+9, exit.Code, "killed by a signal: 128 + its number")
}

func TestVaultRun_ForwardsSignals(t *testing.T) {
	setupVaultTest(t, "", false, false)
	// The command asks for a SIGTERM to its parent, which passes it on
	err := runVault("run", "--all", "--", "sh", "-c", `trap 'exit 7' TERM; kill -TERM $PPID; sleep 5 >/dev/null 2>&1 & wait`)
	var exit *VaultRunExitError
	require.True(t, errors.As(err, &exit), "%v", err)
	assert.Equal(t, 7, exit.Code)
}

func TestVaultRun_FilePaths(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	require.NoError(t, runVault("run", "--all", "--file-paths", "--", "sh", "-c",
		`cat "$APNS_KEY"; printf '%s\n' "$APNS_KEY"; od -An -tx1 "$DIST_CERT" | tr -d ' \n'; echo; stat -c %a "$APNS_KEY" 2>/dev/null || stat -f %Lp "$APNS_KEY"`))
	lines := strings.Split(env.stdout.String(), "\n")
	require.GreaterOrEqual(t, len(lines), 6, env.stdout.String())
	assert.Equal(t, "-----BEGIN", lines[0])
	assert.Equal(t, "key", lines[1])
	path := lines[2]
	assert.Equal(t, "AuthKey_ABC123.p8", filepath.Base(path))
	assert.Equal(t, "3082", lines[3][:4], "a binary file as its bytes")
	assert.Equal(t, "600", lines[4], "readable by the owner only")
	_, err := os.Stat(filepath.Dir(filepath.Dir(path)))
	assert.True(t, os.IsNotExist(err), "the folder is deleted when the command ends")
}

func TestVaultRun_Failures(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	assert.ErrorIs(t, runVault("run", "--all"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "usage: shelltime vault run")
	assert.ErrorIs(t, runVault("run", "--", "true"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "pick the items")
	assert.ErrorIs(t, runVault("run", "--all", "--", "no-such-command-shelltime"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "no-such-command-shelltime: command not found")
	assert.Empty(t, env.requests, "nothing was read")

	marker := filepath.Join(t.TempDir(), "ran")
	assert.ErrorIs(t, runVault("run", "--names", "API_KEY,MISSING", "--", "touch", marker), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "no vault item is called MISSING")
	assert.NoFileExists(t, marker, "the command doesn't run without every value")
}
