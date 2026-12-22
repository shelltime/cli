package model

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/malamtime/cli/agenthook"
)

// fakeKey joins a key's prefix and body, so that no scanner takes this file for a leak.
func fakeKey(prefix, body string) string { return prefix + body }

const fakeBody = "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8s9T0"

const sampleJWT = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"

func TestMaskSensitiveTokens(t *testing.T) {
	tests := []struct{ name, in, want string }{
		// Keys known by how they start
		{"openai", "echo " + fakeKey("sk-", fakeBody), "echo sk-***"},
		{"anthropic", "echo " + fakeKey("sk-ant-api03-", fakeBody), "echo sk-ant-***"},
		{"github in a url", "git clone https://" + fakeKey("ghp_", fakeBody) + "@github.com/a/b", "git clone https://ghp_***@github.com/a/b"},
		{"aws key id", "echo " + fakeKey("AKIA", "IOSFODNN7EXAMPLE"), "echo AKIA***"},
		{"slack webhook", "curl https://hooks.slack.com/services/T00000000/B00000000/" + fakeBody, "curl https://hooks.slack.com/services/***"},
		{"telegram", "curl https://api.telegram.org/bot123456789:" + fakeBody + "/sendMessage", "curl https://api.telegram.org/bot***/sendMessage"},
		{"own token", "echo " + fakeKey("st_v1_", fakeBody), "echo st_v1_***"},
		{"jwt keeps its ends", "curl -H 'Authorization: Bearer " + sampleJWT + "' x", "curl -H 'Authorization: Bearer eyJh***sR8U' x"},
		{"private key", "echo '-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----' > k", "echo '-----BEGIN RSA PRIVATE KEY-----***-----END RSA PRIVATE KEY-----' > k"},
		{"private key cut off", "-----BEGIN PRIVATE KEY-----\nabc", "-----BEGIN PRIVATE KEY-----***"},

		// Connection strings
		{"postgres", "psql postgres://admin:s3cret@db.example.com:5432/app", "psql postgres://admin:***@db.example.com:5432/app"},
		{"redis without a user", "redis-cli -u redis://:s3cret@cache:6379/0", "redis-cli -u redis://:***@cache:6379/0"},
		{"at in password", "psql 'postgres://u:p@ss@h/db'", "psql 'postgres://u:***@h/db'"},
		{"slash in password", "psql postgres://u:p/ss@h/db", "psql postgres://u:***@h/db"},
		{"at in query", "psql postgres://u:pw@h/db?email=a@b", "psql postgres://u:***@h/db?email=a@b"},
		{"https basic", "curl https://user:pw1@example.com/x", "curl https://user:***@example.com/x"},
		{"token as user", "git clone https://" + fakeBody + "@example.com/a.git", "git clone https://***@example.com/a.git"},
		{"ado.net", `sqlcmd -S "Server=db;User Id=sa;Password=Hunter2!;Encrypt=yes"`, `sqlcmd -S "Server=db;User Id=sa;Password=***;Encrypt=yes"`},
		{"libpq", `psql "host=db user=app password=hunter2 dbname=x"`, `psql "host=db user=app password=*** dbname=x"`},

		// Assignments
		{"export", "export DB_PASSWORD=hunter2", "export DB_PASSWORD=***"},
		{"quoted with spaces", "export DB_PASSWORD='hunter2 with spaces' && ls", "export DB_PASSWORD=*** && ls"},
		{"escaped space", `DB_PASS=a\ b ./run`, "DB_PASS=*** ./run"},
		{"mixed quoting", `API_KEY=ab"c d"'e f' ./run --fast`, "API_KEY=*** ./run --fast"},
		{"apostrophe in value", "export DB_PASSWORD='it's a secret'", "export DB_PASSWORD=***"},
		{"aws secret", "AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG aws s3 ls", "AWS_SECRET_ACCESS_KEY=*** aws s3 ls"},
		{"aws secret with a slash first", "AWS_SECRET_ACCESS_KEY=/JalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY aws", "AWS_SECRET_ACCESS_KEY=*** aws"},
		{"docker env", "docker run -e MYSQL_ROOT_PASSWORD=hunter2 -p 3306:3306 mysql:8", "docker run -e MYSQL_ROOT_PASSWORD=*** -p 3306:3306 mysql:8"},
		{"helm list", "helm install x --set db.user=app,db.password=hunter2,db.port=1", "helm install x --set db.user=app,db.password=***,db.port=1"},
		{"query", "curl 'https://x.dev/v1?api_key=abc123&page=2'", "curl 'https://x.dev/v1?api_key=***&page=2'"},
		{"form", "curl -d 'grant=password&client_secret=abc&user=me' x", "curl -d 'grant=password&client_secret=***&user=me' x"},
		{"npmrc", "npm config set //registry.npmjs.org/:_authToken=abcdef", "npm config set //registry.npmjs.org/:_authToken=***"},
		{"single-quoted dollar", "export PGPASSWORD='$ecret'", "export PGPASSWORD=***"},
		{"dotenv heredoc", "cat <<EOF > .env\nDB_USER=app\nDB_PASSWORD=hunter2\nEOF", "cat <<EOF > .env\nDB_USER=app\nDB_PASSWORD=***\nEOF"},
		{"default in expansion", "export API_KEY=${API_KEY:-abc123}", "export API_KEY=***"},
		{"toml", `echo 'password = "hunter2"' >> x`, `echo 'password = ***' >> x`},

		// Flags
		{"password flag", "psql --password hunter2 -h db", "psql --password *** -h db"},
		{"password flag with =", "tool --password=hunter2 -h db", "tool --password=*** -h db"},
		{"api key flag", `tool --api-key "abc def" run`, "tool --api-key *** run"},
		{"mysql", "mysql -uroot -phunter2 app", "mysql -uroot -p*** app"},
		{"mysqldump in docker", "docker exec db mysqldump -u root -p'hunter 2' app > x.sql", "docker exec db mysqldump -u root -p*** app > x.sql"},
		{"curl user", "curl -u admin:hunter2 https://x.dev", "curl -u admin:*** https://x.dev"},
		{"curl user quoted", "curl -u 'admin:hunter2' https://x.dev", "curl -u 'admin:***' https://x.dev"},
		{"curl flags together", "curl -sSu admin:hunter2 https://x.dev", "curl -sSu admin:*** https://x.dev"},
		{"curl --user=", "curl --user=admin:hunter2 https://x.dev", "curl --user=admin:*** https://x.dev"},
		{"curl cookie", "curl -b 'sid=abc; t=1' https://x.dev", "curl -b 'sid=***' https://x.dev"},
		{"httpie", "http -a me:hunter2 x.dev", "http -a me:*** x.dev"},
		{"redis-cli", "redis-cli -h c -a hunter2 ping", "redis-cli -h c -a *** ping"},
		{"redis-cli auth", "redis-cli AUTH hunter2", "redis-cli AUTH ***"},
		{"sshpass", "sshpass -p hunter2 ssh -p 2222 root@h", "sshpass -p *** ssh -p 2222 root@h"},
		{"sshpass from env", "sshpass -e ssh -p 2222 root@h", "sshpass -e ssh -p 2222 root@h"},
		{"docker login", "docker login -u me -p hunter2 ghcr.io", "docker login -u me -p *** ghcr.io"},
		{"mongosh", "mongosh -u me -p hunter2 --host h", "mongosh -u me -p *** --host h"},
		{"zip", "zip -r -P hunter2 a.zip a", "zip -r -P *** a.zip a"},
		{"7z", "7z a -phunter2 a.7z a", "7z a -p*** a.7z a"},
		{"openssl", "openssl enc -aes256 -pass pass:hunter2 -in a", "openssl enc -aes256 -pass pass:*** -in a"},
		{"smbclient", "smbclient //h/s -U me%hunter2", "smbclient //h/s -U me%***"},
		{"htpasswd", "htpasswd -bc .htpasswd me hunter2", "htpasswd -bc .htpasswd me ***"},
		{"sudo", "sudo mysql -phunter2", "sudo mysql -p***"},

		// Headers, JSON, SQL, stores and pipes
		{"api key header", "curl -H 'X-Api-Key: abcdef' x", "curl -H 'X-Api-Key: ***' x"},
		{"api key header, double quotes", `curl -H "X-Api-Key: abcdef" x`, `curl -H "X-Api-Key: ***" x`},
		{"basic", "curl -H 'Authorization: Basic dXNlcjpwYXNz' x", "curl -H 'Authorization: Basic ***' x"},
		{"an api's own scheme", "curl -H 'Authorization: CLI abcdef' x", "curl -H 'Authorization: CLI ***' x"},
		{"httpie header", "http x.dev Authorization:abcdef", "http x.dev Authorization:***"},
		{"hashicorp vault", "vault kv put secret/app user=abc", "vault kv put secret/app user=***"},
		{"continued line", "tool --token \\\n  abc run", "tool --token \\\n  *** run"},
		{"bare authorization", "curl -H 'Authorization: abcdef' x", "curl -H 'Authorization: ***' x"},
		{"gitlab", "curl --header 'PRIVATE-TOKEN: abc123def' x", "curl --header 'PRIVATE-TOKEN: ***' x"},
		{"cookie header", "curl -H 'Cookie: sid=abc; csrf=def' x", "curl -H 'Cookie: ***' x"},
		{"json body", `curl -d '{"user":"me","password":"hunter2"}' x`, `curl -d '{"user":"me","password":"***"}' x`},
		{"escaped json body", `curl -d "{\"user\":\"me\",\"password\":\"hun ter2\"}" x`, `curl -d "{\"user\":\"me\",\"password\":\"***\"}" x`},
		{"json number and list", `curl -d '{"password":12345,"token":["a","b"],"n":7}' x`, `curl -d '{"password":***,"token":[***],"n":7}' x`},
		{"url-encoded jwt", "curl 'https://x.dev/?auth=Bearer%20" + sampleJWT + "'", "curl 'https://x.dev/?auth=Bearer%20eyJh***sR8U'"},
		{"jwt behind a word", "x=keyA." + sampleJWT, "x=keyA.eyJh***sR8U"},
		{"nested shell", `ssh h "mysql -phunter2 -e 'select 1'"`, `ssh h "mysql -p*** -e 'select 1'"`},
		{"twice nested", `ssh h "bash -c \"export API_KEY=abc\""`, `ssh h "bash -c \"export API_KEY=***\""`},
		{"substitution", "x=$(curl -u me:pw1 x.dev)", "x=$(curl -u me:*** x.dev)"},
		{"sql", `psql -c "ALTER USER me WITH PASSWORD 'hunter2'"`, `psql -c "ALTER USER me WITH PASSWORD ***"`},
		{"mysql grant", `mysql -e "CREATE USER me IDENTIFIED BY 'hunter2'"`, `mysql -e "CREATE USER me IDENTIFIED BY ***"`},
		{"aws configure", "aws configure set aws_secret_access_key abc", "aws configure set aws_secret_access_key ***"},
		{"fish", "set -gx OPENAI_API_KEY abc", "set -gx OPENAI_API_KEY ***"},
		{"gh secret", "gh secret set DEPLOY --body abc", "gh secret set DEPLOY --body ***"},
		{"fly secrets", "fly secrets set STRIPE=abc -a app", "fly secrets set STRIPE=*** -a app"},
		{"kubectl secret", "kubectl create secret generic x --from-literal=user=abc", "kubectl create secret generic x --from-literal=user=***"},
		{"echo into login", "echo hunter2 | docker login -u me --password-stdin", "echo *** | docker login -u me --password-stdin"},
		{"echo into sudo", "echo 'hunter2' | sudo -S apt update", "echo *** | sudo -S apt update"},
		{"here-string", "gh auth login --with-token <<< abc123", "gh auth login --with-token <<< ***"},
		{"prose", "I can't connect with password=hunter2, what's wrong?", "I can't connect with password=*** what's wrong?"},
		{"yaml", "password: hunter2", "password: ***"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MaskSensitiveTokens(tt.in)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, got, MaskSensitiveTokens(got), "masking twice must change nothing")
		})
	}
}

// What only looks like a secret, or says where one is, stays as typed.
func TestMaskSensitiveTokens_LeavesTheRest(t *testing.T) {
	for _, in := range []string{
		"", "ls -la", "git status", "echo ****", "echo '* * * * * run' | crontab -",
		"kubectl --context prod get pods -n payments --sort-by=.status.startTime",
		"ssh -p 2222 root@keycloak.prod.example.com",
		"mkdir -p src/token && cd src/token",
		"docker run -p 8080:80 -u 1000:1000 nginx",
		"docker run --name mysql -p3306:3306 mysql:8",
		"docker pull docker://alpine:3.20@sha256:abc",
		"docker build --secret id=npm,src=.npmrc .",
		"docker login --password-stdin ghcr.io",
		"mysql -uroot -p app", "mysql -P 3307 -h db",
		"git clone git@github.com:shelltime/cli.git", "git clone ssh://git@host:22/a/b",
		"git clone ssh://host:22/path/to/repo@v1", "curl ftp://host:21/dir@x", "echo keyStore.foo.bar", `x {"input_cost_per_token": 0.000001}`,
		"open http://localhost:3000/@vite/client", "curl https://example.com:8443/a?b=c",
		"curl -u admin https://x.dev", "curl -u \"$USER:$PASS\" https://x.dev",
		"psql postgres://$DB_USER:$DB_PASS@$DB_HOST/app", "psql \"postgres://u:${DB_PASS}@h/app\"",
		"export API_KEY=$OTHER_KEY", `export API_KEY="${OTHER_KEY}"`, "API_KEY=$(pass show api) ./run",
		"export TOKEN=`gh auth token`", "curl -H \"Authorization: Bearer $TOKEN\" x", "GH_TOKEN= gh pr list",
		"op run --env API_KEY=op://dev/api/key -- ./run",
		"PWD=/srv ./run", "export PASSWORD_FILE=/run/secrets/db", "terraform apply -var max_tokens=4096",
		"ssh-keygen -t ed25519 -f key", "tool --private-key ~/.ssh/deploy", "tool --private-key=./deploy.pem",
		"pip install token==1.2", "gh auth status --show-token", "kubectl get secret app -o yaml",
		"kubectl create secret generic app --from-file=k=./k -n prod", "git commit -m 'fix: token refresh'",
		"git commit -m 'feat(auth): add password: required rule'", "grep -r password 'src/'",
		"git config user.signingkey ABCDEF12", "npm install sk-learn-something-long-name",
		"rg 'sk-[a-z]+'", "add a --token option to the CLI", "interface A { token: string }",
		`{"command":"ls -la","token_type":"x"}`, `[ "$a" = "$b" ] && echo key`, "redis-cli -p 6380 get token",
		"curl -H \"Authorization: CLI $SHELLTIME_TOKEN\" x", "curl -H 'Authorization: Bearer {token}' x", "cookie: 0.7.2",
		`{"pwd":"/Users/me/src/api","token":"{{ .Env.TOKEN }}"}`, `curl -d '{"pwd": "/srv/api"}' x`, "tool --token \\",
		"podman run --secret DB,type=env app", "configure the split, and pass it to the view", "always set the token as usual",
		"docker run -v secret:/run/secret app", "bypass=1 ./run", "set -e; make key",
	} {
		assert.Equal(t, in, MaskSensitiveTokens(in))
	}
}

func TestMaskSensitiveTokens_JSON(t *testing.T) {
	in := `{"command":"mysql -phunter2 -e 'select 1'","timeout":12345678901234567890,"env":{"API_KEY":"abc","USER":"me"},"argv":["curl","-u","me:pw1","x"],"flags":["--token","abc"]}`
	got := MaskSensitiveTokens(in)
	assert.JSONEq(t, `{"command":"mysql -p*** -e 'select 1'","timeout":12345678901234567890,"env":{"API_KEY":"***","USER":"me"},"argv":["curl","-u","me:***","x"],"flags":["--token","***"]}`, got)
	assert.Contains(t, got, "12345678901234567890")
	assert.Equal(t, got, MaskSensitiveTokens(got))

	// Cut off by a size cap: no longer JSON
	assert.Equal(t, `{"command":"mysql -p*** app","x":"`, MaskSensitiveTokens(`{"command":"mysql -phunter2 app","x":"`))

	// Whatever a secret's name is given, but not what only describes it
	for in, want := range map[string]string{
		`{"password":12345}`:                                  `{"password":"***"}`,
		`{"token":["abc",7,"$TOKEN"]}`:                        `{"token":["***","***","$TOKEN"]}`,
		`{"password":{"value":"abc"}}`:                        `{"password":{"value":"***"}}`,
		`{"credentials":{"username":"me","x":[{"y":"abc"}]}}`: `{"credentials":{"username":"me","x":[{"y":"***"}]}}`,
		`{"password":{"type":"string","minLength":8}}`:        `{"password":{"type":"string","minLength":8}}`,
		`{"token":true,"secret":null,"password":0}`:           `{"token":true,"secret":null,"password":0}`,
	} {
		got := MaskSensitiveTokens(in)
		assert.JSONEq(t, want, got)
		assert.Equal(t, got, MaskSensitiveTokens(got))
	}

	// JSON inside a string, and nesting deeper than is followed
	assert.Equal(t, `{"a":"{\"password\":\"***\"}"}`, MaskSensitiveTokens(`{"a":"{\"password\":\"hunter2\"}"}`))
	deep := strings.Repeat(`{"a":`, 40) + `"API_KEY=hunter2"` + strings.Repeat("}", 40)
	assert.NotContains(t, MaskSensitiveTokens(deep), "hunter2")
}

func TestMaskSecretTokenPrefixes(t *testing.T) {
	for i, p := range secretTokenPrefixes {
		body := strings.Repeat("a1", p.min/2+1)
		assert.Equal(t, "x "+p.prefix+"*** y", MaskSensitiveTokens("x "+p.prefix+body+" y"), p.prefix)
		for _, q := range secretTokenPrefixes[:i] {
			assert.False(t, strings.HasPrefix(p.prefix, q.prefix), "%s is hidden behind %s", p.prefix, q.prefix)
		}
	}
}

func TestApplyAgentHookPrivacy_MasksSecrets(t *testing.T) {
	event := func() *agenthook.Event {
		return &agenthook.Event{
			Command:   "curl -u me:hunter2 x.dev",
			ToolInput: `{"command":"curl -u me:hunter2 x.dev"}`,
			Prompt:    "use password=hunter2",
			Response:  "ran `curl -u me:hunter2 x.dev`",
			Error:     "dial postgres://me:hunter2@db: refused",
		}
	}
	ev := event()
	ApplyAgentHookPrivacy(ev, ShellTimeConfig{})
	raw, err := json.Marshal(ev)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "hunter2")
	assert.Contains(t, ev.Error, "postgres://me:***@db")

	ev = event()
	ApplyAgentHookPrivacy(ev, ShellTimeConfig{DataMasking: new(false)})
	assert.Equal(t, "curl -u me:hunter2 x.dev", ev.Command)
}

// Prompts reach 64 KB: masking has to stay linear whatever is in them.
func TestMaskSensitiveTokens_LongInput(t *testing.T) {
	for _, unit := range []string{
		"password=x ", "a=''", `{"a":"b=c",`, "secret set a=b ", "$(", "`", `"`, `\"`, "'", "ey", "eyA.", "://a:", "-----BEGIN ",
		`"password":"`, "token: ", "echo x | sudo -S ", "sk-", "curl -u a:b ", "<<< ", "key,a=",
		`"password":[`, `"password":1,`, "keyA.",
	} {
		// The best of three, so that a busy machine doesn't fail it
		text, best := strings.Repeat(unit, 64<<10/len(unit)), time.Hour
		for range 3 {
			start := time.Now()
			MaskSensitiveTokens(text)
			if best = min(best, time.Since(start)); best < 500*time.Millisecond {
				break
			}
		}
		assert.Less(t, best, 500*time.Millisecond, "%q", unit)
	}
}

func FuzzMaskSensitiveTokens(f *testing.F) {
	for _, s := range []string{"curl -u a:b x", `{"password":"x"}`, "PASSWORD='it's", "x=$(y `z`)", "a <<< b", `-p"a`, "mysql -p\\"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		MaskSensitiveTokens(s)
		if strings.ContainsAny(s, "'\"`\\$(){}<>*;&|\n\r") {
			return
		}
		// Whatever surrounds it, a named secret is hidden
		if got := MaskSensitiveTokens(s + " ; DB_PASSWORD=hunter2hunter2"); strings.Contains(got, "hunter2hunter2") {
			t.Errorf("%q kept the password: %q", s, got)
		}
	})
}
