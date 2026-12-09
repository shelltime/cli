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

func TestRedactVaultValue(t *testing.T) {
	cases := map[string]string{
		`shelltime vault set --name=API_KEY --value=sk-123`:                       `shelltime vault set --name=API_KEY --value='***'`,
		`shelltime vault set --name API_KEY --value sk-123 --tags=a`:              `shelltime vault set --name API_KEY --value '***' --tags=a`,
		`shelltime vault set --value='a b c' --name=X`:                            `shelltime vault set --value='***' --name=X`,
		`shelltime vault set --value="a \"b\" c" --name=X`:                        `shelltime vault set --value='***' --name=X`,
		`shelltime vault set --value=abc\ def --name=X`:                           `shelltime vault set --value='***' --name=X`,
		`st vault set --value=x1 && echo done`:                                    `st vault set --value='***' && echo done`,
		`shelltime vault set --value=abc;ls`:                                      `shelltime vault set --value='***';ls`,
		`/usr/local/bin/shelltime vault set --name=A --value=$(pbpaste) --desc=x`: `/usr/local/bin/shelltime vault set --name=A --value='***' --desc=x`,
	}
	for in, want := range cases {
		assert.Equal(t, want, RedactVaultValue(in), in)
	}
	for _, untouched := range []string{
		`shelltime vault get API_KEY --full`,
		`shelltime vault set --name=API_KEY`,
		`mytool --value=42`,
		`git commit -m "vault work"`,
	} {
		assert.Equal(t, untouched, RedactVaultValue(untouched))
	}
}
