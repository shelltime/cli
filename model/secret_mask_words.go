package model

import (
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
)

// secretHints are the words a line holds, in any case, when something in it may name a secret:
// parts of the names isSecretName knows, and the programs whose short flags take one. Only a
// line with one of them is split into words.
var secretHints = []string{
	"pass", "pwd", "secret", "token", "key", "auth", "credential", "bearer", "cookie", "identified",
	"curl", "http ", "https ", "xh ", "mysql", "mariadb", "redis-cli", "valkey-cli", "mongo", "cqlsh",
	"login", "zip", "7z", "rar", "ldap", "sqlcmd", "bcp", "mosquitto", "smbclient", "rpcclient", "openssl",
	"sudo -s",
}

var secretHintsByFirst = sync.OnceValue(func() *[256][]string {
	var table [256][]string
	for _, h := range secretHints {
		table[h[0]] = append(table[h[0]], h)
		if c := h[0]; c >= 'a' && c <= 'z' {
			table[c-'a'+'A'] = table[c]
		}
	}
	return &table
})

func hasSecretHint(s string) bool {
	table := secretHintsByFirst()
	for i := 0; i < len(s); i++ {
		for _, h := range table[s[i]] {
			if len(s)-i >= len(h) && strings.EqualFold(s[i:i+len(h)], h) {
				return true
			}
		}
	}
	return false
}

// secretNameEndings are how the name of a variable, a flag, a header or a field that holds a
// secret ends, in lower case without separators: DB_PASSWORD, --api-key, clientSecret,
// X-Auth-Token. A name that goes on says something about the secret instead
// (PASSWORD_FILE, token_type, --password-stdin).
var secretNameEndings = []string{
	"password", "passwd", "passphrase", "passcode", "secret", "token", "credential", "credentials",
	"apikey", "accesskey", "secretkey", "privatekey", "accountkey", "encryptionkey", "signingkey",
	"masterkey", "authkey", "sharedkey", "sharedaccesskey", "servicekey", "servicerolekey", "licensekey",
	"secretstring", "oauth2bearer",
}

// secretNames are whole names, in the same form.
var secretNames = []string{
	"pass", "sshpass", "dbpass", "userpass", "storepass", "keypass", "mysqlpass", "ftppass",
	"pgpass", "auth", "rediscliauth", "basicauth", "proxyauth", "httpauth", "sharedaccesssignature",
}

// isSecretName reports whether name is what a secret is given to.
func isSecretName(name string) bool {
	name = strings.TrimLeft(name, "-")
	if name == "" || len(name) > 128 || name == "PWD" || name == "OLDPWD" {
		return false
	}
	var b strings.Builder
	b.Grow(len(name))
	for i := 0; i < len(name); i++ {
		if c := name[i]; c != '_' && c != '-' && c != '.' {
			b.WriteByte(c)
		}
	}
	flat := strings.ToLower(b.String())
	switch flat {
	case "usersigningkey": // git's, a public key's id
		return false
	case "auth":
		// --auth and auth= mostly pick a method; npm's _auth is the credential
		return strings.HasPrefix(name, "_")
	}
	if strings.HasSuffix(flat, "pertoken") { // input_cost_per_token, a price
		return false
	}
	if slices.Contains(secretNames, flat) {
		return true
	}
	for _, e := range secretNameEndings {
		if strings.HasSuffix(flat, e) {
			return true
		}
	}
	// Short endings need a word of their own: DB_PASS and dbPass, not bypass
	for _, e := range []string{"pass", "pwd", "auth"} {
		if !strings.HasSuffix(flat, e) {
			continue
		}
		at := len(name) - len(e)
		if at <= 0 {
			return e == "pwd"
		}
		if strings.IndexByte("_-.", name[at-1]) >= 0 || (name[at] < 'a' && name[at-1] >= 'a') {
			return true
		}
	}
	return false
}

// secretHeaders are the header names whose value is a secret besides those isSecretName knows.
func isSecretHeader(name string) bool {
	switch strings.ToLower(name) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie":
		return true
	}
	return strings.ContainsAny(name, "-_") && isSecretName(name)
}

// isSecretPlaceholder reports whether value is no secret: nothing, a switch, a value masked
// already or a stand-in from documentation.
func isSecretPlaceholder(value string) bool {
	switch strings.ToLower(strings.Trim(value, `'"`)) {
	case "", "-", "true", "false", "yes", "no", "on", "off", "null", "nil", "none", "undefined", "0", "1", "...", `\`, secretMasked:
		return true
	}
	i := strings.Index(value, secretMasked)
	if i < 0 {
		return false
	}
	// eyJh***3456 and sk-ant-***: what the masking by shape left
	head, tail := value[:i], value[i+len(secretMasked):]
	if strings.HasPrefix(head, "ey") && len(head) == 4 && len(tail) == 4 {
		return true
	}
	return tail == "" && slices.ContainsFunc(secretTokenPrefixes, func(p secretTokenPrefix) bool { return p.prefix == head })
}

// isSecretReference reports whether a value as typed only says where the secret is: $VAR,
// "${VAR}", $(command), %VAR%, {{ .Env.VAR }}, op://vault/item. It is what a careful command looks like, and
// worth keeping. A variable in single quotes isn't one.
func isSecretReference(typed string) bool {
	v := typed
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
	}
	switch {
	case v == "":
		return true
	case strings.HasPrefix(v, "op://"), strings.HasSuffix(v, "}}") && (strings.HasPrefix(v, "${{") || strings.HasPrefix(v, "{{")):
		return true
	case v[0] == '{' && v[len(v)-1] == '}':
		// {token} in a template
		return isVariableName(v[1 : len(v)-1])
	case strings.HasPrefix(v, "$("):
		next, closed := vaultSkipParens(v, 2)
		return closed && next == len(v)
	case strings.HasPrefix(v, "`"):
		next, closed := vaultSkipBacktick(v, 1)
		return closed && next == len(v)
	case strings.HasPrefix(v, "${") && strings.HasSuffix(v, "}"):
		// ${VAR:-default} may hold the secret as its default
		return isVariableName(strings.TrimRight(v[2:len(v)-1], ":-=?+"))
	case v[0] == '$':
		return isVariableName(strings.TrimPrefix(v[1:], "env:"))
	case v[0] == '%' && len(v) > 2 && v[len(v)-1] == '%':
		return isVariableName(v[1 : len(v)-1])
	}
	return false
}

func isVariableName(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isAlnum(s[i]) && s[i] != '_' {
			return false
		}
	}
	return s != ""
}

// isSecretPath reports whether the value of name is the path of the file that holds the
// secret: --private-key ~/.ssh/deploy, pwd=/srv.
func isSecretPath(name, value string) bool {
	flat := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(name))
	for _, e := range []string{"key", "credential", "credentials", "pwd"} {
		if !strings.HasSuffix(flat, e) {
			continue
		}
		for _, p := range []string{"/", "./", "../", "~"} {
			// An AWS secret key is base64 and may start with a /
			if strings.HasPrefix(value, p) && !(p == "/" && len(value) >= 40 && strings.Count(value, "/") < 4) {
				return true
			}
		}
		for _, ext := range []string{".pem", ".key", ".json", ".p8", ".p12", ".pub", ".txt"} {
			if strings.HasSuffix(value, ext) {
				return true
			}
		}
	}
	return false
}

// secretFlagRule is how a program takes a secret in a short flag.
type secretFlagRule struct {
	flags []string
	// glued is -pSECRET, spaced is -p SECRET
	glued, spaced bool
	// after is what comes before the secret in the value (user:SECRET); without it in the
	// value there is no secret
	after byte
	// first is a program that runs another: only the flags before its first argument are its own
	first bool
}

var (
	secretUserPass   = secretFlagRule{flags: []string{"-u", "-U", "--user", "--proxy-user"}, glued: true, spaced: true, after: ':'}
	secretHTTPieAuth = secretFlagRule{flags: []string{"-a", "--auth"}, glued: true, spaced: true, after: ':'}
	secretCookie     = secretFlagRule{flags: []string{"-b", "--cookie"}, glued: true, spaced: true, after: '='}
	secretPGlued     = secretFlagRule{flags: []string{"-p"}, glued: true}
	secretP          = secretFlagRule{flags: []string{"-p"}, glued: true, spaced: true}
	secretPUpper     = secretFlagRule{flags: []string{"-P"}, glued: true, spaced: true}
)

// secretProgramRules are the rules of the program called name.
func secretProgramRules(name string) []secretFlagRule {
	switch name {
	case "curl":
		return []secretFlagRule{secretUserPass, secretCookie}
	case "http", "https", "xh", "xhs":
		return []secretFlagRule{secretHTTPieAuth}
	case "redis-cli", "valkey-cli":
		return []secretFlagRule{{flags: []string{"-a"}, spaced: true}}
	case "sshpass":
		return []secretFlagRule{{flags: []string{"-p"}, glued: true, spaced: true, first: true}}
	case "mongo", "mongosh", "mongodump", "mongorestore", "mongoimport", "mongoexport", "mongostat", "mongotop", "cqlsh":
		return []secretFlagRule{secretP}
	case "zip", "unzip", "zipcloak", "sqlcmd", "bcp", "mosquitto_pub", "mosquitto_sub":
		return []secretFlagRule{secretPUpper}
	case "7z", "7za", "7zr", "7zz", "rar", "unrar":
		return []secretFlagRule{{flags: []string{"-hp", "-p"}, glued: true}}
	case "ldapsearch", "ldapmodify", "ldapadd", "ldapdelete", "ldappasswd", "ldapwhoami", "ldapcompare", "ldapmodrdn":
		return []secretFlagRule{{flags: []string{"-w", "-s"}, glued: false, spaced: true}}
	case "smbclient", "rpcclient", "smbmap":
		return []secretFlagRule{{flags: []string{"-U", "--user"}, glued: true, spaced: true, after: '%'}}
	case "openssl":
		return []secretFlagRule{{flags: []string{"-k", "-K", "-hmac"}, spaced: true}}
	}
	if strings.HasPrefix(name, "mysql") || strings.HasPrefix(name, "mariadb") {
		return []secretFlagRule{secretPGlued}
	}
	return nil
}

// secretProseWords follow a flag in a sentence about it ("add a --token option").
var secretProseWords = []string{
	"flag", "flags", "option", "options", "argument", "arguments", "param", "parameter", "and", "or", "is", "to",
	"for", "the", "with", "in", "from", "as", "when", "if", "was", "are", "should", "instead",
}

// secretWordSpans finds the secrets a command line gives to something that names them.
// Quoted strings and substitutions are read as command lines of their own.
func secretWordSpans(s string, depth int) []vaultSpan {
	if depth > vaultRedactMaxDepth {
		if hasSecretHint(s) {
			return []vaultSpan{{0, len(s), secretMasked}}
		}
		return nil
	}
	words, unterminated := vaultLex(s)
	spans := secretSpansOf(s, words, unterminated)
	if depth > 0 {
		spans = append(spans, secretCookieSpans(s)...)
	}
	for _, w := range words {
		for _, n := range w.nested {
			spans = append(spans, secretNestedSpans(s, n, depth)...)
		}
	}
	return spans
}

// secretNestedSpans reads a quoted string or substitution inside a word.
func secretNestedSpans(s string, n vaultNested, depth int) []vaultSpan {
	raw := s[n.start:n.end]
	if !hasSecretHint(raw) {
		return nil
	}
	text := raw
	var pos []int
	switch n.kind {
	case '"':
		text, pos = vaultUnescape(raw, "\"\\$`")
	case '`':
		text, pos = vaultUnescape(raw, "\\$`")
	}
	inner := secretWordSpans(text, depth+1)
	for i := range inner {
		sp := &inner[i]
		if pos != nil {
			sp.start, sp.end = pos[sp.start], pos[sp.end]
		}
		sp.start += n.start
		sp.end += n.start
	}
	return inner
}

// secretCookieSpans masks a Cookie header that fills a quoted string: its value has ; in it,
// which would end a command.
func secretCookieSpans(s string) []vaultSpan {
	name, value, ok := strings.Cut(s, ":")
	if !ok || (!strings.EqualFold(name, "cookie") && !strings.EqualFold(name, "set-cookie")) {
		return nil
	}
	trimmed := strings.TrimLeft(value, " ")
	if isSecretPlaceholder(trimmed) || isSecretReference(trimmed) {
		return nil
	}
	return []vaultSpan{{len(s) - len(trimmed), len(s), secretMasked}}
}

// secretFinder reads the words of one command line.
type secretFinder struct {
	s            string
	words        []vaultWord
	unterminated int
	spans        []vaultSpan
}

// secretSpansOf finds the secrets among words, which are parts of s. It doesn't look into
// quoted strings.
func secretSpansOf(s string, words []vaultWord, unterminated int) []vaultSpan {
	f := &secretFinder{s: s, words: words, unterminated: unterminated}
	for start := 0; start < len(words); {
		if words[start].op {
			start++
			continue
		}
		end := start
		for end < len(words) && !words[end].op {
			end++
		}
		f.command(start, end)
		start = end
	}
	return f.spans
}

// command reads one simple command: words[start:end].
func (f *secretFinder) command(start, end int) {
	var rules []secretFlagRule
	program := ""
	// seen says which words that change the meaning of the next ones came before
	var setting, configuring, storing, secretStore bool
	for k := start; k < end; k++ {
		w := f.words[k]
		f.assignments(k, secretStore && (!strings.HasPrefix(w.lit, "-") || strings.HasPrefix(w.lit, fromLiteral)))

		next := -1
		if k+1 < end {
			next = k + 1
		}
		lower := strings.ToLower(w.lit)

		if f.header(k, end) || f.spacedAssignment(k, end) {
			continue
		}
		if strings.HasPrefix(w.lit, "-") {
			if next >= 0 && f.longFlag(k, next) {
				k = next
				continue
			}
			if used := f.shortFlag(rules, k, next); used {
				k = next
				continue
			}
			if secretStore && next >= 0 {
				switch lower {
				case "-b", "--body":
					f.maskWord(next, 0)
					k = next
				case "--from-literal":
					f.assignments(next, true)
					k = next
				}
			}
			continue
		}

		// openssl … -passin pass:SECRET
		if program == "openssl" && strings.HasPrefix(w.lit, "pass:") {
			f.maskWord(k, len("pass:"))
			continue
		}
		// PASSWORD 'x' and IDENTIFIED BY 'x' in SQL
		if next >= 0 && k > start && f.quoted(next) {
			before := strings.ToLower(f.words[k-1].lit)
			if (lower == "password" && slices.Contains([]string{"with", "encrypted", "user", "set"}, before)) ||
				(lower == "by" && before == "identified") {
				f.maskWord(next, 0)
				k = next
				continue
			}
		}
		// redis-cli AUTH SECRET
		if lower == "auth" && next >= 0 && (program == "redis-cli" || program == "valkey-cli") {
			f.maskWord(end-1, 0)
			return
		}
		// aws configure set aws_secret_access_key SECRET, set -gx API_KEY SECRET (fish)
		if (setting || configuring) && next >= 0 && isSecretName(w.lit[strings.LastIndexByte(w.lit, ':')+1:]) &&
			!strings.HasPrefix(f.words[next].lit, "-") {
			f.maskWord(next, 0)
			k = next
			continue
		}

		storing = storing || isStoreVerb(w.lit)
		switch lower {
		case "set", "setenv":
			// at the start of the command, not in "always set the token …"
			setting = setting || k == start
		case "config", "configure":
			configuring = configuring || (k > start && k <= start+2)
		case "put", "write":
			// vault kv put secret/app key=value
			secretStore = secretStore || program == "vault"
		case "secret", "secrets":
			// gh secret set, fly secrets set, kubectl create secret
			secretStore = secretStore || storing || (next >= 0 && isStoreVerb(f.words[next].lit))
		case "login":
			switch program {
			case "docker", "podman", "nerdctl", "buildah", "skopeo", "helm", "oras", "crane", "az":
				rules = []secretFlagRule{secretP}
			}
		}
		if len(rules) == 1 && rules[0].first {
			rules = nil
		}
		name := path.Base(w.lit)
		if r := secretProgramRules(name); r != nil {
			program, rules = name, r
		} else if program == "" && !strings.Contains(w.lit, "=") && lower != "sudo" && lower != "env" && lower != "command" {
			program = name
		}
	}

	f.htpasswd(start, end)
	f.pipedSecret(start, end)
}

// isStoreVerb reports whether a word is what a secret store's command does with a secret.
func isStoreVerb(word string) bool {
	switch word {
	case "set", "put", "create", "add", "import":
		return true
	}
	return false
}

// maskWord masks a word from its offset-th character on, unless it holds no secret. offset
// counts characters that were typed unquoted.
func (f *secretFinder) maskWord(k, offset int) {
	w := f.words[k]
	raw := f.s[w.start:w.end]
	if offset > len(raw) || !strings.HasPrefix(raw, w.lit[:min(offset, len(w.lit))]) {
		// The part before the secret is quoted too: write it back unquoted
		if offset <= len(w.lit) && !isSecretPlaceholder(w.lit[offset:]) {
			f.add(k, w.start, w.end, vaultFlagPrefix(w.lit[:offset])+secretMasked)
		}
		return
	}
	value := raw[offset:]
	if isSecretPlaceholder(value) || isSecretReference(value) {
		return
	}
	f.add(k, w.start+offset, w.end, secretMasked)
}

// add masks a part of word k. A quoted value with the quote's own character in it
// (PASSWORD='it's a secret') ends early and leaves a quote open: the rest is hidden too, as
// RedactVaultValue does.
func (f *secretFinder) add(k, start, end int, repl string) {
	if end == f.words[k].end && f.unterminated >= 0 &&
		(vaultStartsQuoted(f.s[start:end]) || f.unterminated == f.words[k].start) &&
		vaultValueLeftOpen(f.words, k, f.unterminated) {
		end = len(f.s)
	}
	f.spans = append(f.spans, vaultSpan{start, end, repl})
}

// quoted reports whether word k was typed starting with a quote.
func (f *secretFinder) quoted(k int) bool {
	return vaultStartsQuoted(f.s[f.words[k].start:f.words[k].end])
}

// fromLiteral is how kubectl create secret takes a pair.
const fromLiteral = "--from-literal="

// assignments masks the values in name=value parts of a word whose name is a secret's, or of
// any name with every: DB_PASSWORD=x, --token=x, https://host/?api_key=x&page=2,
// db.password=x,db.user=y.
func (f *secretFinder) assignments(k int, every bool) {
	w := &f.words[k]
	raw := f.s[w.start:w.end]
	if strings.IndexByte(raw, '=') < 0 {
		return
	}
	for i := 0; i < len(raw); {
		if end, ok := w.nestedAt(w.start + i); ok {
			i = end - w.start
			continue
		}
		if raw[i] != '=' {
			i++
			continue
		}
		nameStart := i
		for nameStart > 0 && isSecretNameByte(raw[nameStart-1]) {
			nameStart--
		}
		name := raw[nameStart:i]
		value := i + 1
		if value < len(raw) && raw[value] == '=' {
			// token==1.2 compares, or pins a version
			i += 2
			continue
		}
		secret := isSecretName(name) || (every && (nameStart == 0 || raw[:nameStart] == fromLiteral) && name != "--from-literal")
		if !secret {
			i++
			continue
		}
		end := w.assignmentEnd(raw, value)
		if v := raw[value:end]; !isSecretPlaceholder(v) && !isSecretReference(v) && !isSecretPath(name, v) {
			f.add(k, w.start+value, w.start+end, secretMasked)
		}
		i = end
	}
}

func isSecretNameByte(c byte) bool {
	return isAlnum(c) || c == '_' || c == '-' || c == '.'
}

// nestedAt returns where the quoted string or substitution that opens at i ends.
func (w *vaultWord) nestedAt(i int) (end int, ok bool) {
	// They are in order: look at the first one that ends after i
	at := sort.Search(len(w.nested), func(j int) bool { return w.nested[j].end > i })
	if at == len(w.nested) || i < w.nested[at].start-1 {
		return 0, false
	}
	return min(w.nested[at].end+1, w.end), true
}

// assignmentEnd is where the value that starts at i ends: at the end of the word, or before
// the next pair of a list (a=1,b=2) or a query (a=1&b=2).
func (w *vaultWord) assignmentEnd(raw string, i int) int {
	for j := i; j < len(raw); {
		if end, ok := w.nestedAt(w.start + j); ok {
			j = end - w.start
			continue
		}
		if raw[j] == ',' || raw[j] == '&' || raw[j] == ';' {
			e := j + 1
			for e < len(raw) && isSecretNameByte(raw[e]) {
				e++
			}
			if e > j+1 && e < len(raw) && raw[e] == '=' {
				return j
			}
		}
		j++
	}
	return len(raw)
}

// header masks the value of a header or a YAML pair: Authorization: Bearer x, X-Api-Key: x,
// password: x.
func (f *secretFinder) header(k, end int) bool {
	w := f.words[k]
	if strings.EqualFold(w.lit, "bearer") && k+1 < end {
		if v := f.words[k+1].lit; len(v) >= 16 && looksRandom(v) {
			f.maskWord(k+1, 0)
			return true
		}
		return false
	}
	name, value, ok := strings.Cut(w.lit, ":")
	if !ok {
		return false
	}
	name = strings.TrimLeft(name, "-")
	known := isSecretHeader(name)
	if !known && !isSecretName(name) {
		return false
	}
	// 'X-Api-Key: x' is quoted as a whole, or one argument of a list: it is read on its own
	if strings.HasPrefix(value, " ") || !strings.HasPrefix(f.s[w.start:w.end], w.lit[:len(w.lit)-len(value)]) {
		return false
	}
	at, offset := k, len(w.lit)-len(value)
	if value == "" {
		if k+1 >= end {
			return false
		}
		at, offset = k+1, 0
		value = f.words[at].lit
	} else if strings.HasPrefix(value, "/") {
		// secret:/run/secret is a mount
		return false
	}
	if strings.EqualFold(name, "authorization") || strings.EqualFold(name, "proxy-authorization") {
		// The scheme says how the secret is sent; one word alone is the secret
		if at+1 < end && isAuthScheme(value) {
			at, offset = at+1, 0
		}
		switch strings.ToLower(f.words[at].lit[offset:]) {
		case "basic", "bearer", "cli", "token":
			return false
		}
		f.maskWord(at, offset)
		return true
	}
	if strings.HasSuffix(strings.ToLower(name), "cookie") && !strings.Contains(value, "=") {
		return false
	}
	// "token: string" is a type and "password: required" a sentence; a header's value, a quoted
	// one, and one that isn't a word are taken for the secret
	if strings.HasPrefix(strings.ToLower(name), "x-") || strings.EqualFold(name, "cookie") || (offset == 0 && f.quoted(at)) ||
		isSecretLooking(value) {
		f.maskWord(at, offset)
		return true
	}
	return false
}

// isAuthScheme reports whether the first word of an Authorization header is its scheme:
// Bearer, Basic, or one of an API's own.
func isAuthScheme(word string) bool {
	if strings.EqualFold(word, "aws4-hmac-sha256") {
		return true
	}
	for i := 0; i < len(word); i++ {
		if !isAlnum(word[i]) && word[i] != '-' && word[i] != '_' || (word[i] >= '0' && word[i] <= '9') {
			return false
		}
	}
	return len(word) <= 20
}

// isSecretLooking reports whether a value isn't a plain word, a type or a version.
func isSecretLooking(v string) bool {
	if len(v) < 6 {
		return false
	}
	letter, other := false, false
	for i := 0; i < len(v); i++ {
		switch c := v[i]; {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
			letter = true
		case (c >= '0' && c <= '9') || strings.IndexByte("!@#$%^&*+", c) >= 0:
			other = true
		case c == '(' || c == '{' || c == '[' || c == '<':
			return false
		}
	}
	return letter && other
}

// spacedAssignment masks the value in password = "x", as code and TOML write it.
func (f *secretFinder) spacedAssignment(k, end int) bool {
	if k+2 >= end || !isSecretName(f.words[k].lit) || strings.HasPrefix(f.words[k].lit, "-") {
		return false
	}
	if op := f.words[k+1].lit; op != "=" && op != ":=" {
		return false
	}
	if !f.quoted(k + 2) {
		return false
	}
	f.maskWord(k+2, 0)
	return true
}

// longFlag masks the word after a flag named like a secret: --api-key x, -storepass x.
func (f *secretFinder) longFlag(k, next int) bool {
	name := strings.TrimLeft(f.words[k].lit, "-")
	if len(name) < 3 || strings.ContainsAny(name, "=:") || !isSecretName(name) {
		return false
	}
	lower := strings.ToLower(name)
	for _, p := range []string{"no-", "with-", "show-", "skip-", "without-"} {
		if strings.HasPrefix(lower, p) {
			return false
		}
	}
	v := f.words[next].lit
	if strings.HasPrefix(v, "-") || slices.Contains(secretProseWords, strings.ToLower(strings.TrimRight(v, ",.;:"))) || isSecretPath(name, v) {
		return false
	}
	// openssl's -pass says where the password is: pass:SECRET, env:VAR, file:path
	if lower == "pass" && (strings.HasPrefix(v, "pass:") || strings.HasPrefix(v, "env:") || strings.HasPrefix(v, "file:")) {
		return false
	}
	// docker build --secret id=npm,src=…, podman run --secret NAME,type=env
	if lower == "secret" && (strings.HasPrefix(v, "id=") || strings.HasPrefix(v, "source=") || strings.Contains(v, "type=")) {
		return false
	}
	f.maskWord(next, 0)
	return true
}

// shortFlag masks the secret a program's own flag takes. used reports that the next word was
// the flag's value.
func (f *secretFinder) shortFlag(rules []secretFlagRule, k, next int) (used bool) {
	w := f.words[k]
	for _, r := range rules {
		for _, flag := range r.flags {
			value, glued := strings.CutPrefix(w.lit, flag)
			long := strings.HasPrefix(flag, "--")
			spaced := w.lit == flag
			if !long && !spaced && r.after != 0 && len(w.lit) <= 6 && isShortFlags(w.lit) && w.lit[len(w.lit)-1] == flag[1] {
				// curl -sSu user:password
				spaced = true
			}
			switch {
			case spaced:
				if !r.spaced || next < 0 {
					continue
				}
				f.maskAfter(next, 0, r.after)
				return true
			case glued && r.glued:
				offset := len(flag)
				if long {
					if !strings.HasPrefix(value, "=") {
						continue
					}
					offset++
				} else if isPortMapping(value) {
					// docker run --name mysql -p3306:3306
					continue
				}
				f.maskAfter(k, offset, r.after)
				return false
			}
		}
	}
	return false
}

// maskAfter masks word k from offset on, or from after the first sep behind it.
func (f *secretFinder) maskAfter(k, offset int, sep byte) {
	w := f.words[k]
	if sep != 0 {
		i := strings.IndexByte(w.lit[offset:], sep)
		if i < 0 || strings.HasPrefix(w.lit[offset:], "$(") || strings.HasPrefix(w.lit[offset:], "${") {
			return
		}
		offset += i + 1
	}
	if offset >= len(w.lit) {
		return
	}
	// 'user:password' is quoted as a whole: keep the user
	raw := f.s[w.start:w.end]
	if offset > 0 && len(raw) == len(w.lit)+2 && (raw[0] == '\'' || raw[0] == '"') && raw[1:len(raw)-1] == w.lit {
		value := w.lit[offset:]
		if !isSecretPlaceholder(value) && (raw[0] == '\'' || !isSecretReference(value)) {
			f.add(k, w.start+1+offset, w.end-1, secretMasked)
		}
		return
	}
	f.maskWord(k, offset)
}

func isShortFlags(s string) bool {
	if len(s) < 2 || s[0] != '-' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if (s[i] < 'a' || s[i] > 'z') && (s[i] < 'A' || s[i] > 'Z') {
			return false
		}
	}
	return true
}

func isPortMapping(s string) bool {
	return strings.Contains(s, ":") && strings.Trim(s, "0123456789.:-") == ""
}

// htpasswd masks the password of htpasswd -b file user password.
func (f *secretFinder) htpasswd(start, end int) {
	if end-start < 4 || path.Base(f.words[start].lit) != "htpasswd" {
		return
	}
	for _, w := range f.words[start+1 : end-1] {
		if isShortFlags(w.lit) && strings.Contains(w.lit, "b") {
			f.maskWord(end-1, 0)
			return
		}
	}
}

// pipedSecret masks what echo or printf writes to a command that reads a secret from its
// input: echo x | docker login --password-stdin. A here-string (<<< x) is the same.
func (f *secretFinder) pipedSecret(start, end int) {
	reads := false
	sudo := false
	for k := start; k < end; k++ {
		lit := f.words[k].lit
		switch {
		case lit == "sudo":
			sudo = true
		case lit == "chpasswd", lit == "--with-token", lit == "--password-stdin", lit == "--pass-stdin", lit == "--token-stdin",
			lit == "--passphrase-fd", sudo && k == start+1 && isShortFlags(lit) && strings.Contains(lit, "S"):
			reads = true
		case lit == "secret" && k+1 < end && (f.words[k+1].lit == "set" || f.words[k+1].lit == "put"):
			reads = true
		}
	}
	if !reads {
		return
	}
	if end+3 < len(f.words) && f.isHereString(end) {
		f.maskWord(end+3, 0)
	}
	// the command before the pipe
	if start < 2 || f.s[f.words[start-1].start] != '|' {
		return
	}
	from := start - 1
	for from > 0 && !f.words[from-1].op {
		from--
	}
	if p := f.words[from].lit; from == start-1 || (p != "echo" && p != "printf") {
		return
	}
	for k := from + 1; k < start-1; k++ {
		if lit := f.words[k].lit; !isShortFlags(lit) && lit != "%s" && lit != `%s\n` {
			f.maskWord(k, 0)
		}
	}
}

// isHereString reports whether the words from k on are <<< and a word.
func (f *secretFinder) isHereString(k int) bool {
	for i := k; i < k+3; i++ {
		if !f.words[i].op || f.s[f.words[i].start] != '<' {
			return false
		}
	}
	return !f.words[k+3].op
}
