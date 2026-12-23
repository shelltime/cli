package commands

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type dotfilePullFileResult struct {
	path      string
	isSuccess bool
	isSkipped bool
	isFailed  bool
}

// printPullResults prints what the pull did: the files it updated (or, with dryRun, would) and those
// it couldn't, and how many needed nothing.
func printPullResults(result map[model.DotfileAppName][]dotfilePullFileResult, dryRun bool) {
	var updated, failed []string
	skipped := 0
	for _, fileResults := range result {
		for _, file := range fileResults {
			switch {
			case file.isSuccess:
				updated = append(updated, tildePath(file.path))
			case file.isFailed:
				failed = append(failed, tildePath(file.path))
			case file.isSkipped:
				skipped++
			}
		}
	}
	slog.Info("Pull complete", slog.Int("processed", len(updated)), slog.Int("skipped", skipped), slog.Int("failed", len(failed)))

	if len(updated)+len(failed)+skipped == 0 {
		fmt.Println("No dotfiles to pull")
		return
	}
	if len(updated)+len(failed) == 0 {
		color.Green.Printf("✅ %s already up to date\n", countOf(skipped, "dotfile"))
		return
	}

	if len(updated) > 0 {
		if dryRun {
			// The changes to each file are above
			color.Yellow.Printf("Would update %s\n", countOf(len(updated), "dotfile"))
		} else {
			color.Green.Printf("✅ Updated %s:\n", countOf(len(updated), "dotfile"))
			printIndented(updated)
		}
	}
	if len(failed) > 0 {
		color.Red.Printf("❌ Failed to update %s:\n", countOf(len(failed), "dotfile"))
		printIndented(failed)
	}
	if skipped > 0 {
		color.Gray.Printf("%d already up to date\n", skipped)
	}
}

// printIndented prints lines in order, one under the other below a heading.
func printIndented(lines []string) {
	slices.Sort(lines)
	for _, line := range lines {
		fmt.Printf("   %s\n", line)
	}
}

// countOf writes a count with its noun: "1 dotfile", "2 dotfiles".
func countOf(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func pullDotfiles(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "dotfiles-pull", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	SetupLogger(os.ExpandEnv("$HOME/" + model.COMMAND_BASE_STORAGE_FOLDER))

	apps := c.StringSlice("apps")
	dryRun := c.Bool("dry-run")
	span.SetAttributes(attribute.StringSlice("apps", apps), attribute.Bool("dry-run", dryRun))

	config, err := configService.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("failed to read config file", slog.Any("err", err))
		return err
	}

	if config.Token == "" {
		return fmt.Errorf("no token found, please run 'shelltime auth login' first")
	}

	mainEndpoint := model.Endpoint{
		APIEndpoint: config.APIEndpoint,
		Token:       config.Token,
	}

	// Initialize app handlers based on apps parameter
	var appHandlers map[model.DotfileAppName]model.DotfileApp

	// Prepare filter if apps are specified
	var filter *model.DotfileFilter
	if len(apps) > 0 {
		filter = &model.DotfileFilter{
			Apps: apps,
		}
		// Only include specified apps
		allAppsMap := model.GetAllAppsMap()
		appHandlers = make(map[model.DotfileAppName]model.DotfileApp)
		for _, appNameStr := range apps {
			appName := model.DotfileAppName(appNameStr)
			if appHandler, exists := allAppsMap[appName]; exists {
				appHandlers[appName] = appHandler
			}
		}
	}

	if len(appHandlers) == 0 {
		appHandlers = model.GetAllAppsMap()
	}

	// Fetch dotfiles from server
	slog.Info("Fetching dotfiles from server...")
	resp, err := model.FetchDotfilesFromServer(ctx, mainEndpoint, filter)
	if err != nil {
		slog.Error("Failed to fetch dotfiles from server", slog.Any("err", err))
		return err
	}

	if resp == nil || len(resp.Data.FetchUser.Dotfiles.Apps) == 0 {
		slog.Info("No dotfiles found on server")
		fmt.Println("No dotfiles found on the server")
		return nil
	}

	result := map[model.DotfileAppName][]dotfilePullFileResult{}

	for _, appData := range resp.Data.FetchUser.Dotfiles.Apps {
		appName := model.DotfileAppName(appData.App)
		app, exists := appHandlers[appName]
		if !exists {
			slog.Warn("Unknown app type", slog.String("app", appData.App))
			continue
		}

		slog.Info("Processing dotfiles...", slog.String("app", appData.App))

		// Collect files to process for this app
		filesToProcess := make(map[string]string)

		for _, file := range appData.Files {
			if len(file.Records) == 0 {
				slog.Debug("No records found", slog.String("path", file.Path))
				continue
			}

			// Get the best record: prioritize records without host, fallback to latest
			var selectedRecord *model.DotfileRecord
			var latestRecord *model.DotfileRecord

			result[appName] = make([]dotfilePullFileResult, 0)

			for i := range file.Records {
				record := &file.Records[i]

				// Track the latest record overall
				if latestRecord == nil || record.UpdatedAt.After(latestRecord.UpdatedAt) {
					latestRecord = record
				}

				// If we find a record without a host (general config), use it
				if record.Host.ID == 0 || record.Host.Hostname == "" {
					if selectedRecord == nil || record.UpdatedAt.After(selectedRecord.UpdatedAt) {
						selectedRecord = record
					}
				}
			}

			// If no host-less record found, use the latest record
			if selectedRecord == nil {
				selectedRecord = latestRecord
			}

			if selectedRecord == nil {
				continue
			}

			// Adjust path for current user
			adjustedPath := AdjustPathForCurrentUser(file.Path)
			filesToProcess[adjustedPath] = selectedRecord.Content
		}

		if len(filesToProcess) == 0 {
			continue
		}

		// Check which files are different
		equalityMap, err := app.IsEqual(ctx, filesToProcess)
		if err != nil {
			slog.Warn("Failed to check file equality", slog.String("app", appData.App), slog.Any("err", err))
		}

		// Filter out files that are already equal
		filesToUpdate := make(map[string]string)
		var pathsToActuallyBackup []string

		for path, content := range filesToProcess {
			if isEqual, exists := equalityMap[path]; exists && isEqual {
				slog.Debug("Skipping - content is identical", slog.String("path", path))
				result[appName] = append(result[appName], dotfilePullFileResult{
					path:      path,
					isSkipped: true,
				})
			} else {
				filesToUpdate[path] = content
				pathsToActuallyBackup = append(pathsToActuallyBackup, path)
			}
		}

		if len(filesToUpdate) == 0 {
			slog.Info("All files are up to date", slog.String("app", appData.App))
			continue
		}

		results := make([]dotfilePullFileResult, 0)

		// Backup files that will be modified (handles dry-run internally)
		if err := app.Backup(ctx, pathsToActuallyBackup, dryRun); err != nil {
			slog.Warn("Failed to backup files", slog.String("app", appData.App), slog.Any("err", err))
		}

		// Save the updated files (handles dry-run internally)
		if err := app.Save(ctx, filesToUpdate, dryRun); err != nil {
			slog.Error("Failed to save files", slog.String("app", appData.App), slog.Any("err", err))
			for f := range filesToUpdate {
				results = append(results, dotfilePullFileResult{
					path:     f,
					isFailed: true,
				})
			}
		} else {
			for f := range filesToUpdate {
				results = append(results, dotfilePullFileResult{
					path:      f,
					isSuccess: true,
				})
			}
		}
		result[appName] = append(result[appName], results...)
	}

	// Print the results
	printPullResults(result, dryRun)

	return nil
}
