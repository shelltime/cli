//go:build unix

package commands

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The size a file had when looked at isn't trusted: what is read is checked
// again. A pipe has no size until it is read, like a file that grows.
func TestVaultReadFile_CheckedAsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	require.NoError(t, syscall.Mkfifo(path, 0o600))
	go func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return
		}
		defer f.Close()
		_, _ = f.WriteString(strings.Repeat("a", model.VaultFileMaxBytes+10))
	}()
	_, err := vaultReadFile(path, "")
	assert.ErrorContains(t, err, "app.log is larger than vault files can be: they are at most 256.0 KiB")
}
