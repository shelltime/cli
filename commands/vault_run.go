package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v2"
	"go.opentelemetry.io/otel/trace"
)

// `vault run` and `vault export` read many items' values in one request
// (POST /api/v1/vault-values), each recorded as a reveal.

// VaultRunExitError is the exit code of the command `vault run` ran, which
// main exits with.
type VaultRunExitError struct{ Code int }

func (e *VaultRunExitError) Error() string {
	return fmt.Sprintf("the command exited with code %d", e.Code)
}

// vaultPickFlags pick the items run and export read.
func vaultPickFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{
			Name:    "tags",
			Aliases: []string{"t"},
			Usage:   "items with every one of these comma separated tags",
		},
		&cli.StringFlag{
			Name:    "prefix",
			Aliases: []string{"p"},
			Usage:   "items whose name starts with this (APP_)",
		},
		&cli.BoolFlag{
			Name:  "all",
			Usage: "every item in the vault",
		},
	}
}

var vaultRunCommand = &cli.Command{
	Name:      "run",
	Usage:     "run a command with vault items as environment variables",
	ArgsUsage: "[--names A,B] [--tags T] [--prefix P] [--all] [--] COMMAND [ARGS...]",
	Description: `Each item picked is set as an environment variable of its name, over one the
shell already has; nothing is written to disk. Pick by names, tags (every one),
a name prefix, or --all; together they narrow the pick:
  shelltime vault run --names OPENAI_API_KEY,DATABASE_URL -- npm start
  shelltime vault run --tags prod -- ./deploy.sh
A file is set as its contents (a binary one as its base64); with --file-paths
it is written to a private temporary folder, deleted when the command ends, and
the variable is the file's path:
  shelltime vault run --names APNS_KEY --file-paths -- fastlane release
Every value read is recorded in the access log. The command's exit code is
this one's.`,
	Flags: append([]cli.Flag{
		&cli.StringFlag{
			Name:    "names",
			Aliases: []string{"n"},
			Usage:   "comma separated item names (any case)",
		},
		&cli.BoolFlag{
			Name:  "file-paths",
			Usage: "set a file item to the path of a temporary copy instead of its contents",
		},
	}, vaultPickFlags()...),
	Action:       commandVaultRun,
	OnUsageError: vaultUsageError,
}

var vaultExportCommand = &cli.Command{
	Name:      "export",
	Usage:     "print vault items as a .env file, shell exports or JSON",
	ArgsUsage: "[NAME...]",
	Description: `Pick by names, tags (every one), a name prefix, or --all:
  shelltime vault export OPENAI_API_KEY DATABASE_URL -o .env
  eval "$(shelltime vault export --tags dev --format shell)"
  shelltime vault export --prefix APP_ --format json | jq .
--format shell quotes every value exactly; dotenv files have no one standard,
so a value holding both a line break and a quote may read differently between
loaders. A file is its contents (a binary one as its base64). -o writes a file
readable by you only. Every value read is recorded in the access log.`,
	Flags: append([]cli.Flag{
		&cli.StringFlag{
			Name:    "format",
			Aliases: []string{"f"},
			Value:   "dotenv",
			Usage:   "output format (dotenv/shell/json)",
		},
		&cli.StringFlag{
			Name:    "output",
			Aliases: []string{"o"},
			Usage:   "write to this file instead of stdout, readable by you only",
		},
		&cli.BoolFlag{
			Name:  "force",
			Usage: "with --output, replace a file that is there",
		},
	}, vaultPickFlags()...),
	Action:       commandVaultExport,
	OnUsageError: vaultUsageError,
}

// vaultSelection is the pick the flags and names make, as the server takes
// it. It refuses no pick at all, so nothing reads the whole vault by
// accident.
func vaultSelection(c *cli.Context, names []string) (model.VaultSelection, error) {
	var sel model.VaultSelection
	for _, raw := range names {
		for _, n := range model.ParseVaultTags(raw) {
			name, err := vaultName(n)
			if err != nil {
				return sel, err
			}
			sel.Names = append(sel.Names, name)
		}
	}
	sel.Tags = model.ParseVaultTags(c.String("tags"))
	if p := strings.TrimSpace(c.String("prefix")); p != "" {
		sel.Prefix = model.NormalizeVaultName(p)
		if !model.ValidVaultName(sel.Prefix) {
			return sel, fmt.Errorf("%q isn't the start of a vault name: letters, digits and underscores, starting with a letter", p)
		}
	}
	picked := len(sel.Names) > 0 || len(sel.Tags) > 0 || sel.Prefix != ""
	switch {
	case c.Bool("all") && picked:
		return sel, errors.New("--all picks every item: leave out the names, --tags and --prefix, or --all")
	case !c.Bool("all") && !picked:
		return sel, errors.New("pick the items: names, --tags, --prefix, or --all for every item")
	}
	return sel, nil
}

// vaultReadValues reads the picked items' values, failing for a name no
// item has, a value the server couldn't open, or a pick that found nothing.
func vaultReadValues(c *cli.Context, sel model.VaultSelection) ([]model.VaultValue, error) {
	endpoint, err := vaultEndpoint(c)
	if err != nil {
		return nil, err
	}
	values, err := model.RevealVaultValues(c.Context, endpoint, sel)
	if err != nil {
		return nil, err
	}
	if len(values.Missing) > 0 {
		return nil, fmt.Errorf("no vault item is called %s", strings.Join(values.Missing, ", "))
	}
	var broken []string
	for _, v := range values.Items {
		if v.Broken {
			broken = append(broken, v.Name)
		}
	}
	if len(broken) > 0 {
		return nil, fmt.Errorf("the server couldn't open %s", strings.Join(broken, ", "))
	}
	if len(values.Items) == 0 {
		return nil, errors.New("no vault items match")
	}
	return values.Items, nil
}

// vaultForwardedSignals are passed on to the command `vault run` runs. A
// terminal sends Ctrl-C and Ctrl-\ to the command itself, so those are only
// passed on when stdin isn't a terminal.
var vaultForwardedSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}

func commandVaultRun(c *cli.Context) error {
	ctx, span := commandTracer.Start(c.Context, "vault-run", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	c.Context = ctx
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	// The command starts at the first argument: flags after it are its own
	args := c.Args().Slice()
	if len(args) == 0 {
		return vaultFail(errors.New("usage: shelltime vault run --names A,B -- COMMAND [ARGS...]"))
	}
	sel, err := vaultSelection(c, []string{c.String("names")})
	if err != nil {
		return vaultFail(err)
	}
	path, err := exec.LookPath(args[0])
	if err != nil {
		return vaultFail(fmt.Errorf("%s: command not found", args[0]))
	}
	values, err := vaultReadValues(c, sel)
	if err != nil {
		return vaultFail(err)
	}

	env := vaultRunEnv(os.Environ(), values)
	var dir string
	defer func() {
		if dir != "" {
			os.RemoveAll(dir)
		}
	}()
	for _, v := range values {
		value := v.Value
		if v.IsFile() && c.Bool("file-paths") {
			if dir == "" {
				if dir, err = os.MkdirTemp("", "shelltime-vault-"); err != nil {
					return vaultFail(err)
				}
			}
			if value, err = vaultRunFile(dir, v); err != nil {
				return vaultFail(err)
			}
		}
		if strings.ContainsRune(value, 0) {
			return vaultFail(fmt.Errorf("%s holds a NUL byte, which an environment variable can't: use --file-paths, or vault get -o", v.Name))
		}
		env = append(env, v.Name+"="+value)
	}

	cmd := exec.Command(path, args[1:]...)
	cmd.Args[0] = args[0]
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = vaultStdin, vaultStdout, vaultStderr
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, vaultForwardedSignals...)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		return vaultFail(fmt.Errorf("failed to start %s: %w", args[0], err))
	}
	fromTerminal := vaultStdinIsTerminal()
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-signals:
				if fromTerminal && (s == os.Interrupt || s == syscall.SIGQUIT) {
					continue
				}
				_ = cmd.Process.Signal(s)
			case <-done:
				return
			}
		}
	}()
	err = cmd.Wait()
	close(done)
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return vaultFail(err)
	}
	code := exitErr.ExitCode()
	if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		code = 128 + int(ws.Signal())
	}
	if code <= 0 {
		code = 1
	}
	return &VaultRunExitError{Code: code}
}

// vaultRunEnv is the command's environment: the shell's, without the names
// the vault sets, so each name is there once and holds the vault's value
// whatever reads it (libc's getenv takes the first of two).
func vaultRunEnv(environ []string, values []model.VaultValue) []string {
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[vaultEnvKey(v.Name)] = true
	}
	env := make([]string, 0, len(environ)+len(values))
	for _, kv := range environ {
		key, _, _ := strings.Cut(kv, "=")
		if !set[vaultEnvKey(key)] {
			env = append(env, kv)
		}
	}
	return env
}

// vaultEnvKey is how the system compares environment variable names:
// regardless of case on Windows.
func vaultEnvKey(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// vaultRunFile writes a file item into its own folder under dir, readable
// by its owner only, and returns its path.
func vaultRunFile(dir string, v model.VaultValue) (string, error) {
	content, err := v.Bytes()
	if err != nil {
		return "", err
	}
	sub := filepath.Join(dir, v.Name)
	if err := os.Mkdir(sub, 0o700); err != nil {
		return "", err
	}
	base := filepath.Base(v.FileName)
	if base == "." || base == ".." || base == string(filepath.Separator) || base == "" {
		base = v.Name
	}
	path := filepath.Join(sub, base)
	if err := vaultCreateFile(path, content); err != nil {
		return "", err
	}
	return path, nil
}

func commandVaultExport(c *cli.Context) error {
	ctx, span := commandTracer.Start(c.Context, "vault-export", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	c.Context = ctx
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(c)
	if err != nil {
		return vaultFail(err)
	}
	format := c.String("format")
	switch format {
	case "dotenv", "env", "shell", "json":
	default:
		return vaultFail(fmt.Errorf("unsupported format: %s. Use 'dotenv', 'shell' or 'json'", format))
	}
	output := strings.TrimSpace(c.String("output"))
	if c.Bool("force") && output == "" {
		return vaultFail(errors.New("--force goes with --output"))
	}
	if output == "-" {
		// Stdout, as without --output: never a file named "-"
		output = ""
	}
	if output != "" {
		if st, err := os.Stat(output); err == nil && st.IsDir() {
			return vaultFail(fmt.Errorf("%s is a folder: give a file, like %s", output, filepath.Join(output, ".env")))
		}
		if err := vaultCheckOutput(output); err != nil {
			return vaultFail(err)
		}
		if !c.Bool("force") {
			if _, err := os.Lstat(output); err == nil {
				return vaultFail(fmt.Errorf("%s is already there: add --force to replace it", output))
			}
		}
	}
	sel, err := vaultSelection(c, rest)
	if err != nil {
		return vaultFail(err)
	}
	values, err := vaultReadValues(c, sel)
	if err != nil {
		return vaultFail(err)
	}

	var out []byte
	switch format {
	case "json":
		m := make(map[string]string, len(values))
		for _, v := range values {
			m[v.Name] = v.Value
		}
		b, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return vaultFail(err)
		}
		out = append(b, '\n')
	case "shell":
		var b strings.Builder
		for _, v := range values {
			fmt.Fprintf(&b, "export %s=%s\n", v.Name, vaultShellQuote(v.Value))
		}
		out = []byte(b.String())
	default:
		var b strings.Builder
		for _, v := range values {
			fmt.Fprintf(&b, "%s=%s\n", v.Name, vaultDotenvValue(v.Value))
		}
		out = []byte(b.String())
	}

	if output == "" {
		return vaultWrite(out)
	}
	if c.Bool("force") {
		err = vaultReplaceFile(output, out)
	} else {
		err = vaultCreateFile(output, out)
	}
	if errors.Is(err, os.ErrExist) {
		return vaultFail(fmt.Errorf("%s is already there: add --force to replace it", output))
	}
	if err != nil {
		return vaultFail(err)
	}
	color.Fprintf(vaultStderr, "<green>✓</> Wrote %d vault items to %s\n", len(values), output)
	return nil
}

// vaultShellQuote quotes s for a POSIX shell, exactly: single quotes, with
// each single quote closed, escaped and opened again.
func vaultShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// vaultDotenvPlain reports whether s needs no quotes in a .env file.
func vaultDotenvPlain(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("_-.,:/@%+=", r):
		default:
			return false
		}
	}
	return true
}

// vaultDotenvValue writes s for a .env file: as it is when that is safe, in
// single quotes (taken literally by the common loaders) when it has no line
// break or single quote, else in double quotes with \n, \r, \" and \\.
func vaultDotenvValue(s string) string {
	if vaultDotenvPlain(s) {
		return s
	}
	if !strings.ContainsAny(s, "'\n\r") {
		return "'" + s + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`)
	return `"` + r.Replace(s) + `"`
}
