package model

import (
	"regexp"
	"strings"
)

// vaultNamePattern is the server's rule for a vault item's name: upper case
// letters, digits and underscores, starting with a letter, no spaces.
var vaultNamePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// VaultNameMaxLen is the longest name the server takes.
const VaultNameMaxLen = 128

// NormalizeVaultName is name as the server keeps it: trimmed, ASCII letters
// upper-cased. The server matches names in any case, so api_key names
// API_KEY.
func NormalizeVaultName(name string) string {
	name = strings.TrimSpace(name)
	b := []byte(name)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

// ValidVaultName reports whether name can name a vault item, written the
// way the server keeps it (NormalizeVaultName).
func ValidVaultName(name string) bool {
	return len(name) <= VaultNameMaxLen && vaultNamePattern.MatchString(name)
}

// SuggestVaultName is name written the way a vault name has to be (upper
// case, other characters as underscores), or "" when that still isn't one.
func SuggestVaultName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r - 'a' + 'A')
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	s := b.String()
	if !ValidVaultName(s) {
		return ""
	}
	return s
}

// ParseVaultTags splits comma separated tags (one or several flag values),
// trimmed, without empty ones.
func ParseVaultTags(values ...string) []string {
	tags := []string{}
	for _, v := range values {
		for _, tag := range strings.Split(v, ",") {
			if tag = strings.TrimSpace(tag); tag != "" {
				tags = append(tags, tag)
			}
		}
	}
	return tags
}
