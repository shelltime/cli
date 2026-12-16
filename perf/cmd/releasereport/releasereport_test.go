package main

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func near(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

func TestSummarize(t *testing.T) {
	s := summarize([]float64{4, 1, 3, 2, 5})
	if s.N != 5 || s.Min != 1 || s.Max != 5 || s.Median != 3 || s.Mean != 3 {
		t.Fatalf("summary = %+v", s)
	}
	// Sample SD of 1..5 is sqrt(2.5).
	if !near(s.SD, math.Sqrt(2.5), 1e-12) {
		t.Errorf("SD = %v", s.SD)
	}
	// t(0.975, 4) = 2.776; half width = 2.776 * 1.5811 / sqrt(5) = 1.963.
	if !near(s.CIHigh-s.Mean, 1.963, 1e-3) || !near(s.Mean-s.CILow, 1.963, 1e-3) {
		t.Errorf("CI = [%v, %v]", s.CILow, s.CIHigh)
	}
	if !near(s.P95, 4.8, 1e-12) {
		t.Errorf("P95 = %v", s.P95)
	}

	one := summarize([]float64{7})
	if one.CILow != 7 || one.CIHigh != 7 || one.SD != 0 {
		t.Errorf("single value: %+v", one)
	}
	if empty := summarize(nil); empty.N != 0 || empty.Mean != 0 {
		t.Errorf("empty: %+v", empty)
	}
}

func TestTQuantile(t *testing.T) {
	for _, c := range []struct{ v, want float64 }{{1, 12.706}, {4, 2.776}, {30, 2.042}, {1000, 1.962}} {
		if got := tQuantile(0.975, c.v); !near(got, c.want, 1e-3) {
			t.Errorf("t(0.975, %v) = %v, want %v", c.v, got, c.want)
		}
	}
}

func TestCompareSamples(t *testing.T) {
	base := []float64{10, 10.2, 9.9, 10.1, 9.8, 10, 10.1, 9.9}
	same := []float64{10.1, 9.9, 10, 10.2, 9.8, 10, 10, 10.1}
	slower := []float64{12, 12.1, 11.9, 12.2, 11.8, 12, 12.1, 11.9}

	if c := compareSamples(base, same); c.Significant() {
		t.Errorf("same distribution reported as different: p = %v", c.P)
	}
	c := compareSamples(base, slower)
	if !c.Significant() || c.P > 1e-6 {
		t.Errorf("clear slowdown not significant: p = %v", c.P)
	}
	if !near(c.Delta, 2, 1e-9) || !near(c.Percent, 20, 1e-9) {
		t.Errorf("delta = %v, percent = %v", c.Delta, c.Percent)
	}

	if c := compareSamples([]float64{1}, []float64{2}); c.P != -1 || c.Significant() {
		t.Errorf("one value per side should have no p-value: %v", c.P)
	}
	if c := compareSamples([]float64{3, 3}, []float64{3, 3}); c.P != 1 {
		t.Errorf("equal constant samples: p = %v", c.P)
	}
	if c := compareSamples([]float64{3, 3}, []float64{4, 4}); c.P != 0 {
		t.Errorf("different constant samples: p = %v", c.P)
	}
}

func TestPipesFromLog(t *testing.T) {
	at := func(ms int) time.Duration { return time.Duration(ms) * time.Millisecond }
	lines := []logLine{
		{at(0), "  • starting release..."},
		{at(10), "  • loading                                          path=.goreleaser.yaml"},
		{at(30), "  • skipping announce, publish and validate..."},
		{at(40), "  • \x1b[1mbuilding binaries\x1b[0m"},
		{at(45), "    • building                                       binary=dist/a"},
		{at(3040), "  • archives"},
		{at(5040), "  • release succeeded after 5s"},
		{at(5050), "  • thanks for using GoReleaser!"},
	}
	got := pipesFromLog(lines, at(5100))
	want := []PipeTime{{"loading", 0.02}, {"building binaries", 3.0}, {"archives", 2.0}}
	if len(got) != len(want) {
		t.Fatalf("pipes = %+v", got)
	}
	for i := range want {
		if got[i].Name != want[i].Name || !near(got[i].Seconds, want[i].Seconds, 1e-9) {
			t.Errorf("pipe %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseDiff(t *testing.T) {
	lines := parseDiff("diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n keep\n-old\n+new\n+more\n")
	kinds := make([]string, len(lines))
	for i, l := range lines {
		kinds[i] = l.Kind
	}
	if got := strings.Join(kinds, " "); got != "meta meta meta meta hunk ctx del add add" {
		t.Errorf("kinds = %s", got)
	}
	if add, del := DiffStat(lines); add != 2 || del != 1 {
		t.Errorf("stat = +%d -%d", add, del)
	}
	if parseDiff("  \n") != nil {
		t.Error("blank diff should parse to nothing")
	}
}

func TestFormatting(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{fmtBytes(512), "512 B"},
		{fmtBytes(1536), "1.5 KiB"},
		{fmtBytes(3 << 20), "3.00 MiB"},
		{fmtSignedBytes(0), "±0 B"},
		{fmtSignedBytes(-2048), "−2.0 KiB"},
		{fmtSignedPercent(12.345), "+12.3%"},
		{fmtSignedPercent(-0.04), "±0.0%"},
		{shortSHA("0123456789abcdef"), "0123456789ab"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// writeConfig puts a release configuration in a temporary checkout.
func writeConfig(t *testing.T, goreleaser, workflow string) releaseConfig {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".goreleaser.yaml"), []byte(goreleaser), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".github", "workflows", "release.yaml"), []byte(workflow), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, err := loadReleaseConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	return rc
}

func TestDetectFeatures(t *testing.T) {
	// testdata/head is a copy of the release configuration that turned these
	// features on, so later edits to the real one don't fail this test.
	head, err := loadReleaseConfig(filepath.Join("testdata", "head"))
	if err != nil {
		t.Fatal(err)
	}
	base := writeConfig(t, `version: 2
builds:
  - id: cli
    main: ./cmd/cli/main.go
    binary: shelltime
release:
  github: {owner: shelltime, name: cli}
`, "      - run: mockery\n      - uses: goreleaser/goreleaser-action@v6\n        with:\n          version: \"~> v2\"\n")

	rows := detectFeatures(base, head)
	byID := map[string]FeatureRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	for _, id := range []string{"committed-tree", "reproducible-builds", "reproducible-archives", "main-package", "sbom",
		"attest", "notarize-timeout", "changelog", "cask-zap", "report-sizes"} {
		r, ok := byID[id]
		if !ok {
			t.Errorf("%s: no row", id)
			continue
		}
		if r.Head == "" || !r.Changed() {
			t.Errorf("%s: base %q → head %q, want it turned on", id, r.Base, r.Head)
		}
	}
	if r := byID["committed-tree"]; r.Base != "mockery's mocks compiled in" || r.Head != "ignored files removed" {
		t.Errorf("committed-tree: %q → %q", r.Base, r.Head)
	}
	if r := byID["preflight"]; r.Base != "warn only" || r.Head != "abort on failure" {
		t.Errorf("preflight: %q → %q, want warn only → abort on failure", r.Base, r.Head)
	}
	if r := byID["action"]; !strings.Contains(r.Head, "v7") || !strings.Contains(r.Head, "v2.20") {
		t.Errorf("action: %q", r.Head)
	}
	// Changed rows come first.
	seenSame := false
	for _, r := range rows {
		if !r.Changed() {
			seenSame = true
		} else if seenSame {
			t.Errorf("%s is changed but listed after an unchanged row", r.ID)
		}
	}
}

func sampleResults() *Results {
	build := func(round int, secs float64, pipes ...PipeTime) Build {
		return Build{Round: round, Seconds: secs, OK: true, Pipes: pipes}
	}
	bin := Artifact{Key: "cli/linux_amd64_v1/shelltime", Name: "shelltime", Type: "Binary", Target: "linux_amd64_v1", ID: "cli", Size: 24 << 20, SHA256: "aa"}
	arc := Artifact{Key: "cli_Linux_x86_64.tar.gz", Name: "cli_Linux_x86_64.tar.gz", Type: "Archive", Size: 18 << 20, SHA256: "bb"}
	sbom := Artifact{Key: "cli_Linux_x86_64.tar.gz.sbom.json", Name: "cli_Linux_x86_64.tar.gz.sbom.json", Type: "SBOM", Size: 200 << 10, SHA256: "cc"}
	headBin := bin
	headBin.SHA256 = "dd"
	return &Results{
		Generated:   time.Date(2026, 12, 16, 3, 38, 0, 0, time.UTC),
		GoReleaser:  "v2.20.6",
		Go:          "go1.27.1",
		Host:        Host{OS: "linux", Arch: "amd64", CPUs: 4},
		Rounds:      3,
		StartupRuns: 4,
		Base: Side{
			Label: "main", Ref: "e9301d1",
			Builds:    []Build{build(1, 12, PipeTime{"building binaries", 3.5}), build(2, 12.4), build(3, 11.9)},
			Artifacts: []Artifact{bin, arc},
			Twin:      map[string]string{bin.Key: "zz", arc.Key: "yy"},
			Check:     CheckResult{OK: true},
		},
		Head: Side{
			Label: "PR #1", Ref: "886e7c2",
			Builds:    []Build{build(1, 21, PipeTime{"building binaries", 3.2}, PipeTime{"software bill of materials", 8.9}), build(2, 21.2), build(3, 20.8)},
			Artifacts: []Artifact{headBin, arc, sbom},
			Twin:      map[string]string{headBin.Key: "dd", arc.Key: "bb", sbom.Key: "xx"},
			Check:     CheckResult{OK: true},
		},
		Startup: []StartupScenario{{Name: "shelltime --version", Base: []float64{5.6, 5.7, 5.8, 5.6}, Head: []float64{5.6, 5.6, 5.7, 5.8}}},
		Features: []FeatureRow{
			{ID: "sbom", Title: "SBOMs", What: "One per `archive`.", Head: "syft · per archive"},
			{ID: "checksum", Title: "Checksums", Base: "sha256", Head: "sha256"},
		},
		ConfigDiff: "diff --git a/.goreleaser.yaml b/.goreleaser.yaml\n@@ -1 +1 @@\n-old <script>\n+new\n",
		NotesHTML:  "<p>Hello <strong>there</strong></p>",
	}
}

func TestReportRenders(t *testing.T) {
	v := newView(sampleResults(), "report.html")
	if f := v.headFailure(); f != "" {
		t.Fatalf("head failure: %s", f)
	}
	html, err := renderHTML(v)
	if err != nil {
		t.Fatal(err)
	}
	page := string(html)
	for _, want := range []string{
		"<title>Release check · main → PR #1</title>",
		"<p>Hello <strong>there</strong></p>", // notes are passed through
		"-old &lt;script&gt;",                 // diffs are escaped
		"One per <code>archive</code>.",       // backticks become code
		"software bill of materials",
		"cli_Linux_x86_64.tar.gz.sbom.json",
		"<svg",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	for _, unwanted := range []string{"<script", "src=\"http", "<link "} {
		if strings.Contains(page, unwanted) {
			t.Errorf("report contains %q; it must stand alone", unwanted)
		}
	}

	md := v.markdown()
	if !strings.HasPrefix(md, marker+"\n") {
		t.Errorf("markdown does not start with the marker:\n%s", md)
	}
	for _, want := range []string{"main → PR #1", "| Snapshot release, warm cache (median of 3) | 12.00 s | 21.00 s |",
		"| Reproducible binaries and archives | 0 / 2 | 2 / 2 |", "**SBOMs**: off → syft · per archive"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

func TestHeadFailure(t *testing.T) {
	r := sampleResults()
	r.Head.Builds[1].OK = false
	r.Head.Builds[1].Error = "exit status 1"
	if f := newView(r, "report.html").headFailure(); f == "" {
		t.Error("a failed head build is not reported")
	}
	r = sampleResults()
	r.Head.Check = CheckResult{OK: false, Output: "bad"}
	if f := newView(r, "report.html").headFailure(); f == "" {
		t.Error("an invalid head configuration is not reported")
	}
	r = sampleResults()
	r.Base.Check = CheckResult{OK: false}
	if f := newView(r, "report.html").headFailure(); f != "" {
		t.Errorf("a broken base fails the check: %s", f)
	}
}

func TestNiceScale(t *testing.T) {
	for _, c := range []struct {
		v      float64
		step   func(float64) float64
		max    float64
		ticks  int
		labels string
		format func(float64) string
	}{
		{230, secondsStep, 240, 4, "0s 1m 2m 3m 4m", fmtAxisSeconds},
		{24.98, secondsStep, 25, 5, "0s 5s 10s 15s 20s 25s", fmtAxisSeconds},
		{9.69, secondsStep, 10, 4, "0s 2.5s 5s 7.5s 10s", fmtAxisSeconds},
		{18.57, niceStep, 20, 4, "0 MiB 5 MiB 10 MiB 15 MiB 20 MiB", fmtAxis(" MiB")},
		{7.4, niceStep, 7.5, 3, "0 ms 2.5 ms 5 ms 7.5 ms", fmtAxis(" ms")},
	} {
		max, ticks := niceScale(c.v, c.step)
		if max != c.max || ticks != c.ticks {
			t.Errorf("niceScale(%v) = %v, %d; want %v, %d", c.v, max, ticks, c.max, c.ticks)
			continue
		}
		var labels []string
		for i := 0; i <= ticks; i++ {
			labels = append(labels, c.format(max*float64(i)/float64(ticks)))
		}
		if got := strings.Join(labels, " "); got != c.labels {
			t.Errorf("ticks for %v = %q, want %q", c.v, got, c.labels)
		}
	}
	if got := fmtAxisSeconds(150); got != "2m 30s" {
		t.Errorf("fmtAxisSeconds(150) = %q", got)
	}
}

// script writes an executable that exits 0 for its first ok runs, then 1.
func script(t *testing.T, dir, name string, ok int) string {
	t.Helper()
	path := filepath.Join(dir, name)
	count := path + ".count"
	body := "#!/bin/sh\nn=$(cat '" + count + "' 2>/dev/null || echo 0)\nn=$((n+1))\necho $n >'" + count + "'\n[ $n -le " + strconv.Itoa(ok) + " ]\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTimeStartupKeepsExecsBeforeAFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	dir := t.TempDir()
	base := map[string]string{
		"shelltime":        script(t, dir, "base-cli", 1000),
		"shelltime-daemon": script(t, dir, "base-daemon", 1000),
	}
	head := map[string]string{
		// 3 warm-ups, the first block of 10, then 2 more execs: the second
		// block runs head first (ABBA), so base stops at its first 10.
		"shelltime":        script(t, dir, "head-cli", 15),
		"shelltime-daemon": script(t, dir, "head-daemon", 1),
	}
	got, err := timeStartup(t.Context(), base, head, 40)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("scenarios = %d, want both", len(got))
	}
	cli, daemon := got[0], got[1]
	if cli.Error == "" || len(cli.Base) != 10 || len(cli.Head) != 12 {
		t.Errorf("cli: error %q, %d base and %d head execs; want an error after 10 and 12",
			cli.Error, len(cli.Base), len(cli.Head))
	}
	if !strings.Contains(daemon.Error, "warm-up") || len(daemon.Base)+len(daemon.Head) != 0 {
		t.Errorf("daemon: error %q, %d+%d execs; want a warm-up error and none",
			daemon.Error, len(daemon.Base), len(daemon.Head))
	}

	r := sampleResults()
	r.Startup = got
	v := newView(r, "report.html")
	if !v.Startup[0].Measured || v.Startup[1].Measured {
		t.Errorf("measured = %v, %v", v.Startup[0].Measured, v.Startup[1].Measured)
	}
	page, err := renderHTML(v)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(page), "Stopped early") != 2 {
		t.Error("the report does not say both scenarios stopped early")
	}
	if md := v.markdown(); !strings.Contains(md, "| `shelltime-daemon --version` | not measured |") {
		t.Errorf("markdown lacks the unmeasured scenario:\n%s", md)
	}
}

func TestArtifactsErrorIsReportedNotFatal(t *testing.T) {
	r := sampleResults()
	r.Head.Artifacts = nil
	r.Head.ArtifactsError = "open dist/artifacts.json: no such file or directory"
	v := newView(r, "report.html")
	if f := v.headFailure(); f != "" {
		t.Errorf("an unreadable artifacts.json fails the check: %s", f)
	}
	page, err := renderHTML(v)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "could not be read") {
		t.Error("the report does not mention the unreadable artifacts")
	}
}

func TestReproducibleArchivesChecksEveryArchive(t *testing.T) {
	detect := func(goreleaser string) string {
		for _, f := range features {
			if f.id == "reproducible-archives" {
				return f.detect(writeConfig(t, goreleaser, ""))
			}
		}
		t.Fatal("no reproducible-archives detector")
		return ""
	}
	// The first archive fixes its binaries but not its files; the second
	// fixes nothing, which makes the release not reproducible at all.
	if got := detect(`archives:
  - builds_info: {mtime: "{{ .CommitDate }}"}
    files: [{src: LICENSE}]
  - files: [{src: LICENSE}]
`); got != "" {
		t.Errorf("one archive without builds_info: %q, want off", got)
	}
	if got := detect(`archives:
  - builds_info: {mtime: "{{ .CommitDate }}"}
    files: [{src: LICENSE}]
`); got != "binaries only" {
		t.Errorf("files without info: %q, want binaries only", got)
	}
}
