package model

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBuildTrackingData(t *testing.T) {
	store, err := newBoltStore(filepath.Join(t.TempDir(), "commands.db"))
	require.NoError(t, err)
	defer store.Close()

	ctx := context.Background()
	start := time.Now()
	cmd := Command{Shell: "bash", SessionID: 1, Command: "deploy prod", Username: "u", Hostname: "h", Time: start, PPID: 42}
	require.NoError(t, store.SavePre(ctx, cmd, start))
	post := cmd
	post.Time = start.Add(2 * time.Second)
	require.NoError(t, store.SavePost(ctx, post, 0, post.Time))

	res, err := BuildTrackingData(ctx, store, ShellTimeConfig{})
	require.NoError(t, err)
	require.True(t, res.NoCursorExist)
	require.Len(t, res.Data, 1)
	require.Equal(t, "deploy prod", res.Data[0].Command)
	require.Equal(t, start.Unix(), res.Data[0].StartTime)
	require.Equal(t, post.Time.Unix(), res.Data[0].EndTime)
	require.Equal(t, 42, res.Data[0].PPID)
	require.Equal(t, "h", res.Meta.Hostname)
	require.Equal(t, "bash", res.Meta.Shell)
	require.Equal(t, StorageEngineBolt, res.Meta.CliEngine)

	// The OS lookup execs a program, so it waits until a batch is sent
	require.Empty(t, res.Meta.OS)
	require.Empty(t, res.Meta.OSVersion)
	want, err := GetOSAndVersion()
	if err != nil {
		want = &SysInfo{Os: "unknown", Version: "unknown"}
	}
	withOS := res.Meta.WithOSInfo()
	require.Equal(t, want.Os, withOS.OS)
	require.Equal(t, want.Version, withOS.OSVersion)
	require.Equal(t, "h", withOS.Hostname)
	require.Equal(t, StorageEngineBolt, withOS.CliEngine)
}

// A line stored before track hid vault values is uploaded with them hidden
func TestBuildTrackingData_HidesVaultValues(t *testing.T) {
	store, err := newBoltStore(filepath.Join(t.TempDir(), "commands.db"))
	require.NoError(t, err)
	defer store.Close()

	ctx := context.Background()
	start := time.Now()
	cmd := Command{Shell: "zsh", SessionID: 1, Command: "shelltime vault set --name=X -value sk-S3CR3T", Username: "u", Hostname: "h", Time: start}
	require.NoError(t, store.SavePre(ctx, cmd, start))
	post := cmd
	post.Time = start.Add(time.Second)
	require.NoError(t, store.SavePost(ctx, post, 0, post.Time))

	off := false
	res, err := BuildTrackingData(ctx, store, ShellTimeConfig{DataMasking: &off})
	require.NoError(t, err)
	require.Len(t, res.Data, 1)
	require.Equal(t, "shelltime vault set --name=X -value '***'", res.Data[0].Command)
}

func TestBuildTrackingDataViaSSH(t *testing.T) {
	yes, no := true, false
	tests := []struct {
		name string
		pre  *bool
		post *bool
		want *bool
	}{
		{name: "unknown on records from older CLIs", want: nil},
		{name: "taken from post", pre: &no, post: &yes, want: &yes},
		{name: "falls back to pre", pre: &yes, want: &yes},
		{name: "true on either side wins", pre: &yes, post: &no, want: &yes},
		{name: "local shell", pre: &no, post: &no, want: &no},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, err := newBoltStore(filepath.Join(t.TempDir(), "commands.db"))
			require.NoError(t, err)
			defer store.Close()

			ctx := context.Background()
			start := time.Now()
			pre := Command{Shell: "zsh", SessionID: 7, Command: "make", Username: "u", Hostname: "devbox", Time: start, ViaSSH: tt.pre}
			require.NoError(t, store.SavePre(ctx, pre, start))
			post := pre
			post.Time = start.Add(time.Second)
			post.ViaSSH = tt.post
			require.NoError(t, store.SavePost(ctx, post, 0, post.Time))

			res, err := BuildTrackingData(ctx, store, ShellTimeConfig{})
			require.NoError(t, err)
			require.Len(t, res.Data, 1)
			require.Equal(t, tt.want, res.Data[0].ViaSSH)
		})
	}
}

func TestBuildTrackingDataFileEngine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	InitFolder("") // reset globals to the default .shelltime under the temp HOME

	store := NewFileStore()
	defer store.Close()

	ctx := context.Background()
	start := time.Now()
	cmd := Command{Shell: "zsh", SessionID: 3, Command: "ls -la", Username: "u", Hostname: "h", Time: start}
	require.NoError(t, store.SavePre(ctx, cmd, start))
	post := cmd
	post.Time = start.Add(time.Second)
	require.NoError(t, store.SavePost(ctx, post, 0, post.Time))

	res, err := BuildTrackingData(ctx, store, ShellTimeConfig{})
	require.NoError(t, err)
	require.Len(t, res.Data, 1)
	require.Equal(t, StorageEngineFile, res.Meta.CliEngine)
}

func TestBuildTrackingDataExcludes(t *testing.T) {
	store, err := newBoltStore(filepath.Join(t.TempDir(), "commands.db"))
	require.NoError(t, err)
	defer store.Close()

	ctx := context.Background()
	now := time.Now()
	cmd := Command{Shell: "bash", SessionID: 1, Command: "secret-token-cmd", Username: "u", Time: now}
	require.NoError(t, store.SavePre(ctx, cmd, now))
	post := cmd
	post.Time = now.Add(time.Second)
	require.NoError(t, store.SavePost(ctx, post, 0, post.Time))

	res, err := BuildTrackingData(ctx, store, ShellTimeConfig{Exclude: []string{"^secret"}})
	require.NoError(t, err)
	require.Empty(t, res.Data, "excluded command must not be synced")
}

func TestBuildTrackingData_SkipsCommandAtCursor(t *testing.T) {
	store, err := newBoltStore(filepath.Join(t.TempDir(), "commands.db"))
	require.NoError(t, err)
	defer store.Close()

	ctx := context.Background()
	at := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	newer := at.Add(time.Second)

	synced := Command{Shell: "bash", SessionID: 1, Command: "already-sent", Username: "u", Hostname: "h", Time: at}
	require.NoError(t, store.SavePre(ctx, synced, at))
	require.NoError(t, store.SavePost(ctx, synced, 0, at))

	fresh := Command{Shell: "bash", SessionID: 2, Command: "still-pending", Username: "u", Hostname: "h", Time: newer}
	require.NoError(t, store.SavePre(ctx, fresh, newer))
	require.NoError(t, store.SavePost(ctx, fresh, 0, newer))

	require.NoError(t, store.SetCursor(ctx, at))

	res, err := BuildTrackingData(ctx, store, ShellTimeConfig{})
	require.NoError(t, err)
	require.Len(t, res.Data, 1)
	require.Equal(t, "still-pending", res.Data[0].Command)
}

// A post whose only pre candidates started after it (its own pre was lost, or the
// clock stepped back between the two hooks) has no start to pair with.
func TestBuildTrackingData_NoEarlierPreKeepsEndAsStart(t *testing.T) {
	store, err := newBoltStore(filepath.Join(t.TempDir(), "commands.db"))
	require.NoError(t, err)
	defer store.Close()

	ctx := context.Background()
	base := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	postTime := base.Add(100 * time.Millisecond)
	preTime := base.Add(500 * time.Millisecond)
	cmd := Command{Shell: "bash", SessionID: 1, Command: "make", Username: "u", Hostname: "h", Time: preTime}
	require.NoError(t, store.SavePre(ctx, cmd, preTime))
	post := cmd
	post.Time = postTime
	require.NoError(t, store.SavePost(ctx, post, 0, postTime))

	res, err := BuildTrackingData(ctx, store, ShellTimeConfig{})
	require.NoError(t, err)
	require.Len(t, res.Data, 1)
	require.Equal(t, postTime.Unix(), res.Data[0].EndTime)
	require.Equal(t, postTime.UnixNano(), res.Data[0].EndTimeNano)
	require.Equal(t, postTime.Unix(), res.Data[0].StartTime, "the zero time must not be sent as the start")
	require.Equal(t, postTime.UnixNano(), res.Data[0].StartTimeNano)
}

func TestBuildTrackingDataEmpty(t *testing.T) {
	store, err := newBoltStore(filepath.Join(t.TempDir(), "commands.db"))
	require.NoError(t, err)
	defer store.Close()

	res, err := BuildTrackingData(context.Background(), store, ShellTimeConfig{})
	require.NoError(t, err)
	require.Empty(t, res.Data)
}
