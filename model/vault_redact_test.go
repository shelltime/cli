package model

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/malamtime/cli/agenthook"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every secret in these tests holds S3CR3T, so a test can tell no part of one is left.
const vaultTestSecret = "S3CR3T"

func TestRedactVaultValue(t *testing.T) {
	cases := []struct{ in, want string }{
		// --value, -value and ---value (the CLI takes any number of dashes), = and space
		{`shelltime vault set --name=API_KEY --value=sk-S3CR3T`, `shelltime vault set --name=API_KEY --value='***'`},
		{`shelltime vault set --name=API_KEY -value=sk-S3CR3T`, `shelltime vault set --name=API_KEY -value='***'`},
		{`shelltime vault set --name=API_KEY -value sk-S3CR3T`, `shelltime vault set --name=API_KEY -value '***'`},
		{`shelltime vault set API_KEY ---value=sk-S3CR3T`, `shelltime vault set API_KEY ---value='***'`},
		{`shelltime vault set --name API_KEY --value sk-S3CR3T --tags=a`, `shelltime vault set --name API_KEY --value '***' --tags=a`},
		{`shelltime vault set --name=X --value -S3CR3T`, `shelltime vault set --name=X --value '***'`},
		// Any quoting
		{`shelltime vault set --value='a S3CR3T c' --name=X`, `shelltime vault set --value='***' --name=X`},
		{`shelltime vault set --value="a \"S3CR3T\" c" --name=X`, `shelltime vault set --value='***' --name=X`},
		{`shelltime vault set --value=abc\ S3CR3T --name=X`, `shelltime vault set --value='***' --name=X`},
		{`shelltime vault set --value='it'\''s S3CR3T' --name=X`, `shelltime vault set --value='***' --name=X`},
		{`shelltime vault set --name=X "--value=sk S3CR3T" --tags=a`, `shelltime vault set --name=X --value='***' --tags=a`},
		{`shelltime vault set --name=X "--value" "sk S3CR3T" --tags=a`, `shelltime vault set --name=X "--value" '***' --tags=a`},
		{`shelltime vault set --name=X '--value'='sk S3CR3T'`, `shelltime vault set --name=X --value='***'`},
		// Substitutions are one value, however many words they hold
		{`shelltime vault set --value=$(printf 'sk-S3CR3T') --name=X`, `shelltime vault set --value='***' --name=X`},
		{`shelltime vault set --value=$(printf '%s' 'x S3CR3T') --name=X`, `shelltime vault set --value='***' --name=X`},
		{`shelltime vault set --value="$(cat "a S3CR3T")" --name=X`, `shelltime vault set --value='***' --name=X`},
		{"shelltime vault set --value=`cat a S3CR3T` --name=X", `shelltime vault set --value='***' --name=X`},
		{`shelltime vault set --value=${SECRET:-x S3CR3T} --name=X`, `shelltime vault set --value='***' --name=X`},
		{`shelltime vault set --name=X --value=<(cat S3CR3T.txt)`, `shelltime vault set --name=X --value='***'`},
		{`/usr/local/bin/shelltime vault set --name=A --value=$(pbpaste) --desc=x`, `/usr/local/bin/shelltime vault set --name=A --value='***' --desc=x`},
		// Quoting that doesn't close hides the rest of the line
		{`shelltime vault set --name=API_KEY --value='sk-S3CR3T`, `shelltime vault set --name=API_KEY --value='***'`},
		{`shelltime vault set --name=API_KEY --value='it's a S3CR3T'`, `shelltime vault set --name=API_KEY --value='***'`},
		{`shelltime vault set --name=API_KEY --value="unclosed S3CR3T`, `shelltime vault set --name=API_KEY --value='***'`},
		{`shelltime vault set --name=API_KEY --value=$(printf 'never closed S3CR3T`, `shelltime vault set --name=API_KEY --value='***'`},
		// Commands inside quotes and substitutions
		{`bash -c "shelltime vault set --name=X --value=sk-S3CR3T --tags=a"`, `bash -c "shelltime vault set --name=X --value='***' --tags=a"`},
		{`bash -c "shelltime vault set --name=X --value=\"sk S3CR3T\" --tags=a"`, `bash -c "shelltime vault set --name=X --value='***' --tags=a"`},
		{`ssh host 'shelltime vault set --name=X --value="sk S3CR3T"'`, `ssh host 'shelltime vault set --name=X --value=***'`},
		{`echo $(shelltime vault set --name=X --value=sk-S3CR3T)`, `echo $(shelltime vault set --name=X --value='***')`},
		{"echo `shelltime vault set --name=X --value=sk-S3CR3T`", "echo `shelltime vault set --name=X --value='***'`"},
		{`echo "$(shelltime vault set --name=X --value='sk S3CR3T')"`, `echo "$(shelltime vault set --name=X --value='***')"`},
		{`don't forget: shelltime vault set --value=sk-S3CR3T later`, `don't forget: shelltime vault set --value=*** later`},
		// Several commands, line continuations, operators and comments
		{`sudo -E shelltime vault set --value=S3CR3T-1 && shelltime vault set -value S3CR3T-2; echo done`, `sudo -E shelltime vault set --value='***' && shelltime vault set -value '***'; echo done`},
		{"shelltime vault set --name=X \\\n  --value \\\n  S3CR3T", "shelltime vault set --name=X \\\n  --value \\\n  '***'"},
		{"shelltime vault set --name=X \\\n  --value=S3CR3T \\\n  --tags=a", "shelltime vault set --name=X \\\n  --value='***' \\\n  --tags=a"},
		{`shelltime vault set --value=x1S3CR3T && echo done`, `shelltime vault set --value='***' && echo done`},
		{`shelltime vault set --value=abcS3CR3T;ls`, `shelltime vault set --value='***';ls`},
		{`shelltime vault set --name=X --value=S3CR3T>out`, `shelltime vault set --name=X --value='***'>out`},
		{`shelltime vault set --name=X --value=S3CR3T # a note --value=S3CR3T-2`, `shelltime vault set --name=X --value='***' # a note --value='***'`},
		// Quoting left open by another word than the value's hides nothing more
		{`shelltime vault set --value=sk-S3CR3T --name=X; echo "oops`, `shelltime vault set --value='***' --name=X; echo "oops`},
		{`shelltime vault set --value=sk-S3CR3T && echo 'unclosed`, `shelltime vault set --value='***' && echo 'unclosed`},
		{`shelltime vault set --value='a S3CR3T' --name=X --desc="oops`, `shelltime vault set --value='***' --name=X --desc="oops`},
		{`shelltime vault set --value S3CR3T --tags=a | cat '`, `shelltime vault set --value '***' --tags=a | cat '`},
		// ...but quoting the value's own apostrophe left open still does
		{`shelltime vault set --name=X --value=it's S3CR3T`, `shelltime vault set --name=X --value='***'`},
		{`shelltime vault set --name=X --value 'it's a S3CR3T'`, `shelltime vault set --name=X --value '***'`},
		// A vault command named through a variable, or an assignment
		{`V='shelltime vault set'; $V --name=X --value=S3CR3T`, `V='shelltime vault set'; $V --name=X --value='***'`},
		{`ARGS=--value=S3CR3T shelltime vault set --name=X`, `ARGS=--value='***' shelltime vault set --name=X`},
		// JSON text that isn't whole is read as a command line too
		{`{"command":"shelltime vault set --name=X --value=\"a S3CR3T\"","timeout":5`, `{"command":"shelltime vault set --name=X --value='***'","timeout":5`},
	}
	for _, c := range cases {
		got := RedactVaultValue(c.in)
		assert.Equal(t, c.want, got, c.in)
		assert.NotContains(t, got, vaultTestSecret, c.in)
		assert.Equal(t, got, RedactVaultValue(got), "redacting again changes nothing: %s", c.in)
	}

	for _, untouched := range []string{
		`shelltime vault get API_KEY --full`,
		`shelltime vault set --name=API_KEY`,
		`shelltime vault set --name=X --values=3`,
		`shelltime vault set --name=X --value -`,
		`shelltime vault set --name=X --value=-`,
		`shelltime vault set --name=X --value=`,
		`git commit -m "vault work"`,
		`shelltime vault set --value='***' --name=X`,
	} {
		assert.Equal(t, untouched, RedactVaultValue(untouched))
	}
}

func TestRedactVaultValue_OtherFlagsOnAVaultLine(t *testing.T) {
	// Every --value is hidden: the vault command may be named through a variable, which can't
	// be told from another program
	assert.Equal(t, `echo vault joke && mytool --value='***'`, RedactVaultValue(`echo vault joke && mytool --value=42`))
}

func TestRedactVaultValue_VaultNamedWithoutTheWord(t *testing.T) {
	// An alias, a function or a variable names the vault command without "vault" on the line
	for in, want := range map[string]string{
		`vt set API_KEY --value=` + vaultTestSecret:             `vt set API_KEY --value='***'`,
		`vt set API_KEY --value "sk ` + vaultTestSecret + `"`:   `vt set API_KEY --value '***'`,
		`$ST set API_KEY -value=` + vaultTestSecret:             `$ST set API_KEY -value='***'`,
		`secret_set API_KEY --value ` + vaultTestSecret + ` -q`: `secret_set API_KEY --value '***' -q`,
		`mytool --value=42`: `mytool --value='***'`,
	} {
		got := RedactVaultValue(in)
		assert.Equal(t, want, got, in)
		assert.NotContains(t, got, vaultTestSecret, in)
	}
	assert.Equal(t, `{"command":"vt set K --value='***'"}`, RedactVaultText(`{"command":"vt set K --value=`+vaultTestSecret+`"}`))
	assert.Equal(t, map[string]any{"command": "vt set K --value='***'"}, RedactVaultMap(map[string]any{"command": "vt set K --value=" + vaultTestSecret}))

	// Without the vault on the line, an apostrophe after the flag is prose, not the value's
	// quoting left open: the rest of the text stays
	assert.Equal(t, `run tool --value '***' that's it`, RedactVaultValue(`run tool --value 5, that's it`))
	assert.Equal(t, `the --value '***' worked, didn't it`, RedactVaultValue(`the --value flag worked, didn't it`))
	assert.Equal(t, `the value is evaluated`, RedactVaultText(`the value is evaluated`))
	assert.Equal(t, `mytool --value '***' that's vault-themed output`, RedactVaultValue(`mytool --value 5, that's vault-themed output`))
	// A value that may have left its own quoting open hides the rest of the line, vault or not
	for _, in := range []string{
		`vt set DB_PASS --value='it's a secret, call 555-1234'`,
		`vt set DB_PASS --value 'it's a secret, call 555-1234'`,
		`vt set DB_PASS --value=it's a secret, call 555-1234`,
		`shelltime vault set DB_PASS --value='it's a secret, call 555-1234'`,
		`xvalue=--value='it's a secret, call 555-1234'`,
		`myvar=--value='it's a secret, call 555-1234'`,
	} {
		got := RedactVaultValue(in)
		assert.NotContains(t, got, "secret", in)
		assert.NotContains(t, got, "555", in)
	}
}

func TestRedactVaultValue_TooDeep(t *testing.T) {
	cmd := "shelltime vault set --value=" + strings.Repeat("$(", 20) + vaultTestSecret + strings.Repeat(")", 20)
	assert.NotContains(t, RedactVaultValue(cmd), vaultTestSecret)
	nested := strings.Repeat("echo $(", 20) + "shelltime vault set --value=" + vaultTestSecret + strings.Repeat(")", 20)
	assert.NotContains(t, RedactVaultValue(nested), vaultTestSecret, "beyond the depth it follows, the text is hidden whole")
}

func TestRedactVaultText(t *testing.T) {
	cases := []struct{ in, want string }{
		// A tool's input: every string, HTML characters and numbers as they were
		{`{"command":"shelltime vault set --name=X --value=\"a S3CR3T\"","description":"Save <key> & go","timeout":1.50}`,
			`{"command":"shelltime vault set --name=X --value='***'","description":"Save <key> & go","timeout":1.50}`},
		// Argument lists
		{`{"command":["shelltime","vault","set","--name","X","--value","sk S3CR3T"]}`, `{"command":["shelltime","vault","set","--name","X","--value","***"]}`},
		{`{"args":["shelltime","vault","set","--value=sk-S3CR3T"]}`, `{"args":["shelltime","vault","set","--value='***'"]}`},
		{`{"command":["bash","-lc","shelltime vault set --value=sk-S3CR3T"]}`, `{"command":["bash","-lc","shelltime vault set --value='***'"]}`},
		// A value apart from the command, in a text that mentions the vault
		{`{"cmd":"shelltime vault set","arg":"--value=sk-S3CR3T"}`, `{"arg":"--value='***'","cmd":"shelltime vault set"}`},
		// A JSON string holding JSON
		{`{"input":"{\"command\":\"shelltime vault set --value=sk-S3CR3T\"}"}`, `{"input":"{\"command\":\"shelltime vault set --value='***'\"}"}`},
		// Prose
		{`I ran shelltime vault set --value=sk-S3CR3T for you`, `I ran shelltime vault set --value='***' for you`},
	}
	for _, c := range cases {
		got := RedactVaultText(c.in)
		assert.Equal(t, c.want, got, c.in)
		assert.NotContains(t, got, vaultTestSecret, c.in)
		assert.Equal(t, got, RedactVaultText(got), "redacting again changes nothing: %s", c.in)
	}
	for _, untouched := range []string{
		``,
		`{"command":"ls -la"}`,
		`{"command":"shelltime vault get X --full"}`,
		`{"command":"echo hi"} vault value`,
	} {
		assert.Equal(t, untouched, RedactVaultText(untouched))
	}
}

// JSON deeper than the redaction follows is hidden whole where it mentions a value, never sent
// as it is
func TestRedactVaultJSON_DeeperThanItFollows(t *testing.T) {
	deep := func(inner any, n int) any {
		for i := 0; i < n; i++ {
			if i%2 == 0 {
				inner = map[string]any{"k": inner}
			} else {
				inner = []any{inner}
			}
		}
		return inner
	}
	assertHidden := func(t *testing.T, got any) {
		t.Helper()
		b, err := json.Marshal(got)
		require.NoError(t, err)
		assert.NotContains(t, string(b), vaultTestSecret)
	}

	// A command deep down
	m := map[string]any{"input": deep(map[string]any{"command": "shelltime vault set --value=" + vaultTestSecret}, 2*vaultRedactMaxDepth)}
	assertHidden(t, RedactVaultMap(m))
	b, err := json.Marshal(m)
	require.NoError(t, err)
	assert.NotContains(t, RedactVaultText(string(b)), vaultTestSecret)

	// An argument list deep down, the vault named at the top
	m = map[string]any{"cmd": "shelltime vault set", "args": deep([]any{"--value", vaultTestSecret}, 2*vaultRedactMaxDepth)}
	assertHidden(t, RedactVaultMap(m))
	b, err = json.Marshal(m)
	require.NoError(t, err)
	assert.NotContains(t, RedactVaultText(string(b)), vaultTestSecret)

	// Only the vault deep down
	m = map[string]any{"a": deep("shelltime vault set --value="+vaultTestSecret, 2*vaultRedactMaxDepth)}
	assertHidden(t, RedactVaultMap(m))

	// Deep data that mentions no value is left as it is
	plain := deep("plain", 2*vaultRedactMaxDepth)
	got := RedactVaultMap(map[string]any{"cmd": "shelltime vault set --value=x", "deep": plain})
	assert.Equal(t, plain, got["deep"])
	assert.Equal(t, "shelltime vault set --value='***'", got["cmd"])
}

func TestRedactVaultMap(t *testing.T) {
	m := map[string]any{
		"full_command": "shelltime vault set --value=" + vaultTestSecret,
		"nested":       map[string]any{"argv": []any{"shelltime", "vault", "set", "--value", vaultTestSecret + "-2"}},
		"n":            3,
	}
	got := RedactVaultMap(m)
	b, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(b), vaultTestSecret)
	assert.Equal(t, "shelltime vault set --value='***'", got["full_command"])
	assert.Equal(t, []any{"shelltime", "vault", "set", "--value", "***"}, got["nested"].(map[string]any)["argv"])
	assert.Equal(t, 3, got["n"])
	assert.Equal(t, "shelltime vault set --value="+vaultTestSecret, m["full_command"], "the map it was given is left as it was")
	assert.Equal(t, vaultTestSecret+"-2", m["nested"].(map[string]any)["argv"].([]any)[4])

	plain := map[string]any{"command": "mytool --values=1"}
	assert.Equal(t, plain, RedactVaultMap(plain), "no --value flag")
	assert.Nil(t, RedactVaultMap(nil))
}

func TestRedactAgentHookVaultValues(t *testing.T) {
	cmd := "shelltime vault set --name=X --value=" + vaultTestSecret
	ev := agenthook.Event{
		Command:   cmd,
		ToolInput: `{"command":"` + cmd + `"}`,
		Prompt:    "please run " + cmd,
		Response:  "Done: " + cmd,
		Error:     "exit status 1: " + cmd,
	}
	RedactAgentHookVaultValues(&ev)
	b, err := json.Marshal(ev)
	require.NoError(t, err)
	assert.NotContains(t, string(b), vaultTestSecret)
	assert.Equal(t, "shelltime vault set --name=X --value='***'", ev.Command)
	RedactAgentHookVaultValues(nil)

	// ApplyAgentHookPrivacy hides it whatever the privacy settings say
	off, on := false, true
	ev = agenthook.Event{Command: cmd, ToolInput: `{"command":"` + cmd + `"}`}
	ApplyAgentHookPrivacy(&ev, ShellTimeConfig{DataMasking: &off, AgentHooks: &AgentHooksConfig{SendContent: &on}})
	assert.NotContains(t, ev.Command+ev.ToolInput, vaultTestSecret)
}

func TestRedactAICodeOtelVaultValues(t *testing.T) {
	cmd := "shelltime vault set --name=X --value=" + vaultTestSecret
	req := &AICodeOtelRequest{
		Events: []AICodeOtelEvent{{
			Prompt:         "run " + cmd,
			Response:       cmd,
			ToolInput:      `{"command":"` + cmd + `"}`,
			ToolOutput:     cmd,
			Error:          cmd,
			ToolParameters: map[string]any{"full_command": cmd},
			ToolArguments:  map[string]any{"command": []any{"shelltime", "vault", "set", "--value", vaultTestSecret}},
			Attributes:     map[string]any{"tool_input": cmd},
		}},
		Metrics: []AICodeOtelMetric{{Attributes: map[string]any{"command": cmd}}},
		Spans: []AICodeOtelSpan{{
			StatusMessage: cmd,
			Attributes:    map[string]any{"tool.input": cmd},
			Events:        []AICodeOtelSpanEvent{{Attributes: map[string]any{"output": cmd}}},
		}},
	}
	RedactAICodeOtelVaultValues(req)
	b, err := json.Marshal(req)
	require.NoError(t, err)
	assert.NotContains(t, string(b), vaultTestSecret)
	RedactAICodeOtelVaultValues(nil)
}

func TestRedactAICodeBackfillVaultValues(t *testing.T) {
	cmd := "shelltime vault set --name=X --value=" + vaultTestSecret
	req := &AICodeBackfillRequest{Events: []AICodeBackfillEvent{{
		Prompt:         cmd,
		Error:          cmd,
		ToolParameters: map[string]any{"command": cmd},
		ToolArguments:  map[string]any{"command": []any{"shelltime", "vault", "set", "--value=" + vaultTestSecret}},
		Attributes:     map[string]any{"x": cmd},
	}}}
	RedactAICodeBackfillVaultValues(req)
	b, err := json.Marshal(req)
	require.NoError(t, err)
	assert.NotContains(t, string(b), vaultTestSecret)
	RedactAICodeBackfillVaultValues(nil)
}

func FuzzRedactVaultValue(f *testing.F) {
	for _, seed := range []string{
		`shelltime vault set --value=sk-1`,
		`shelltime vault set --value='a b`,
		`shelltime vault set --value="$(cat "a b")"`,
		"echo `shelltime vault set --value=x`",
		`bash -c "shelltime vault set --value=\"a b\""`,
		`{"command":["shelltime","vault","set","--value","x"]}`,
		`shelltime vault set \`,
		`vault value $( ${ " ' `,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_ = RedactVaultValue(s)
		_ = RedactVaultText(s)
	})
}
