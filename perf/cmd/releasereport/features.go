package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// releaseConfig is what the feature detectors read from one checkout.
type releaseConfig struct {
	cfg      map[string]any // .goreleaser.yaml, merge keys resolved
	workflow string         // .github/workflows/release.yaml
}

func loadReleaseConfig(src string) (releaseConfig, error) {
	var rc releaseConfig
	data, err := os.ReadFile(filepath.Join(src, ".goreleaser.yaml"))
	if err != nil {
		return rc, err
	}
	if err := yaml.Unmarshal(data, &rc.cfg); err != nil {
		return rc, fmt.Errorf(".goreleaser.yaml: %w", err)
	}
	wf, err := os.ReadFile(filepath.Join(src, ".github", "workflows", "release.yaml"))
	if err == nil {
		rc.workflow = string(wf)
	}
	return rc, nil
}

// feature describes one release capability and how to read it from a
// configuration. detect returns what the configuration does, or "" for off.
type feature struct {
	id, title, since, docs, what string
	detect                       func(releaseConfig) string
}

const docsBase = "https://goreleaser.com/customization/"

var features = []feature{
	{
		id: "action", title: "GoReleaser version", since: "",
		docs: docsBase + "ci/actions/",
		what: "Which GoReleaser the release workflow installs. Pinning a floor makes the features below " +
			"(preflight v2.18, cask install_steps v2.19, the v2.20 fix that keeps inline SSH keys out of " +
			"dist/artifacts.json) a requirement instead of luck, and v2.18+ writes a release summary to the " +
			"job's summary page. goreleaser-action v7 runs on Node 24.",
		detect: func(rc releaseConfig) string {
			m := regexp.MustCompile(`goreleaser/goreleaser-action@(\S+)`).FindStringSubmatch(rc.workflow)
			if m == nil {
				return ""
			}
			v := regexp.MustCompile(`(?s)goreleaser-action@\S+.*?version:\s*["']?([^"'\n]+)`).FindStringSubmatch(rc.workflow)
			if v == nil {
				return "action " + m[1]
			}
			return fmt.Sprintf("action %s · GoReleaser %s", m[1], strings.TrimSpace(v[1]))
		},
	},
	{
		id: "preflight", title: "Release preflight", since: "v2.18",
		docs: docsBase + "publish/scm/",
		what: "Before building anything, checks that GITHUB_TOKEN can reach the repository and that the " +
			"tag's release is not immutable (an immutable release takes no new assets). v2.18+ always runs it; " +
			"with fail_on_error a bad token or release fails in seconds, not after the builds and Apple " +
			"notarization, and without it the failure is only a warning.",
		detect: func(rc releaseConfig) string {
			switch dig(rc.cfg, "release", "preflight", "fail_on_error") {
			case true, "true":
				return "abort on failure"
			default:
				return "warn only"
			}
		},
	},
	{
		id: "reproducible-builds", title: "Reproducible binaries", since: "",
		docs: docsBase + "builds/builders/go/#reproducible-builds",
		what: "-trimpath keeps the checkout path out of the binary, mod_timestamp sets its mtime to the " +
			"commit's, and main.date comes from the commit instead of the clock. The same commit then gives " +
			"byte-identical binaries on any machine, which anyone can check against the release.",
		detect: func(rc releaseConfig) string {
			builds := list(rc.cfg["builds"])
			if len(builds) == 0 {
				return ""
			}
			trim, mtime, date := true, true, true
			for _, b := range builds {
				bm, _ := b.(map[string]any)
				if !containsString(list(bm["flags"]), "-trimpath") {
					trim = false
				}
				if s, _ := bm["mod_timestamp"].(string); s == "" {
					mtime = false
				}
				for _, l := range list(bm["ldflags"]) {
					if s, _ := l.(string); strings.Contains(s, ".Date") {
						date = false
					}
				}
			}
			var parts []string
			if trim {
				parts = append(parts, "-trimpath")
			}
			if mtime {
				parts = append(parts, "commit mtime")
			}
			if date {
				parts = append(parts, "commit date")
			}
			return strings.Join(parts, " · ")
		},
	},
	{
		id: "reproducible-archives", title: "Reproducible archives", since: "",
		docs: docsBase + "package/archives/",
		what: "Every archive entry gets a fixed owner (root) and the commit's time, so a tar.gz or zip no " +
			"longer records who built it or when, and archives reproduce like the binaries in them.",
		detect: func(rc releaseConfig) string {
			archives := list(rc.cfg["archives"])
			if len(archives) == 0 {
				return ""
			}
			// Any archive without a fixed time for its binaries is not
			// reproducible at all; check every one before the extra files.
			for _, a := range archives {
				if dig(a, "builds_info", "mtime") == nil {
					return ""
				}
			}
			for _, a := range archives {
				for _, f := range list(dig(a, "files")) {
					if dig(f, "info", "mtime") == nil {
						return "binaries only"
					}
				}
			}
			return "owner root · commit time"
		},
	},
	{
		id: "main-package", title: "Module and VCS info in binaries", since: "",
		docs: docsBase + "builds/builders/go/",
		what: "Building ./cmd/cli instead of ./cmd/cli/main.go makes Go embed the module path, version and " +
			"commit (`go version -m shelltime` prints them), which the SBOMs read to name the main module.",
		detect: func(rc releaseConfig) string {
			builds := list(rc.cfg["builds"])
			if len(builds) == 0 {
				return ""
			}
			for _, b := range builds {
				if m, _ := dig(b, "main").(string); strings.HasSuffix(m, ".go") {
					return "built from a file"
				}
			}
			return "built from the package"
		},
	},
	{
		id: "sbom", title: "SBOMs", since: "",
		docs: docsBase + "sbom/",
		what: "A Software Bill of Materials per archive (SPDX JSON, made by Syft) is uploaded next to it, " +
			"listing every Go module compiled into the binaries.",
		detect: func(rc releaseConfig) string {
			sboms := list(rc.cfg["sboms"])
			if len(sboms) == 0 {
				return ""
			}
			var parts []string
			for _, s := range sboms {
				what, _ := dig(s, "artifacts").(string)
				if what == "" {
					what = "archive"
				}
				parts = append(parts, "syft · per "+what)
			}
			return strings.Join(parts, ", ")
		},
	},
	{
		id: "attest", title: "Build provenance attestations", since: "",
		docs: docsBase + "publish/attestations/",
		what: "actions/attest signs SLSA build provenance for every file in checksums.txt with the " +
			"workflow's OIDC identity. `gh attestation verify <file> --repo shelltime/cli` proves a download " +
			"was built by this repository's release workflow from the tagged commit.",
		detect: func(rc releaseConfig) string {
			m := regexp.MustCompile(`actions/attest(?:-build-provenance)?@(\S+)`).FindStringSubmatch(rc.workflow)
			if m == nil {
				return ""
			}
			return "actions/attest " + m[1] + " · checksums.txt"
		},
	},
	{
		id: "committed-tree", title: "Builds the tree as committed", since: "",
		what: "The release job runs mockery for its tests, which writes mocks into model/ (gitignored). " +
			"Left there, they are compiled into the binaries, which then link testify and differ from any " +
			"clean rebuild of the tag; `git clean -fdX` before GoReleaser removes them.",
		detect: func(rc releaseConfig) string {
			switch {
			case regexp.MustCompile(`git clean\s+-\w*X`).MatchString(rc.workflow):
				return "ignored files removed"
			case strings.Contains(rc.workflow, "mockery"):
				return "mockery's mocks compiled in"
			default:
				return ""
			}
		},
	},
	{
		id: "notarize-timeout", title: "Notarization timeout", since: "v2.18",
		docs: docsBase + "sign/notarize/",
		what: "How long GoReleaser waits for Apple to notarize the macOS binaries. The default is 10m; " +
			"20m is the most it allows, the lifetime of the App Store Connect token it signs.",
		detect: func(rc releaseConfig) string {
			for _, n := range list(dig(rc.cfg, "notarize", "macos")) {
				if t, _ := dig(n, "notarize", "timeout").(string); t != "" {
					return t
				}
				return "10m (default)"
			}
			return ""
		},
	},
	{
		id: "changelog", title: "Release notes", since: "v2.14",
		docs: docsBase + "publish/changelog/",
		what: "use: github reads commits through GitHub's compare API, so each line names its author's " +
			"@login (and co-authors', v2.14). Groups sort the commits into the sections release-please uses, " +
			"and the release-please version bump is left out.",
		detect: func(rc releaseConfig) string {
			cl, _ := rc.cfg["changelog"].(map[string]any)
			if cl == nil {
				return ""
			}
			use, _ := cl["use"].(string)
			if use == "" {
				use = "git"
			}
			parts := []string{use}
			if n := len(list(cl["groups"])); n > 0 {
				parts = append(parts, fmt.Sprintf("%d groups", n))
			}
			if f, _ := cl["format"].(string); strings.Contains(f, "Logins") {
				parts = append(parts, "@logins")
			}
			return strings.Join(parts, " · ")
		},
	},
	{
		id: "cask-zap", title: "Homebrew cask zap", since: "v2.20",
		docs: docsBase + "publish/homebrew_casks/",
		what: "What `brew uninstall --zap shelltime` removes. Without a zap stanza GoReleaser v2.20 writes " +
			"`zap :not_required`, which tells Homebrew there is nothing to clean up (and needs Homebrew " +
			"7.0.11+); ShellTime leaves a launchd agent and ~/.shelltime behind.",
		detect: func(rc releaseConfig) string {
			for _, c := range list(rc.cfg["homebrew_casks"]) {
				zap, _ := dig(c, "zap").(map[string]any)
				if len(zap) == 0 {
					return "zap :not_required"
				}
				var parts []string
				for _, k := range []string{"launchctl", "quit", "login_item", "trash", "delete"} {
					if n := len(list(zap[k])); n > 0 {
						parts = append(parts, fmt.Sprintf("%s ×%d", k, n))
					}
				}
				return strings.Join(parts, " · ")
			}
			return ""
		},
	},
	{
		id: "cask-hooks", title: "Homebrew cask postflight", since: "v2.19",
		docs: docsBase + "publish/homebrew_casks/",
		what: "install_steps renders Homebrew's declarative postflight_steps (the raw-Ruby postflight is " +
			"deprecated), used here to restart the daemon after brew installs or upgrades the cask.",
		detect: func(rc releaseConfig) string {
			for _, c := range list(rc.cfg["homebrew_casks"]) {
				if s, _ := dig(c, "hooks", "post", "install_steps").(string); s != "" {
					return "install_steps"
				}
				if s, _ := dig(c, "hooks", "post", "install").(string); s != "" {
					return "raw Ruby (deprecated)"
				}
			}
			return ""
		},
	},
	{
		id: "report-sizes", title: "Size report", since: "",
		docs: docsBase + "reportsizes/",
		what: "Logs every binary's and archive's size and records it in dist/artifacts.json.",
		detect: func(rc releaseConfig) string {
			if rc.cfg["report_sizes"] == true {
				return "on"
			}
			return ""
		},
	},
	{
		id: "checksum", title: "Checksums", since: "",
		docs: docsBase + "package/checksum/",
		what: "The checksum file users and the install script verify downloads with.",
		detect: func(rc releaseConfig) string {
			c, _ := rc.cfg["checksum"].(map[string]any)
			algo, _ := c["algorithm"].(string)
			if algo == "" {
				algo = "sha256"
			}
			name, _ := c["name_template"].(string)
			if name == "" {
				name = "default name"
			}
			return algo + " · " + name
		},
	},
}

// detectFeatures compares the two checkouts' release configuration. Rows the
// two sides agree on come last.
func detectFeatures(base, head releaseConfig) []FeatureRow {
	var changed, same []FeatureRow
	for _, f := range features {
		row := FeatureRow{
			ID: f.id, Title: f.title, Since: f.since, Docs: f.docs, What: f.what,
			Base: f.detect(base), Head: f.detect(head),
		}
		if row.Changed() {
			changed = append(changed, row)
		} else {
			same = append(same, row)
		}
	}
	return append(changed, same...)
}

// dig walks nested maps by key.
func dig(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func containsString(l []any, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}
