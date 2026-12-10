package commands

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/olekukonko/tablewriter"
	"github.com/urfave/cli/v2"
	"go.opentelemetry.io/otel/trace"
)

// `shelltime vault logs [NAME]`: the vault's access log, newest first. The
// server records every read and change of an item with where it came from:
// the address and place, the client, the machine, and the AI agent and
// processes the CLI ran under.

// vaultLogsDefaultLimit is how many entries a page has unless --limit says.
const vaultLogsDefaultLimit = 20

var vaultLogActions = map[string]bool{
	"read": true, "reveal": true, "download": true, "create": true, "update": true, "delete": true, "restore": true,
}

func commandVaultLogs(c *cli.Context) error {
	ctx, span := commandTracer.Start(c.Context, "vault-logs", trace.WithSpanKind(trace.SpanKindClient))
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
	if len(rest) > 1 {
		return vaultFail(errors.New("usage: shelltime vault logs [NAME] [--limit N]"))
	}
	query := model.VaultAccessQuery{Limit: c.Int("limit"), Before: c.Int("before")}
	if len(rest) == 1 {
		name, err := vaultName(rest[0])
		if err != nil {
			return vaultFail(err)
		}
		query.Name = name
	}
	if query.Limit < 1 || query.Limit > 200 {
		return vaultFail(errors.New("--limit is 1 to 200"))
	}
	for _, a := range model.ParseVaultTags(c.String("actions")) {
		a = strings.ToLower(a)
		if !vaultLogActions[a] {
			return vaultFail(fmt.Errorf("unknown action %q: use read, reveal, download, create, update, delete or restore", a))
		}
		query.Actions = append(query.Actions, a)
	}
	endpoint, err := vaultEndpoint(c)
	if err != nil {
		return vaultFail(err)
	}

	page, err := model.ListVaultAccess(ctx, endpoint, query)
	if err != nil {
		return vaultFail(err)
	}
	if format == "json" {
		return vaultPrintJSON(page)
	}
	if len(page.Items) == 0 {
		color.Fprintln(vaultStdout, "<yellow>Nothing in the access log yet.</>")
		return nil
	}
	if c.Bool("details") {
		for i, e := range page.Items {
			if i > 0 {
				fmt.Fprintln(vaultStdout)
			}
			vaultPrintAccessDetails(e)
		}
	} else {
		w := tablewriter.NewWriter(vaultStdout)
		w.Header([]string{"TIME", "ITEM", "ACTION", "CHANNEL", "CLIENT", "AGENT", "HOST", "FROM"})
		for _, e := range page.Items {
			w.Append([]string{
				vaultTime(e.CreatedAt),
				e.ItemName,
				vaultAccessAction(e),
				e.Channel,
				vaultTruncate(strings.TrimSpace(e.Client+" "+e.ClientVersion), 28),
				e.Agent,
				vaultTruncate(vaultAccessHost(e), 24),
				vaultTruncate(vaultAccessFrom(e), 36),
			})
		}
		w.Render()
	}
	if page.HasMore && page.NextBefore != nil {
		color.Fprintf(vaultStdout, "<gray>More: %s</>\n", vaultLogsNextPage(query, c.Bool("details"), *page.NextBefore))
	}
	if !c.Bool("details") {
		color.Fprintln(vaultStdout, "<gray>Add --details for every field: the process chain, folder, repository, CI run and token.</>")
	}
	return nil
}

// vaultLogsNextPage is the command for the page after this one: the same
// name, page size, actions and view, before the last entry shown.
func vaultLogsNextPage(query model.VaultAccessQuery, details bool, before int) string {
	next := "shelltime vault logs"
	if query.Name != "" {
		next += " " + query.Name
	}
	if query.Limit != vaultLogsDefaultLimit {
		next += fmt.Sprintf(" --limit %d", query.Limit)
	}
	if len(query.Actions) > 0 {
		next += " --actions " + strings.Join(query.Actions, ",")
	}
	if details {
		next += " --details"
	}
	return fmt.Sprintf("%s --before %d", next, before)
}

func vaultAccessAction(e model.VaultAccessLog) string {
	if e.Outcome == "" || e.Outcome == "ok" {
		return e.Action
	}
	return fmt.Sprintf("%s (%s)", e.Action, strings.ReplaceAll(e.Outcome, "_", " "))
}

func vaultAccessHost(e model.VaultAccessLog) string {
	switch {
	case e.Hostname != "":
		return e.Hostname
	case e.Device != "":
		return e.Device
	}
	return strings.TrimSpace(e.OS + " " + e.OSVersion)
}

func vaultAccessFrom(e model.VaultAccessLog) string {
	var place []string
	for _, p := range []string{e.City, e.Country} {
		if p != "" {
			place = append(place, p)
		}
	}
	if len(place) == 0 {
		return e.IP
	}
	return fmt.Sprintf("%s (%s)", e.IP, strings.Join(place, ", "))
}

func vaultPrintAccessDetails(e model.VaultAccessLog) {
	color.Fprintf(vaultStdout, "<bold>%s</>  %s  %s\n", e.ItemName, vaultAccessAction(e), vaultTime(e.CreatedAt))
	field := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			fmt.Fprintf(vaultStdout, "  %-14s %s\n", label+":", value)
		}
	}
	field("Channel", e.Channel)
	auth := e.Auth
	if e.APITokenName != "" {
		auth = fmt.Sprintf("%s (%s)", auth, e.APITokenName)
	}
	field("Credential", auth)
	field("From", vaultAccessFrom(e))
	field("Region", e.Region)
	field("Client", strings.TrimSpace(e.Client+" "+e.ClientVersion))
	field("User agent", e.UserAgent)
	field("OS", strings.TrimSpace(strings.Join([]string{e.OS, e.OSVersion, e.Arch}, " ")))
	field("Device", e.Device)
	field("Host", e.Hostname)
	field("OS user", e.OSUser)
	agent := e.Agent
	if e.AgentSession != "" {
		agent = fmt.Sprintf("%s (session %s)", agent, e.AgentSession)
	}
	field("Agent", agent)
	field("Processes", e.Process)
	field("Folder", e.Cwd)
	field("Repository", e.Repository)
	field("CI", e.CI)
	field("Request", e.RequestID)
	keys := make([]string, 0, len(e.Extra))
	for k := range e.Extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		field(k, e.Extra[k])
	}
}
