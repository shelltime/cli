package daemon

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Runs commands through the bash hook the way bash-preexec does at a prompt, with the hook's
// socket pointed at the test's listener ($2). A background job started before must keep its
// $!. The last command runs after the socket is gone.
const bashHookScript = `source "$1" || exit 1
_SHELLTIME_SOCKET=$2
SESSION_ID=20261215010203
sleep 0 &
job=$!
preexec_invoke_cmd 'sleep 0.05'
sleep 0.05
(exit 3); precmd_invoke_cmd
preexec_invoke_cmd 'echo "a b"'
precmd_invoke_cmd
precmd_invoke_cmd
[ "$!" = "$job" ] || echo "the hook changed \$!: $job became $!"
rm -f -- "$2"
preexec_invoke_cmd 'pwd'
precmd_invoke_cmd
`

// The same through the fish hook's event handlers. fish sets $CMD_DURATION itself before
// fish_postexec; a script has to.
const fishHookScript = `source $argv[1]; or exit 1
set -g __shelltime_socket $argv[2]
set -g SESSION_ID 20261215010203
fish_preexec 'sleep 0.05'
set -g CMD_DURATION 52
false; fish_postexec 'sleep 0.05'
fish_preexec 'echo "a b"'
set -g CMD_DURATION 0
true; fish_postexec 'echo "a b"'
rm -f -- $argv[2]
fish_preexec 'pwd'
true; fish_postexec 'pwd'
`

// Records each call in $SHELLTIME_LOG instead of tracking anything, one line per call with
// its arguments separated by tabs.
const hookShelltimeStub = `#!/bin/sh
out=""
for a in "$@"; do out="$out$a	"; done
printf '%s\n' "$out" >> "$SHELLTIME_LOG"
`

// While a daemon socket is there, the bash and fish hooks send nothing before a command and
// one `track -p=both` in the background after it, with the times the shell took. Without a
// socket they run track in the foreground before and after it, as before.
func TestBashAndFishHooksSendAFinishedCommandOnce(t *testing.T) {
	for _, tc := range []struct {
		shell, hook, script string
		args                []string
		hookFile            []byte
		failed              string
		endInArgs           bool
	}{
		{"bash", "bash.bash", bashHookScript, []string{"--norc", "--noprofile", "-c"}, model.EmbeddedBashHook, "3", true},
		{"fish", "fish.fish", fishHookScript, []string{"--no-config", "-c"}, model.EmbeddedFishHook, "1", false},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			shell, err := exec.LookPath(tc.shell)
			if err != nil {
				t.Skipf("%s is not installed", tc.shell)
			}
			hookDir := t.TempDir()
			hookPath := filepath.Join(hookDir, tc.hook)
			require.NoError(t, os.WriteFile(hookPath, tc.hookFile, 0644))
			// bash.bash sources bash-preexec.sh from its own folder; the script calls the hooks
			require.NoError(t, os.WriteFile(filepath.Join(hookDir, "bash-preexec.sh"), []byte(":\n"), 0644))

			sockDir, err := os.MkdirTemp("", "st-hook")
			require.NoError(t, err)
			t.Cleanup(func() { os.RemoveAll(sockDir) })
			sockPath := filepath.Join(sockDir, "s.sock")
			ln, err := net.Listen("unix", sockPath)
			require.NoError(t, err)
			t.Cleanup(func() { ln.Close() })

			binDir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(binDir, "shelltime"), []byte(hookShelltimeStub), 0755))
			logPath := filepath.Join(t.TempDir(), "shelltime.log")

			before := time.Now()
			args := append(append([]string{}, tc.args...), tc.script, tc.shell, hookPath, sockPath)
			if tc.shell == "fish" {
				args = append(append([]string{}, tc.args...), tc.script, hookPath, sockPath)
			}
			cmd := exec.Command(shell, args...)
			cmd.Dir = hookDir
			cmd.Env = []string{
				"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
				"HOME=" + t.TempDir(),
				"USER=tester",
				"SHELLTIME_LOG=" + logPath,
			}
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			assert.Empty(t, strings.TrimSpace(string(out)))
			after := time.Now()

			// The background calls may still be on their way
			var tracks [][]string
			require.Eventually(t, func() bool {
				tracks = loggedTracks(t, logPath)
				return len(tracks) >= 4
			}, 5*time.Second, 20*time.Millisecond)
			time.Sleep(100 * time.Millisecond)
			tracks = loggedTracks(t, logPath)
			require.Len(t, tracks, 4, "%q", tracks)

			// The background calls can be logged in any order
			byPhase := map[string][][]string{}
			for _, tr := range tracks {
				byPhase[flag(tr, "-p")] = append(byPhase[flag(tr, "-p")], tr)
			}
			both := byPhase["both"]
			require.Len(t, both, 2, "%q", tracks)
			byCmd := map[string][]string{}
			for _, tr := range both {
				byCmd[flag(tr, "-cmd")] = tr
			}

			slow := byCmd["sleep 0.05"]
			require.NotNil(t, slow, "%q", both)
			assert.Equal(t, tc.shell, flag(slow, "-s"))
			assert.Equal(t, "20261215010203", flag(slow, "-id"))
			assert.Equal(t, tc.failed, flag(slow, "-r"))
			duration, err := time.ParseDuration(flag(slow, "--duration"))
			require.NoError(t, err)
			if tc.endInArgs {
				assert.GreaterOrEqual(t, duration, 50*time.Millisecond)
				assert.Less(t, duration, after.Sub(before))
				us, err := strconv.ParseInt(flag(slow, "--end-us"), 10, 64)
				require.NoError(t, err)
				assert.WithinRange(t, time.UnixMicro(us), before, after)
			} else {
				// fish's $CMD_DURATION, in milliseconds
				assert.Equal(t, 52*time.Millisecond, duration)
				assert.Empty(t, flag(slow, "--end-us"))
			}

			quick := byCmd[`echo "a b"`]
			require.NotNil(t, quick, "%q", both)
			assert.Equal(t, "0", flag(quick, "-r"))

			// The socket is gone: track runs before and after the command, as before
			require.Len(t, byPhase["pre"], 1, "%q", tracks)
			require.Len(t, byPhase["post"], 1, "%q", tracks)
			assert.Equal(t, "pwd", flag(byPhase["pre"][0], "-cmd"))
			assert.Equal(t, "pwd", flag(byPhase["post"][0], "-cmd"))
			assert.Equal(t, "0", flag(byPhase["post"][0], "-r"))
		})
	}
}

// loggedTracks returns the stub's track calls, each as its arguments.
func loggedTracks(t *testing.T, logPath string) [][]string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var tracks [][]string
	for _, line := range strings.Split(string(data), "\n") {
		args := strings.Split(strings.TrimSuffix(line, "\t"), "\t")
		if len(args) > 0 && args[0] == "track" {
			tracks = append(tracks, args)
		}
	}
	return tracks
}

var flagArg = regexp.MustCompile(`^(-{1,2}[a-z-]+)=(.*)$`)

// flag returns the value of the -name=value argument.
func flag(args []string, name string) string {
	for _, a := range args {
		if m := flagArg.FindStringSubmatch(a); m != nil && m[1] == name {
			return m[2]
		}
	}
	return ""
}
