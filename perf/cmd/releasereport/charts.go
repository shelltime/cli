package main

import (
	"fmt"
	"html"
	"html/template"
	"math"
	"strconv"
	"strings"
)

// The charts are inline SVG drawn with presentation attributes, not CSS, so
// they keep their shape and colours wherever the HTML is opened. Text uses
// currentColor and follows the page's theme.
const (
	baseColor = "#94a3b8" // slate
	headColor = "#38bdf8" // sky
	gridColor = "#64748b"
)

type svg struct{ b strings.Builder }

func newSVG(w, h int, label string) *svg {
	s := &svg{}
	fmt.Fprintf(&s.b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="100%%" role="img" aria-label="%s" font-family="ui-sans-serif, system-ui, sans-serif" font-size="12">`,
		w, h, html.EscapeString(label))
	return s
}

func (s *svg) rect(x, y, w, h float64, fill string, title string) {
	if w < 0.5 && w > 0 {
		w = 0.5
	}
	fmt.Fprintf(&s.b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="2" fill="%s">`, x, y, w, h, fill)
	if title != "" {
		fmt.Fprintf(&s.b, `<title>%s</title>`, html.EscapeString(title))
	}
	s.b.WriteString(`</rect>`)
}

func (s *svg) text(x, y float64, anchor, fill, text string, extra ...string) {
	fmt.Fprintf(&s.b, `<text x="%.1f" y="%.1f" text-anchor="%s" fill="%s"%s>%s</text>`,
		x, y, anchor, fill, strings.Join(extra, ""), html.EscapeString(text))
}

func (s *svg) line(x1, y1, x2, y2 float64, stroke string, width float64, dash bool) {
	d := ""
	if dash {
		d = ` stroke-dasharray="3 3"`
	}
	fmt.Fprintf(&s.b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="%.1f"%s/>`,
		x1, y1, x2, y2, stroke, width, d)
}

func (s *svg) circle(x, y, r float64, fill, title string) {
	fmt.Fprintf(&s.b, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s" fill-opacity="0.9"><title>%s</title></circle>`,
		x, y, r, fill, html.EscapeString(title))
}

func (s *svg) html() template.HTML {
	s.b.WriteString(`</svg>`)
	return template.HTML(s.b.String()) //nolint:gosec // built from escaped parts
}

// niceStep rounds v up to 1, 2, 2.5 or 5 times a power of ten.
func niceStep(v float64) float64 {
	if v <= 0 {
		return 1
	}
	p := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if m*p >= v*(1-1e-9) {
			return m * p
		}
	}
	return 10 * p
}

// secondsStep is niceStep for durations: from a minute on, steps are whole
// minutes, or 15 and 30 seconds.
func secondsStep(v float64) float64 {
	if v <= 10 {
		return niceStep(v)
	}
	for _, m := range []float64{15, 20, 30, 60, 120, 300, 600, 900, 1800, 3600} {
		if m >= v {
			return m
		}
	}
	return niceStep(v)
}

// niceScale picks the axis for values up to v: 3 to 5 equal steps of a round
// size, with as little room left over as possible.
func niceScale(v float64, step func(float64) float64) (maxV float64, ticks int) {
	if v <= 0 {
		return 1, 4
	}
	for _, n := range []int{4, 5, 3} {
		m := step(v/float64(n)) * float64(n)
		if maxV == 0 || m < maxV-1e-9 {
			maxV, ticks = m, n
		}
	}
	return maxV, ticks
}

// fmtAxisSeconds labels a duration tick: 7.5s, 45s, 2m, 2m 30s.
func fmtAxisSeconds(v float64) string {
	if v < 60 {
		return strconv.FormatFloat(v, 'f', -1, 64) + "s"
	}
	m, sec := int(v)/60, math.Mod(v, 60)
	if sec == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dm %ss", m, strconv.FormatFloat(sec, 'f', -1, 64))
}

// fmtAxis labels a plain tick without trailing zeros.
func fmtAxis(unit string) func(float64) string {
	return func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + unit }
}

// axis draws vertical grid lines with labels under the plot.
func (s *svg) axis(x0, width, maxV float64, ticks int, top, bottom float64, format func(float64) string) {
	for i := 0; i <= ticks; i++ {
		v := maxV * float64(i) / float64(ticks)
		x := x0 + width*float64(i)/float64(ticks)
		s.line(x, top, x, bottom, gridColor, 0.5, i > 0)
		s.text(x, bottom+14, "middle", "currentColor", format(v), ` fill-opacity="0.7"`)
	}
}

// note writes a small label next to x: after it, or before it when it would
// run past the right edge.
func (s *svg) note(x, y, edge float64, text string, size float64, extra string) {
	if x+8+float64(len([]rune(text)))*size*0.58 > edge {
		s.text(x-8, y, "end", "currentColor", text, fmt.Sprintf(` font-size="%g"`, size)+extra)
		return
	}
	s.text(x+8, y, "start", "currentColor", text, fmt.Sprintf(` font-size="%g"`, size)+extra)
}

// roundRow is one side's builds in the rounds chart.
type roundRow struct {
	label string
	xs    []float64
	color string
}

// coldWarmRows are the rows of the rounds charts: base and head, with an
// empty build cache or a warm one. A chart without builds gets no rows.
func coldWarmRows(r *Results, cold bool) []roundRow {
	pick, state := Side.warm, "warm"
	if cold {
		pick, state = Side.cold, "cold"
	}
	base, head := seconds(pick(r.Base)), seconds(pick(r.Head))
	if len(base)+len(head) == 0 {
		return nil
	}
	return []roundRow{{"base · " + state, base, baseColor}, {"head · " + state, head, headColor}}
}

// roundsChart puts a set of timed builds on one axis: a dot per build, one
// row per side, with the median marked.
func roundsChart(rows []roundRow, label string) template.HTML {
	maxV := 0.0
	for _, rw := range rows {
		for _, x := range rw.xs {
			maxV = math.Max(maxV, x)
		}
	}
	if maxV == 0 {
		return ""
	}
	maxV, ticks := niceScale(maxV, secondsStep)
	const (
		w, left, right, rowH, top = 760.0, 110.0, 20.0, 34.0, 10.0
	)
	plotW := w - left - right
	h := top + rowH*float64(len(rows)) + 28
	s := newSVG(int(w), int(h), label)
	s.axis(left, plotW, maxV, ticks, top, top+rowH*float64(len(rows)), fmtAxisSeconds)
	for i, rw := range rows {
		y := top + rowH*float64(i) + rowH/2
		s.text(left-10, y+4, "end", "currentColor", rw.label)
		if len(rw.xs) == 0 {
			continue
		}
		med := summarize(rw.xs).Median
		mx := left + plotW*med/maxV
		s.line(mx, y-11, mx, y+11, rw.color, 2, false)
		for j, x := range rw.xs {
			s.circle(left+plotW*x/maxV, y, 5, rw.color, fmt.Sprintf("%s round %d: %s", rw.label, j+1, fmtSeconds(x)))
		}
		s.note(mx, y-8, w, "median "+fmtSeconds(med), 11, ` fill-opacity="0.8"`)
	}
	return s.html()
}

// pipeChart draws each pipe's median time, base above head.
func pipeChart(rows []PipeRow) template.HTML {
	if len(rows) == 0 {
		return ""
	}
	maxV := 0.0
	for _, r := range rows {
		maxV = math.Max(maxV, math.Max(r.Base, r.Head))
	}
	maxV, ticks := niceScale(maxV, secondsStep)
	const (
		w, left, right, rowH, barH, top = 760.0, 230.0, 70.0, 34.0, 11.0, 6.0
	)
	plotW := w - left - right
	h := top + rowH*float64(len(rows)) + 26
	s := newSVG(int(w), int(h), "Median time of each GoReleaser pipe, base and head")
	s.axis(left, plotW, maxV, ticks, top, top+rowH*float64(len(rows)), fmtAxisSeconds)
	for i, r := range rows {
		y := top + rowH*float64(i)
		s.text(left-10, y+rowH/2+4, "end", "currentColor", r.Name)
		for j, v := range []float64{r.Base, r.Head} {
			color, who := baseColor, "base"
			if j == 1 {
				color, who = headColor, "head"
			}
			by := y + 5 + float64(j)*(barH+2)
			if v < 0 {
				s.text(left+4, by+barH-1, "start", "currentColor", who+": not run", ` font-size="10" fill-opacity="0.6"`)
				continue
			}
			bw := plotW * v / maxV
			s.rect(left, by, bw, barH, color, fmt.Sprintf("%s %s: %s", who, r.Name, fmtSeconds(v)))
			s.text(left+bw+5, by+barH-1, "start", "currentColor", fmtSeconds(v), ` font-size="10"`)
		}
	}
	return s.html()
}

// assetChart compares the archives' sizes.
func assetChart(rows []SizeRow) template.HTML {
	var archives []SizeRow
	maxV := int64(0)
	for _, r := range rows {
		if r.Type != "Archive" {
			continue
		}
		archives = append(archives, r)
		maxV = max(maxV, r.Base, r.Head)
	}
	if len(archives) == 0 {
		return ""
	}
	maxMiB, ticks := niceScale(float64(maxV)/(1<<20), niceStep)
	const (
		w, left, right, rowH, barH, top = 760.0, 190.0, 80.0, 34.0, 11.0, 6.0
	)
	plotW := w - left - right
	h := top + rowH*float64(len(archives)) + 26
	s := newSVG(int(w), int(h), "Archive sizes, base and head")
	s.axis(left, plotW, maxMiB, ticks, top, top+rowH*float64(len(archives)), fmtAxis(" MiB"))
	for i, r := range archives {
		y := top + rowH*float64(i)
		s.text(left-10, y+rowH/2+4, "end", "currentColor", r.Name)
		for j, v := range []int64{r.Base, r.Head} {
			color, who := baseColor, "base"
			if j == 1 {
				color, who = headColor, "head"
			}
			by := y + 5 + float64(j)*(barH+2)
			if v < 0 {
				continue
			}
			bw := plotW * (float64(v) / (1 << 20)) / maxMiB
			s.rect(left, by, bw, barH, color, fmt.Sprintf("%s %s: %s", who, r.Name, fmtBytes(v)))
			s.text(left+bw+5, by+barH-1, "start", "currentColor", fmtBytes(v), ` font-size="10"`)
		}
	}
	return s.html()
}

// rangeChart draws a startup scenario's spread on each side: a bar from the
// fastest exec to the 95th percentile, with the median marked.
func rangeChart(c Comparison) template.HTML {
	maxV, ticks := niceScale(math.Max(c.Base.P95, c.Head.P95)*1.05, niceStep)
	const (
		w, left, right, rowH, top = 760.0, 60.0, 20.0, 30.0, 6.0
	)
	plotW := w - left - right
	h := top + rowH*2 + 26
	s := newSVG(int(w), int(h), "Startup time spread, base and head")
	s.axis(left, plotW, maxV, ticks, top, top+rowH*2, fmtAxis(" ms"))
	for i, side := range []struct {
		label string
		sum   Summary
		color string
	}{{"base", c.Base, baseColor}, {"head", c.Head, headColor}} {
		y := top + rowH*float64(i) + rowH/2
		s.text(left-10, y+4, "end", "currentColor", side.label)
		x1 := left + plotW*side.sum.Min/maxV
		x2 := left + plotW*side.sum.P95/maxV
		s.rect(x1, y-6, x2-x1, 12, side.color, fmt.Sprintf("%s: min %s, p95 %s", side.label, fmtMillis(side.sum.Min), fmtMillis(side.sum.P95)))
		mx := left + plotW*side.sum.Median/maxV
		s.line(mx, y-10, mx, y+10, "currentColor", 2, false)
		s.note(x2-2, y+4, w, "median "+fmtMillis(side.sum.Median), 11, "")
	}
	return s.html()
}
