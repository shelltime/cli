package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v2"
	"go.opentelemetry.io/otel/trace"
)

// `vault podman-sync` registers vault items as podman secrets of podman's
// shell driver. Podman keeps only the secret's name and the commands its
// driver runs; the lookup command, `shelltime vault podman-lookup NAME`,
// reads the value from the vault each time podman needs it (an env secret
// at every container start, a mount secret when the container is created).
//
// Podman gives the driver's commands the secret's ID (SECRET_ID), a random
// hex string podman makes, not its name, so each secret's lookup names its
// vault item itself.

// vaultPodmanLabel marks the podman secrets podman-sync made, with the vault
// item's name, so a sync never replaces a secret it didn't make.
const vaultPodmanLabel = "io.shelltime.vault"

// vaultPodmanSecretMaxBytes is podman's limit for a secret's data (it
// refuses 512000 bytes and more).
const vaultPodmanSecretMaxBytes = 512000

// vaultPodman runs podman with args, feeding it stdin, and returns what it
// printed. Tests replace it.
var vaultPodman = func(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	path, err := exec.LookPath("podman")
	if err != nil {
		return nil, errors.New("podman isn't installed, or isn't on PATH")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.Bytes(), &vaultPodmanError{msg: msg, err: err}
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

// vaultPodmanError is podman exiting with an error: what it printed.
type vaultPodmanError struct {
	msg string
	err error
}

func (e *vaultPodmanError) Error() string { return e.msg }
func (e *vaultPodmanError) Unwrap() error { return e.err }

// vaultSelf is the path podman's lookup command runs shelltime by. Tests
// replace it.
var vaultSelf = vaultSelfPath

var vaultPodmanSyncCommand = &cli.Command{
	Name:      "podman-sync",
	Usage:     "register vault items as podman secrets, read from the vault at each container start",
	ArgsUsage: "[NAME...] [--tags T] [--prefix P] [--all]",
	Description: `Registers one podman secret per vault item picked, named like the item, with
podman's shell driver: podman keeps the name and a lookup command, never the
value, and asks shelltime for the value whenever a container needs it. It
prints the --secret flags for podman run:
  podman run $(shelltime vault podman-sync --tags prod) my-image
  podman run $(shelltime vault podman-sync API_KEY DB_URL) my-image
Run it again after adding items; it replaces the secrets it made before, and
never one it didn't. With --type mount the flags mount each secret as a file
at /run/secrets/NAME instead of an environment variable.
Each lookup reads the value from the vault, needs this user's shelltime token
(shelltime auth) and is recorded in the access log as a reveal: one per
secret per container start. The vault allows 60 reads a minute.
A remote podman (podman machine on macOS and Windows, podman --remote) runs
the lookup in its own machine, where shelltime isn't: --store-values creates
plain podman secrets from the values instead, which podman then keeps.`,
	Flags: append([]cli.Flag{
		&cli.StringFlag{
			Name:  "type",
			Value: "env",
			Usage: "how the printed flags hand each secret to the container: env (an environment variable) or mount (a file in /run/secrets)",
		},
		&cli.BoolFlag{
			Name:  "store-values",
			Usage: "create plain podman secrets holding the values, which podman keeps on its disk; for a remote podman (podman machine)",
		},
		&cli.BoolFlag{
			Name:  "force",
			Usage: "replace a podman secret of the same name that podman-sync didn't make",
		},
	}, vaultPickFlags()...),
	Action:       commandVaultPodmanSync,
	OnUsageError: vaultUsageError,
}

// vaultPodmanLookupCommand is the command podman's shell driver runs to read
// a secret. It prints the value exactly, without a line break added.
var vaultPodmanLookupCommand = &cli.Command{
	Name:      "podman-lookup",
	Usage:     "print a vault item's value for podman's shell secret driver",
	ArgsUsage: "NAME",
	Hidden:    true,
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:  "bytes",
			Usage: "print a binary file's bytes instead of its base64",
		},
	},
	Action:       commandVaultPodmanLookup,
	OnUsageError: vaultUsageError,
}

func commandVaultPodmanSync(c *cli.Context) error {
	ctx, span := commandTracer.Start(c.Context, "vault-podman-sync", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	c.Context = ctx
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(c)
	if err != nil {
		return vaultFail(err)
	}
	kind := c.String("type")
	if kind != "env" && kind != "mount" {
		return vaultFail(fmt.Errorf("unsupported type: %s. Use 'env' or 'mount'", kind))
	}
	sel, err := vaultSelection(c, rest)
	if err != nil {
		return vaultFail(err)
	}
	storeValues := c.Bool("store-values")

	// Before reading the vault: is there a podman, and can it run shelltime?
	remote, err := vaultPodmanIsRemote(ctx)
	if err != nil {
		return vaultFail(err)
	}
	if remote && !storeValues {
		return vaultFail(errors.New("this podman is remote (podman machine or --remote): it would run the lookup in its own machine, where shelltime isn't. " +
			"Add --store-values to create podman secrets holding the values instead"))
	}
	var self string
	if !storeValues {
		if self, err = vaultSelf(); err != nil {
			return vaultFail(err)
		}
	}

	endpoint, err := vaultEndpoint(c)
	if err != nil {
		return vaultFail(err)
	}
	items, err := vaultPodmanPick(ctx, endpoint, sel)
	if err != nil {
		return vaultFail(err)
	}
	var values map[string][]byte
	if storeValues {
		if values, err = vaultPodmanValues(c, items, kind); err != nil {
			return vaultFail(err)
		}
	}

	flags := make([]string, 0, len(items))
	for _, it := range items {
		replace, err := vaultPodmanCanReplace(ctx, it.Name, c.Bool("force"))
		if err != nil {
			return vaultFail(err)
		}
		args := []string{"secret", "create"}
		var data []byte
		if storeValues {
			data = values[it.Name]
		} else {
			// The data podman hands the store command, which drops it: the
			// item's name, since podman refuses an empty secret
			data = []byte(it.Name)
			args = append(args, "--driver", "shell")
			for _, opt := range vaultPodmanDriverOpts(self, it.Name, kind) {
				args = append(args, "--driver-opts", opt)
			}
		}
		args = append(args, "--label", vaultPodmanLabel+"="+it.Name)
		if replace {
			args = append(args, "--replace")
		}
		args = append(args, it.Name, "-")
		if _, err := vaultPodman(ctx, data, args...); err != nil {
			return vaultFail(fmt.Errorf("podman couldn't create the secret %s: %w", it.Name, err))
		}
		flags = append(flags, "--secret", vaultPodmanSecretFlag(it.Name, kind))
	}

	how := "read from the vault at each container start"
	if kind == "mount" {
		how = "read from the vault when a container is created"
	}
	if storeValues {
		how = "holding their values (kept by podman)"
	}
	color.Fprintf(vaultStderr, "<green>✓</> Registered %d podman secrets, %s: %s\n", len(items), how, strings.Join(vaultItemNames(items), ", "))
	return vaultWrite([]byte(strings.Join(flags, " ") + "\n"))
}

// vaultPodmanSecretFlag is podman run's --secret value for an item: the
// environment variable of its name, or the file /run/secrets/NAME (podman's
// place for a mounted secret).
func vaultPodmanSecretFlag(name, kind string) string {
	if kind == "mount" {
		return name + ",type=mount"
	}
	return name + ",type=env,target=" + name
}

// vaultPodmanDriverOpts are the shell driver's commands for one item. The
// lookup reads the item; the store drops the data podman hands it (the
// item's name), and list and delete have nothing to do, since nothing is
// stored. Each has a single '=': podman reads a --driver-opts value with
// more than one as comma separated values, quotes and all.
func vaultPodmanDriverOpts(self, name, kind string) []string {
	lookup := "exec " + vaultShellQuote(self) + " vault podman-lookup " + name
	if kind == "mount" {
		lookup += " --bytes"
	}
	return []string{
		"lookup=" + lookup,
		"store=cat >/dev/null",
		"list=true",
		"delete=true",
	}
}

// vaultPodmanIsRemote asks podman whether it runs containers elsewhere: a
// podman machine (macOS, Windows) or --remote.
func vaultPodmanIsRemote(ctx context.Context) (bool, error) {
	out, err := vaultPodman(ctx, nil, "info", "--format", "{{.Host.ServiceIsRemote}}")
	if err != nil {
		return false, fmt.Errorf("podman info failed: %w", err)
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

// vaultPodmanCanReplace reports whether a podman secret of that name is
// there to be replaced, refusing one podman-sync didn't make unless force.
func vaultPodmanCanReplace(ctx context.Context, name string, force bool) (bool, error) {
	out, err := vaultPodman(ctx, nil, "secret", "inspect", "--format", `{{index .Spec.Labels "`+vaultPodmanLabel+`"}}`, name)
	if err != nil {
		// podman says no such secret, or podman can't read it: create
		// fails then too, saying why
		return false, nil
	}
	if strings.TrimSpace(string(out)) != name && !force {
		return false, fmt.Errorf("podman already has a secret called %s that podman-sync didn't make: add --force to replace it", name)
	}
	return true, nil
}

// vaultPodmanPick lists the items sel picks, without their values.
func vaultPodmanPick(ctx context.Context, endpoint model.Endpoint, sel model.VaultSelection) ([]model.VaultItem, error) {
	listed, err := model.ListVault(ctx, endpoint, "", sel.Tags)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]model.VaultItem, len(listed))
	var items []model.VaultItem
	for _, it := range listed {
		if sel.Prefix != "" && !strings.HasPrefix(it.Name, sel.Prefix) {
			continue
		}
		byName[it.Name] = it
		if len(sel.Names) == 0 {
			items = append(items, it)
		}
	}
	if len(sel.Names) > 0 {
		var missing []string
		seen := map[string]bool{}
		for _, n := range sel.Names {
			it, ok := byName[n]
			switch {
			case !ok:
				missing = append(missing, n)
			case !seen[n]:
				seen[n] = true
				items = append(items, it)
			}
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("no vault item is called %s", strings.Join(missing, ", "))
		}
	}
	if len(items) == 0 {
		return nil, errors.New("no vault items match")
	}
	return items, nil
}

// vaultPodmanValues reads the items' values for --store-values: what the
// lookup would print.
func vaultPodmanValues(c *cli.Context, items []model.VaultItem, kind string) (map[string][]byte, error) {
	read, err := vaultReadValues(c, model.VaultSelection{Names: vaultItemNames(items)})
	if err != nil {
		return nil, err
	}
	values := make(map[string][]byte, len(read))
	for _, v := range read {
		b, err := vaultPodmanValue(v.VaultItem, v.Value, kind == "mount")
		if err != nil {
			return nil, err
		}
		values[v.Name] = b
	}
	for _, it := range items {
		if _, ok := values[it.Name]; !ok {
			return nil, fmt.Errorf("the server didn't send %s's value", it.Name)
		}
	}
	return values, nil
}

// vaultPodmanValue is what a container gets of an item: its value, or a
// file's contents (as a file, a binary one's bytes; as an environment
// variable, its base64, like vault run).
func vaultPodmanValue(it model.VaultItem, value string, asFile bool) ([]byte, error) {
	b := []byte(value)
	if asFile {
		var err error
		if b, err = (model.VaultItemWithValue{VaultItem: it, Value: value}).Bytes(); err != nil {
			return nil, err
		}
	} else if bytes.IndexByte(b, 0) >= 0 {
		return nil, fmt.Errorf("%s holds a NUL byte, which an environment variable can't: use --type mount", it.Name)
	}
	switch {
	case len(b) == 0:
		return nil, fmt.Errorf("%s is empty, which podman refuses as a secret", it.Name)
	case len(b) >= vaultPodmanSecretMaxBytes:
		return nil, fmt.Errorf("%s is larger than a podman secret can be", it.Name)
	}
	return b, nil
}

func vaultItemNames(items []model.VaultItem) []string {
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	return names
}

func commandVaultPodmanLookup(c *cli.Context) error {
	ctx, span := commandTracer.Start(c.Context, "vault-podman-lookup", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(c)
	if err != nil {
		return vaultFail(err)
	}
	if len(rest) != 1 {
		return vaultFail(errors.New("usage: shelltime vault podman-lookup NAME [--bytes]"))
	}
	name, err := vaultName(rest[0])
	if err != nil {
		return vaultFail(err)
	}
	endpoint, err := vaultEndpoint(c)
	if err != nil {
		return vaultFail(err)
	}
	item, err := model.GetVaultItem(ctx, endpoint, name, true)
	if err != nil {
		return vaultFail(err)
	}
	if item.Masked {
		return vaultFail(fmt.Errorf("the server sent %s masked", item.Name))
	}
	b, err := vaultPodmanValue(item.VaultItem, item.Value, c.Bool("bytes"))
	if err != nil {
		return vaultFail(err)
	}
	return vaultWrite(b)
}

// vaultSelfPath is how podman's lookup runs this shelltime: by the path on
// PATH when that is this binary (a Homebrew or package link, which stays
// put when an upgrade moves the binary), else by the binary's own path.
func vaultSelfPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("can't find the shelltime binary: %w", err)
	}
	path := exe
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		if onPath, err := exec.LookPath("shelltime"); err == nil {
			if abs, err := filepath.Abs(onPath); err == nil {
				if r, err := filepath.EvalSymlinks(abs); err == nil && r == real {
					path = abs
				}
			}
		}
	}
	if strings.ContainsAny(path, "=\n") {
		return "", fmt.Errorf("podman can't be given a command whose path holds '=' or a line break: %s", path)
	}
	return path, nil
}
