package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

// fakeCommandStore is an in-memory CommandStore for handler tests.
type fakeCommandStore struct {
	pre  []*model.Command
	post []*model.Command

	cursor        time.Time
	noCursorExist bool

	cursorSetCalls int
	pruneCalls     int

	// savePostErrs fail the next SavePost calls, one each; setCursorErr every SetCursor
	savePostErrs []error
	setCursorErr error

	engine string

	// readErr makes GetPreTree fail, as a store that can't be read
	readErr error
}

func (f *fakeCommandStore) SavePre(ctx context.Context, cmd model.Command, rt time.Time) error {
	c := cmd
	c.RecordingTime = rt
	f.pre = append(f.pre, &c)
	return nil
}

func (f *fakeCommandStore) SavePost(ctx context.Context, cmd model.Command, result int, rt time.Time) error {
	if len(f.savePostErrs) > 0 {
		err := f.savePostErrs[0]
		f.savePostErrs = f.savePostErrs[1:]
		return err
	}
	c := cmd
	c.Result = result
	c.RecordingTime = rt
	f.post = append(f.post, &c)
	return nil
}

func (f *fakeCommandStore) GetPreTree(ctx context.Context) (map[string][]*model.Command, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	tree := make(map[string][]*model.Command)
	for _, c := range f.pre {
		k := c.GetUniqueKey()
		tree[k] = append(tree[k], c)
	}
	return tree, nil
}

func (f *fakeCommandStore) GetPreCommands(ctx context.Context) ([]*model.Command, error) {
	return f.pre, nil
}

func (f *fakeCommandStore) GetPostCommands(ctx context.Context) ([]*model.Command, error) {
	return f.post, nil
}

func (f *fakeCommandStore) GetLastCursor(ctx context.Context) (time.Time, bool, error) {
	return f.cursor, f.noCursorExist, nil
}

func (f *fakeCommandStore) SetCursor(ctx context.Context, cursor time.Time) error {
	if f.setCursorErr != nil {
		return f.setCursorErr
	}
	f.cursor = cursor
	f.cursorSetCalls++
	return nil
}

func (f *fakeCommandStore) Prune(ctx context.Context, cursor time.Time) error {
	f.pruneCalls++
	return nil
}

func (f *fakeCommandStore) Engine() string {
	if f.engine == "" {
		return model.StorageEngineFile
	}
	return f.engine
}

func (f *fakeCommandStore) Close() error { return nil }

// fakeConfigService implements model.ConfigService without mockery.
type fakeConfigService struct {
	cfg model.ShellTimeConfig
}

func (f fakeConfigService) ReadConfigFile(ctx context.Context, opts ...model.ReadConfigOption) (model.ShellTimeConfig, error) {
	return f.cfg, nil
}

type TrackHandlerTestSuite struct {
	suite.Suite
	prevStore    model.CommandStore
	prevConfig   model.ConfigService
	prevFallback func() model.CommandStore
}

func (s *TrackHandlerTestSuite) SetupTest() {
	s.prevStore = commandStore
	s.prevConfig = stConfig
	s.prevFallback = newFallbackStore
	// pre/post handlers now read config (exclude rules); give every test a default.
	stConfig = fakeConfigService{}
}

func (s *TrackHandlerTestSuite) TearDownTest() {
	commandStore = s.prevStore
	stConfig = s.prevConfig
	newFallbackStore = s.prevFallback
}

func (s *TrackHandlerTestSuite) TestParseTrackEvent() {
	now := time.Now()
	payload := TrackEventPayload{
		Command:           model.Command{Shell: "bash", Command: "ls"},
		RecordingTimeNano: now.UnixNano(),
	}
	cmd, rt, err := parseTrackEvent(payload)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), "ls", cmd.Command)
	assert.Equal(s.T(), now.UnixNano(), rt.UnixNano())
}

func (s *TrackHandlerTestSuite) TestTrackPreFallsBackToFileStore() {
	// bolt disabled (commandStore nil) => persist via the fallback store.
	commandStore = nil
	fallback := &fakeCommandStore{}
	newFallbackStore = func() model.CommandStore { return fallback }

	now := time.Now()
	payload := TrackEventPayload{
		Command:           model.Command{Shell: "bash", SessionID: 1, Command: "ls", Username: "u"},
		RecordingTimeNano: now.UnixNano(),
	}
	require.NoError(s.T(), handlePubSubTrackPre(context.Background(), payload))
	require.Len(s.T(), fallback.pre, 1)
	assert.Equal(s.T(), "ls", fallback.pre[0].Command)
}

func (s *TrackHandlerTestSuite) TestTrackPreExcluded() {
	store := &fakeCommandStore{}
	commandStore = store
	stConfig = fakeConfigService{cfg: model.ShellTimeConfig{Exclude: []string{"secret*"}}}

	payload := TrackEventPayload{
		Command:           model.Command{Shell: "bash", SessionID: 1, Command: "secret-cmd", Username: "u"},
		RecordingTimeNano: time.Now().UnixNano(),
	}
	require.NoError(s.T(), handlePubSubTrackPre(context.Background(), payload))
	assert.Empty(s.T(), store.pre, "excluded command must not be persisted")
}

func (s *TrackHandlerTestSuite) TestTrackPrePersists() {
	store := &fakeCommandStore{}
	commandStore = store
	now := time.Now()
	payload := TrackEventPayload{
		Command:           model.Command{Shell: "bash", SessionID: 1, Command: "ls", Username: "u"},
		RecordingTimeNano: now.UnixNano(),
	}
	err := handlePubSubTrackPre(context.Background(), payload)
	require.NoError(s.T(), err)
	require.Len(s.T(), store.pre, 1)
	assert.Equal(s.T(), "ls", store.pre[0].Command)
}

func (s *TrackHandlerTestSuite) TestTrackPostNotEnoughToFlush() {
	store := &fakeCommandStore{
		// cursor exists, so FlushCount gating applies
		noCursorExist: false,
		cursor:        time.Now().Add(-time.Hour),
	}
	commandStore = store
	stConfig = fakeConfigService{cfg: model.ShellTimeConfig{FlushCount: 10}}

	now := time.Now()
	cmd := model.Command{Shell: "bash", SessionID: 1, Command: "ls", Username: "u", Time: now}
	// seed a matching pre so BuildTrackingData yields one data row
	require.NoError(s.T(), store.SavePre(context.Background(), cmd, now))

	payload := TrackEventPayload{Command: cmd, RecordingTimeNano: now.UnixNano()}
	err := handlePubSubTrackPost(context.Background(), payload)
	require.NoError(s.T(), err)

	// one data row < FlushCount(10): must not send / advance cursor / prune
	assert.Len(s.T(), store.post, 1, "post should still be persisted")
	assert.Equal(s.T(), 0, store.cursorSetCalls, "cursor must not advance below flush threshold")
	assert.Equal(s.T(), 0, store.pruneCalls)
}

func (s *TrackHandlerTestSuite) TestTrackPostFlushSyncsAndPrunes() {
	var sentPayload model.PostTrackArgs
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sentPayload)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	store := &fakeCommandStore{noCursorExist: true, engine: model.StorageEngineBolt}
	commandStore = store
	stConfig = fakeConfigService{cfg: model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 1}}

	now := time.Now()
	cmd := model.Command{Shell: "bash", SessionID: 1, Command: "ls", Username: "u", Time: now}
	require.NoError(s.T(), store.SavePre(context.Background(), cmd, now))

	payload := TrackEventPayload{Command: cmd, RecordingTimeNano: now.UnixNano()}
	require.NoError(s.T(), handlePubSubTrackPost(context.Background(), payload))

	// flush threshold met (no cursor yet) => sent, cursor advanced, pruned
	assert.Len(s.T(), store.post, 1)
	assert.Equal(s.T(), 1, store.cursorSetCalls)
	assert.Equal(s.T(), 1, store.pruneCalls)
	// the payload must report the engine that buffered the commands
	assert.Equal(s.T(), model.StorageEngineBolt, sentPayload.Meta.CliEngine)
	assert.Equal(s.T(), 1, sentPayload.Meta.Source, "daemon path must mark source as daemon")
}

func (s *TrackHandlerTestSuite) TestTrackPostFallsBackToFileStore() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	// bolt disabled (commandStore nil) => persist + sync via the fallback store.
	commandStore = nil
	fallback := &fakeCommandStore{noCursorExist: true}
	newFallbackStore = func() model.CommandStore { return fallback }
	stConfig = fakeConfigService{cfg: model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 1}}

	now := time.Now()
	cmd := model.Command{Shell: "bash", SessionID: 1, Command: "ls", Username: "u", Time: now}
	require.NoError(s.T(), fallback.SavePre(context.Background(), cmd, now))

	payload := TrackEventPayload{Command: cmd, RecordingTimeNano: now.UnixNano()}
	require.NoError(s.T(), handlePubSubTrackPost(context.Background(), payload))

	assert.Len(s.T(), fallback.post, 1)
	assert.Equal(s.T(), 1, fallback.cursorSetCalls)
	assert.Equal(s.T(), 1, fallback.pruneCalls)
}

func (s *TrackHandlerTestSuite) TestTrackPostExcluded() {
	store := &fakeCommandStore{}
	commandStore = store
	stConfig = fakeConfigService{cfg: model.ShellTimeConfig{Exclude: []string{"secret*"}}}

	payload := TrackEventPayload{
		Command:           model.Command{Shell: "bash", SessionID: 1, Command: "secret-cmd", Username: "u"},
		RecordingTimeNano: time.Now().UnixNano(),
	}
	require.NoError(s.T(), handlePubSubTrackPost(context.Background(), payload))
	assert.Empty(s.T(), store.post, "excluded command must not be persisted")
	assert.Equal(s.T(), 0, store.cursorSetCalls)
}

func (s *TrackHandlerTestSuite) TestTrackPreParseError() {
	commandStore = &fakeCommandStore{}
	// a channel cannot be JSON-marshaled, so parseTrackEvent fails
	err := handlePubSubTrackPre(context.Background(), make(chan int))
	assert.Error(s.T(), err)
}

func (s *TrackHandlerTestSuite) TestTrackPostParseError() {
	commandStore = &fakeCommandStore{}
	err := handlePubSubTrackPost(context.Background(), make(chan int))
	assert.Error(s.T(), err)
}

func TestTrackHandlerSuite(t *testing.T) {
	suite.Run(t, new(TrackHandlerTestSuite))
}

// A finished command's pre and post arrive in one message, so its post is never handled
// before its pre: with a flush due, the pair is uploaded with the shell's start and end.
func (s *TrackHandlerTestSuite) TestTrackRunSavesPreThenPostAndSyncs() {
	var sent model.PostTrackArgs
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	store := &fakeCommandStore{noCursorExist: true}
	commandStore = store
	stConfig = fakeConfigService{cfg: model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 1}}

	end := time.Now()
	start := end.Add(-1500 * time.Millisecond)
	pre := model.Command{Shell: "bash", SessionID: 1, Command: "vt set K --value=hunter2", Username: "u", Time: start}
	post := pre
	post.Time = end
	post.Result = 3
	// Through JSON, as the processor hands it over
	raw, err := json.Marshal(TrackRunPayload{
		Pre:  TrackEventPayload{Command: pre, RecordingTimeNano: end.UnixNano()},
		Post: TrackEventPayload{Command: post, RecordingTimeNano: end.Add(time.Microsecond).UnixNano()},
	})
	require.NoError(s.T(), err)
	var payload any
	require.NoError(s.T(), json.Unmarshal(raw, &payload))
	require.NoError(s.T(), handlePubSubTrackRun(context.Background(), payload))

	require.Len(s.T(), store.pre, 1)
	require.Len(s.T(), store.post, 1)
	assert.NotContains(s.T(), store.pre[0].Command, "hunter2")
	assert.NotContains(s.T(), store.post[0].Command, "hunter2")
	require.Len(s.T(), sent.Data, 1)
	assert.Equal(s.T(), start.UnixNano(), sent.Data[0].StartTimeNano)
	assert.Equal(s.T(), end.UnixNano(), sent.Data[0].EndTimeNano)
	assert.Equal(s.T(), 3, sent.Data[0].Result)
	assert.NotContains(s.T(), sent.Data[0].Command, "hunter2")
}

func trackRunPayload(s *TrackHandlerTestSuite, recorded time.Time) any {
	pre := model.Command{Shell: "bash", SessionID: 1, Command: "make", Username: "u", Time: recorded.Add(-time.Second)}
	post := pre
	post.Time = recorded
	raw, err := json.Marshal(TrackRunPayload{
		Pre:  TrackEventPayload{Command: pre, RecordingTimeNano: recorded.UnixNano()},
		Post: TrackEventPayload{Command: post, RecordingTimeNano: recorded.Add(time.Microsecond).UnixNano()},
	})
	require.NoError(s.T(), err)
	var payload any
	require.NoError(s.T(), json.Unmarshal(raw, &payload))
	return payload
}

// A post that fails to save nacks the message; its redelivery stores the post and not the
// pre a second time.
func (s *TrackHandlerTestSuite) TestTrackRunRedeliveryStoresThePreOnce() {
	store := &fakeCommandStore{savePostErrs: []error{errors.New("disk full")}}
	commandStore = store
	payload := trackRunPayload(s, time.Now())

	require.Error(s.T(), handlePubSubTrackRun(context.Background(), payload))
	require.NoError(s.T(), handlePubSubTrackRun(context.Background(), payload))

	assert.Len(s.T(), store.pre, 1)
	assert.Len(s.T(), store.post, 1)
	assert.False(s.T(), runPreSaved(strconv.FormatInt(store.pre[0].RecordingTime.UnixNano(), 10)+"|"+store.pre[0].GetUniqueKey()))
}

// Once both halves are stored, a failed sync acks the message: a redelivery would append
// them again. They stay buffered for the next post.
func (s *TrackHandlerTestSuite) TestTrackRunSyncFailureKeepsTheCommandOnce() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	store := &fakeCommandStore{noCursorExist: true, setCursorErr: errors.New("disk full")}
	commandStore = store
	stConfig = fakeConfigService{cfg: model.ShellTimeConfig{Token: "t", APIEndpoint: server.URL, FlushCount: 1}}

	require.NoError(s.T(), handlePubSubTrackRun(context.Background(), trackRunPayload(s, time.Now())))
	assert.Len(s.T(), store.pre, 1)
	assert.Len(s.T(), store.post, 1)
	assert.Equal(s.T(), 0, store.pruneCalls)
}

// Entries of messages the subscriber gave up on expire, and a full map loses only its
// oldest entry, never one of a message still being retried.
func TestRunPresSavedEvictsOnlyTheStale(t *testing.T) {
	runPresMu.Lock()
	prev := runPresSaved
	runPresSaved = map[string]time.Time{"abandoned": time.Now().Add(-2 * runPreSavedTTL)}
	runPresMu.Unlock()
	t.Cleanup(func() {
		runPresMu.Lock()
		runPresSaved = prev
		runPresMu.Unlock()
	})

	setRunPreSaved("retrying", true)
	assert.False(t, runPreSaved("abandoned"))
	assert.True(t, runPreSaved("retrying"))

	for i := range maxRunPresSaved {
		setRunPreSaved(strconv.Itoa(i), true)
	}
	assert.False(t, runPreSaved("retrying"), "the oldest goes once the map is full")
	assert.True(t, runPreSaved("0"))
	assert.True(t, runPreSaved(strconv.Itoa(maxRunPresSaved-1)))
	runPresMu.Lock()
	assert.Len(t, runPresSaved, maxRunPresSaved)
	runPresMu.Unlock()
}
