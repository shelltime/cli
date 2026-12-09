package commands

import (
	"bytes"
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
	"github.com/urfave/cli/v2"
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
		"file": map[string]any{"name": "AuthKey_ABC123.p8", "content": "-----BEGIN\n"},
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
	keystore := filepath.Join(dir, "release.jks")
	require.NoError(t, os.WriteFile(keystore, []byte{0xfe, 0xed, 0xfe, 0xed, 0x00}, 0o600))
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
	assert.ErrorIs(t, runVault("set", "--name=K", "--file", keystore), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "release.jks isn't a text file: the vault keeps text (UTF-8), like a .p8 key, a .pem or a .env, and .p12 or .pfx certificates")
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
	for _, want := range []string{"Processes:", "zsh > claude", "Folder:", "/Users/dev/app", "Repository:", "claude_code (session sess-1)", "api_token (laptop)", "terminal:", "ghostty", "shelltime vault logs APNS_KEY --before 11"} {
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
		"file": map[string]any{"name": "dist.p12", "content": "MIIKAP/+"},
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
