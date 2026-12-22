package model

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// patchGrokTelemetry updates [telemetry] keys in a Grok config without rewriting the rest of
// the file. set writes keys; remove deletes them. Comments, blank lines, and key order stay.
func patchGrokTelemetry(data []byte, set map[string]string, remove []string) ([]byte, error) {
	nl := lineBreak(data)
	if len(bytes.TrimSpace(data)) == 0 {
		if len(set) == 0 {
			return data, nil
		}
		return renderTelemetryTable(set, nl), nil
	}

	out, err := editGrokTelemetry(data, set, remove)
	if err != nil {
		return nil, err
	}
	if len(remove) == 0 {
		return out, nil
	}
	return dropEmptyTelemetryTable(out), nil
}

func editGrokTelemetry(data []byte, set map[string]string, remove []string) ([]byte, error) {
	keys, headerEnd, dotted, inline, err := scanGrokTelemetry(data)
	if err != nil {
		return nil, err
	}
	if inline {
		return nil, fmt.Errorf("telemetry is an inline table; expand it to [telemetry] before installing")
	}

	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	for key, value := range set {
		if loc, ok := keys[key]; ok && loc.valueStart != loc.valueEnd {
			edits = append(edits, edit{loc.valueStart, loc.valueEnd, value})
		}
	}
	for _, key := range remove {
		if loc, ok := keys[key]; ok {
			edits = append(edits, edit{loc.lineStart, loc.lineEnd, ""})
		}
	}
	slices.SortFunc(edits, func(a, b edit) int { return b.start - a.start })
	out := slices.Clone(data)
	for _, e := range edits {
		out = splice(out, e.start, e.end, e.text)
	}

	var missing []string
	for _, key := range grokTelemetryKeyOrder() {
		if _, want := set[key]; !want {
			continue
		}
		if _, have := keys[key]; !have {
			missing = append(missing, key)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}

	// Rescan after replacements so the insertion point matches the edited bytes.
	_, headerEnd, dotted, _, err = scanGrokTelemetry(out)
	if err != nil {
		return nil, err
	}
	nl := lineBreak(out)
	var block strings.Builder
	if headerEnd >= 0 {
		for _, key := range missing {
			block.WriteString(key)
			block.WriteString(" = ")
			block.WriteString(set[key])
			block.WriteString(nl)
		}
		return insertText(out, headerEnd, block.String(), nl), nil
	}
	if dotted {
		if len(out) > 0 && out[len(out)-1] != '\n' {
			block.WriteString(nl)
		}
		for _, key := range missing {
			block.WriteString("telemetry.")
			block.WriteString(key)
			block.WriteString(" = ")
			block.WriteString(set[key])
			block.WriteString(nl)
		}
		return append(out, block.String()...), nil
	}
	if len(out) > 0 && out[len(out)-1] != '\n' {
		block.WriteString(nl)
	}
	if len(bytes.TrimSpace(out)) > 0 {
		block.WriteString(nl)
	}
	block.Write(renderTelemetryTable(filterSet(set, missing), nl))
	return append(out, block.String()...), nil
}

func filterSet(set map[string]string, keys []string) map[string]string {
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		out[key] = set[key]
	}
	return out
}

type grokTelemetryKey struct {
	valueStart, valueEnd int
	lineStart, lineEnd   int
}

func scanGrokTelemetry(data []byte) (map[string]grokTelemetryKey, int, bool, bool, error) {
	keys := map[string]grokTelemetryKey{}
	headerEnd := -1
	dotted := false
	var table []string
	inTelemetry := false

	var p unstable.Parser
	p.Reset(data)
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			path, last := tomlKey(e.Key())
			inTelemetry = false
			table = path
			if len(path) == 1 && strings.EqualFold(path[0], "telemetry") {
				if e.Kind == unstable.ArrayTable {
					return nil, 0, false, false, fmt.Errorf("telemetry is an array table")
				}
				inTelemetry = true
				headerEnd = lineEnd(data, int(last.Raw.Offset+last.Raw.Length))
			}
		case unstable.KeyValue:
			path, keyLast := tomlKey(e.Key())
			name := ""
			switch {
			case len(table) == 0 && len(path) == 1 && strings.EqualFold(path[0], "telemetry"):
				return keys, headerEnd, dotted, true, nil
			case inTelemetry && len(path) == 1:
				name = path[0]
			case len(table) == 0 && len(path) == 2 && strings.EqualFold(path[0], "telemetry"):
				name = path[1]
				dotted = true
			}
			if name == "" {
				continue
			}
			value := e.Value()
			// Raw covers the value as written, including the quotes around a string.
			// Range(value.Data) is only the unquoted contents, and replacing that leaves
			// the original quotes in place.
			r := value.Raw
			if r.Length == 0 {
				r = p.Range(value.Data)
			}
			lineFrom := int(r.Offset)
			if keyLast != nil {
				lineFrom = int(keyLast.Raw.Offset)
			}
			keys[strings.ToLower(name)] = grokTelemetryKey{
				valueStart: int(r.Offset),
				valueEnd:   int(r.Offset + r.Length),
				lineStart:  lineStart(data, lineFrom),
				lineEnd:    lineEnd(data, int(r.Offset+r.Length)),
			}
		}
	}
	if err := p.Error(); err != nil {
		return nil, 0, false, false, fmt.Errorf("failed to parse config: %w", err)
	}
	// Managed keys are lowercase; lookups use the names install writes.
	normalized := make(map[string]grokTelemetryKey, len(keys))
	for key, loc := range keys {
		normalized[key] = loc
	}
	return normalized, headerEnd, dotted, false, nil
}

func lineStart(data []byte, offset int) int {
	if offset > len(data) {
		offset = len(data)
	}
	if offset < 0 {
		offset = 0
	}
	if i := bytes.LastIndexByte(data[:offset], '\n'); i >= 0 {
		return i + 1
	}
	return 0
}

func renderTelemetryTable(set map[string]string, nl string) []byte {
	var b strings.Builder
	b.WriteString("[telemetry]")
	b.WriteString(nl)
	for _, key := range grokTelemetryKeyOrder() {
		if value, ok := set[key]; ok {
			b.WriteString(key)
			b.WriteString(" = ")
			b.WriteString(value)
			b.WriteString(nl)
		}
	}
	return []byte(b.String())
}

func grokTelemetryKeyOrder() []string {
	keys := make([]string, 0, len(grokOtelManagedSettings)+1)
	for _, setting := range grokOtelManagedSettings {
		keys = append(keys, setting.key)
	}
	return append(keys, "otel_endpoint")
}

// dropEmptyTelemetryTable removes a [telemetry] table that uninstall emptied, unless a comment
// is still inside it.
func dropEmptyTelemetryTable(data []byte) []byte {
	keys, headerEnd, _, inline, err := scanGrokTelemetry(data)
	if err != nil || inline || headerEnd < 0 || len(keys) > 0 {
		return data
	}
	start := lineStart(data, headerEnd-1)
	end := len(data)
	// The table ends at the next table header.
	var p unstable.Parser
	p.Reset(data)
	seen := false
	for p.NextExpression() {
		e := p.Expression()
		if e.Kind != unstable.Table && e.Kind != unstable.ArrayTable {
			continue
		}
		path, last := tomlKey(e.Key())
		if seen {
			end = lineStart(data, int(last.Raw.Offset))
			break
		}
		if len(path) == 1 && strings.EqualFold(path[0], "telemetry") {
			seen = true
			start = lineStart(data, int(last.Raw.Offset))
		}
	}
	for _, line := range strings.Split(string(data[start:end]), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "[") {
			continue
		}
		return data
	}
	return splice(data, start, end, "")
}
