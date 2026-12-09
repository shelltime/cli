package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"
)

// vaultRequest is one call the fake server saw.
type vaultRequest struct {
	Method, Path, Query string
	Body                map[string]any
}

type vaultTestEnv struct {
	stdout, stderr *bytes.Buffer
	mu             sync.Mutex
	requests       []vaultRequest
}

func (e *vaultTestEnv) last() vaultRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.requests) == 0 {
		return vaultRequest{}
	}
	return e.requests[len(e.requests)-1]
}

// setupVaultTest points the vault commands at a fake server and fake
// streams. stdin is what `set` reads; stdinTTY and stdoutTTY say whether
// they look like a terminal.
func setupVaultTest(t *testing.T, stdin string, stdinTTY, stdoutTTY bool) *vaultTestEnv {
	t.Helper()
	mc := setupGrepActionTest(t)
	env := &vaultTestEnv{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := vaultRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			_ = json.Unmarshal(b, &req.Body)
		}
		env.mu.Lock()
		env.requests = append(env.requests, req)
		env.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/vault":
			_, _ = io.WriteString(w, `{"items":[{"name":"API_KEY","tags":["ai","prod"],"maskedValue":"sk-1********cdef","description":"The key","updatedAt":"2026-12-09T10:00:00Z"}]}`)
		case r.URL.Path == "/api/v1/vault/MISSING":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":404,"error":"No vault item has that name"}`)
		case r.Method == http.MethodGet && r.URL.Query().Get("full") == "true":
			_, _ = io.WriteString(w, `{"name":"API_KEY","value":"sk-123456789abcdef","masked":false,"maskedValue":"sk-1********cdef"}`)
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"name":"API_KEY","value":"sk-1********cdef","masked":true,"maskedValue":"sk-1********cdef","tags":["ai"]}`)
		case r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"item":{"name":"API_KEY","maskedValue":"sk-1********cdef"},"created":true}`)
		}
	}))
	t.Cleanup(server.Close)
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{Token: "tok", APIEndpoint: server.URL}, nil).Maybe()

	origIn, origOut, origErr := vaultStdin, vaultStdout, vaultStderr
	origInTTY, origOutTTY, origHidden := vaultStdinIsTerminal, vaultStdoutIsTerminal, vaultReadHidden
	vaultStdin = strings.NewReader(stdin)
	vaultStdout, vaultStderr = env.stdout, env.stderr
	vaultStdinIsTerminal = func() bool { return stdinTTY }
	vaultStdoutIsTerminal = func() bool { return stdoutTTY }
	vaultReadHidden = func() ([]byte, error) { return []byte("typed-secret"), nil }
	t.Cleanup(func() {
		vaultStdin, vaultStdout, vaultStderr = origIn, origOut, origErr
		vaultStdinIsTerminal, vaultStdoutIsTerminal, vaultReadHidden = origInTTY, origOutTTY, origHidden
	})
	return env
}

func runVault(args ...string) error {
	app := &cli.App{Name: "t", Commands: []*cli.Command{VaultCommand}}
	return app.Run(append([]string{"t", "vault"}, args...))
}

func TestVaultGet_FullAfterTheNameAndPiped(t *testing.T) {
	env := setupVaultTest(t, "", true, false)
	require.NoError(t, runVault("get", "API_KEY", "--full"))
	assert.Equal(t, "full=true", env.last().Query, "--full after the name is read, not taken as an argument")
	assert.Equal(t, "sk-123456789abcdef\n", env.stdout.String(), "piped: the value alone")
}

func TestVaultGet_MaskedInATerminal(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("get", "API_KEY"))
	assert.Empty(t, env.last().Query)
	out := env.stdout.String()
	assert.Contains(t, out, "API_KEY")
	assert.Contains(t, out, "sk-1********cdef")
	assert.Contains(t, out, "--full")
	assert.NotContains(t, out, "sk-123456789")
}

func TestVaultGet_JSON(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("get", "--full", "API_KEY", "-f", "json"))
	var got map[string]any
	require.NoError(t, json.Unmarshal(env.stdout.Bytes(), &got))
	assert.Equal(t, "sk-123456789abcdef", got["value"])
}

func TestVaultGet_Failures(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	err := runVault("get", "MISSING")
	assert.ErrorIs(t, err, ErrVaultFailed, "a failure exits non-zero")
	assert.Contains(t, env.stderr.String(), "No vault item has that name")

	env.stderr.Reset()
	err = runVault("get", "api_key")
	assert.ErrorIs(t, err, ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "did you mean API_KEY?")

	assert.ErrorIs(t, runVault("get"), ErrVaultFailed)
	assert.ErrorIs(t, runVault("get", "API_KEY", "--nope"), ErrVaultFailed)
}

func TestVaultList(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("ls"))
	assert.Empty(t, env.last().Query)
	out := env.stdout.String()
	assert.Contains(t, out, "API_KEY")
	assert.Contains(t, out, "sk-1********cdef")
	assert.Contains(t, out, "ai, prod")

	require.NoError(t, runVault("list", "api", "--tags", "tagA,", "tagB"))
	assert.Equal(t, "q=api&tags=tagA%2CtagB", env.last().Query, "`--tags tagA, tagB` is two tags")

	require.NoError(t, runVault("ls", "--tags", "tagA,", "tagB"))
	assert.Equal(t, "tags=tagA%2CtagB", env.last().Query, "also when the flag comes first")

	env.stdout.Reset()
	require.NoError(t, runVault("ls", "-f", "json"))
	var items []map[string]any
	require.NoError(t, json.Unmarshal(env.stdout.Bytes(), &items))
	assert.Equal(t, "API_KEY", items[0]["name"])
}

func TestVaultSet_FlagsAndTip(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("set", "--name=API_KEY", "--value=sk-123", "--description=The key", "--tags=aaa,bbb,ccc"))
	req := env.last()
	assert.Equal(t, http.MethodPut, req.Method)
	assert.Equal(t, "/api/v1/vault/API_KEY", req.Path)
	assert.Equal(t, map[string]any{"value": "sk-123", "description": "The key", "tags": []any{"aaa", "bbb", "ccc"}}, req.Body)
	assert.Contains(t, env.stdout.String(), "Created API_KEY")
	assert.NotContains(t, env.stdout.String(), "sk-123")
	assert.Contains(t, env.stderr.String(), "shell history")
}

func TestVaultSet_NameAsArgumentAndFlagsAfterIt(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("set", "API_KEY", "--value", "v1", "--tags", "a,", "b"))
	assert.Equal(t, "/api/v1/vault/API_KEY", env.last().Path)
	assert.Equal(t, map[string]any{"value": "v1", "tags": []any{"a", "b"}}, env.last().Body)
}

func TestVaultSet_ValueFromStdin(t *testing.T) {
	env := setupVaultTest(t, "piped-secret\n", false, false)
	require.NoError(t, runVault("set", "--name=API_KEY"))
	assert.Equal(t, map[string]any{"value": "piped-secret"}, env.last().Body, "without its line break")
	assert.NotContains(t, env.stderr.String(), "shell history")

	env = setupVaultTest(t, "dash-secret", true, true)
	require.NoError(t, runVault("set", "--name=API_KEY", "--value", "-"))
	assert.Equal(t, map[string]any{"value": "dash-secret"}, env.last().Body, "--value - reads stdin")
}

func TestVaultSet_PromptsInATerminal(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("set", "--name=API_KEY"))
	assert.Equal(t, map[string]any{"value": "typed-secret"}, env.last().Body)
	assert.Contains(t, env.stderr.String(), "Value for API_KEY (hidden)")
}

func TestVaultSet_MetadataOnly(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("set", "--name=API_KEY", "--tags="))
	assert.Equal(t, map[string]any{"tags": []any{}}, env.last().Body, "no prompt: an update of the tags alone, here clearing them")

	env = setupVaultTest(t, "", false, false)
	require.NoError(t, runVault("set", "--name=API_KEY", "--desc", "Rotated"))
	assert.Equal(t, map[string]any{"description": "Rotated"}, env.last().Body, "an empty stdin with metadata is no value")
}

func TestVaultSet_Failures(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	assert.ErrorIs(t, runVault("set", "--name=API_KEY"), ErrVaultFailed, "no value anywhere")
	assert.Contains(t, env.stderr.String(), "no value on stdin")
	assert.ErrorIs(t, runVault("set", "--value=x"), ErrVaultFailed, "no name")
	assert.ErrorIs(t, runVault("set", "--name=my key", "--value=x"), ErrVaultFailed)
	assert.ErrorIs(t, runVault("set", "--name=API_KEY", "--value="), ErrVaultFailed, "an empty value")
	assert.ErrorIs(t, runVault("set", "API_KEY", "extra", "--value=x"), ErrVaultFailed)
	env.mu.Lock()
	defer env.mu.Unlock()
	assert.Empty(t, env.requests, "nothing was sent")
}

func TestVaultFailIsTheSentinel(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	err := vaultFail(errors.New("boom"))
	assert.ErrorIs(t, err, ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "boom")
}
