package model

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// An Antigravity remote agent (antigravity.google.com/remote) runs each command in its VM
// through a launcher that sets JULES_SESSION_ID, a new id for every command: nothing in the VM
// names the conversation. A conversation gets a VM of its own (a new one is set up for each), so
// the commands of one VM are recorded under one session, made at the first command and kept in
// this file under the storage folder.
const antigravityRemoteSessionFile = "agy-remote-session"

var antigravityRemoteSessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// AntigravityRemoteSessionID returns the session an Antigravity remote agent's commands in this
// VM are recorded under, making it at the first call. Calls at once agree on one id: it is
// written to a file of its own and linked into place, so it is never read half written and only
// the first link wins.
func AntigravityRemoteSessionID() (string, error) {
	path := GetStoragePath(antigravityRemoteSessionFile)
	if id, err := readAntigravityRemoteSessionID(path); !errors.Is(err, fs.ErrNotExist) {
		return id, err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "."+antigravityRemoteSessionFile+"-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	id := uuid.NewString()
	_, err = tmp.WriteString(id + "\n")
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			// Another command made it first
			return readAntigravityRemoteSessionID(path)
		}
		return "", err
	}
	return id, nil
}

func readAntigravityRemoteSessionID(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(data))
	if !antigravityRemoteSessionIDPattern.MatchString(id) {
		return "", fmt.Errorf("%s holds no session id", path)
	}
	return id, nil
}
