package model

import (
	"bytes"
	"cmp"
	"slices"
	"strconv"

	"github.com/pelletier/go-toml/v2/unstable"
)

// tomlTableKey is a key of a TOML table and the string or bool it is set to.
type tomlTableKey struct {
	key   string
	value any
}

// editTOMLTable sets and removes keys of the top-level table [name] in a TOML document,
// changing only the lines those keys are on, so comments, blank lines and the order of keys stay
// as the user wrote them. Keys the table doesn't have go right under its header, and a table the
// document doesn't have goes at its end. With dropTable the header goes too, for a table that
// has nothing left.
//
// It reports false for a table written in a shape it doesn't edit (dotted keys, an inline
// table). The caller decodes the result to check it, since it can't tell every such shape.
func editTOMLTable(data []byte, name string, set []tomlTableKey, remove []string, dropTable bool) ([]byte, bool) {
	type edit struct {
		start, end int
		text       string
	}
	nl := lineBreak(data)
	values := make(map[string]string, len(set))
	for _, s := range set {
		switch v := s.value.(type) {
		case bool:
			values[s.key] = strconv.FormatBool(v)
		case string:
			values[s.key] = strconv.Quote(v)
		default:
			return nil, false
		}
	}

	var edits []edit
	headerEnd := -1
	inTable := false
	found := map[string]bool{}

	var p unstable.Parser
	p.Reset(data)
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			keys, last := tomlKey(e.Key())
			inTable = e.Kind == unstable.Table && len(keys) == 1 && keys[0] == name
			if inTable {
				start := int(last.Raw.Offset)
				headerEnd = lineEnd(data, start+int(last.Raw.Length))
				if dropTable {
					edits = append(edits, edit{start: lineStart(data, start), end: headerEnd})
				}
			}
		case unstable.KeyValue:
			if !inTable {
				continue
			}
			keys, first := tomlKey(e.Key())
			if len(keys) != 1 {
				continue
			}
			value, isSet := values[keys[0]]
			if !isSet && !slices.Contains(remove, keys[0]) {
				continue
			}
			start, end, ok := tomlScalarRange(&p, e.Value())
			if !ok {
				return nil, false
			}
			found[keys[0]] = true
			if isSet {
				edits = append(edits, edit{start: start, end: end, text: value})
			} else {
				edits = append(edits, edit{start: lineStart(data, int(first.Raw.Offset)), end: lineEnd(data, end)})
			}
		}
	}
	if p.Error() != nil {
		return nil, false
	}

	var missing string
	for _, s := range set {
		if !found[s.key] {
			missing += s.key + " = " + values[s.key] + nl
		}
	}

	// From the end of the document back, so earlier offsets stay right
	slices.SortFunc(edits, func(a, b edit) int { return cmp.Compare(b.start, a.start) })
	out := data
	for _, e := range edits {
		out = splice(out, e.start, e.end, e.text)
	}
	switch {
	case missing == "":
	case headerEnd >= 0:
		// Every edit is under the header, so its offset is still the one that was read
		out = insertText(out, headerEnd, missing, nl)
	default:
		block := "[" + name + "]" + nl + missing
		if len(bytes.TrimSpace(out)) > 0 {
			block = nl + block
		}
		out = insertText(out, len(out), block, nl)
	}
	return out, true
}

// tomlScalarRange returns the byte range of a string, boolean or number, quotes included.
func tomlScalarRange(p *unstable.Parser, value *unstable.Node) (int, int, bool) {
	switch value.Kind {
	case unstable.String:
		return int(value.Raw.Offset), int(value.Raw.Offset + value.Raw.Length), value.Raw.Length > 0
	case unstable.Bool, unstable.Integer, unstable.Float:
		r := p.Range(value.Data)
		return int(r.Offset), int(r.Offset + r.Length), r.Length > 0
	}
	return 0, 0, false
}

// lineStart returns the offset of the start of the line that holds offset.
func lineStart(data []byte, offset int) int {
	return bytes.LastIndexByte(data[:offset], '\n') + 1
}
