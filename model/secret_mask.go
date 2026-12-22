package model

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Data masking (dataMasking, on by default) hides the secrets in a command line, or in the
// text a coding agent's hooks send, before it is uploaded. It knows them in two ways:
//
//   - by their own shape, wherever they are: JSON Web Tokens, private key blocks, the keys of
//     services that start them with a fixed prefix (secretTokenPrefixes) and the password in
//     scheme://user:password@host;
//   - by what they are given to (secret_mask_words.go): PASSWORD=…, --api-key …, a header such
//     as X-Api-Key: …, "password": "…", and the short flags of common programs (mysql -p…,
//     curl -u user:…).
//
// It is best effort: a secret with no known shape that nothing names (`./deploy hunter2`)
// can't be told from any other word.
//
// The daemon masks every command of a batch, and builds a batch for each command it receives,
// so the common command, which holds none of this, only pays for a scan. The patterns that need
// a regular expression are compiled on first use, not by every `shelltime track` process.

// secretMasked replaces a secret.
const secretMasked = "***"

// MaskSensitiveTokens masks the API keys, tokens and passwords in a shell command, or in any
// text that may hold one: a prompt, or a tool's input as JSON. Masking its own output changes
// nothing.
func MaskSensitiveTokens(text string) string {
	if text == "" {
		return text
	}
	// A tool's input is JSON, whose strings are the command lines
	if (text[0] == '{' || text[0] == '[') && maskMayApply(text) {
		if v, ok := vaultDecodeJSON(text); ok {
			masked, changed := maskSecretJSON(v, 0)
			if !changed {
				return text
			}
			if out, err := vaultMarshalJSON(masked); err == nil {
				return out
			}
		}
	}
	return maskSecretLine(text)
}

// maskMayApply is the cheap test for JSON: decoding it is only worth it when something in it
// may be masked.
func maskMayApply(s string) bool {
	return maskSecretShapes(s) != s || hasSecretHint(s)
}

// maskSecretLine masks a command line or a text that isn't JSON.
func maskSecretLine(s string) string {
	s = maskSecretShapes(s)
	if !hasSecretHint(s) {
		return s
	}
	s = maskJSONPairs(s)
	return applySecretSpans(s, secretWordSpans(s, 0))
}

// maskSecretShapes masks the secrets that are known by their own shape.
func maskSecretShapes(s string) string {
	if strings.Contains(s, "PRIVATE KEY-----") {
		s = maskPrivateKeys(s)
	}
	if strings.Contains(s, "ey") {
		s = maskJWTs(s)
	}
	s = maskPrefixedTokens(s)
	if strings.Contains(s, "://") {
		s = maskURLPasswords(s)
	}
	return s
}

// maskSecretJSON masks decoded JSON: every string, the value of a key that names a secret, and
// argument lists (["mysql", "-psecret"]). It copies what it changes.
func maskSecretJSON(v any, depth int) (any, bool) {
	if depth > vaultRedactMaxDepth {
		// Too deep to follow: mask it as text instead
		if raw, err := vaultMarshalJSON(v); err == nil && maskSecretLine(raw) != raw {
			return secretMasked, true
		}
		return v, false
	}
	switch x := v.(type) {
	case string:
		if t := strings.TrimSpace(x); t != "" && (t[0] == '{' || t[0] == '[') {
			if inner, ok := vaultDecodeJSON(x); ok {
				r, changed := maskSecretJSON(inner, depth+1)
				if !changed {
					return v, false
				}
				if out, err := vaultMarshalJSON(r); err == nil {
					return out, true
				}
			}
		}
		masked := maskSecretLine(x)
		return masked, masked != x
	case []any:
		out, changed := maskSecretArgv(x)
		for i, e := range out {
			if r, ok := maskSecretJSON(e, depth+1); ok {
				if !changed {
					out = slices.Clone(out)
					changed = true
				}
				out[i] = r
			}
		}
		return out, changed
	case map[string]any:
		var out map[string]any
		for k, e := range x {
			var r any
			var ok bool
			if isSecretName(k) {
				r, ok = maskSecretJSONValue(k, e, depth+1)
			} else {
				r, ok = maskSecretJSON(e, depth+1)
			}
			if ok {
				if out == nil {
					out = make(map[string]any, len(x))
					for k, e := range x {
						out[k] = e
					}
				}
				out[k] = r
			}
		}
		if out == nil {
			return v, false
		}
		return out, true
	}
	return v, false
}

// maskSecretJSONValue masks the value of name, which names a secret: a string or a number, each
// one in a list, and in an object ({"password": {"value": "…"}}) each one but those that only
// describe the secret.
func maskSecretJSONValue(name string, v any, depth int) (any, bool) {
	if depth > vaultRedactMaxDepth {
		return secretMasked, true
	}
	switch x := v.(type) {
	case string:
		if isSecretPlaceholder(x) || isSecretReference(x) || isSecretPath(name, x) {
			return v, false
		}
		return secretMasked, true
	case json.Number:
		if isSecretPlaceholder(x.String()) {
			return v, false
		}
		return secretMasked, true
	case []any:
		out, changed := x, false
		for i, e := range x {
			if r, ok := maskSecretJSONValue(name, e, depth+1); ok {
				if !changed {
					out = slices.Clone(x)
					changed = true
				}
				out[i] = r
			}
		}
		return out, changed
	case map[string]any:
		out, changed := x, false
		for k, e := range x {
			var r any
			var ok bool
			switch {
			case isSecretName(k):
				r, ok = maskSecretJSONValue(k, e, depth+1)
			case slices.Contains(secretDescriptions, strings.ToLower(k)):
				r, ok = maskSecretJSON(e, depth+1)
			default:
				r, ok = maskSecretJSONValue(name, e, depth+1)
			}
			if ok {
				if !changed {
					out = maps.Clone(x)
					changed = true
				}
				out[k] = r
			}
		}
		return out, changed
	}
	return v, false
}

// secretDescriptions are the fields that say something about a secret in an object named after
// it: a JSON schema's, a reference's, or whose it is.
var secretDescriptions = []string{
	"type", "name", "title", "description", "format", "kind", "label", "required", "pattern",
	"minlength", "maxlength", "user", "username", "email", "host", "hostname", "port", "url", "path", "file", "env",
}

// maskSecretArgv masks an argument list by reading it as the command line it stands for. A
// list with anything but strings in it isn't one.
func maskSecretArgv(list []any) ([]any, bool) {
	if len(list) < 2 {
		return list, false
	}
	words := make([]vaultWord, 0, len(list))
	var line strings.Builder
	for _, e := range list {
		arg, ok := e.(string)
		if !ok {
			return list, false
		}
		start := line.Len()
		line.WriteString(arg)
		words = append(words, vaultWord{start: start, end: line.Len(), lit: arg})
		line.WriteByte(' ')
	}
	s := line.String()
	if !hasSecretHint(s) {
		return list, false
	}
	spans := sortSecretSpans(secretSpansOf(s, words, -1))
	if len(spans) == 0 {
		return list, false
	}
	out := slices.Clone(list)
	changed := false
	for i, w := range words {
		var own []vaultSpan
		for _, sp := range spans {
			if sp.start >= w.start && sp.end <= w.end {
				own = append(own, vaultSpan{sp.start - w.start, sp.end - w.start, sp.repl})
			}
		}
		if r := applyVaultSpans(w.lit, own); r != w.lit {
			out[i] = r
			changed = true
		}
	}
	return out, changed
}

// jwtTokenPattern is a JSON Web Token: three parts of base64url, the first a JSON object, so
// it starts with ey and an upper case letter. Its last two parts may be short.
var jwtTokenPattern = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`ey[A-Z][a-zA-Z0-9_-]*\.[a-zA-Z0-9_-]+\.[a-zA-Z0-9_-]+`)
})

// maskJWTs masks JSON Web Tokens, all but the first and last 4 characters.
func maskJWTs(s string) string {
	if !mayHoldJWT(s) {
		return s
	}
	var spans []vaultSpan
	for i := 0; ; {
		m := jwtTokenPattern().FindStringIndex(s[i:])
		if m == nil {
			break
		}
		start, end := i+m[0], i+m[1]
		// keyStore.b.c is a word that holds ey. A token can follow a letter or a digit too
		// (Bearer%20eyJ…), but its first part is longer: {"alg":"HS256"} takes 20 characters
		if start > 0 && isAlnum(s[start-1]) && strings.IndexByte(s[start:end], '.') < 16 {
			i = start + len("ey")
			continue
		}
		repl := secretMasked
		if end-start > 8 {
			repl = s[start:start+4] + secretMasked + s[end-4:end]
		}
		spans = append(spans, vaultSpan{start, end, repl})
		i = end
	}
	return applyVaultSpans(s, spans)
}

// mayHoldJWT reports whether s holds the start of a JSON Web Token, so that a word like key
// doesn't cost a regular expression.
func mayHoldJWT(s string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], "ey")
		if j < 0 {
			return false
		}
		i += j + 2
		if i < len(s) && s[i] >= 'A' && s[i] <= 'Z' {
			return true
		}
	}
}

// maskPrivateKeys masks the body of PEM private keys. One without an end runs to the end of s.
func maskPrivateKeys(s string) string {
	const begin, tail = "-----BEGIN ", "PRIVATE KEY-----"
	var spans []vaultSpan
	for i := 0; ; {
		b := strings.Index(s[i:], begin)
		if b < 0 {
			break
		}
		label := i + b + len(begin)
		t := strings.Index(s[label:], "-----")
		if t < 0 {
			break
		}
		body := label + t + len("-----")
		if !strings.HasSuffix(s[label:body], tail) {
			i = label
			continue
		}
		end := len(s)
		if e := strings.Index(s[body:], "-----END "); e >= 0 {
			end = body + e
		}
		if body < end {
			spans = append(spans, vaultSpan{body, end, secretMasked})
		}
		i = end
	}
	return applyVaultSpans(s, spans)
}

// secretTokenPrefix is how the keys of a service start.
type secretTokenPrefix struct {
	prefix string
	// min is how many characters follow the prefix at least
	min int
	// extra are the characters a key has besides letters and digits
	extra string
}

// secretTokenPrefixes are the keys known by how they start. The masked key keeps the prefix,
// which says whose it was. Publishable keys (Stripe's pk_live_) are not secrets. A longer
// prefix goes before the one it starts with.
var secretTokenPrefixes = []secretTokenPrefix{
	// AI providers
	{"sk-ant-", 16, "_-"}, {"sk-proj-", 16, "_-"}, {"sk-or-", 16, "_-"}, {"sk-", 16, "_-"},
	{"xai-", 20, "_-"}, {"gsk_", 20, ""}, {"hf_", 20, ""}, {"r8_", 20, ""}, {"pplx-", 20, ""},
	// Code hosts and registries
	{"ghp_", 20, ""}, {"gho_", 20, ""}, {"ghu_", 20, ""}, {"ghs_", 20, "_-."}, {"ghr_", 20, ""},
	{"github_pat_", 20, "_"},
	{"glpat-", 16, "_-."}, {"gldt-", 16, "_-"}, {"glrt-", 16, "_-."}, {"glcbt-", 16, "_-"},
	{"npm_", 30, ""}, {"pypi-", 30, "_-"}, {"rubygems_", 30, ""}, {"dckr_pat_", 20, "_-"},
	{"dckr_oat_", 20, "_-"}, {"ATATT3", 30, "_-="}, {"ATBB", 28, ""},
	// Clouds and hosting
	{"AKIA", 16, ""}, {"ASIA", 16, ""}, {"AIza", 30, "_-"}, {"ya29.", 20, "_-."}, {"GOCSPX-", 20, "_-"},
	{"dop_v1_", 32, ""}, {"doo_v1_", 32, ""}, {"dor_v1_", 32, ""}, {"tskey-", 16, "-"},
	{"hvs.", 20, "_-"}, {"hvb.", 20, "_-"}, {"dp.pt.", 20, ""}, {"dp.st.", 20, "_-."}, {"pul-", 32, ""},
	{"sbp_", 32, ""}, {"sb_secret_", 16, "_-"}, {"dapi", 32, "-"}, {"AGE-SECRET-KEY-1", 40, ""},
	// Services
	{"sk_live_", 16, ""}, {"sk_test_", 16, ""}, {"rk_live_", 16, ""}, {"rk_test_", 16, ""}, {"whsec_", 16, "+/="},
	{"xoxa-", 10, "-"}, {"xoxb-", 10, "-"}, {"xoxe-", 10, "-"}, {"xoxe.", 10, "-."}, {"xoxp-", 10, "-"},
	{"xoxr-", 10, "-"}, {"xoxs-", 10, "-"}, {"xoxc-", 10, "-"}, {"xoxd-", 10, "-%"}, {"xapp-", 10, "-"},
	{"SG.", 20, "_-."}, {"shpat_", 20, ""}, {"shpss_", 20, ""}, {"shpca_", 20, ""}, {"shppa_", 20, ""},
	{"lin_api_", 20, ""}, {"ntn_", 20, ""}, {"figd_", 20, "_-"}, {"glsa_", 20, "_"}, {"glc_", 20, "+/="},
	{"sntrys_", 20, "_-+/="}, {"sntryu_", 20, ""}, {"PMAK-", 20, "-"}, {"xaat-", 20, "-"}, {"xapt-", 20, "-"},
	{"st_v1_", 16, "_-"},
	// Addresses whose path is the secret
	{"hooks.slack.com/services/", 16, "/"}, {"hooks.slack.com/workflows/", 16, "/"},
	{"discord.com/api/webhooks/", 16, "/_-"}, {"discordapp.com/api/webhooks/", 16, "/_-"},
	{"api.telegram.org/bot", 20, ":_-"},
}

// secretTokensByFirst is secretTokenPrefixes by first character, in the same order.
var secretTokensByFirst = sync.OnceValue(func() *[256][]secretTokenPrefix {
	var table [256][]secretTokenPrefix
	for _, p := range secretTokenPrefixes {
		table[p.prefix[0]] = append(table[p.prefix[0]], p)
	}
	return &table
})

// maskPrefixedTokens masks the keys that start with one of secretTokenPrefixes.
func maskPrefixedTokens(s string) string {
	table := secretTokensByFirst()
	var spans []vaultSpan
	for i := 0; i < len(s); i++ {
		prefixes := table[s[i]]
		if prefixes == nil || (i > 0 && isAlnum(s[i-1])) {
			continue
		}
		for _, p := range prefixes {
			if !strings.HasPrefix(s[i:], p.prefix) {
				continue
			}
			start := i + len(p.prefix)
			end, digit := start, false
			for end < len(s) && (isAlnum(s[end]) || strings.IndexByte(p.extra, s[end]) >= 0) {
				digit = digit || (s[end] >= '0' && s[end] <= '9')
				end++
				// A key has one early on; without this limit sk-sk-sk-… is read again from each sk-
				if !digit && end-start == 64 {
					break
				}
			}
			// Every real key has a digit; sk-learn-something-long is a name
			if end-start < p.min || !digit {
				continue
			}
			spans = append(spans, vaultSpan{start, end, secretMasked})
			i = end - 1
			break
		}
	}
	return applyVaultSpans(s, spans)
}

// maskURLPasswords masks the password in scheme://user:password@host, and a long token given
// as the user of a web address (https://<token>@github.com/…).
func maskURLPasswords(s string) string {
	var spans []vaultSpan
	for i := 0; ; {
		j := strings.Index(s[i:], "://")
		if j < 0 {
			break
		}
		scheme := s[:i+j]
		start := i + j + len("://")
		i = start
		web := hasSuffixFold(scheme, "http") || hasSuffixFold(scheme, "https")

		userEnd := start
		for userEnd < len(s) && !strings.ContainsRune(":@/?# \t\r\n'\"`<>\\|", rune(s[userEnd])) {
			userEnd++
		}
		if userEnd == len(s) {
			break
		}
		if s[userEnd] == '@' {
			if user := s[start:userEnd]; web && len(user) >= 20 && looksRandom(user) {
				spans = append(spans, vaultSpan{start, userEnd, secretMasked})
			}
			continue
		}
		if s[userEnd] != ':' {
			continue
		}

		// The password ends at the last @ before the path. One typed with a / in it isn't
		// valid, but the clients of databases take it, and it is no less secret. Only digits
		// before the / are a port: ssh://host:22/repo@v1.
		pass, at := userEnd+1, -1
		inPath := false
		for k := pass; k < len(s); k++ {
			c := s[k]
			// The next address starts over
			if strings.IndexByte(" \t\r\n'\"`<>", c) >= 0 || strings.HasPrefix(s[k:], "://") {
				break
			}
			if c == '/' || c == '?' || c == '#' {
				if web || at >= 0 || isDigits(s[pass:k]) {
					break
				}
				inPath = true
			}
			if c == '@' {
				at = k
				if inPath {
					break
				}
			}
		}
		if at <= pass {
			continue
		}
		password := s[pass:at]
		// docker://alpine:3.20@sha256:… is a tag and a digest
		if strings.HasPrefix(s[at+1:], "sha256:") || isSecretPlaceholder(password) || isSecretReference(password) {
			continue
		}
		spans = append(spans, vaultSpan{pass, at, secretMasked})
		i = at
	}
	return applyVaultSpans(s, spans)
}

// jsonPairPattern is the start of a "name": "value" pair up to the value's opening quote or
// bracket, or with the whole of a number. The quotes are escaped or not.
var jsonPairPattern = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\\*["']([A-Za-z0-9_.-]{2,64})\\*["']\s*:\s*(\\*["']|\[|-?[0-9][0-9A-Za-z.+-]*)`)
})

// maskJSONPairs masks the values of JSON pairs whose name is a secret's, in a text that isn't
// JSON as a whole: curl -d '{"password":"…"}'.
func maskJSONPairs(s string) string {
	if !strings.Contains(s, `":`) && !strings.Contains(s, `" :`) && !strings.Contains(s, `':`) {
		return s
	}
	var spans []vaultSpan
	masked := 0
	for _, m := range jsonPairPattern().FindAllStringSubmatchIndex(s, -1) {
		name := s[m[2]:m[3]]
		// One in a list that is masked already is no pair of its own
		if m[0] < masked || !isSecretName(name) {
			continue
		}
		start, quote := m[1], s[m[4]:m[5]]
		end := start
		switch c := quote[len(quote)-1]; {
		case c == '[':
			end = len(s)
			if j := strings.IndexByte(s[start:], ']'); j >= 0 {
				end = start + j
			}
			masked = end
		case c != '"' && c != '\'':
			start, quote = m[4], ""
		}
		for quote != "" && quote != "[" {
			j := strings.Index(s[end:], quote)
			if j < 0 {
				end = len(s)
				break
			}
			end += j
			// A quote behind another backslash is part of the value
			if end == start || s[end-1] != '\\' {
				break
			}
			end += len(quote)
		}
		if value := s[start:end]; value != "" && !isSecretPlaceholder(value) && !isSecretReference(value) && !isSecretPath(name, value) {
			spans = append(spans, vaultSpan{start, end, secretMasked})
		}
	}
	return applyVaultSpans(s, spans)
}

// applySecretSpans applies spans in any order; of two that overlap, the one that starts first.
func applySecretSpans(s string, spans []vaultSpan) string {
	return applyVaultSpans(s, sortSecretSpans(spans))
}

func sortSecretSpans(spans []vaultSpan) []vaultSpan {
	slices.SortStableFunc(spans, func(a, b vaultSpan) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return b.end - a.end
	})
	return spans
}

// maskToken masks all but the first and last 4 characters of a token.
func maskToken(token string) string {
	if len(token) <= 8 {
		return strings.Repeat("*", len(token))
	}
	return token[:4] + strings.Repeat("*", len(token)-8) + token[len(token)-4:]
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func isAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func hasSuffixFold(s, suffix string) bool {
	return len(s) >= len(suffix) && strings.EqualFold(s[len(s)-len(suffix):], suffix)
}

// looksRandom reports whether s mixes letters and digits and nothing but a key's characters.
func looksRandom(s string) bool {
	letter, digit := false, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			digit = true
		case isAlnum(c):
			letter = true
		case strings.IndexByte("_-.~+/=", c) < 0:
			return false
		}
	}
	return letter && digit
}
