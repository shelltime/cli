package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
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
			},
			Action:       commandVaultSet,
			OnUsageError: vaultUsageError,
		},
		{
			Name:      "get",
			Usage:     "show a vault item; its value is masked unless --full",
			ArgsUsage: "NAME",
			Description: `In a terminal it shows the item; piped, it prints the value alone:
  export OPENAI_API_KEY=$(shelltime vault get OPENAI_API_KEY --full)`,
			Flags: []cli.Flag{
				&cli.BoolFlag{
					Name:  "full",
					Usage: "show the real value instead of the masked one",
				},
				vaultFormatFlag(),
			},
			Action:       commandVaultGet,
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
	w.Header([]string{"NAME", "VALUE", "TAGS", "DESCRIPTION", "UPDATED"})
	for _, it := range items {
		w.Append([]string{
			it.Name,
			it.MaskedValue,
			strings.Join(it.Tags, ", "),
			vaultTruncate(it.Description, 40),
			vaultTime(it.UpdatedAt),
		})
	}
	w.Render()
	return nil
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

	item, err := model.GetVaultItem(ctx, endpoint, name, c.Bool("full"))
	if err != nil {
		return vaultFail(err)
	}
	if format == "json" {
		return vaultPrintJSON(item)
	}
	// Piped or captured: the value alone, for scripts
	if !vaultStdoutIsTerminal() {
		fmt.Fprintln(vaultStdout, item.Value)
		return nil
	}

	color.Fprintf(vaultStdout, "<bold>%s</>\n", item.Name)
	fmt.Fprintf(vaultStdout, "  Value:        %s\n", item.Value)
	if item.Description != "" {
		fmt.Fprintf(vaultStdout, "  Description:  %s\n", item.Description)
	}
	if len(item.Tags) > 0 {
		fmt.Fprintf(vaultStdout, "  Tags:         %s\n", strings.Join(item.Tags, ", "))
	}
	fmt.Fprintf(vaultStdout, "  Updated:      %s\n", vaultTime(item.UpdatedAt))
	if item.Masked {
		color.Fprintln(vaultStdout, "<gray>Add --full to show the value.</>")
	}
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
	switch {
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
	color.Fprintf(vaultStdout, "<green>✓</> %s %s  %s\n", verb, res.Item.Name, res.Item.MaskedValue)
	if valueFromFlag && vaultStdinIsTerminal() {
		color.Fprintln(vaultStderr, "<gray>Tip: the value is in your shell history now. Leave out --value to type it hidden, or pipe it in.</>")
	}
	return nil
}
