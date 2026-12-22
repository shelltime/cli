package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGrokSessionCwd(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "%2Fwork%2Fapp", "s1"), 0o755))
	hashed := filepath.Join(root, "long-path-hash")
	require.NoError(t, os.MkdirAll(filepath.Join(hashed, "s2"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(hashed, ".cwd"), []byte("/work/long\n"), 0o644))
	flat := filepath.Join(root, "s3")
	require.NoError(t, os.MkdirAll(flat, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(flat, "summary.json"), []byte(`{"info":{"id":"s3","cwd":"/work/flat"}}`), 0o644))

	roots := []string{filepath.Join(root, "missing"), root}
	assert.Equal(t, "/work/app", GrokSessionCwd(roots, "s1"))
	assert.Equal(t, "/work/long", GrokSessionCwd(roots, "s2"))
	assert.Equal(t, "/work/flat", GrokSessionCwd(roots, "s3"))
	for _, id := range []string{"", ".", "..", "../s1", "unknown"} {
		assert.Empty(t, GrokSessionCwd(roots, id), id)
	}
}

func TestUncachedInputTokens(t *testing.T) {
	assert.Nil(t, UncachedInputTokens(nil, new(5), nil))
	assert.Equal(t, 10, *UncachedInputTokens(new(10), nil, nil))
	assert.Equal(t, 1, *UncachedInputTokens(new(10), new(6), new(3)))
	assert.Equal(t, 0, *UncachedInputTokens(new(10), new(20), nil))
}
