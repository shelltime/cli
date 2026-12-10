package model

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidVaultName(t *testing.T) {
	for _, name := range []string{"A", "API_KEY", "OPENAI_API_KEY_2", strings.Repeat("A", VaultNameMaxLen)} {
		assert.True(t, ValidVaultName(name), name)
	}
	for _, name := range []string{"", "api_key", "Api", "1KEY", "_KEY", "API KEY", "API-KEY", strings.Repeat("A", VaultNameMaxLen+1)} {
		assert.False(t, ValidVaultName(name), name)
	}
}

func TestSuggestVaultName(t *testing.T) {
	assert.Equal(t, "API_KEY", SuggestVaultName("api_key"))
	assert.Equal(t, "OPENAI_API_KEY", SuggestVaultName(" openai-api key "))
	assert.Equal(t, "", SuggestVaultName("1password"), "still not a name")
	assert.Equal(t, "", SuggestVaultName(""))
}

func TestParseVaultTags(t *testing.T) {
	assert.Equal(t, []string{"a", "b", "c"}, ParseVaultTags("a, b,,c "))
	assert.Equal(t, []string{"a", "b"}, ParseVaultTags("a,", "b"))
	assert.Equal(t, []string{}, ParseVaultTags(""))
}
