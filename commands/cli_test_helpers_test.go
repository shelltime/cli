package commands

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

// parseTestCommand parses args against flags the way urfave/cli does for a command and
// returns the command, for tests that call an action's helpers directly.
func parseTestCommand(t *testing.T, flags []cli.Flag, args ...string) *cli.Command {
	t.Helper()
	cmd := &cli.Command{
		Name:   "test",
		Flags:  flags,
		Action: func(context.Context, *cli.Command) error { return nil },
	}
	require.NoError(t, cmd.Run(context.Background(), append([]string{"test"}, args...)))
	return cmd
}
