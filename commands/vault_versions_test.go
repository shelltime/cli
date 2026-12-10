package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVaultNamesInAnyCase(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("get", " api_key "))
	assert.Equal(t, "/api/v1/vault/API_KEY", env.last().Path, "a name is sent as the server keeps it")

	require.NoError(t, runVault("set", "api_key", "--value=sk-123456789abcdef"))
	assert.Equal(t, "/api/v1/vault/API_KEY", env.last().Path)

	require.NoError(t, runVault("logs", "Api_Key"))
	assert.Contains(t, env.last().Query, "name=API_KEY")
}

func TestVaultSet_AnyBinaryFile(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	path := filepath.Join(t.TempDir(), "release.jks")
	require.NoError(t, os.WriteFile(path, []byte{0xfe, 0xed, 0xfe, 0xed, 0x00}, 0o600))

	require.NoError(t, runVault("set", "--name=RELEASE_KEYSTORE", "--file", path))
	assert.Equal(t, map[string]any{
		"file": map[string]any{"name": "release.jks", "encoding": "base64", "content": "/u3+7QA="},
	}, env.last().Body, "a file that isn't text goes as its bytes in base64")
}

func TestVaultRm(t *testing.T) {
	t.Run("asks in a terminal", func(t *testing.T) {
		env := setupVaultTest(t, "y\n", true, true)
		require.NoError(t, runVault("rm", "api_key"))
		assert.Equal(t, "DELETE /api/v1/vault/API_KEY", env.last().Method+" "+env.last().Path)
		assert.Contains(t, env.stderr.String(), "Delete API_KEY? It can be restored for 90 days. [y/N]")
		assert.Contains(t, env.stdout.String(), "Deleted API_KEY")
		assert.Contains(t, env.stderr.String(), "shelltime vault restore API_KEY")
	})
	t.Run("no keeps it", func(t *testing.T) {
		env := setupVaultTest(t, "n\n", true, true)
		assert.ErrorIs(t, runVault("rm", "API_KEY"), ErrVaultFailed)
		assert.Contains(t, env.stderr.String(), "Nothing was deleted")
		assert.Empty(t, env.requests)
	})
	t.Run("a script says --yes", func(t *testing.T) {
		env := setupVaultTest(t, "", false, false)
		assert.ErrorIs(t, runVault("rm", "API_KEY"), ErrVaultFailed)
		assert.Contains(t, env.stderr.String(), "add --yes to delete API_KEY without being asked")
		assert.Empty(t, env.requests)

		require.NoError(t, runVault("rm", "API_KEY", "--yes"))
		assert.Equal(t, "DELETE /api/v1/vault/API_KEY", env.last().Method+" "+env.last().Path)
	})
	t.Run("failures", func(t *testing.T) {
		env := setupVaultTest(t, "", false, false)
		assert.ErrorIs(t, runVault("rm", "MISSING", "-y"), ErrVaultFailed)
		assert.Contains(t, env.stderr.String(), "No vault item has that name")
		assert.ErrorIs(t, runVault("rm"), ErrVaultFailed)
		assert.ErrorIs(t, runVault("rm", "A", "B", "-y"), ErrVaultFailed)
	})
}

func TestVaultHistory(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("history", "api_key"))
	assert.Equal(t, "/api/v1/vault/API_KEY/versions", env.last().Path)
	out := env.stdout.String()
	assert.Contains(t, out, "sk-o********1111")
	assert.Contains(t, out, "9")
	assert.Contains(t, out, "update")
	assert.Contains(t, out, "shelltime vault restore API_KEY VERSION")

	env.stdout.Reset()
	require.NoError(t, runVault("history", "API_KEY", "--format", "json"))
	var versions []map[string]any
	require.NoError(t, json.Unmarshal(env.stdout.Bytes(), &versions))
	require.Len(t, versions, 2)
	assert.Equal(t, float64(9), versions[0]["id"])

	env.stdout.Reset()
	require.NoError(t, runVault("history", "OTHER"))
	assert.Contains(t, env.stdout.String(), "OTHER has no earlier versions")
}

func TestVaultRestore(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("restore", "api_key", "7"))
	assert.Equal(t, "POST /api/v1/vault/API_KEY/versions/7/restore", env.last().Method+" "+env.last().Path)
	assert.Contains(t, env.stdout.String(), "Restored API_KEY (version 7)")

	env.stdout.Reset()
	env.requests = nil
	require.NoError(t, runVault("restore", "API_KEY"))
	require.Len(t, env.requests, 2, "the versions, then the restore")
	assert.Equal(t, "/api/v1/vault/API_KEY/versions", env.requests[0].Path)
	assert.Equal(t, "/api/v1/vault/API_KEY/versions/9/restore", env.requests[1].Path, "the newest version")

	env.stdout.Reset()
	require.NoError(t, runVault("restore", "OLD_KEY", "#4"))
	assert.Contains(t, env.stdout.String(), "Brought back OLD_KEY (version 4)")

	assert.ErrorIs(t, runVault("restore", "OTHER"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "OTHER has no earlier versions to restore")
	assert.ErrorIs(t, runVault("restore", "API_KEY", "latest"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), `"latest" isn't a version`)
	assert.ErrorIs(t, runVault("restore"), ErrVaultFailed)
}

func TestVaultDeleted(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("deleted"))
	assert.Equal(t, "/api/v1/vault-deleted", env.last().Path)
	assert.Contains(t, env.stdout.String(), "OLD_KEY")
	assert.Contains(t, env.stdout.String(), "shelltime vault restore NAME")

	env.stdout.Reset()
	require.NoError(t, runVault("deleted", "-f", "json"))
	assert.True(t, strings.HasPrefix(strings.TrimSpace(env.stdout.String()), "["))
}

func TestVaultExport(t *testing.T) {
	env := setupVaultTest(t, "", true, false)
	require.NoError(t, runVault("export", "api_key", "db_url"))
	assert.Equal(t, "POST /api/v1/vault-values", env.last().Method+" "+env.last().Path)
	assert.Equal(t, map[string]any{"names": []any{"API_KEY", "DB_URL"}}, env.last().Body)
	assert.Equal(t, "API_KEY=sk-123\n"+
		"APNS_KEY=\"-----BEGIN\\nkey\\n\"\n"+
		"DB_URL='postgres://u:p@h/db?x=1 2'\n"+
		"DIST_CERT=MIIKAP/+\n"+
		`QUOTED="it's \"$HOME\"\nnext"`+"\n", env.stdout.String())

	env.stdout.Reset()
	require.NoError(t, runVault("export", "--tags", "prod", "--prefix", "app_", "--format", "shell"))
	assert.Equal(t, map[string]any{"tags": []any{"prod"}, "prefix": "APP_"}, env.last().Body)
	assert.Contains(t, env.stdout.String(), "export API_KEY='sk-123'\n")
	assert.Contains(t, env.stdout.String(), `export QUOTED='it'\''s "$HOME"`+"\nnext'\n")

	env.stdout.Reset()
	require.NoError(t, runVault("export", "--all", "-f", "json"))
	assert.Empty(t, env.last().Body, "--all picks everything")
	var values map[string]string
	require.NoError(t, json.Unmarshal(env.stdout.Bytes(), &values))
	assert.Equal(t, "-----BEGIN\nkey\n", values["APNS_KEY"])
	assert.Equal(t, "MIIKAP/+", values["DIST_CERT"])
}

func TestVaultExport_ToAFile(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	require.NoError(t, runVault("export", "--all", "-o", path))
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(b), "API_KEY=sk-123\n")
	st, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), st.Mode().Perm())
	assert.Contains(t, env.stderr.String(), "Wrote 5 vault items to "+path)
	assert.Empty(t, env.stdout.String())

	env.requests = nil
	assert.ErrorIs(t, runVault("export", "--all", "-o", path), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "add --force to replace it")
	assert.Empty(t, env.requests, "nothing is read when the file can't be written")
	require.NoError(t, runVault("export", "--all", "-o", path, "--force"))

	assert.ErrorIs(t, runVault("export", "--all", "-o", dir), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "is a folder")
}

// -o - is stdout, as without --output, even beside a file or folder named "-".
func TestVaultExport_DashIsStdout(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.Mkdir("-", 0o700))
	require.NoError(t, runVault("export", "API_KEY", "-o", "-"))
	assert.Contains(t, env.stdout.String(), "API_KEY=sk-123\n", "written to stdout")
	entries, err := os.ReadDir(filepath.Join(dir, "-"))
	require.NoError(t, err)
	assert.Empty(t, entries, "nothing written beside it")
}

// Each name the vault sets is in the command's environment once, holding the
// vault's value, whatever reads it.
func TestVaultRunEnv(t *testing.T) {
	env := vaultRunEnv(
		[]string{"PATH=/bin", "API_KEY=from-the-shell", "HOME=/home/me", "API_KEY=again", "EMPTY="},
		[]model.VaultValue{
			{VaultItem: model.VaultItem{Name: "API_KEY"}, Value: "sk-123"},
			{VaultItem: model.VaultItem{Name: "NEW_ONE"}, Value: "x"},
		},
	)
	assert.Equal(t, []string{"PATH=/bin", "HOME=/home/me", "EMPTY="}, env)
}

func TestVaultExport_Failures(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	assert.ErrorIs(t, runVault("export"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "pick the items: names, --tags, --prefix, or --all")
	assert.ErrorIs(t, runVault("export", "--all", "API_KEY"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "--all picks every item")
	assert.ErrorIs(t, runVault("export", "--prefix", "1x"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "isn't the start of a vault name")
	assert.ErrorIs(t, runVault("export", "--all", "--format", "yaml"), ErrVaultFailed)
	assert.ErrorIs(t, runVault("export", "api-key"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "did you mean API_KEY?")
	assert.Empty(t, env.requests, "nothing was read")

	assert.ErrorIs(t, runVault("export", "API_KEY", "MISSING"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "no vault item is called MISSING")
	assert.ErrorIs(t, runVault("export", "BROKEN"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "the server couldn't open BROKEN")
	assert.ErrorIs(t, runVault("export", "--tags", "none"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "no vault items match")
	assert.Empty(t, env.stdout.String(), "nothing printed on a failure")
}

func TestVaultQuoting(t *testing.T) {
	for in, want := range map[string]string{
		"sk-123":                "sk-123",
		"a+b/c=":                "a+b/c=",
		"":                      "''",
		"two words":             "'two words'",
		"$HOME #x":              "'$HOME #x'",
		"it's":                  `"it's"`,
		"line\nnext":            `"line\nnext"`,
		`back\slash "q"` + "\n": `"back\\slash \"q\"\n"`,
	} {
		assert.Equal(t, want, vaultDotenvValue(in), in)
	}
	assert.Equal(t, `'it'\''s'`, vaultShellQuote("it's"))
	assert.Equal(t, "''", vaultShellQuote(""))
}
