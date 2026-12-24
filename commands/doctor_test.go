package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/agenthook"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace/noop"
)

// setupDoctorTest isolates HOME and GROK_HOME, installs a mock ConfigService and stubs every
// doctor seam that would touch the network, the service manager or the real daemon.
func setupDoctorTest(t *testing.T) (string, *model.MockConfigService) {
	t.Helper()
	otel.SetTracerProvider(noop.NewTracerProvider())
	SKIP_LOGGER_SETTINGS = true
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GROK_HOME", filepath.Join(home, ".grok"))
	t.Setenv("SHELL", "/bin/zsh")
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(key, "")
	}

	mc := model.NewMockConfigService(t)
	origConfig := configService
	configService = mc

	origLookPath, origDial, origLatest := doctorLookPath, doctorDialTCP, doctorFetchLatestVersion
	origSearchDirs := doctorHookSearchDirs
	origResolve, origCodexStatus, origService := doctorResolveDaemonBinary, doctorCodexInstallationStatus, doctorDaemonServiceCheck
	origDaemonInstall, origCCInstall, origCodexInstall := doctorRunDaemonInstall, doctorRunCCInstall, doctorRunCodexInstall
	origCursorInstall, origAgyInstall := doctorRunCursorInstall, doctorRunAgyInstall
	origWait, origStdin, origOut, origCommit := doctorDaemonStartWait, doctorStdin, doctorOut, commitID
	t.Cleanup(func() {
		configService = origConfig
		doctorLookPath, doctorDialTCP, doctorFetchLatestVersion = origLookPath, origDial, origLatest
		doctorHookSearchDirs = origSearchDirs
		doctorResolveDaemonBinary, doctorCodexInstallationStatus, doctorDaemonServiceCheck = origResolve, origCodexStatus, origService
		doctorRunDaemonInstall, doctorRunCCInstall, doctorRunCodexInstall = origDaemonInstall, origCCInstall, origCodexInstall
		doctorRunCursorInstall, doctorRunAgyInstall = origCursorInstall, origAgyInstall
		doctorDaemonStartWait, doctorStdin, doctorOut, commitID = origWait, origStdin, origOut, origCommit
	})

	doctorLookPath = func(name string) (string, error) {
		if name == "shelltime" {
			return "/usr/local/bin/shelltime", nil
		}
		return "", exec.ErrNotFound
	}
	// Only the home folder's bin: a machine with ShellTime in /usr/local/bin (a cloud session)
	// would otherwise find tools the tests say are missing.
	doctorHookSearchDirs = func(home string) []string {
		return []string{filepath.Join(home, ".shelltime", "bin")}
	}
	doctorDialTCP = func(string, string, time.Duration) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}
	doctorFetchLatestVersion = func(context.Context) (string, error) {
		return "", errors.New("no network in tests")
	}
	doctorResolveDaemonBinary = func() (string, error) { return "/usr/local/bin/shelltime-daemon", nil }
	doctorCodexInstallationStatus = func() (bool, error) { return true, nil }
	doctorDaemonServiceCheck = func() error { return nil }
	doctorRunDaemonInstall = func(context.Context, *cli.Command) error { return errors.New("daemon install is stubbed in tests") }
	doctorDaemonStartWait = 0
	doctorStdin = strings.NewReader("")
	doctorOut = io.Discard
	commitID = "v0.1.91"
	return home, mc
}

// shortSocketPath returns a unix socket path short enough for every OS (t.TempDir can exceed it).
func shortSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "stdoc")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "d.sock")
}

func doctorTestConfig(t *testing.T) model.ShellTimeConfig {
	t.Helper()
	return model.ShellTimeConfig{
		Token:       "st_v1_abcdef1234567890",
		APIEndpoint: "https://api.example.test",
		WebEndpoint: "https://web.example.test",
		DataMasking: new(true),
		SocketPath:  shortSocketPath(t),
		LogCleanup:  &model.LogCleanup{ThresholdMB: 100},
	}
}

func newTestDoctorEnv(cfg model.ShellTimeConfig) *doctorEnv {
	return &doctorEnv{
		ctx:        context.Background(),
		baseDir:    filepath.Join(os.Getenv("HOME"), model.COMMAND_BASE_STORAGE_FOLDER),
		cfg:        cfg,
		shell:      os.Getenv("SHELL"),
		socketPath: cfg.SocketPath,
	}
}

// writeDoctorConfigFile creates ~/.shelltime/config.yaml so the config-file checks pass; the
// mocked ConfigService supplies the parsed values.
func writeDoctorConfigFile(t *testing.T, home string) string {
	t.Helper()
	base := filepath.Join(home, model.COMMAND_BASE_STORAGE_FOLDER)
	require.NoError(t, os.MkdirAll(base, 0755))
	path := filepath.Join(base, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("token: x\n"), 0644))
	return path
}

func findDoctorResult(t *testing.T, results []doctorResult, id string) doctorResult {
	t.Helper()
	for _, r := range results {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no %q result in %+v", id, results)
	return doctorResult{}
}

func hasDoctorResult(results []doctorResult, id string) bool {
	for _, r := range results {
		if r.ID == id {
			return true
		}
	}
	return false
}

func doctorTestApp() *cli.Command {
	return &cli.Command{Name: "t", Commands: []*cli.Command{DoctorCommand}}
}

// --- System -------------------------------------------------------------------

func TestDoctorCheckSystem(t *testing.T) {
	setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))

	results := doctorCheckSystem(env)
	assert.Equal(t, doctorInfo, findDoctorResult(t, results, "system.platform").Status)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "system.path").Status)
	assert.Equal(t, doctorSkip, findDoctorResult(t, results, "system.update").Status, "fetch error is a skip")

	doctorFetchLatestVersion = func(context.Context) (string, error) { return "v0.1.91", nil }
	assert.Equal(t, doctorOK, findDoctorResult(t, doctorCheckSystem(env), "system.update").Status)

	doctorFetchLatestVersion = func(context.Context) (string, error) { return "v0.2.0", nil }
	update := findDoctorResult(t, doctorCheckSystem(env), "system.update")
	assert.Equal(t, doctorWarn, update.Status)
	assert.Contains(t, update.Message, "v0.2.0")
	assert.Regexp(t, "shelltime update|brew upgrade", update.Fix)

	doctorFetchLatestVersion = func(context.Context) (string, error) { return "v0.1.0", nil }
	update = findDoctorResult(t, doctorCheckSystem(env), "system.update")
	assert.Equal(t, doctorOK, update.Status, "a build newer than the latest release needs no update")
	assert.Contains(t, update.Message, "ahead")

	env.offline = true
	assert.Contains(t, findDoctorResult(t, doctorCheckSystem(env), "system.update").Message, "--offline")

	env.offline = false
	commitID = "dev"
	assert.Contains(t, findDoctorResult(t, doctorCheckSystem(env), "system.update").Message, "Development build")

	doctorLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	assert.Equal(t, doctorWarn, findDoctorResult(t, doctorCheckSystem(env), "system.path").Status)
}

// --- Storage ------------------------------------------------------------------

func TestDoctorCheckStorage(t *testing.T) {
	setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))

	dir := findDoctorResult(t, doctorCheckStorage(env), "storage.dir")
	assert.Equal(t, doctorFail, dir.Status)
	assert.Contains(t, dir.Fix, "shelltime init")

	require.NoError(t, os.WriteFile(env.baseDir, []byte("x"), 0644))
	dir = findDoctorResult(t, doctorCheckStorage(env), "storage.dir")
	assert.Equal(t, doctorFail, dir.Status)
	assert.Contains(t, dir.Message, "is a file")

	require.NoError(t, os.Remove(env.baseDir))
	require.NoError(t, os.MkdirAll(env.baseDir, 0755))
	results := doctorCheckStorage(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "storage.dir").Status)
	assert.False(t, hasDoctorResult(results, "storage.log"), "no log file, no log result")

	// A log over the configured threshold is flagged and the auto-fix clears it.
	env.cfg.LogCleanup = &model.LogCleanup{ThresholdMB: 1}
	logPath := filepath.Join(env.baseDir, "log.log")
	require.NoError(t, os.WriteFile(logPath, make([]byte, 2*1024*1024), 0644))
	logResult := findDoctorResult(t, doctorCheckStorage(env), "storage.log")
	assert.Equal(t, doctorWarn, logResult.Status)
	require.NotNil(t, logResult.AutoFix)
	require.NoError(t, logResult.AutoFix.Run(context.Background(), nil))
	assert.NoFileExists(t, logPath)

	require.NoError(t, os.WriteFile(logPath, []byte("small\n"), 0644))
	assert.Equal(t, doctorOK, findDoctorResult(t, doctorCheckStorage(env), "storage.log").Status)
}

// --- Configuration ------------------------------------------------------------

func TestDoctorCheckConfig_NoConfigFile(t *testing.T) {
	setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))
	require.NoError(t, os.MkdirAll(env.baseDir, 0755))

	results := doctorCheckConfig(env)
	require.Len(t, results, 1)
	assert.Equal(t, "config.file", results[0].ID)
	assert.Equal(t, doctorFail, results[0].Status)
}

func TestDoctorCheckConfig_Problems(t *testing.T) {
	home, _ := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	env := newTestDoctorEnv(doctorTestConfig(t))
	require.NoError(t, os.WriteFile(filepath.Join(env.baseDir, "config.toml"), []byte("Token = 'x'\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(env.baseDir, "config.local.yaml"), []byte("token: [unclosed\n"), 0644))

	env.cfg.APIEndpoint = ""
	env.cfg.Exclude = []string{"(unclosed", "^ls"}
	env.cfg.Proxy = &model.ProxyConfig{URL: "ftp://proxy:21"}
	env.cfg.EnableMetrics = new(true)

	results := doctorCheckConfig(env)
	assert.Contains(t, findDoctorResult(t, results, "config.file").Message, "config.yaml")
	shadowed := findDoctorResult(t, results, "config.shadowed")
	assert.Equal(t, doctorWarn, shadowed.Status)
	assert.Contains(t, shadowed.Message, "config.toml")
	assert.Equal(t, doctorWarn, findDoctorResult(t, results, "config.local").Status)
	assert.Equal(t, doctorFail, findDoctorResult(t, results, "config.api_endpoint").Status)
	exclude := findDoctorResult(t, results, "config.exclude")
	assert.Equal(t, doctorWarn, exclude.Status)
	assert.Contains(t, exclude.Message, "(unclosed")
	assert.NotContains(t, exclude.Message, "^ls")
	assert.Equal(t, doctorFail, findDoctorResult(t, results, "config.proxy").Status)
	assert.Equal(t, doctorWarn, findDoctorResult(t, results, "config.metrics").Status)

	env.cfg.APIEndpoint = "api.shelltime.xyz"
	assert.Equal(t, doctorFail, findDoctorResult(t, doctorCheckConfig(env), "config.api_endpoint").Status, "missing scheme")
}

func TestDoctorCheckConfig_Healthy(t *testing.T) {
	home, _ := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	env := newTestDoctorEnv(doctorTestConfig(t))
	env.cfg.Exclude = []string{"^secret"}
	env.cfg.Proxy = &model.ProxyConfig{URL: "http://user:hunter2@proxy:8080"}

	results := doctorCheckConfig(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "config.api_endpoint").Status)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "config.exclude").Status)
	proxy := findDoctorResult(t, results, "config.proxy")
	assert.Equal(t, doctorInfo, proxy.Status)
	assert.NotContains(t, proxy.Message, "hunter2")
	for _, id := range []string{"config.shadowed", "config.local", "config.parse", "config.metrics"} {
		assert.False(t, hasDoctorResult(results, id), id)
	}

	env.cfg.Proxy = nil
	t.Setenv("HTTPS_PROXY", "http://envproxy:3128")
	assert.Contains(t, findDoctorResult(t, doctorCheckConfig(env), "config.proxy").Message, "envproxy")
}

func TestDoctorChecks_ConfigParseError(t *testing.T) {
	home, _ := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	env := newTestDoctorEnv(model.ShellTimeConfig{})
	env.cfgErr = errors.New("failed to parse config file: boom")

	parse := findDoctorResult(t, doctorCheckConfig(env), "config.parse")
	assert.Equal(t, doctorFail, parse.Status)
	assert.Contains(t, parse.Message, "boom")
	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckAccount(env), "auth.token").Status)
	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckPrivacy(env), "privacy.masking").Status)
}

// --- Account ------------------------------------------------------------------

func TestDoctorCheckAccount(t *testing.T) {
	setupDoctorTest(t)

	env := newTestDoctorEnv(doctorTestConfig(t))
	env.cfg.Token = ""
	assert.Equal(t, doctorFail, findDoctorResult(t, doctorCheckAccount(env), "auth.token").Status)

	env = newTestDoctorEnv(doctorTestConfig(t))
	env.offline = true
	results := doctorCheckAccount(env)
	token := findDoctorResult(t, results, "auth.token")
	assert.Equal(t, doctorOK, token.Status)
	assert.NotContains(t, token.Message, env.cfg.Token, "token is masked")
	assert.Equal(t, doctorSkip, findDoctorResult(t, results, "auth.server").Status)

	var status int
	var body, authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/token" { // TestDoctorCheckTokenPermissions
			w.WriteHeader(http.StatusNotFound)
			return
		}
		authHeader = r.Header.Get("Authorization")
		assert.Equal(t, "/api/v2/graphql", r.URL.Path)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	env = newTestDoctorEnv(doctorTestConfig(t))
	env.cfg.APIEndpoint = srv.URL
	status, body = http.StatusOK, `{"data":{"fetchUser":{"id":1,"login":"annatar"}}}`
	server := findDoctorResult(t, doctorCheckAccount(env), "auth.server")
	assert.Equal(t, doctorOK, server.Status)
	assert.Contains(t, server.Message, "@annatar")
	assert.Equal(t, "annatar", env.login)
	assert.Equal(t, "CLI "+env.cfg.Token, authHeader)

	status, body = http.StatusUnauthorized, `{"code":401,"error":"token expired"}`
	server = findDoctorResult(t, doctorCheckAccount(env), "auth.server")
	assert.Equal(t, doctorFail, server.Status)
	assert.Contains(t, server.Fix, "shelltime auth")

	status, body = http.StatusOK, `{"data":{"fetchUser":{"id":0,"login":""}}}`
	assert.Equal(t, doctorFail, findDoctorResult(t, doctorCheckAccount(env), "auth.server").Status)

	srv.Close()
	assert.Equal(t, doctorWarn, findDoctorResult(t, doctorCheckAccount(env), "auth.server").Status, "unreachable server")
}

func TestDoctorCheckTokenPermissions(t *testing.T) {
	setupDoctorTest(t)

	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/token" {
			_, _ = w.Write([]byte(`{"data":{"fetchUser":{"id":1,"login":"annatar"}}}`))
			return
		}
		if body == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	env := newTestDoctorEnv(doctorTestConfig(t))
	env.cfg.APIEndpoint = srv.URL
	env.cfg.WebEndpoint = "https://shelltime.xyz"
	permissions := func() doctorResult {
		t.Helper()
		return findDoctorResult(t, doctorCheckAccount(env), "auth.permissions")
	}
	cliScopes, err := json.Marshal(model.CLITokenScopes)
	require.NoError(t, err)

	body = `{"id":7,"scopes":[],"fullAccess":true}`
	result := permissions()
	assert.Equal(t, doctorInfo, result.Status)
	assert.Contains(t, result.Fix, "https://shelltime.xyz/users/annatar/settings/open-token")

	body = `{"id":7,"scopes":` + string(cliScopes) + `}`
	assert.Equal(t, doctorOK, permissions().Status)

	body = `{"id":7,"scopes":["commands:write","agents:write"]}`
	result = permissions()
	assert.Equal(t, doctorInfo, result.Status, "reading is a choice")
	assert.Contains(t, result.Message, "vault:read")
	assert.NotContains(t, result.Message, "agents:write")

	body = `{"id":7,"scopes":["agents:write"]}`
	assert.Equal(t, doctorWarn, permissions().Status, "commands are dropped")
	t.Setenv("CLAUDE_CODE_REMOTE", "true")
	assert.Equal(t, doctorInfo, permissions().Status, "an AI cloud environment sends no commands")

	body = `{"id":7,"scopes":["commands:write"]}`
	assert.Equal(t, doctorWarn, permissions().Status, "agent usage is dropped")

	// A server from before permissions says nothing
	body = ""
	for _, result := range doctorCheckAccount(env) {
		assert.NotEqual(t, "auth.permissions", result.ID)
	}
}

// In a Claude Code cloud environment the token is a network secret: doctor says so, checks it
// through the request the agent proxy completes, and points a rejection at the secret.
func TestDoctorCheckAccount_ProxyInjectedToken(t *testing.T) {
	setupDoctorTest(t)

	var status int
	var body string
	authHeaders := []string{"unset"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeaders = r.Header.Values("Authorization")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	env := newTestDoctorEnv(doctorTestConfig(t))
	env.cfg.Token = model.ProxyInjectedToken
	env.cfg.APIEndpoint = srv.URL

	status, body = http.StatusOK, `{"data":{"fetchUser":{"id":1,"login":"annatar"}}}`
	results := doctorCheckAccount(env)
	token := findDoctorResult(t, results, "auth.token")
	assert.Equal(t, doctorOK, token.Status)
	assert.Contains(t, token.Message, "network secret")
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "auth.server").Status)
	assert.Empty(t, authHeaders, "the agent proxy adds the header")

	status, body = http.StatusUnauthorized, `{"code":401,"error":"unauthorized"}`
	server := findDoctorResult(t, doctorCheckAccount(env), "auth.server")
	assert.Equal(t, doctorFail, server.Status)
	assert.Contains(t, server.Fix, "network secret")
	assert.NotContains(t, server.Fix, "shelltime auth")

	// No secret: the request arrives without a token and the user isn't found
	status, body = http.StatusNotFound, `{"errors":[{"message":"[404]: ent: user not found"}],"data":null}`
	server = findDoctorResult(t, doctorCheckAccount(env), "auth.server")
	assert.Equal(t, doctorFail, server.Status)
	assert.Contains(t, server.Message, "No token reached the server")
	assert.Contains(t, server.Fix, "network secret")
}

// --- Privacy ------------------------------------------------------------------

func TestDoctorCheckPrivacy(t *testing.T) {
	setupDoctorTest(t)

	env := newTestDoctorEnv(doctorTestConfig(t))
	env.cfg.DataMasking = new(false)
	results := doctorCheckPrivacy(env)
	assert.Equal(t, doctorWarn, findDoctorResult(t, results, "privacy.masking").Status)
	assert.Equal(t, doctorInfo, findDoctorResult(t, results, "privacy.encryption").Status)

	// Encryption without a daemon uploads plaintext.
	env = newTestDoctorEnv(doctorTestConfig(t))
	env.cfg.Encrypted = new(true)
	env.offline = true
	results = doctorCheckPrivacy(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "privacy.masking").Status)
	encryption := findDoctorResult(t, results, "privacy.encryption")
	assert.Equal(t, doctorWarn, encryption.Status)
	require.NotNil(t, encryption.AutoFix)
	assert.Equal(t, "daemon.install", encryption.AutoFix.Key)
	assert.Equal(t, doctorSkip, findDoctorResult(t, results, "privacy.encryption_key").Status)

	status, publicKey := http.StatusOK, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/opentoken/publickey", r.URL.Path)
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 1, "publicKey": publicKey}})
	}))
	defer srv.Close()

	env.offline = false
	env.cfg.APIEndpoint = srv.URL
	env.daemonStatus = &daemon.StatusResponse{Version: "v0.1.91"}
	env.login = "annatar"
	results = doctorCheckPrivacy(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "privacy.encryption").Status)
	key := findDoctorResult(t, results, "privacy.encryption_key")
	assert.Equal(t, doctorWarn, key.Status, "legacy token without a key")
	assert.Contains(t, key.Fix, "https://web.example.test/users/annatar/settings/open-token")

	publicKey = "-----BEGIN PUBLIC KEY-----"
	assert.Equal(t, doctorOK, findDoctorResult(t, doctorCheckPrivacy(env), "privacy.encryption_key").Status)

	status = http.StatusInternalServerError
	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckPrivacy(env), "privacy.encryption_key").Status)
}

// --- Daemon -------------------------------------------------------------------

func TestDoctorCheckDaemon_NotRunning(t *testing.T) {
	setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))

	results := doctorCheckDaemon(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "daemon.binary").Status)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "daemon.service").Status)
	socket := findDoctorResult(t, results, "daemon.socket")
	assert.Equal(t, doctorWarn, socket.Status)
	require.NotNil(t, socket.AutoFix)
	assert.Equal(t, "daemon.install", socket.AutoFix.Key)

	doctorResolveDaemonBinary = func() (string, error) { return "", errors.New("not found") }
	doctorDaemonServiceCheck = func() error { return errors.New("inactive") }
	results = doctorCheckDaemon(env)
	assert.Equal(t, doctorWarn, findDoctorResult(t, results, "daemon.binary").Status)
	assert.Equal(t, doctorWarn, findDoctorResult(t, results, "daemon.service").Status)

	doctorDaemonServiceCheck = func() error { return errDoctorServiceUnsupported }
	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckDaemon(env), "daemon.service").Status)
}

func TestDoctorCheckDaemon_VersionMismatch(t *testing.T) {
	_, mc := setupDoctorTest(t)
	cfg := doctorTestConfig(t)
	mc.On("ReadConfigFile", mock.Anything).Return(cfg, nil)

	ln := startFakeStatusDaemon(t, cfg.SocketPath, daemon.StatusResponse{Version: "v0.1.80", Uptime: "1h"})
	defer ln.Close()
	env := newDoctorEnv(context.Background(), doctorOptions{})
	require.NotNil(t, env.daemonStatus, "doctor probes the daemon socket from the config")

	results := doctorCheckDaemon(env)
	socket := findDoctorResult(t, results, "daemon.socket")
	assert.Equal(t, doctorOK, socket.Status)
	assert.Contains(t, socket.Message, "v0.1.80")
	version := findDoctorResult(t, results, "daemon.version")
	assert.Equal(t, doctorWarn, version.Status)
	assert.Contains(t, version.Fix, "daemon reinstall")

	env.daemonStatus = &daemon.StatusResponse{Version: "0.1.91"}
	assert.False(t, hasDoctorResult(doctorCheckDaemon(env), "daemon.version"), "v-prefix is normalized")
}

// --- Shell hooks --------------------------------------------------------------

func TestDoctorCheckHooks_ShellDetection(t *testing.T) {
	setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))

	env.shell = ""
	assert.Equal(t, doctorWarn, findDoctorResult(t, doctorCheckHooks(env), "hooks.shell").Status)

	env.shell = "/bin/tcsh"
	shell := findDoctorResult(t, doctorCheckHooks(env), "hooks.shell")
	assert.Equal(t, doctorWarn, shell.Status)
	assert.Contains(t, shell.Message, "isn't supported")
}

func TestDoctorCheckHooks_ZshMissingThenFixed(t *testing.T) {
	home, _ := setupDoctorTest(t)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0644))
	env := newTestDoctorEnv(doctorTestConfig(t))

	results := doctorCheckHooks(env)
	installed := findDoctorResult(t, results, "hooks.installed")
	assert.Equal(t, doctorFail, installed.Status)
	require.NotNil(t, installed.AutoFix)
	assert.Equal(t, "hooks.zsh", installed.AutoFix.Key)
	assert.Equal(t, doctorFail, findDoctorResult(t, results, "hooks.script").Status)

	require.NoError(t, installed.AutoFix.Run(context.Background(), nil))
	results = doctorCheckHooks(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "hooks.installed").Status)
	assert.False(t, hasDoctorResult(results, "hooks.script"))
}

func TestDoctorCheckHooks_BashNeedsPreexec(t *testing.T) {
	home, _ := setupDoctorTest(t)
	t.Setenv("SHELL", "/bin/bash")
	hooksDir := filepath.Join(home, model.COMMAND_BASE_STORAGE_FOLDER, "hooks")
	require.NoError(t, os.MkdirAll(hooksDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(hooksDir, "bash.bash"), []byte("# hook\n"), 0644))
	bashrc := "# Added by shelltime CLI\n" +
		"export PATH=\"$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER + "/bin:$PATH\"\n" +
		"source " + filepath.Join(hooksDir, "bash.bash") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(home, ".bashrc"), []byte(bashrc), 0644))
	env := newTestDoctorEnv(doctorTestConfig(t))

	results := doctorCheckHooks(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "hooks.installed").Status)
	assert.Equal(t, doctorFail, findDoctorResult(t, results, "hooks.bash_preexec").Status)

	require.NoError(t, os.WriteFile(filepath.Join(hooksDir, "bash-preexec.sh"), []byte("# preexec\n"), 0644))
	assert.False(t, hasDoctorResult(doctorCheckHooks(env), "hooks.bash_preexec"))
}

// --- Claude Code --------------------------------------------------------------

func TestDoctorCheckClaude(t *testing.T) {
	home, _ := setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))
	settingsPath := filepath.Join(home, ".claude", "settings.json")

	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckClaude(env), "claude.detected").Status)

	require.NoError(t, os.MkdirAll(filepath.Dir(settingsPath), 0755))
	results := doctorCheckClaude(env)
	otelResult := findDoctorResult(t, results, "claude.otel")
	assert.Equal(t, doctorFail, otelResult.Status)
	require.NotNil(t, otelResult.AutoFix)
	assert.Equal(t, "claude.install", otelResult.AutoFix.Key)
	statusLine := findDoctorResult(t, results, "claude.statusline")
	assert.Equal(t, doctorInfo, statusLine.Status)
	assert.Contains(t, statusLine.Fix, doctorStatusLineCommand)
	assert.False(t, env.claudeOtel)

	require.NoError(t, os.WriteFile(settingsPath, []byte(`{"env": `), 0644))
	otelResult = findDoctorResult(t, doctorCheckClaude(env), "claude.otel")
	assert.Equal(t, doctorFail, otelResult.Status)
	assert.Nil(t, otelResult.AutoFix, "cc install can't fix invalid JSON")

	settings := `{"env": {"CLAUDE_CODE_ENABLE_TELEMETRY": "1", "OTEL_EXPORTER_OTLP_ENDPOINT": "` + model.AICodeOtelEndpoint + `"},
		"statusLine": {"type": "command", "command": "shelltime cc statusline"}}`
	require.NoError(t, os.WriteFile(settingsPath, []byte(settings), 0644))
	results = doctorCheckClaude(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "claude.otel").Status)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "claude.statusline").Status)
	assert.True(t, env.claudeOtel)
	assert.False(t, hasDoctorResult(results, "claude.legacy_env"))

	// Settings from an older `cc install` lack the newer keys: warn and offer to re-run install.
	outdated := findDoctorResult(t, results, "claude.otel_keys")
	assert.Equal(t, doctorWarn, outdated.Status)
	assert.Contains(t, outdated.Message, "OTEL_LOG_TOOL_DETAILS")
	assert.Contains(t, outdated.Fix, "shelltime cc install")
	require.NotNil(t, outdated.AutoFix)
	assert.Equal(t, "claude.install", outdated.AutoFix.Key)

	require.NoError(t, model.NewClaudeSettingsAICodeOtelEnvService().Install())
	results = doctorCheckClaude(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "claude.otel").Status)
	assert.False(t, hasDoctorResult(results, "claude.otel_keys"), "a current install has every key")

	// An OTEL block written to ~/.zshrc by older versions is flagged for migration.
	require.NoError(t, os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0644))
	require.NoError(t, model.NewZshAICodeOtelEnvService().Install())
	legacy := findDoctorResult(t, doctorCheckClaude(env), "claude.legacy_env")
	assert.Equal(t, doctorWarn, legacy.Status)
	require.NotNil(t, legacy.AutoFix)
	assert.Equal(t, "claude.install", legacy.AutoFix.Key)

	require.NoError(t, os.WriteFile(settingsPath, []byte(`{"statusLine": {"command": "~/bin/my-statusline"}}`), 0644))
	statusLine = findDoctorResult(t, doctorCheckClaude(env), "claude.statusline")
	assert.Equal(t, doctorInfo, statusLine.Status)
	assert.Contains(t, statusLine.Message, "my-statusline")
}

// --- Codex --------------------------------------------------------------------

func TestDoctorCheckCodex(t *testing.T) {
	home, _ := setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))
	configPath := filepath.Join(home, ".codex", "config.toml")

	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckCodex(env), "codex.detected").Status)

	require.NoError(t, os.MkdirAll(filepath.Dir(configPath), 0755))
	otelResult := findDoctorResult(t, doctorCheckCodex(env), "codex.otel")
	assert.Equal(t, doctorFail, otelResult.Status)
	require.NotNil(t, otelResult.AutoFix)
	assert.Equal(t, "codex.install", otelResult.AutoFix.Key)

	require.NoError(t, os.WriteFile(configPath, []byte("[otel.exporter.otlp-grpc]\nendpoint = \"http://localhost:4317\"\n"), 0644))
	otelResult = findDoctorResult(t, doctorCheckCodex(env), "codex.otel")
	assert.Equal(t, doctorFail, otelResult.Status)
	assert.Contains(t, otelResult.Message, "4317")
	assert.NotNil(t, otelResult.AutoFix)

	require.NoError(t, os.WriteFile(configPath, []byte("[otel\n"), 0644))
	otelResult = findDoctorResult(t, doctorCheckCodex(env), "codex.otel")
	assert.Equal(t, doctorFail, otelResult.Status)
	assert.Nil(t, otelResult.AutoFix, "codex install can't fix invalid TOML")

	// A config from an older `codex install` reports usage but lacks log_agent_responses.
	older := "[otel]\nlog_user_prompt = true\n\n[otel.exporter.otlp-grpc]\nendpoint = \"" + model.AICodeOtelEndpoint + "\"\n"
	require.NoError(t, os.WriteFile(configPath, []byte(older), 0644))
	results := doctorCheckCodex(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "codex.otel").Status)
	outdated := findDoctorResult(t, results, "codex.otel_keys")
	assert.Equal(t, doctorWarn, outdated.Status)
	assert.Contains(t, outdated.Message, "otel.log_agent_responses")
	assert.Contains(t, outdated.Message, "otel.log_guardian_assessments")
	assert.Contains(t, outdated.Message, "session details aren't reported")
	require.NotNil(t, outdated.AutoFix)
	assert.Equal(t, "codex.install", outdated.AutoFix.Key)

	// Missing only log_sse_deltas loses nothing: Codex just keeps sending per-chunk events.
	onlyDeltas := "[otel]\nlog_user_prompt = true\nlog_agent_responses = true\nlog_guardian_assessments = true\n\n" +
		"[otel.exporter.otlp-grpc]\nendpoint = \"" + model.AICodeOtelEndpoint + "\"\n"
	require.NoError(t, os.WriteFile(configPath, []byte(onlyDeltas), 0644))
	outdated = findDoctorResult(t, doctorCheckCodex(env), "codex.otel_keys")
	assert.Equal(t, doctorWarn, outdated.Status)
	assert.Contains(t, outdated.Message, "otel.log_sse_deltas")
	assert.Contains(t, outdated.Message, "every streamed chunk")
	assert.NotContains(t, outdated.Message, "session details")

	require.NoError(t, os.Remove(configPath))
	env.codexOtel = false
	require.NoError(t, model.NewCodexOtelConfigService().Install())
	results = doctorCheckCodex(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "codex.otel").Status)
	assert.True(t, env.codexOtel)
	assert.False(t, hasDoctorResult(results, "codex.auth"))
	assert.False(t, hasDoctorResult(results, "codex.otel_keys"))

	doctorCodexInstallationStatus = daemon.CodexInstallationStatus
	assert.Equal(t, doctorInfo, findDoctorResult(t, doctorCheckCodex(env), "codex.auth").Status, "no auth.json")
}

func TestDoctorCheckGrokOtel(t *testing.T) {
	home, _ := setupDoctorTest(t)
	grokHome := filepath.Join(home, ".grok")
	require.NoError(t, os.MkdirAll(grokHome, 0755))
	t.Setenv("GROK_HOME", grokHome)
	env := newTestDoctorEnv(doctorTestConfig(t))
	cfgPath := filepath.Join(grokHome, "config.toml")

	missing := findDoctorResult(t, doctorCheckGrokOtel(env), "grok.otel")
	assert.Equal(t, doctorFail, missing.Status)
	assert.Contains(t, missing.Message, "isn't set up")
	require.NotNil(t, missing.AutoFix)

	require.NoError(t, os.WriteFile(cfgPath, []byte("[[[not toml"), 0644))
	bad := findDoctorResult(t, doctorCheckGrokOtel(env), "grok.otel")
	assert.Equal(t, doctorFail, bad.Status)
	assert.Contains(t, bad.Message, "can't be read")

	require.NoError(t, os.WriteFile(cfgPath, []byte("[telemetry]\notel_enabled = true\notel_endpoint = \"http://collector.example:4318\"\notel_protocol = \"http/protobuf\"\n"), 0644))
	wrong := findDoctorResult(t, doctorCheckGrokOtel(env), "grok.otel")
	assert.Equal(t, doctorFail, wrong.Status)
	assert.Contains(t, wrong.Message, "instead of shelltime")

	require.NoError(t, os.WriteFile(cfgPath, []byte("[telemetry]\notel_enabled = true\notel_endpoint = \""+model.AICodeOtelHTTPEndpoint+"\"\notel_protocol = \"grpc\"\n"), 0644))
	proto := findDoctorResult(t, doctorCheckGrokOtel(env), "grok.otel")
	assert.Equal(t, doctorFail, proto.Status)
	assert.Contains(t, proto.Message, "http/protobuf")

	out := captureColor(t)
	require.NoError(t, missing.AutoFix.Run(context.Background(), nil))
	assert.Contains(t, stripANSI(out.String()), grokRestartStep)
	assert.Contains(t, out.String(), privacyDocsURL)
	okEnv := newTestDoctorEnv(doctorTestConfig(t))
	ok := doctorCheckGrokOtel(okEnv)
	assert.Equal(t, doctorOK, findDoctorResult(t, ok, "grok.otel").Status)
	assert.True(t, okEnv.grokOtel)
	assert.False(t, hasDoctorResult(ok, "grok.otel_keys"))

	require.NoError(t, os.WriteFile(cfgPath, []byte("[telemetry]\notel_enabled = true\notel_endpoint = \""+model.AICodeOtelHTTPEndpoint+"\"\notel_protocol = \"http/protobuf\"\n"), 0644))
	staleEnv := newTestDoctorEnv(doctorTestConfig(t))
	stale := doctorCheckGrokOtel(staleEnv)
	assert.Equal(t, doctorOK, findDoctorResult(t, stale, "grok.otel").Status)
	keys := findDoctorResult(t, stale, "grok.otel_keys")
	assert.Equal(t, doctorWarn, keys.Status)
	assert.Contains(t, keys.Message, "out of date")

	require.NoError(t, os.WriteFile(cfgPath, []byte("[telemetry]\notel_enabled = false\notel_endpoint = \""+model.AICodeOtelHTTPEndpoint+"\"\notel_protocol = \"http/protobuf\"\n"), 0644))
	disabled := findDoctorResult(t, doctorCheckGrokOtel(newTestDoctorEnv(doctorTestConfig(t))), "grok.otel")
	assert.Equal(t, doctorFail, disabled.Status)
	assert.Contains(t, disabled.Message, "otel_enabled is off")

	enabled := true
	recv := doctorTestConfig(t)
	recv.AICodeOtel = &model.AICodeOtel{Enabled: &enabled, HTTPPort: 9999}
	recvEnv := newTestDoctorEnv(recv)
	recvEnv.grokOtel = true
	recvEnv.daemonStatus = &daemon.StatusResponse{}
	port := findDoctorResult(t, doctorCheckOtelReceiver(recvEnv), "otel.http_port")
	assert.Equal(t, doctorFail, port.Status)

	recv.AICodeOtel.HTTPPort = model.DefaultAICodeOtelHTTPPort
	recvEnv = newTestDoctorEnv(recv)
	recvEnv.grokOtel = true
	skip := findDoctorResult(t, doctorCheckOtelReceiver(recvEnv), "otel.http_listening")
	assert.Equal(t, doctorSkip, skip.Status)

	recv.AICodeOtel.HTTPPort = 0
	recvEnv = newTestDoctorEnv(recv)
	recvEnv.grokOtel = true
	recvEnv.daemonStatus = &daemon.StatusResponse{}
	doctorDialTCP = func(network, address string, timeout time.Duration) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}
	down := findDoctorResult(t, doctorCheckOtelReceiver(recvEnv), "otel.http_listening")
	assert.Equal(t, doctorFail, down.Status)
	assert.Contains(t, down.Message, "HTTP port")

	client, server := net.Pipe()
	t.Cleanup(func() { _ = server.Close() })
	doctorDialTCP = func(network, address string, timeout time.Duration) (net.Conn, error) {
		return client, nil
	}
	listening := findDoctorResult(t, doctorCheckOtelReceiver(recvEnv), "otel.http_listening")
	assert.Equal(t, doctorOK, listening.Status)
	assert.Contains(t, listening.Message, "54028")
}

// --- Cursor and Antigravity ---------------------------------------------------

// chdirToTestRepo runs the test in a new repository and returns its root.
func chdirToTestRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0755))
	t.Chdir(repo)
	return repo
}

func TestDoctorCheckCursor(t *testing.T) {
	home, _ := setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))
	repo := chdirToTestRepo(t)
	hooksPath := filepath.Join(repo, ".cursor", "hooks.json")

	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckCursor(env), "cursor.detected").Status)

	require.NoError(t, os.MkdirAll(filepath.Join(home, ".cursor"), 0755))
	hooks := findDoctorResult(t, doctorCheckCursor(env), "cursor.hooks")
	assert.Equal(t, doctorWarn, hooks.Status, "not installed in this project")
	assert.Contains(t, hooks.Fix, "shelltime grok install")
	assert.Contains(t, hooks.Fix, "commit "+hooksPath)
	require.NotNil(t, hooks.AutoFix)
	assert.Equal(t, "cursor.install", hooks.AutoFix.Key)

	require.NoError(t, os.MkdirAll(filepath.Dir(hooksPath), 0755))
	require.NoError(t, os.WriteFile(hooksPath, []byte("{\n// mine\n}"), 0644))
	hooks = findDoctorResult(t, doctorCheckCursor(env), "cursor.hooks")
	assert.Equal(t, doctorFail, hooks.Status)
	assert.Nil(t, hooks.AutoFix, "install can't fix invalid JSON")
	assert.Contains(t, hooks.Fix, "Fix the JSON")

	// Installed; the hooks find shelltime on PATH but no daemon
	require.NoError(t, os.Remove(hooksPath))
	require.NoError(t, model.NewCursorProjectHooksService(repo).Install())
	results := doctorCheckCursor(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "cursor.hooks").Status)
	assert.False(t, hasDoctorResult(results, "cursor.hook_events"))
	tools := findDoctorResult(t, results, "cursor.hook_tools")
	assert.Equal(t, doctorWarn, tools.Status)
	assert.Contains(t, tools.Message, "shelltime-daemon")
	assert.Contains(t, tools.Message, "skip every event")

	// Both missing: one result naming both
	doctorLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	var toolResults []doctorResult
	for _, r := range doctorCheckCursor(env) {
		if r.ID == "cursor.hook_tools" {
			toolResults = append(toolResults, r)
		}
	}
	require.Len(t, toolResults, 1)
	assert.Contains(t, toolResults[0].Message, "shelltime and shelltime-daemon")
	doctorLookPath = func(name string) (string, error) {
		if name == "shelltime" {
			return "/usr/local/bin/shelltime", nil
		}
		return "", exec.ErrNotFound
	}

	// The daemon where the install script puts it
	daemonBin := filepath.Join(home, ".shelltime", "bin", "shelltime-daemon")
	require.NoError(t, os.MkdirAll(filepath.Dir(daemonBin), 0755))
	require.NoError(t, os.WriteFile(daemonBin, []byte("#!/bin/sh\n"), 0755))
	results = doctorCheckCursor(env)
	assert.False(t, hasDoctorResult(results, "cursor.hook_tools"))
	assert.False(t, hasDoctorResult(results, "cursor.global_hooks"))
	assert.Len(t, results, 1)

	// An older install of this project's hooks, without some events
	require.NoError(t, os.WriteFile(hooksPath, []byte(`{"version":1,"hooks":{"stop":[{"command":"/gone/shelltime hook-ingest --agent cursor --event stop --project"}]}}`), 0644))
	events := findDoctorResult(t, doctorCheckCursor(env), "cursor.hook_events")
	assert.Equal(t, doctorWarn, events.Status)
	assert.Contains(t, events.Message, "beforeSubmitPrompt")
	require.NoError(t, model.NewCursorProjectHooksService(repo).Install())

	// What an older version left in ~/.cursor/hooks.json: working, then with its binary gone
	exe, err := os.Executable()
	require.NoError(t, err)
	userPath := model.NewCursorHooksService().Path()
	installUserHooksFor(t, userPath, "cursor", agenthook.CursorEvents, exe)
	user := findDoctorResult(t, doctorCheckCursor(env), "cursor.global_hooks")
	assert.Equal(t, doctorInfo, user.Status)
	assert.Contains(t, user.Message, "older version")
	assert.Contains(t, user.Message, "shelltime grok install --global")
	assert.Nil(t, user.AutoFix, "working hooks aren't taken away")

	installUserHooksFor(t, userPath, "cursor", agenthook.CursorEvents, "/gone/shelltime")
	user = findDoctorResult(t, doctorCheckCursor(env), "cursor.global_hooks")
	assert.Equal(t, doctorFail, user.Status)
	assert.Contains(t, user.Message, "/gone/shelltime")
	assert.Contains(t, user.Message, "doesn't exist")
	assert.Contains(t, user.Fix, "shelltime grok uninstall --global")
	require.NotNil(t, user.AutoFix)
	assert.Equal(t, "cursor.global_hooks", user.AutoFix.Key)
	out := captureColor(t)
	require.NoError(t, user.AutoFix.Run(context.Background(), nil))
	assert.Contains(t, stripANSI(out.String()), "Restart Grok Build if it's open.\n"+cursorHooks.cloudStep(true), "the fix ends like `grok install --global`")
	assert.Contains(t, out.String(), privacyDocsURL)
	user = findDoctorResult(t, doctorCheckCursor(env), "cursor.global_hooks")
	assert.Equal(t, doctorOK, user.Status, "the fix rewrote them into the global hooks")
	assert.Contains(t, user.Message, "record Grok Build in every folder")
	globalStatus, err := model.NewCursorHooksService().Status()
	require.NoError(t, err)
	assert.Equal(t, agenthook.CursorEvents, globalStatus.GlobalEvents)

	// Global hooks of a version that registered fewer events
	require.NoError(t, os.WriteFile(userPath, []byte(`{"version":1,"hooks":{"stop":[{"command":`+strconv.Quote(model.CursorGlobalHookCommand("stop"))+`}]}}`), 0644))
	events = findDoctorResult(t, doctorCheckCursor(env), "cursor.global_hook_events")
	assert.Equal(t, doctorWarn, events.Status)
	assert.Contains(t, events.Message, "beforeSubmitPrompt")
	require.NotNil(t, events.AutoFix)
	require.NoError(t, events.AutoFix.Run(context.Background(), nil))
	assert.False(t, hasDoctorResult(doctorCheckCursor(env), "cursor.global_hook_events"))

	// A project's command copied into the global file records next to the project's, so events
	// in projects with their own hooks count twice
	copied, err := json.Marshal(map[string]any{"version": 1, "hooks": map[string]any{
		"stop": []any{map[string]any{"command": model.CursorProjectHookCommand("stop")}},
	}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(userPath, copied, 0644))
	user = findDoctorResult(t, doctorCheckCursor(env), "cursor.global_hooks")
	assert.Equal(t, doctorWarn, user.Status)
	assert.Contains(t, user.Message, "counted twice")
	require.NotNil(t, user.AutoFix)
	require.NoError(t, user.AutoFix.Run(context.Background(), nil))
	assert.Equal(t, doctorOK, findDoctorResult(t, doctorCheckCursor(env), "cursor.global_hooks").Status)

	// With global hooks, a project without its own is still recorded: a note, and no fix that
	// writes a hook file into it
	require.NoError(t, model.NewCursorProjectHooksService(repo).Uninstall())
	hooks = findDoctorResult(t, doctorCheckCursor(env), "cursor.hooks")
	assert.Equal(t, doctorInfo, hooks.Status)
	assert.Contains(t, hooks.Message, "your global hooks record Grok Build in it")
	assert.Contains(t, hooks.Fix, "Cloud Agents")
	assert.Nil(t, hooks.AutoFix)

	// Global hooks that record nothing don't stand in for the project's
	installUserHooksFor(t, userPath, "cursor", agenthook.CursorEvents, "/gone/shelltime")
	results = doctorCheckCursor(env)
	hooks = findDoctorResult(t, results, "cursor.hooks")
	assert.Equal(t, doctorWarn, hooks.Status, "the global hooks' binary is gone")
	assert.NotNil(t, hooks.AutoFix)
	assert.Equal(t, doctorFail, findDoctorResult(t, results, "cursor.global_hooks").Status)
	require.NoError(t, model.NewCursorHooksService().Install())

	// Outside a project the global hooks are checked, with what they record with
	t.Chdir(home)
	results = doctorCheckCursor(env)
	assert.False(t, hasDoctorResult(results, "cursor.hooks"), "nothing to say about projects")
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "cursor.global_hooks").Status)
	assert.False(t, hasDoctorResult(results, "cursor.hook_tools"))
	require.NoError(t, os.Remove(daemonBin))
	tools = findDoctorResult(t, doctorCheckCursor(env), "cursor.hook_tools")
	assert.Equal(t, doctorWarn, tools.Status)
	assert.Contains(t, tools.Message, "shelltime-daemon")
	require.NoError(t, os.WriteFile(daemonBin, []byte("#!/bin/sh\n"), 0755))
	require.NoError(t, model.NewCursorHooksService().Uninstall())
	require.NoError(t, model.NewCursorProjectHooksService(repo).Install())

	// Outside a project there is no project file to check
	t.Chdir(home)
	hooks = findDoctorResult(t, doctorCheckCursor(env), "cursor.hooks")
	assert.Equal(t, doctorSkip, hooks.Status)
	assert.Contains(t, hooks.Message, "run `shelltime doctor` in a project's repository")
	assert.Contains(t, hooks.Message, "`shelltime grok install --global`")

	// Nor in a folder outside a repository: doctor never offers to write a hook file there
	t.Chdir(t.TempDir())
	hooks = findDoctorResult(t, doctorCheckCursor(env), "cursor.hooks")
	assert.Equal(t, doctorSkip, hooks.Status)
	assert.Nil(t, hooks.AutoFix)

	// Windows has no daemon, so nothing to check or fix
	orig := agentHooksGOOS
	agentHooksGOOS = "windows"
	t.Chdir(repo)
	windows := doctorCheckCursor(env)
	agentHooksGOOS = orig
	require.Len(t, windows, 1)
	assert.Equal(t, doctorSkip, windows[0].Status)
	assert.Nil(t, windows[0].AutoFix)

	// Detected through PATH too
	t.Chdir(repo)
	require.NoError(t, os.RemoveAll(filepath.Join(home, ".cursor")))
	doctorLookPath = func(name string) (string, error) {
		if name == "cursor-agent" {
			return "/usr/local/bin/cursor-agent", nil
		}
		return "", exec.ErrNotFound
	}
	assert.Equal(t, doctorOK, findDoctorResult(t, doctorCheckCursor(env), "cursor.hooks").Status)
}

func TestDoctorCheckAntigravity(t *testing.T) {
	home, _ := setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))
	repo := chdirToTestRepo(t)

	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckAntigravity(env), "antigravity.detected").Status)

	require.NoError(t, os.MkdirAll(filepath.Join(home, ".gemini", "antigravity"), 0755))
	hooks := findDoctorResult(t, doctorCheckAntigravity(env), "antigravity.hooks")
	assert.Equal(t, doctorWarn, hooks.Status)
	require.NotNil(t, hooks.AutoFix)
	assert.Equal(t, "antigravity.install", hooks.AutoFix.Key)
	assert.Contains(t, hooks.Fix, "shelltime agy install")

	hooksPath := model.NewAntigravityProjectHooksService(repo).Path()
	require.NoError(t, os.MkdirAll(filepath.Dir(hooksPath), 0755))
	require.NoError(t, os.WriteFile(hooksPath, []byte("\xEF\xBB\xBF{}"), 0644))
	hooks = findDoctorResult(t, doctorCheckAntigravity(env), "antigravity.hooks")
	assert.Equal(t, doctorFail, hooks.Status)
	assert.Contains(t, hooks.Message, "byte order mark")

	require.NoError(t, os.Remove(hooksPath))
	require.NoError(t, model.NewAntigravityProjectHooksService(repo).Install())
	doctorLookPath = func(name string) (string, error) {
		if name == "shelltime" || name == "shelltime-daemon" || name == "agy" {
			return "/usr/local/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
	results := doctorCheckAntigravity(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "antigravity.hooks").Status)
	assert.Len(t, results, 1)

	// A global file ShellTime can't parse is the user's own business
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".gemini", "config"), 0755))
	userPath := model.NewAntigravityHooksService().Path()
	require.NoError(t, os.WriteFile(userPath, []byte("{,"), 0644))
	assert.False(t, hasDoctorResult(doctorCheckAntigravity(env), "antigravity.global_hooks"))

	// unless ShellTime's hooks are in it, which can then be neither checked nor removed
	require.NoError(t, os.WriteFile(userPath, []byte(`{"shelltime":{"Stop":[{"command":"/a/shelltime hook-ingest --agent agy --event Stop"}]},}`), 0644))
	user := findDoctorResult(t, doctorCheckAntigravity(env), "antigravity.global_hooks")
	assert.Equal(t, doctorWarn, user.Status)
	assert.Contains(t, user.Message, "can't check or update")
	assert.Contains(t, user.Fix, "delete its ShellTime hooks by hand")
	assert.Nil(t, user.AutoFix)

	// One that is no JSON problem (a folder in its place) says nothing it can't back up
	require.NoError(t, os.Remove(userPath))
	require.NoError(t, os.Mkdir(userPath, 0755))
	assert.False(t, hasDoctorResult(doctorCheckAntigravity(env), "antigravity.global_hooks"))

	// Global hooks
	require.NoError(t, os.Remove(userPath))
	require.NoError(t, model.NewAntigravityHooksService().Install())
	global := findDoctorResult(t, doctorCheckAntigravity(env), "antigravity.global_hooks")
	assert.Equal(t, doctorOK, global.Status)
	assert.Contains(t, global.Message, "record Antigravity in every folder")
}

func TestCommandDoctor_FixInstallsAgentHooks(t *testing.T) {
	home, mc := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	mc.On("ReadConfigFile", mock.Anything).Return(doctorTestConfig(t), nil)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0644))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".cursor"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0755))
	chdirToTestRepo(t)

	var ran []string
	doctorRunCursorInstall = func(context.Context, *cli.Command) error {
		ran = append(ran, "cursor")
		return nil
	}
	doctorRunAgyInstall = func(context.Context, *cli.Command) error {
		ran = append(ran, "agy")
		return nil
	}

	_ = doctorTestApp().Run(context.Background(), []string{"t", "doctor", "--offline", "--fix", "--yes"})
	assert.Equal(t, []string{"cursor", "agy"}, ran)
}

// --- AI usage receiver --------------------------------------------------------

func TestDoctorCheckOtelReceiver(t *testing.T) {
	setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))

	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckOtelReceiver(env), "otel.enabled").Status)

	env.claudeOtel = true
	enabled := findDoctorResult(t, doctorCheckOtelReceiver(env), "otel.enabled")
	assert.Equal(t, doctorFail, enabled.Status)
	assert.Contains(t, enabled.Fix, "aiCodeOtel.enabled: true")
	assert.Contains(t, enabled.Message, model.AICodeOtelEndpoint)
	assert.NotContains(t, enabled.Message, model.AICodeOtelHTTPEndpoint)

	env.grokOtel = true
	both := findDoctorResult(t, doctorCheckOtelReceiver(env), "otel.enabled").Message
	assert.Contains(t, both, model.AICodeOtelEndpoint+" and "+model.AICodeOtelHTTPEndpoint)
	env.claudeOtel = false
	grokOnly := findDoctorResult(t, doctorCheckOtelReceiver(env), "otel.enabled").Message
	assert.Contains(t, grokOnly, model.AICodeOtelHTTPEndpoint)
	assert.NotContains(t, grokOnly, model.AICodeOtelEndpoint)
	env.claudeOtel, env.grokOtel = true, false

	env.cfg.AICodeOtel = &model.AICodeOtel{Enabled: new(true), GRPCPort: 4317}
	assert.Equal(t, doctorFail, findDoctorResult(t, doctorCheckOtelReceiver(env), "otel.port").Status)

	env.cfg.AICodeOtel.GRPCPort = 0
	assert.Equal(t, doctorSkip, findDoctorResult(t, doctorCheckOtelReceiver(env), "otel.listening").Status, "daemon not running")

	env.daemonStatus = &daemon.StatusResponse{Version: "v0.1.91"}
	listening := findDoctorResult(t, doctorCheckOtelReceiver(env), "otel.listening")
	assert.Equal(t, doctorFail, listening.Status)
	require.NotNil(t, listening.AutoFix)
	assert.Equal(t, "daemon.install", listening.AutoFix.Key)

	var dialed string
	doctorDialTCP = func(_, address string, _ time.Duration) (net.Conn, error) {
		dialed = address
		client, server := net.Pipe()
		server.Close()
		return client, nil
	}
	assert.Equal(t, doctorOK, findDoctorResult(t, doctorCheckOtelReceiver(env), "otel.listening").Status)
	assert.Equal(t, "127.0.0.1:54027", dialed)
}

// --- Sync ---------------------------------------------------------------------

func TestDoctorCheckSync(t *testing.T) {
	home, _ := setupDoctorTest(t)
	env := newTestDoctorEnv(doctorTestConfig(t))

	results := doctorCheckSync(env)
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "sync.pending").Status)
	assert.False(t, hasDoctorResult(results, "sync.heartbeats"))

	base := filepath.Join(home, model.COMMAND_BASE_STORAGE_FOLDER)
	require.NoError(t, os.MkdirAll(base, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "sync-pending.jsonl"), []byte("{}\n\n  \n{}\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(base, "coding-heartbeat.data.log"), []byte("a\nb\nc"), 0644))

	results = doctorCheckSync(env)
	pending := findDoctorResult(t, results, "sync.pending")
	assert.Equal(t, doctorWarn, pending.Status)
	assert.Contains(t, pending.Message, "2 upload")
	assert.Contains(t, findDoctorResult(t, results, "sync.heartbeats").Message, "3 editor")
	assert.False(t, hasDoctorResult(results, "sync.agent_hooks"))

	require.NoError(t, os.WriteFile(filepath.Join(base, "agent-hooks.pending.jsonl"), []byte("{}\n{}\n\n"), 0600))
	hookEvents := findDoctorResult(t, doctorCheckSync(env), "sync.agent_hooks")
	assert.Equal(t, doctorInfo, hookEvents.Status)
	assert.Contains(t, hookEvents.Message, "2 Grok Build or Antigravity hook event")
}

func TestCountNonEmptyLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")

	_, err := countNonEmptyLines(path)
	assert.True(t, os.IsNotExist(err))

	// A line longer than bufio.Scanner's limit, CRLF endings, a blank line and no final newline.
	content := strings.Repeat("x", 200*1024) + "\r\n\r\n \t\nsecond\r\nthird"
	require.NoError(t, os.WriteFile(path, []byte(content), 0644))
	count, err := countNonEmptyLines(path)
	require.NoError(t, err)
	assert.Equal(t, 3, count)
}

// --- Rendering ----------------------------------------------------------------

func TestGroupDoctorActionsAndFixes(t *testing.T) {
	daemonFix := &doctorFix{Key: "daemon.install"}
	hookFix := &doctorFix{Key: "hooks.zsh"}
	results := []doctorResult{
		{ID: "a", Status: doctorWarn, Fix: "Run `shelltime daemon install` (downloads it).", AutoFix: daemonFix},
		{ID: "b", Status: doctorOK},
		{ID: "c", Status: doctorFail, Fix: "Run `shelltime hooks install`.", AutoFix: hookFix},
		{ID: "d", Status: doctorWarn, Fix: "Run `shelltime daemon install`.", AutoFix: daemonFix},
		{ID: "e", Status: doctorFail, Fix: "Run `shelltime init`."},
		{ID: "f", Status: doctorFail, Fix: "Run `shelltime init`."},
		{ID: "g", Status: doctorWarn},
		{ID: "h", Status: doctorInfo, Fix: "tip", AutoFix: &doctorFix{Key: "info.only"}},
	}

	actions := groupDoctorActions(results)
	require.Len(t, actions, 4)
	assert.Equal(t, []string{"c"}, doctorActionIDs(actions[0]), "failures come first")
	assert.Equal(t, []string{"e", "f"}, doctorActionIDs(actions[1]), "same fix text is grouped")
	assert.Equal(t, []string{"a", "d"}, doctorActionIDs(actions[2]), "same auto-fix key is grouped")
	assert.Equal(t, []string{"g"}, doctorActionIDs(actions[3]))

	fixes := collectDoctorFixes(results)
	require.Len(t, fixes, 2, "info results never contribute fixes")
	assert.Same(t, hookFix, fixes[0])
	assert.Same(t, daemonFix, fixes[1])

}

func TestPrintDoctorReport(t *testing.T) {
	results := []doctorResult{
		{Section: "System", Status: doctorOK, Message: "On your PATH."},
		{Section: "System", Status: doctorSkip, Message: "Skipped the update check."},
		{Section: "Codex", Status: doctorSkip, Message: "Codex wasn't found."},
		{Section: "Daemon", Status: doctorInfo, Message: "Encryption is off.", Fix: "Turn it on."},
		{Section: "Daemon", Status: doctorWarn, Message: "The daemon isn't running.", Fix: "Run it.", AutoFix: &doctorFix{Key: "daemon"}},
	}
	print := func(fn func()) string {
		return stripANSI(captureStdout(t, func() {
			color.SetOutput(os.Stdout)
			defer color.ResetOutput()
			fn()
		}))
	}

	assert.Equal(t, `System
  ✓ On your PATH.
  - Skipped the update check.

Daemon
  ℹ️ Encryption is off.
    → Turn it on.
  ⚠️ The daemon isn't running.

Not checked
  - Codex wasn't found.

1 passed · 1 warning · 0 failed · 2 skipped

How to fix
  1. Run it. (auto-fixable)`, print(func() { printDoctorReport(results) }))

	// After --fix ran, nothing above says what is still wrong
	assert.Contains(t, print(func() { printDoctorSummary(results, false) }), "  1. Run it.\n     ⚠️ [Daemon] The daemon isn't running.")
	assert.Equal(t, "✓ Everything looks good: 1 passed · 0 warnings · 0 failed · 0 skipped",
		print(func() { printDoctorSummary(results[:1], true) }))
}

func doctorActionIDs(action *doctorAction) []string {
	var ids []string
	for _, r := range action.problems {
		ids = append(ids, r.ID)
	}
	return ids
}

// --- End to end ---------------------------------------------------------------

func TestCommandDoctor_HealthySetupExitsCleanly(t *testing.T) {
	home, mc := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	mc.On("ReadConfigFile", mock.Anything).Return(doctorTestConfig(t), nil)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0644))
	require.NoError(t, model.NewZshHookService().Install())

	// The daemon isn't running, but that is only a warning.
	require.NoError(t, doctorTestApp().Run(context.Background(), []string{"t", "doctor", "--offline"}))
}

func TestCommandDoctor_JSONReport(t *testing.T) {
	home, mc := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	mc.On("ReadConfigFile", mock.Anything).Return(doctorTestConfig(t), nil)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0644))
	out := &bytes.Buffer{}
	doctorOut = out

	err := doctorTestApp().Run(context.Background(), []string{"t", "doctor", "--offline", "--format", "json"})
	require.ErrorIs(t, err, ErrDoctorFoundProblems)

	var report doctorReport
	require.NoError(t, json.Unmarshal(out.Bytes(), &report), out.String())
	assert.Equal(t, "v0.1.91", report.Version)
	assert.Equal(t, 2, report.Summary.Fail, "hook missing and hook script missing")
	installed := findDoctorResult(t, report.Checks, "hooks.installed")
	assert.Equal(t, "Shell Hooks", installed.Section)
	require.NotNil(t, installed.AutoFix)
	assert.Equal(t, "hooks.zsh", installed.AutoFix.Key)
	assert.NotContains(t, out.String(), home, "paths under HOME are shown as ~")
}

func TestCommandDoctor_ConfigErrorKeepsChecking(t *testing.T) {
	home, mc := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, assert.AnError)
	out := &bytes.Buffer{}
	doctorOut = out

	err := doctorTestApp().Run(context.Background(), []string{"t", "doctor", "--offline", "--format", "json"})
	require.ErrorIs(t, err, ErrDoctorFoundProblems)

	var report doctorReport
	require.NoError(t, json.Unmarshal(out.Bytes(), &report))
	assert.Equal(t, doctorFail, findDoctorResult(t, report.Checks, "config.parse").Status)
	assert.True(t, hasDoctorResult(report.Checks, "hooks.installed"), "checks after the config still run")
}

func TestCommandDoctor_FlagValidation(t *testing.T) {
	setupDoctorTest(t)

	err := doctorTestApp().Run(context.Background(), []string{"t", "doctor", "--format", "xml"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported format")

	err = doctorTestApp().Run(context.Background(), []string{"t", "doctor", "--fix", "--format", "json"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--fix")
}

func TestCommandDoctor_FixAppliesAutomaticFixes(t *testing.T) {
	home, mc := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	cfg := doctorTestConfig(t)
	cfg.AICodeOtel = &model.AICodeOtel{Enabled: new(true)}
	mc.On("ReadConfigFile", mock.Anything).Return(cfg, nil)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0644))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".claude"), 0755))

	daemonInstalls := 0
	doctorRunDaemonInstall = func(context.Context, *cli.Command) error {
		daemonInstalls++
		return nil
	}
	doctorDaemonServiceCheck = func() error { return errors.New("inactive") }

	// Problems left after the fixes are only daemon warnings, so doctor exits cleanly.
	require.NoError(t, doctorTestApp().Run(context.Background(), []string{"t", "doctor", "--offline", "--fix", "--yes"}))

	assert.Equal(t, 1, daemonInstalls, "one daemon install for every daemon problem")
	zshrc, err := os.ReadFile(filepath.Join(home, ".zshrc"))
	require.NoError(t, err)
	assert.Contains(t, string(zshrc), "# Added by shelltime CLI")
	settings, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	require.NoError(t, err)
	assert.Contains(t, string(settings), model.AICodeOtelEndpoint)
}

func TestCommandDoctor_FixDeclined(t *testing.T) {
	home, mc := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)
	mc.On("ReadConfigFile", mock.Anything).Return(doctorTestConfig(t), nil)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0644))
	doctorStdin = strings.NewReader("n\n")

	err := doctorTestApp().Run(context.Background(), []string{"t", "doctor", "--offline", "--fix"})
	require.ErrorIs(t, err, ErrDoctorFoundProblems)

	zshrc, err := os.ReadFile(filepath.Join(home, ".zshrc"))
	require.NoError(t, err)
	assert.Empty(t, zshrc, "nothing is changed when the prompt is declined")
}

// Online, the update, token and encryption key checks are in flight together: each answers
// only once all three have started, and the sections still report their results.
func TestRunDoctorChecks_NetworkChecksRunTogether(t *testing.T) {
	home, mc := setupDoctorTest(t)
	writeDoctorConfigFile(t, home)

	var started sync.WaitGroup
	started.Add(3)
	allStarted := make(chan struct{})
	go func() {
		started.Wait()
		close(allStarted)
	}()
	arrive := func() bool {
		started.Done()
		select {
		case <-allStarted:
			return true
		case <-time.After(5 * time.Second):
			return false
		}
	}

	var latestOverlapped, profileOverlapped, keyOverlapped atomic.Bool
	doctorFetchLatestVersion = func(context.Context) (string, error) {
		latestOverlapped.Store(arrive())
		return "v0.1.91", nil
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/graphql":
			profileOverlapped.Store(arrive())
			_, _ = w.Write([]byte(`{"data":{"fetchUser":{"id":1,"login":"annatar"}}}`))
		case "/api/v1/opentoken/publickey":
			keyOverlapped.Store(arrive())
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 1, "publicKey": "-----BEGIN PUBLIC KEY-----"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := doctorTestConfig(t)
	cfg.APIEndpoint = srv.URL
	cfg.Encrypted = new(true)
	mc.On("ReadConfigFile", mock.Anything).Return(cfg, nil)

	results := runDoctorChecks(context.Background(), doctorOptions{})

	assert.Equal(t, doctorOK, findDoctorResult(t, results, "system.update").Status)
	server := findDoctorResult(t, results, "auth.server")
	assert.Equal(t, doctorOK, server.Status)
	assert.Contains(t, server.Message, "@annatar")
	assert.Equal(t, doctorOK, findDoctorResult(t, results, "privacy.encryption_key").Status)
	assert.True(t, latestOverlapped.Load(), "the update check waited for the others to start")
	assert.True(t, profileOverlapped.Load(), "the token check waited for the others to start")
	assert.True(t, keyOverlapped.Load(), "the encryption key check waited for the others to start")
}
