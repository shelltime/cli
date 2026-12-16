// Command releasereport measures what a change does to the release: it runs
// GoReleaser snapshot releases of a base and a head checkout on the same
// machine and writes a self-contained HTML report (and a markdown summary)
// of the build times, release assets, binary sizes, reproducibility, startup
// time of the built binaries and the release features each side configures.
//
//	releasereport -base-src A -base-twin A2 -head-src B -head-twin B2 -out DIR
//	releasereport -render DIR/results.json -out DIR
//
// The twins are second checkouts of the same commits at other paths: each is
// built once more, later, and an artifact whose hash matches is reproducible.
// -render redraws the report from a saved results.json without building.
//
// It exits 1 when head's configuration fails `goreleaser check` or its
// snapshot release fails, after writing the report: a broken release config
// is what this check is for. Base failures are only reported.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "releasereport:", err)
		os.Exit(1)
	}
}

type options struct {
	baseSrc, baseTwin, headSrc, headTwin string
	goreleaser                           string
	rounds, coldRounds, startupRuns      int
	baseLabel, headLabel                 string
	baseRef, headRef                     string
	configDiff, notes                    string
	out, htmlName, render                string
	github                               bool
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("releasereport", flag.ContinueOnError)
	var o options
	fs.StringVar(&o.baseSrc, "base-src", "", "checkout of the base commit")
	fs.StringVar(&o.baseTwin, "base-twin", "", "a second checkout of the base commit, at another path")
	fs.StringVar(&o.headSrc, "head-src", "", "checkout of the head commit")
	fs.StringVar(&o.headTwin, "head-twin", "", "a second checkout of the head commit, at another path")
	fs.StringVar(&o.goreleaser, "goreleaser", "goreleaser", "GoReleaser binary")
	fs.IntVar(&o.rounds, "rounds", 3, "warm snapshot releases per side")
	fs.IntVar(&o.coldRounds, "cold-rounds", 1, "snapshot releases per side with an empty Go build cache")
	fs.IntVar(&o.startupRuns, "startup-runs", 200, "execs per side of each startup scenario")
	fs.StringVar(&o.baseLabel, "base-label", "base", "how the report names the base")
	fs.StringVar(&o.headLabel, "head-label", "head", "how the report names the head")
	fs.StringVar(&o.baseRef, "base-ref", "", "base commit, for display")
	fs.StringVar(&o.headRef, "head-ref", "", "head commit, for display")
	fs.StringVar(&o.configDiff, "config-diff", "", "file with the release configuration's diff")
	fs.StringVar(&o.notes, "notes", "", "HTML fragment describing the change, shown at the top")
	fs.StringVar(&o.out, "out", "", "output directory (required)")
	fs.StringVar(&o.htmlName, "html", "report.html", "file name of the HTML report in -out")
	fs.StringVar(&o.render, "render", "", "redraw the report from this results.json instead of measuring")
	fs.BoolVar(&o.github, "github", false, "emit GitHub Actions annotations")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if o.out == "" {
		return errors.New("-out is required")
	}
	if err := os.MkdirAll(filepath.Join(o.out, "logs"), 0o755); err != nil {
		return err
	}

	var r *Results
	if o.render != "" {
		var err error
		if r, err = readResults(o.render); err != nil {
			return err
		}
		// A redraw can put the change's description on top, as CI does.
		if o.notes != "" {
			data, err := os.ReadFile(o.notes)
			if err != nil {
				return err
			}
			r.NotesHTML = string(data)
		}
	} else {
		for _, f := range []string{o.baseSrc, o.baseTwin, o.headSrc, o.headTwin} {
			if f == "" {
				return errors.New("-base-src, -base-twin, -head-src and -head-twin are required")
			}
		}
		r = measure(ctx, o, stdout)
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := writeJSON(filepath.Join(o.out, "results.json"), r); err != nil {
			return err
		}
	}

	view := newView(r, o.htmlName)
	if err := writeHTML(filepath.Join(o.out, o.htmlName), view); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(o.out, "report.md"), []byte(view.markdown()), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "report: %s\n", filepath.Join(o.out, o.htmlName))

	if failure := view.headFailure(); failure != "" {
		if o.github {
			fmt.Fprintf(stdout, "::error title=Release check::%s\n", oneLine(failure))
		}
		return errors.New(failure)
	}
	return nil
}

func measure(ctx context.Context, o options, log io.Writer) *Results {
	r := &Results{
		Generated:   time.Now().UTC(),
		Base:        Side{Label: o.baseLabel, Ref: o.baseRef},
		Head:        Side{Label: o.headLabel, Ref: o.headRef},
		GoReleaser:  goreleaserVersion(ctx, o.goreleaser),
		Go:          goVersion(ctx, o.headSrc),
		Host:        Host{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(), CPU: cpuModel()},
		Rounds:      o.rounds,
		ColdRounds:  o.coldRounds,
		StartupRuns: o.startupRuns,
	}
	if o.configDiff != "" {
		if data, err := os.ReadFile(o.configDiff); err == nil {
			r.ConfigDiff = string(data)
		}
	}
	if o.notes != "" {
		if data, err := os.ReadFile(o.notes); err == nil {
			r.NotesHTML = string(data)
		}
	}

	type sideRun struct {
		side      *Side
		name      string
		src, twin string
	}
	sides := []sideRun{{&r.Base, "base", o.baseSrc, o.baseTwin}, {&r.Head, "head", o.headSrc, o.headTwin}}
	logPath := func(name string, parts ...any) string {
		return filepath.Join(o.out, "logs", fmt.Sprintf(name, parts...))
	}

	var baseCfg, headCfg releaseConfig
	for i, s := range sides {
		fmt.Fprintf(log, "%s: goreleaser check\n", s.name)
		s.side.Check = checkConfig(ctx, o.goreleaser, s.src)
		cfg, err := loadReleaseConfig(s.src)
		if err != nil {
			fmt.Fprintf(log, "%s: %v\n", s.name, err)
		}
		if i == 0 {
			baseCfg = cfg
		} else {
			headCfg = cfg
		}
		// The warm-up downloads modules and fills the build cache; it is
		// not timed. A side that cannot build is out of the comparison.
		fmt.Fprintf(log, "%s: warm-up build\n", s.name)
		if b := runRelease(ctx, o.goreleaser, s.src, logPath("%s-warmup.log", s.name)); !b.OK {
			s.side.Error = "the snapshot release failed: " + b.Error
			fmt.Fprintf(log, "%s: %s\n", s.name, s.side.Error)
		}
	}
	r.Features = detectFeatures(baseCfg, headCfg)

	// ABBA order, so neither side always builds first.
	order := func(round int) []sideRun {
		if round%2 == 1 {
			return sides
		}
		return []sideRun{sides[1], sides[0]}
	}
	for round := 1; round <= o.coldRounds; round++ {
		for _, s := range order(round) {
			if s.side.Error != "" || ctx.Err() != nil {
				continue
			}
			cache, err := os.MkdirTemp("", "release-check-gocache-")
			if err != nil {
				s.side.Error = err.Error()
				continue
			}
			fmt.Fprintf(log, "cold round %d/%d: %s\n", round, o.coldRounds, s.name)
			b := runRelease(ctx, o.goreleaser, s.src, logPath("%s-cold-%d.log", s.name, round), "GOCACHE="+cache)
			os.RemoveAll(cache)
			b.Round, b.Cold = round, true
			s.side.Builds = append(s.side.Builds, b)
		}
	}
	for round := 1; round <= o.rounds; round++ {
		for _, s := range order(round) {
			if s.side.Error != "" || ctx.Err() != nil {
				continue
			}
			fmt.Fprintf(log, "warm round %d/%d: %s\n", round, o.rounds, s.name)
			b := runRelease(ctx, o.goreleaser, s.src, logPath("%s-warm-%d.log", s.name, round))
			b.Round = round
			s.side.Builds = append(s.side.Builds, b)
		}
	}

	// What the last warm build left in dist/ is each side's release.
	bins := map[string]map[string]string{}
	for _, s := range sides {
		if s.side.Error != "" {
			continue
		}
		arts, err := readArtifacts(s.src)
		if err != nil {
			// The release built: this loses the assets, not the build times,
			// and is reported without failing the check.
			s.side.ArtifactsError = err.Error()
			continue
		}
		s.side.Artifacts = arts
		bins[s.name] = startupBinaries(s.src, arts)
	}
	if bins["base"] != nil && bins["head"] != nil && o.startupRuns > 0 {
		fmt.Fprintf(log, "startup: %d execs per side and scenario\n", o.startupRuns)
		startup, err := timeStartup(ctx, bins["base"], bins["head"], o.startupRuns)
		if err != nil {
			fmt.Fprintf(log, "startup: %v\n", err)
		}
		for _, s := range startup {
			if s.Error != "" {
				fmt.Fprintf(log, "startup: %s: %s\n", s.Name, s.Error)
			}
		}
		r.Startup = startup
	}
	r.CaskDiff = gitDiff(ctx, caskPath(o.baseSrc), caskPath(o.headSrc), "base/shelltime.rb", "head/shelltime.rb")

	// The twins build last, from another directory, minutes after the
	// timed builds: anything that records a path or a clock shows up.
	for _, s := range sides {
		if s.side.Error != "" || s.side.ArtifactsError != "" || ctx.Err() != nil {
			continue
		}
		fmt.Fprintf(log, "%s: second build from %s\n", s.name, s.twin)
		b := runRelease(ctx, o.goreleaser, s.twin, logPath("%s-twin.log", s.name))
		if !b.OK {
			fmt.Fprintf(log, "%s: twin build failed: %s\n", s.name, b.Error)
			continue
		}
		arts, err := readArtifacts(s.twin)
		if err != nil {
			continue
		}
		s.side.Twin = map[string]string{}
		for _, a := range arts {
			s.side.Twin[a.Key] = a.SHA256
		}
	}
	return r
}

func caskPath(src string) string {
	matches, _ := filepath.Glob(filepath.Join(src, "dist", "homebrew", "Casks", "*.rb"))
	if len(matches) == 0 {
		return filepath.Join(src, "dist", "homebrew", "Casks", "missing.rb")
	}
	return matches[0]
}
