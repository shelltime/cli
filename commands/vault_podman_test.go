package commands

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// podmanCall is one podman run the fake saw.
type podmanCall struct {
	Args  []string
	Stdin string
}

type fakePodman struct {
	mu       sync.Mutex
	calls    []podmanCall
	remote   bool
	existing map[string]string // secret name -> its labels as the sync's inspect prints them: "owner|type"
	failOn   string            // a secret create of this name fails
}

func (f *fakePodman) creates() []podmanCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []podmanCall
	for _, c := range f.calls {
		if len(c.Args) > 1 && c.Args[0] == "secret" && c.Args[1] == "create" {
			out = append(out, c)
		}
	}
	return out
}

// setupFakePodman stands in for podman and for the path of this binary, so
// no test touches the machine's podman secrets.
func setupFakePodman(t *testing.T) *fakePodman {
	t.Helper()
	f := &fakePodman{existing: map[string]string{}}
	origPodman, origSelf := vaultPodman, vaultSelf
	vaultPodman = func(_ context.Context, stdin []byte, args ...string) ([]byte, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, podmanCall{Args: args, Stdin: string(stdin)})
		switch {
		case args[0] == "info":
			if f.remote {
				return []byte("true\n"), nil
			}
			return []byte("false\n"), nil
		case args[0] == "secret" && args[1] == "inspect":
			name := args[len(args)-1]
			label, ok := f.existing[name]
			if !ok {
				return nil, &vaultPodmanError{msg: "Error: inspecting secret: no secret with name or id \"" + name + "\": no such secret", err: errors.New("exit status 125")}
			}
			return []byte(label + "\n"), nil
		case args[0] == "secret" && args[1] == "create":
			name := args[len(args)-2]
			if name == f.failOn {
				return nil, &vaultPodmanError{msg: "Error: boom", err: errors.New("exit status 125")}
			}
			kind := ""
			for i, a := range args {
				if a == "--label" && strings.HasPrefix(args[i+1], vaultPodmanTypeLabel+"=") {
					kind = strings.TrimPrefix(args[i+1], vaultPodmanTypeLabel+"=")
				}
			}
			f.existing[name] = name + "|" + kind
			return []byte("0123456789abcdef01234567\n"), nil
		case args[0] == "secret" && args[1] == "rm":
			delete(f.existing, args[2])
			return []byte(args[2] + "\n"), nil
		}
		return nil, errors.New("unexpected podman call")
	}
	vaultSelf = func() (string, error) { return "/opt/shell time/bin/shelltime", nil }
	t.Cleanup(func() { vaultPodman, vaultSelf = origPodman, origSelf })
	return f
}

func TestVaultPodmanSync_RegistersShellDriverSecrets(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	require.NoError(t, runVault("podman-sync", "--tags", "prod"))

	assert.Equal(t, "--secret API_KEY,type=env,target=API_KEY --secret APNS_KEY,type=env,target=APNS_KEY\n", env.stdout.String(),
		"stdout holds only the flags, for $(...)")
	assert.Contains(t, env.stderr.String(), "Registered 2 podman secrets")
	assert.Equal(t, "/api/v1/vault", env.last().Path, "only listed: nothing is revealed while syncing")
	assert.Equal(t, "tags=prod", env.last().Query)

	creates := f.creates()
	require.Len(t, creates, 2)
	assert.Equal(t, []string{"secret", "create", "--driver", "shell",
		"--driver-opts", "lookup=exec '/opt/shell time/bin/shelltime' vault podman-lookup -- 'API_KEY'",
		"--driver-opts", "store=cat >/dev/null",
		"--driver-opts", "list=true",
		"--driver-opts", "delete=true",
		"--label", "io.shelltime.vault=API_KEY",
		"--label", "io.shelltime.vault.type=env",
		"API_KEY", "-"}, creates[0].Args, "a new secret goes without --replace, which podman 4 refuses for one that isn't there")
	assert.Equal(t, "API_KEY", creates[0].Stdin, "podman is handed the name, never the value")
	for _, c := range creates {
		for _, a := range c.Args {
			if strings.HasPrefix(a, "lookup=") || strings.HasPrefix(a, "store=") {
				assert.Equal(t, 1, strings.Count(a, "="), "podman splits a --driver-opts value with more than one '=' as CSV: %s", a)
			}
		}
	}
}

func TestVaultPodmanSync_ReplacesItsOwnSecretsOnly(t *testing.T) {
	setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.existing["API_KEY"] = "API_KEY|env"
	require.NoError(t, runVault("podman-sync", "API_KEY"))
	creates := f.creates()
	require.Len(t, creates, 1)
	assert.Contains(t, creates[0].Args, "--replace")

	env := setupVaultTest(t, "", false, false)
	f = setupFakePodman(t)
	f.existing["API_KEY"] = "<no value>|<no value>"
	err := runVault("podman-sync", "API_KEY")
	assert.ErrorIs(t, err, ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "didn't make: add --force")
	assert.Empty(t, f.creates())
	assert.Empty(t, env.stdout.String())

	setupVaultTest(t, "", false, false)
	f = setupFakePodman(t)
	f.existing["API_KEY"] = "|"
	require.NoError(t, runVault("podman-sync", "API_KEY", "--force"))
	require.Len(t, f.creates(), 1)
	assert.Contains(t, f.creates()[0].Args, "--replace")
}

func TestVaultPodmanSync_PicksAndFailures(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	setupFakePodman(t)
	require.NoError(t, runVault("podman-sync", "--prefix", "apns"))
	assert.Equal(t, "--secret APNS_KEY,type=env,target=APNS_KEY\n", env.stdout.String())

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"podman-sync"}, "pick the items"},
		{[]string{"podman-sync", "MISSING"}, "no vault item is called MISSING"},
		{[]string{"podman-sync", "--prefix", "NOPE"}, "no vault items match"},
		{[]string{"podman-sync", "--all", "--type", "volume"}, "unsupported type"},
	} {
		env := setupVaultTest(t, "", false, false)
		f := setupFakePodman(t)
		err := runVault(tc.args...)
		assert.ErrorIs(t, err, ErrVaultFailed, "%v", tc.args)
		assert.Contains(t, env.stderr.String(), tc.want, "%v", tc.args)
		assert.Empty(t, env.stdout.String(), "no flags printed on a failure: %v", tc.args)
		assert.Empty(t, f.creates())
	}

	env = setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.failOn = "APNS_KEY"
	err := runVault("podman-sync", "--all")
	assert.ErrorIs(t, err, ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "podman couldn't create the secret APNS_KEY: Error: boom")
	assert.Empty(t, env.stdout.String())
}

func TestVaultPodmanSync_Mount(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	require.NoError(t, runVault("podman-sync", "APNS_KEY", "--type", "mount"))
	assert.Equal(t, "--secret APNS_KEY,type=mount\n", env.stdout.String())
	assert.Contains(t, f.creates()[0].Args, "lookup=exec '/opt/shell time/bin/shelltime' vault podman-lookup --bytes -- 'APNS_KEY'")
}

func TestVaultPodmanSync_RemotePodman(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.remote = true
	err := runVault("podman-sync", "--all")
	assert.ErrorIs(t, err, ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "--store-values")
	assert.Empty(t, f.creates())
	for _, r := range env.requests {
		assert.NotEqual(t, "/api/v1/vault-values", r.Path, "nothing read before podman is known to work")
	}
}

func TestVaultPodmanSync_StoreValues(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.remote = true
	require.NoError(t, runVault("podman-sync", "API_KEY", "APNS_KEY", "--store-values"))
	assert.Equal(t, "/api/v1/vault-values", env.last().Path)
	assert.Equal(t, map[string]any{"names": []any{"API_KEY", "APNS_KEY"}}, env.last().Body)

	creates := f.creates()
	require.Len(t, creates, 2)
	assert.Equal(t, []string{"secret", "create", "--label", "io.shelltime.vault=API_KEY", "--label", "io.shelltime.vault.type=env", "API_KEY", "-"}, creates[0].Args,
		"podman's own driver, no shell driver")
	assert.Equal(t, "sk-123", creates[0].Stdin, "the value goes in on stdin, never as an argument")
	assert.Equal(t, "-----BEGIN\nkey\n", creates[1].Stdin)
	assert.Contains(t, env.stderr.String(), "holding their values")
}

func TestVaultPodmanLookup(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	require.NoError(t, runVault("podman-lookup", "--", "api_key"))
	assert.Equal(t, "/api/v1/vault/API_KEY", env.last().Path)
	assert.Equal(t, "full=true", env.last().Query)
	assert.Equal(t, "sk-123456789abcdef", env.stdout.String(), "the value exactly: no line break added")

	env = setupVaultTest(t, "", false, false)
	require.NoError(t, runVault("podman-lookup", "DIST_CERT"))
	assert.Equal(t, "MIIKAP/+", env.stdout.String(), "a binary file as an environment variable: its base64")

	env = setupVaultTest(t, "", false, false)
	require.NoError(t, runVault("podman-lookup", "DIST_CERT", "--bytes"))
	assert.Equal(t, "\x30\x82\x0a\x00\xff\xfe", env.stdout.String(), "a mounted binary file: its bytes")

	env = setupVaultTest(t, "", false, false)
	err := runVault("podman-lookup", "MISSING")
	assert.ErrorIs(t, err, ErrVaultFailed, "podman sees the lookup fail")
	assert.Empty(t, env.stdout.String())
}

func TestVaultPodmanValue(t *testing.T) {
	_, err := vaultPodmanValue(model.VaultItem{Name: "A"}, "", false)
	assert.ErrorContains(t, err, "empty")
	_, err = vaultPodmanValue(model.VaultItem{Name: "A"}, "a\x00b", false)
	assert.ErrorContains(t, err, "--type mount")
	b, err := vaultPodmanValue(model.VaultItem{Name: "A"}, "a\x00b", true)
	require.NoError(t, err)
	assert.Equal(t, "a\x00b", string(b))
	_, err = vaultPodmanValue(model.VaultItem{Name: "A"}, strings.Repeat("x", vaultPodmanSecretMaxBytes), false)
	assert.ErrorContains(t, err, "larger")
}

func TestVaultPodmanSync_ChecksEveryItemFirst(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.existing["API_KEY"] = "API_KEY|env"
	f.existing["APNS_KEY"] = "<no value>|<no value>"
	err := runVault("podman-sync", "--all")
	assert.ErrorIs(t, err, ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "a secret called APNS_KEY that podman-sync didn't make")
	assert.Empty(t, f.creates(), "API_KEY isn't replaced when APNS_KEY is refused")
	assert.Empty(t, env.stdout.String())
}

func TestVaultPodmanSync_WarnsWhenTheTypeChanges(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.existing["APNS_KEY"] = "APNS_KEY|env"
	require.NoError(t, runVault("podman-sync", "APNS_KEY", "--type", "mount"))
	assert.Contains(t, env.stderr.String(), "APNS_KEY was registered as --type env and is now --type mount")
	assert.Contains(t, env.stderr.String(), "Registered 1 podman secret,", "one secret, singular")
	assert.Equal(t, "APNS_KEY|mount", f.existing["APNS_KEY"])

	env = setupVaultTest(t, "", false, false)
	f = setupFakePodman(t)
	f.existing["APNS_KEY"] = "APNS_KEY|mount"
	require.NoError(t, runVault("podman-sync", "APNS_KEY", "--type", "mount"))
	assert.NotContains(t, env.stderr.String(), "was registered as")
}

func TestVaultPodmanSync_NameOutsideThePick(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	err := runVault("podman-sync", "API_KEY", "--prefix", "APNS")
	assert.ErrorIs(t, err, ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "API_KEY doesn't match --prefix APNS")
	assert.NotContains(t, env.stderr.String(), "no vault item is called")
	assert.Empty(t, f.creates())
}

func TestVaultPodmanDriverOpts_QuoteTheName(t *testing.T) {
	opts := vaultPodmanDriverOpts("/usr/bin/shelltime", "API_KEY", "env")
	assert.Equal(t, "lookup=exec '/usr/bin/shelltime' vault podman-lookup -- 'API_KEY'", opts[0])
	for _, o := range opts {
		assert.Equal(t, 1, strings.Count(o, "="), o)
	}
}

func TestVaultPodmanSync_RefusalRevealsNothing(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.existing["API_KEY"] = "API_KEY|mount"
	f.existing["APNS_KEY"] = "<no value>|<no value>"
	err := runVault("podman-sync", "API_KEY", "APNS_KEY", "--store-values")
	assert.ErrorIs(t, err, ErrVaultFailed)
	for _, r := range env.requests {
		assert.NotEqual(t, "/api/v1/vault-values", r.Path, "no value read for a sync that is refused")
	}
	assert.NotContains(t, env.stderr.String(), "was registered as", "no type warning for a sync that is refused")
	assert.Empty(t, f.creates())
}

func TestVaultPodmanSync_FailureRemovesWhatItCreated(t *testing.T) {
	setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.failOn = "APNS_KEY"
	assert.ErrorIs(t, runVault("podman-sync", "--all"), ErrVaultFailed)
	_, ok := f.existing["API_KEY"]
	assert.False(t, ok, "API_KEY, created by this run, is removed again")

	setupVaultTest(t, "", false, false)
	f = setupFakePodman(t)
	f.existing["API_KEY"] = "API_KEY|env"
	f.failOn = "APNS_KEY"
	assert.ErrorIs(t, runVault("podman-sync", "--all"), ErrVaultFailed)
	assert.Equal(t, "API_KEY|env", f.existing["API_KEY"], "a secret it replaced is kept")
}

func TestVaultPodmanSync_TypeWarningOnlyWhenItChanged(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	f.existing["APNS_KEY"] = "APNS_KEY|env"
	f.failOn = "APNS_KEY"
	assert.ErrorIs(t, runVault("podman-sync", "APNS_KEY", "--type", "mount"), ErrVaultFailed)
	assert.NotContains(t, env.stderr.String(), "was registered as", "nothing changed, so no warning")
}

func TestVaultPodmanSync_InspectFailureStops(t *testing.T) {
	env := setupVaultTest(t, "", false, false)
	f := setupFakePodman(t)
	orig := vaultPodman
	vaultPodman = func(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
		if args[0] == "secret" && args[1] == "inspect" {
			return nil, &vaultPodmanError{msg: "Error: cannot connect to Podman", err: errors.New("exit status 125")}
		}
		return orig(ctx, stdin, args...)
	}
	assert.ErrorIs(t, runVault("podman-sync", "API_KEY"), ErrVaultFailed)
	assert.Contains(t, env.stderr.String(), "podman couldn't look up the secret API_KEY: Error: cannot connect to Podman")
	assert.Empty(t, f.creates())
}
