package commands

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/trace"
)

// Deleting, and the versions the server keeps of what an item held before a
// change, a restore or a delete (10 per item, for 90 days).

var vaultRmCommand = &cli.Command{
	Name:      "rm",
	Aliases:   []string{"delete"},
	Usage:     "delete a vault item; it can be restored for 90 days",
	ArgsUsage: "NAME",
	Description: `Asks first in a terminal; --yes doesn't ask, and is needed when stdin isn't one.
What the item held is kept for 90 days:
  shelltime vault deleted
  shelltime vault restore NAME`,
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "yes",
			Aliases: []string{"y"},
			Usage:   "delete without asking",
		},
	},
	Action:       commandVaultRm,
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: vaultUsageError,
}

var vaultHistoryCommand = &cli.Command{
	Name:      "history",
	Aliases:   []string{"versions"},
	Usage:     "list what a vault item held before, to restore",
	ArgsUsage: "NAME",
	Description: `Each change, restore or delete keeps what the item held as a version: 10 per
item, for 90 days. Values are masked. Restore one with:
  shelltime vault restore NAME VERSION`,
	Flags:        []cli.Flag{vaultFormatFlag()},
	Action:       commandVaultHistory,
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: vaultUsageError,
}

var vaultRestoreCommand = &cli.Command{
	Name:      "restore",
	Usage:     "make a vault item hold an earlier version again, or bring back a deleted one",
	ArgsUsage: "NAME [VERSION]",
	Description: `Without a version it restores the latest one: what the item held before its
last change, or what a deleted item held. What the item holds now is kept as a
version too, so a restore can be undone the same way.
  shelltime vault history NAME
  shelltime vault restore NAME 42`,
	Action:       commandVaultRestore,
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: vaultUsageError,
}

var vaultDeletedCommand = &cli.Command{
	Name:         "deleted",
	Usage:        "list deleted vault items you can restore",
	Flags:        []cli.Flag{vaultFormatFlag()},
	Action:       commandVaultDeleted,
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: vaultUsageError,
}

// vaultOneName is the one NAME argument a command takes, as the server keeps
// it.
func vaultOneName(rest []string, usage string) (string, error) {
	if len(rest) != 1 {
		return "", errors.New("usage: " + usage)
	}
	return vaultName(rest[0])
}

// vaultConfirm asks a yes or no question on the terminal; anything but y or
// yes is no.
func vaultConfirm(question string) bool {
	fmt.Fprintf(vaultStderr, "%s [y/N] ", question)
	line, _ := bufio.NewReader(vaultStdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

func commandVaultRm(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-rm", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	name, err := vaultOneName(rest, "shelltime vault rm NAME [--yes]")
	if err != nil {
		return vaultFail(err)
	}
	endpoint, err := vaultEndpoint(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	if !c.Bool("yes") {
		if !vaultStdinIsTerminal() {
			return vaultFail(fmt.Errorf("add --yes to delete %s without being asked", name))
		}
		if !vaultConfirm(fmt.Sprintf("Delete %s? It can be restored for 90 days.", name)) {
			color.Fprintln(vaultStderr, "<gray>Nothing was deleted.</>")
			return ErrVaultFailed
		}
	}
	if err := model.DeleteVaultItem(ctx, endpoint, name); err != nil {
		return vaultFail(err)
	}
	color.Fprintf(vaultStdout, "<green>✓</> Deleted %s\n", name)
	color.Fprintf(vaultStderr, "<gray>Changed your mind? shelltime vault restore %s</>\n", name)
	return nil
}

// vaultShownValue is what a list shows of an item: its masked value, or a
// file's name and size.
func vaultShownValue(it model.VaultItem) string {
	if it.IsFile() {
		return fmt.Sprintf("%s (%s)", vaultTruncate(it.FileName, 32), vaultSize(it.Size))
	}
	return it.MaskedValue
}

func vaultKind(it model.VaultItem) string {
	if it.IsFile() {
		return "file"
	}
	return "text"
}

func commandVaultHistory(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-history", trace.WithSpanKind(trace.SpanKindClient))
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
	name, err := vaultOneName(rest, "shelltime vault history NAME")
	if err != nil {
		return vaultFail(err)
	}
	endpoint, err := vaultEndpoint(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	versions, err := model.ListVaultVersions(ctx, endpoint, name)
	if err != nil {
		return vaultFail(err)
	}
	if format == "json" {
		return vaultPrintJSON(versions)
	}
	if len(versions) == 0 {
		color.Fprintf(vaultStdout, "<yellow>%s has no earlier versions.</>\n", name)
		return nil
	}
	w := newTable(vaultStdout)
	w.Header([]string{"VERSION", "TYPE", "VALUE", "SAVED", "REPLACED", "BY"})
	for _, v := range versions {
		w.Append([]string{
			strconv.Itoa(v.ID),
			vaultKind(v.VaultItem),
			vaultShownValue(v.VaultItem),
			vaultTime(v.UpdatedAt),
			vaultTime(v.ReplacedAt),
			v.Reason,
		})
	}
	w.Render()
	color.Fprintf(vaultStdout, "<gray>Restore one with: shelltime vault restore %s VERSION</>\n", name)
	return nil
}

func commandVaultRestore(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-restore", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	if len(rest) < 1 || len(rest) > 2 {
		return vaultFail(errors.New("usage: shelltime vault restore NAME [VERSION]"))
	}
	name, err := vaultName(rest[0])
	if err != nil {
		return vaultFail(err)
	}
	version := 0
	if len(rest) == 2 {
		version, err = strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(rest[1]), "#"))
		if err != nil || version <= 0 {
			return vaultFail(fmt.Errorf("%q isn't a version: give its number from shelltime vault history %s", rest[1], name))
		}
	}
	endpoint, err := vaultEndpoint(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	if version == 0 {
		versions, err := model.ListVaultVersions(ctx, endpoint, name)
		if err != nil {
			return vaultFail(err)
		}
		if len(versions) == 0 {
			return vaultFail(fmt.Errorf("%s has no earlier versions to restore", name))
		}
		version = versions[0].ID
	}
	res, err := model.RestoreVaultVersion(ctx, endpoint, name, version)
	if err != nil {
		return vaultFail(err)
	}
	what := "Restored"
	if res.Created {
		what = "Brought back"
	}
	color.Fprintf(vaultStdout, "<green>✓</> %s %s (version %d)  %s\n", what, res.Item.Name, version, vaultShownValue(res.Item))
	return nil
}

func commandVaultDeleted(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "vault-deleted", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	rest, err := vaultArgs(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	if len(rest) > 0 {
		return vaultFail(errors.New("usage: shelltime vault deleted"))
	}
	format, err := vaultCheckFormat(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	endpoint, err := vaultEndpoint(ctx, c)
	if err != nil {
		return vaultFail(err)
	}
	items, err := model.ListDeletedVaultItems(ctx, endpoint)
	if err != nil {
		return vaultFail(err)
	}
	if format == "json" {
		return vaultPrintJSON(items)
	}
	if len(items) == 0 {
		color.Fprintln(vaultStdout, "<yellow>No deleted vault items to restore.</>")
		return nil
	}
	w := newTable(vaultStdout)
	w.Header([]string{"NAME", "TYPE", "LAST VALUE", "DELETED", "VERSIONS"})
	for _, d := range items {
		name := d.Name
		if d.Recreated {
			name += " (made again)"
		}
		w.Append([]string{
			name,
			vaultKind(d.Latest.VaultItem),
			vaultShownValue(d.Latest.VaultItem),
			vaultTime(d.DeletedAt),
			strconv.Itoa(d.Versions),
		})
	}
	w.Render()
	color.Fprintln(vaultStdout, "<gray>Bring one back with: shelltime vault restore NAME</>")
	return nil
}
