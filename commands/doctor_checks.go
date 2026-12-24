package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/malamtime/cli/agenthook"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

const (
	doctorDaemonProbeTimeout = 2 * time.Second
	doctorNetworkTimeout     = 8 * time.Second
	doctorUpdateTimeout      = 3 * time.Second
	doctorStatusLineCommand  = "shelltime cc statusline"
)

var errDoctorServiceUnsupported = errors.New("daemon service is not supported on this OS")

// Seams so tests can stub out the parts of doctor that touch the system or the network.
var (
	doctorLookPath                = exec.LookPath
	doctorHookSearchDirs          = model.ProjectHookSearchDirs
	doctorDialTCP                 = net.DialTimeout
	doctorFetchLatestVersion      = model.FetchLatestVersion
	doctorResolveDaemonBinary     = model.ResolveDaemonBinaryPath
	doctorCodexInstallationStatus = daemon.CodexInstallationStatus
	doctorDaemonServiceCheck      = func() error {
		installer, err := model.NewDaemonInstaller("", "", "")
		if err != nil {
			return errDoctorServiceUnsupported
		}
		return installer.Check()
	}
	doctorRunDaemonInstall = commandDaemonInstall
	doctorRunCCInstall     = commandCCInstall
	doctorRunCodexInstall  = commandCodexInstall
	doctorRunCursorInstall = commandCursorInstall
	doctorRunAgyInstall    = commandAgyInstall

	// doctorDaemonStartWait bounds how long the daemon fix waits for the new daemon's socket.
	doctorDaemonStartWait = 5 * time.Second

	doctorStdin io.Reader = os.Stdin
	doctorOut   io.Writer = os.Stdout
)

type doctorOptions struct {
	offline bool
}

// doctorEnv is gathered once per run and shared by every section. Sections run in order, and some
// record what they found (login, which AI tools report usage) for the sections after them.
type doctorEnv struct {
	ctx        context.Context
	offline    bool
	baseDir    string
	configPath string
	cfg        model.ShellTimeConfig
	cfgErr     error
	shell      string
	socketPath string
	// aiCloudOnly: shell commands and anything else about the machine aren't collected here.
	aiCloudOnly bool

	daemonStatus *daemon.StatusResponse

	login      string
	claudeOtel bool
	codexOtel  bool
	grokOtel   bool

	// Network checks started by prefetchNetworkChecks. A section takes its result (or makes
	// the call itself when none was started) through doctorFetch.
	latestVersion *doctorCall[string]
	profile       *doctorCall[model.UserProfileResponse]
	publicKey     *doctorCall[*model.OpenTokenPublicKey]
	tokenInfo     *doctorCall[model.TokenInfo]
	// stopPrefetch cancels the prefetched checks; runDoctorChecks calls it when the sections
	// are done, so a check no section took doesn't run on until its timeout.
	stopPrefetch context.CancelFunc
}

// doctorCall is a network check running in the background.
type doctorCall[T any] struct {
	done chan struct{}
	val  T
	err  error
}

func startDoctorCall[T any](ctx context.Context, timeout time.Duration, fetch func(context.Context) (T, error)) *doctorCall[T] {
	call := &doctorCall[T]{done: make(chan struct{})}
	go func() {
		defer close(call.done)
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		call.val, call.err = fetch(ctx)
	}()
	return call
}

// doctorFetch returns the result of the check started in *started and clears it, so it is
// used once. Without one it makes the call now.
func doctorFetch[T any](ctx context.Context, started **doctorCall[T], timeout time.Duration, fetch func(context.Context) (T, error)) (T, error) {
	if call := *started; call != nil {
		*started = nil
		<-call.done
		return call.val, call.err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return fetch(ctx)
}

// prefetchNetworkChecks starts the round trips of the System, Account and Privacy sections at
// once, under the same conditions those sections make them. None needs another's answer, and
// one after another they add up to seconds.
//
// The conditions mirror the sections'. A section that finds no prefetched call makes the call
// itself, so a section whose condition drifts from these only loses the overlap.
func (env *doctorEnv) prefetchNetworkChecks() {
	ctx, cancel := context.WithCancel(env.ctx)
	env.stopPrefetch = cancel
	if env.offline {
		return
	}
	if doctorVersion() != "dev" {
		env.latestVersion = startDoctorCall(ctx, doctorUpdateTimeout, doctorFetchLatestVersion)
	}
	cfg := env.cfg
	if env.cfgErr != nil || strings.TrimSpace(cfg.Token) == "" || cfg.APIEndpoint == "" {
		return
	}
	env.profile = startDoctorCall(ctx, doctorNetworkTimeout, doctorProfileFetch(cfg))
	env.tokenInfo = startDoctorCall(ctx, doctorNetworkTimeout, doctorTokenInfoFetch(cfg))
	if cfg.Encrypted != nil && *cfg.Encrypted {
		env.publicKey = startDoctorCall(ctx, doctorNetworkTimeout, doctorPublicKeyFetch(cfg))
	}
}

func doctorTokenInfoFetch(cfg model.ShellTimeConfig) func(context.Context) (model.TokenInfo, error) {
	return func(ctx context.Context) (model.TokenInfo, error) {
		return model.FetchTokenInfo(ctx, model.Endpoint{Token: cfg.Token, APIEndpoint: cfg.APIEndpoint})
	}
}

func doctorProfileFetch(cfg model.ShellTimeConfig) func(context.Context) (model.UserProfileResponse, error) {
	return func(ctx context.Context) (model.UserProfileResponse, error) {
		return model.FetchCurrentUserProfile(ctx, cfg)
	}
}

func doctorPublicKeyFetch(cfg model.ShellTimeConfig) func(context.Context) (*model.OpenTokenPublicKey, error) {
	return func(ctx context.Context) (*model.OpenTokenPublicKey, error) {
		return model.GetOpenTokenPublicKey(ctx, model.Endpoint{Token: cfg.Token, APIEndpoint: cfg.APIEndpoint}, 0)
	}
}

type doctorSection struct {
	title string
	run   func(env *doctorEnv) []doctorResult
}

func doctorSections() []doctorSection {
	return []doctorSection{
		{"System", doctorCheckSystem},
		{"Storage", doctorCheckStorage},
		{"Configuration", doctorCheckConfig},
		{"Account", doctorCheckAccount},
		{"Privacy", doctorCheckPrivacy},
		{"Daemon", doctorCheckDaemon},
		{"Shell Hooks", doctorCheckHooks},
		{"Claude Code", doctorCheckClaude},
		{"Codex", doctorCheckCodex},
		{"Grok Build", doctorCheckCursor},
		{"Antigravity", doctorCheckAntigravity},
		{"AI Usage Receiver", doctorCheckOtelReceiver},
		{"Sync", doctorCheckSync},
	}
}

func runDoctorChecks(ctx context.Context, opts doctorOptions) []doctorResult {
	env := newDoctorEnv(ctx, opts)
	env.prefetchNetworkChecks()
	defer env.stopPrefetch()
	// Show paths under the home directory as ~/... to keep lines short and reports shareable.
	home, _ := os.UserHomeDir()
	tilde := func(s string) string {
		if home == "" || home == "/" {
			return s
		}
		return strings.ReplaceAll(s, home+string(filepath.Separator), "~"+string(filepath.Separator))
	}

	var results []doctorResult
	for _, section := range doctorSections() {
		for _, r := range section.run(env) {
			r.Section = section.title
			r.Message = tilde(r.Message)
			r.Fix = tilde(r.Fix)
			results = append(results, r)
		}
	}
	return results
}

func newDoctorEnv(ctx context.Context, opts doctorOptions) *doctorEnv {
	if ctx == nil {
		ctx = context.Background()
	}
	env := &doctorEnv{
		ctx:        ctx,
		offline:    opts.offline,
		baseDir:    os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER),
		shell:      os.Getenv("SHELL"),
		socketPath: model.DefaultSocketPath,
	}
	env.configPath, _ = model.ConfigFilePaths(env.baseDir)
	env.cfg, env.cfgErr = configService.ReadConfigFile(ctx)
	if env.cfgErr == nil && env.cfg.SocketPath != "" {
		env.socketPath = env.cfg.SocketPath
	}
	if env.cfgErr == nil {
		env.aiCloudOnly = model.IsAICloudOnly(env.cfg, os.Getenv)
	} else {
		env.aiCloudOnly = model.IsAICloudOnly(model.ShellTimeConfig{}, os.Getenv)
	}
	if status, _, err := requestDaemonStatus(env.socketPath, doctorDaemonProbeTimeout); err == nil {
		env.daemonStatus = status
	}
	return env
}

// configFileHint names the config file to edit in fix messages.
func (env *doctorEnv) configFileHint() string {
	if env.configPath != "" {
		return env.configPath
	}
	return filepath.Join(env.baseDir, "config.yaml")
}

func (env *doctorEnv) skipWithoutConfig(id string) []doctorResult {
	return []doctorResult{{ID: id, Status: doctorSkip, Message: "Skipped: the config couldn't be loaded (see Configuration)."}}
}

func doctorDaemonInstallFix(env *doctorEnv) *doctorFix {
	return &doctorFix{
		Key:   "daemon.install",
		Label: "Install and start the daemon service (shelltime daemon install)",
		Run: func(ctx context.Context, c *cli.Command) error {
			if err := doctorRunDaemonInstall(ctx, c); err != nil {
				return err
			}
			// Give the freshly started daemon a moment to open its socket before re-checking.
			for deadline := time.Now().Add(doctorDaemonStartWait); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
				if _, _, err := requestDaemonStatus(env.socketPath, 500*time.Millisecond); err == nil {
					break
				}
			}
			return nil
		},
	}
}

// --- System -------------------------------------------------------------------

func doctorCheckSystem(env *doctorEnv) []doctorResult {
	version := doctorVersion()
	results := []doctorResult{{
		ID:      "system.platform",
		Status:  doctorInfo,
		Message: fmt.Sprintf("shelltime %s on %s/%s", version, runtime.GOOS, runtime.GOARCH),
	}}

	if path, err := doctorLookPath("shelltime"); err == nil {
		results = append(results, doctorResult{ID: "system.path", Status: doctorOK, Message: fmt.Sprintf("shelltime is on your PATH (%s).", path)})
	} else {
		results = append(results, doctorResult{
			ID:      "system.path",
			Status:  doctorWarn,
			Message: "The shelltime command isn't on your PATH, so the shell hooks can't run it.",
			Fix:     "Open a new terminal. If it's still missing, run `shelltime hooks install` (it adds ~/.shelltime/bin to your PATH).",
		})
	}

	update := doctorResult{ID: "system.update"}
	switch {
	case env.offline:
		update.Status, update.Message = doctorSkip, "Skipped the update check (--offline)."
	case version == "dev":
		update.Status, update.Message = doctorSkip, "Development build; skipped the update check."
	default:
		latest, err := doctorFetch(env.ctx, &env.latestVersion, doctorUpdateTimeout, doctorFetchLatestVersion)
		cmp := compareToLatest(version, latest)
		switch {
		case err != nil:
			update.Status, update.Message = doctorSkip, fmt.Sprintf("Couldn't check for updates: %v", err)
		case cmp == 0:
			update.Status, update.Message = doctorOK, fmt.Sprintf("You're on the latest version (%s).", latest)
		case cmp > 0:
			update.Status, update.Message = doctorOK, fmt.Sprintf("You're ahead of the latest release (%s, you have %s).", latest, version)
		default:
			update.Status = doctorWarn
			update.Message = fmt.Sprintf("A newer version is available: %s (you have %s).", latest, version)
			update.Fix = doctorUpdateHint()
		}
	}
	return append(results, update)
}

func doctorUpdateHint() string {
	if cliPath, err := model.ResolveCLIBinaryPath(); err == nil && model.DetectInstallKind(cliPath) == model.InstallKindHomebrew {
		return fmt.Sprintf("Run `%s`.", model.HomebrewUpgradeCommand(cliPath))
	}
	return "Run `shelltime update`."
}

// --- Storage ------------------------------------------------------------------

func doctorCheckStorage(env *doctorEnv) []doctorResult {
	dir := env.baseDir
	result := doctorResult{ID: "storage.dir"}
	info, err := os.Stat(dir)
	switch {
	case os.IsNotExist(err):
		result.Status = doctorFail
		result.Message = fmt.Sprintf("%s doesn't exist, so shelltime has nowhere to keep its config or buffer commands.", dir)
		result.Fix = "Run `shelltime init` to sign in and set everything up."
		return []doctorResult{result}
	case err != nil:
		result.Status = doctorFail
		result.Message = fmt.Sprintf("Can't access %s: %v", dir, err)
		result.Fix = fmt.Sprintf("Make sure %s is owned by you and readable.", dir)
		return []doctorResult{result}
	case !info.IsDir():
		result.Status = doctorFail
		result.Message = fmt.Sprintf("%s is a file, but shelltime needs it to be a directory.", dir)
		result.Fix = fmt.Sprintf("Move the file away (`mv %s %s.bak`), then run `shelltime init`.", dir, dir)
		return []doctorResult{result}
	}

	if err := checkDirWritable(dir); err != nil {
		result.Status = doctorFail
		result.Message = fmt.Sprintf("%s isn't writable, so commands can't be recorded: %v", dir, err)
		result.Fix = fmt.Sprintf("Take ownership of it: `sudo chown -R $(whoami) %s`.", dir)
	} else {
		result.Status = doctorOK
		result.Message = fmt.Sprintf("%s exists and is writable.", dir)
	}
	results := []doctorResult{result}

	thresholdMB := int64(100)
	if env.cfg.LogCleanup != nil && env.cfg.LogCleanup.ThresholdMB > 0 {
		thresholdMB = env.cfg.LogCleanup.ThresholdMB
	}
	logPath := filepath.Join(dir, "log.log")
	if logInfo, err := os.Stat(logPath); err == nil && !logInfo.IsDir() {
		sizeMB := logInfo.Size() / (1024 * 1024)
		if logInfo.Size() > thresholdMB*1024*1024 {
			results = append(results, doctorResult{
				ID:      "storage.log",
				Status:  doctorWarn,
				Message: fmt.Sprintf("%s is %dMB, over the %dMB cleanup threshold.", logPath, sizeMB, thresholdMB),
				Fix:     "Run `shelltime gc` to clear it.",
				AutoFix: &doctorFix{
					Key:   "storage.log",
					Label: fmt.Sprintf("Delete the oversized %s (a fresh one is started)", logPath),
					Run: func(context.Context, *cli.Command) error {
						_, err := model.CleanLogFile(logPath, thresholdMB*1024*1024, false)
						return err
					},
				},
			})
		} else {
			results = append(results, doctorResult{ID: "storage.log", Status: doctorOK, Message: fmt.Sprintf("Log file size is fine (%dMB).", sizeMB)})
		}
	}
	return results
}

func checkDirWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// --- Configuration ------------------------------------------------------------

func doctorCheckConfig(env *doctorEnv) []doctorResult {
	base, local := model.ConfigFilePaths(env.baseDir)
	if base == "" {
		return []doctorResult{{
			ID:      "config.file",
			Status:  doctorFail,
			Message: fmt.Sprintf("No config file in %s, so nothing can be tracked or uploaded.", env.baseDir),
			Fix:     "Run `shelltime init` to sign in and set everything up.",
		}}
	}
	results := []doctorResult{{ID: "config.file", Status: doctorOK, Message: fmt.Sprintf("Using %s.", base)}}

	for _, name := range []string{"config.yaml", "config.yml", "config.toml"} {
		other := filepath.Join(env.baseDir, name)
		if other == base {
			continue
		}
		if _, err := os.Stat(other); err == nil {
			results = append(results, doctorResult{
				ID:      "config.shadowed",
				Status:  doctorWarn,
				Message: fmt.Sprintf("%s is ignored because %s takes precedence.", other, filepath.Base(base)),
				Fix:     fmt.Sprintf("Move any settings you still need into %s, then delete %s.", base, other),
			})
		}
	}

	if env.cfgErr != nil {
		return append(results, doctorResult{
			ID:      "config.parse",
			Status:  doctorFail,
			Message: fmt.Sprintf("Your config couldn't be loaded, so shelltime can't track or upload anything: %v", env.cfgErr),
			Fix:     fmt.Sprintf("Fix the syntax error in %s. Every option is documented in docs/CONFIG.md.", base),
		})
	}

	if local != "" {
		if err := model.ValidateConfigFile(local); err != nil {
			results = append(results, doctorResult{
				ID:      "config.local",
				Status:  doctorWarn,
				Message: fmt.Sprintf("%s can't be parsed, so all of its overrides are silently ignored: %v", local, err),
				Fix:     fmt.Sprintf("Fix the syntax error in %s.", local),
			})
		} else {
			results = append(results, doctorResult{ID: "config.local", Status: doctorInfo, Message: fmt.Sprintf("Overrides from %s are applied.", local)})
		}
	}

	cfg := env.cfg
	if env.aiCloudOnly {
		source := "on by default in a Claude Code cloud environment"
		switch {
		case cfg.AICloudOnly != nil:
			source = "aiCloudOnly is on in your config"
		case agenthook.CloudEnvSignal(os.Getenv) == agenthook.CloudSignalEnv:
			source = "on by default where SHELLTIME_CLOUD=true"
		}
		results = append(results, doctorResult{
			ID:      "config.ai_cloud_only",
			Status:  doctorInfo,
			Message: fmt.Sprintf("AI cloud only mode (%s): only AI coding agent usage is uploaded, never shell commands, editor activity, aliases, dotfiles or this machine.", source),
		})
	}

	endpointFix := fmt.Sprintf("Set `apiEndpoint: https://api.shelltime.xyz` in %s.", base)
	if cfg.APIEndpoint == "" {
		results = append(results, doctorResult{
			ID:      "config.api_endpoint",
			Status:  doctorFail,
			Message: "apiEndpoint isn't set, so nothing can be uploaded.",
			Fix:     endpointFix,
		})
	} else if u, err := url.Parse(cfg.APIEndpoint); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		results = append(results, doctorResult{
			ID:      "config.api_endpoint",
			Status:  doctorFail,
			Message: fmt.Sprintf("apiEndpoint %q isn't a valid http(s) URL, so nothing can be uploaded.", cfg.APIEndpoint),
			Fix:     endpointFix,
		})
	} else {
		results = append(results, doctorResult{ID: "config.api_endpoint", Status: doctorOK, Message: fmt.Sprintf("API endpoint: %s", cfg.APIEndpoint)})
	}

	var badPatterns []string
	for _, pattern := range cfg.Exclude {
		if pattern == "" {
			continue
		}
		if _, err := regexp.Compile(pattern); err != nil {
			badPatterns = append(badPatterns, fmt.Sprintf("%q", pattern))
		}
	}
	if len(badPatterns) > 0 {
		results = append(results, doctorResult{
			ID:      "config.exclude",
			Status:  doctorWarn,
			Message: fmt.Sprintf("These exclude patterns aren't valid regular expressions and are skipped, so the commands they should hide are still uploaded: %s", strings.Join(badPatterns, ", ")),
			Fix:     fmt.Sprintf("Fix or remove them under `exclude` in %s.", base),
		})
	} else if len(cfg.Exclude) > 0 {
		results = append(results, doctorResult{ID: "config.exclude", Status: doctorOK, Message: fmt.Sprintf("%d exclude pattern(s), all valid.", len(cfg.Exclude))})
	}

	if cfg.Proxy != nil && strings.TrimSpace(cfg.Proxy.URL) != "" {
		if _, err := model.ParseProxyURL(cfg.Proxy.URL); err != nil {
			results = append(results, doctorResult{
				ID:      "config.proxy",
				Status:  doctorFail,
				Message: fmt.Sprintf("proxy.url is invalid, so shelltime ignores it and falls back to the HTTP(S)_PROXY environment variables: %v", err),
				Fix:     fmt.Sprintf("Set proxy.url in %s to an http://, https://, socks5:// or socks5h:// URL.", base),
			})
		} else {
			results = append(results, doctorResult{ID: "config.proxy", Status: doctorInfo, Message: fmt.Sprintf("Requests go through proxy %s.", model.RedactProxyURL(cfg.Proxy.URL))})
		}
	} else if proxy := doctorEnvProxy(); proxy != "" {
		results = append(results, doctorResult{ID: "config.proxy", Status: doctorInfo, Message: fmt.Sprintf("Using the proxy from your environment (%s).", model.RedactProxyURL(proxy))})
	}

	if cfg.EnableMetrics != nil && *cfg.EnableMetrics {
		results = append(results, doctorResult{
			ID:      "config.metrics",
			Status:  doctorWarn,
			Message: "enableMetrics is on, which adds overhead to every tracked command.",
			Fix:     fmt.Sprintf("Set `enableMetrics: false` in %s unless the shelltime team asked you to turn it on.", base),
		})
	}
	return results
}

func doctorEnvProxy() string {
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if v := os.Getenv(key); v != "" {
			return v
		}
	}
	return ""
}

// --- Account ------------------------------------------------------------------

func doctorCheckAccount(env *doctorEnv) []doctorResult {
	if env.cfgErr != nil {
		return env.skipWithoutConfig("auth.token")
	}
	cfg := env.cfg
	if strings.TrimSpace(cfg.Token) == "" {
		return []doctorResult{{
			ID:      "auth.token",
			Status:  doctorFail,
			Message: "No API token is configured, so your commands and AI usage can't be uploaded.",
			Fix:     "Run `shelltime auth` to sign in.",
		}}
	}
	proxyInjected := cfg.Token == model.ProxyInjectedToken
	tokenResult := doctorResult{ID: "auth.token", Status: doctorOK, Message: fmt.Sprintf("An API token is configured (%s).", maskDoctorToken(cfg.Token))}
	reauthFix := "Run `shelltime auth` to sign in again."
	if proxyInjected {
		tokenResult.Message = "The API token is a network secret of this Claude Code cloud environment, added to requests by its agent proxy."
		reauthFix = "In the cloud environment's settings, add your ShellTime token as a network secret for api.shelltime.xyz (header Authorization, prefix CLI), or replace a revoked one."
	}
	results := []doctorResult{tokenResult}

	switch {
	case env.offline:
		return append(results, doctorResult{ID: "auth.server", Status: doctorSkip, Message: "Skipped checking the token with the server (--offline)."})
	case cfg.APIEndpoint == "":
		return append(results, doctorResult{ID: "auth.server", Status: doctorSkip, Message: "Skipped checking the token: apiEndpoint isn't set."})
	}

	profile, err := doctorFetch(env.ctx, &env.profile, doctorNetworkTimeout, doctorProfileFetch(cfg))

	result := doctorResult{ID: "auth.server"}
	var statusErr *model.HTTPStatusError
	switch {
	case err == nil && profile.FetchUser.Login != "":
		env.login = profile.FetchUser.Login
		result.Status = doctorOK
		result.Message = fmt.Sprintf("Signed in as @%s on %s.", env.login, cfg.APIEndpoint)
	case errors.As(err, &statusErr) && (statusErr.StatusCode == 401 || statusErr.StatusCode == 403):
		result.Status = doctorFail
		result.Message = fmt.Sprintf("The server rejected your token (HTTP %d): it's expired, revoked or disabled, so nothing is being uploaded.", statusErr.StatusCode)
		result.Fix = reauthFix
	case proxyInjected && errors.As(err, &statusErr) && statusErr.StatusCode == 404:
		// A request without a token reads as an unknown user
		result.Status = doctorFail
		result.Message = "No token reached the server: the cloud environment has no network secret for api.shelltime.xyz, or its agent proxy didn't send it, so nothing is being uploaded."
		result.Fix = reauthFix
	case err == nil:
		result.Status = doctorFail
		result.Message = "The server didn't recognise your token, so nothing is being uploaded."
		result.Fix = reauthFix
	default:
		result.Status = doctorWarn
		result.Message = fmt.Sprintf("Couldn't reach %s to verify your token: %v", cfg.APIEndpoint, err)
		result.Fix = "Check your network connection and proxy settings, then run `shelltime doctor` again."
	}
	results = append(results, result)
	if result.Status == doctorOK {
		results = append(results, doctorCheckTokenPermissions(env)...)
	}
	return results
}

// doctorCheckTokenPermissions says what the token may not do. It says nothing when the server
// doesn't tell: one from before permissions has no such endpoint.
func doctorCheckTokenPermissions(env *doctorEnv) []doctorResult {
	info, err := doctorFetch(env.ctx, &env.tokenInfo, doctorNetworkTimeout, doctorTokenInfoFetch(env.cfg))
	if err != nil || info.ID == 0 {
		return nil
	}
	tokensPage := doctorTokensPage(env)
	result := doctorResult{ID: "auth.permissions", Status: doctorOK}
	missing := info.MissingCLIScopes()
	switch {
	case info.FullAccess:
		result.Status = doctorInfo
		result.Message = "Your token is from before permissions and has full access to your account."
		result.Fix = fmt.Sprintf("Limit it at %s.", tokensPage)
	case len(missing) == 0:
		result.Message = "Your token has every permission the CLI uses."
	default:
		result.Status = doctorInfo
		// A permission to send that this computer uses on its own: its data is dropped
		if slices.Contains(missing, "agents:write") || slices.Contains(missing, "commands:write") && !model.IsAICloudOnly(env.cfg, os.Getenv) {
			result.Status = doctorWarn
		}
		result.Message = fmt.Sprintf("Your token doesn't have these permissions: %s.", strings.Join(missing, ", "))
		if result.Status == doctorWarn {
			result.Message += " What it may not send is dropped, not kept for later."
		}
		result.Fix = fmt.Sprintf("If that isn't what you want, add them at %s.", tokensPage)
	}
	return []doctorResult{result}
}

// doctorTokensPage is where the account's tokens are managed.
func doctorTokensPage(env *doctorEnv) string {
	web := strings.TrimRight(env.cfg.WebEndpoint, "/")
	if env.login == "" {
		return web + " (Settings > API Tokens)"
	}
	return fmt.Sprintf("%s/users/%s/settings/open-token", web, env.login)
}

func maskDoctorToken(token string) string {
	if len(token) <= 8 {
		return "****"
	}
	return token[:4] + "…" + token[len(token)-4:]
}

// --- Privacy ------------------------------------------------------------------

func doctorCheckPrivacy(env *doctorEnv) []doctorResult {
	if env.cfgErr != nil {
		return env.skipWithoutConfig("privacy.masking")
	}
	cfg := env.cfg
	configFile := env.configFileHint()

	var results []doctorResult
	if cfg.DataMasking != nil && !*cfg.DataMasking {
		results = append(results, doctorResult{
			ID:      "privacy.masking",
			Status:  doctorWarn,
			Message: "Data masking is off: commands are uploaded exactly as typed, including any tokens in them.",
			Fix:     fmt.Sprintf("Set `dataMasking: true` in %s.", configFile),
		})
	} else {
		results = append(results, doctorResult{
			ID:      "privacy.masking",
			Status:  doctorOK,
			Message: "Data masking is on: API keys, tokens and passwords it recognizes in commands are masked before upload.",
			Fix:     "To keep a command from being uploaded at all, add a regular expression under `exclude` in your config.",
		})
	}

	if cfg.Encrypted == nil || !*cfg.Encrypted {
		return append(results, doctorResult{
			ID:      "privacy.encryption",
			Status:  doctorInfo,
			Message: "End-to-end encryption is off; uploads are protected by TLS only.",
			Fix:     fmt.Sprintf("Set `encrypted: true` in %s to encrypt commands before upload (needs the daemon).", configFile),
		})
	}

	if env.daemonStatus == nil {
		results = append(results, doctorResult{
			ID:      "privacy.encryption",
			Status:  doctorWarn,
			Message: "Encryption is on, but only the daemon encrypts and it isn't running, so commands are uploaded unencrypted.",
			Fix:     "Run `shelltime daemon install`.",
			AutoFix: doctorDaemonInstallFix(env),
		})
	} else {
		results = append(results, doctorResult{ID: "privacy.encryption", Status: doctorOK, Message: "Encryption is on and the daemon is running to encrypt uploads."})
	}

	switch {
	case env.offline:
		return append(results, doctorResult{ID: "privacy.encryption_key", Status: doctorSkip, Message: "Skipped checking your token's encryption key (--offline)."})
	case strings.TrimSpace(cfg.Token) == "" || cfg.APIEndpoint == "":
		return results
	}

	key, err := doctorFetch(env.ctx, &env.publicKey, doctorNetworkTimeout, doctorPublicKeyFetch(cfg))
	switch {
	case err != nil:
		results = append(results, doctorResult{ID: "privacy.encryption_key", Status: doctorSkip, Message: fmt.Sprintf("Couldn't check your token's encryption key: %v", err)})
	case strings.TrimSpace(key.PublicKey) == "":
		results = append(results, doctorResult{
			ID:      "privacy.encryption_key",
			Status:  doctorWarn,
			Message: "Encryption is on, but your token is an older one without an encryption key, so commands are uploaded unencrypted.",
			Fix:     fmt.Sprintf("Create a new token at %s, then run `shelltime auth --token <new token>`.", doctorTokensPage(env)),
		})
	default:
		results = append(results, doctorResult{ID: "privacy.encryption_key", Status: doctorOK, Message: "Your token has an encryption key."})
	}
	return results
}

// --- Daemon -------------------------------------------------------------------

func doctorCheckDaemon(env *doctorEnv) []doctorResult {
	installFix := doctorDaemonInstallFix(env)
	var results []doctorResult

	if path, err := doctorResolveDaemonBinary(); err == nil {
		results = append(results, doctorResult{ID: "daemon.binary", Status: doctorOK, Message: fmt.Sprintf("Daemon binary: %s", path)})
	} else {
		results = append(results, doctorResult{
			ID:      "daemon.binary",
			Status:  doctorWarn,
			Message: "The shelltime-daemon binary wasn't found.",
			Fix:     "Run `shelltime daemon install` (it downloads the daemon if needed).",
			AutoFix: installFix,
		})
	}

	switch err := doctorDaemonServiceCheck(); {
	case errors.Is(err, errDoctorServiceUnsupported):
		results = append(results, doctorResult{ID: "daemon.service", Status: doctorSkip, Message: fmt.Sprintf("The daemon service isn't supported on %s.", runtime.GOOS)})
	case err != nil:
		results = append(results, doctorResult{
			ID:      "daemon.service",
			Status:  doctorWarn,
			Message: "The daemon service isn't installed or isn't running.",
			Fix:     "Run `shelltime daemon install`.",
			AutoFix: installFix,
		})
	default:
		results = append(results, doctorResult{ID: "daemon.service", Status: doctorOK, Message: "The daemon service is registered with the system service manager."})
	}

	status := env.daemonStatus
	if status == nil {
		return append(results, doctorResult{
			ID:      "daemon.socket",
			Status:  doctorWarn,
			Message: fmt.Sprintf("The daemon isn't responding on %s, so syncing falls back to the slower direct path, and encryption and AI coding usage tracking don't work.", env.socketPath),
			Fix:     "Run `shelltime daemon install`.",
			AutoFix: installFix,
		})
	}
	results = append(results, doctorResult{
		ID:      "daemon.socket",
		Status:  doctorOK,
		Message: fmt.Sprintf("The daemon is responding on %s (%s, up %s).", env.socketPath, status.Version, status.Uptime),
	})

	cliVersion := model.NormalizeVersion(doctorVersion())
	daemonVersion := model.NormalizeVersion(status.Version)
	if cliVersion != "dev" && daemonVersion != "" && daemonVersion != "dev" && cliVersion != daemonVersion {
		results = append(results, doctorResult{
			ID:      "daemon.version",
			Status:  doctorWarn,
			Message: fmt.Sprintf("The daemon is running %s but the CLI is %s, so the daemon is still on the old binary.", status.Version, doctorVersion()),
			Fix:     "Run `shelltime daemon reinstall`.",
			AutoFix: installFix,
		})
	}
	return results
}

// --- Shell hooks --------------------------------------------------------------

var doctorShellFiles = map[string]struct{ rc, hook string }{
	"zsh":  {"~/.zshrc", "zsh.zsh"},
	"bash": {"~/.bashrc", "bash.bash"},
	"fish": {"~/.config/fish/config.fish", "fish.fish"},
}

func doctorCheckHooks(env *doctorEnv) []doctorResult {
	if env.aiCloudOnly {
		return []doctorResult{{ID: "hooks.shell", Status: doctorSkip, Message: "Skipped: AI cloud only mode collects no shell commands, so no hooks are needed (see Configuration)."}}
	}
	if env.shell == "" {
		return []doctorResult{{
			ID:      "hooks.shell",
			Status:  doctorWarn,
			Message: "$SHELL isn't set, so doctor can't tell which shell hook to check.",
			Fix:     "Run `shelltime doctor` from your usual terminal, or run `shelltime hooks install` to set up zsh, bash and fish.",
		}}
	}

	var svc model.ShellHookService
	for _, candidate := range []model.ShellHookService{model.NewZshHookService(), model.NewFishHookService(), model.NewBashHookService()} {
		if candidate.Match(env.shell) {
			svc = candidate
			break
		}
	}
	if svc == nil {
		return []doctorResult{{
			ID:      "hooks.shell",
			Status:  doctorWarn,
			Message: fmt.Sprintf("Your shell (%s) isn't supported, so its commands aren't tracked. shelltime supports zsh, bash and fish.", env.shell),
		}}
	}

	name := svc.ShellName()
	files := doctorShellFiles[name]
	fix := &doctorFix{
		Key:   "hooks." + name,
		Label: fmt.Sprintf("Install the %s hook (shelltime hooks install)", name),
		Run:   func(context.Context, *cli.Command) error { return svc.Install() },
	}
	fixHint := "Run `shelltime hooks install`, then open a new terminal."
	results := []doctorResult{{ID: "hooks.shell", Status: doctorInfo, Message: fmt.Sprintf("Current shell: %s", env.shell)}}

	if err := svc.Check(); err != nil {
		results = append(results, doctorResult{
			ID:      "hooks.installed",
			Status:  doctorFail,
			Message: fmt.Sprintf("The %s hook isn't set up in %s, so the commands you run aren't tracked.", name, files.rc),
			Fix:     fixHint,
			AutoFix: fix,
		})
	} else {
		results = append(results, doctorResult{ID: "hooks.installed", Status: doctorOK, Message: fmt.Sprintf("The %s hook is set up in %s.", name, files.rc)})
	}

	hookPath := filepath.Join(model.GetHooksFolderPath(), files.hook)
	if _, err := os.Stat(hookPath); err != nil {
		results = append(results, doctorResult{
			ID:      "hooks.script",
			Status:  doctorFail,
			Message: fmt.Sprintf("The hook script %s is missing, so the hook in %s does nothing.", hookPath, files.rc),
			Fix:     fixHint,
			AutoFix: fix,
		})
	}

	if name == "bash" {
		preexecPath := filepath.Join(model.GetHooksFolderPath(), "bash-preexec.sh")
		if _, err := os.Stat(preexecPath); err != nil {
			results = append(results, doctorResult{
				ID:      "hooks.bash_preexec",
				Status:  doctorFail,
				Message: fmt.Sprintf("%s is missing; bash needs it to capture commands.", preexecPath),
				Fix:     fixHint,
				AutoFix: fix,
			})
		}
	}
	return results
}

// --- Claude Code --------------------------------------------------------------

func doctorClaudeDetected() bool {
	if _, err := doctorLookPath("claude"); err == nil {
		return true
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{".claude", ".claude/local/claude", ".local/bin/claude"} {
		if _, err := os.Stat(filepath.Join(home, p)); err == nil {
			return true
		}
	}
	return false
}

func doctorCheckClaude(env *doctorEnv) []doctorResult {
	if !doctorClaudeDetected() {
		return []doctorResult{{ID: "claude.detected", Status: doctorSkip, Message: "Claude Code wasn't found; skipped its checks."}}
	}

	svc := model.NewClaudeSettingsAICodeOtelEnvService()
	fix := &doctorFix{
		Key:   "claude.install",
		Label: "Set up Claude Code to report usage (shelltime cc install)",
		Run:   doctorRunCCInstall,
	}
	fixHint := "Run `shelltime cc install`, then restart Claude Code."

	var results []doctorResult
	if err := svc.Check(); err != nil && strings.Contains(err.Error(), "failed to parse") {
		results = append(results, doctorResult{
			ID:      "claude.otel",
			Status:  doctorFail,
			Message: fmt.Sprintf("%s isn't valid JSON, so Claude Code usage isn't reported: %v", svc.SettingsPath(), errors.Unwrap(err)),
			Fix:     fmt.Sprintf("Fix the JSON in %s, then run `shelltime cc install`.", svc.SettingsPath()),
		})
	} else if err != nil {
		results = append(results, doctorResult{
			ID:      "claude.otel",
			Status:  doctorFail,
			Message: "Claude Code isn't set up to report usage to shelltime, so your Claude Code sessions won't show up.",
			Fix:     fixHint,
			AutoFix: fix,
		})
	} else {
		env.claudeOtel = true
		results = append(results, doctorResult{ID: "claude.otel", Status: doctorOK, Message: fmt.Sprintf("Claude Code reports usage to shelltime (%s).", svc.SettingsPath())})

		// Settings written by an older `cc install` lack the newer keys (tool details,
		// assistant responses, delta temporality, traces, ...).
		if missing, err := svc.MissingManagedKeys(); err == nil && len(missing) > 0 {
			results = append(results, doctorResult{
				ID:      "claude.otel_keys",
				Status:  doctorWarn,
				Message: fmt.Sprintf("Claude Code's shelltime OTEL config is out of date (missing %s), so some session details aren't reported.", strings.Join(missing, ", ")),
				Fix:     "Run `shelltime cc install` again, then restart Claude Code.",
				AutoFix: fix,
			})
		}
	}

	var legacyShells []string
	for _, legacy := range legacyAICodeOtelEnvServices() {
		if legacy.Check() == nil {
			legacyShells = append(legacyShells, legacy.ShellName())
		}
	}
	if len(legacyShells) > 0 {
		results = append(results, doctorResult{
			ID:      "claude.legacy_env",
			Status:  doctorWarn,
			Message: fmt.Sprintf("Your %s config still has the old shelltime OTEL block, which can override ~/.claude/settings.json.", strings.Join(legacyShells, ", ")),
			Fix:     "Run `shelltime cc install` to remove it.",
			AutoFix: fix,
		})
	}

	statusLineFix := fmt.Sprintf(`Add "statusLine": {"type": "command", "command": "%s"} to %s.`, doctorStatusLineCommand, svc.SettingsPath())
	switch cmd, err := svc.StatusLineCommand(); {
	case err != nil:
		results = append(results, doctorResult{ID: "claude.statusline", Status: doctorSkip, Message: fmt.Sprintf("Couldn't read the statusline setting: %v", err)})
	case strings.Contains(cmd, doctorStatusLineCommand):
		results = append(results, doctorResult{ID: "claude.statusline", Status: doctorOK, Message: "The shelltime statusline is on in Claude Code."})
	case cmd != "":
		results = append(results, doctorResult{
			ID:      "claude.statusline",
			Status:  doctorInfo,
			Message: fmt.Sprintf("Claude Code uses a different statusline (%s).", cmd),
			Fix:     fmt.Sprintf(`To show shelltime's cost and quota instead, set statusLine.command to "%s" in %s.`, doctorStatusLineCommand, svc.SettingsPath()),
		})
	default:
		results = append(results, doctorResult{
			ID:      "claude.statusline",
			Status:  doctorInfo,
			Message: "The shelltime statusline isn't on (optional: shows cost and quota inside Claude Code).",
			Fix:     statusLineFix,
		})
	}
	return results
}

// --- Codex --------------------------------------------------------------------

func doctorCodexDetected() bool {
	if _, err := doctorLookPath("codex"); err == nil {
		return true
	}
	home, _ := os.UserHomeDir()
	_, err := os.Stat(filepath.Join(home, ".codex"))
	return err == nil
}

func doctorCheckCodex(env *doctorEnv) []doctorResult {
	if !doctorCodexDetected() {
		return []doctorResult{{ID: "codex.detected", Status: doctorSkip, Message: "Codex wasn't found; skipped its checks."}}
	}

	fix := &doctorFix{
		Key:   "codex.install",
		Label: "Set up Codex to report usage (shelltime codex install)",
		Run:   doctorRunCodexInstall,
	}
	fixHint := "Run `shelltime codex install`, then restart Codex."

	result := doctorResult{ID: "codex.otel"}
	switch endpoint, err := model.NewCodexOtelConfigService().Endpoint(); {
	case err != nil:
		result.Status = doctorFail
		result.Message = fmt.Sprintf("~/.codex/config.toml can't be read, so Codex usage isn't reported: %v", err)
		result.Fix = "Fix the TOML syntax in ~/.codex/config.toml, then run `shelltime codex install`."
	case endpoint == "":
		result.Status = doctorFail
		result.Message = "Codex isn't set up to report usage to shelltime, so your Codex sessions won't show up."
		result.Fix = fixHint
		result.AutoFix = fix
	case endpoint != model.AICodeOtelEndpoint:
		result.Status = doctorFail
		result.Message = fmt.Sprintf("Codex sends usage to %s instead of shelltime's receiver (%s).", endpoint, model.AICodeOtelEndpoint)
		result.Fix = fixHint
		result.AutoFix = fix
	default:
		env.codexOtel = true
		result.Status = doctorOK
		result.Message = "Codex reports usage to shelltime."
	}
	results := []doctorResult{result}

	// A config written by an older `codex install` lacks a managed flag (log_guardian_assessments, ...).
	if env.codexOtel {
		if missing, err := model.NewCodexOtelConfigService().MissingManagedKeys(); err == nil && len(missing) > 0 {
			effect := "some session details aren't reported"
			if len(missing) == 1 && missing[0] == "log_sse_deltas" {
				// Nothing is lost: the daemon drops the per-chunk events Codex keeps sending.
				effect = "Codex still sends an event for every streamed chunk"
			}
			results = append(results, doctorResult{
				ID:      "codex.otel_keys",
				Status:  doctorWarn,
				Message: fmt.Sprintf("Codex's shelltime OTEL config is out of date (missing otel.%s), so %s.", strings.Join(missing, ", otel."), effect),
				Fix:     "Run `shelltime codex install` again, then restart Codex.",
				AutoFix: fix,
			})
		}
	}

	if ok, _ := doctorCodexInstallationStatus(); !ok {
		results = append(results, doctorResult{
			ID:      "codex.auth",
			Status:  doctorInfo,
			Message: "Codex isn't signed in (no ~/.codex/auth.json), so your Codex usage limits can't be synced.",
			Fix:     "Run `codex login`.",
		})
	}
	return results
}

// --- Cursor and Antigravity ---------------------------------------------------

// doctorAgentHooks describes one agent whose hooks ShellTime installs, for doctorCheckAgentHooks.
type doctorAgentHooks struct {
	id      string // result id prefix
	name    string // the agent, as the report names it
	command string // the install command
	hooks   agentHooks
	fix     *doctorFix
}

func doctorCheckCursor(env *doctorEnv) []doctorResult {
	hasHooks := cursorHooksDetected(doctorLookPath)
	hasTUI := grokTUIDetected(doctorLookPath)
	if !hasHooks && !hasTUI {
		return []doctorResult{{ID: "cursor.detected", Status: doctorSkip, Message: "Grok Build wasn't found; skipped its checks."}}
	}

	var results []doctorResult
	if hasTUI {
		results = append(results, doctorCheckGrokOtel(env)...)
	}
	if hasHooks {
		results = append(results, doctorCheckAgentHooks(doctorAgentHooks{
			id:      "cursor",
			name:    "Grok Build",
			command: "shelltime grok install",
			hooks:   cursorHooks,
			fix: &doctorFix{
				Key:   "cursor.install",
				Label: "Install the Grok Build hooks into this project (shelltime grok install)",
				Run:   doctorRunCursorInstall,
			},
		})...)
	}
	return results
}

func doctorCheckGrokOtel(env *doctorEnv) []doctorResult {
	svc := model.NewGrokOtelConfigService()
	cfgPath := svc.ConfigPath()
	fix := &doctorFix{
		Key:   "grok.otel",
		Label: "Configure Grok Build OTEL (shelltime grok install --otel-only)",
		Run: func(context.Context, *cli.Command) error {
			if err := installGrokOtelConfig(); err != nil {
				return err
			}
			printInstallEnding(grokRestartStep)
			return nil
		},
	}
	fixHint := "Run `shelltime grok install --otel-only`, then restart Grok Build."

	result := doctorResult{ID: "grok.otel"}
	endpoint, err := svc.Endpoint()
	protocol, protoErr := svc.Protocol()
	switch {
	case err != nil:
		result.Status = doctorFail
		result.Message = fmt.Sprintf("%s can't be read, so Grok Build TUI usage isn't reported: %v", cfgPath, err)
		result.Fix = fmt.Sprintf("Fix the TOML syntax in %s, then run `shelltime grok install --otel-only`.", cfgPath)
	case endpoint == "":
		result.Status = doctorFail
		result.Message = "Grok Build Terminal UI isn't set up to report usage to shelltime, so your `grok` CLI sessions won't show up."
		result.Fix = fixHint
		result.AutoFix = fix
	case endpoint != model.AICodeOtelHTTPEndpoint:
		result.Status = doctorFail
		result.Message = fmt.Sprintf("Grok Build sends usage to %s instead of shelltime's HTTP receiver (%s).", endpoint, model.AICodeOtelHTTPEndpoint)
		result.Fix = fixHint
		result.AutoFix = fix
	case protoErr == nil && !model.GrokOtelProtocolServed(protocol):
		result.Status = doctorFail
		result.Message = fmt.Sprintf("Grok Build uses OTEL protocol %q instead of \"http/protobuf\", which shelltime's HTTP receiver expects.", protocol)
		result.Fix = fixHint
		result.AutoFix = fix
	default:
		enabled, checkErr := svc.Check()
		if checkErr != nil {
			result.Status = doctorFail
			result.Message = fmt.Sprintf("%s can't be read, so Grok Build TUI usage isn't reported: %v", cfgPath, checkErr)
			result.Fix = fmt.Sprintf("Fix %s, then run `shelltime grok install --otel-only`.", cfgPath)
			break
		}
		if !enabled {
			result.Status = doctorFail
			result.Message = "Grok Build points at shelltime, but telemetry.otel_enabled is off, so `grok` CLI sessions aren't reported."
			result.Fix = fixHint
			result.AutoFix = fix
			break
		}
		env.grokOtel = true
		result.Status = doctorOK
		result.Message = "Grok Build Terminal UI reports usage to shelltime."
	}
	results := []doctorResult{result}

	if env.grokOtel {
		if missing, err := svc.MissingManagedKeys(); err == nil && len(missing) > 0 {
			results = append(results, doctorResult{
				ID:      "grok.otel_keys",
				Status:  doctorWarn,
				Message: fmt.Sprintf("Grok Build's shelltime OTEL config is out of date (missing telemetry.%s), so some session details aren't reported.", strings.Join(missing, ", telemetry.")),
				Fix:     "Run `shelltime grok install --otel-only` again, then restart Grok Build.",
				AutoFix: fix,
			})
		}
	}
	return results
}

func doctorCheckAntigravity(env *doctorEnv) []doctorResult {
	if !antigravityDetected(doctorLookPath) {
		return []doctorResult{{ID: "antigravity.detected", Status: doctorSkip, Message: "Antigravity wasn't found; skipped its checks."}}
	}
	return doctorCheckAgentHooks(doctorAgentHooks{
		id:      "antigravity",
		name:    "Antigravity",
		command: "shelltime agy install",
		hooks:   antigravityHooks,
		fix: &doctorFix{
			Key:   "antigravity.install",
			Label: "Install the Antigravity hooks into this project (shelltime agy install)",
			Run:   doctorRunAgyInstall,
		},
	})
}

// doctorCheckAgentHooks checks an agent's hooks: the git repository doctor runs in has them for
// every event, or the agent's global hook file records it, the global hooks work, and this
// machine has what they record with. Outside a repository there is no project to check, so
// doctor never offers to write a hook file into whatever folder it was run from.
func doctorCheckAgentHooks(a doctorAgentHooks) []doctorResult {
	if agentHooksGOOS == "windows" {
		return []doctorResult{{ID: a.id + ".hooks", Status: doctorSkip, Message: fmt.Sprintf("%s's hooks need shelltime-daemon, which runs on macOS and Linux only.", a.name)}}
	}
	global := a.hooks.global()
	globalStatus, globalErr := global.Status()
	// Global hooks that are broken (an older version's binary gone) record nothing, so they
	// don't stand in for a project's
	globalRecords := globalErr == nil && globalHooksRecord(globalStatus)

	var results []doctorResult
	projectInstalled := false
	root, err := currentProjectRoot()
	if err == nil {
		if _, statErr := os.Stat(filepath.Join(root, ".git")); statErr != nil {
			err = statErr
		}
	}
	switch {
	case err == nil:
		var project []doctorResult
		project, projectInstalled = doctorCheckProjectHooks(a, a.hooks.project(root), globalRecords)
		results = append(results, project...)
	case !globalRecords:
		results = append(results, doctorResult{
			ID:      a.id + ".hooks",
			Status:  doctorSkip,
			Message: fmt.Sprintf("%s's hooks are installed into each project, or with `%s --global` into every folder on this machine; run `shelltime doctor` in a project's repository to check a project's.", a.name, a.command),
		})
	}
	results = append(results, doctorCheckGlobalHooks(a, global, globalStatus, globalErr)...)
	if projectInstalled || (globalErr == nil && len(globalStatus.GlobalEvents) > 0) {
		results = append(results, doctorCheckHookTools(a)...)
	}
	return results
}

// doctorCheckProjectHooks checks the hook file of the project doctor runs in, and reports
// whether it has ShellTime hooks. A project without them is recorded all the same while the
// agent's global hooks record (globalRecords), so it is only a note then: only the agent's cloud
// runs need the project's own.
func doctorCheckProjectHooks(a doctorAgentHooks, file agentHooksFile, globalRecords bool) ([]doctorResult, bool) {
	fixHint := fmt.Sprintf("Run `%s` in this repository, commit %s, then restart %s.", a.command, file.Path(), a.name)
	status, err := file.Status()
	switch {
	case errors.Is(err, model.ErrHookFileInvalid):
		return []doctorResult{{
			ID:      a.id + ".hooks",
			Status:  doctorFail,
			Message: fmt.Sprintf("%s can't be read, so %s activity in this project isn't reported: %v", file.Path(), a.name, err),
			Fix:     fmt.Sprintf("Fix the JSON in %s (no comments, trailing commas or byte order mark), then run `%s`.", file.Path(), a.command),
		}}, false
	case err != nil:
		return []doctorResult{{ID: a.id + ".hooks", Status: doctorSkip, Message: fmt.Sprintf("Couldn't read %s: %v", file.Path(), err)}}, false
	case !status.Installed && globalRecords:
		return []doctorResult{{
			ID:      a.id + ".hooks",
			Status:  doctorInfo,
			Message: fmt.Sprintf("This project has no ShellTime hooks of its own; your global hooks record %s in it.", a.name),
			Fix:     a.hooks.cloud,
		}}, false
	case !status.Installed:
		return []doctorResult{{
			ID:      a.id + ".hooks",
			Status:  doctorWarn,
			Message: fmt.Sprintf("This project has no ShellTime hooks for %s, so your %s sessions in it won't show up.", a.name, a.name),
			Fix:     fmt.Sprintf("%s Or run `%s --global` to record %s in every folder on this machine.", fixHint, a.command, a.name),
			AutoFix: a.fix,
		}}, false
	}

	results := []doctorResult{{ID: a.id + ".hooks", Status: doctorOK, Message: fmt.Sprintf("This project's ShellTime hooks for %s are installed (%s).", a.name, file.Path())}}
	if len(status.MissingEvents) > 0 {
		results = append(results, doctorResult{
			ID:      a.id + ".hook_events",
			Status:  doctorWarn,
			Message: fmt.Sprintf("This project's ShellTime hooks for %s are out of date (missing %s), so some session details aren't reported.", a.name, strings.Join(status.MissingEvents, ", ")),
			Fix:     fixHint,
			AutoFix: a.fix,
		})
	}
	return results, true
}

// doctorCheckHookTools checks that the hook commands find shelltime and shelltime-daemon, which
// they record with.
func doctorCheckHookTools(a doctorAgentHooks) []doctorResult {
	var missing []string
	for _, bin := range []string{model.ProjectHookCLI, model.ProjectHookDaemon} {
		if !projectHookToolFound(bin) {
			missing = append(missing, bin)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return []doctorResult{{
		ID:      a.id + ".hook_tools",
		Status:  doctorWarn,
		Message: fmt.Sprintf("The %s hooks find %s neither on PATH nor in ~/.shelltime/bin, /opt/homebrew/bin or /usr/local/bin, so they skip every event on this machine.", a.name, joinWithAnd(missing)),
		Fix:     "Reinstall ShellTime, or add the folder that holds shelltime and shelltime-daemon to PATH.",
	}}
}

// projectHookToolFound reports whether a project hook command finds bin: on PATH, or in one of
// the folders the command adds to it (model.ProjectHookSearchDirs).
func projectHookToolFound(bin string) bool {
	if _, err := doctorLookPath(bin); err == nil {
		return true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	for _, dir := range doctorHookSearchDirs(home) {
		info, err := os.Stat(filepath.Join(dir, bin))
		if err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

// doctorCheckGlobalHooks checks the ShellTime hooks in the agent's user-level hook file, which
// the agent runs in every folder (status and err are its Status). `install --global` writes
// self-contained commands, like a project's; older versions wrote the binary's absolute path,
// which fails every event once that binary is gone. Any other ShellTime command there (a
// project's, copied) records too, but next to a project's hooks, which leave events only to the
// global ones, so those count events twice.
func doctorCheckGlobalHooks(a doctorAgentHooks, file agentHooksFile, status model.AgentHooksStatus, err error) []doctorResult {
	id := a.id + ".global_hooks"
	if err != nil {
		// A missing file is no error. A file ShellTime can't parse is reported only when
		// ShellTime hooks are in it, which can then be neither checked nor removed; the rest of
		// such a file is the user's own business
		if data, readErr := os.ReadFile(file.Path()); readErr != nil || !errors.Is(err, model.ErrHookFileInvalid) ||
			!strings.Contains(string(data), model.HookIngestSubcommand) {
			return nil
		}
		return []doctorResult{{
			ID:      id,
			Status:  doctorWarn,
			Message: fmt.Sprintf("ShellTime can't check or update its hooks in %s: %v", file.Path(), err),
			Fix:     fmt.Sprintf("Fix %s as the error says, or delete its ShellTime hooks by hand.", file.Path()),
		}}
	}
	if !status.Installed {
		return nil
	}
	rewrite := &doctorFix{
		Key:   id,
		Label: fmt.Sprintf("Rewrite the ShellTime hooks in %s (%s --global)", file.Path(), a.command),
		Run: func(context.Context, *cli.Command) error {
			if err := installAgentHooks(a.hooks, true); err != nil {
				return err
			}
			printInstallEnding(fmt.Sprintf("Restart %s if it's open.", a.hooks.name), a.hooks.cloudStep(true))
			return nil
		},
	}
	rewriteHint := fmt.Sprintf("Run `%s --global` to rewrite them, or `%s --global` to remove them.", a.command, uninstallCommand(a.hooks))

	legacy, other := false, false
	for _, event := range slices.Sorted(maps.Keys(status.EventBinaries)) {
		if slices.Contains(status.GlobalEvents, event) {
			continue
		}
		for _, bin := range status.EventBinaries[event] {
			if !filepath.IsAbs(bin) {
				other = true
				continue
			}
			legacy = true
			var problem string
			switch info, err := os.Stat(bin); {
			case err != nil:
				problem = "doesn't exist"
			case info.IsDir():
				problem = "is a folder"
			case runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0:
				problem = "isn't executable"
			default:
				continue
			}
			return []doctorResult{{
				ID:      id,
				Status:  doctorFail,
				Message: fmt.Sprintf("The ShellTime hooks an older version put in %s run %s, which %s, so %s reports a failed hook on every event.", file.Path(), bin, problem, a.name),
				Fix:     rewriteHint,
				AutoFix: rewrite,
			}}
		}
	}
	if other {
		return []doctorResult{{
			ID:      id,
			Status:  doctorWarn,
			Message: fmt.Sprintf("%s holds ShellTime hooks `%s --global` didn't write (a project's, copied there?), so %s events in projects with hooks of their own are counted twice.", file.Path(), a.command, a.name),
			Fix:     rewriteHint,
			AutoFix: rewrite,
		}}
	}
	if legacy && len(status.GlobalEvents) == 0 {
		return []doctorResult{{
			ID:      id,
			Status:  doctorInfo,
			Message: fmt.Sprintf("The ShellTime hooks an older version put in %s record %s in every folder; they fail once that shelltime binary moves. `%s --global` rewrites them to find it wherever it is.", file.Path(), a.name, a.command),
		}}
	}

	results := []doctorResult{{
		ID:      id,
		Status:  doctorOK,
		Message: fmt.Sprintf("Your global ShellTime hooks for %s are installed (%s); they record %s in every folder on this machine.", a.name, file.Path(), a.name),
	}}
	if len(status.MissingEvents) > 0 {
		results = append(results, doctorResult{
			ID:      a.id + ".global_hook_events",
			Status:  doctorWarn,
			Message: fmt.Sprintf("Your global ShellTime hooks for %s are out of date (missing %s), so some session details aren't reported.", a.name, strings.Join(status.MissingEvents, ", ")),
			Fix:     fmt.Sprintf("Run `%s --global`, then restart %s.", a.command, a.name),
			AutoFix: rewrite,
		})
	}
	return results
}

// --- AI usage receiver --------------------------------------------------------

func doctorCheckOtelReceiver(env *doctorEnv) []doctorResult {
	var grpcTools []string
	if env.claudeOtel {
		grpcTools = append(grpcTools, "Claude Code")
	}
	if env.codexOtel {
		grpcTools = append(grpcTools, "Codex")
	}
	tools := append([]string(nil), grpcTools...)
	if env.grokOtel {
		tools = append(tools, "Grok Build")
	}
	if len(tools) == 0 {
		return []doctorResult{{ID: "otel.enabled", Status: doctorSkip, Message: "No AI coding tool is set up to report usage; skipped."}}
	}
	if env.cfgErr != nil {
		return env.skipWithoutConfig("otel.enabled")
	}
	toolNames := joinWithAnd(tools)
	sends := "sends"
	if len(tools) > 1 {
		sends = "send"
	}
	configFile := env.configFileHint()

	otelCfg := env.cfg.AICodeOtel
	if otelCfg == nil || otelCfg.Enabled == nil || !*otelCfg.Enabled {
		// Grok Build sends to the HTTP receiver, the other tools to the gRPC one
		var endpoints []string
		if len(grpcTools) > 0 {
			endpoints = append(endpoints, model.AICodeOtelEndpoint)
		}
		if env.grokOtel {
			endpoints = append(endpoints, model.AICodeOtelHTTPEndpoint)
		}
		return []doctorResult{{
			ID:      "otel.enabled",
			Status:  doctorFail,
			Message: fmt.Sprintf("%s %s usage to %s, but the daemon's receiver is turned off, so that usage is dropped.", toolNames, sends, joinWithAnd(endpoints)),
			Fix:     fmt.Sprintf("Set `aiCodeOtel.enabled: true` in %s, then run `shelltime daemon reinstall`.", configFile),
		}}
	}
	results := []doctorResult{{ID: "otel.enabled", Status: doctorOK, Message: "The daemon's AI usage receiver is enabled."}}

	if len(grpcTools) > 0 {
		grpcToolNames := joinWithAnd(grpcTools)
		grpcSends := "sends"
		if len(grpcTools) > 1 {
			grpcSends = "send"
		}
		port := otelCfg.GRPCPort
		if port == 0 {
			port = model.DefaultAICodeOtelGRPCPort
		}
		if port != model.DefaultAICodeOtelGRPCPort {
			results = append(results, doctorResult{
				ID:      "otel.port",
				Status:  doctorFail,
				Message: fmt.Sprintf("The receiver listens on port %d, but %s %s to port %d, so that usage is dropped.", port, grpcToolNames, grpcSends, model.DefaultAICodeOtelGRPCPort),
				Fix:     fmt.Sprintf("Remove `aiCodeOtel.grpcPort` from %s (or set it to %d), then run `shelltime daemon reinstall`.", configFile, model.DefaultAICodeOtelGRPCPort),
			})
		} else if env.daemonStatus == nil {
			results = append(results, doctorResult{ID: "otel.listening", Status: doctorSkip, Message: "Skipped: the daemon isn't running (see Daemon)."})
		} else if conn, err := doctorDialTCP("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err != nil {
			results = append(results, doctorResult{
				ID:      "otel.listening",
				Status:  doctorFail,
				Message: fmt.Sprintf("The daemon is running, but nothing is listening on port %d, so %s usage is dropped. The receiver may have been enabled after the daemon started, or another program holds the port.", port, grpcToolNames),
				Fix:     fmt.Sprintf("Run `shelltime daemon reinstall`. If that doesn't help, check what uses the port with `lsof -i :%d`.", port),
				AutoFix: doctorDaemonInstallFix(env),
			})
		} else {
			conn.Close()
			results = append(results, doctorResult{ID: "otel.listening", Status: doctorOK, Message: fmt.Sprintf("The receiver is listening on port %d.", port)})
		}
	}

	if env.grokOtel {
		httpPort := otelCfg.HTTPPort
		if httpPort == 0 {
			httpPort = model.DefaultAICodeOtelHTTPPort
		}
		if httpPort != model.DefaultAICodeOtelHTTPPort {
			results = append(results, doctorResult{
				ID:      "otel.http_port",
				Status:  doctorFail,
				Message: fmt.Sprintf("The HTTP receiver listens on port %d, but Grok Build sends to port %d, so that usage is dropped.", httpPort, model.DefaultAICodeOtelHTTPPort),
				Fix:     fmt.Sprintf("Remove `aiCodeOtel.httpPort` from %s (or set it to %d), then run `shelltime daemon reinstall`.", configFile, model.DefaultAICodeOtelHTTPPort),
			})
		} else if env.daemonStatus == nil {
			results = append(results, doctorResult{ID: "otel.http_listening", Status: doctorSkip, Message: "Skipped: the daemon isn't running (see Daemon)."})
		} else if conn, err := doctorDialTCP("tcp", fmt.Sprintf("127.0.0.1:%d", httpPort), time.Second); err != nil {
			results = append(results, doctorResult{
				ID:      "otel.http_listening",
				Status:  doctorFail,
				Message: fmt.Sprintf("The daemon is running, but nothing is listening on HTTP port %d, so Grok Build usage is dropped. The receiver may have been enabled after the daemon started, or another program holds the port.", httpPort),
				Fix:     fmt.Sprintf("Run `shelltime daemon reinstall`. If that doesn't help, check what uses the port with `lsof -i :%d`.", httpPort),
				AutoFix: doctorDaemonInstallFix(env),
			})
		} else {
			conn.Close()
			results = append(results, doctorResult{ID: "otel.http_listening", Status: doctorOK, Message: fmt.Sprintf("The HTTP receiver is listening on port %d.", httpPort)})
		}
	}

	return results
}

// --- Sync ---------------------------------------------------------------------

func doctorCheckSync(env *doctorEnv) []doctorResult {
	var results []doctorResult

	pendingPath := model.GetSyncPendingFilePath()
	switch pending, err := countNonEmptyLines(pendingPath); {
	case err != nil && !os.IsNotExist(err):
		results = append(results, doctorResult{ID: "sync.pending", Status: doctorSkip, Message: fmt.Sprintf("Couldn't read %s: %v", pendingPath, err)})
	case pending > 0:
		results = append(results, doctorResult{
			ID:      "sync.pending",
			Status:  doctorWarn,
			Message: fmt.Sprintf("%d upload batch(es) failed and are queued in %s; the daemon retries them every hour.", pending, pendingPath),
			Fix:     "Fix any Account, Configuration or Daemon problems above; the queue uploads on its own once the server is reachable.",
		})
	default:
		results = append(results, doctorResult{ID: "sync.pending", Status: doctorOK, Message: "No failed uploads are waiting to be retried."})
	}

	if hookEvents, err := countNonEmptyLines(model.GetAgentHooksPendingFilePath()); err == nil && hookEvents > 0 {
		results = append(results, doctorResult{
			ID:      "sync.agent_hooks",
			Status:  doctorInfo,
			Message: fmt.Sprintf("%d Grok Build or Antigravity hook event(s) are waiting to be sent; the daemon sends them every 30 minutes.", hookEvents),
		})
	}

	if heartbeats, err := countNonEmptyLines(model.GetHeartbeatLogFilePath()); err == nil && heartbeats > 0 {
		results = append(results, doctorResult{
			ID:      "sync.heartbeats",
			Status:  doctorInfo,
			Message: fmt.Sprintf("%d editor heartbeat(s) are waiting to be re-sent; the daemon retries them every 30 minutes.", heartbeats),
		})
	}
	return results
}

// countNonEmptyLines counts lines with any non-whitespace content. It reads in chunks because
// queued sync batches can be far longer than bufio.Scanner's default line limit.
func countNonEmptyLines(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	buf := make([]byte, 64*1024)
	count, inLine := 0, false
	for {
		n, err := f.Read(buf)
		for _, b := range buf[:n] {
			switch b {
			case '\n':
				if inLine {
					count++
				}
				inLine = false
			case ' ', '\t', '\r':
			default:
				inLine = true
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return count, err
		}
	}
	if inLine {
		count++
	}
	return count, nil
}
