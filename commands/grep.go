package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/malamtime/cli/stloader"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/trace"
)

var GrepCommand *cli.Command = &cli.Command{
	Name:      "rg",
	Aliases:   []string{"grep"},
	Usage:     "Search server-synced commands",
	ArgsUsage: "<search-text>",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "format",
			Aliases: []string{"f"},
			Value:   "table",
			Usage:   "output format (table/json)",
		},
		&cli.IntFlag{
			Name:    "limit",
			Aliases: []string{"l"},
			Value:   50,
			Usage:   "maximum number of results",
		},
		&cli.IntFlag{
			Name:  "last-id",
			Value: 0,
			Usage: "start after this command ID (for pagination)",
		},
		&cli.StringFlag{
			Name:    "shell",
			Aliases: []string{"s"},
			Usage:   "filter by shell (bash, zsh, fish)",
		},
		&cli.StringFlag{
			Name:    "hostname",
			Aliases: []string{"H"},
			Usage:   "filter by hostname",
		},
		&cli.StringFlag{
			Name:    "username",
			Aliases: []string{"u"},
			Usage:   "filter by username",
		},
		&cli.IntFlag{
			Name:    "result",
			Aliases: []string{"r"},
			Value:   -1,
			Usage:   "filter by exit code (-1 means any)",
		},
		&cli.StringFlag{
			Name:    "main-command",
			Aliases: []string{"m"},
			Usage:   "filter by main command (e.g., git, npm)",
		},
		&cli.StringFlag{
			Name:  "since",
			Usage: "filter commands since date in local time (2024, 2024-01, or 2024-01-15)",
		},
		&cli.StringFlag{
			Name:  "until",
			Usage: "filter commands until date in local time (2024, 2024-01, or 2024-01-15)",
		},
	},
	Action:       commandGrep,
	StopOnNthArg: flagsEndAtFirstArg,
	OnUsageError: func(ctx context.Context, cCtx *cli.Command, err error, isSubcommand bool) error {
		color.Red.Println(err.Error())
		return nil
	},
}

func commandGrep(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "grep", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	// Validate format
	format := c.String("format")
	if format != "table" && format != "json" {
		return fmt.Errorf("unsupported format: %s. Use 'table' or 'json'", format)
	}

	// Get search text from args; unquoted words form one phrase (rg git sub == rg "git sub")
	searchText := strings.TrimSpace(strings.Join(c.Args().Slice(), " "))
	slog.Debug("grep command args",
		slog.String("searchText", searchText),
		slog.Int("nArgs", c.NArg()),
		slog.Any("allArgs", c.Args().Slice()))
	if searchText == "" {
		return fmt.Errorf("search text is required. Usage: shelltime rg <search-text>")
	}

	// Read config to get endpoint and token
	cfg, err := configService.ReadConfigFile(ctx)
	if err != nil {
		return fmt.Errorf("failed to read config: %w", err)
	}

	if cfg.Token == "" {
		return fmt.Errorf("not authenticated. Please run 'shelltime auth' first")
	}

	endpoint := model.Endpoint{
		APIEndpoint: cfg.APIEndpoint,
		Token:       cfg.Token,
	}

	// Build filter
	filter, err := buildGrepFilter(ctx, c, searchText)
	if err != nil {
		return err
	}

	// Build pagination
	pagination := &model.SearchCommandsPagination{
		LastID: c.Int("last-id"),
		Limit:  c.Int("limit"),
	}

	slog.Debug("grep filter",
		slog.String("command", filter.Command),
		slog.Int("limit", pagination.Limit),
		slog.Int("lastId", pagination.LastID))

	// Show loading spinner
	l := stloader.NewLoader(stloader.LoaderConfig{
		Text:          "Searching commands...",
		EnableShining: true,
		BaseColor:     stloader.RGB{R: 100, G: 180, B: 255},
	})
	l.Start()

	// Fetch commands from server
	result, err := model.FetchCommandsFromServer(ctx, endpoint, filter, pagination)
	l.Stop()
	if err != nil {
		if format == "json" {
			errOutput := struct {
				Error string `json:"error"`
			}{Error: err.Error()}
			jsonData, _ := json.MarshalIndent(errOutput, "", "  ")
			fmt.Println(string(jsonData))
		} else {
			color.Red.Printf("Error: %s\n", err.Error())
		}
		return nil
	}

	slog.Debug("grep result",
		slog.Int("count", result.Count),
		slog.Int("edges", len(result.Edges)))

	if len(result.Edges) == 0 {
		color.Yellow.Println("No commands found matching your search")
		return nil
	}

	// Output based on format
	if format == "json" {
		return outputGrepJSON(result.Edges, result.Count)
	}
	return outputGrepTable(result.Edges, result.Count, c.Int("limit"))
}

func buildGrepFilter(ctx context.Context, c *cli.Command, searchText string) (*model.SearchCommandsFilter, error) {
	filter := &model.SearchCommandsFilter{
		Shell:       []string{},
		MainCommand: []string{},
		Hostname:    []string{},
		Username:    []string{},
		IP:          []string{},
		Result:      []int{},
		Time:        []float64{},
		SessionID:   []float64{},
		Command:     searchText,
	}

	// Add optional filters if provided
	if shell := c.String("shell"); shell != "" {
		filter.Shell = []string{shell}
	}

	if hostname := c.String("hostname"); hostname != "" {
		filter.Hostname = []string{hostname}
	}

	if username := c.String("username"); username != "" {
		filter.Username = []string{username}
	}

	if result := c.Int("result"); result >= 0 {
		filter.Result = []int{result}
	}

	if mainCmd := c.String("main-command"); mainCmd != "" {
		filter.MainCommand = []string{mainCmd}
	}

	// Handle time filters with flexible date parsing. The server expects a
	// [start, end] pair in unix seconds; a single value means "that one day",
	// so an open side is filled in (epoch for start, now for end).
	since, until := c.String("since"), c.String("until")
	if since != "" || until != "" {
		start, end := time.Unix(0, 0), time.Now()
		if since != "" {
			t, err := parseFlexibleDate(since, false)
			if err != nil {
				return nil, fmt.Errorf("invalid --since date: %w", err)
			}
			start = t
		}
		if until != "" {
			t, err := parseFlexibleDate(until, true)
			if err != nil {
				return nil, fmt.Errorf("invalid --until date: %w", err)
			}
			end = t
		}
		filter.Time = []float64{float64(start.Unix()), float64(end.Unix())}
	}

	return filter, nil
}

// parseFlexibleDate parses dates in formats: 2024, 2024-01, 2024-01-15
// If isEndOfPeriod is true, returns end of the period (for --until).
// Dates are calendar days of the machine's timezone, like everything else the
// user sees in the terminal; the server only receives the resulting instants.
func parseFlexibleDate(s string, isEndOfPeriod bool) (time.Time, error) {
	// Try year only: 2024
	if t, err := time.ParseInLocation("2006", s, time.Local); err == nil {
		if isEndOfPeriod {
			return time.Date(t.Year(), 12, 31, 23, 59, 59, 0, time.Local), nil
		}
		return time.Date(t.Year(), 1, 1, 0, 0, 0, 0, time.Local), nil
	}

	// Try year-month: 2024-01
	if t, err := time.ParseInLocation("2006-01", s, time.Local); err == nil {
		if isEndOfPeriod {
			// End of month: go to next month, then subtract 1 second
			return t.AddDate(0, 1, 0).Add(-time.Second), nil
		}
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local), nil
	}

	// Try year-month-day: 2024-01-15
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		if isEndOfPeriod {
			return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, time.Local), nil
		}
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local), nil
	}

	return time.Time{}, fmt.Errorf("use format: 2024, 2024-01, or 2024-01-15")
}

func outputGrepJSON(commands []model.SearchCommandEdge, totalCount int) error {
	output := struct {
		TotalCount int                       `json:"totalCount"`
		Commands   []model.SearchCommandEdge `json:"commands"`
	}{
		TotalCount: totalCount,
		Commands:   commands,
	}

	jsonData, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(jsonData))
	return nil
}

func outputGrepTable(commands []model.SearchCommandEdge, totalCount, limit int) error {
	w := newTable(os.Stdout)
	w.Header([]string{"ID", "COMMAND", "SHELL", "TIME", "DURATION(ms)", "STATUS", "USER", "HOST"})

	var lastID int
	for _, cmd := range commands {
		// Use originalCommand if encrypted and available
		displayCommand := cmd.Command
		if cmd.IsEncrypted && cmd.OriginalCommand != "" {
			displayCommand = cmd.OriginalCommand
		}

		// Convert milliseconds to time
		startTime := time.UnixMilli(int64(cmd.Time))
		duration := int64(cmd.EndTime - cmd.Time)
		lastID = cmd.ID

		w.Append([]string{
			strconv.Itoa(cmd.ID),
			displayCommand,
			cmd.Shell,
			startTime.Format(time.RFC3339),
			strconv.FormatInt(duration, 10),
			strconv.Itoa(cmd.Result),
			cmd.Username,
			cmd.Hostname,
		})
	}

	w.Render()

	// Show result count summary
	showing := len(commands)
	if totalCount > showing {
		color.Gray.Printf("\nShowing %d of %d total results\n", showing, totalCount)
		color.Gray.Printf("Use --last-id %d to see more results\n", lastID)
	}

	return nil
}
