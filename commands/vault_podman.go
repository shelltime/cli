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
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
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

// vaultPodmanTypeLabel is the --type a secret was registered with, which
// its lookup follows (a mount's binary file is its bytes, an env's its
// base64).
const vaultPodmanTypeLabel = "io.shelltime.vault.type"

// vaultPodmanSecretMaxBytes is podman's limit for a secret's data (it
// refuses 512000 bytes and more).
const vaultPodmanSecretMaxBytes = 512000

// vaultPodmanTimeout bounds each podman run, so a podman that hangs (a
// stuck podman machine) fails the sync instead of blocking it.
const vaultPodmanTimeout = time.Minute

// vaultPodman runs podman with args, feeding it stdin, and returns what it
// printed. Tests replace it.
var vaultPodman = func(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	path, err := exec.LookPath("podman")
	if err != nil {
		return nil, errors.New("podman isn't installed, or isn't on PATH")
	}
	ctx, cancel := context.WithTimeout(ctx, vaultPodmanTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return stdout.Bytes(), fmt.Errorf("podman %s didn't answer in %s", strings.Join(args[:min(2, len(args))], " "), vaultPodmanTimeout)
		}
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
	StopOnNthArg: flagsEndAtFirstArg,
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
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: vaultUsageError,
}

func commandVaultPodmanSync(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-podman-sync", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	kind := c.String("type")
	if kind != "env" && kind != "mount" {
		return vaultFail(fmt.Errorf("unsupported type: %s. Use 'env' or 'mount'", kind))
	}
	sel, err := vaultSelection(ctx, c, rest)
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

	endpoint, err := vaultEndpoint(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	items, err := vaultPodmanPick(ctx, endpoint, sel)
	if err != nil {
		return vaultFail(err)
	}
	// Check every item against podman before reading a value or changing
	// a secret, so a refusal reveals nothing and leaves podman as it was
	replace := make(map[string]bool, len(items))
	var warnings []string
	for _, it := range items {
		existing, err := vaultPodmanExisting(ctx, it.Name, c.Bool("force"))
		if err != nil {
			return vaultFail(err)
		}
		replace[it.Name] = existing.found
		if existing.kind != "" && existing.kind != kind {
			warnings = append(warnings, fmt.Sprintf("%s was registered as --type %s and is now --type %s: a --secret %s flag kept from before gets it the new way.",
				it.Name, existing.kind, kind, vaultPodmanSecretFlag(it.Name, existing.kind)))
		}
	}

	var values map[string][]byte
	if storeValues {
		if values, err = vaultPodmanValues(ctx, c, items, kind); err != nil {
			return vaultFail(err)
		}
	}

	flags := make([]string, 0, 2*len(items))
	// The secrets this run created, not replaced: removed again when a later
	// one fails, since no flags are printed for them. A secret it replaced
	// stays replaced; the next sync replaces it again.
	var created []string
	for _, it := range items {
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
		args = append(args, "--label", vaultPodmanLabel+"="+it.Name, "--label", vaultPodmanTypeLabel+"="+kind)
		if replace[it.Name] {
			args = append(args, "--replace")
		}
		args = append(args, it.Name, "-")
		if _, err := vaultPodman(ctx, data, args...); err != nil {
			for _, name := range created {
				_, _ = vaultPodman(ctx, nil, "secret", "rm", name)
			}
			return vaultFail(fmt.Errorf("podman couldn't create the secret %s: %w", it.Name, err))
		}
		if !replace[it.Name] {
			created = append(created, it.Name)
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
	for _, w := range warnings {
		color.Fprintf(vaultStderr, "<yellow>%s</>\n", w)
	}
	noun := "podman secrets"
	if len(items) == 1 {
		noun = "podman secret"
	}
	color.Fprintf(vaultStderr, "<green>✓</> Registered %d %s, %s: %s\n", len(items), noun, how, strings.Join(vaultItemNames(items), ", "))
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
	lookup := "exec " + vaultShellQuote(self) + " vault podman-lookup"
	if kind == "mount" {
		lookup += " --bytes"
	}
	lookup += " -- " + vaultShellQuote(name)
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

// vaultPodmanSecret is what podman has under an item's name.
type vaultPodmanSecret struct {
	found bool
	// kind is the --type podman-sync registered it with, if it says
	kind string
}

// vaultPodmanExisting looks up the podman secret of that name, refusing
// one podman-sync didn't make unless force.
func vaultPodmanExisting(ctx context.Context, name string, force bool) (vaultPodmanSecret, error) {
	format := `{{index .Spec.Labels "` + vaultPodmanLabel + `"}}|{{index .Spec.Labels "` + vaultPodmanTypeLabel + `"}}`
	out, err := vaultPodman(ctx, nil, "secret", "inspect", "--format", format, name)
	if err != nil {
		if strings.Contains(err.Error(), "no such secret") {
			return vaultPodmanSecret{}, nil
		}
		return vaultPodmanSecret{}, fmt.Errorf("podman couldn't look up the secret %s: %w", name, err)
	}
	owner, kind, _ := strings.Cut(strings.TrimSpace(string(out)), "|")
	if owner != name {
		if !force {
			return vaultPodmanSecret{}, fmt.Errorf("podman already has a secret called %s that podman-sync didn't make: add --force to replace it", name)
		}
		return vaultPodmanSecret{found: true}, nil
	}
	if kind != "env" && kind != "mount" {
		kind = ""
	}
	return vaultPodmanSecret{found: true, kind: kind}, nil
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
			return nil, vaultPodmanMissing(ctx, endpoint, sel, missing)
		}
	}
	if len(items) == 0 {
		return nil, errors.New("no vault items match")
	}
	for _, it := range items {
		// The name goes into podman's secret name and the lookup command
		if !model.ValidVaultName(it.Name) {
			return nil, fmt.Errorf("the vault sent an item called %q, which isn't a vault name", it.Name)
		}
	}
	return items, nil
}

// vaultPodmanMissing says why names weren't picked: no item has them, or
// their items don't match --tags or --prefix.
func vaultPodmanMissing(ctx context.Context, endpoint model.Endpoint, sel model.VaultSelection, missing []string) error {
	var all []model.VaultItem
	if len(sel.Tags) > 0 || sel.Prefix != "" {
		var err error
		if all, err = model.ListVault(ctx, endpoint, "", nil); err != nil {
			return err
		}
	}
	exists := make(map[string]bool, len(all))
	for _, it := range all {
		exists[it.Name] = true
	}
	var none, unmatched []string
	for _, n := range missing {
		if exists[n] {
			unmatched = append(unmatched, n)
		} else {
			none = append(none, n)
		}
	}
	if len(none) > 0 {
		return fmt.Errorf("no vault item is called %s", strings.Join(none, ", "))
	}
	var pick []string
	if len(sel.Tags) > 0 {
		pick = append(pick, "--tags "+strings.Join(sel.Tags, ","))
	}
	if sel.Prefix != "" {
		pick = append(pick, "--prefix "+sel.Prefix)
	}
	return fmt.Errorf("%s doesn't match %s: names, --tags and --prefix narrow each other", strings.Join(unmatched, ", "), strings.Join(pick, " and "))
}

// vaultPodmanValues reads the items' values for --store-values: what the
// lookup would print.
func vaultPodmanValues(ctx context.Context, c *cli.Command, items []model.VaultItem, kind string) (map[string][]byte, error) {
	read, err := vaultReadValues(ctx, c, model.VaultSelection{Names: vaultItemNames(items)})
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

func commandVaultPodmanLookup(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-podman-lookup", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(ctx, c)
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
	endpoint, err := vaultEndpoint(ctx, c)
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
