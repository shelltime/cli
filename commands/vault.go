package commands

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/term"
)

// ErrVaultFailed is returned by a vault command that didn't do what was
// asked. It has already printed why; main exits with 1 for it, so a script
// reading `$(shelltime vault get NAME --full)` notices.
var ErrVaultFailed = errors.New("vault command failed")

// The terminal and streams the vault commands use; tests replace them.
var (
	vaultStdin            io.Reader = os.Stdin
	vaultStdout           io.Writer = os.Stdout
	vaultStderr           io.Writer = os.Stderr
	vaultStdinIsTerminal            = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	vaultStdoutIsTerminal           = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
	vaultReadHidden                 = func() ([]byte, error) { return term.ReadPassword(int(os.Stdin.Fd())) }
	// vaultStdinIsPiped reports whether stdin is a pipe or a file, which may
	// hold a value (not a terminal, nor /dev/null)
	vaultStdinIsPiped = func() bool {
		st, err := os.Stdin.Stat()
		if err != nil {
			return false
		}
		m := st.Mode()
		return m&(os.ModeNamedPipe|os.ModeSocket) != 0 || m.IsRegular()
	}
)

func vaultFormatFlag() *cli.StringFlag {
	return &cli.StringFlag{
		Name:    "format",
		Aliases: []string{"f"},
		Value:   "table",
		Usage:   "output format (table/json)",
	}
}

var VaultCommand *cli.Command = &cli.Command{
	Name:  "vault",
	Usage: "keep secrets (API keys, tokens) in your ShellTime vault",
	Description: `Secrets are stored encrypted on shelltime.xyz and found by name: letters,
digits and underscores, starting with a letter. Names are kept upper case and
match in any case (api_key is API_KEY). Values are masked unless you ask for
the full one, and every read and change is in the access log (vault logs).
Run a command with secrets as environment variables:
  shelltime vault run --tags prod -- npm start
Hand them to podman containers, read from the vault at each start:
  podman run $(shelltime vault podman-sync --tags prod) my-image
A change or delete keeps what the item held for 90 days: vault history, vault restore.`,
	Commands: []*cli.Command{
		{
			Name:      "ls",
			Aliases:   []string{"list"},
			Usage:     "list vault items, optionally by part of the name and by tags",
			ArgsUsage: "[search]",
			Flags: []cli.Flag{
				&cli.StringFlag{
					Name:    "tags",
					Aliases: []string{"t"},
					Usage:   "only items with every one of these comma separated tags",
				},
				vaultFormatFlag(),
			},
			Action:       commandVaultList,
			StopOnNthArg: flagsEndAtFirstArg,
			OnUsageError: vaultUsageError,
		},
		{
			Name:      "set",
			Usage:     "create a vault item, or update the one with that name",
			ArgsUsage: "[NAME]",
			Description: `Leave out --value to type it hidden, or pipe it in (at most 32 KiB):
  shelltime vault set --name=OPENAI_API_KEY
  pbpaste | shelltime vault set --name=OPENAI_API_KEY
Keep a file (at most 256 KiB) with --file:
  shelltime vault set --name=APNS_KEY --file=AuthKey_ABC123.p8 --tags=ios
A value given with --value stays in your shell's history (ShellTime itself never records it).
On an update, --description and --tags replace what the item has; leave them out to keep it.
Given alone, they change only that and stdin isn't read; --value - reads a value from it too:
  shelltime vault set --name=OPENAI_API_KEY --tags=ai,prod
  pbpaste | shelltime vault set --name=OPENAI_API_KEY --tags=ai,prod --value -`,
			Flags: []cli.Flag{
				&cli.StringFlag{
					Name:    "name",
					Aliases: []string{"n"},
					Usage:   "the item's name: letters, digits and _, kept upper case (API_KEY)",
				},
				&cli.StringFlag{
					Name:  "value",
					Usage: "the secret; - reads it from stdin, and leaving it out prompts for it",
				},
				&cli.StringFlag{
					Name:    "description",
					Aliases: []string{"desc", "d"},
					Usage:   "what the secret is for",
				},
				&cli.StringFlag{
					Name:    "tags",
					Aliases: []string{"t"},
					Usage:   "comma separated tags (aaa,bbb,ccc)",
				},
				&cli.StringFlag{
					Name:  "file",
					Usage: "keep this file instead of a value, at most 256 KiB: a text file (an APNs .p8 key, a .pem, a .env) is kept as text, any other file as its bytes",
				},
				&cli.StringFlag{
					Name:  "content-type",
					Usage: "the file's media type; guessed from its name when left out",
				},
			},
			Action:       commandVaultSet,
			StopOnNthArg: flagsEndAtFirstArg,
			OnUsageError: vaultUsageError,
		},
		{
			Name:      "get",
			Usage:     "show a vault item; its value is masked unless --full",
			ArgsUsage: "NAME",
			Description: `In a terminal it shows the item; piped, it prints the value alone, masked
unless --full (it says so on stderr):
  export OPENAI_API_KEY=$(shelltime vault get OPENAI_API_KEY --full)
A file is saved with -o (a folder keeps its name), or piped with --full
(a binary file, like a .p12, prints as its base64; -o saves its bytes):
  shelltime vault get APNS_KEY -o ./keys/
Every get is recorded in the vault's access log: shelltime vault logs`,
			Flags: []cli.Flag{
				&cli.BoolFlag{
					Name:  "full",
					Usage: "show the real value instead of the masked one",
				},
				&cli.StringFlag{
					Name:    "output",
					Aliases: []string{"o"},
					Usage:   "save the value or the file here (a folder keeps the file's name), readable by you only",
				},
				&cli.BoolFlag{
					Name:  "force",
					Usage: "with --output, replace a file that is there",
				},
				vaultFormatFlag(),
			},
			Action:       commandVaultGet,
			StopOnNthArg: flagsEndAtFirstArg,
			OnUsageError: vaultUsageError,
		},
		{
			Name:      "logs",
			Aliases:   []string{"log", "access"},
			Usage:     "show who read and changed your vault items: where, with what, under which agent",
			ArgsUsage: "[NAME]",
			Flags: []cli.Flag{
				&cli.IntFlag{
					Name:    "limit",
					Aliases: []string{"n"},
					Value:   vaultLogsDefaultLimit,
					Usage:   "how many entries (at most 200)",
				},
				&cli.IntFlag{
					Name:  "before",
					Usage: "entries older than this id, for the next page",
				},
				&cli.StringFlag{
					Name:  "actions",
					Usage: "comma separated actions to show: read, reveal, download, create, update, delete, restore",
				},
				&cli.BoolFlag{
					Name:    "details",
					Aliases: []string{"l"},
					Usage:   "every field of each entry",
				},
				vaultFormatFlag(),
			},
			Action:       commandVaultLogs,
			StopOnNthArg: flagsEndAtFirstArg,
			OnUsageError: vaultUsageError,
		},
		vaultRunCommand,
		vaultExportCommand,
		vaultPodmanSyncCommand,
		vaultPodmanLookupCommand,
		vaultRmCommand,
		vaultHistoryCommand,
		vaultRestoreCommand,
		vaultDeletedCommand,
	},
}

func vaultUsageError(ctx context.Context, _ *cli.Command, err error, _ bool) error {
	return vaultFail(err)
}

// vaultFail prints err and returns ErrVaultFailed.
func vaultFail(err error) error {
	color.Fprintf(vaultStderr, "<red>Error: %s</>\n", err.Error())
	return ErrVaultFailed
}

// vaultListFlags are the comma separated flags: a value ending in a comma
// takes the next argument too.
var vaultListFlags = []string{"tags", "actions"}

// vaultParsedArgs is what vaultParseArgs found: the arguments left, and the
// words a list flag's trailing comma took, by flag (`--tags a, b` took b).
type vaultParsedArgs struct {
	rest   []string
	joined map[string][]string
}

// vaultArgs parses the flags urfave/cli leaves among the arguments (it stops
// at the first argument, so `get NAME --full` would read --full as an
// argument) and returns the arguments left. A --tags or --actions value
// ending in a comma takes the very next argument too, so `--tags a, b` is the
// tags a and b; a flag in between ends it.
func vaultArgs(ctx context.Context, c *cli.Command) ([]string, error) {
	p, err := vaultParseArgs(ctx, c)
	return p.rest, err
}

func vaultParseArgs(ctx context.Context, c *cli.Command) (vaultParsedArgs, error) {
	flags := map[string]cli.Flag{}
	for _, f := range c.Flags {
		for _, n := range f.Names() {
			flags[n] = f
		}
	}
	p := vaultParsedArgs{joined: map[string][]string{}}
	// pending is the list flag whose value ends in a comma, waiting for the
	// next argument; any other argument or flag ends the wait
	pending := ""
	args := vaultRawArgs(ctx, c)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			p.rest = append(p.rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			if pending != "" {
				list := c.String(pending) + a
				if err := c.Set(pending, list); err != nil {
					return p, err
				}
				p.joined[pending] = append(p.joined[pending], a)
				if !strings.HasSuffix(strings.TrimSpace(list), ",") {
					pending = ""
				}
				continue
			}
			p.rest = append(p.rest, a)
			continue
		}
		pending = ""
		name, value, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		f, ok := flags[name]
		if !ok {
			return p, fmt.Errorf("unknown flag: %s", a)
		}
		if _, isBool := f.(*cli.BoolFlag); isBool {
			if !hasValue {
				value = "true"
			}
		} else if !hasValue {
			if i+1 >= len(args) {
				return p, fmt.Errorf("flag needs a value: %s", a)
			}
			i++
			value = args[i]
		}
		canonical := f.Names()[0]
		if err := c.Set(canonical, value); err != nil {
			return p, err
		}
		if slices.Contains(vaultListFlags, canonical) && strings.HasSuffix(strings.TrimSpace(value), ",") {
			pending = canonical
		}
	}
	return p, nil
}

// vaultRawArgs is the command's arguments as typed, the flags urfave/cli
// parsed before the first argument included: only their order tells whether
// a list flag's trailing comma is followed by the next word or by another
// flag. Read again, those flags get the values they already have. Without
// the parent's arguments it is the arguments urfave/cli left, and a trailing
// comma before them takes nothing.
func vaultRawArgs(ctx context.Context, c *cli.Command) []string {
	rest := c.Args().Slice()
	if l := c.Lineage(); len(l) > 1 && l[1] != nil {
		parent := l[1].Args()
		if parent.Present() && c.HasName(parent.First()) {
			raw := parent.Tail()
			if len(raw) >= len(rest) && slices.Equal(raw[len(raw)-len(rest):], rest) {
				return raw
			}
		}
	}
	return rest
}

func vaultEndpoint(ctx context.Context, c *cli.Command) (model.Endpoint, error) {
	cfg, err := configService.ReadConfigFile(ctx)
	if err != nil {
		return model.Endpoint{}, fmt.Errorf("failed to read config: %w", err)
	}
	if cfg.Token == "" {
		return model.Endpoint{}, errors.New("not authenticated. Please run 'shelltime auth' first")
	}
	return model.Endpoint{APIEndpoint: cfg.APIEndpoint, Token: cfg.Token}, nil
}

func vaultCheckFormat(ctx context.Context, c *cli.Command) (string, error) {
	format := c.String("format")
	if format != "table" && format != "json" {
		return "", fmt.Errorf("unsupported format: %s. Use 'table' or 'json'", format)
	}
	return format, nil
}

// vaultName is raw as the server keeps names (trimmed, upper case: api_key
// is API_KEY), or why the server would refuse it, with the name it probably
// meant.
func vaultName(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("a name is required")
	}
	name := model.NormalizeVaultName(raw)
	if model.ValidVaultName(name) {
		return name, nil
	}
	msg := fmt.Sprintf("%q isn't a vault name: use letters, digits and underscores, starting with a letter, no spaces", raw)
	if s := model.SuggestVaultName(raw); s != "" {
		msg += fmt.Sprintf(" (did you mean %s?)", s)
	}
	return "", errors.New(msg)
}

func vaultPrintJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return vaultFail(err)
	}
	return vaultWrite(append(b, '\n'))
}

// vaultWrite writes what a script reads (a value, a file, JSON) to stdout. A
// failed write (a closed pipe) fails the command, so the script sees the
// exit code instead of taking part of it for the whole.
func vaultWrite(b []byte) error {
	if _, err := vaultStdout.Write(b); err != nil {
		return vaultFail(fmt.Errorf("failed to write to stdout: %w", err))
	}
	return nil
}

func vaultTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

func vaultTruncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func commandVaultList(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-ls", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	format, err := vaultCheckFormat(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	endpoint, err := vaultEndpoint(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	search := strings.Join(rest, " ")
	tags := model.ParseVaultTags(c.String("tags"))

	items, err := model.ListVault(ctx, endpoint, search, tags)
	if err != nil {
		return vaultFail(err)
	}
	if format == "json" {
		return vaultPrintJSON(items)
	}
	if len(items) == 0 {
		if search == "" && len(tags) == 0 {
			color.Fprintln(vaultStdout, "<yellow>Your vault is empty.</> Add a secret with: shelltime vault set --name=API_KEY")
		} else {
			color.Fprintln(vaultStdout, "<yellow>No vault items match.</>")
		}
		return nil
	}

	w := newTable(vaultStdout)
	w.Header([]string{"NAME", "TYPE", "VALUE", "TAGS", "DESCRIPTION", "UPDATED"})
	for _, it := range items {
		w.Append([]string{
			it.Name,
			vaultKind(it),
			vaultShownValue(it),
			strings.Join(it.Tags, ", "),
			vaultTruncate(it.Description, 40),
			vaultTime(it.UpdatedAt),
		})
	}
	w.Render()
	return nil
}

// vaultSize is a size for people: 257 B, 3.1 KiB.
func vaultSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KiB", float64(n)/1024)
}

func commandVaultGet(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-get", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	format, err := vaultCheckFormat(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	if len(rest) != 1 {
		return vaultFail(errors.New("usage: shelltime vault get NAME [--full]"))
	}
	name, err := vaultName(rest[0])
	if err != nil {
		return vaultFail(err)
	}
	endpoint, err := vaultEndpoint(ctx, c)
	if err != nil {
		return vaultFail(err)
	}

	output := c.String("output")
	full := c.Bool("full") || output != ""
	if c.Bool("force") && output == "" {
		return vaultFail(errors.New("--force goes with --output"))
	}
	if output != "" && c.IsSet("format") {
		return vaultFail(errors.New("--format and --output are one or the other: --output saves the value or the file as it is"))
	}
	if err := vaultCheckOutput(output); err != nil {
		return vaultFail(err)
	}
	item, err := model.GetVaultItem(ctx, endpoint, name, full)
	if err != nil {
		return vaultFail(err)
	}
	if output != "" {
		return vaultSaveOutput(item, output, c.Bool("force"))
	}
	if format == "json" {
		return vaultPrintJSON(item)
	}
	if item.IsFile() && full {
		// Piped: the contents as they are, so `> AuthKey.p8` keeps the file (a
		// .p12 comes as its base64; -o saves its bytes)
		if !vaultStdoutIsTerminal() || strings.HasSuffix(item.Value, "\n") {
			return vaultWrite([]byte(item.Value))
		}
		return vaultWrite([]byte(item.Value + "\n"))
	}
	// Piped or captured: the value alone, for scripts. Without --full that is
	// the masked one, which a script would take for the key: say so
	if !vaultStdoutIsTerminal() {
		if item.Masked {
			hint := "add --full to print the value"
			if item.IsFile() {
				hint = "add --full to print its contents, or save the file with -o PATH"
			}
			color.Fprintf(vaultStderr, "<yellow>%s is masked: %s.</>\n", item.Name, hint)
		}
		return vaultWrite([]byte(item.Value + "\n"))
	}

	// The item, written at once so a failed write fails the command
	var view bytes.Buffer
	color.Fprintf(&view, "<bold>%s</>\n", item.Name)
	if item.IsFile() {
		fmt.Fprintf(&view, "  File:         %s\n", item.FileName)
		fmt.Fprintf(&view, "  Type:         %s\n", item.ContentType)
		fmt.Fprintf(&view, "  Size:         %s\n", vaultSize(item.Size))
	} else {
		fmt.Fprintf(&view, "  Value:        %s\n", item.Value)
	}
	if item.Description != "" {
		fmt.Fprintf(&view, "  Description:  %s\n", item.Description)
	}
	if len(item.Tags) > 0 {
		fmt.Fprintf(&view, "  Tags:         %s\n", strings.Join(item.Tags, ", "))
	}
	fmt.Fprintf(&view, "  Updated:      %s\n", vaultTime(item.UpdatedAt))
	switch {
	case item.IsBinary():
		color.Fprintf(&view, "<gray>Add --full to show its base64, or save the file with: shelltime vault get %s -o PATH</>\n", item.Name)
	case item.IsFile():
		color.Fprintf(&view, "<gray>Add --full to show it, or save it with: shelltime vault get %s -o PATH</>\n", item.Name)
	case item.Masked:
		color.Fprintln(&view, "<gray>Add --full to show the value.</>")
	}
	return vaultWrite(view.Bytes())
}

// vaultSaveOutput writes the item's value or file to path (a folder takes
// the file's name, or the item's name for a value), readable by its owner
// only: a .p12 or .pfx as its bytes. "-" writes it to stdout as it is.
func vaultSaveOutput(item *model.VaultItemWithValue, path string, force bool) error {
	content, err := item.Bytes()
	if err != nil {
		return vaultFail(err)
	}
	if path == "-" {
		return vaultWrite(content)
	}
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		base := item.Name
		if item.IsFile() && item.FileName != "" {
			base = filepath.Base(item.FileName)
		}
		path = filepath.Join(path, base)
	}
	if force {
		err = vaultReplaceFile(path, content)
	} else {
		err = vaultCreateFile(path, content)
	}
	if errors.Is(err, os.ErrExist) {
		return vaultFail(fmt.Errorf("%s is already there: add --force to replace it", path))
	}
	if err != nil {
		return vaultFail(err)
	}
	color.Fprintf(vaultStderr, "<green>✓</> Saved %s to %s (%s)\n", item.Name, path, vaultSize(len(content)))
	return nil
}

// vaultCheckOutput refuses an --output path whose folder isn't there, before
// the item is read: a path ending in a slash is a folder to save into, and
// any other path's parent folder must exist.
func vaultCheckOutput(path string) error {
	if path == "" || path == "-" {
		return nil
	}
	st, err := os.Stat(path)
	if err == nil && st.IsDir() {
		return nil
	}
	dir := filepath.Dir(path)
	if trimmed := strings.TrimRight(path, `/`+string(filepath.Separator)); trimmed != path && trimmed != "" {
		dir = trimmed
	}
	st, err = os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("the folder %s doesn't exist: create it first", dir)
	case err != nil:
		return err
	case !st.IsDir():
		return fmt.Errorf("%s isn't a folder", dir)
	}
	return nil
}

// vaultFileWrite writes a saved item's contents; tests make it fail.
var vaultFileWrite = (*os.File).Write

// vaultCreateFile writes a new file at path, readable by its owner only. It
// never replaces one, and removes what it wrote when the write fails, so a
// second try isn't stopped by half a file.
func vaultCreateFile(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = vaultFileWrite(f, content)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// vaultReplaceFile writes content to a new file next to path, readable by
// its owner only, and renames it over path: whatever mode the old file had,
// the new one is 0600, and a failed write leaves the old one as it was.
func vaultReplaceFile(path string, content []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	err = f.Chmod(0o600)
	if err == nil {
		_, err = vaultFileWrite(f, content)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// errVaultValueTooLong is a value the server would refuse.
var errVaultValueTooLong = fmt.Errorf("the value is longer than %s, the most a vault value holds: keep it as a file with --file (at most %s)",
	vaultSize(model.VaultValueMaxBytes), vaultSize(model.VaultFileMaxBytes))

// vaultCheckValue refuses a value the server would.
func vaultCheckValue(v string) error {
	switch {
	case v == "":
		return errors.New("the value is empty")
	case len(v) > model.VaultValueMaxBytes:
		return errVaultValueTooLong
	}
	return nil
}

// vaultReadStdin reads a value piped in, without the line break that ends it.
// It refuses one longer than the server keeps instead of cutting it short.
func vaultReadStdin() (string, error) {
	// a line break (\r\n) and one byte more than the most
	b, err := io.ReadAll(io.LimitReader(vaultStdin, model.VaultValueMaxBytes+3))
	if err != nil {
		return "", fmt.Errorf("failed to read the value from stdin: %w", err)
	}
	s := string(b)
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
	if len(s) > model.VaultValueMaxBytes {
		return "", errVaultValueTooLong
	}
	return s, nil
}

func vaultPromptValue(name string) (string, error) {
	fmt.Fprintf(vaultStderr, "Value for %s (hidden): ", name)
	b, err := vaultReadHidden()
	fmt.Fprintln(vaultStderr)
	if err != nil {
		return "", fmt.Errorf("failed to read the value: %w", err)
	}
	return string(b), nil
}

// vaultReadFile reads a file to keep, refusing what the server would: a
// text file goes as it is, any other file as its bytes in base64, and a .p12
// or .pfx must be a certificate.
func vaultReadFile(path, contentType string) (*model.VaultFileUpload, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("--file needs a path")
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, fmt.Errorf("%s is a folder: give a file", path)
	}
	tooLarge := func(size int64) error {
		return fmt.Errorf("%s is %s: vault files are at most %s", path, vaultSize(int(size)), vaultSize(model.VaultFileMaxBytes))
	}
	if st.Size() > model.VaultFileMaxBytes {
		return nil, tooLarge(st.Size())
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// The size again as read: the file may have grown since
	content, err := io.ReadAll(io.LimitReader(f, model.VaultFileMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > model.VaultFileMaxBytes {
		if st, err := f.Stat(); err == nil && st.Size() > model.VaultFileMaxBytes {
			return nil, tooLarge(st.Size())
		}
		return nil, fmt.Errorf("%s is larger than vault files can be: they are at most %s", path, vaultSize(model.VaultFileMaxBytes))
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("%s is empty", path)
	}
	upload := &model.VaultFileUpload{
		Name:        filepath.Base(path),
		ContentType: strings.TrimSpace(contentType),
	}
	// A .p12 or .pfx must be a certificate (DER starts with a SEQUENCE)
	if model.VaultFileIsBinary(path) && content[0] != 0x30 {
		return nil, fmt.Errorf("%s isn't a PKCS#12 certificate (.p12, .pfx)", path)
	}
	// Text travels as it is; any other file as its bytes in base64
	if model.VaultFileIsBinary(path) || !model.IsVaultText(content) {
		upload.Encoding = model.VaultEncodingBase64
		upload.Content = base64.StdEncoding.EncodeToString(content)
		return upload, nil
	}
	upload.Encoding = model.VaultEncodingText
	upload.Content = string(content)
	return upload, nil
}

func commandVaultSet(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-set", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	parsed, err := vaultParseArgs(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	rest := parsed.rest
	rawName := strings.TrimSpace(c.String("name"))
	if rawName == "" && len(rest) > 0 {
		rawName, rest = strings.TrimSpace(rest[0]), rest[1:]
	}
	if len(rest) > 0 {
		return vaultFail(fmt.Errorf("unexpected arguments: %s (quote a value or tags that hold spaces)", strings.Join(rest, " ")))
	}
	name, err := vaultName(rawName)
	if err != nil {
		if rawName == "" {
			err = errors.New("a name is required: shelltime vault set --name=API_KEY")
			if f := c.String("file"); f != "" {
				stem := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
				if s := model.SuggestVaultName(stem); s != "" {
					err = fmt.Errorf("a name is required: shelltime vault set --name=%s --file=%s", s, f)
				}
			}
			// `--tags a, API_KEY` reads API_KEY as one more tag
		joined:
			for _, word := range parsed.joined["tags"] {
				for _, tag := range model.ParseVaultTags(word) {
					if model.ValidVaultName(tag) {
						err = fmt.Errorf("%w (%s was read as a tag: a word after a comma in --tags is one more tag, so give the name before --tags or with --name)", err, tag)
						break joined
					}
				}
			}
		}
		return vaultFail(err)
	}

	var req model.VaultSetRequest
	if c.IsSet("description") {
		d := c.String("description")
		req.Description = &d
	}
	if c.IsSet("tags") {
		tags := model.ParseVaultTags(c.String("tags"))
		req.Tags = &tags
	}

	valueFromFlag := false
	if c.IsSet("content-type") && !c.IsSet("file") {
		return vaultFail(errors.New("--content-type goes with --file"))
	}
	switch {
	case c.IsSet("file"):
		if c.IsSet("value") {
			return vaultFail(errors.New("--value and --file are one or the other"))
		}
		file, err := vaultReadFile(c.String("file"), c.String("content-type"))
		if err != nil {
			return vaultFail(err)
		}
		req.File = file
	case c.IsSet("value") && c.String("value") != "-":
		v := c.String("value")
		if err := vaultCheckValue(v); err != nil {
			return vaultFail(err)
		}
		req.Value = &v
		valueFromFlag = true
	case req.Description != nil || req.Tags != nil:
		// Only the description or tags change, unless --value - asks for a value
		// too. stdin isn't read otherwise: one that is never closed (ssh without a
		// terminal, a CI step) would keep the command waiting
		if c.IsSet("value") {
			v, err := vaultReadStdin()
			if err != nil {
				return vaultFail(err)
			}
			if v == "" {
				return vaultFail(errors.New("no value on stdin"))
			}
			req.Value = &v
		} else if vaultStdinIsPiped() {
			color.Fprintln(vaultStderr, "<gray>Only the description and tags change: stdin isn't read. Add --value - to save a value from it too.</>")
		}
	case c.IsSet("value") || !vaultStdinIsTerminal():
		v, err := vaultReadStdin()
		if err != nil {
			return vaultFail(err)
		}
		if v == "" {
			return vaultFail(errors.New("no value on stdin"))
		}
		req.Value = &v
	default:
		v, err := vaultPromptValue(name)
		if err != nil {
			return vaultFail(err)
		}
		if err := vaultCheckValue(v); err != nil {
			return vaultFail(err)
		}
		req.Value = &v
	}

	endpoint, err := vaultEndpoint(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	res, err := model.SetVaultItem(ctx, endpoint, name, req)
	if err != nil {
		return vaultFail(err)
	}

	verb := "Updated"
	if res.Created {
		verb = "Created"
	}
	shown := res.Item.MaskedValue
	if res.Item.IsFile() {
		shown = fmt.Sprintf("file %s (%s, %s)", res.Item.FileName, res.Item.ContentType, vaultSize(res.Item.Size))
	}
	color.Fprintf(vaultStdout, "<green>✓</> %s %s  %s\n", verb, res.Item.Name, shown)
	if valueFromFlag && vaultStdinIsTerminal() {
		color.Fprintln(vaultStderr, "<gray>Tip: the value is in your shell history now. Leave out --value to type it hidden, or pipe it in.</>")
	}
	return nil
}
