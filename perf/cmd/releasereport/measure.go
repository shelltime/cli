package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// buildEnv is set for every GoReleaser run. The secrets the release config
// reads are empty or dummies: a snapshot publishes nothing, notarization is
// off without QUILL_SIGN_P12, and an empty Uptrace DSN keeps telemetry out of
// the startup timings. GoReleaser (v2.18+) writes to the job summary in
// Actions; the check writes its own.
var buildEnv = []string{
	"UPTRACE_DSN=",
	"HOMEBREW_TAP_GITHUB_TOKEN=release-check",
	"QUILL_SIGN_P12=",
	"NO_COLOR=1",
	"GITHUB_STEP_SUMMARY=",
}

// filteredEnv drops variables the check sets itself, so a value in the
// caller's environment (QUILL_SIGN_P12 on a release machine) cannot leak in.
func filteredEnv(extra ...string) []string {
	drop := map[string]bool{}
	for _, kv := range append(append([]string{}, buildEnv...), extra...) {
		k, _, _ := strings.Cut(kv, "=")
		drop[k] = true
	}
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			env = append(env, kv)
		}
	}
	env = append(env, buildEnv...)
	return append(env, extra...)
}

// logLine is one line of GoReleaser output and when it arrived.
type logLine struct {
	at   time.Duration
	text string
}

var (
	ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	// A pipe's own line: two spaces, a bullet, the title, then maybe fields
	// after a run of spaces ("  • checking      path=.goreleaser.yaml").
	pipeLine = regexp.MustCompile(`^  • (\S.*?)(?:\s{2,}\S.*)?$`)
)

// notPipes are top-level lines that open no pipe.
var notPipes = []string{"starting release", "release succeeded after", "thanks for using goreleaser", "skipping "}

// pipesFromLog turns GoReleaser's top-level log lines into pipe durations:
// a pipe lasts from its line to the next top-level line (or end).
func pipesFromLog(lines []logLine, end time.Duration) []PipeTime {
	type mark struct {
		name string
		at   time.Duration
	}
	var marks []mark
	for _, l := range lines {
		m := pipeLine.FindStringSubmatch(ansi.ReplaceAllString(l.text, ""))
		if m == nil {
			continue
		}
		marks = append(marks, mark{strings.TrimSpace(m[1]), l.at})
	}
	var pipes []PipeTime
	for i, m := range marks {
		stop := end
		if i+1 < len(marks) {
			stop = marks[i+1].at
		}
		lower := strings.ToLower(m.name)
		skip := false
		for _, p := range notPipes {
			if strings.HasPrefix(lower, p) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		pipes = append(pipes, PipeTime{Name: m.name, Seconds: (stop - m.at).Seconds()})
	}
	return pipes
}

// runRelease runs one snapshot release in src and times it and its pipes.
// The full output goes to logPath.
func runRelease(ctx context.Context, goreleaser, src, logPath string, extraEnv ...string) Build {
	log, err := os.Create(logPath)
	if err != nil {
		return Build{Error: err.Error()}
	}
	defer log.Close()

	cmd := exec.CommandContext(ctx, goreleaser, "release", "--snapshot", "--clean")
	cmd.Dir = src
	cmd.Env = filteredEnv(extraEnv...)
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	// Cancelling kills goreleaser, but a go or syft it started can keep the
	// output pipe open; stop waiting for it after a while.
	cmd.WaitDelay = 10 * time.Second

	var (
		lines []logLine
		wg    sync.WaitGroup
	)
	start := time.Now()
	wg.Add(1)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			lines = append(lines, logLine{time.Since(start), sc.Text()})
			fmt.Fprintln(log, sc.Text())
		}
		_, _ = io.Copy(io.Discard, pr)
	}()
	runErr := cmd.Run()
	end := time.Since(start)
	pw.Close()
	wg.Wait()

	b := Build{Seconds: end.Seconds(), Pipes: pipesFromLog(lines, end), OK: runErr == nil}
	if runErr != nil {
		b.Error = fmt.Sprintf("%v (log: %s)", runErr, filepath.Base(logPath))
		if tail := lastLines(lines, 5); tail != "" {
			b.Error += "\n" + tail
		}
	}
	return b
}

func lastLines(lines []logLine, n int) string {
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString(ansi.ReplaceAllString(l.text, ""))
		sb.WriteByte('\n')
	}
	return strings.TrimRight(sb.String(), "\n")
}

// trackedTypes are the artifact types the report compares.
var trackedTypes = map[string]bool{
	"Binary": true, "Archive": true, "SBOM": true, "Checksum": true,
	"Homebrew Cask": true, "Metadata": true,
}

type rawArtifact struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Type   string `json:"type"`
	Target string `json:"target"`
	Extra  struct {
		ID string `json:"ID"`
	} `json:"extra"`
}

// readArtifacts reads src/dist/artifacts.json and hashes each tracked file.
func readArtifacts(src string) ([]Artifact, error) {
	data, err := os.ReadFile(filepath.Join(src, "dist", "artifacts.json"))
	if err != nil {
		return nil, err
	}
	var raw []rawArtifact
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("dist/artifacts.json: %w", err)
	}
	var out []Artifact
	seen := map[string]bool{}
	for _, r := range raw {
		if !trackedTypes[r.Type] {
			continue
		}
		path := r.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(src, path)
		}
		size, sum, err := hashFile(path)
		if err != nil {
			return nil, err
		}
		a := Artifact{Name: r.Name, Type: r.Type, Target: r.Target, ID: r.Extra.ID, Size: size, SHA256: sum}
		a.Key = artifactKey(a)
		if seen[a.Key] {
			continue
		}
		seen[a.Key] = true
		out = append(out, a)
	}
	return out, nil
}

// artifactKey names an artifact the same way on both sides: binaries by build
// id and target (every target has a "shelltime"), everything else by name.
func artifactKey(a Artifact) string {
	if a.Type == "Binary" {
		return a.ID + "/" + a.Target + "/" + a.Name
	}
	return a.Name
}

func hashFile(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// checkConfig runs `goreleaser check` in src.
func checkConfig(ctx context.Context, goreleaser, src string) CheckResult {
	cmd := exec.CommandContext(ctx, goreleaser, "check")
	cmd.Dir = src
	cmd.Env = filteredEnv()
	out, err := cmd.CombinedOutput()
	text := ansi.ReplaceAllString(string(out), "")
	r := CheckResult{OK: err == nil, Output: strings.TrimSpace(text)}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(strings.ToLower(line), "deprecated") {
			r.Deprecated = append(r.Deprecated, strings.TrimSpace(line))
		}
	}
	if err != nil {
		r.ExitMessage = err.Error()
	}
	return r
}

// goreleaserVersion returns e.g. "v2.20.6", or "" when it cannot tell.
func goreleaserVersion(ctx context.Context, goreleaser string) string {
	out, err := exec.CommandContext(ctx, goreleaser, "--version").CombinedOutput()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "GitVersion:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// goVersion asks the go command in src, which follows go.mod's toolchain line.
func goVersion(ctx context.Context, src string) string {
	cmd := exec.CommandContext(ctx, "go", "env", "GOVERSION")
	cmd.Dir = src
	out, err := cmd.Output()
	if err != nil {
		return runtime.Version()
	}
	return strings.TrimSpace(string(out))
}

func cpuModel() string {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// startupTarget is the artifacts.json target prefix of binaries this machine runs.
func startupTarget() string { return runtime.GOOS + "_" + runtime.GOARCH }

// startupBinaries finds the host's build of each binary the scenarios run.
func startupBinaries(src string, arts []Artifact) map[string]string {
	data, err := os.ReadFile(filepath.Join(src, "dist", "artifacts.json"))
	if err != nil {
		return nil
	}
	var raw []rawArtifact
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	out := map[string]string{}
	for _, r := range raw {
		if r.Type != "Binary" || !strings.HasPrefix(r.Target, startupTarget()) {
			continue
		}
		path := r.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(src, path)
		}
		if _, ok := out[r.Name]; !ok {
			out[r.Name] = path
		}
	}
	return out
}

// scenarios are the commands timed on both sides' binaries.
var scenarios = []struct {
	name   string
	binary string
	args   []string
}{
	{"shelltime --version", "shelltime", []string{"--version"}},
	{"shelltime-daemon --version", "shelltime-daemon", []string{"--version"}},
}

// timeStartup execs each scenario runs times per side, in alternating blocks
// so drift hits both alike, after a few unmeasured warm-up runs. An exec that
// fails stops its scenario: the scenario keeps the execs before it and says
// why in Error. Only a setup failure is returned as an error.
func timeStartup(ctx context.Context, base, head map[string]string, runs int) ([]StartupScenario, error) {
	home, err := os.MkdirTemp("", "release-check-home-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(home)
	env := append(filteredEnv(), "HOME="+home)

	const block = 10
	var out []StartupScenario
	for _, sc := range scenarios {
		a, b := base[sc.binary], head[sc.binary]
		if a == "" || b == "" {
			continue
		}
		s := StartupScenario{Name: sc.name}
	warmup:
		for _, bin := range []string{a, b} {
			for range 3 {
				if _, err := execOnce(ctx, bin, sc.args, env); err != nil {
					s.Error = "warm-up: " + err.Error()
					break warmup
				}
			}
		}
	measure:
		for done, i := 0, 0; s.Error == "" && done < runs; i++ {
			n := min(block, runs-done)
			order := []bool{false, true} // false = base
			if i%2 == 1 {
				order = []bool{true, false}
			}
			for _, isHead := range order {
				bin := a
				if isHead {
					bin = b
				}
				for range n {
					d, err := execOnce(ctx, bin, sc.args, env)
					if err != nil {
						s.Error = err.Error()
						break measure
					}
					if isHead {
						s.Head = append(s.Head, d.Seconds())
					} else {
						s.Base = append(s.Base, d.Seconds())
					}
				}
			}
			done += n
		}
		out = append(out, s)
	}
	return out, nil
}

func execOnce(ctx context.Context, bin string, args, env []string) (time.Duration, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	start := time.Now()
	err := cmd.Run()
	d := time.Since(start)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return d, fmt.Errorf("%s exited with %d", filepath.Base(bin), exit.ExitCode())
	}
	return d, err
}

// gitDiff runs `git diff --no-index` on two files, naming them labelA and
// labelB instead of their paths; a missing file reads as empty.
func gitDiff(ctx context.Context, a, b, labelA, labelB string) string {
	for _, p := range []*string{&a, &b} {
		if _, err := os.Stat(*p); err != nil {
			*p = os.DevNull
		}
	}
	cmd := exec.CommandContext(ctx, "git", "diff", "--no-index", "--no-color", a, b)
	out, _ := cmd.Output() // exits 1 when the files differ
	text := string(out)
	// git prints an absolute path /x/y as a/x/y and b/x/y.
	if a != os.DevNull {
		text = strings.ReplaceAll(text, "a"+a, labelA)
	}
	if b != os.DevNull {
		text = strings.ReplaceAll(text, "b"+b, labelB)
	}
	return text
}
