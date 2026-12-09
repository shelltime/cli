package commands

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/olekukonko/tablewriter"
	"github.com/urfave/cli/v2"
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
)

// vaultStdinLimit caps what `set` reads from stdin; the server takes 32 KiB.
const vaultStdinLimit = 1 << 20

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
	Description: `Secrets are stored encrypted on shelltime.xyz and found by name: upper case
letters, digits and underscores, starting with a letter (API_KEY).
Values are masked unless you ask for the full one. Delete items on the web or in the apps.`,
	Subcommands: []*cli.Command{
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
			OnUsageError: vaultUsageError,
		},
		{
			Name:      "set",
			Usage:     "create a vault item, or update the one with that name",
			ArgsUsage: "[NAME]",
			Description: `Leave out --value to type it hidden, or pipe it in:
  shelltime vault set --name=OPENAI_API_KEY --tags=ai,prod
  pbpaste | shelltime vault set --name=OPENAI_API_KEY
Keep a file (at most 256 KiB) with --file:
  shelltime vault set --name=APNS_KEY --file=AuthKey_ABC123.p8 --tags=ios
A value given with --value stays in your shell's history (ShellTime itself never records it).
On an update, --description and --tags replace what the item has; leave them out to keep it.`,
			Flags: []cli.Flag{
				&cli.StringFlag{
					Name:    "name",
					Aliases: []string{"n"},
					Usage:   "the item's name: upper case letters, digits and _ (API_KEY)",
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
					Usage: "keep this file instead of a value, at most 256 KiB: a text file (an APNs .p8 key, a .pem, a .env) or a .p12/.pfx certificate; other binary files aren't kept",
				},
				&cli.StringFlag{
					Name:  "content-type",
					Usage: "the file's media type; guessed from its name when left out",
				},
			},
			Action:       commandVaultSet,
			OnUsageError: vaultUsageError,
		},
		{
			Name:      "get",
			Usage:     "show a vault item; its value is masked unless --full",
			ArgsUsage: "NAME",
			Description: `In a terminal it shows the item; piped, it prints the value alone:
  export OPENAI_API_KEY=$(shelltime vault get OPENAI_API_KEY --full)
A file is saved with -o (a folder keeps its name), or piped with --full
(a .p12 or .pfx prints as its base64; -o saves the certificate itself):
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
					Value:   20,
					Usage:   "how many entries (at most 200)",
				},
				&cli.IntFlag{
					Name:  "before",
					Usage: "entries older than this id, for the next page",
				},
				&cli.StringFlag{
					Name:  "actions",
					Usage: "comma separated actions to show: read, reveal, download, create, update, delete",
				},
				&cli.BoolFlag{
					Name:    "details",
					Aliases: []string{"l"},
					Usage:   "every field of each entry",
				},
				vaultFormatFlag(),
			},
			Action:       commandVaultLogs,
			OnUsageError: vaultUsageError,
		},
	},
}

func vaultUsageError(_ *cli.Context, err error, _ bool) error {
	return vaultFail(err)
}

// vaultFail prints err and returns ErrVaultFailed.
func vaultFail(err error) error {
	color.Fprintf(vaultStderr, "<red>Error: %s</>\n", err.Error())
	return ErrVaultFailed
}

// vaultArgs parses the flags urfave/cli leaves among the arguments (it stops
// at the first argument, so `get NAME --full` would read --full as an
// argument) and returns the arguments left. A --tags value ending in a comma
// takes the next argument too, so `--tags a, b` is the tags a and b.
func vaultArgs(c *cli.Context) ([]string, error) {
	flags := map[string]cli.Flag{}
	for _, f := range c.Command.Flags {
		for _, n := range f.Names() {
			flags[n] = f
		}
	}
	tagsPending := strings.HasSuffix(strings.TrimSpace(c.String("tags")), ",")
	var rest []string
	args := c.Args().Slice()
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			if tagsPending {
				tags := c.String("tags") + a
				if err := c.Set("tags", tags); err != nil {
					return nil, err
				}
				tagsPending = strings.HasSuffix(strings.TrimSpace(tags), ",")
				continue
			}
			rest = append(rest, a)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		f, ok := flags[name]
		if !ok {
			return nil, fmt.Errorf("unknown flag: %s", a)
		}
		if _, isBool := f.(*cli.BoolFlag); isBool {
			if !hasValue {
				value = "true"
			}
		} else if !hasValue {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag needs a value: %s", a)
			}
			i++
			value = args[i]
		}
		canonical := f.Names()[0]
		if err := c.Set(canonical, value); err != nil {
			return nil, err
		}
		if canonical == "tags" {
			tagsPending = strings.HasSuffix(strings.TrimSpace(value), ",")
		}
	}
	return rest, nil
}

func vaultEndpoint(c *cli.Context) (model.Endpoint, error) {
	cfg, err := configService.ReadConfigFile(c.Context)
	if err != nil {
		return model.Endpoint{}, fmt.Errorf("failed to read config: %w", err)
	}
	if cfg.Token == "" {
		return model.Endpoint{}, errors.New("not authenticated. Please run 'shelltime auth' first")
	}
	return model.Endpoint{APIEndpoint: cfg.APIEndpoint, Token: cfg.Token}, nil
}

func vaultCheckFormat(c *cli.Context) (string, error) {
	format := c.String("format")
	if format != "table" && format != "json" {
		return "", fmt.Errorf("unsupported format: %s. Use 'table' or 'json'", format)
	}
	return format, nil
}

// vaultCheckName explains a name the server would refuse, with the name it
// probably meant.
func vaultCheckName(name string) error {
	if name == "" {
		return errors.New("a name is required")
	}
	if model.ValidVaultName(name) {
		return nil
	}
	msg := fmt.Sprintf("%q isn't a vault name: use upper case letters, digits and underscores, starting with a letter, no spaces", name)
	if s := model.SuggestVaultName(name); s != "" {
		msg += fmt.Sprintf(" (did you mean %s?)", s)
	}
	return errors.New(msg)
}

func vaultPrintJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return vaultFail(err)
	}
	fmt.Fprintln(vaultStdout, string(b))
	return nil
}

func vaultTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

func vaultTruncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func commandVaultList(c *cli.Context) error {
	ctx, span := commandTracer.Start(c.Context, "vault-ls", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(c)
	if err != nil {
		return vaultFail(err)
	}
	format, err := vaultCheckFormat(c)
	if err != nil {
		return vaultFail(err)
	}
	endpoint, err := vaultEndpoint(c)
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

	w := tablewriter.NewWriter(vaultStdout)
	w.Header([]string{"NAME", "TYPE", "VALUE", "TAGS", "DESCRIPTION", "UPDATED"})
	for _, it := range items {
		kind, value := "text", it.MaskedValue
		if it.IsFile() {
			kind = "file"
			value = fmt.Sprintf("%s (%s)", vaultTruncate(it.FileName, 32), vaultSize(it.Size))
		}
		w.Append([]string{
			it.Name,
			kind,
			value,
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

func commandVaultGet(c *cli.Context) error {
	ctx, span := commandTracer.Start(c.Context, "vault-get", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(c)
	if err != nil {
		return vaultFail(err)
	}
	format, err := vaultCheckFormat(c)
	if err != nil {
		return vaultFail(err)
	}
	if len(rest) != 1 {
		return vaultFail(errors.New("usage: shelltime vault get NAME [--full]"))
	}
	name := strings.TrimSpace(rest[0])
	if err := vaultCheckName(name); err != nil {
		return vaultFail(err)
	}
	endpoint, err := vaultEndpoint(c)
	if err != nil {
		return vaultFail(err)
	}

	output := c.String("output")
	full := c.Bool("full") || output != ""
	if c.Bool("force") && output == "" {
		return vaultFail(errors.New("--force goes with --output"))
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
		if !vaultStdoutIsTerminal() {
			_, err := io.WriteString(vaultStdout, item.Value)
			return err
		}
		fmt.Fprint(vaultStdout, item.Value)
		if !strings.HasSuffix(item.Value, "\n") {
			fmt.Fprintln(vaultStdout)
		}
		return nil
	}
	// Piped or captured: the value alone, for scripts
	if !vaultStdoutIsTerminal() {
		fmt.Fprintln(vaultStdout, item.Value)
		return nil
	}

	color.Fprintf(vaultStdout, "<bold>%s</>\n", item.Name)
	if item.IsFile() {
		fmt.Fprintf(vaultStdout, "  File:         %s\n", item.FileName)
		fmt.Fprintf(vaultStdout, "  Type:         %s\n", item.ContentType)
		fmt.Fprintf(vaultStdout, "  Size:         %s\n", vaultSize(item.Size))
	} else {
		fmt.Fprintf(vaultStdout, "  Value:        %s\n", item.Value)
	}
	if item.Description != "" {
		fmt.Fprintf(vaultStdout, "  Description:  %s\n", item.Description)
	}
	if len(item.Tags) > 0 {
		fmt.Fprintf(vaultStdout, "  Tags:         %s\n", strings.Join(item.Tags, ", "))
	}
	fmt.Fprintf(vaultStdout, "  Updated:      %s\n", vaultTime(item.UpdatedAt))
	switch {
	case item.IsBinary():
		color.Fprintf(vaultStdout, "<gray>Add --full to show its base64, or save the file with: shelltime vault get %s -o PATH</>\n", item.Name)
	case item.IsFile():
		color.Fprintf(vaultStdout, "<gray>Add --full to show it, or save it with: shelltime vault get %s -o PATH</>\n", item.Name)
	case item.Masked:
		color.Fprintln(vaultStdout, "<gray>Add --full to show the value.</>")
	}
	return nil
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
		_, err := vaultStdout.Write(content)
		return err
	}
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		base := item.Name
		if item.IsFile() && item.FileName != "" {
			base = filepath.Base(item.FileName)
		}
		path = filepath.Join(path, base)
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if errors.Is(err, os.ErrExist) {
		return vaultFail(fmt.Errorf("%s is already there: add --force to replace it", path))
	}
	if err != nil {
		return vaultFail(err)
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		return vaultFail(err)
	}
	if err := f.Close(); err != nil {
		return vaultFail(err)
	}
	color.Fprintf(vaultStderr, "<green>✓</> Saved %s to %s (%s)\n", item.Name, path, vaultSize(len(content)))
	return nil
}

// vaultReadStdin reads a value piped in, without the line break that ends it.
func vaultReadStdin() (string, error) {
	b, err := io.ReadAll(io.LimitReader(vaultStdin, vaultStdinLimit))
	if err != nil {
		return "", fmt.Errorf("failed to read the value from stdin: %w", err)
	}
	s := string(b)
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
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
// .p12 or .pfx goes as its base64, and any other file must be text.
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
	if st.Size() == 0 {
		return nil, fmt.Errorf("%s is empty", path)
	}
	if st.Size() > model.VaultFileMaxBytes {
		return nil, fmt.Errorf("%s is %s: vault files are at most %s", path, vaultSize(int(st.Size())), vaultSize(model.VaultFileMaxBytes))
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	upload := &model.VaultFileUpload{
		Name:        filepath.Base(path),
		ContentType: strings.TrimSpace(contentType),
	}
	// A .p12 or .pfx is the one binary file kept: it travels as base64
	if model.VaultFileIsBinary(path) {
		if content[0] != 0x30 {
			return nil, fmt.Errorf("%s isn't a PKCS#12 certificate (.p12, .pfx)", path)
		}
		upload.Content = base64.StdEncoding.EncodeToString(content)
		return upload, nil
	}
	if !model.IsVaultText(content) {
		return nil, fmt.Errorf("%s isn't a text file: the vault keeps text (UTF-8), like a .p8 key, a .pem or a .env, and .p12 or .pfx certificates", path)
	}
	upload.Content = string(content)
	return upload, nil
}

func commandVaultSet(c *cli.Context) error {
	ctx, span := commandTracer.Start(c.Context, "vault-set", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(c)
	if err != nil {
		return vaultFail(err)
	}
	name := strings.TrimSpace(c.String("name"))
	if name == "" && len(rest) > 0 {
		name, rest = strings.TrimSpace(rest[0]), rest[1:]
	}
	if len(rest) > 0 {
		return vaultFail(fmt.Errorf("unexpected arguments: %s (quote a value or tags that hold spaces)", strings.Join(rest, " ")))
	}
	if err := vaultCheckName(name); err != nil {
		if name == "" {
			err = errors.New("a name is required: shelltime vault set --name=API_KEY")
			if f := c.String("file"); f != "" {
				stem := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
				if s := model.SuggestVaultName(stem); s != "" {
					err = fmt.Errorf("a name is required: shelltime vault set --name=%s --file=%s", s, f)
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
		if v == "" {
			return vaultFail(errors.New("the value is empty"))
		}
		req.Value = &v
		valueFromFlag = true
	case c.IsSet("value") || !vaultStdinIsTerminal():
		v, err := vaultReadStdin()
		if err != nil {
			return vaultFail(err)
		}
		if v != "" {
			req.Value = &v
		} else if c.IsSet("value") || (req.Description == nil && req.Tags == nil) {
			return vaultFail(errors.New("no value on stdin"))
		}
	case req.Description == nil && req.Tags == nil:
		v, err := vaultPromptValue(name)
		if err != nil {
			return vaultFail(err)
		}
		if v == "" {
			return vaultFail(errors.New("the value is empty"))
		}
		req.Value = &v
	}

	endpoint, err := vaultEndpoint(c)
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
