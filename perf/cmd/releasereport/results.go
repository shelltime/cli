package main

import (
	"encoding/json"
	"os"
	"sort"
	"time"
)

// Results is everything one release check measured. It is written to
// results.json next to the report, and -render reads it back, so the report
// can be redrawn without building again.
type Results struct {
	Generated  time.Time `json:"generated"`
	Base, Head Side
	// GoReleaser and Go are the versions that built both sides.
	GoReleaser string `json:"goreleaser"`
	Go         string `json:"go"`
	Host       Host   `json:"host"`

	Rounds      int `json:"rounds"`       // warm builds per side
	ColdRounds  int `json:"cold_rounds"`  // builds per side with an empty build cache
	StartupRuns int `json:"startup_runs"` // execs per side and scenario

	Startup  []StartupScenario `json:"startup"`
	Features []FeatureRow      `json:"features"`
	// ConfigDiff is `git diff base head` of the release configuration.
	ConfigDiff string `json:"config_diff"`
	// CaskDiff compares the Homebrew casks the two sides generated.
	CaskDiff string `json:"cask_diff"`
	// NotesHTML is the change's own description, already rendered to HTML
	// (the PR body through GitHub's markdown API in CI). It is shown as is.
	NotesHTML string `json:"notes_html,omitempty"`
}

// Host describes the machine that ran the check.
type Host struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
	CPUs int    `json:"cpus"`
	CPU  string `json:"cpu,omitempty"`
}

// Side is one of the two commits under comparison.
type Side struct {
	Label string `json:"label"` // how the report names it, e.g. "main @ abc1234"
	Ref   string `json:"ref"`   // short commit
	// Builds are the timed snapshot releases, warm and cold, in run order.
	Builds []Build `json:"builds"`
	// Artifacts are the files the last warm build produced.
	Artifacts []Artifact `json:"artifacts"`
	// Twin are the hashes of a second build of the same commit, from another
	// directory and at another time; equal hashes mean the build reproduces.
	Twin map[string]string `json:"twin"`
	// Check is `goreleaser check`'s verdict on the side's configuration.
	Check CheckResult `json:"check"`
	// Error says why the side has no measurements, if it has none.
	Error string `json:"error,omitempty"`
	// ArtifactsError says why dist/artifacts.json of a release that built
	// could not be read: the side has build times but no assets.
	ArtifactsError string `json:"artifacts_error,omitempty"`
}

// CheckResult is the outcome of `goreleaser check`.
type CheckResult struct {
	OK          bool     `json:"ok"`
	Deprecated  []string `json:"deprecated,omitempty"`
	Output      string   `json:"output,omitempty"`
	ExitMessage string   `json:"exit_message,omitempty"`
}

// Build is one `goreleaser release --snapshot --clean` run.
type Build struct {
	Round   int        `json:"round"`
	Cold    bool       `json:"cold"`
	Seconds float64    `json:"seconds"`
	Pipes   []PipeTime `json:"pipes"`
	OK      bool       `json:"ok"`
	Error   string     `json:"error,omitempty"`
}

// PipeTime is how long one GoReleaser pipe (a top-level log line such as
// "building binaries") took within a build.
type PipeTime struct {
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
}

// Artifact is one entry of dist/artifacts.json, with its size and hash.
type Artifact struct {
	Key    string `json:"key"`  // matches the same artifact across sides
	Name   string `json:"name"` // file name
	Type   string `json:"type"` // Binary, Archive, SBOM, Checksum, ...
	Target string `json:"target,omitempty"`
	ID     string `json:"id,omitempty"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// StartupScenario times one command of the built binaries on both sides.
type StartupScenario struct {
	Name string    `json:"name"` // e.g. "shelltime --version"
	Base []float64 `json:"base"` // seconds per exec
	Head []float64 `json:"head"`
	// Error is why the scenario stopped early; the execs before it are kept.
	Error string `json:"error,omitempty"`
}

// FeatureRow is one release feature and what each side's configuration says
// about it.
type FeatureRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Since string `json:"since,omitempty"` // GoReleaser version that added it
	Docs  string `json:"docs,omitempty"`
	What  string `json:"what"`
	Base  string `json:"base"` // "" means off
	Head  string `json:"head"`
}

// Changed reports whether the two sides differ on the feature.
func (f FeatureRow) Changed() bool { return f.Base != f.Head }

// warm returns the successful warm builds.
func (s Side) warm() []Build {
	var out []Build
	for _, b := range s.Builds {
		if b.OK && !b.Cold {
			out = append(out, b)
		}
	}
	return out
}

// cold returns the successful cold builds.
func (s Side) cold() []Build {
	var out []Build
	for _, b := range s.Builds {
		if b.OK && b.Cold {
			out = append(out, b)
		}
	}
	return out
}

func seconds(builds []Build) []float64 {
	out := make([]float64, len(builds))
	for i, b := range builds {
		out[i] = b.Seconds
	}
	return out
}

// pipeSeconds collects, per pipe, its time in each of the builds, and the
// pipes in the order they ran.
func pipeSeconds(builds []Build) (order []string, byName map[string][]float64) {
	byName = map[string][]float64{}
	for _, b := range builds {
		for _, p := range b.Pipes {
			if _, ok := byName[p.Name]; !ok {
				order = append(order, p.Name)
			}
			byName[p.Name] = append(byName[p.Name], p.Seconds)
		}
	}
	return order, byName
}

func (s Side) artifact(key string) (Artifact, bool) {
	for _, a := range s.Artifacts {
		if a.Key == key {
			return a, true
		}
	}
	return Artifact{}, false
}

// artifactKeys lists the keys of both sides' artifacts of the given types,
// sorted by type, then name.
func artifactKeys(base, head Side, types ...string) []string {
	want := map[string]bool{}
	for _, t := range types {
		want[t] = true
	}
	seen := map[string]Artifact{}
	for _, side := range []Side{base, head} {
		for _, a := range side.Artifacts {
			if want[a.Type] {
				if _, ok := seen[a.Key]; !ok {
					seen[a.Key] = a
				}
			}
		}
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	rank := map[string]int{}
	for i, t := range types {
		rank[t] = i
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := seen[keys[i]], seen[keys[j]]
		if rank[a.Type] != rank[b.Type] {
			return rank[a.Type] < rank[b.Type]
		}
		return a.Key < b.Key
	})
	return keys
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func readResults(path string) (*Results, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Results
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}
