package commands

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

var UpdateCommand *cli.Command = &cli.Command{
	Name:  "update",
	Usage: "Download and install the latest shelltime release in place",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "check",
			Aliases: []string{"c"},
			Usage:   "Only report current vs latest version, do not install",
		},
		&cli.BoolFlag{
			Name:    "force",
			Aliases: []string{"f"},
			Usage:   "Proceed even if already on the latest version or running a dev build",
		},
		&cli.BoolFlag{
			Name:  "skip-daemon-reinstall",
			Usage: "Skip refreshing the daemon service after replacing binaries",
		},
	},
	Action:       commandUpdate,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandUpdate(ctx context.Context, c *cli.Command) error {
	ctx, span := commandTracer.Start(ctx, "update")
	defer span.End()

	check := c.Bool("check")
	force := c.Bool("force")
	skipDaemonReinstall := c.Bool("skip-daemon-reinstall")

	cliPath, err := model.ResolveCLIBinaryPath()
	if err != nil {
		return fmt.Errorf("resolve running binary path: %w", err)
	}

	switch model.DetectInstallKind(cliPath) {
	case model.InstallKindHomebrew:
		fmt.Printf("ShellTime was installed with Homebrew. To update it, run: %s\n", model.HomebrewUpgradeCommand(cliPath))
		return nil
	case model.InstallKindUnknown:
		color.Yellow.Printf("⚠️  %s can't be updated in place. Reinstall with the curl installer or Homebrew.\n", cliPath)
		return nil
	}

	latest, err := model.FetchLatestVersion(ctx)
	if err != nil {
		return fmt.Errorf("fetch latest release: %w", err)
	}

	current := commitID
	if current == "" {
		current = "dev"
	}
	status := compareToLatest(current, latest)

	if check {
		switch {
		case status == 0:
			color.Green.Printf("✅ %s is the latest version.\n", current)
		case status > 0:
			color.Green.Printf("✅ %s is newer than the latest release, %s.\n", current, latest)
		default:
			color.Yellow.Printf("An update is available: %s to %s. Run `shelltime update` to install it.\n", current, latest)
		}
		return nil
	}

	if current == "dev" && !force {
		color.Yellow.Printf("⚠️  This is a dev build. Use --force to replace it with %s.\n", latest)
		return nil
	}

	if status == 0 && !force {
		color.Green.Printf("✅ %s is the latest version. Use --force to reinstall it.\n", current)
		return nil
	}

	if status > 0 && !force {
		color.Yellow.Printf("⚠️  %s is newer than the latest release. Use --force to downgrade to %s.\n", current, latest)
		return nil
	}

	archiveName, err := model.BuildArchiveName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	downloadURL := model.BuildDownloadURL(latest, archiveName)

	expectedSum, ok, err := model.FetchChecksum(ctx, latest, archiveName)
	if err != nil {
		// A missing checksums.txt comes back as !ok. Any other failure (5xx,
		// network) must not quietly turn this into an unverified install.
		return fmt.Errorf("fetch checksums.txt: %w", err)
	}
	if !ok {
		color.Yellow.Println("⚠️  This release has no checksum for the download, so it isn't verified.")
	}

	tmpDir, err := os.MkdirTemp("", "shelltime-update-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, archiveName)
	fmt.Printf("Updating %s to %s...\n", current, latest)
	if err := model.DownloadAndVerify(ctx, downloadURL, expectedSum, archivePath); err != nil {
		return fmt.Errorf("download release: %w", err)
	}

	extractDir := filepath.Join(tmpDir, "extracted")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return err
	}
	binaries, err := model.ExtractBinaries(archivePath, extractDir)
	if err != nil {
		return fmt.Errorf("extract archive: %w", err)
	}
	if _, ok := binaries["shelltime"]; !ok {
		return fmt.Errorf("archive %s did not contain a shelltime binary", archiveName)
	}

	if err := model.ReplaceBinary(binaries["shelltime"], cliPath); err != nil {
		return fmt.Errorf("replace shelltime binary: %w", err)
	}
	if daemonSrc, ok := binaries["shelltime-daemon"]; ok {
		if err := model.ReplaceBinary(daemonSrc, resolveDaemonDest()); err != nil {
			return fmt.Errorf("replace shelltime-daemon binary: %w", err)
		}
	}

	if shouldReinstallDaemon(ctx, skipDaemonReinstall) {
		if err := runDaemonReinstall(ctx, cliPath); err != nil {
			color.Yellow.Printf("⚠️  The daemon wasn't restarted (%v). Run `shelltime daemon reinstall` to try again.\n", err)
		}
	} else {
		color.Yellow.Println("The daemon wasn't restarted. Run `shelltime daemon reinstall` if you use it.")
	}

	color.Green.Printf("✅ Updated %s to %s. Restart your shell to use it.\n", tildePath(cliPath), latest)
	return nil
}

// compareToLatest reports how the running version compares with the latest
// release: -1 when an update is available, 0 when up to date, and 1 when the
// running build is newer (e.g. a local build of an unreleased version).
func compareToLatest(current, latest string) int {
	if cmp, ok := model.CompareVersions(current, latest); ok {
		return cmp
	}
	if model.NormalizeVersion(current) == model.NormalizeVersion(latest) {
		return 0
	}
	return -1
}

// runDaemonReinstall runs `daemon reinstall` with the CLI that was just
// installed at cliPath. This process is still the previous release, so
// reinstalling in-process would write that release's service definition.
func runDaemonReinstall(ctx context.Context, cliPath string) error {
	cmd := exec.CommandContext(ctx, cliPath, "daemon", "reinstall")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// resolveDaemonDest returns the path the daemon binary should be written to.
// Update only runs for curl-installer CLIs, so the daemon always goes next to
// the CLI — never into a Homebrew prefix, where an unmanaged copy blocks
// `brew install` of the cask and shadows the curl daemon.
func resolveDaemonDest() string {
	return model.GetCurlInstallerDaemonPath()
}

// shouldReinstallDaemon decides whether to call commandDaemonReinstall after a
// binary swap.
func shouldReinstallDaemon(_ context.Context, skipFlag bool) bool {
	if skipFlag {
		return false
	}
	if runtime.GOOS == "windows" {
		return false
	}
	if _, err := model.ResolveDaemonBinaryPath(); err != nil {
		return false
	}
	installer, err := model.NewDaemonInstaller("", "", "")
	if err != nil {
		slog.Debug("skip daemon reinstall: installer factory failed", slog.Any("err", err))
		return false
	}
	if err := installer.Check(); err != nil {
		return false
	}
	return true
}
