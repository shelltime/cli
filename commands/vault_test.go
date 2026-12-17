package commands

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

// vaultRequest is one call the fake server saw.
type vaultRequest struct {
	Method, Path, Query string
	Client, Caller      string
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
		req := vaultRequest{
			Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery,
			Client: r.Header.Get(model.VaultClientHeader), Caller: r.Header.Get(model.VaultCallerHeader),
		}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			_ = json.Unmarshal(b, &req.Body)
		}
		env.mu.Lock()
		env.requests = append(env.requests, req)
		env.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/vault/API_KEY":
			_, _ = io.WriteString(w, `{"deleted":true}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":404,"error":"No vault item has that name"}`)
		case r.URL.Path == "/api/v1/vault/API_KEY/versions":
			_, _ = io.WriteString(w, `{"items":[`+
				`{"id":9,"name":"API_KEY","kind":"text","maskedValue":"sk-o********1111","tags":[],"reason":"update","updatedAt":"2026-12-08T10:00:00Z","replacedAt":"2026-12-09T10:00:00Z"},`+
				`{"id":7,"name":"API_KEY","kind":"text","maskedValue":"********","tags":[],"reason":"update","updatedAt":"2026-12-01T10:00:00Z","replacedAt":"2026-12-08T10:00:00Z"}]}`)
		case strings.HasSuffix(r.URL.Path, "/versions"):
			_, _ = io.WriteString(w, `{"items":[]}`)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/vault/API_KEY/versions/"):
			_, _ = io.WriteString(w, `{"item":{"name":"API_KEY","kind":"text","maskedValue":"sk-o********1111","tags":[]},"created":false}`)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/vault/OLD_KEY/versions/"):
			_, _ = io.WriteString(w, `{"item":{"name":"OLD_KEY","kind":"text","maskedValue":"********","tags":[]},"created":true}`)
		case r.URL.Path == "/api/v1/vault-deleted":
			_, _ = io.WriteString(w, `{"items":[{"name":"OLD_KEY","deletedAt":"2026-12-09T10:00:00Z","versions":2,"recreated":false,`+
				`"latest":{"id":4,"name":"OLD_KEY","kind":"text","maskedValue":"********","tags":[],"reason":"delete"}}]}`)
		case r.URL.Path == "/api/v1/vault-values":
			names, _ := req.Body["names"].([]any)
			for _, n := range names {
				switch n {
				case "MISSING":
					_, _ = io.WriteString(w, `{"items":[],"missing":["MISSING"]}`)
					return
				case "BROKEN":
					_, _ = io.WriteString(w, `{"items":[{"name":"BROKEN","kind":"text","value":"","broken":true}],"missing":[]}`)
					return
				}
			}
			if tags, _ := req.Body["tags"].([]any); len(tags) == 1 && tags[0] == "none" {
				_, _ = io.WriteString(w, `{"items":[],"missing":[]}`)
				return
			}
			_, _ = io.WriteString(w, `{"items":[`+
				`{"name":"API_KEY","kind":"text","value":"sk-123"},`+
				`{"name":"APNS_KEY","kind":"file","fileName":"AuthKey_ABC123.p8","encoding":"text","value":"-----BEGIN\nkey\n"},`+
				`{"name":"DB_URL","kind":"text","value":"postgres://u:p@h/db?x=1 2"},`+
				`{"name":"DIST_CERT","kind":"file","fileName":"dist.p12","encoding":"base64","value":"MIIKAP/+"},`+
				`{"name":"QUOTED","kind":"text","value":"it's \"$HOME\"\nnext"}],"missing":[]}`)
		case r.URL.Path == "/api/v1/vault":
			_, _ = io.WriteString(w, `{"items":[{"name":"API_KEY","kind":"text","tags":["ai","prod"],"maskedValue":"sk-1********cdef","description":"The key","updatedAt":"2026-12-09T10:00:00Z"},`+
				`{"name":"APNS_KEY","kind":"file","fileName":"AuthKey_ABC123.p8","contentType":"application/pkcs8","size":257,"maskedValue":"********","tags":[]}]}`)
		case r.URL.Path == "/api/v1/vault-access":
			_, _ = io.WriteString(w, `{"items":[`+
				`{"id":12,"itemName":"APNS_KEY","action":"download","outcome":"ok","channel":"cli","auth":"api_token","apiTokenName":"laptop","ip":"203.0.113.9","country":"SG","city":"Singapore","client":"shelltime CLI","clientVersion":"0.1.205","os":"darwin","osVersion":"26.1","arch":"arm64","hostname":"mbp","osUser":"dev","agent":"claude_code","agentSession":"sess-1","process":"zsh > claude","cwd":"/Users/dev/app","repository":"https://github.com/acme/app","extra":{"terminal":"ghostty"},"createdAt":"2026-12-09T10:00:00Z"},`+
				`{"id":11,"itemName":"API_KEY","action":"delete","outcome":"denied","channel":"web","ip":"198.51.100.1","client":"Firefox","clientVersion":"146.0","createdAt":"2026-12-09T09:00:00Z"}],"hasMore":true,"nextBefore":11}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/vault/APNS_KEY":
			_, _ = io.WriteString(w, `{"item":{"name":"APNS_KEY","kind":"file","fileName":"AuthKey_ABC123.p8","contentType":"application/pkcs8","size":12,"maskedValue":"********"},"created":true}`)
		case r.URL.Path == "/api/v1/vault/APNS_KEY" && r.URL.Query().Get("full") == "true":
			_, _ = io.WriteString(w, `{"name":"APNS_KEY","kind":"file","fileName":"AuthKey_ABC123.p8","contentType":"application/pkcs8","size":11,"masked":false,"maskedValue":"********","value":"-----BEGIN\n"}`)
		case r.URL.Path == "/api/v1/vault/APNS_KEY":
			_, _ = io.WriteString(w, `{"name":"APNS_KEY","kind":"file","fileName":"AuthKey_ABC123.p8","contentType":"application/pkcs8","size":12,"value":"********","masked":true,"maskedValue":"********"}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/vault/DIST_CERT":
			_, _ = io.WriteString(w, `{"item":{"name":"DIST_CERT","kind":"file","fileName":"dist.p12","contentType":"application/x-pkcs12","encoding":"base64","size":6,"maskedValue":"********"},"created":true}`)
		case r.URL.Path == "/api/v1/vault/DIST_CERT" && r.URL.Query().Get("full") == "true":
			_, _ = io.WriteString(w, `{"name":"DIST_CERT","kind":"file","fileName":"dist.p12","contentType":"application/x-pkcs12","encoding":"base64","size":6,"masked":false,"maskedValue":"********","value":"MIIKAP/+"}`)
		case r.URL.Path == "/api/v1/vault/DIST_CERT":
			_, _ = io.WriteString(w, `{"name":"DIST_CERT","kind":"file","fileName":"dist.p12","contentType":"application/x-pkcs12","encoding":"base64","size":6,"value":"********","masked":true,"maskedValue":"********"}`)
		case r.URL.Path == "/api/v1/vault/APP_ENV":
			_, _ = io.WriteString(w, `{"name":"APP_ENV","kind":"file","fileName":"app.env","contentType":"text/plain","size":3,"masked":false,"maskedValue":"********","value":"A=1"}`)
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
	origPiped := vaultStdinIsPiped
	vaultStdinIsPiped = func() bool { return !stdinTTY }
	t.Cleanup(func() {
		vaultStdin, vaultStdout, vaultStderr = origIn, origOut, origErr
		vaultStdinIsTerminal, vaultStdoutIsTerminal, vaultReadHidden = origInTTY, origOutTTY, origHidden
		vaultStdinIsPiped = origPiped
	})
	return env
}

func runVault(args ...string) error {
	app := &cli.Command{Name: "t", Commands: []*cli.Command{VaultCommand}}
	return app.Run(context.Background(), append([]string{"t", "vault"}, args...))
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
	err = runVault("get", "api-key")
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

func TestVaultRequestsSayWhoAsks(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("get", "API_KEY"))
	req := env.last()
	assert.True(t, strings.HasPrefix(req.Client, "cli/"), req.Client)
	raw, err := base64.RawURLEncoding.DecodeString(req.Caller)
	require.NoError(t, err)
	var caller map[string]string
	require.NoError(t, json.Unmarshal(raw, &caller))
	assert.NotEmpty(t, caller["os"])
	assert.NotEmpty(t, caller["cwd"])
}

func TestVaultSet_File(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	path := filepath.Join(dir, "AuthKey_ABC123.p8")
	require.NoError(t, os.WriteFile(path, []byte("-----BEGIN\n"), 0o600))

	require.NoError(t, runVault("set", "--name=APNS_KEY", "--file", path, "--tags=ios"))
	req := env.last()
	assert.Equal(t, "/api/v1/vault/APNS_KEY", req.Path)
	assert.Equal(t, map[string]any{
		"file": map[string]any{"name": "AuthKey_ABC123.p8", "encoding": "text", "content": "-----BEGIN\n"},
		"tags": []any{"ios"},
	}, req.Body, "the base name only, the contents as text, and no content type: the server guesses it")
	assert.Contains(t, env.stdout.String(), "Created APNS_KEY  file AuthKey_ABC123.p8 (application/pkcs8, 12 B)")

	require.NoError(t, runVault("set", "APNS_KEY", "--file", path, "--content-type", "application/x-pem-file"))
	assert.Equal(t, "application/x-pem-file", env.last().Body["file"].(map[string]any)["contentType"])

	stdinEnv := setupVaultTest(t, "ignored", false, false)
	require.NoError(t, runVault("set", "--name=APNS_KEY", "--file="+path))
	assert.NotContains(t, stdinEnv.last().Body, "value", "a file wins over a piped stdin")
}

func TestVaultSet_FileFailures(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	key := filepath.Join(dir, "AuthKey_ABC123.p8")
	require.NoError(t, os.WriteFile(key, []byte("k"), 0o600))
	empty := filepath.Join(dir, "empty.p8")
	require.NoError(t, os.WriteFile(empty, nil, 0o600))
	big := filepath.Join(dir, "big.txt")
	require.NoError(t, os.WriteFile(big, []byte(strings.Repeat("a", model.VaultFileMaxBytes+1)), 0o600))
	pem := filepath.Join(dir, "cert.p12")
	require.NoError(t, os.WriteFile(pem, []byte("-----BEGIN CERTIFICATE-----\n"), 0o600))

	assert.ErrorIs(t, runVault("set", "--name=K", "--file", key, "--value=v"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "one or the other")
	assert.ErrorIs(t, runVault("set", "--name=K", "--content-type=text/plain", "--value=v"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "--content-type goes with --file")
	assert.ErrorIs(t, runVault("set", "--name=K", "--file", empty), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "is empty")
	assert.ErrorIs(t, runVault("set", "--name=K", "--file", big), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "vault files are at most 256.0 KiB")
	assert.ErrorIs(t, runVault("set", "--name=K", "--file", pem), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "cert.p12 isn't a PKCS#12 certificate")
	assert.ErrorIs(t, runVault("set", "--name=K", "--file", dir), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "is a folder")
	assert.ErrorIs(t, runVault("set", "--name=K", "--file", filepath.Join(dir, "nope")), ErrVaultFailed)
	assert.ErrorIs(t, runVault("set", "--file", key), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "--name=AUTHKEY_ABC123", "a name suggested from the file's")
	env.mu.Lock()
	defer env.mu.Unlock()
	assert.Empty(t, env.requests, "nothing was sent")
}

func TestVaultGet_FileToAFolder(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	require.NoError(t, runVault("get", "APNS_KEY", "-o", dir))
	assert.Equal(t, "full=true", env.last().Query, "-o reads the whole file")
	path := filepath.Join(dir, "AuthKey_ABC123.p8")
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "-----BEGIN\n", string(got))
	st, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), st.Mode().Perm(), "readable by its owner only")
	assert.Contains(t, env.stderr.String(), "Saved APNS_KEY to "+path)

	err = runVault("get", "APNS_KEY", "-o", dir)
	assert.ErrorIs(t, err, ErrVaultFailed, "never replaces a file by surprise")
	assert.Contains(t, env.stderr.String(), "add --force")
	require.NoError(t, runVault("get", "APNS_KEY", "--output", path, "--force"))

	valuePath := filepath.Join(dir, "token")
	require.NoError(t, runVault("get", "API_KEY", "-o", valuePath))
	got, err = os.ReadFile(valuePath)
	require.NoError(t, err)
	assert.Equal(t, "sk-123456789abcdef", string(got), "a value is written as it is, without a line break")

	assert.ErrorIs(t, runVault("get", "API_KEY", "--force"), ErrVaultFailed, "--force needs --output")
}

func TestVaultGet_FileFull(t *testing.T) {
	env := setupVaultTest(t, "", true, false)
	require.NoError(t, runVault("get", "APP_ENV", "--full"))
	assert.Equal(t, "A=1", env.stdout.String(), "piped: the contents as they are")

	env = setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("get", "APP_ENV", "--full"))
	assert.Equal(t, "A=1\n", env.stdout.String(), "in a terminal, ending its line")

	env.stdout.Reset()
	require.NoError(t, runVault("get", "APNS_KEY", "--full"))
	assert.Equal(t, "-----BEGIN\n", env.stdout.String(), "a file shows in the terminal")

	env.stdout.Reset()
	require.NoError(t, runVault("get", "APNS_KEY"))
	out := env.stdout.String()
	assert.Contains(t, out, "AuthKey_ABC123.p8")
	assert.Contains(t, out, "application/pkcs8")
	assert.Contains(t, out, "12 B")
	assert.Contains(t, out, "Add --full to show it")
	assert.Contains(t, out, "-o PATH")
}

func TestVaultList_Files(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("ls"))
	out := env.stdout.String()
	assert.Contains(t, out, "TYPE")
	assert.Contains(t, out, "AuthKey_ABC123.p8 (257 B)")
}

func TestVaultLogs(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("logs"))
	assert.Equal(t, "/api/v1/vault-access", env.last().Path)
	assert.Equal(t, "limit=20", env.last().Query)
	out := env.stdout.String()
	for _, want := range []string{"APNS_KEY", "download", "claude_code", "mbp", "203.0.113.9 (Singapore, SG)", "shelltime CLI 0.1.205", "delete (denied)", "--before 11"} {
		assert.Contains(t, out, want)
	}

	env.stdout.Reset()
	require.NoError(t, runVault("logs", "APNS_KEY", "-n", "5", "--before", "40", "--actions", "reveal,download", "--details"))
	assert.Equal(t, "actions=reveal%2Cdownload&before=40&limit=5&name=APNS_KEY", env.last().Query)
	out = env.stdout.String()
	for _, want := range []string{"Processes:", "zsh > claude", "Folder:", "/Users/dev/app", "Repository:", "claude_code (session sess-1)", "api_token (laptop)", "terminal:", "ghostty", "More: shelltime vault logs APNS_KEY --limit 5 --actions reveal,download --details --before 11"} {
		assert.Contains(t, out, want)
	}

	env.stdout.Reset()
	require.NoError(t, runVault("logs", "-f", "json"))
	var page map[string]any
	require.NoError(t, json.Unmarshal(env.stdout.Bytes(), &page))
	assert.Len(t, page["items"], 2)

	assert.ErrorIs(t, runVault("logs", "--actions", "peek"), ErrVaultFailed)
	assert.ErrorIs(t, runVault("logs", "-n", "500"), ErrVaultFailed)
	assert.ErrorIs(t, runVault("logs", "bad name"), ErrVaultFailed)
}

// A .p12 or .pfx is the one binary file: sent as base64, saved as its bytes
func TestVaultP12(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	p12 := []byte{0x30, 0x82, 0x0a, 0x00, 0xff, 0xfe}
	path := filepath.Join(dir, "dist.p12")
	require.NoError(t, os.WriteFile(path, p12, 0o600))

	require.NoError(t, runVault("set", "--name=DIST_CERT", "--file", path))
	assert.Equal(t, map[string]any{
		"file": map[string]any{"name": "dist.p12", "encoding": "base64", "content": "MIIKAP/+"},
	}, env.last().Body, "its bytes in base64")
	assert.Contains(t, env.stdout.String(), "Created DIST_CERT  file dist.p12 (application/x-pkcs12, 6 B)")

	out := filepath.Join(dir, "out")
	require.NoError(t, os.Mkdir(out, 0o700))
	require.NoError(t, runVault("get", "DIST_CERT", "-o", out))
	got, err := os.ReadFile(filepath.Join(out, "dist.p12"))
	require.NoError(t, err)
	assert.Equal(t, p12, got, "-o saves the certificate itself")
	assert.Contains(t, env.stderr.String(), "(6 B)")

	env.stdout.Reset()
	require.NoError(t, runVault("get", "DIST_CERT"))
	assert.Contains(t, env.stdout.String(), "Add --full to show its base64, or save the file with: shelltime vault get DIST_CERT -o PATH")
	env.stdout.Reset()
	require.NoError(t, runVault("get", "DIST_CERT", "--full"))
	assert.Equal(t, "MIIKAP/+\n", env.stdout.String(), "--full shows its base64")

	piped := setupVaultTest(t, "", true, false)
	require.NoError(t, runVault("get", "DIST_CERT", "--full"))
	assert.Equal(t, "MIIKAP/+", piped.stdout.String(), "piped: the base64 as it is, for base64 -d")
	require.NoError(t, runVault("get", "DIST_CERT", "-o", "-"))
	assert.Equal(t, append([]byte("MIIKAP/+"), p12...), piped.stdout.Bytes(), "-o - writes the bytes")
}

// failingWriter fails every write, like a pipe its reader closed.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// blockingReader is a stdin nobody ever writes to or closes.
type blockingReader struct{ t *testing.T }

func (r blockingReader) Read([]byte) (int, error) {
	r.t.Error("stdin was read")
	return 0, io.EOF
}

func TestVaultGet_MaskedWhenPiped(t *testing.T) {
	env := setupVaultTest(t, "", true, false)
	require.NoError(t, runVault("get", "API_KEY"))
	assert.Equal(t, "sk-1********cdef\n", env.stdout.String(), "the masked value, never the real one")
	assert.Contains(t, env.stderr.String(), "API_KEY is masked: add --full to print the value")

	env.stderr.Reset()
	env.stdout.Reset()
	require.NoError(t, runVault("get", "APNS_KEY"))
	assert.Equal(t, "********\n", env.stdout.String())
	assert.Contains(t, env.stderr.String(), "APNS_KEY is masked: add --full to print its contents, or save the file with -o PATH")

	env.stderr.Reset()
	require.NoError(t, runVault("get", "API_KEY", "--full"))
	assert.Empty(t, env.stderr.String(), "nothing to say with --full")
}

func TestVaultGet_WriteFailuresFail(t *testing.T) {
	for _, args := range [][]string{
		{"get", "API_KEY", "--full"},
		{"get", "API_KEY"},
		{"get", "APP_ENV", "--full"},
		{"get", "DIST_CERT", "-o", "-"},
		{"get", "API_KEY", "-f", "json"},
		{"ls", "-f", "json"},
		{"logs", "-f", "json"},
	} {
		for _, tty := range []bool{false, true} {
			env := setupVaultTest(t, "", true, tty)
			vaultStdout = failingWriter{}
			err := runVault(args...)
			assert.ErrorIs(t, err, ErrVaultFailed, "%v (terminal %v): a failed write exits non-zero", args, tty)
			assert.Contains(t, env.stderr.String(), "broken pipe", "%v", args)
		}
	}
}

func TestVaultGet_ForceReplacesOwnerOnly(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o644))
	require.NoError(t, os.Chmod(path, 0o644))

	require.NoError(t, runVault("get", "API_KEY", "-o", path, "--force"))
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "sk-123456789abcdef", string(got))
	st, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), st.Mode().Perm(), "a replaced file is readable by its owner only, whatever it was")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no file left behind")
	assert.Contains(t, env.stderr.String(), "Saved API_KEY to "+path)
}

func TestVaultGet_FailedSaveKeepsTheOldFile(t *testing.T) {
	setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
	orig := vaultFileWrite
	t.Cleanup(func() { vaultFileWrite = orig })
	vaultFileWrite = func(f *os.File, b []byte) (int, error) {
		n, _ := f.Write(b[:len(b)/2])
		return n, errors.New("no space left on device")
	}

	assert.ErrorIs(t, runVault("get", "API_KEY", "-o", path, "--force"), ErrVaultFailed)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "old", string(got), "the old file stays whole")

	fresh := filepath.Join(dir, "fresh")
	assert.ErrorIs(t, runVault("get", "API_KEY", "-o", fresh), ErrVaultFailed)
	assert.NoFileExists(t, fresh, "half a file isn't left to stop the next try")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file left behind")

	vaultFileWrite = orig
	require.NoError(t, runVault("get", "API_KEY", "-o", fresh))
}

func TestVaultCreateFile_RemovesWhatFailed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	require.NoError(t, vaultCreateFile(path, []byte("v")))
	assert.ErrorIs(t, vaultCreateFile(path, []byte("w")), os.ErrExist, "never replaces a file")
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "v", string(got))

	require.NoError(t, vaultReplaceFile(path, []byte("w")))
	got, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "w", string(got))
	assert.Error(t, vaultReplaceFile(filepath.Join(t.TempDir(), "missing", "token"), []byte("x")))
}

func TestVaultSet_MetadataLeavesStdinAlone(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	vaultStdin = blockingReader{t}
	require.NoError(t, runVault("set", "--name=API_KEY", "--tags=a,b"))
	assert.Equal(t, map[string]any{"tags": []any{"a", "b"}}, env.last().Body)
	assert.Contains(t, env.stderr.String(), "Add --value - to save a value from it too")

	env = setupVaultTest(t, "piped-secret\n", false, false)
	require.NoError(t, runVault("set", "--name=API_KEY", "--tags=a", "--value", "-"))
	assert.Equal(t, map[string]any{"value": "piped-secret", "tags": []any{"a"}}, env.last().Body, "--value - reads it too")

	env = setupVaultTest(t, "", false, false)
	assert.ErrorIs(t, runVault("set", "--name=API_KEY", "--desc=x", "--value", "-"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "no value on stdin")

	env = setupVaultTest(t, "", true, true)
	vaultStdin = blockingReader{t}
	require.NoError(t, runVault("set", "--name=API_KEY", "--desc=x"))
	assert.NotContains(t, env.stderr.String(), "stdin", "in a terminal there's nothing to say")
}

func TestVaultSet_ValueTooLong(t *testing.T) {
	max := model.VaultValueMaxBytes
	env := setupVaultTest(t, strings.Repeat("a", max)+"\r\n", false, false)
	require.NoError(t, runVault("set", "--name=API_KEY"))
	assert.Len(t, env.last().Body["value"], max, "the most a value holds, its line break left out")

	for _, stdin := range []string{strings.Repeat("a", max+1), strings.Repeat("a", max+1) + "\n", strings.Repeat("a", 2*max)} {
		env = setupVaultTest(t, stdin, false, false)
		assert.ErrorIs(t, runVault("set", "--name=API_KEY"), ErrVaultFailed, "refused, not cut short")
		assert.Contains(t, env.stderr.String(), "longer than 32.0 KiB")
		assert.Empty(t, env.requests)
	}

	env = setupVaultTest(t, "", true, true)
	assert.ErrorIs(t, runVault("set", "--name=API_KEY", "--value="+strings.Repeat("a", max+1)), ErrVaultFailed)
	vaultReadHidden = func() ([]byte, error) { return []byte(strings.Repeat("a", max+1)), nil }
	assert.ErrorIs(t, runVault("set", "--name=API_KEY"), ErrVaultFailed)
	assert.Empty(t, env.requests)
}

func TestVaultSet_NameReadAsATag(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	assert.ErrorIs(t, runVault("set", "--tags", "foo,", "API_KEY", "--value=x"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "API_KEY was read as a tag")

	// The word the comma took is named, not a tag given on purpose
	env.stderr.Reset()
	assert.ErrorIs(t, runVault("set", "--tags", "PROD,", "API_KEY", "--value=x"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "API_KEY was read as a tag")
	assert.NotContains(t, env.stderr.String(), "PROD was read")

	// No word taken after a comma: no comma wording
	env.stderr.Reset()
	assert.ErrorIs(t, runVault("set", "--tags", "PROD", "--value=x"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "a name is required")
	assert.NotContains(t, env.stderr.String(), "read as a tag")
	env.stderr.Reset()
	assert.ErrorIs(t, runVault("set", "--tags", "PROD,", "--value=x", "API_KEY,"), ErrVaultFailed, "a flag after the comma ends the list")
	assert.NotContains(t, env.stderr.String(), "read as a tag")
	assert.Empty(t, env.requests)
}

// A trailing comma takes only the very next argument: a flag in between ends it
func TestVaultArgs_ListEndsAtAFlag(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("ls", "--tags", "prod,", "--format", "json", "payments"))
	assert.Equal(t, "q=payments&tags=prod", env.last().Query, "payments is the search, not a tag")
	var items []map[string]any
	require.NoError(t, json.Unmarshal(env.stdout.Bytes(), &items))

	require.NoError(t, runVault("logs", "--actions", "read,", "--details", "APNS_KEY"))
	assert.Equal(t, "actions=read&limit=20&name=APNS_KEY", env.last().Query, "APNS_KEY is the name, not an action")

	require.NoError(t, runVault("logs", "APNS_KEY", "--actions", "read,", "-n", "5", "--details"))
	assert.Equal(t, "actions=read&limit=5&name=APNS_KEY", env.last().Query, "also among the arguments")

	assert.ErrorIs(t, runVault("logs", "--actions", "read,", "--details", "APNS_KEY", "API_KEY"), ErrVaultFailed, "two names")

	require.NoError(t, runVault("ls", "--tags", "a,", "b,", "c"))
	assert.Equal(t, "tags=a%2Cb%2Cc", env.last().Query, "each comma takes the word after it")
}

func TestVaultLogs_ActionsAfterAComma(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	require.NoError(t, runVault("logs", "--actions", "reveal,", "download"))
	assert.Equal(t, "actions=reveal%2Cdownload&limit=20", env.last().Query, "`--actions reveal, download` is two actions")
	assert.Contains(t, env.stdout.String(), "More: shelltime vault logs --actions reveal,download --before 11")

	require.NoError(t, runVault("logs", "APNS_KEY", "--actions", "reveal,", "download", "-n", "20"))
	assert.Equal(t, "actions=reveal%2Cdownload&limit=20&name=APNS_KEY", env.last().Query)
}

func TestVaultLogsNextPage(t *testing.T) {
	assert.Equal(t, "shelltime vault logs --before 7", vaultLogsNextPage(model.VaultAccessQuery{Limit: 20}, false, 7))
	assert.Equal(t, "shelltime vault logs API_KEY --limit 50 --actions read --details --before 7",
		vaultLogsNextPage(model.VaultAccessQuery{Name: "API_KEY", Limit: 50, Actions: []string{"read"}}, true, 7))
}

func TestVaultTruncate(t *testing.T) {
	assert.Equal(t, "", vaultTruncate("abc", 0))
	assert.Equal(t, "", vaultTruncate("abc", -1))
	assert.Equal(t, "a…", vaultTruncate("abc", 2))
	assert.Equal(t, "a b c", vaultTruncate("a  b\nc", 5))
}

func TestVaultReadFile_AtMost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("a", model.VaultFileMaxBytes)), 0o600))
	upload, err := vaultReadFile(path, "")
	require.NoError(t, err)
	assert.Len(t, upload.Content, model.VaultFileMaxBytes)

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString("more")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	_, err = vaultReadFile(path, "")
	assert.ErrorContains(t, err, "vault files are at most 256.0 KiB")
}

// An --output whose folder isn't there is refused plainly, before the item is read
func TestVaultGet_OutputFolderMissing(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))

	for _, c := range []struct{ out, want string }{
		{filepath.Join(dir, "missing", "keys") + "/", "the folder " + filepath.Join(dir, "missing", "keys") + " doesn't exist: create it first"},
		{filepath.Join(dir, "missing", "token"), "the folder " + filepath.Join(dir, "missing") + " doesn't exist: create it first"},
		{file + "/", file + " isn't a folder"},
		{filepath.Join(file, "token"), file + " isn't a folder"},
	} {
		env.stderr.Reset()
		assert.ErrorIs(t, runVault("get", "APNS_KEY", "-o", c.out), ErrVaultFailed, c.out)
		assert.Contains(t, env.stderr.String(), c.want, c.out)
		assert.NotContains(t, env.stderr.String(), "is a directory")
	}
	env.mu.Lock()
	assert.Empty(t, env.requests, "nothing was read")
	env.mu.Unlock()

	require.NoError(t, runVault("get", "APNS_KEY", "-o", dir+"/"), "an existing folder ending in a slash")
	assert.FileExists(t, filepath.Join(dir, "AuthKey_ABC123.p8"))
}

func TestVaultGet_FormatWithOutput(t *testing.T) {
	env := setupVaultTest(t, "", true, true)
	path := filepath.Join(t.TempDir(), "token")
	for _, args := range [][]string{
		{"get", "API_KEY", "-o", path, "-f", "json"},
		{"get", "API_KEY", "--format=table", "--output", path},
		{"get", "API_KEY", "-o", "-", "-f", "json"},
	} {
		env.stderr.Reset()
		assert.ErrorIs(t, runVault(args...), ErrVaultFailed, "%v", args)
		assert.Contains(t, env.stderr.String(), "--format and --output are one or the other")
	}
	assert.NoFileExists(t, path)
	env.mu.Lock()
	assert.Empty(t, env.requests, "nothing was read")
	env.mu.Unlock()
}
