package model

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// The value of `shelltime vault set --value=…` is a secret. Every command line ShellTime
// stores or uploads goes through RedactVaultValue (track, the command sync) or RedactVaultText
// (what coding agents report about their tool calls: hook-ingest, the daemon's agent hooks and
// OTEL, backfill), which replace the value with '***'.

const (
	// vaultRedacted replaces a value.
	vaultRedacted = "'***'"
	// vaultRedactedBare replaces a value inside single quotes, where a ' would end them, and an
	// argument of its own in an argument list, which no shell reads.
	vaultRedactedBare = "***"
	// vaultRedactMaxDepth is how deep quoted commands and substitutions are followed; anything
	// deeper is hidden whole.
	vaultRedactMaxDepth = 8
)

// vaultFlagMark is in every --value flag (any number of dashes, then value).
const vaultFlagMark = "-value"

// vaultRedactionMayApply is the cheap test every text takes: only one that holds a --value
// flag is read. It doesn't ask for "vault" too: a vault command can be named without the word,
// through an alias (alias vt='shelltime vault'; vt set K --value=…), a function or a variable,
// which the line itself can't show.
func vaultRedactionMayApply(s string) bool {
	return strings.Contains(s, vaultFlagMark)
}

// RedactVaultValue hides the values a shell command line gives a --value flag: --value=V,
// --value V, and the same with one dash or more (the CLI takes -value like --value), however V
// is quoted, escaped or substituted ('a b', "a \"b\"", a\ b, $(cmd …), `cmd`), also in a quoted
// command (bash -c '…') or a substitution. Quoting that the value may have left open (an
// apostrophe in it, with only plain words after it before the quote that doesn't close)
// hides the rest of the line. It is cheap for every other command: only a
// line that holds "-value" is read, and track runs it on each one. Every --value is hidden, also one given to
// another program: a vault command can be named through an alias, a function or a variable
// (alias vt='shelltime vault'; vt set K --value=…), which the line can't tell apart.
func RedactVaultValue(command string) string {
	if !vaultRedactionMayApply(command) {
		return command
	}
	return applyVaultSpans(command, vaultValueSpans(command, vaultRedacted, 0))
}

// RedactVaultText is RedactVaultValue for any text that may hold a command line: a tool's
// input as JSON (each string in it, and a command given as an argument list such as
// ["shelltime","vault","set","--value","V"]), a prompt, a response or an error.
func RedactVaultText(text string) string {
	if !vaultRedactionMayApply(text) {
		return text
	}
	return redactVaultIn(text, 0)
}

// RedactVaultMap is RedactVaultText for decoded JSON: an event's attributes or a tool's
// parameters. It returns m when nothing is hidden, else a copy.
func RedactVaultMap(m map[string]any) map[string]any {
	if len(m) == 0 || !vaultJSONMentions(m) {
		return m
	}
	if r, changed := redactVaultJSON(m, 0); changed {
		return r.(map[string]any)
	}
	return m
}

// redactVaultIn hides the values in text, which holds a --value flag or is part of a text
// that does.
func redactVaultIn(text string, depth int) string {
	if !strings.Contains(text, vaultFlagMark) {
		return text
	}
	if depth < vaultRedactMaxDepth {
		if v, ok := vaultDecodeJSON(text); ok {
			r, changed := redactVaultJSON(v, depth+1)
			if !changed {
				return text
			}
			if out, err := vaultMarshalJSON(r); err == nil {
				return out
			}
		}
	}
	return applyVaultSpans(text, vaultValueSpans(text, vaultRedacted, 0))
}

// vaultDecodeJSON decodes text when it is a JSON object or array.
func vaultDecodeJSON(text string) (any, bool) {
	t := strings.TrimSpace(text)
	if t == "" || (t[0] != '{' && t[0] != '[') || !json.Valid([]byte(t)) {
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(t))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	return v, true
}

func vaultMarshalJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// vaultJSONMentions reports whether the strings in v, however deep, hold a --value flag (see
// vaultRedactionMayApply for why not the vault too).
func vaultJSONMentions(v any) bool {
	return vaultJSONHas(v, vaultFlagMark)
}

// vaultJSONHas reports whether the strings in v, however deep, hold every one of words.
func vaultJSONHas(v any, words ...string) bool {
	found := make([]bool, len(words))
	left := len(words)
	var walk func(v any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case string:
			for i, w := range words {
				if !found[i] && strings.Contains(x, w) {
					found[i] = true
					left--
				}
			}
		case []any:
			for _, e := range x {
				if walk(e) {
					return true
				}
			}
		case map[string]any:
			for _, e := range x {
				if walk(e) {
					return true
				}
			}
		}
		return left == 0
	}
	return walk(v)
}

// redactVaultJSON hides the values in decoded JSON from a text that holds a --value flag: every
// string, and argument lists. It copies what it changes. An array or object deeper than it
// follows is hidden whole when anything in it mentions a value.
func redactVaultJSON(v any, depth int) (any, bool) {
	switch x := v.(type) {
	case string:
		r := redactVaultIn(x, depth)
		return r, r != x
	case []any:
		if depth > vaultRedactMaxDepth {
			return vaultRedactDeepJSON(v)
		}
		out, changed := redactVaultArgv(x)
		for i, e := range out {
			if r, ok := redactVaultJSON(e, depth+1); ok {
				if !changed {
					out = slices.Clone(out)
					changed = true
				}
				out[i] = r
			}
		}
		return out, changed
	case map[string]any:
		if depth > vaultRedactMaxDepth {
			return vaultRedactDeepJSON(v)
		}
		var out map[string]any
		for k, e := range x {
			if r, ok := redactVaultJSON(e, depth+1); ok {
				if out == nil {
					out = maps.Clone(x)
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

// vaultRedactDeepJSON is what an array or object deeper than redactVaultJSON follows becomes:
// hidden whole when anything in it mentions a value, since it isn't read.
func vaultRedactDeepJSON(v any) (any, bool) {
	if vaultJSONHas(v, "value") {
		return vaultRedactedBare, true
	}
	return v, false
}

// redactVaultArgv hides the values of an argument list's --value flags: ["--value", "V"] and
// ["--value=V"]. A value of its own is replaced unquoted, since no shell reads it.
func redactVaultArgv(list []any) ([]any, bool) {
	out := list
	changed := false
	set := func(i int, s string) {
		if !changed {
			out = slices.Clone(list)
			changed = true
		}
		out[i] = s
	}
	for i := 0; i < len(list); i++ {
		s, ok := list[i].(string)
		if !ok {
			continue
		}
		at, dashes, value, eq, ok := vaultValueFlag(s)
		if !ok {
			continue
		}
		if eq {
			if value != "" && value != "-" {
				set(i, vaultFlagPrefix(s[:at])+dashes+"value="+vaultRedacted)
			}
			continue
		}
		if i+1 < len(list) {
			if next, ok := list[i+1].(string); ok {
				i++
				if next != "" && next != "-" {
					set(i, vaultRedactedBare)
				}
			}
		}
	}
	return out, changed
}

// vaultValueFlag reads a word as a --value flag: any number of dashes, then value, alone or
// with =V. The flag may follow an assignment's = (ARGS=--value=V); at is where it starts.
func vaultValueFlag(word string) (at int, dashes, value string, eq, ok bool) {
	for {
		rest := word[at:]
		if d := len(rest) - len(strings.TrimLeft(rest, "-")); d > 0 {
			if name, v, hasEq := strings.Cut(rest[d:], "="); name == "value" {
				return at, rest[:d], v, hasEq, true
			}
		}
		next := strings.IndexByte(rest, '=')
		if next < 0 {
			return 0, "", "", false, false
		}
		at += next + 1
	}
}

// vaultFlagPrefix is what comes before a flag in its word (ARGS= in ARGS=--value=V), kept
// when it can be written back as it is, else left out.
func vaultFlagPrefix(prefix string) string {
	for _, r := range prefix {
		if !(r == '_' || r == '=' || r == '-' || r == '.' || r == '/' || r == ':' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return ""
		}
	}
	return prefix
}

// vaultSpan is a part of a text to replace.
type vaultSpan struct {
	start, end int
	repl       string
}

// applyVaultSpans replaces the spans, which are in order and don't overlap.
func applyVaultSpans(s string, spans []vaultSpan) string {
	if len(spans) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	last := 0
	for _, sp := range spans {
		if sp.start < last {
			continue
		}
		b.WriteString(s[last:sp.start])
		b.WriteString(sp.repl)
		last = sp.end
	}
	b.WriteString(s[last:])
	return b.String()
}

// vaultValueSpans finds the parts of the command line s that hold a --value flag's value, and
// what replaces them: the flag word with repl as its value, or repl for the word after the
// flag. Quoted strings and substitutions in other words are read as command lines of their
// own.
func vaultValueSpans(s, repl string, depth int) []vaultSpan {
	if depth > vaultRedactMaxDepth {
		return []vaultSpan{{0, len(s), repl}}
	}
	words, unterminated := vaultLex(s)
	var spans []vaultSpan
	// lastValue is the last value's span, valueWord the word that holds it, valueQuoted
	// whether the value as typed starts with a quote
	lastValue, valueWord, valueQuoted := -1, -1, false
	for k := 0; k < len(words); k++ {
		w := words[k]
		if w.op {
			continue
		}
		if at, dashes, value, eq, ok := vaultValueFlag(w.lit); ok {
			if eq {
				if value != "" && value != "-" {
					spans = append(spans, vaultSpan{w.start, w.end, vaultFlagPrefix(w.lit[:at]) + dashes + "value=" + repl})
					lastValue, valueWord = len(spans)-1, k
					valueQuoted = vaultStartsQuoted(vaultTypedValue(s[w.start:w.end]))
				}
				continue
			}
			if k+1 < len(words) && !words[k+1].op {
				k++
				if v := words[k]; v.lit != "" && v.lit != "-" {
					spans = append(spans, vaultSpan{v.start, v.end, repl})
					lastValue, valueWord = len(spans)-1, k
					valueQuoted = vaultStartsQuoted(s[v.start:v.end])
				}
			}
			continue
		}
		for _, n := range w.nested {
			spans = append(spans, vaultNestedSpans(s, n, repl, depth)...)
		}
	}
	// The rest of the line goes to quoting left open only when the value may have opened it:
	// the value was typed quoted (--value='it's a secret') or the quote opens in its own word
	// (--value=it's). An apostrophe a few words after an unquoted value is prose (--value 5,
	// that's it), whatever else the line mentions.
	if lastValue >= 0 && (valueQuoted || unterminated == words[valueWord].start) &&
		vaultValueLeftOpen(words, valueWord, unterminated) {
		spans = spans[:lastValue+1]
		spans[lastValue].end = len(s)
	}
	return spans
}

// vaultTypedValue is the value of a --value=V word as typed: what follows the first -value=
// whose dashes start the word or follow an assignment's =, as vaultValueFlag reads it, so a
// prefix that holds value= itself (xvalue=--value=V) is passed over.
func vaultTypedValue(raw string) string {
	for from := 0; ; {
		i := strings.Index(raw[from:], "-value=")
		if i < 0 {
			return ""
		}
		i += from
		start := i
		for start > 0 && raw[start-1] == '-' {
			start--
		}
		if start == 0 || raw[start-1] == '=' {
			return raw[i+len("-value="):]
		}
		from = i + 1
	}
}

// vaultStartsQuoted reports whether a value as typed starts with a quote.
func vaultStartsQuoted(typed string) bool {
	return strings.HasPrefix(typed, "'") || strings.HasPrefix(typed, `"`) || strings.HasPrefix(typed, "$'")
}

// vaultValueLeftOpen reports whether the quoting that doesn't close (the word starting at
// unterminated) may be the value's own: the value's word itself, or a later word that only
// plain words separate from it, as in --value='it's a secret', where the apostrophe closed the
// quote and the last ' opened one. Then the rest of the line is hidden. A command separator
// or a flag in between makes it another word's, as in --value=v --name=X; echo "oops.
func vaultValueLeftOpen(words []vaultWord, valueWord, unterminated int) bool {
	if unterminated < 0 || valueWord < 0 || words[valueWord].start > unterminated {
		return false
	}
	for k := valueWord; k < len(words); k++ {
		w := words[k]
		if w.start == unterminated {
			return true
		}
		if k > valueWord && (w.op || strings.HasPrefix(w.lit, "-")) {
			return false
		}
	}
	return false
}

// vaultNestedSpans finds the values in a quoted string or substitution inside a word, whose
// text can be a command line (bash -c '…', $(…)). The text of a double-quoted string or a
// backtick substitution is read with its escapes removed, and what replaces a value is
// escaped back.
func vaultNestedSpans(s string, n vaultNested, repl string, depth int) []vaultSpan {
	raw := s[n.start:n.end]
	if !strings.Contains(raw, "value") {
		return nil
	}
	text := raw
	var pos []int
	switch n.kind {
	case '\'':
		repl = vaultRedactedBare
	case '"':
		text, pos = vaultUnescape(raw, "\"\\$`")
	case '`':
		text, pos = vaultUnescape(raw, "\\$`")
	}
	inner := vaultValueSpans(text, repl, depth+1)
	out := make([]vaultSpan, 0, len(inner))
	for _, sp := range inner {
		start, end, r := sp.start, sp.end, sp.repl
		if pos != nil {
			start, end = pos[start], pos[end]
			r = vaultEscape(r, n.kind)
		}
		out = append(out, vaultSpan{n.start + start, n.start + end, r})
	}
	return out
}

// vaultUnescape removes the backslashes before the escapable characters and the line
// continuations. pos maps each byte of text, and its end, to where it is in raw.
func vaultUnescape(raw, escapable string) (text string, pos []int) {
	var b strings.Builder
	b.Grow(len(raw))
	pos = make([]int, 0, len(raw)+1)
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			if raw[i+1] == '\n' {
				i++
				continue
			}
			if strings.IndexByte(escapable, raw[i+1]) >= 0 {
				pos = append(pos, i)
				b.WriteByte(raw[i+1])
				i++
				continue
			}
		}
		pos = append(pos, i)
		b.WriteByte(raw[i])
	}
	pos = append(pos, len(raw))
	return b.String(), pos
}

// vaultEscape writes s for inside a double-quoted string or a backtick substitution.
func vaultEscape(s string, kind byte) string {
	special := "\\$`"
	if kind == '"' {
		special += `"`
	}
	if !strings.ContainsAny(s, special) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(special, s[i]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// vaultWord is a word of a command line, or a control operator.
type vaultWord struct {
	start, end int
	// lit is the word as the command receives it: quotes and escapes removed, substitutions
	// as written.
	lit    string
	nested []vaultNested
	op     bool
}

// vaultNested is a quoted string or a substitution inside a word: where its text is in the
// line, and its kind (the quote, ( for $( ) and <( ), { for ${ }).
type vaultNested struct {
	start, end int
	kind       byte
}

// vaultLex splits a command line into words and control operators. A comment is read as
// words. A quote or substitution that doesn't close runs to the end of s; unterminated is then
// where its word starts, else -1.
func vaultLex(s string) (words []vaultWord, unterminated int) {
	unterminated = -1
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '\\' && strings.HasPrefix(s[i+1:], "\n"):
			i += 2
		case c == '\\' && strings.HasPrefix(s[i+1:], "\r\n"):
			i += 3
		case c == '\n' || c == ';' || c == '&' || c == '|' || c == '(' || c == ')' ||
			((c == '<' || c == '>') && !strings.HasPrefix(s[i+1:], "(")):
			words = append(words, vaultWord{start: i, end: i + 1, op: true})
			i++
		default:
			w, open := vaultScanWord(s, i)
			if open && unterminated < 0 {
				unterminated = w.start
			}
			words = append(words, w)
			i = w.end
		}
	}
	return words, unterminated
}

// vaultScanWord reads the word that starts at i. open reports a quote or substitution that
// runs to the end of s.
func vaultScanWord(s string, i int) (w vaultWord, open bool) {
	w.start = i
	var lit strings.Builder
	nest := func(start, next int, closed bool, kind byte) {
		end := next
		if closed {
			end--
		} else {
			open = true
		}
		w.nested = append(w.nested, vaultNested{start, end, kind})
	}
scan:
	for i < len(s) {
		c := s[i]
		switch c {
		case ' ', '\t', '\r', '\n', ';', '&', '|', '(', ')':
			break scan
		case '<', '>':
			if !strings.HasPrefix(s[i+1:], "(") {
				break scan
			}
			next, closed := vaultSkipParens(s, i+2)
			nest(i+2, next, closed, '(')
			lit.WriteString(s[i:next])
			i = next
		case '\\':
			if i+1 >= len(s) {
				lit.WriteByte(c)
				i++
				continue
			}
			if s[i+1] != '\n' {
				lit.WriteByte(s[i+1])
			}
			i += 2
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				nest(i+1, len(s), false, '\'')
				lit.WriteString(s[i+1:])
				i = len(s)
				continue
			}
			nest(i+1, i+2+j, true, '\'')
			lit.WriteString(s[i+1 : i+1+j])
			i += j + 2
		case '"':
			next, closed := vaultSkipDouble(s, i+1)
			nest(i+1, next, closed, '"')
			text, _ := vaultUnescape(w.nestedText(s), "\"\\$`")
			lit.WriteString(text)
			i = next
		case '`':
			next, closed := vaultSkipBacktick(s, i+1)
			nest(i+1, next, closed, '`')
			lit.WriteString(s[i:next])
			i = next
		case '$':
			switch {
			case strings.HasPrefix(s[i+1:], "("):
				next, closed := vaultSkipParens(s, i+2)
				nest(i+2, next, closed, '(')
				lit.WriteString(s[i:next])
				i = next
			case strings.HasPrefix(s[i+1:], "{"):
				next, closed := vaultSkipBraces(s, i+2)
				nest(i+2, next, closed, '{')
				lit.WriteString(s[i:next])
				i = next
			default:
				lit.WriteByte(c)
				i++
			}
		default:
			lit.WriteByte(c)
			i++
		}
	}
	if i > len(s) {
		i = len(s)
	}
	w.end = i
	w.lit = lit.String()
	return w, open
}

// nestedText is the text of the word's last nested string.
func (w *vaultWord) nestedText(s string) string {
	n := w.nested[len(w.nested)-1]
	return s[n.start:n.end]
}

// vaultSkipParens skips the command of a $( ) or <( ) from i, just after its (, to just after
// the ) that closes it, or to the end of s.
func vaultSkipParens(s string, i int) (next int, closed bool) {
	depth := 0
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return len(s), false
			}
			i += j + 2
			continue
		case '"':
			n, ok := vaultSkipDouble(s, i+1)
			if !ok {
				return len(s), false
			}
			i = n
			continue
		case '`':
			n, ok := vaultSkipBacktick(s, i+1)
			if !ok {
				return len(s), false
			}
			i = n
			continue
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i + 1, true
			}
			depth--
		}
		i++
	}
	return len(s), false
}

// vaultSkipDouble skips a double-quoted string from i, just after its opening quote, to just
// after its closing one, or to the end of s.
func vaultSkipDouble(s string, i int) (next int, closed bool) {
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '"':
			return i + 1, true
		case '`':
			n, ok := vaultSkipBacktick(s, i+1)
			if !ok {
				return len(s), false
			}
			i = n
			continue
		case '$':
			if strings.HasPrefix(s[i+1:], "(") {
				n, ok := vaultSkipParens(s, i+2)
				if !ok {
					return len(s), false
				}
				i = n
				continue
			}
			if strings.HasPrefix(s[i+1:], "{") {
				n, ok := vaultSkipBraces(s, i+2)
				if !ok {
					return len(s), false
				}
				i = n
				continue
			}
		}
		i++
	}
	return len(s), false
}

// vaultSkipBacktick skips a backtick substitution from i, just after its opening backtick, to
// just after its closing one, or to the end of s.
func vaultSkipBacktick(s string, i int) (next int, closed bool) {
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '`':
			return i + 1, true
		}
		i++
	}
	return len(s), false
}

// vaultSkipBraces skips a ${ } from i, just after its {, to just after the } that closes it,
// or to the end of s.
func vaultSkipBraces(s string, i int) (next int, closed bool) {
	depth := 0
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return len(s), false
			}
			i += j + 2
			continue
		case '"':
			n, ok := vaultSkipDouble(s, i+1)
			if !ok {
				return len(s), false
			}
			i = n
			continue
		case '{':
			depth++
		case '}':
			if depth == 0 {
				return i + 1, true
			}
			depth--
		}
		i++
	}
	return len(s), false
}

// RedactAICodeOtelVaultValues hides vault values in what a coding agent's telemetry says: the
// prompts, responses, tool inputs, outputs and parameters, errors and attributes of its events
// and spans (a `shelltime vault set --value=…` the agent ran).
func RedactAICodeOtelVaultValues(req *AICodeOtelRequest) {
	if req == nil {
		return
	}
	for i := range req.Events {
		e := &req.Events[i]
		e.Prompt = RedactVaultText(e.Prompt)
		e.Response = RedactVaultText(e.Response)
		e.ToolInput = RedactVaultText(e.ToolInput)
		e.ToolOutput = RedactVaultText(e.ToolOutput)
		e.Error = RedactVaultText(e.Error)
		e.ToolParameters = RedactVaultMap(e.ToolParameters)
		e.ToolArguments = RedactVaultMap(e.ToolArguments)
		e.Attributes = RedactVaultMap(e.Attributes)
	}
	for i := range req.Metrics {
		req.Metrics[i].Attributes = RedactVaultMap(req.Metrics[i].Attributes)
	}
	for i := range req.Spans {
		s := &req.Spans[i]
		s.StatusMessage = RedactVaultText(s.StatusMessage)
		s.Attributes = RedactVaultMap(s.Attributes)
		for j := range s.Events {
			s.Events[j].Attributes = RedactVaultMap(s.Events[j].Attributes)
		}
	}
}

// RedactAICodeBackfillVaultValues hides vault values in historical events: the prompts, errors,
// tool parameters and arguments (Codex keeps a shell call's command there) and attributes.
func RedactAICodeBackfillVaultValues(req *AICodeBackfillRequest) {
	if req == nil {
		return
	}
	for i := range req.Events {
		e := &req.Events[i]
		e.Prompt = RedactVaultText(e.Prompt)
		e.Error = RedactVaultText(e.Error)
		e.ToolParameters = RedactVaultMap(e.ToolParameters)
		e.ToolArguments = RedactVaultMap(e.ToolArguments)
		e.Attributes = RedactVaultMap(e.Attributes)
	}
}
