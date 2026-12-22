package commands

// Legacy aliases retained so callers and tests referencing CursorCommand continue working
// seamlessly after the migration to `shelltime grok`.
var (
	CursorCommand          = GrokCommand
	CursorInstallCommand   = GrokInstallCommand
	CursorUninstallCommand = GrokUninstallCommand
)

var (
	commandCursorInstall   = commandGrokInstall
	commandCursorUninstall = commandGrokUninstall
)
