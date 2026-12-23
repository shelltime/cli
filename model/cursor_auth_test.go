package model

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func isolateCursorAuthEnv(t *testing.T) (home, grokHome string) {
	t.Helper()
	home = t.TempDir()
	grokHome = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GROK_HOME", grokHome)
	t.Setenv("GROK_AUTH_PATH", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GROK_BUILD_AUTH_TOKEN", "")
	t.Setenv("GROK_BUILD_API_KEY", "")
	t.Setenv("GROK_BUILD_API_ENDPOINT", "")
	t.Setenv("CURSOR_AUTH_TOKEN", "")
	t.Setenv("CURSOR_API_KEY", "")
	t.Setenv("CURSOR_API_ENDPOINT", "")
	return home, grokHome
}

func writeGrokCursorSession(t *testing.T, path, token, origin string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	body := `{"cursor::session":{"key":"` + token + `","api_origin":"` + origin + `","auth_mode":"oidc"}}`
	require.NoError(t, os.WriteFile(path, []byte(body), 0600))
}

func TestLoadCursorAuth_ReadsGrokTUISession(t *testing.T) {
	_, grokHome := isolateCursorAuthEnv(t)
	writeGrokCursorSession(t, filepath.Join(grokHome, "auth.json"), "grok-tui-jwt", "https://api2.cursor.sh")

	auth, err := loadCursorAuthWithClient(context.Background(), nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "grok-tui-jwt", auth.AccessToken)
	assert.Equal(t, "https://api2.cursor.sh", auth.Endpoint)
	assert.Equal(t, "file:"+filepath.Join(grokHome, "auth.json"), auth.Source)
}

func TestLoadCursorAuth_GrokTUIBeatsEncryptedVscdb(t *testing.T) {
	_, grokHome := isolateCursorAuthEnv(t)
	writeGrokCursorSession(t, filepath.Join(grokHome, "auth.json"), "grok-tui-jwt", "")

	paths := cursorStateVscdbPaths()
	require.NotEmpty(t, paths)
	dbPath := paths[len(paths)-1]
	require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0755))
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO ItemTable (key, value) VALUES ('cursorAuth/accessToken', 'cursor-safe-storage:v1:encryptedblob')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	auth, err := loadCursorAuthWithClient(context.Background(), nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "grok-tui-jwt", auth.AccessToken)
	assert.Contains(t, auth.Source, "auth.json")
}

func TestLoadCursorAuth_GrokAuthPathOverridesHome(t *testing.T) {
	_, grokHome := isolateCursorAuthEnv(t)
	writeGrokCursorSession(t, filepath.Join(grokHome, "auth.json"), "home-jwt", "")
	override := filepath.Join(t.TempDir(), "custom-auth.json")
	writeGrokCursorSession(t, override, "path-jwt", "https://cursor.example")
	t.Setenv("GROK_AUTH_PATH", override)

	auth, err := loadCursorAuthWithClient(context.Background(), nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "path-jwt", auth.AccessToken)
	assert.Equal(t, "https://cursor.example", auth.Endpoint)
	assert.Equal(t, "file:"+override, auth.Source)
}

func TestLoadCursorAuth_GrokTUIBeatsCursorAuthFile(t *testing.T) {
	home, grokHome := isolateCursorAuthEnv(t)
	writeGrokCursorSession(t, filepath.Join(grokHome, "auth.json"), "grok-tui-jwt", "")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".cursor"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".cursor", "auth.json"), []byte(`{"accessToken":"cursor-file-jwt"}`), 0600))

	auth, err := loadCursorAuthWithClient(context.Background(), nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "grok-tui-jwt", auth.AccessToken)
}

func TestLoadCursorAuth_EnvTokenBeatsGrokTUI(t *testing.T) {
	_, grokHome := isolateCursorAuthEnv(t)
	writeGrokCursorSession(t, filepath.Join(grokHome, "auth.json"), "grok-tui-jwt", "")
	t.Setenv("GROK_BUILD_AUTH_TOKEN", "env-jwt")

	auth, err := loadCursorAuthWithClient(context.Background(), nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "env-jwt", auth.AccessToken)
	assert.Equal(t, "env:GROK_BUILD_AUTH_TOKEN", auth.Source)
}

func TestLoadCursorAuth_ConfigEndpointOverridesGrokOrigin(t *testing.T) {
	_, grokHome := isolateCursorAuthEnv(t)
	writeGrokCursorSession(t, filepath.Join(grokHome, "auth.json"), "grok-tui-jwt", "https://api2.cursor.sh")

	auth, err := loadCursorAuthWithClient(context.Background(), &CursorConfig{APIEndpoint: "https://custom.example/"}, nil)
	require.NoError(t, err)
	assert.Equal(t, "https://custom.example", auth.Endpoint)
}

func TestParseGrokAuthJSON(t *testing.T) {
	tok, origin := parseGrokAuthJSON([]byte(`{"cursor::session":{"key":" jwt ","api_origin":"https://api2.cursor.sh/"}}`))
	assert.Equal(t, "jwt", tok)
	assert.Equal(t, "https://api2.cursor.sh", origin)

	tok, origin = parseGrokAuthJSON([]byte(`{"accessToken":"legacy-jwt"}`))
	assert.Equal(t, "legacy-jwt", tok)
	assert.Equal(t, "", origin)

	tok, origin = parseGrokAuthJSON([]byte(`{"cursor::session":{"key":"cursor-safe-storage:v1:blob"}}`))
	assert.Equal(t, "", tok)
	assert.Equal(t, "", origin)

	tok, origin = parseGrokAuthJSON([]byte(`not json`))
	assert.Equal(t, "", tok)
	assert.Equal(t, "", origin)
}
