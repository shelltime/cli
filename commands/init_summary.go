package commands

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

// errTokenRejected is init's error for a --token the server doesn't know: nothing would ever
// be uploaded with it.
var errTokenRejected = errors.New("ShellTime doesn't accept this token. Copy a new one from your settings, or run `shelltime init` without --token to sign in with your browser")

// Replaced in tests.
var (
	fetchInitSetup = model.FetchSetupStatus
	// Not commandDaemonInstall, which says the daemon started: init says it once it answers
	initInstallDaemon = daemonInstall
	// initDaemonWait bounds how long init waits for the daemon it started to answer.
	initDaemonWait = 3 * time.Second
)

// initLink prints an address the user can open.
var initLink = color.New(color.FgLightBlue, color.OpUnderscore)

// initAccount is the account this computer is signed in to, as far as the server could be asked.
type initAccount struct {
	config model.ShellTimeConfig
	login  string // "" when the server couldn't be asked
	kept   bool   // the saved sign-in still works, so init didn't sign in again
	// unconfirmed is true for a --token that is saved without the server saying whose it is, for a
	// saved sign-in it answers without saying so, and for a sign-in with the browser or a code,
	// whose token came from the server, once it refuses it
	unconfirmed bool
	// asked is true when the server said whether it has a command from the account
	asked bool
	// lastCommandAt is when the newest one arrived, nil without any
	lastCommandAt *time.Time
}

// initSignIn signs in, or keeps the saved sign-in unless the server refuses it or another was
// asked for (--token, --email, --qrcode): running init again says what works instead of starting
// over. `shelltime auth` signs in to another account.
func initSignIn(ctx context.Context, c *cli.Command, verbose bool) (initAccount, error) {
	if err := checkSignInFlags(c); err != nil {
		return initAccount{}, err
	}
	configDir, err := prepareConfigDir()
	if err != nil {
		return initAccount{}, err
	}
	token, email := c.String("token"), c.String("email")
	if token == "" && email == "" && !c.Bool("qrcode") {
		if account, ok := savedSignIn(ctx); ok {
			return account, nil
		}
	}

	account, asked := initAccount{}, false
	configFile := filepath.Join(configDir, "config.yaml")
	_, statErr := os.Stat(configFile)
	newConfig := errors.Is(statErr, os.ErrNotExist)
	saved, err := configService.ReadConfigFile(ctx, model.WithSkipCache())
	if err == nil && token != "" && email == "" {
		// Asked before it is saved, so a wrong token never replaces a sign-in that works
		account.config, asked = saved, true
		account.config.Token = token
		if err := account.ask(ctx); isTokenRejected(token, err) {
			return initAccount{}, errTokenRejected
		}
	}

	if err := signIn(ctx, c, configDir, verbose); err != nil {
		return initAccount{}, err
	}
	config, err := configService.ReadConfigFile(ctx, model.WithSkipCache())
	if err != nil {
		return initAccount{}, err
	}
	account.config = config
	refused := false
	if !asked {
		// Without an answer init only doesn't say whose account it is
		err := account.ask(ctx)
		refused = isTokenRejected(config.Token, err)
		if token != "" && refused {
			if newConfig {
				// signIn has just made it, to know which server to ask: nothing but the token is in
				// it, and it would hide a config.yml or config.toml that couldn't be read
				_ = os.Remove(configFile)
			}
			return initAccount{}, errTokenRejected
		}
	}
	account.unconfirmed = account.login == "" && (token != "" || refused)
	return account, nil
}

// savedSignIn is the account of the saved token, unless the server refuses it. One the server
// couldn't be asked about is kept too: signing in again needs the server as well. An answer that
// names no account refuses nothing either, so it stays, unconfirmed.
func savedSignIn(ctx context.Context) (initAccount, bool) {
	config, err := configService.ReadConfigFile(ctx, model.WithSkipCache())
	if err != nil || strings.TrimSpace(config.Token) == "" {
		return initAccount{}, false
	}
	account := initAccount{config: config, kept: true}
	if err := account.ask(ctx); err != nil {
		return account, !isTokenRejected(config.Token, err)
	}
	account.unconfirmed = account.login == ""
	return account, true
}

// ask fills in what the server knows about the account.
func (a *initAccount) ask(ctx context.Context) error {
	status, err := fetchInitSetup(ctx, a.config)
	if err != nil {
		return err
	}
	a.login = status.Login
	a.asked = status.Known
	a.lastCommandAt = status.LastCommandAt
	return nil
}

// isTokenRejected reports whether err is the server refusing token, the saved one or --token's. A cloud
// environment adds its token to requests on their way out, which may not have started yet when
// its setup script runs init, so that one is never refused. Only a 401 is the server's word on a
// token: a 403 comes from what is in front of it (a firewall, a company's proxy).
func isTokenRejected(token string, err error) bool {
	if token == "" || token == model.ProxyInjectedToken {
		return false
	}
	status, ok := errors.AsType[*model.HTTPStatusError](err)
	return ok && status.StatusCode == http.StatusUnauthorized
}

func printSignedIn(account initAccount) {
	if account.unconfirmed {
		what := "Token saved, but ShellTime hasn't confirmed it yet"
		if account.kept {
			what = "Your saved sign-in is kept, but ShellTime hasn't confirmed it yet"
		}
		printNotDone(what, "shelltime doctor")
		return
	}
	if account.login == "" && account.kept {
		printNotDone("ShellTime can't be reached now. Your saved sign-in is kept", "shelltime doctor")
		return
	}
	if account.login == "" {
		color.Green.Println("✓ Signed in")
		return
	}
	color.Green.Printf("✓ Signed in as %s\n", account.login)
}

// waitForInitDaemon reports whether the daemon answers on its socket, giving one that was just
// started a moment to open it.
func waitForInitDaemon(socketPath string) bool {
	if socketPath == "" {
		socketPath = model.DefaultSocketPath
	}
	for deadline := time.Now().Add(initDaemonWait); ; time.Sleep(100 * time.Millisecond) {
		if _, _, err := requestDaemonStatus(socketPath, 500*time.Millisecond); err == nil {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
	}
}

// hookAgent is an agent found on this computer that reports through hooks.
type hookAgent struct {
	name      string // as init names it, e.g. Antigravity
	command   string // what connects it in every folder
	connected bool   // its user-level hooks record every folder already
	here      bool   // only the hooks of the repository init runs in record it
}

// hookAgentsFound are the agents on this computer that report through hooks: Antigravity, and
// Grok Build's Agents Window. None on Windows, where their install refuses.
func hookAgentsFound(lookPath func(string) (string, error)) []hookAgent {
	if agentHooksGOOS == "windows" {
		return nil
	}
	var found []hookAgent
	add := func(name string, a agentHooks) {
		status, err := a.global().Status()
		agent := hookAgent{
			name:      name,
			command:   a.command + " --global",
			connected: err == nil && globalHooksRecord(status),
		}
		agent.here = !agent.connected && projectHooksRecord(a)
		found = append(found, agent)
	}
	if cursorHooksDetected(lookPath) {
		name := cursorHooks.name
		// The terminal UI reports on its own, and init says under that name how connecting it went
		if grokTUIDetected(lookPath) {
			name = "Grok Build's Agents Window"
		}
		add(name, cursorHooks)
	}
	if antigravityDetected(lookPath) {
		add(antigravityHooks.name, antigravityHooks)
	}
	return found
}

// projectHooksRecord reports whether the hook file of the repository the working directory is in
// has ShellTime's hooks for an agent.
func projectHooksRecord(a agentHooks) bool {
	root, err := currentProjectRoot()
	if err != nil {
		return false
	}
	status, err := a.project(root).Status()
	return err == nil && status.Installed
}

// initSetup is what init found and connected on this computer.
type initSetup struct {
	shells []string // the shells that have the hook
	// ready is true when this computer was connected before this run: all its shells had the
	// hook, so terminals that are open may be recorded already. One without a shell hook (an AI
	// cloud environment, or a shell ShellTime has no hook for, which init has said by then) goes
	// by its agents, when this run changed none of them
	ready   bool
	agents  []string    // the agents on this computer that are connected
	changed []string    // those whose config this run changed: open sessions don't have it yet
	sends   bool        // this run made an agent, here or not yet, send its content
	missing []hookAgent // those that don't report from every folder
}

func newInitSetup(hooks []model.HookInstallResult, agents []agentSetupStep, hookAgents []hookAgent) initSetup {
	setup := initSetup{ready: true}
	for _, r := range hooks {
		switch r.Status {
		case model.HookInstalled:
			setup.shells = append(setup.shells, r.Shell)
			setup.ready = false
		case model.HookAlreadyInstalled:
			setup.shells = append(setup.shells, r.Shell)
		case model.HookFailed:
			setup.ready = false
		}
	}

	for _, a := range agents {
		setup.sends = setup.sends || (a.err == nil && a.changed)
		if a.err == nil && !a.absent {
			setup.agents = append(setup.agents, a.name)
			if a.changed {
				setup.changed = append(setup.changed, a.name)
			}
		}
	}
	for _, a := range hookAgents {
		if a.connected {
			setup.agents = append(setup.agents, a.name)
		} else {
			setup.missing = append(setup.missing, a)
		}
	}
	if len(setup.shells) == 0 {
		setup.ready = setup.ready && len(setup.agents) > 0 && len(setup.changed) == 0
	}
	return setup
}

// printConnected prints, quiet, one line for the shells and agents that are connected (--verbose
// has each installer's own lines instead). In any case it names the agents to restart, says what
// they send once this run made them, and has a line and the command for each agent that was found
// and doesn't report from every folder.
func printConnected(verbose bool, setup initSetup) {
	indent := ""
	if !verbose {
		indent = "    "
		if connected := slices.Concat(setup.shells, setup.agents); len(connected) > 0 {
			color.Green.Printf("✓ %s connected\n", joinWithAnd(connected))
		}
	}
	switch len(setup.changed) {
	case 0:
	case 1:
		color.Gray.Printf("%sRestart %s if it's open.\n", indent, setup.changed[0])
	default:
		color.Gray.Printf("%sRestart %s if they're open.\n", indent, joinWithAnd(setup.changed))
	}
	if setup.sends {
		color.Gray.Printf("%sCoding agents send prompts, responses and tool details to your account. To send less:\n", indent)
		color.Gray.Printf("%s%s\n", indent, privacyDocsURL)
	}
	for _, a := range setup.missing {
		what := a.name + " found, not connected"
		if a.here {
			what = a.name + " connected in this repository only. For every folder:"
		}
		printNotDone(what, a.command)
	}
}

// printNotDone prints what is left to do and, under it, the command that does it.
func printNotDone(what, command string) {
	color.Yellow.Printf("○ %s\n", what)
	color.Gray.Printf("    %s\n", command)
}

// printNextStep closes an init that finished: the one step left and the page that shows its
// result or, once this computer's commands arrive, when the last one did and the dashboard. With
// nothing connected it links to the steps instead.
func printNextStep(account initAccount, setup initSetup, now time.Time) {
	web := strings.TrimRight(account.config.WebEndpoint, "/")
	setUpBefore := account.kept && setup.ready

	if setUpBefore && account.lastCommandAt != nil {
		// Without a shell hook the account's commands come from its other computers
		hasShells := len(setup.shells) > 0
		ago := now.Sub(*account.lastCommandAt)
		if hasShells {
			// The account's, since the server doesn't say which computer it came from
			color.Normal.Printf("Last command from your account: %s\n", agoText(ago))
		}
		color.Normal.Printf("Your dashboard: %s\n", initLink.Sprint(web))
		if hasShells && ago >= 24*time.Hour {
			printDoctorHint("Expected newer ones?")
		}
		return
	}

	step := ""
	switch {
	case len(setup.shells) > 0:
		step = "Open a new terminal window and run any command."
	case len(setup.agents) > 0:
		step = fmt.Sprintf("Send a prompt to %s.", joinWithOr(setup.agents))
	default:
		// Nothing here reports yet, so nothing will arrive. The lines above say what is missing
		color.Normal.Printf("How to connect this computer: %s\n", initLink.Sprint(web+"/start"))
		return
	}
	// The start page follows an account's first computer; the page of what the step sends shows the
	// next one's
	page := web + "/start"
	if account.lastCommandAt != nil && account.login != "" {
		page = web + "/users/" + url.PathEscape(account.login) + "/commands"
		if len(setup.shells) == 0 {
			page = web + "/users/" + url.PathEscape(account.login) + "/coding-agent"
		}
	}
	color.Bold.Println("One step left:")
	color.Normal.Printf("  %s\n\n", step)
	color.Normal.Printf("See it arrive: %s\n", initLink.Sprint(page))
	if setUpBefore && account.asked {
		printDoctorHint("Still nothing there?")
	}
}

func printDoctorHint(question string) {
	color.Gray.Printf("%s Run `shelltime doctor --fix`.\n", question)
}

// agoText writes how long ago something was, in its largest unit.
func agoText(d time.Duration) string {
	unit := func(n int, name string) string {
		if n == 1 {
			return fmt.Sprintf("1 %s ago", name)
		}
		return fmt.Sprintf("%d %ss ago", n, name)
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return unit(int(d/time.Minute), "minute")
	case d < 24*time.Hour:
		return unit(int(d/time.Hour), "hour")
	default:
		return unit(int(d/(24*time.Hour)), "day")
	}
}
