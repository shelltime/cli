package main

import (
	"fmt"
	"html/template"
	"math"
	"strings"
)

// marker is the first line of report.md; perf/comment.sh finds the PR
// comment to update by it.
const marker = "<!-- shelltime-release-check -->"

// releaseTypes are the artifacts a GitHub release carries.
var releaseTypes = []string{"Archive", "SBOM", "Checksum", "Metadata"}

// reproTypes are the artifacts that must reproduce. SBOMs never do (Syft
// stamps a time and a random document id), and metadata.json holds the
// release date.
var reproTypes = []string{"Binary", "Archive", "Checksum", "Homebrew Cask"}

// View is what the HTML template and the markdown summary draw.
type View struct {
	R        *Results
	HTMLName string

	Warm, Cold *Comparison
	Pipes      []PipeRow
	Cards      []Card
	Assets     []SizeRow
	AssetTotal SizeRow
	Binaries   []SizeRow
	Repro      []ReproRow
	// ReproBase/ReproHead count reproducible binaries and archives;
	// ReproTotal is how many each side has.
	ReproBase, ReproHead, ReproBaseTotal, ReproHeadTotal int
	ReproKnown                                           bool
	Startup                                              []StartupRow
	ChangedFeatures, SameFeatures                        []FeatureRow
	ConfigDiff, CaskDiff                                 []DiffLine
	Notes                                                template.HTML
	WarmChart, ColdChart, PipeChart, AssetChart          template.HTML
}

// Card is one headline number.
type Card struct {
	Label, Value, Detail string
	Tone                 string // good, bad, neutral
}

// PipeRow is one GoReleaser pipe's median time on each side.
type PipeRow struct {
	Name       string
	Base, Head float64 // seconds; -1 when the side did not run it
}

// SizeRow compares one artifact's size.
type SizeRow struct {
	Key, Name, Type, Target string
	Base, Head              int64 // bytes; -1 when the side has no such artifact
	BaseCount, HeadCount    int   // for totals
}

// Status says whether the artifact is new, gone or on both sides.
func (s SizeRow) Status() string {
	switch {
	case s.Base < 0:
		return "new"
	case s.Head < 0:
		return "removed"
	}
	return ""
}

// ReproRow says whether one artifact came out the same in both builds of a side.
type ReproRow struct {
	Name, Type               string
	Base, Head               string // "yes", "no", "" (no such artifact), "?" (no twin)
	BaseSHA, HeadSHA         string
	BaseTwinSHA, HeadTwinSHA string
}

// StartupRow is one startup scenario, in milliseconds.
type StartupRow struct {
	Name string
	// Measured is whether both sides have execs to compare. A scenario that
	// stopped early still compares the execs it has.
	Measured bool
	C        Comparison
	Chart    template.HTML
	Error    string
}

// DiffLine is one line of a unified diff.
type DiffLine struct {
	Kind string // add, del, hunk, meta, ctx
	Text string
}

func newView(r *Results, htmlName string) *View {
	v := &View{R: r, HTMLName: htmlName, Notes: template.HTML(r.NotesHTML)} //nolint:gosec // rendered by GitHub's markdown API
	if w := r.Base.warm(); len(w) > 0 && len(r.Head.warm()) > 0 {
		c := compareSamples(seconds(w), seconds(r.Head.warm()))
		v.Warm = &c
	}
	if len(r.Base.cold()) > 0 && len(r.Head.cold()) > 0 {
		c := compareSamples(seconds(r.Base.cold()), seconds(r.Head.cold()))
		v.Cold = &c
	}
	v.Pipes = pipeRows(r.Base.warm(), r.Head.warm())

	for _, k := range artifactKeys(r.Base, r.Head, releaseTypes...) {
		row := sizeRow(r, k)
		v.Assets = append(v.Assets, row)
		if row.Base >= 0 {
			v.AssetTotal.Base += row.Base
			v.AssetTotal.BaseCount++
		}
		if row.Head >= 0 {
			v.AssetTotal.Head += row.Head
			v.AssetTotal.HeadCount++
		}
	}
	for _, k := range artifactKeys(r.Base, r.Head, "Binary") {
		v.Binaries = append(v.Binaries, sizeRow(r, k))
	}
	v.repro(r)

	for _, s := range r.Startup {
		row := StartupRow{Name: s.Name, Error: s.Error}
		if len(s.Base) > 0 && len(s.Head) > 0 {
			row.Measured = true
			row.C = compareSamples(scale(s.Base, 1000), scale(s.Head, 1000))
			row.Chart = rangeChart(row.C)
		}
		v.Startup = append(v.Startup, row)
	}
	for _, f := range r.Features {
		if f.Changed() {
			v.ChangedFeatures = append(v.ChangedFeatures, f)
		} else {
			v.SameFeatures = append(v.SameFeatures, f)
		}
	}
	v.ConfigDiff = parseDiff(r.ConfigDiff)
	v.CaskDiff = parseDiff(r.CaskDiff)
	v.WarmChart = roundsChart(coldWarmRows(r, false), "Every timed snapshot release with a warm build cache")
	v.ColdChart = roundsChart(coldWarmRows(r, true), "Every timed snapshot release with an empty build cache")
	v.PipeChart = pipeChart(v.Pipes)
	v.AssetChart = assetChart(v.Assets)
	v.cards()
	return v
}

func sizeRow(r *Results, key string) SizeRow {
	row := SizeRow{Key: key, Base: -1, Head: -1}
	if a, ok := r.Base.artifact(key); ok {
		row.Name, row.Type, row.Target, row.Base = a.Name, a.Type, a.Target, a.Size
	}
	if a, ok := r.Head.artifact(key); ok {
		row.Name, row.Type, row.Target, row.Head = a.Name, a.Type, a.Target, a.Size
	}
	return row
}

func (v *View) repro(r *Results) {
	status := func(s Side, key string) (string, string, string) {
		a, ok := s.artifact(key)
		if !ok {
			return "", "", ""
		}
		twin, ok := s.Twin[key]
		if !ok {
			return "?", a.SHA256, ""
		}
		if twin == a.SHA256 {
			return "yes", a.SHA256, twin
		}
		return "no", a.SHA256, twin
	}
	v.ReproKnown = r.Base.Twin != nil || r.Head.Twin != nil
	for _, k := range artifactKeys(r.Base, r.Head, append(reproTypes, "SBOM", "Metadata")...) {
		row := ReproRow{}
		if a, ok := r.Head.artifact(k); ok {
			row.Name, row.Type = displayName(a), a.Type
		} else if a, ok := r.Base.artifact(k); ok {
			row.Name, row.Type = displayName(a), a.Type
		}
		row.Base, row.BaseSHA, row.BaseTwinSHA = status(r.Base, k)
		row.Head, row.HeadSHA, row.HeadTwinSHA = status(r.Head, k)
		v.Repro = append(v.Repro, row)
		if row.Type != "Binary" && row.Type != "Archive" {
			continue
		}
		if row.Base != "" {
			v.ReproBaseTotal++
			if row.Base == "yes" {
				v.ReproBase++
			}
		}
		if row.Head != "" {
			v.ReproHeadTotal++
			if row.Head == "yes" {
				v.ReproHead++
			}
		}
	}
}

func displayName(a Artifact) string {
	if a.Type == "Binary" {
		return a.Name + " (" + a.Target + ")"
	}
	return a.Name
}

func pipeRows(base, head []Build) []PipeRow {
	bOrder, bTimes := pipeSeconds(base)
	hOrder, hTimes := pipeSeconds(head)
	order := hOrder
	seen := map[string]bool{}
	for _, n := range hOrder {
		seen[n] = true
	}
	for _, n := range bOrder {
		if !seen[n] {
			order = append(order, n)
		}
	}
	var rows []PipeRow
	for _, n := range order {
		row := PipeRow{Name: n, Base: -1, Head: -1}
		if xs, ok := bTimes[n]; ok {
			row.Base = summarize(xs).Median
		}
		if xs, ok := hTimes[n]; ok {
			row.Head = summarize(xs).Median
		}
		// Pipes that take no time on either side are noise in the chart.
		if math.Max(row.Base, row.Head) < 0.05 {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

func (v *View) cards() {
	r := v.R
	if v.Warm != nil {
		v.Cards = append(v.Cards, Card{
			Label:  "Warm snapshot release",
			Value:  fmtSeconds(v.Warm.Head.Median),
			Detail: fmt.Sprintf("%s vs %s on base · %s", fmtSignedPercent(v.Warm.Percent), fmtSeconds(v.Warm.Base.Median), fmtP(v.Warm.P)),
			Tone:   tone(v.Warm.Percent, v.Warm.Significant(), true),
		})
	}
	if v.Cold != nil {
		v.Cards = append(v.Cards, Card{
			Label:  "Cold build cache",
			Value:  fmtSeconds(v.Cold.Head.Median),
			Detail: fmt.Sprintf("%s vs %s on base", fmtSignedPercent(v.Cold.Percent), fmtSeconds(v.Cold.Base.Median)),
			Tone:   tone(v.Cold.Percent, v.Cold.N() > 1 && v.Cold.Significant(), true),
		})
	}
	if v.AssetTotal.HeadCount > 0 || v.AssetTotal.BaseCount > 0 {
		v.Cards = append(v.Cards, Card{
			Label: "Release assets",
			Value: fmt.Sprintf("%d files", v.AssetTotal.HeadCount),
			Detail: fmt.Sprintf("%s · base had %d files, %s", fmtBytes(v.AssetTotal.Head), v.AssetTotal.BaseCount,
				fmtBytes(v.AssetTotal.Base)),
			Tone: "neutral",
		})
	}
	if v.ReproKnown {
		t := "neutral"
		if v.ReproHead == v.ReproHeadTotal && v.ReproHeadTotal > 0 {
			t = "good"
		} else if v.ReproHead < v.ReproBase {
			t = "bad"
		}
		v.Cards = append(v.Cards, Card{
			Label:  "Reproducible binaries + archives",
			Value:  fmt.Sprintf("%d / %d", v.ReproHead, v.ReproHeadTotal),
			Detail: fmt.Sprintf("base: %d / %d", v.ReproBase, v.ReproBaseTotal),
			Tone:   t,
		})
	}
	// The CLI's startup is the headline; the daemon's is in its section.
	for _, s := range v.Startup {
		if s.Name != scenarios[0].name || !s.Measured {
			continue
		}
		v.Cards = append(v.Cards, Card{
			Label:  "`" + s.Name + "`",
			Value:  fmtMillis(s.C.Head.Median),
			Detail: fmt.Sprintf("%s vs %s on base · %s", fmtSignedPercent(s.C.Percent), fmtMillis(s.C.Base.Median), fmtP(s.C.P)),
			Tone:   tone(s.C.Percent, s.C.Significant(), true),
		})
	}
	if !r.Head.Check.OK {
		v.Cards = append([]Card{{Label: "goreleaser check", Value: "failed", Detail: "on head", Tone: "bad"}}, v.Cards...)
	}
}

// N is the smaller side's sample count.
func (c Comparison) N() int { return min(c.Base.N, c.Head.N) }

// tone colours a change: lower is better when lowerBetter. Changes within
// 2% or not significant are neutral.
func tone(percent float64, significant, lowerBetter bool) string {
	if !significant || math.Abs(percent) < 2 {
		return "neutral"
	}
	if (percent < 0) == lowerBetter {
		return "good"
	}
	return "bad"
}

// headFailure says why the head side counts as broken, or "".
func (v *View) headFailure() string {
	h := v.R.Head
	if !h.Check.OK {
		return "goreleaser check fails on head: " + firstLine(h.Check.ExitMessage+" "+h.Check.Output)
	}
	if h.Error != "" {
		return "head: " + h.Error
	}
	for _, b := range h.Builds {
		if !b.OK {
			return "a head snapshot release failed: " + b.Error
		}
	}
	return ""
}

func parseDiff(text string) []DiffLine {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var out []DiffLine
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		kind := "ctx"
		switch {
		case strings.HasPrefix(line, "diff --git"), strings.HasPrefix(line, "index "),
			strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "),
			strings.HasPrefix(line, "new file"), strings.HasPrefix(line, "deleted file"):
			kind = "meta"
		case strings.HasPrefix(line, "@@"):
			kind = "hunk"
		case strings.HasPrefix(line, "+"):
			kind = "add"
		case strings.HasPrefix(line, "-"):
			kind = "del"
		}
		out = append(out, DiffLine{Kind: kind, Text: line})
	}
	return out
}

// DiffStat counts added and removed lines.
func DiffStat(lines []DiffLine) (add, del int) {
	for _, l := range lines {
		switch l.Kind {
		case "add":
			add++
		case "del":
			del++
		}
	}
	return add, del
}

func scale(xs []float64, f float64) []float64 {
	out := make([]float64, len(xs))
	for i, x := range xs {
		out[i] = x * f
	}
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// --- formatting ---

func fmtBytes(n int64) string {
	if n < 0 {
		return "—"
	}
	f := float64(n)
	switch {
	case f >= 1<<20:
		return fmt.Sprintf("%.2f MiB", f/(1<<20))
	case f >= 1<<10:
		return fmt.Sprintf("%.1f KiB", f/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func fmtSignedBytes(n int64) string {
	if n == 0 {
		return "±0 B"
	}
	sign := "+"
	if n < 0 {
		sign, n = "−", -n
	}
	return sign + fmtBytes(n)
}

func fmtSeconds(s float64) string {
	if s >= 60 {
		return fmt.Sprintf("%dm %04.1fs", int(s)/60, math.Mod(s, 60))
	}
	return fmt.Sprintf("%.2f s", s)
}

func fmtSignedSeconds(s float64) string {
	sign := "+"
	if s < 0 {
		sign, s = "−", -s
	}
	return sign + fmtSeconds(s)
}

func fmtMillis(ms float64) string { return fmt.Sprintf("%.2f ms", ms) }

func fmtSignedPercent(p float64) string {
	if math.IsNaN(p) || math.IsInf(p, 0) {
		return "—"
	}
	if math.Abs(p) < 0.05 {
		return "±0.0%"
	}
	if p < 0 {
		return fmt.Sprintf("−%.1f%%", -p)
	}
	return fmt.Sprintf("+%.1f%%", p)
}

func fmtPercentOf(delta, base int64) string {
	if base <= 0 {
		return "—"
	}
	return fmtSignedPercent(100 * float64(delta) / float64(base))
}

func fmtP(p float64) string {
	switch {
	case p < 0:
		return "n too small"
	case p < 0.001:
		return "p < 0.001"
	}
	return fmt.Sprintf("p = %.3f", p)
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// markdown is the summary for the PR comment and the job summary. The
// workflow puts the link to the HTML report under the marker line.
func (v *View) markdown() string {
	var b strings.Builder
	r := v.R
	fmt.Fprintln(&b, marker)
	fmt.Fprintf(&b, "### 📦 Release check: %s → %s\n\n", r.Base.Label, r.Head.Label)
	if f := v.headFailure(); f != "" {
		fmt.Fprintf(&b, "> [!CAUTION]\n> %s\n\n", oneLine(f))
	}
	if r.Base.Error != "" {
		fmt.Fprintf(&b, "> [!NOTE]\n> The base could not be measured: %s\n\n", oneLine(r.Base.Error))
	}
	fmt.Fprintln(&b, "| | base | head | change |")
	fmt.Fprintln(&b, "|---|---:|---:|---:|")
	if v.Warm != nil {
		fmt.Fprintf(&b, "| Snapshot release, warm cache (median of %d) | %s | %s | %s (%s) |\n", v.Warm.N(),
			fmtSeconds(v.Warm.Base.Median), fmtSeconds(v.Warm.Head.Median), fmtSignedPercent(v.Warm.Percent), fmtP(v.Warm.P))
	}
	if v.Cold != nil {
		fmt.Fprintf(&b, "| Snapshot release, empty build cache | %s | %s | %s |\n",
			fmtSeconds(v.Cold.Base.Median), fmtSeconds(v.Cold.Head.Median), fmtSignedPercent(v.Cold.Percent))
	}
	if v.AssetTotal.BaseCount+v.AssetTotal.HeadCount > 0 {
		fmt.Fprintf(&b, "| Release assets | %d files, %s | %d files, %s | %s |\n",
			v.AssetTotal.BaseCount, fmtBytes(v.AssetTotal.Base), v.AssetTotal.HeadCount, fmtBytes(v.AssetTotal.Head),
			fmtSignedBytes(v.AssetTotal.Head-v.AssetTotal.Base))
	}
	if v.ReproKnown {
		fmt.Fprintf(&b, "| Reproducible binaries and archives | %d / %d | %d / %d | |\n",
			v.ReproBase, v.ReproBaseTotal, v.ReproHead, v.ReproHeadTotal)
	}
	for _, s := range v.Startup {
		if !s.Measured {
			fmt.Fprintf(&b, "| `%s` | not measured | | %s |\n", s.Name, oneLine(s.Error))
			continue
		}
		fmt.Fprintf(&b, "| `%s` (median of %d) | %s | %s | %s (%s) |\n", s.Name, s.C.N(),
			fmtMillis(s.C.Base.Median), fmtMillis(s.C.Head.Median), fmtSignedPercent(s.C.Percent), fmtP(s.C.P))
	}
	if len(v.ChangedFeatures) > 0 {
		fmt.Fprint(&b, "\n**Release features that change**\n\n")
		for _, f := range v.ChangedFeatures {
			fmt.Fprintf(&b, "- **%s**: %s → %s\n", f.Title, orOff(f.Base), orOff(f.Head))
		}
	}
	fmt.Fprintf(&b, "\n<sub>GoReleaser %s · %s · %s/%s, %d CPUs. Builds alternate between base and head on one runner.</sub>\n",
		orUnknown(r.GoReleaser), orUnknown(r.Go), r.Host.OS, r.Host.Arch, r.Host.CPUs)
	return b.String()
}

func orOff(s string) string {
	if s == "" {
		return "off"
	}
	return s
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
