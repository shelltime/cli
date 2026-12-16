package main

import (
	"bytes"
	_ "embed"
	"html/template"
	"os"
	"strconv"
	"strings"
)

//go:embed report.html.tmpl
var reportTemplate string

var funcs = template.FuncMap{
	"bytes":  fmtBytes,
	"sbytes": func(a, b int64) string { return fmtSignedBytes(b - a) },
	"pctOf":  func(a, b int64) string { return fmtPercentOf(b-a, a) },
	"secs":   fmtSeconds,
	"ssecs":  fmtSignedSeconds,
	"ms":     fmtMillis,
	"pct":    fmtSignedPercent,
	"p":      fmtP,
	"short":  shortSHA,
	"orOff":  orOff,
	"diffstat": func(lines []DiffLine) string {
		a, d := DiffStat(lines)
		return "+" + strconv.Itoa(a) + " −" + strconv.Itoa(d)
	},
	"seconds": func(b []Build) []float64 { return seconds(b) },
	"subf":    func(a, b float64) float64 { return a - b },
	"sign": func(x float64) string {
		switch {
		case x > 0:
			return "up"
		case x < 0:
			return "down"
		}
		return "flat"
	},
	"code": func(s string) template.HTML {
		// `x` in feature text becomes <code>x</code>; the rest is escaped.
		parts := strings.Split(s, "`")
		var b strings.Builder
		for i, p := range parts {
			if i%2 == 1 {
				b.WriteString("<code>" + template.HTMLEscapeString(p) + "</code>")
			} else {
				b.WriteString(template.HTMLEscapeString(p))
			}
		}
		return template.HTML(b.String()) //nolint:gosec // escaped above
	},
}

func renderHTML(v *View) ([]byte, error) {
	t, err := template.New("report").Funcs(funcs).Parse(reportTemplate)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeHTML(path string, v *View) error {
	data, err := renderHTML(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
