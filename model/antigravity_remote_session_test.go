package model

import (
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAntigravityRemoteSessionID_MadeOnceThenKept(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	id, err := AntigravityRemoteSessionID()
	require.NoError(t, err)
	assert.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, id)

	again, err := AntigravityRemoteSessionID()
	require.NoError(t, err)
	assert.Equal(t, id, again, "every command of the VM gets the same session")

	data, err := os.ReadFile(GetStoragePath(antigravityRemoteSessionFile))
	require.NoError(t, err)
	assert.Equal(t, id+"\n", string(data))
	entries, err := os.ReadDir(GetBaseStoragePath())
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file is left behind")
}

// The agent often runs commands together: they all get the session the first one made
func TestAntigravityRemoteSessionID_CallsAtOnceAgree(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	const n = 16
	ids := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids[i], errs[i] = AntigravityRemoteSessionID()
		}()
	}
	wg.Wait()

	for i := range n {
		require.NoError(t, errs[i])
		assert.Equal(t, ids[0], ids[i])
	}
	stored, err := AntigravityRemoteSessionID()
	require.NoError(t, err)
	assert.Equal(t, ids[0], stored)
}

func TestAntigravityRemoteSessionID_KeepsAStoredOne(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	require.NoError(t, os.MkdirAll(GetBaseStoragePath(), 0o755))
	require.NoError(t, os.WriteFile(GetStoragePath(antigravityRemoteSessionFile), []byte(" 6cd07353-4c2c-454e-8641-027b858b802d \n"), 0o600))

	id, err := AntigravityRemoteSessionID()
	require.NoError(t, err)
	assert.Equal(t, "6cd07353-4c2c-454e-8641-027b858b802d", id)
}

func TestAntigravityRemoteSessionID_RefusesWhatIsNoID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	require.NoError(t, os.MkdirAll(GetBaseStoragePath(), 0o755))
	require.NoError(t, os.WriteFile(GetStoragePath(antigravityRemoteSessionFile), []byte("not an id\n"), 0o600))

	_, err := AntigravityRemoteSessionID()
	assert.Error(t, err)
}
