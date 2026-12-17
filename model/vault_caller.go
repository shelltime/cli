package model

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/malamtime/cli/agenthook"
)

// The vault records every read and change with who made it
// (docs/vault-api-spec.md in the server repository). The server sees the
// address, the token and the User-Agent; the CLI tells the rest in two
// headers, sent only with vault requests:
//
//   - X-ShellTime-Client: cli/<version>
//   - X-ShellTime-Caller: base64url JSON of what it knows about where it runs:
//     the machine, the OS user, the AI coding agent it runs under, the
//     processes above it, the folder and its repository, the CI run, and the
//     terminal.
//
// Everything is read from the environment, /proc or one `ps`, and git with a
// short timeout, so a vault command stays quick.

const (
	VaultClientHeader = "X-ShellTime-Client"
	VaultCallerHeader = "X-ShellTime-Caller"

	vaultCallerValueMax  = 256
	vaultProcessDepthMax = 8
	vaultProcessTimeout  = 300 * time.Millisecond
	vaultRepoTimeout     = 800 * time.Millisecond
)

// VaultCallerEnv is what CollectVaultCaller reads, so tests give their own.
type VaultCallerEnv struct {
	Getenv    func(string) string
	Hostname  func() (string, error)
	Getwd     func() (string, error)
	OSUser    func() string
	Processes func() []string
	Repo      func(dir string) string
	SysStat   func() SysStat
	IsTTY     func() bool
}

// DefaultVaultCallerEnv reads the real machine.
func DefaultVaultCallerEnv(ctx context.Context) VaultCallerEnv {
	return VaultCallerEnv{
		Getenv:    os.Getenv,
		Hostname:  os.Hostname,
		Getwd:     os.Getwd,
		OSUser:    currentOSUser,
		Processes: processAncestry,
		Repo: func(dir string) string {
			ctx, cancel := context.WithTimeout(ctx, vaultRepoTimeout)
			defer cancel()
			return NewGitRepositoryResolver(0).Resolve(ctx, dir).URL
		},
		SysStat: ReadSysStat,
		IsTTY:   func() bool { return isCharDevice(os.Stdin) },
	}
}

func isCharDevice(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func currentOSUser() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if name := os.Getenv("USER"); name != "" {
		return name
	}
	return os.Getenv("LOGNAME")
}

// VaultClientValue is the X-ShellTime-Client header's value.
func VaultClientValue() string {
	v := strings.TrimSpace(commitID)
	if v == "" {
		v = "dev"
	}
	return "cli/" + v
}

// vaultAgents are the AI coding agents told apart by the processes they run
// the CLI under, by process name.
var vaultAgentProcesses = map[string]string{
	"claude":       "claude_code",
	"codex":        "codex",
	"cursor-agent": "cursor",
	"gemini":       "gemini_cli",
	"agy":          "antigravity",
	"antigravity":  "antigravity",
	"aider":        "aider",
	"opencode":     "opencode",
	"amp":          "amp",
	"goose":        "goose",
	"qwen":         "qwen_code",
	"copilot":      "github_copilot",
	"droid":        "factory_droid",
	"crush":        "crush",
	"kiro-cli":     "kiro",
	"cline":        "cline",
}

// CollectVaultCaller is what the CLI tells the server about where a vault
// request comes from, by key (the server's X-ShellTime-Caller keys; other
// keys are kept as extra).
func CollectVaultCaller(env VaultCallerEnv) map[string]string {
	getenv := env.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	out := map[string]string{}
	set := func(k, v string) {
		if v = clipCallerValue(v, vaultCallerFieldMax(k)); v != "" {
			out[k] = v
		}
	}

	if env.Hostname != nil {
		if h, err := env.Hostname(); err == nil {
			set("hostname", h)
		}
	}
	set("os", runtime.GOOS)
	set("arch", runtime.GOARCH)
	var st SysStat
	if env.SysStat != nil {
		st = env.SysStat()
	}
	set("osVersion", st.OSVersion)
	set("kernel", st.Kernel)
	set("container", st.Container)
	if env.OSUser != nil {
		set("osUser", env.OSUser())
	}

	var procs []string
	if env.Processes != nil {
		procs = env.Processes()
	}
	if len(procs) > 0 {
		set("process", strings.Join(procs, " > "))
	}
	agent, session := detectVaultAgent(getenv, procs)
	set("agent", agent)
	set("agentSession", session)
	switch agent {
	case "claude_code":
		set("agentVersion", getenv("CLAUDE_CODE_VERSION"))
		set("agentEntrypoint", getenv("CLAUDE_CODE_ENTRYPOINT"))
	case "gemini_cli":
		set("agentVersion", getenv("GEMINI_CLI_VERSION"))
	}
	if raw := getenv("AI_AGENT"); raw != "" {
		set("aiAgent", raw)
	}
	if cloud := agenthook.CloudEnvSignal(getenv); cloud != "" {
		set("cloud", cloud)
	}
	set("cloudSession", getenv("CLAUDE_CODE_REMOTE_SESSION_ID"))

	if env.Getwd != nil {
		if wd, err := env.Getwd(); err == nil {
			set("cwd", wd)
			if env.Repo != nil {
				set("repository", env.Repo(wd))
			}
		}
	}

	ci, ciExtra := detectVaultCI(getenv)
	set("ci", ci)
	for k, v := range ciExtra {
		set(k, v)
	}

	set("terminal", detectTerminal(getenv))
	if sh := getenv("SHELL"); sh != "" {
		set("shell", filepath.Base(sh))
	}
	switch {
	case getenv("TMUX") != "":
		set("multiplexer", "tmux")
	case getenv("ZELLIJ") != "":
		set("multiplexer", "zellij")
	case getenv("STY") != "":
		set("multiplexer", "screen")
	}
	if IsSSHSession(getenv) {
		set("ssh", "true")
		if conn := strings.Fields(getenv("SSH_CONNECTION")); len(conn) > 0 {
			set("sshFrom", conn[0])
		}
	}
	if env.IsTTY != nil && env.IsTTY() {
		set("tty", "true")
	}
	if getenv("SUDO_USER") != "" {
		set("sudoUser", getenv("SUDO_USER"))
	}
	return out
}

// detectVaultAgent names the AI coding agent the CLI runs under and its
// session: what the agent puts in the environment first, then the processes
// above the CLI.
func detectVaultAgent(getenv func(string) string, procs []string) (agent, session string) {
	switch {
	case getenv("CLAUDECODE") != "" || getenv("CLAUDE_CODE_ENTRYPOINT") != "":
		session = getenv("CLAUDE_CODE_SESSION_ID")
		if session == "" {
			session = getenv("CLAUDE_CODE_REMOTE_SESSION_ID")
		}
		return "claude_code", session
	case getenv("CODEX_SANDBOX") != "" || getenv("CODEX_SANDBOX_NETWORK_DISABLED") != "" || getenv("CODEX_THREAD_ID") != "":
		return "codex", getenv("CODEX_THREAD_ID")
	case getenv("CURSOR_AGENT") != "":
		return "cursor", getenv("CURSOR_SESSION_ID")
	case getenv("GEMINI_CLI") != "":
		return "gemini_cli", ""
	case getenv("JULES_SESSION_ID") != "":
		// An Antigravity remote agent's launcher gives every command a new JULES_SESSION_ID:
		// the conversation's session is the VM's, the one its commands are recorded under
		if id, err := AntigravityRemoteSessionID(); err == nil {
			return "antigravity", id
		}
		return "antigravity", getenv("JULES_SESSION_ID")
	case getenv("OPENCODE") != "":
		return "opencode", ""
	}
	for _, proc := range slices.Backward(procs) {
		if a, ok := vaultAgentProcesses[strings.ToLower(proc)]; ok {
			return a, ""
		}
	}
	if agenthook.InAntigravitySandbox(getenv) {
		return "antigravity", ""
	}
	if raw := getenv("AI_AGENT"); raw != "" {
		// A convention some agents follow: <name>_<version>_agent
		name, _, _ := strings.Cut(raw, "_")
		return strings.ReplaceAll(strings.ToLower(name), "-", "_"), ""
	}
	return "", ""
}

// detectVaultCI names the CI service the CLI runs in, with a link to the run
// and what the service tells about it.
func detectVaultCI(getenv func(string) string) (string, map[string]string) {
	extra := map[string]string{}
	switch {
	case getenv("GITHUB_ACTIONS") == "true":
		if server, repo, run := getenv("GITHUB_SERVER_URL"), getenv("GITHUB_REPOSITORY"), getenv("GITHUB_RUN_ID"); server != "" && repo != "" && run != "" {
			extra["ciRunUrl"] = fmt.Sprintf("%s/%s/actions/runs/%s", server, repo, run)
		}
		extra["ciWorkflow"] = getenv("GITHUB_WORKFLOW")
		extra["ciJob"] = getenv("GITHUB_JOB")
		extra["ciActor"] = getenv("GITHUB_ACTOR")
		extra["ciRef"] = getenv("GITHUB_REF")
		extra["ciEvent"] = getenv("GITHUB_EVENT_NAME")
		return "github_actions", extra
	case getenv("GITLAB_CI") == "true":
		extra["ciRunUrl"] = getenv("CI_JOB_URL")
		extra["ciJob"] = getenv("CI_JOB_NAME")
		extra["ciActor"] = getenv("GITLAB_USER_LOGIN")
		extra["ciRef"] = getenv("CI_COMMIT_REF_NAME")
		return "gitlab_ci", extra
	case getenv("BUILDKITE") == "true":
		extra["ciRunUrl"] = getenv("BUILDKITE_BUILD_URL")
		extra["ciJob"] = getenv("BUILDKITE_LABEL")
		return "buildkite", extra
	case getenv("CIRCLECI") == "true":
		extra["ciRunUrl"] = getenv("CIRCLE_BUILD_URL")
		extra["ciJob"] = getenv("CIRCLE_JOB")
		return "circleci", extra
	case getenv("JENKINS_URL") != "":
		extra["ciRunUrl"] = getenv("BUILD_URL")
		extra["ciJob"] = getenv("JOB_NAME")
		return "jenkins", extra
	case getenv("TF_BUILD") == "True" || getenv("TF_BUILD") == "true":
		extra["ciJob"] = getenv("BUILD_DEFINITIONNAME")
		return "azure_pipelines", extra
	case getenv("BITBUCKET_BUILD_NUMBER") != "":
		return "bitbucket_pipelines", extra
	case getenv("TRAVIS") == "true":
		extra["ciRunUrl"] = getenv("TRAVIS_JOB_WEB_URL")
		return "travis_ci", extra
	case getenv("CI") == "true" || getenv("CI") == "1":
		return "ci", extra
	}
	return "", nil
}

func detectTerminal(getenv func(string) string) string {
	term := getenv("TERM_PROGRAM")
	switch {
	case getenv("CURSOR_TRACE_ID") != "":
		return "cursor"
	case term == "vscode":
		return "vscode"
	case term != "":
		return strings.TrimSuffix(term, ".app")
	case getenv("WT_SESSION") != "":
		return "windows_terminal"
	case getenv("TERMINAL_EMULATOR") != "":
		return getenv("TERMINAL_EMULATOR")
	}
	return ""
}

// vaultCallerFieldMax is how long the server keeps a key's value.
func vaultCallerFieldMax(key string) int {
	switch key {
	case "process", "cwd":
		return 1024
	case "repository":
		return 512
	}
	return vaultCallerValueMax
}

func clipCallerValue(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// vaultCallerHeaderMax is the longest X-ShellTime-Caller the server reads.
const vaultCallerHeaderMax = 8 << 10

// vaultCallerDropOrder is which keys go first when the header would be too
// long: the long ones that say the least.
var vaultCallerDropOrder = []string{"kernel", "aiAgent", "ciRef", "process", "cwd", "repository"}

// vaultCallerCoreKeys go last: the machine, the user and the agent.
var vaultCallerCoreKeys = map[string]bool{
	"os": true, "osVersion": true, "arch": true, "hostname": true, "osUser": true, "agent": true, "agentSession": true,
}

// EncodeVaultCaller is the X-ShellTime-Caller header's value: the fields as a
// JSON object in unpadded base64url, keeping under the server's 8 KiB by
// dropping the least useful keys first (vaultCallerDropOrder), then the
// longest of the others, the core keys last.
func EncodeVaultCaller(fields map[string]string) string {
	if len(fields) == 0 {
		return ""
	}
	fields = maps.Clone(fields)
	dropped := 0
	for len(fields) > 0 {
		b, err := json.Marshal(fields)
		if err != nil {
			return ""
		}
		if enc := base64.RawURLEncoding.EncodeToString(b); len(enc) <= vaultCallerHeaderMax {
			return enc
		}
		if dropped < len(vaultCallerDropOrder) {
			delete(fields, vaultCallerDropOrder[dropped])
			dropped++
			continue
		}
		delete(fields, vaultCallerNextDrop(fields))
	}
	return ""
}

// vaultCallerNextDrop is the key to drop once vaultCallerDropOrder is gone:
// the longest that isn't a core key, else the longest; the first by name on
// a tie, so a header is the same every time.
func vaultCallerNextDrop(fields map[string]string) string {
	best := ""
	better := func(k string) bool {
		if best == "" {
			return true
		}
		if vaultCallerCoreKeys[k] != vaultCallerCoreKeys[best] {
			return !vaultCallerCoreKeys[k]
		}
		lk, lb := len(k)+len(fields[k]), len(best)+len(fields[best])
		if lk != lb {
			return lk > lb
		}
		return k < best
	}
	for k := range fields {
		if better(k) {
			best = k
		}
	}
	return best
}

// VaultRequestHeaders are the headers every vault request carries.
func VaultRequestHeaders(ctx context.Context) map[string]string {
	h := map[string]string{VaultClientHeader: VaultClientValue()}
	if caller := EncodeVaultCaller(CollectVaultCaller(DefaultVaultCallerEnv(ctx))); caller != "" {
		h[VaultCallerHeader] = caller
	}
	return h
}

// processAncestry is the names of the processes above this one, outermost
// first, the parent last: [zsh claude node]. Empty where it can't be read
// quickly.
func processAncestry() []string {
	var parentOf func(pid int) (ppid int, name string, ok bool)
	switch runtime.GOOS {
	case "linux":
		parentOf = procParent
	case "darwin", "freebsd", "openbsd", "netbsd":
		table := psTable()
		if table == nil {
			return nil
		}
		parentOf = func(pid int) (int, string, bool) {
			p, ok := table[pid]
			return p.ppid, p.name, ok
		}
	default:
		return nil
	}
	var chain []string
	pid := os.Getppid()
	for depth := 0; depth < vaultProcessDepthMax && pid > 1; depth++ {
		ppid, name, ok := parentOf(pid)
		if !ok {
			break
		}
		chain = append(chain, name)
		pid = ppid
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

// procParent reads a process's parent and name from /proc/<pid>/stat, whose
// name, in parentheses, may itself hold spaces and parentheses.
func procParent(pid int) (int, string, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, "", false
	}
	return parseProcStat(string(b))
}

func parseProcStat(s string) (int, string, bool) {
	open := strings.IndexByte(s, '(')
	end := strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return 0, "", false
	}
	name := s[open+1 : end]
	fields := strings.Fields(s[end+1:])
	if len(fields) < 2 {
		return 0, "", false
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0, "", false
	}
	return ppid, name, true
}

type psEntry struct {
	ppid int
	name string
}

// psTable reads every process's parent and name with one `ps`.
func psTable() map[int]psEntry {
	ctx, cancel := context.WithTimeout(context.Background(), vaultProcessTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil
	}
	return parsePSTable(out)
}

func parsePSTable(out []byte) map[int]psEntry {
	table := map[int]psEntry{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			continue
		}
		// comm is a path on macOS, and may hold spaces
		name := filepath.Base(strings.Join(fields[2:], " "))
		table[pid] = psEntry{ppid: ppid, name: name}
	}
	return table
}
